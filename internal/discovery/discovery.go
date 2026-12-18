// Package discovery orchestrates a provider client and maps its
// provider-specific results onto the generic inventory schema. It is the
// only package allowed to depend on both a provider package and the
// inventory package, keeping that mapping concern in one place.
package discovery

import (
	"context"
	"errors"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ketilaa/stack-atlas/internal/detect"
	"github.com/ketilaa/stack-atlas/internal/inventory"
	"github.com/ketilaa/stack-atlas/internal/provider/gitlab"
)

// skippedDirectoryNames excludes well-known dependency-vendoring
// directories from every fallback subdirectory walk. Without this,
// a vendored dependency's own manifest (e.g. a Go tool vendored under
// vendor/ with its own go.mod) can produce a false-positive ecosystem
// for a repository that isn't actually written in that ecosystem at
// its own source level - worse than finding nothing, since it's
// actively misleading evidence, not just incomplete evidence.
var skippedDirectoryNames = map[string]bool{
	"vendor":       true,
	"node_modules": true,
}

// maxSearchDirs bounds every fallback subdirectory walk (see
// walkSubdirectories and walkAllSubdirectories) so a pathologically
// wide/deep repository can't turn detection into the unbounded
// "generic deep structure discovery" increment that was deliberately
// not built. It's generous relative to any real repository observed so
// far (which had at most dozens of top-level entries) - this is an
// internal safety valve, not a tunable knob, since the right amount of
// searching depends on finding evidence, not on a fixed number chosen
// in advance. Each detector (ecosystems, Dockerfiles, Kubernetes
// manifests) gets its own independent budget rather than sharing one,
// so one detector's search can't starve another's.
const maxSearchDirs = 200

// maxWalkResults bounds the total number of items walkAllSubdirectories
// will accumulate across every directory it visits. Unlike
// walkSubdirectories (which stops at the first match, so its result is
// inherently bounded to one directory's worth of evidence),
// walkAllSubdirectories never stops early on its own - without this,
// a repository with many manifest files spread across many
// subdirectories could turn a bounded directory-visit budget
// (maxSearchDirs) into an unbounded number of candidates, and
// therefore an unbounded number of individual file fetches in the
// caller's later fetch phase.
const maxWalkResults = 500

// Run discovers repositories from the given GitLab client and assembles a
// versioned inventory Document. It never returns an error itself: any
// collection failure is captured as part of the returned Document so
// callers always have a well-formed, traceable result to act on or write
// out, consistent with distinguishing facts, unknowns and failures.
//
// For each discovered repository, Run also fetches its top-level
// repository structure, detects build-system/language ecosystems
// (Repository.Ecosystems), parses any Dockerfiles found at the
// repository root (Repository.Dockerfiles), and parses any Kubernetes/
// OpenShift manifests found in a root-level kubernetes/, k8s/, or
// openshift/ directory (Repository.KubernetesManifests). A single
// repository's failure in any of these never fails the overall run -
// the rest of an otherwise-successful discovery is still useful
// evidence.
func Run(ctx context.Context, client *gitlab.Client, instanceURL string, collectedAt time.Time) inventory.Document {
	projects, err := client.ListProjects(ctx)

	repos := make([]inventory.Repository, len(projects))
	// An authentication failure anywhere in this loop is systemic, not
	// repository-specific - the same token is used for every call, so
	// once it fails it will fail identically for every remaining
	// repository and every remaining call for the current one. Stop
	// attempting further fetches rather than repeating the same wasted
	// round-trip once per repository.
	authFailed := false
	for i, p := range projects {
		repos[i], authFailed = processRepository(ctx, client, p, authFailed)
	}

	if err != nil {
		return inventory.NewDocument("gitlab", instanceURL, collectedAt, repos, []string{describeError(err)})
	}

	return inventory.NewDocument("gitlab", instanceURL, collectedAt, repos, nil)
}

