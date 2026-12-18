package discovery_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ketilaa/stack-atlas/internal/discovery"
	"github.com/ketilaa/stack-atlas/internal/inventory"
	"github.com/ketilaa/stack-atlas/internal/provider/gitlab"
)

// extractRawFilePath pulls the decoded repository-relative file path
// out of a GetRawFile request's URL (".../repository/files/<path>/raw"),
// so tests can key file content by the same plain path used elsewhere
// in this codebase rather than by the URL's own escaping.
func extractRawFilePath(urlPath string) string {
	const prefix = "/repository/files/"
	i := strings.Index(urlPath, prefix)
	if i < 0 {
		return ""
	}
	rest := urlPath[i+len(prefix):]
	return strings.TrimSuffix(rest, "/raw")
}

// newKustomizeTestServer serves one GitLab project ("alpha") whose
// repository tree and raw-file content are exactly what tree/files
// specify - tree keyed by the "path" query param (as GitLab's own
// /repository/tree endpoint is), files keyed by plain repository path.
// A tree lookup for a path not present in tree fails the test
// immediately, since every test below enumerates every directory it
// expects the resolver to visit.
func newKustomizeTestServer(t *testing.T, tree map[string]string, files map[string][]byte) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/repository/files/"):
			p := extractRawFilePath(r.URL.Path)
			content, ok := files[p]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusOK)
			w.Write(content)
		case strings.Contains(r.URL.Path, "/repository/tree"):
			path := r.URL.Query().Get("path")
			body, ok := tree[path]
			if !ok {
				t.Errorf("unexpected tree request for path %q", path)
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(body))
		default:
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
				{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
			})))
		}
	}))
}

const simpleDeploymentYAML = `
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
`

func TestRun_RendersKustomizationWithJSONResourceFile(t *testing.T) {
	// Kustomize accepts JSON-formatted resource files, not just YAML -
	// a resources: entry ending in .json must be fetched as a plain
	// file, not mistaken for a directory reference to a nested base.
	server := newKustomizeTestServer(t,
		map[string]string{
			"":           `[{"id":"a","name":"kubernetes","type":"tree","path":"kubernetes"}]`,
			"kubernetes": `[{"id":"b","name":"kustomization.yaml","type":"blob","path":"kubernetes/kustomization.yaml"},{"id":"c","name":"deployment.json","type":"blob","path":"kubernetes/deployment.json"}]`,
		},
		map[string][]byte{
			"kubernetes/kustomization.yaml": []byte("resources:\n- deployment.json\n"),
			"kubernetes/deployment.json":    []byte(`{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"api"}}`),
		},
	)
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	repo := doc.Repositories[0]
	if repo.KustomizeAnalysisError != "" {
		t.Fatalf("KustomizeAnalysisError = %q, want empty - deployment.json is a valid resource file, not a directory", repo.KustomizeAnalysisError)
	}
	if len(repo.KustomizeOverlays) != 1 || len(repo.KustomizeOverlays[0].Resources) != 1 || repo.KustomizeOverlays[0].Resources[0].Name != "api" {
		t.Fatalf("KustomizeOverlays = %+v, want a single Deployment/api rendered from the JSON resource file", repo.KustomizeOverlays)
	}
}

func TestRun_RendersKustomizationWithSingleBaseResource(t *testing.T) {
	server := newKustomizeTestServer(t,
		map[string]string{
			"":           `[{"id":"a","name":"kubernetes","type":"tree","path":"kubernetes"}]`,
			"kubernetes": `[{"id":"b","name":"kustomization.yaml","type":"blob","path":"kubernetes/kustomization.yaml"},{"id":"c","name":"deployment.yaml","type":"blob","path":"kubernetes/deployment.yaml"}]`,
		},
		map[string][]byte{
			"kubernetes/kustomization.yaml": []byte("resources:\n- deployment.yaml\n"),
			"kubernetes/deployment.yaml":    []byte(simpleDeploymentYAML),
		},
	)
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	repo := doc.Repositories[0]
	if repo.KustomizeAnalysisError != "" {
		t.Fatalf("KustomizeAnalysisError = %q, want empty", repo.KustomizeAnalysisError)
	}
	if len(repo.KustomizeOverlays) != 1 || repo.KustomizeOverlays[0].Path != "kubernetes/kustomization.yaml" {
		t.Fatalf("KustomizeOverlays = %+v, want a single kubernetes/kustomization.yaml overlay", repo.KustomizeOverlays)
	}
	resources := repo.KustomizeOverlays[0].Resources
	if len(resources) != 1 || resources[0].Kind != "Deployment" || resources[0].Name != "api" {
		t.Fatalf("Resources = %+v, want a single Deployment/api", resources)
	}
	if len(resources[0].Images) != 1 || resources[0].Images[0] != "myapp:1.0.0" {
		t.Errorf("Images = %v, want [myapp:1.0.0]", resources[0].Images)
	}
	if len(resources[0].SourcePaths) == 0 {
		t.Error("SourcePaths is empty")
	}
}

