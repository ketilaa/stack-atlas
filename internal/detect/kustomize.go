package detect

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/ketilaa/stack-atlas/internal/inventory"
	"gopkg.in/yaml.v3"
	"sigs.k8s.io/kustomize/api/krusty"
	"sigs.k8s.io/kustomize/api/resource"
	"sigs.k8s.io/kustomize/kyaml/filesys"
)

// KustomizationFileNames are the three file names kustomize itself
// recognizes as a kustomization root, in this priority order when more
// than one coexists in the same directory (matching kustomize's own
// lookup order). internal/discovery uses the order directly when it
// needs to pick one out of a directory listing; IsKustomizationFileName
// is the convenience form for a plain membership check.
var KustomizationFileNames = []string{"kustomization.yaml", "kustomization.yml", "Kustomization"}

// IsKustomizationFileName reports whether name (a bare file name, not
// a path) is one of the three kustomization file names.
func IsKustomizationFileName(name string) bool {
	for _, n := range KustomizationFileNames {
		if name == n {
			return true
		}
	}
	return false
}

// IsUnsupportedReference reports whether ref - a resources/bases/
// patches entry from a kustomization file, exactly as written - looks
// like a remote (non-repository) reference rather than a path within
// the same repository.
//
// This matters because kustomize's loader switches to actually
// cloning a remote git repository to a real temp directory on disk the
// moment it sees a reference like this - confirmed against the
// library's own source, not assumed - regardless of what
// filesys.FileSystem is handed to krusty.Run. An untrusted
// kustomization.yaml containing one must never reach RenderKustomization
// at all: internal/discovery calls this before fetching or including
// any such reference, and RenderKustomization calls it again as
// defense in depth (see withOriginAnnotationsRequested's caller).
//
// Deliberately an allowlist-shaped check (reject anything that could
// plausibly be remote), not a blocklist of specific known forms or
// hosts: an earlier version of this function enumerated
// "git::"/"?ref="/github.com/gitlab.com/bitbucket.org by name, which
// missed real forms kustomize's own loader treats as remote - in
// particular git's SCP-style syntax ("git@host:path" or even bare
// "host:path", with or without a "/" anywhere in it) and any other
// host, not just the three named ones. Confirmed against the
// vendored library's own internal/git/repospec.go, whose own doc
// comment names the SCP form explicitly and whose host matching isn't
// limited to a fixed list. A false positive here (rejecting a
// legitimate local path - e.g. one whose first segment happens to
// contain a dot, or that literally ends in ".git") only costs an
// honest "unknown" outcome for that overlay; a false negative risks a
// real outbound network call and disk write from inside this process,
// so this errs toward rejecting anything ambiguous.
func IsUnsupportedReference(ref string) bool {
	if ref == "" {
		return false
	}
	if path.IsAbs(ref) {
		return true
	}
	// A literal ":" is never needed in an ordinary same-repository
	// relative path, but is exactly the delimiter every remote form
	// uses: a URL scheme ("https://..."), go-getter's "git::" forcing
	// prefix, and git's SCP-style "[user@]host:path". "@" and "?" are
	// likewise never needed locally (an SCP-style user prefix, and a
	// go-getter query string like "?ref=branch"/"?submodules=false"
	// respectively).
	if strings.ContainsAny(ref, ":@?") {
		return true
	}
	if strings.HasSuffix(ref, ".git") {
		return true
	}
	// A reference with more than one path segment whose first segment
	// looks like a DNS hostname (contains a "." and isn't a relative-
	// path sentinel) is treated as a potential go-getter-style
	// "host.tld/path" remote reference, the same heuristic kustomize's
	// own loader uses - not limited to specific named hosts.
	if i := strings.IndexByte(ref, '/'); i >= 0 {
		first := ref[:i]
		if first != "." && first != ".." && strings.Contains(first, ".") {
			return true
		}
	}
	return false
}