// processRepository runs every per-repository phase (structure fetch,
// ecosystem detection, Dockerfile analysis, Kubernetes manifest
// analysis) for p, propagating a systemic authentication failure across
// phases and back to the caller so later repositories (and later
// phases of this one) stop attempting further calls with a token
// already known to be rejected.
func processRepository(ctx context.Context, client *gitlab.Client, p gitlab.Project, authFailed bool) (inventory.Repository, bool) {
	repo := mapRepository(p)

	structureOK := false
	if authFailed {
		repo.TopLevelEntries = []inventory.Entry{}
		repo.StructureError = describeError(gitlab.ErrAuthentication)
	} else {
		entries, structErr := fetchStructure(ctx, client, p)
		repo.TopLevelEntries = entries
		if structErr != nil {
			repo.StructureError = describeError(structErr)
			if errors.Is(structErr, gitlab.ErrAuthentication) {
				authFailed = true
			}
		} else {
			structureOK = true
		}
	}

	var ecoAuthFailed bool
	repo.Ecosystems, repo.EcosystemDetectionError, ecoAuthFailed = detectRepositoryEcosystems(
		ctx, client, p, repo.TopLevelEntries, repo.StructureError, structureOK, authFailed,
	)
	if ecoAuthFailed {
		authFailed = true
	}

	var dockerAuthFailed bool
	repo.Dockerfiles, repo.DockerfileAnalysisError, dockerAuthFailed = analyzeDockerfiles(
		ctx, client, p, repo.TopLevelEntries, repo.StructureError, structureOK, authFailed,
	)
	if dockerAuthFailed {
		authFailed = true
	}

	var k8sAuthFailed bool
	repo.KubernetesManifests, repo.KubernetesAnalysisError, k8sAuthFailed = analyzeKubernetesManifests(
		ctx, client, p, repo.TopLevelEntries, repo.StructureError, structureOK, authFailed,
	)
	if k8sAuthFailed {
		authFailed = true
	}

	var kustomizeAuthFailed bool
	repo.KustomizeOverlays, repo.KustomizeAnalysisError, kustomizeAuthFailed = analyzeKustomizeOverlays(
		ctx, client, p, repo.TopLevelEntries, repo.StructureError, structureOK, authFailed,
	)
	if kustomizeAuthFailed {
		authFailed = true
	}

	return repo, authFailed
}

// detectRepositoryEcosystems detects ecosystems for one repository,
// given the structure already fetched (or the circumstances that
// prevented it). It never makes an API call when authFailed is already
// true or the root structure fetch itself failed - in both cases there's
// no reliable data to detect from, so it reports that explicitly
// (EcosystemDetectionError) rather than silently claiming a confirmed
// "no evidence found."
func detectRepositoryEcosystems(
	ctx context.Context,
	client *gitlab.Client,
	p gitlab.Project,
	rootEntries []inventory.Entry,
	structureError string,
	structureOK bool,
	authFailed bool,
) (ecosystems []inventory.Ecosystem, detectionError string, newAuthFailure bool) {
	if authFailed {
		return []inventory.Ecosystem{}, describeError(gitlab.ErrAuthentication), false
	}
	if !structureOK {
		// The root structure fetch itself failed (for a non-auth reason,
		// since authFailed is already handled above) - there's nothing
		// reliable to detect from, and no point in a fallback lookup
		// into subdirectories whose names we never even got to see.
		return []inventory.Ecosystem{}, structureError, false
	}

	if found := detect.DetectEcosystems(rootEntries); len(found) > 0 || p.DefaultBranch == "" {
		return found, "", false
	}

	deeper, err := detectEcosystemsDeeper(ctx, client, p, rootEntries)
	if err != nil {
		return []inventory.Ecosystem{}, describeError(err), errors.Is(err, gitlab.ErrAuthentication)
	}
	if deeper != nil {
		return deeper, "", false
	}
	return []inventory.Ecosystem{}, "", false
}

// wrapSearchError turns a walkSubdirectories/walkAllSubdirectories
// error into one safe to surface as a detector's own *_error field: an
// authentication failure passes through unwrapped (callers check it
// with errors.Is), and anything else (today, only errIncompleteSearch)
// becomes a fixed, detector-specific message, since the underlying
// walk error carries no further detail worth preserving.
func wrapSearchError(err error, label string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, gitlab.ErrAuthentication) {
		return err
	}
	return errors.New("gitlab: " + label + " search could not be completed for one or more subdirectories")
}

// detectEcosystemsDeeper walks p's subdirectories (see walkSubdirectories)
// looking for ecosystem evidence, stopping as soon as any directory's
// entries yield one.
func detectEcosystemsDeeper(ctx context.Context, client *gitlab.Client, p gitlab.Project, rootEntries []inventory.Entry) ([]inventory.Ecosystem, error) {
	result, err := walkSubdirectories(ctx, client, p, rootEntries, func(entries []inventory.Entry) ([]inventory.Ecosystem, bool) {
		eco := detect.DetectEcosystems(entries)
		return eco, len(eco) > 0
	})
	if err != nil {
		return nil, wrapSearchError(err, "ecosystem evidence")
	}
	return result, nil
}

// visitNextDirectory dequeues and lists the next directory in queue -
// the single per-directory GitLab call shared by walkSubdirectories and
// walkAllSubdirectories, which differ only in what they do with each
// directory's entries and when they stop. rest is the queue with that
// directory already removed, returned regardless of whether the fetch
// succeeded.
func visitNextDirectory(ctx context.Context, client *gitlab.Client, p gitlab.Project, queue []string) (entries []inventory.Entry, rest []string, err error) {
	dir := queue[0]
	rest = queue[1:]
	tree, err := client.ListTree(ctx, p.ID, p.DefaultBranch, dir)
	if err != nil {
		return nil, rest, err
	}
	return mapEntries(tree), rest, nil
}