func TestRun_RendersKustomizationPatchResolvesImageTag(t *testing.T) {
	server := newKustomizeTestServer(t,
		map[string]string{
			"":                               `[{"id":"a","name":"kubernetes","type":"tree","path":"kubernetes"}]`,
			"kubernetes":                     `[{"id":"b","name":"base","type":"tree","path":"kubernetes/base"},{"id":"c","name":"overlays","type":"tree","path":"kubernetes/overlays"}]`,
			"kubernetes/base":                `[{"id":"d","name":"kustomization.yaml","type":"blob","path":"kubernetes/base/kustomization.yaml"},{"id":"e","name":"deployment.yaml","type":"blob","path":"kubernetes/base/deployment.yaml"}]`,
			"kubernetes/overlays":            `[{"id":"f","name":"production","type":"tree","path":"kubernetes/overlays/production"}]`,
			"kubernetes/overlays/production": `[{"id":"g","name":"kustomization.yaml","type":"blob","path":"kubernetes/overlays/production/kustomization.yaml"},{"id":"h","name":"image-patch.yaml","type":"blob","path":"kubernetes/overlays/production/image-patch.yaml"}]`,
		},
		map[string][]byte{
			"kubernetes/base/kustomization.yaml": []byte("resources:\n- deployment.yaml\n"),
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
			"kubernetes/overlays/production/kustomization.yaml": []byte("resources:\n- ../../base\npatchesStrategicMerge:\n- image-patch.yaml\n"),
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
		},
	)
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	repo := doc.Repositories[0]
	if repo.KustomizeAnalysisError != "" {
		t.Fatalf("KustomizeAnalysisError = %q, want empty", repo.KustomizeAnalysisError)
	}
	// Both the base and the overlay that patches it are discovered as
	// their own independent kustomization.yaml files - see
	// inventory.KustomizeOverlay's doc comment: this slice doesn't
	// merge them into one cross-overlay fact.
	if len(repo.KustomizeOverlays) != 2 {
		t.Fatalf("got %d KustomizeOverlays, want 2 (base + overlay): %+v", len(repo.KustomizeOverlays), repo.KustomizeOverlays)
	}

	var base, overlay *inventory.KustomizeOverlay
	for i := range repo.KustomizeOverlays {
		o := &repo.KustomizeOverlays[i]
		switch o.Path {
		case "kubernetes/base/kustomization.yaml":
			base = o
		case "kubernetes/overlays/production/kustomization.yaml":
			overlay = o
		}
	}
	if base == nil || overlay == nil {
		t.Fatalf("KustomizeOverlays = %+v, want entries for both the base and the overlay", repo.KustomizeOverlays)
	}

	if len(base.Resources) != 1 || len(base.Resources[0].Images) != 1 || base.Resources[0].Images[0] != "myapp:dev" {
		t.Errorf("base.Resources = %+v, want the base's own unpatched myapp:dev", base.Resources)
	}
	if len(overlay.Resources) != 1 || len(overlay.Resources[0].Images) != 1 || overlay.Resources[0].Images[0] != "myapp:1.2.3" {
		t.Fatalf("overlay.Resources = %+v, want the patched myapp:1.2.3 - the whole point of this feature", overlay.Resources)
	}

	wantSources := map[string]bool{
		"kubernetes/base/deployment.yaml":                 true,
		"kubernetes/overlays/production/image-patch.yaml": true,
	}
	if len(overlay.Resources[0].SourcePaths) != len(wantSources) {
		t.Fatalf("overlay SourcePaths = %v, want exactly %v", overlay.Resources[0].SourcePaths, wantSources)
	}
	for _, p := range overlay.Resources[0].SourcePaths {
		if !wantSources[p] {
			t.Errorf("unexpected SourcePaths entry %q", p)
		}
	}
}

