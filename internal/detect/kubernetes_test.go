package detect_test

import (
	"testing"

	"github.com/ketilaa/stack-atlas/internal/detect"
)

func TestParseKubernetesManifest_SingleResourceNoContainers(t *testing.T) {
	content := []byte(`
apiVersion: v1
kind: Namespace
metadata:
  name: payments
`)
	resources := detect.ParseKubernetesManifest(content)
	if len(resources) != 1 {
		t.Fatalf("got %d resources, want 1", len(resources))
	}
	r := resources[0]
	if r.APIVersion != "v1" || r.Kind != "Namespace" || r.Name != "payments" {
		t.Errorf("resource = %+v, want v1/Namespace/payments", r)
	}
	if r.Namespace != "" {
		t.Errorf("Namespace = %q, want empty (not set in the manifest)", r.Namespace)
	}
	if len(r.Images) != 0 {
		t.Errorf("Images = %v, want empty", r.Images)
	}
}

func TestParseKubernetesManifest_DeploymentExtractsContainerImages(t *testing.T) {
	content := []byte(`
apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
  namespace: prod
spec:
  template:
    spec:
      containers:
        - name: api
          image: myregistry/api:1.2.3
        - name: sidecar
          image: envoyproxy/envoy:v1.30
      initContainers:
        - name: migrate
          image: myregistry/migrate:1.0.0
`)
	resources := detect.ParseKubernetesManifest(content)
	if len(resources) != 1 {
		t.Fatalf("got %d resources, want 1", len(resources))
	}
	r := resources[0]
	if r.Kind != "Deployment" || r.Name != "api" || r.Namespace != "prod" {
		t.Fatalf("resource = %+v, want Deployment/api/prod", r)
	}
	want := map[string]bool{"myregistry/api:1.2.3": true, "envoyproxy/envoy:v1.30": true, "myregistry/migrate:1.0.0": true}
	if len(r.Images) != len(want) {
		t.Fatalf("Images = %v, want 3 entries", r.Images)
	}
	for _, img := range r.Images {
		if !want[img] {
			t.Errorf("unexpected image %q", img)
		}
	}
}

func TestParseKubernetesManifest_CronJobNestedContainers(t *testing.T) {
	// CronJob nests its pod spec much deeper than Deployment - this
	// confirms the generic recursive extractor finds it without needing
	// a CronJob-specific path.
	content := []byte(`
apiVersion: batch/v1
kind: CronJob
metadata:
  name: nightly-report
spec:
  jobTemplate:
    spec:
      template:
        spec:
          containers:
            - name: report
              image: myregistry/report:2.0.0
`)
	resources := detect.ParseKubernetesManifest(content)
	if len(resources) != 1 || len(resources[0].Images) != 1 || resources[0].Images[0] != "myregistry/report:2.0.0" {
		t.Fatalf("resources = %+v, want a single report image found despite deep nesting", resources)
	}
}

func TestParseKubernetesManifest_MultiDocumentYAML(t *testing.T) {
	content := []byte(`
apiVersion: v1
kind: Service
metadata:
  name: api-svc
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
spec:
  template:
    spec:
      containers:
        - name: api
          image: myregistry/api:1.2.3
`)
	resources := detect.ParseKubernetesManifest(content)
	if len(resources) != 2 {
		t.Fatalf("got %d resources, want 2", len(resources))
	}
	// Order preserved - it reflects the file's own document order.
	if resources[0].Kind != "Service" || resources[0].Name != "api-svc" {
		t.Errorf("resources[0] = %+v, want Service/api-svc first", resources[0])
	}
	if resources[1].Kind != "Deployment" || resources[1].Name != "api" {
		t.Errorf("resources[1] = %+v, want Deployment/api second", resources[1])
	}
}

func TestParseKubernetesManifest_OpenShiftRoute(t *testing.T) {
	// OpenShift-specific resources use their own apiVersion/kind but
	// are otherwise ordinary documents - no special-casing needed.
	content := []byte(`
apiVersion: route.openshift.io/v1
kind: Route
metadata:
  name: api-route
`)
	resources := detect.ParseKubernetesManifest(content)
	if len(resources) != 1 || resources[0].APIVersion != "route.openshift.io/v1" || resources[0].Kind != "Route" {
		t.Fatalf("resources = %+v, want a single route.openshift.io/v1 Route", resources)
	}
}

func TestParseKubernetesManifest_IgnoresDocumentsMissingKindOrAPIVersion(t *testing.T) {
	content := []byte(`
some: value
without: kind
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: cfg
`)
	resources := detect.ParseKubernetesManifest(content)
	if len(resources) != 1 || resources[0].Name != "cfg" {
		t.Fatalf("resources = %+v, want only the valid ConfigMap document", resources)
	}
}

func TestParseKubernetesManifest_InvalidYAMLReturnsEmptyNotError(t *testing.T) {
	// Simulates a Helm template with unresolved {{ }} syntax, which
	// isn't valid standalone YAML - Helm/Kustomize is a separate,
	// later roadmap item, so this must be silently skipped, not
	// treated as a failure.
	content := []byte(`
apiVersion: v1
kind: {{ .Values.kind }}
metadata:
  name: {{ .Values.name }}
`)
	resources := detect.ParseKubernetesManifest(content)
	if resources == nil {
		t.Error("resources = nil, want an empty (non-nil) slice")
	}
	if len(resources) != 0 {
		t.Errorf("resources = %+v, want empty for unparseable content", resources)
	}
}

func TestParseKubernetesManifest_EmptyContentReturnsEmptyNotNil(t *testing.T) {
	resources := detect.ParseKubernetesManifest([]byte(""))
	if resources == nil {
		t.Error("resources = nil, want an empty (non-nil) slice")
	}
	if len(resources) != 0 {
		t.Errorf("resources = %+v, want empty", resources)
	}
}

func TestParseKubernetesManifest_DockerComposeIsNotMistakenForAResource(t *testing.T) {
	// docker-compose.yml is valid YAML but has no apiVersion/kind - a
	// sanity check that content-based filtering correctly excludes it.
	content := []byte(`
version: "3.8"
services:
  web:
    image: nginx:1.27
`)
	resources := detect.ParseKubernetesManifest(content)
	if len(resources) != 0 {
		t.Errorf("resources = %+v, want empty (this isn't a Kubernetes manifest)", resources)
	}
}