// walkSubdirectories performs an adaptive, breadth-first walk of p's
// subdirectories (starting from rootEntries' directories, visited in a
// deterministic sorted order - see directoryPaths), calling check at
// each directory's entries and stopping as soon as it reports a match
// or there's nothing left to explore, bounded by maxSearchDirs total
// directory fetches. On a match, it returns check's own result
// directly - callers don't need to recompute anything check already
// derived from those entries.
//
// A single subdirectory's fetch failure (other than authentication) is
// skipped rather than aborting the whole walk, since evidence elsewhere
// is still valuable. The walk returns errIncompleteSearch - evidence
// unknown, not confirmed absent - if either a fetch failed along the
// way, or the search bound was reached while directories were still
// left unexplored; either way, this search never finished, so "found
// nothing" would be a false confidence it didn't earn.
func walkSubdirectories[T any](
	ctx context.Context,
	client *gitlab.Client,
	p gitlab.Project,
	rootEntries []inventory.Entry,
	check func(entries []inventory.Entry) (result T, matched bool),
) (T, error) {
	var zero T
	queue := directoryPaths(rootEntries)
	visited := 0
	incomplete := false

	for len(queue) > 0 && visited < maxSearchDirs {
		var entries []inventory.Entry
		var err error
		entries, queue, err = visitNextDirectory(ctx, client, p, queue)
		visited++
		if err != nil {
			if errors.Is(err, gitlab.ErrAuthentication) {
				return zero, err
			}
			incomplete = true
			continue
		}

		if result, matched := check(entries); matched {
			return result, nil
		}
		queue = append(queue, directoryPaths(entries)...)
	}

	if len(queue) > 0 {
		incomplete = true
	}

	if incomplete {
		return zero, errIncompleteSearch
	}
	return zero, nil
}

// errIncompleteSearch indicates a walkSubdirectories or
// walkAllSubdirectories search ended without finding (or fully
// collecting) evidence but also without confirming there's none - a
// fetch failed, the search bound was hit, or (for
// walkAllSubdirectories only) the result cap was hit, all while
// directories were still left unexplored. Callers wrap it with
// detector-specific context before surfacing it.
var errIncompleteSearch = errors.New("search could not be completed for one or more subdirectories")

// walkAllSubdirectories performs the same adaptive, breadth-first,
// bounded (maxSearchDirs), deterministically-ordered walk as
// walkSubdirectories, but never stops at the first directory where
// collect finds something: it visits every reachable directory within
// the budget and accumulates collect's result from each one, up to
// maxWalkResults total. Use this instead of walkSubdirectories when
// evidence can legitimately live in more than one place at once - e.g.
// a kubernetes/ directory's own service.yaml alongside base/ and
// overrides/ children that each hold more manifests, a real
// Kustomize-style layout - rather than any one piece of evidence being
// sufficient on its own.
//
// Like walkSubdirectories, a single subdirectory's fetch failure
// (other than authentication) is skipped rather than aborting the
// whole walk - whatever was already collected elsewhere is still kept,
// and the walk reports errIncompleteSearch alongside it so the caller
// can still treat that partial result as real evidence while knowing
// the walk didn't fully complete. An authentication failure stops
// immediately (systemic - same token, every remaining call), returning
// whatever was collected before it was hit.
func walkAllSubdirectories[T any](
	ctx context.Context,
	client *gitlab.Client,
	p gitlab.Project,
	rootEntries []inventory.Entry,
	collect func(entries []inventory.Entry) []T,
) ([]T, error) {
	var results []T
	queue := directoryPaths(rootEntries)
	visited := 0
	incomplete := false

	for len(queue) > 0 && visited < maxSearchDirs {
		var entries []inventory.Entry
		var err error
		entries, queue, err = visitNextDirectory(ctx, client, p, queue)
		visited++
		if err != nil {
			if errors.Is(err, gitlab.ErrAuthentication) {
				return results, err
			}
			incomplete = true
			continue
		}

		results = append(results, collect(entries)...)
		if len(results) >= maxWalkResults {
			incomplete = true
			break
		}
		queue = append(queue, directoryPaths(entries)...)
	}

	if len(queue) > 0 {
		incomplete = true
	}

	if incomplete {
		return results, errIncompleteSearch
	}
	return results, nil
}