// kustomizationFile is the minimal shape this project reads from a
// kustomization.yaml/kustomization.yml/Kustomization file. Everything
// else (namePrefix, labels, generators, other transformers) is left
// untouched by KustomizationReferences - this function only extracts
// what needs fetching, never the full kustomization semantics.
//
// bases (the deprecated alias for resources) is a known, deliberately
// deferred gap - not parsed this slice, revisit only if real evidence
// shows it still in use.
type kustomizationFile struct {
	Resources             []string              `yaml:"resources"`
	PatchesStrategicMerge []string              `yaml:"patchesStrategicMerge"`
	Patches               []kustomizePatchEntry `yaml:"patches"`
}

// kustomizePatchEntry is one entry of a kustomization's patches: list.
// A patch given as an inline path needs fetching; one given as inline
// Patch content does not, since the content is already present.
type kustomizePatchEntry struct {
	Path  string `yaml:"path"`
	Patch string `yaml:"patch"`
}

// KustomizationReferences parses a kustomization.yaml's resources field
// plus the file-referencing forms of its patchesStrategicMerge/patches
// fields, returning every path - unresolved, exactly as written,
// relative to the kustomization file's own directory - that must be
// fetched before RenderKustomization can resolve this file. Resolving
// a path against the repository root is internal/discovery's job, not
// this function's.
//
// A patches: entry given as inline Patch content (rather than a Path)
// needs no extra fetch, since its content is already inside content,
// and is not included in patchFiles.
//
// err is non-nil only if content itself isn't valid YAML.
func KustomizationReferences(content []byte) (resources []string, patchFiles []string, err error) {
	var k kustomizationFile
	if err := yaml.Unmarshal(content, &k); err != nil {
		return nil, nil, fmt.Errorf("kustomize: invalid kustomization YAML: %w", err)
	}

	resources = append(resources, k.Resources...)
	patchFiles = append(patchFiles, k.PatchesStrategicMerge...)
	for _, p := range k.Patches {
		if p.Path != "" {
			patchFiles = append(patchFiles, p.Path)
		}
	}

	return resources, patchFiles, nil
}

// buildMetadataOriginAnnotations requests kustomize's own per-resource
// origin/transformation provenance tracking (config.kubernetes.io/
// origin and config.kubernetes.io/transformations annotations,
// stripped from the rendered output again once read - see
// RenderKustomization). Both require this to be set on the root
// kustomization being built; it then propagates automatically to every
// base it references, so only the root's content needs rewriting.
var buildMetadataOriginAnnotations = []string{"originAnnotations", "transformerAnnotations"}

// withOriginAnnotationsRequested returns a copy of a root kustomization
// file's content with buildMetadata extended (deduplicated) to include
// buildMetadataOriginAnnotations, preserving every other field exactly
// as written - unlike kustomizationFile, which only models the fields
// KustomizationReferences cares about, this decodes into a generic
// map so fields this package doesn't otherwise understand (namePrefix,
// labels, generators, ...) are round-tripped rather than silently
// dropped, which would otherwise change how the kustomization renders.
func withOriginAnnotationsRequested(content []byte) ([]byte, error) {
	var doc map[string]any
	if err := yaml.Unmarshal(content, &doc); err != nil {
		return nil, fmt.Errorf("kustomize: invalid kustomization YAML: %w", err)
	}
	if doc == nil {
		doc = map[string]any{}
	}

	existing := map[string]bool{}
	if raw, ok := doc["buildMetadata"].([]any); ok {
		for _, v := range raw {
			if s, ok := v.(string); ok {
				existing[s] = true
			}
		}
	}
	merged := append([]string(nil), buildMetadataOriginAnnotations...)
	for opt := range existing {
		found := false
		for _, m := range merged {
			if m == opt {
				found = true
				break
			}
		}
		if !found {
			merged = append(merged, opt)
		}
	}
	doc["buildMetadata"] = merged

	out, err := yaml.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("kustomize: could not re-marshal kustomization YAML: %w", err)
	}
	return out, nil
}

