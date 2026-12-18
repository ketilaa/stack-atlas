package detect_test

import (
	"reflect"
	"testing"

	"github.com/ketilaa/stack-atlas/internal/detect"
)

func TestIsUnsupportedReference_SCPStyleWithUser(t *testing.T) {
	if !detect.IsUnsupportedReference("git@github.com:example/repo.git") {
		t.Error("git@host:path (SCP-style, the form git's own docs recommend) must be rejected")
	}
}

func TestIsUnsupportedReference_SCPStyleBareHostColon(t *testing.T) {
	if !detect.IsUnsupportedReference("github.com:example/repo.git") {
		t.Error("bare host:path (no user@, still a valid git remote spec) must be rejected")
	}
}

func TestIsUnsupportedReference_SCPStyleNoSlash(t *testing.T) {
	if !detect.IsUnsupportedReference("git.example.com:repo.git") {
		t.Error("host:repo.git with no '/' anywhere must still be rejected")
	}
}

func TestIsUnsupportedReference_GenericHostLikeFirstSegment(t *testing.T) {
	// Not one of the specifically-named hosts - the guard must not be a
	// fixed host allowlist, since kustomize's own remote-base detection
	// isn't limited to github.com/gitlab.com/bitbucket.org either.
	if !detect.IsUnsupportedReference("git.internal.example.org/team/base") {
		t.Error("a first path segment that looks like a hostname must be rejected regardless of which host")
	}
}

func TestIsUnsupportedReference_GitSuffix(t *testing.T) {
	if !detect.IsUnsupportedReference("../charts/mychart.git") {
		t.Error("a reference ending in .git must be rejected")
	}
}

func TestIsUnsupportedReference_QueryString(t *testing.T) {
	if !detect.IsUnsupportedReference("base?submodules=false") {
		t.Error("a go-getter-style query string must be rejected, not just ?ref=")
	}
}

func TestIsUnsupportedReference_PlainFilenameWithDotIsSafe(t *testing.T) {
	if detect.IsUnsupportedReference("deployment.yaml") {
		t.Error("a plain same-directory filename must never be rejected just because it has a dot in it")
	}
}

func TestIsUnsupportedReference_RelativeParentPathIsSafe(t *testing.T) {
	for _, ref := range []string{"../base", "../../base", "./base", "base", "base/deployment.yaml"} {
		if detect.IsUnsupportedReference(ref) {
			t.Errorf("IsUnsupportedReference(%q) = true, want false - an ordinary relative path within the repository", ref)
		}
	}
}

func TestKustomizationReferences_ResourcesOnly(t *testing.T) {
	content := []byte(`
resources:
- deployment.yaml
- service.yaml
`)
	resources, patchFiles, err := detect.KustomizationReferences(content)
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	want := []string{"deployment.yaml", "service.yaml"}
	if !reflect.DeepEqual(resources, want) {
		t.Errorf("resources = %v, want %v", resources, want)
	}
	if len(patchFiles) != 0 {
		t.Errorf("patchFiles = %v, want empty", patchFiles)
	}
}

func TestKustomizationReferences_PatchesStrategicMergeFilePath(t *testing.T) {
	content := []byte(`
resources:
- deployment.yaml
patchesStrategicMerge:
- patch.yaml
`)
	resources, patchFiles, err := detect.KustomizationReferences(content)
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if !reflect.DeepEqual(resources, []string{"deployment.yaml"}) {
		t.Errorf("resources = %v", resources)
	}
	if !reflect.DeepEqual(patchFiles, []string{"patch.yaml"}) {
		t.Errorf("patchFiles = %v, want [patch.yaml]", patchFiles)
	}
}

func TestKustomizationReferences_PatchesPathFieldVsInlinePatch(t *testing.T) {
	content := []byte(`
resources:
- deployment.yaml
patches:
- path: patch.yaml
- patch: |-
    - op: replace
      path: /spec/replicas
      value: 3
  target:
    kind: Deployment
`)
	_, patchFiles, err := detect.KustomizationReferences(content)
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if !reflect.DeepEqual(patchFiles, []string{"patch.yaml"}) {
		t.Errorf("patchFiles = %v, want only the file-path patch entry (inline patch contributes nothing to fetch)", patchFiles)
	}
}

func TestKustomizationReferences_InvalidYAML_ReturnsError(t *testing.T) {
	content := []byte("resources: [this is not: valid: yaml: at: all")
	_, _, err := detect.KustomizationReferences(content)
	if err == nil {
		t.Fatal("err = nil, want non-nil for invalid YAML")
	}
}

func TestKustomizationReferences_NoReferences(t *testing.T) {
	resources, patchFiles, err := detect.KustomizationReferences([]byte(`namePrefix: foo-`))
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if len(resources) != 0 || len(patchFiles) != 0 {
		t.Errorf("resources = %v, patchFiles = %v, want both empty", resources, patchFiles)
	}
}

func TestRenderKustomization_SingleBaseResourceNoPatches(t *testing.T) {
	files := map[string][]byte{
		"kubernetes/kustomization.yaml": []byte(`
resources:
- deployment.yaml
`),
		"kubernetes/deployment.yaml": []byte(`
apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
spec:
  template:
    spec:
      containers:
      - name: api
        image: myapp:1.0.0
`),
	}

	resources, err := detect.RenderKustomization("kubernetes/kustomization.yaml", files)
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if len(resources) != 1 {
		t.Fatalf("got %d resources, want 1: %+v", len(resources), resources)
	}
	r := resources[0]
	if r.Kind != "Deployment" || r.Name != "api" {
		t.Errorf("resource = %+v, want Deployment/api", r)
	}
	if len(r.Images) != 1 || r.Images[0] != "myapp:1.0.0" {
		t.Errorf("Images = %v, want [myapp:1.0.0]", r.Images)
	}
	if len(r.SourcePaths) == 0 {
		t.Fatal("SourcePaths is empty - every rendered resource must carry provenance")
	}
	t.Logf("SourcePaths = %v", r.SourcePaths)
}