// analyzeDockerfiles finds and parses any Dockerfiles in the repository.
// It looks at the root first (free - rootEntries is already fetched);
// if that finds no Dockerfile-named file and the repository has
// commits, it falls back to the same adaptive, bounded subdirectory
// walk ecosystem detection uses (see walkSubdirectories), stopping as
// soon as one directory's entries contain a Dockerfile-named file.
//
// If a Dockerfile is found but its content can't be fetched, that's
// reported as an error (unknown, not "no Dockerfile") - unless at least
// one other candidate in the same repository was fetched successfully,
// in which case that positive evidence is still reported without an
// error, matching the same partial-failure handling used elsewhere.
func analyzeDockerfiles(
	ctx context.Context,
	client *gitlab.Client,
	p gitlab.Project,
	rootEntries []inventory.Entry,
	structureError string,
	structureOK bool,
	authFailed bool,
) (dockerfiles []inventory.Dockerfile, analysisError string, newAuthFailure bool) {
	if authFailed {
		return []inventory.Dockerfile{}, describeError(gitlab.ErrAuthentication), false
	}
	if !structureOK {
		return []inventory.Dockerfile{}, structureError, false
	}

	candidates := dockerfileCandidates(rootEntries)
	if len(candidates) == 0 && p.DefaultBranch != "" {
		deeper, err := dockerfileCandidatesDeeper(ctx, client, p, rootEntries)
		if err != nil {
			return []inventory.Dockerfile{}, describeError(err), errors.Is(err, gitlab.ErrAuthentication)
		}
		candidates = deeper
	}
	if len(candidates) == 0 {
		return []inventory.Dockerfile{}, "", false
	}

	found, fetchErr, authFail := fetchAndParseCandidates(ctx, client, p, candidates, func(path string, content []byte) (inventory.Dockerfile, bool) {
		stages, ports := detect.ParseDockerfile(content)
		return inventory.Dockerfile{Path: path, Stages: stages, ExposedPorts: ports}, true
	})
	if authFail {
		return found, describeError(fetchErr), true
	}

	if fetchErr != nil && len(found) == 0 {
		return []inventory.Dockerfile{}, describeError(fetchErr), false
	}
	if found == nil {
		found = []inventory.Dockerfile{}
	}
	return found, "", false
}

// fetchAndParseCandidates fetches each candidate file's raw content and
// hands it to parse, which returns a result plus whether that result is
// actual evidence worth keeping (a fetched file that doesn't parse into
// anything meaningful, e.g. a YAML file with no recognizable
// Kubernetes/OpenShift shape, isn't). A candidate whose fetch fails is
// skipped, not fatal, so other candidates still get a chance - the
// first such failure is returned for the caller to report only if
// nothing at all succeeded, since partial evidence is still evidence.
// An authentication failure stops immediately (systemic - same token,
// every remaining call) and short-circuits the remaining candidates.
func fetchAndParseCandidates[T any](
	ctx context.Context,
	client *gitlab.Client,
	p gitlab.Project,
	candidates []inventory.Entry,
	parse func(path string, content []byte) (result T, evidence bool),
) (found []T, firstErr error, authFailed bool) {
	for _, c := range candidates {
		content, err := client.GetRawFile(ctx, p.ID, p.DefaultBranch, c.Path)
		if err != nil {
			if errors.Is(err, gitlab.ErrAuthentication) {
				return found, err, true
			}
			if firstErr == nil {
				firstErr = err
			}
			continue
		}

		if result, evidence := parse(c.Path, content); evidence {
			found = append(found, result)
		}
	}
	return found, firstErr, false
}

// dockerfileCandidates returns the Dockerfile-named file entries in
// entries (not recursive - entries from one directory level).
func dockerfileCandidates(entries []inventory.Entry) []inventory.Entry {
	var candidates []inventory.Entry
	for _, e := range entries {
		if e.Type == "file" && looksLikeDockerfile(e.Name) {
			candidates = append(candidates, e)
		}
	}
	// Sorted for the same reason directoryPaths is: GitLab's tree API
	// documents no guaranteed stable order, and analyzeDockerfiles
	// reports the first fetch failure it sees when multiple candidates
	// fail - without a fixed order, which failure gets reported could
	// vary between runs of an unchanged repository.
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].Path < candidates[j].Path })
	return candidates
}

// dockerfileCandidatesDeeper walks p's subdirectories (see
// walkSubdirectories) looking for a Dockerfile-named file, stopping as
// soon as any directory's entries contain one.
func dockerfileCandidatesDeeper(ctx context.Context, client *gitlab.Client, p gitlab.Project, rootEntries []inventory.Entry) ([]inventory.Entry, error) {
	result, err := walkSubdirectories(ctx, client, p, rootEntries, func(entries []inventory.Entry) ([]inventory.Entry, bool) {
		candidates := dockerfileCandidates(entries)
		return candidates, len(candidates) > 0
	})
	if err != nil {
		return nil, wrapSearchError(err, "Dockerfile")
	}
	return result, nil
}