// RenderKustomization renders the kustomization file at kustomizationPath
// by resolving every resource/base (transitively, base->overlay) and
// applying every patchesStrategicMerge/patches patch it declares, using
// sigs.k8s.io/kustomize/api for actual merge semantics (strategic
// merge, JSON6902) rather than hand-rolled logic - hand-rolling that
// safely is exactly the kind of complexity this project's dependency
// bar exists for.
//
// files must already contain the fetched content of kustomizationPath
// itself plus every file internal/discovery's resolution walk
// determined the kustomization graph (transitively) references - this
// function does no I/O of its own; the library's own file operations
// are redirected onto an in-memory filesys.FileSystem populated
// entirely from files, never touching a real disk or network.
// internal/discovery is responsible for refusing to call this function
// at all if any reference anywhere in the graph looked remote - by the
// time content reaches here, it must already be guaranteed local.
//
// Returns a non-nil error, and no partial result, if any referenced
// file is missing from files, if the kustomize library itself fails to
// resolve or merge the graph, or if any rendered resource ends up with
// no traceable source path (an internal invariant violation, not a
// normal failure mode) - a caller must never treat a non-nil error as
// "render some of it anyway," since an under-patched resource that
// looks fully resolved is a worse fact than no rendered fact at all.
func RenderKustomization(kustomizationPath string, files map[string][]byte) ([]inventory.KustomizeResource, error) {
	rootContent, ok := files[kustomizationPath]
	if !ok {
		return nil, fmt.Errorf("kustomize: %s not present in files", kustomizationPath)
	}

	// Defense in depth: internal/discovery is the authoritative guard
	// (it must never fetch or include a remote reference in files at
	// all), but check again here before anything is handed to the
	// kustomize library - see IsUnsupportedReference's doc comment for
	// why this can't rely on the library's own sandboxing.
	for p, content := range files {
		if !IsKustomizationFileName(path.Base(p)) {
			continue
		}
		refs, patchFiles, err := KustomizationReferences(content)
		if err != nil {
			continue // surfaced properly once this file is actually rendered
		}
		for _, ref := range append(refs, patchFiles...) {
			if IsUnsupportedReference(ref) {
				return nil, fmt.Errorf("kustomize: %s references unsupported remote path %q", p, ref)
			}
		}
	}

	rootContent, err := withOriginAnnotationsRequested(rootContent)
	if err != nil {
		return nil, err
	}

	fSys := filesys.MakeFsInMemory()
	for p, content := range files {
		c := content
		if p == kustomizationPath {
			c = rootContent
		}
		if err := fSys.WriteFile(p, c); err != nil {
			return nil, fmt.Errorf("kustomize: could not stage %s: %w", p, err)
		}
	}

	dir := path.Dir(kustomizationPath)
	resMap, err := krusty.MakeKustomizer(krusty.MakeDefaultOptions()).Run(fSys, dir)
	if err != nil {
		return nil, fmt.Errorf("kustomize: could not render %s: %w", kustomizationPath, err)
	}

	resources := make([]inventory.KustomizeResource, 0, resMap.Size())
	for _, r := range resMap.Resources() {
		sourcePaths, skip, err := resourceSourcePaths(r, dir, files)
		if err != nil {
			return nil, fmt.Errorf("kustomize: could not determine provenance for %s/%s: %w", r.GetKind(), r.GetName(), err)
		}
		if skip {
			// Not sourced from a resources:/patches: file at all - e.g.
			// a configMapGenerator/secretGenerator's output, which this
			// slice doesn't support (see this function's doc comment).
			// Omitting it is the same "not evidence, not an error"
			// treatment ParseKubernetesManifest gives a document with
			// no apiVersion/kind: a generator existing elsewhere in the
			// same kustomization must not take down every other,
			// genuinely file-sourced resource it renders alongside.
			continue
		}
		if len(sourcePaths) == 0 {
			return nil, fmt.Errorf("kustomize: internal: rendered resource %s/%s has no source paths", r.GetKind(), r.GetName())
		}

		yamlBytes, err := r.AsYAML()
		if err != nil {
			return nil, fmt.Errorf("kustomize: could not marshal rendered resource %s/%s: %w", r.GetKind(), r.GetName(), err)
		}
		var doc k8sDocument
		if err := yaml.Unmarshal(yamlBytes, &doc); err != nil {
			return nil, fmt.Errorf("kustomize: could not decode rendered resource %s/%s: %w", r.GetKind(), r.GetName(), err)
		}
		images := extractContainerImages(doc.Spec)
		sort.Strings(images)

		resources = append(resources, inventory.KustomizeResource{
			KubernetesResource: inventory.KubernetesResource{
				APIVersion: r.GetApiVersion(),
				Kind:       r.GetKind(),
				Name:       r.GetName(),
				Namespace:  r.GetNamespace(),
				Images:     images,
			},
			SourcePaths: sourcePaths,
		})
	}

	return resources, nil
}