func TestRenderKustomization_GeneratedResourceWithoutFileSourceIsSkipped(t *testing.T) {
	// configMapGenerator is explicitly out of scope for this slice
	// (see RenderKustomization's doc comment), but a kustomization
	// combining it with an in-scope patched resource is an extremely
	// common real-world shape - the generator's output must be
	// omitted, not take down the whole render.
	files := map[string][]byte{
		"kubernetes/kustomization.yaml": []byte(`
resources:
- deployment.yaml
configMapGenerator:
- name: app-config
  literals:
  - FOO=bar
`),
		"kubernetes/deployment.yaml": []byte(`
apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
spec:
  template:
    spec:
      containers:
      - name: api
        image: myapp:1.0.0
`),
	}

	resources, err := detect.RenderKustomization("kubernetes/kustomization.yaml", files)
	if err != nil {
		t.Fatalf("err = %v, want nil - the generated ConfigMap should be silently omitted, not fail the render", err)
	}
	if len(resources) != 1 || resources[0].Kind != "Deployment" || resources[0].Name != "api" {
		t.Fatalf("resources = %+v, want exactly the one Deployment (generated ConfigMap has no file source, so it's omitted)", resources)
	}
	if len(resources[0].SourcePaths) == 0 {
		t.Error("the Deployment's own SourcePaths must still be populated normally")
	}
}

func TestRenderKustomization_PatchesStrategicMergeOverridesImageTag(t *testing.T) {
	files := map[string][]byte{
		"kubernetes/base/kustomization.yaml": []byte(`
resources:
- deployment.yaml
`),
		"kubernetes/base/deployment.yaml": []byte(`
apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
spec:
  template:
    spec:
      containers:
      - name: api
        image: myapp:dev
`),
		"kubernetes/overlays/production/kustomization.yaml": []byte(`
resources:
- ../../base
patchesStrategicMerge:
- image-patch.yaml
`),
		"kubernetes/overlays/production/image-patch.yaml": []byte(`
apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
spec:
  template:
    spec:
      containers:
      - name: api
        image: myapp:1.2.3
`),
	}

	resources, err := detect.RenderKustomization("kubernetes/overlays/production/kustomization.yaml", files)
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if len(resources) != 1 {
		t.Fatalf("got %d resources, want 1: %+v", len(resources), resources)
	}
	r := resources[0]
	if len(r.Images) != 1 || r.Images[0] != "myapp:1.2.3" {
		t.Fatalf("Images = %v, want [myapp:1.2.3] - the overlay patch's value, not the base's myapp:dev", r.Images)
	}

	wantSources := map[string]bool{
		"kubernetes/base/deployment.yaml":                 true,
		"kubernetes/overlays/production/image-patch.yaml": true,
	}
	if len(r.SourcePaths) != len(wantSources) {
		t.Fatalf("SourcePaths = %v, want exactly %v", r.SourcePaths, wantSources)
	}
	for _, p := range r.SourcePaths {
		if !wantSources[p] {
			t.Errorf("unexpected SourcePaths entry %q", p)
		}
	}
}

func TestRenderKustomization_NestedBaseOverlayChain(t *testing.T) {
	files := map[string][]byte{
		"kubernetes/base/kustomization.yaml": []byte(`
resources:
- deployment.yaml
`),
		"kubernetes/base/deployment.yaml": []byte(`
apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
spec:
  template:
    spec:
      containers:
      - name: api
        image: myapp:dev
`),
		"kubernetes/overlays/staging/kustomization.yaml": []byte(`
resources:
- ../../base
`),
		"kubernetes/overlays/production/kustomization.yaml": []byte(`
resources:
- ../staging
`),
	}

	resources, err := detect.RenderKustomization("kubernetes/overlays/production/kustomization.yaml", files)
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if len(resources) != 1 || resources[0].Name != "api" {
		t.Fatalf("resources = %+v, want exactly one, named api", resources)
	}
	if len(resources[0].SourcePaths) == 0 {
		t.Fatal("SourcePaths is empty")
	}
}

func TestRenderKustomization_MissingReferencedFile_ReturnsErrorNotPartialResult(t *testing.T) {
	files := map[string][]byte{
		"kubernetes/kustomization.yaml": []byte(`
resources:
- deployment.yaml
- missing.yaml
`),
		"kubernetes/deployment.yaml": []byte(`
apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
`),
	}

	resources, err := detect.RenderKustomization("kubernetes/kustomization.yaml", files)
	if err == nil {
		t.Fatal("err = nil, want non-nil for a missing referenced file")
	}
	if len(resources) != 0 {
		t.Errorf("resources = %+v, want empty on failure - never a partial result", resources)
	}
}

func TestRenderKustomization_RemoteReference_RejectedWithoutAttemptingFetch(t *testing.T) {
	files := map[string][]byte{
		"kubernetes/kustomization.yaml": []byte(`
resources:
- github.com/example/repo//base?ref=main
`),
	}

	resources, err := detect.RenderKustomization("kubernetes/kustomization.yaml", files)
	if err == nil {
		t.Fatal("err = nil, want non-nil - a remote reference must be rejected, not rendered")
	}
	if len(resources) != 0 {
		t.Errorf("resources = %+v, want empty", resources)
	}
}
