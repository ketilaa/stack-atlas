package detect_test

import (
	"reflect"
	"testing"

	"github.com/ketilaa/stack-atlas/internal/detect"
)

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