// resourceSourcePaths returns every file path, in repository-root-
// relative form, that contributed to r's final content: its base
// origin (see Origin's own doc comment) plus, for every transformer
// that touched it, the patch file(s) declared by whichever
// kustomization.yaml configured that transformer - deduplicated and
// sorted. dir is the kustomization build's own invocation path (see
// RenderKustomization); files is the same fetched-content map
// RenderKustomization received, used to look up a configuring
// kustomization's own declared patches via KustomizationReferences.
//
// kustomize's own transformer-provenance annotation
// (Resource.GetTransformations) only records which kustomization.yaml
// configured a transformation (ConfiguredIn), not which specific patch
// file within it was responsible - confirmed empirically against the
// pinned dependency version, not assumed. Attributing every patch file
// a configuring kustomization declares is this slice's deliberate
// approximation: correct for the common case of one patch file per
// kustomization, but it over-attributes (lists a patch file that
// turned out not to touch this particular resource) if a single
// kustomization declares multiple patches targeting different
// resources. Documented as a known limitation rather than hand-rolling
// per-patch tracking ourselves, which would partly defeat the point of
// using the real library for merge semantics.
//
// Requires RenderKustomization to have requested origin/transformer
// annotations via withOriginAnnotationsRequested - without that,
// kustomize tracks neither, and this always returns empty with
// skip=false, which RenderKustomization then treats as a hard error
// rather than evidence with no source.
//
// skip is true for a resource kustomize produced some way other than
// reading it from a resources:/patches: file - most notably a
// generator's output (configMapGenerator/secretGenerator), which
// kustomize's own origin tracking represents as an Origin with no
// Path at all (only ConfiguredIn, naming the kustomization file that
// configured the generator, not a resources: entry). Generators are
// explicitly out of scope for this slice (see RenderKustomization's
// doc comment) and have no file-based source this function can
// attribute - skip, don't error, so one generator elsewhere in the
// same kustomization doesn't take down every other, genuinely
// file-sourced resource.
//
// A remote origin or configuring kustomization (Repo set) is treated
// as an error: internal/discovery is responsible for refusing to
// resolve any remote reference before RenderKustomization is ever
// called, so seeing one here means that guard was bypassed - fail
// closed rather than silently accept it.
func resourceSourcePaths(r *resource.Resource, dir string, files map[string][]byte) (paths []string, skip bool, err error) {
	seen := map[string]bool{}
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			paths = append(paths, p)
		}
	}

	origin, err := r.GetOrigin()
	if err != nil {
		return nil, false, fmt.Errorf("reading origin: %w", err)
	}
	if origin == nil || origin.Path == "" {
		return nil, true, nil
	}
	if origin.Repo != "" {
		return nil, false, fmt.Errorf("resource has a remote origin (repo %q) - this must have been rejected before rendering", origin.Repo)
	}
	add(path.Clean(path.Join(dir, origin.Path)))

	transformations, err := r.GetTransformations()
	if err != nil {
		return nil, false, fmt.Errorf("reading transformations: %w", err)
	}
	for _, t := range transformations {
		if t == nil || t.ConfiguredIn == "" {
			continue
		}
		if t.Repo != "" {
			return nil, false, fmt.Errorf("resource has a remote transformer origin (repo %q) - this must have been rejected before rendering", t.Repo)
		}
		configuringPath := path.Clean(path.Join(dir, t.ConfiguredIn))
		configuringContent, ok := files[configuringPath]
		if !ok {
			return nil, false, fmt.Errorf("transformer config %s not present in files", configuringPath)
		}
		_, patchFiles, err := KustomizationReferences(configuringContent)
		if err != nil {
			return nil, false, fmt.Errorf("parsing transformer config %s: %w", configuringPath, err)
		}
		configuringDir := path.Dir(configuringPath)
		for _, pf := range patchFiles {
			add(path.Clean(path.Join(configuringDir, pf)))
		}
	}

	sort.Strings(paths)
	return paths, false, nil
}