// looksLikeDockerfile matches the two overwhelmingly dominant real-world
// Dockerfile naming conventions: the exact name "Dockerfile", or a
// "Dockerfile.<suffix>" variant (e.g. "Dockerfile.dev", "Dockerfile.prod").
// Case-sensitive, matching Docker's own canonical casing - broaden this
// only once evidence shows other conventions (e.g. lowercase
// "dockerfile") actually matter.
func looksLikeDockerfile(name string) bool {
	return name == "Dockerfile" || strings.HasPrefix(name, "Dockerfile.")
}

// kubernetesDirectoryNames are the confirmed real-world conventions for
// where Kubernetes/OpenShift manifests live. Unlike a bare root-level
// check, manifests are confirmed to also live in these directories'
// own subdirectories (a real Kustomize-style layout: a kubernetes/
// directory's own service.yaml alongside base/ and overrides/ children
// that each hold more manifests) - see
// kubernetesManifestCandidates.
var kubernetesDirectoryNames = map[string]bool{
	"kubernetes": true,
	"k8s":        true,
	"openshift":  true,
}

// kubernetesManifestCandidates finds every .yaml/.yml file reachable
// from dirs (the repository's confirmed Kubernetes/OpenShift
// directories), descending into their subdirectories via
// walkAllSubdirectories rather than stopping at the first one that has
// any - confirmed real repositories keep a directory's own manifest
// (e.g. kubernetes/service.yaml) alongside base/ and overrides/
// children that each hold more, so finding evidence at one level must
// not stop the search from also finding evidence at another.
//
// Like every other fallback search, this reuses directoryPaths, which
// excludes vendor/ and node_modules/ - a filter whose original
// rationale (a vendored dependency's own manifest shouldn't produce a
// false-positive ecosystem) doesn't obviously carry over to Kubernetes
// manifests, where a vendored Helm chart's rendered output could be
// real, intended evidence. Reused as-is rather than special-cased,
// since there's no real-world evidence yet of manifests actually
// living under a vendor/-named directory to justify diverging - revisit
// if that changes.
func kubernetesManifestCandidates(ctx context.Context, client *gitlab.Client, p gitlab.Project, dirs []inventory.Entry) ([]inventory.Entry, error) {
	candidates, err := walkAllSubdirectories(ctx, client, p, dirs, yamlFiles)
	if err != nil {
		return candidates, wrapSearchError(err, "Kubernetes manifest")
	}
	return candidates, nil
}

// analyzeKubernetesManifests finds root-level directories named
// "kubernetes", "k8s", or "openshift" and parses any .yaml/.yml files
// found anywhere within them (see kubernetesManifestCandidates). A file
// that fetches successfully but doesn't parse as a Kubernetes-shaped
// document (missing apiVersion/kind, or a Helm template) contributes
// nothing - that's not evidence, not a failure, and Helm/Kustomize
// template rendering itself is a separate, later roadmap item.
//
// A directory-listing or file-fetch failure is skipped rather than
// fatal, so other candidates/directories still get a chance; it's only
// surfaced as KubernetesAnalysisError if nothing at all was found
// successfully, preferring a fetch failure over an earlier, less
// relevant listing failure when both occurred (see
// fetchAndParseCandidates for the shared candidate-fetching logic this
// shares with analyzeDockerfiles).
func analyzeKubernetesManifests(
	ctx context.Context,
	client *gitlab.Client,
	p gitlab.Project,
	rootEntries []inventory.Entry,
	structureError string,
	structureOK bool,
	authFailed bool,
) (manifests []inventory.KubernetesManifest, analysisError string, newAuthFailure bool) {
	if authFailed {
		return []inventory.KubernetesManifest{}, describeError(gitlab.ErrAuthentication), false
	}
	if !structureOK {
		return []inventory.KubernetesManifest{}, structureError, false
	}

	var dirs []inventory.Entry
	for _, e := range rootEntries {
		if e.Type == "directory" && kubernetesDirectoryNames[e.Name] {
			dirs = append(dirs, e)
		}
	}
	if len(dirs) == 0 {
		return []inventory.KubernetesManifest{}, "", false
	}
	sort.Slice(dirs, func(i, j int) bool { return dirs[i].Path < dirs[j].Path })

	candidates, walkErr := kubernetesManifestCandidates(ctx, client, p, dirs)
	if walkErr != nil && errors.Is(walkErr, gitlab.ErrAuthentication) {
		return []inventory.KubernetesManifest{}, describeError(walkErr), true
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].Path < candidates[j].Path })

	found, fetchErr, authFail := fetchAndParseCandidates(ctx, client, p, candidates, func(path string, content []byte) (inventory.KubernetesManifest, bool) {
		resources := detect.ParseKubernetesManifest(content)
		if len(resources) == 0 {
			return inventory.KubernetesManifest{}, false
		}
		return inventory.KubernetesManifest{Path: path, Resources: resources}, true
	})
	if authFail {
		return found, describeError(fetchErr), true
	}

	// A fetch failure is more specific/relevant than an earlier,
	// unrelated directory-listing failure - it's the one actually
	// blocking "no manifests found" from being a confirmed fact here,
	// so it takes priority when both kinds of error occurred and
	// nothing was found at all.
	if len(found) == 0 {
		if fetchErr != nil {
			return []inventory.KubernetesManifest{}, describeError(fetchErr), false
		}
		if walkErr != nil {
			return []inventory.KubernetesManifest{}, describeError(walkErr), false
		}
	}
	if found == nil {
		found = []inventory.KubernetesManifest{}
	}
	// An incomplete subdirectory walk (walkErr) means there may be
	// manifests this search never even discovered candidates for -
	// that's a different, broader kind of uncertainty than a specific
	// known candidate's content failing to fetch (handled above, and
	// deliberately not reported once anything else succeeds), and it
	// doesn't go away just because something was found elsewhere.
	// Reported alongside found rather than instead of it: the manifests
	// that were found are still real, confirmed evidence.
	if walkErr != nil {
		return found, describeError(walkErr), false
	}
	return found, "", false
}