func TestRun_RendersNestedBaseOverlayChain(t *testing.T) {
	server := newKustomizeTestServer(t,
		map[string]string{
			"":                               `[{"id":"a","name":"kubernetes","type":"tree","path":"kubernetes"}]`,
			"kubernetes":                     `[{"id":"b","name":"base","type":"tree","path":"kubernetes/base"},{"id":"c","name":"overlays","type":"tree","path":"kubernetes/overlays"}]`,
			"kubernetes/base":                `[{"id":"d","name":"kustomization.yaml","type":"blob","path":"kubernetes/base/kustomization.yaml"},{"id":"e","name":"deployment.yaml","type":"blob","path":"kubernetes/base/deployment.yaml"}]`,
			"kubernetes/overlays":            `[{"id":"f","name":"staging","type":"tree","path":"kubernetes/overlays/staging"},{"id":"g","name":"production","type":"tree","path":"kubernetes/overlays/production"}]`,
			"kubernetes/overlays/staging":    `[{"id":"h","name":"kustomization.yaml","type":"blob","path":"kubernetes/overlays/staging/kustomization.yaml"}]`,
			"kubernetes/overlays/production": `[{"id":"i","name":"kustomization.yaml","type":"blob","path":"kubernetes/overlays/production/kustomization.yaml"}]`,
		},
		map[string][]byte{
			"kubernetes/base/kustomization.yaml":                []byte("resources:\n- deployment.yaml\n"),
			"kubernetes/base/deployment.yaml":                   []byte(simpleDeploymentYAML),
			"kubernetes/overlays/staging/kustomization.yaml":    []byte("resources:\n- ../../base\n"),
			"kubernetes/overlays/production/kustomization.yaml": []byte("resources:\n- ../staging\n"),
		},
	)
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	repo := doc.Repositories[0]
	if repo.KustomizeAnalysisError != "" {
		t.Fatalf("KustomizeAnalysisError = %q, want empty", repo.KustomizeAnalysisError)
	}
	if len(repo.KustomizeOverlays) != 3 {
		t.Fatalf("got %d KustomizeOverlays, want 3 (base, staging, production): %+v", len(repo.KustomizeOverlays), repo.KustomizeOverlays)
	}
	for _, o := range repo.KustomizeOverlays {
		if o.Path == "kubernetes/overlays/production/kustomization.yaml" {
			if len(o.Resources) != 1 || o.Resources[0].Name != "api" {
				t.Errorf("production overlay Resources = %+v, want a single resource named api resolved through two levels of base", o.Resources)
			}
		}
	}
}

func TestRun_KustomizeMissingReferencedFile_ReportsAnalysisErrorFailClosed(t *testing.T) {
	server := newKustomizeTestServer(t,
		map[string]string{
			"":           `[{"id":"a","name":"kubernetes","type":"tree","path":"kubernetes"}]`,
			"kubernetes": `[{"id":"b","name":"kustomization.yaml","type":"blob","path":"kubernetes/kustomization.yaml"},{"id":"c","name":"deployment.yaml","type":"blob","path":"kubernetes/deployment.yaml"}]`,
		},
		map[string][]byte{
			"kubernetes/kustomization.yaml": []byte("resources:\n- deployment.yaml\n- missing.yaml\n"),
			"kubernetes/deployment.yaml":    []byte(simpleDeploymentYAML),
		},
	)
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	repo := doc.Repositories[0]
	if repo.KustomizeAnalysisError == "" {
		t.Error("KustomizeAnalysisError is empty, want an error - missing.yaml was never fetchable")
	}
	if len(repo.KustomizeOverlays) != 0 {
		t.Errorf("KustomizeOverlays = %+v, want empty - never a partial render", repo.KustomizeOverlays)
	}
	// The plain Kubernetes manifest fact (unrelated to Kustomize
	// rendering) must be entirely unaffected by the Kustomize failure -
	// these are two independent facts about the same directory.
	if repo.KubernetesAnalysisError != "" {
		t.Errorf("KubernetesAnalysisError = %q, want empty - plain manifest parsing doesn't depend on Kustomize resolution", repo.KubernetesAnalysisError)
	}
	if len(repo.KubernetesManifests) != 1 || repo.KubernetesManifests[0].Path != "kubernetes/deployment.yaml" {
		t.Errorf("KubernetesManifests = %+v, want a single kubernetes/deployment.yaml entry - kustomization.yaml has no apiVersion/kind, so it isn't manifest evidence, independent of Kustomize resolution failing", repo.KubernetesManifests)
	}
}