// yamlFiles returns the .yaml/.yml file entries in entries (not
// recursive - entries from one directory level).
func yamlFiles(entries []inventory.Entry) []inventory.Entry {
	var files []inventory.Entry
	for _, e := range entries {
		if e.Type == "file" && (strings.HasSuffix(e.Name, ".yaml") || strings.HasSuffix(e.Name, ".yml")) {
			files = append(files, e)
		}
	}
	return files
}

// maxKustomizeFiles bounds the total number of files
// resolveKustomizationFiles will fetch while resolving one
// kustomization's graph (transitively) - a safety valve, same style as
// maxSearchDirs/maxWalkResults, against a pathological chain of nested
// bases/patches turning one overlay's resolution into unbounded API
// calls.
const maxKustomizeFiles = 200

// kustomizationFiles returns, for one directory level's entries (not
// recursive), at most one kustomization-named file entry: whichever
// recognized name (detect.KustomizationFileNames) is present with the
// highest priority. A directory with more than one recognized name
// present (e.g. both kustomization.yaml and kustomization.yml, likely
// left over from a migration) is exactly as ambiguous to Stack Atlas
// as it would be to `kustomize build` itself, which also only ever
// uses one - returning every match as independent candidates would
// produce duplicate, inconsistent kustomize_overlays entries for what
// is really one configuration.
func kustomizationFiles(entries []inventory.Entry) []inventory.Entry {
	byName := map[string]inventory.Entry{}
	for _, e := range entries {
		if e.Type == "file" && detect.IsKustomizationFileName(e.Name) {
			byName[e.Name] = e
		}
	}
	for _, name := range detect.KustomizationFileNames {
		if e, ok := byName[name]; ok {
			return []inventory.Entry{e}
		}
	}
	return nil
}

// kustomizationCandidates finds every kustomization-named file
// reachable from dirs (the repository's confirmed Kubernetes/
// OpenShift directories), descending into their subdirectories via
// walkAllSubdirectories - the same convention and walk
// kubernetesManifestCandidates uses, since a kustomization.yaml
// legitimately exists at more than one level of the same directory
// tree (a base alongside overlay children).
func kustomizationCandidates(ctx context.Context, client *gitlab.Client, p gitlab.Project, dirs []inventory.Entry) ([]inventory.Entry, error) {
	candidates, err := walkAllSubdirectories(ctx, client, p, dirs, kustomizationFiles)
	if err != nil {
		return candidates, wrapSearchError(err, "kustomization file")
	}
	return candidates, nil
}