func TestRun_InvalidKustomizationYAML_ReportsAnalysisError(t *testing.T) {
	server := newKustomizeTestServer(t,
		map[string]string{
			"":           `[{"id":"a","name":"kubernetes","type":"tree","path":"kubernetes"}]`,
			"kubernetes": `[{"id":"b","name":"kustomization.yaml","type":"blob","path":"kubernetes/kustomization.yaml"}]`,
		},
		map[string][]byte{
			"kubernetes/kustomization.yaml": []byte("resources: [this is not: valid: yaml: at: all"),
		},
	)
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	repo := doc.Repositories[0]
	if repo.KustomizeAnalysisError == "" {
		t.Error("KustomizeAnalysisError is empty, want an error for invalid kustomization YAML")
	}
	if len(repo.KustomizeOverlays) != 0 {
		t.Errorf("KustomizeOverlays = %+v, want empty", repo.KustomizeOverlays)
	}
}

func TestRun_RemoteBaseReference_NotRenderedNoNetworkCallAttempted(t *testing.T) {
	// The stub only ever serves GitLab endpoints - if the guard against
	// detect.IsUnsupportedReference were missing, kustomize's own
	// remote-base loader would attempt a real `git clone` of
	// github.com/example/repo, which (having no network access to a
	// real github.com in this test environment) would surface as an
	// error anyway, but for the wrong reason - so this also asserts the
	// tree/files stub was never even asked about the remote path.
	server := newKustomizeTestServer(t,
		map[string]string{
			"":           `[{"id":"a","name":"kubernetes","type":"tree","path":"kubernetes"}]`,
			"kubernetes": `[{"id":"b","name":"kustomization.yaml","type":"blob","path":"kubernetes/kustomization.yaml"}]`,
		},
		map[string][]byte{
			"kubernetes/kustomization.yaml": []byte("resources:\n- github.com/example/repo//base?ref=main\n"),
		},
	)
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	repo := doc.Repositories[0]
	if repo.KustomizeAnalysisError == "" {
		t.Error("KustomizeAnalysisError is empty, want an error - a remote reference must be rejected, not rendered")
	}
	if len(repo.KustomizeOverlays) != 0 {
		t.Errorf("KustomizeOverlays = %+v, want empty", repo.KustomizeOverlays)
	}
}

func TestRun_NoKustomizationFileReportsEmptyWithoutError(t *testing.T) {
	server := newGitLabStub(t, []gitlabProjectJSON{
		{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
	})
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	repo := doc.Repositories[0]
	if len(repo.KustomizeOverlays) != 0 {
		t.Errorf("KustomizeOverlays = %+v, want empty", repo.KustomizeOverlays)
	}
	if repo.KustomizeAnalysisError != "" {
		t.Errorf("KustomizeAnalysisError = %q, want empty - genuinely no kubernetes/k8s/openshift directory at root", repo.KustomizeAnalysisError)
	}
}

func TestRun_KustomizeAuthFailureShortCircuitsRemainingRepositories(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/repository/tree") && r.URL.Query().Get("path") == "kubernetes":
			w.WriteHeader(http.StatusUnauthorized)
		case strings.Contains(r.URL.Path, "/repository/tree"):
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`[{"id":"a","name":"kubernetes","type":"tree","path":"kubernetes"}]`))
		default:
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
				{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
				{ID: 2, Name: "beta", PathWithNamespace: "team/beta", DefaultBranch: "main"},
			})))
		}
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	if doc.Status != inventory.StatusSuccess {
		t.Fatalf("Status = %q, want success - project listing itself succeeded", doc.Status)
	}
	for _, r := range doc.Repositories {
		if r.KustomizeAnalysisError == "" {
			t.Errorf("repository %q: KustomizeAnalysisError is empty, want the auth failure recorded", r.Name)
		}
	}
	if doc.Repositories[1].StructureError == "" {
		t.Error("repo 2 StructureError is empty, want the systemic auth failure from repo 1 to have short-circuited repo 2's structure fetch too")
	}
}