// resolveKustomizationFiles recursively fetches rootPath's content
// plus every resource/base/patch file its kustomization graph
// (transitively) references, using detect.KustomizationReferences at
// each step to learn what to fetch next. The result is keyed by
// repository-root-relative path, exactly the form
// detect.RenderKustomization's files parameter expects.
//
// Returns a non-nil error - and the graph is never partially returned,
// since a partially-resolved graph must never be handed to
// RenderKustomization as if it were complete - if any reference looks
// remote (detect.IsUnsupportedReference; this is the authoritative
// guard against kustomize's own remote-base loader shelling out to a
// real `git clone`, see detect.IsUnsupportedReference's doc comment),
// if a path resolves above the repository root, if any fetch fails, or
// if the maxKustomizeFiles bound is hit. gitlab.ErrAuthentication
// propagates unwrapped, matching every other I/O helper in this file.
//
// A reference is treated as a nested kustomization (recursed into, not
// fetched as a terminal file) if it names a kustomization file
// directly or resolves to a directory - matching kustomize's own
// resources: semantics, where an entry can be a plain manifest file, a
// base directory, or a direct path to another kustomization file.
func resolveKustomizationFiles(ctx context.Context, client *gitlab.Client, p gitlab.Project, rootPath string) (map[string][]byte, error) {
	files := map[string][]byte{}
	visited := map[string]bool{}

	var resolveFile func(filePath string) error
	fetchInto := func(filePath string) ([]byte, error) {
		if len(files) >= maxKustomizeFiles {
			return nil, fmt.Errorf("kustomize: more than %d files referenced, stopping", maxKustomizeFiles)
		}
		content, err := client.GetRawFile(ctx, p.ID, p.DefaultBranch, filePath)
		if err != nil {
			return nil, err
		}
		files[filePath] = content
		return content, nil
	}

	resolveFile = func(kustomizationPath string) error {
		if visited[kustomizationPath] {
			return nil
		}
		visited[kustomizationPath] = true

		content, err := fetchInto(kustomizationPath)
		if err != nil {
			return err
		}

		resources, patchFiles, err := detect.KustomizationReferences(content)
		if err != nil {
			return err
		}
		dir := path.Dir(kustomizationPath)

		for _, ref := range resources {
			resolved, err := resolveRepoRelativePath(dir, ref)
			if err != nil {
				return err
			}
			switch {
			case detect.IsKustomizationFileName(path.Base(resolved)):
				if err := resolveFile(resolved); err != nil {
					return err
				}
			case strings.HasSuffix(resolved, ".yaml") || strings.HasSuffix(resolved, ".yml") || strings.HasSuffix(resolved, ".json"):
				if _, err := fetchInto(resolved); err != nil {
					return err
				}
			default:
				// A directory reference to a nested base: find
				// whichever recognized kustomization file name exists
				// there and recurse into it.
				tree, err := client.ListTree(ctx, p.ID, p.DefaultBranch, resolved)
				if err != nil {
					return err
				}
				nested := kustomizationFiles(mapEntries(tree))
				if len(nested) == 0 {
					return fmt.Errorf("kustomize: no kustomization file found in %s", resolved)
				}
				if err := resolveFile(nested[0].Path); err != nil {
					return err
				}
			}
		}

		for _, ref := range patchFiles {
			resolved, err := resolveRepoRelativePath(dir, ref)
			if err != nil {
				return err
			}
			if _, err := fetchInto(resolved); err != nil {
				return err
			}
		}

		return nil
	}

	if err := resolveFile(rootPath); err != nil {
		return nil, err
	}
	return files, nil
}

// resolveRepoRelativePath resolves ref (a resources/bases/patches
// entry, exactly as written in a kustomization file at dir) against
// dir into a repository-root-relative path, rejecting anything that
// looks remote (detect.IsUnsupportedReference) or that would escape
// the repository root once cleaned - both fail closed rather than
// being silently clamped, since either case means this reference
// cannot be safely resolved as "a path within this repository."
func resolveRepoRelativePath(dir, ref string) (string, error) {
	if detect.IsUnsupportedReference(ref) {
		return "", fmt.Errorf("kustomize: %s references unsupported remote path %q", dir, ref)
	}
	resolved := path.Clean(path.Join(dir, ref))
	if resolved == ".." || strings.HasPrefix(resolved, "../") {
		return "", fmt.Errorf("kustomize: %s references a path outside the repository: %q", dir, ref)
	}
	return resolved, nil
}

// analyzeKustomizeOverlays finds root-level directories named
// "kubernetes", "k8s", or "openshift" (the same convention
// analyzeKubernetesManifests uses) and renders any kustomization file
// found anywhere within them (see kustomizationCandidates), via
// resolveKustomizationFiles + detect.RenderKustomization.
//
// One candidate's resolve/render failure is recorded (the first one
// encountered, in path order) but does not abort the others - a
// partial list of overlays is fine; a partial single overlay never is,
// since RenderKustomization itself fails closed with no partial
// result.
func analyzeKustomizeOverlays(
	ctx context.Context,
	client *gitlab.Client,
	p gitlab.Project,
	rootEntries []inventory.Entry,
	structureError string,
	structureOK bool,
	authFailed bool,
) (overlays []inventory.KustomizeOverlay, analysisError string, newAuthFailure bool) {
	if authFailed {
		return []inventory.KustomizeOverlay{}, describeError(gitlab.ErrAuthentication), false
	}
	if !structureOK {
		return []inventory.KustomizeOverlay{}, structureError, false
	}

	var dirs []inventory.Entry
	for _, e := range rootEntries {
		if e.Type == "directory" && kubernetesDirectoryNames[e.Name] {
			dirs = append(dirs, e)
		}
	}
	if len(dirs) == 0 {
		return []inventory.KustomizeOverlay{}, "", false
	}
	sort.Slice(dirs, func(i, j int) bool { return dirs[i].Path < dirs[j].Path })

	candidates, walkErr := kustomizationCandidates(ctx, client, p, dirs)
	if walkErr != nil && errors.Is(walkErr, gitlab.ErrAuthentication) {
		return []inventory.KustomizeOverlay{}, describeError(walkErr), true
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].Path < candidates[j].Path })

	var found []inventory.KustomizeOverlay
	var firstErr error
	for _, c := range candidates {
		files, err := resolveKustomizationFiles(ctx, client, p, c.Path)
		if err != nil {
			if errors.Is(err, gitlab.ErrAuthentication) {
				return found, describeError(err), true
			}
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		resources, err := detect.RenderKustomization(c.Path, files)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		found = append(found, inventory.KustomizeOverlay{Path: c.Path, Resources: resources})
	}

	// A candidate-level failure is more specific/relevant than an
	// earlier, unrelated directory-listing failure, same priority
	// analyzeKubernetesManifests gives a fetch failure over a walk
	// failure.
	if len(found) == 0 {
		if firstErr != nil {
			return []inventory.KustomizeOverlay{}, describeError(firstErr), false
		}
		if walkErr != nil {
			return []inventory.KustomizeOverlay{}, describeError(walkErr), false
		}
	}
	if found == nil {
		found = []inventory.KustomizeOverlay{}
	}
	if walkErr != nil {
		return found, describeError(walkErr), false
	}
	return found, "", false
}

// directoryPaths returns the directory entries from entries, excluding
// well-known dependency-vendoring directories (skippedDirectoryNames)
// and sorted by path. Sorting matters beyond cosmetics: the fallback
// walk stops at the first evidence it finds, and GitLab's tree API
// documents no guaranteed stable order - without a deterministic visit
// order, which of two sibling directories' evidence "wins" could vary
// between runs of an unchanged repository, violating this schema's
// determinism guarantee.
func directoryPaths(entries []inventory.Entry) []string {
	var dirs []string
	for _, e := range entries {
		if e.Type != "directory" {
			continue
		}
		if skippedDirectoryNames[e.Name] {
			continue
		}
		dirs = append(dirs, e.Path)
	}
	sort.Strings(dirs)
	return dirs
}

func mapRepository(p gitlab.Project) inventory.Repository {
	return inventory.Repository{
		Provider:          "gitlab",
		ProviderID:        strconv.Itoa(p.ID),
		Name:              p.Name,
		PathWithNamespace: p.PathWithNamespace,
		DefaultBranch:     p.DefaultBranch,
		WebURL:            p.WebURL,
		Archived:          p.Archived,
		LastActivityAt:    p.LastActivityAt,
	}
}

// fetchStructure returns the top-level repository structure for p. A
// project with no default branch has no commits yet - that's a fact
// (an empty repository), not a collection failure, so it's reported
// directly as an empty entry list without ever calling the API. The
// raw error (if any) is returned uninterpreted so the caller can decide
// how to classify and react to it (e.g. Run's auth-failure short-circuit).
func fetchStructure(ctx context.Context, client *gitlab.Client, p gitlab.Project) ([]inventory.Entry, error) {
	if p.DefaultBranch == "" {
		return []inventory.Entry{}, nil
	}

	tree, err := client.ListTree(ctx, p.ID, p.DefaultBranch, "")
	if err != nil {
		return []inventory.Entry{}, err
	}
	return mapEntries(tree), nil
}

func mapEntries(tree []gitlab.TreeEntry) []inventory.Entry {
	entries := make([]inventory.Entry, len(tree))
	for i, e := range tree {
		entries[i] = mapEntry(e)
	}
	return entries
}

func mapEntry(e gitlab.TreeEntry) inventory.Entry {
	return inventory.Entry{
		Name: e.Name,
		Path: e.Path,
		Type: mapEntryType(e.Type),
	}
}

// mapEntryType normalizes GitLab's tree entry type to a provider-agnostic
// one. Unrecognized values are passed through verbatim rather than
// dropped, so future GitLab entry types still surface as evidence
// instead of being silently lost.
func mapEntryType(t string) string {
	switch t {
	case "tree":
		return "directory"
	case "blob":
		return "file"
	case "commit":
		return "submodule"
	default:
		return t
	}
}

// describeError turns a provider error into a message safe to include in
// the inventory document. The gitlab client already guarantees its errors
// never contain the access token, so this only adds classification.
//
// Only the APIError case needs a "gitlab: " prefix added here - every
// other error gitlab.Client can return (including the generic default
// case) already self-identifies with that prefix, so adding it again
// here would double it up.
func describeError(err error) string {
	switch {
	case errors.Is(err, gitlab.ErrAuthentication):
		return "gitlab: authentication failed; verify the access token and its read_api scope"
	default:
		var apiErr *gitlab.APIError
		if errors.As(err, &apiErr) {
			return "gitlab: " + apiErr.Error()
		}
		return err.Error()
	}
}
