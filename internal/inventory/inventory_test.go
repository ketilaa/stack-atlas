package inventory_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/ketilaa/stack-atlas/internal/inventory"
)

func TestNewDocument_SetsMetadata(t *testing.T) {
	collectedAt := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	repos := []inventory.Repository{
		{Provider: "gitlab", ProviderID: "2", Name: "beta"},
		{Provider: "gitlab", ProviderID: "1", Name: "alpha"},
	}

	doc := inventory.NewDocument("gitlab", "https://gitlab.example.com", collectedAt, repos, nil)

	if doc.SchemaVersion == "" {
		t.Error("SchemaVersion must be set")
	}
	if doc.Provider != "gitlab" {
		t.Errorf("Provider = %q, want gitlab", doc.Provider)
	}
	if doc.InstanceURL != "https://gitlab.example.com" {
		t.Errorf("InstanceURL = %q, want https://gitlab.example.com", doc.InstanceURL)
	}
	if doc.CollectedAt != "2026-01-15T12:00:00Z" {
		t.Errorf("CollectedAt = %q, want RFC3339 UTC timestamp", doc.CollectedAt)
	}
	if doc.Status != inventory.StatusSuccess {
		t.Errorf("Status = %q, want success", doc.Status)
	}
	if len(doc.Errors) != 0 {
		t.Errorf("Errors = %v, want empty", doc.Errors)
	}
}

func TestNewDocument_SortsRepositoriesForDeterminism(t *testing.T) {
	repos := []inventory.Repository{
		{Provider: "gitlab", ProviderID: "30", Name: "c"},
		{Provider: "gitlab", ProviderID: "5", Name: "a"},
		{Provider: "gitlab", ProviderID: "100", Name: "b"},
	}

	doc := inventory.NewDocument("gitlab", "https://gitlab.example.com", time.Now(), repos, nil)

	got := []string{doc.Repositories[0].ProviderID, doc.Repositories[1].ProviderID, doc.Repositories[2].ProviderID}
	want := []string{"5", "30", "100"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("Repositories[%d].ProviderID = %q, want %q (order: %v)", i, got[i], want[i], got)
		}
	}
}

func TestNewDocument_SortsTopLevelEntriesForDeterminism(t *testing.T) {
	repos := []inventory.Repository{
		{
			Provider:   "gitlab",
			ProviderID: "1",
			Name:       "example",
			TopLevelEntries: []inventory.Entry{
				{Name: "go.mod", Path: "go.mod", Type: "file"},
				{Name: "README.md", Path: "README.md", Type: "file"},
				{Name: "cmd", Path: "cmd", Type: "directory"},
			},
		},
	}

	doc := inventory.NewDocument("gitlab", "https://gitlab.example.com", time.Now(), repos, nil)

	got := make([]string, len(doc.Repositories[0].TopLevelEntries))
	for i, e := range doc.Repositories[0].TopLevelEntries {
		got[i] = e.Path
	}
	want := []string{"README.md", "cmd", "go.mod"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("TopLevelEntries order = %v, want %v (sorted by path)", got, want)
			break
		}
	}
}

func TestNewDocument_WithErrorsReportsFailedStatus(t *testing.T) {
	doc := inventory.NewDocument("gitlab", "https://gitlab.example.com", time.Now(), nil, []string{"gitlab: authentication failed"})

	if doc.Status != inventory.StatusFailed {
		t.Errorf("Status = %q, want failed", doc.Status)
	}
	if len(doc.Errors) != 1 {
		t.Fatalf("got %d errors, want 1", len(doc.Errors))
	}
}

func TestNewDocument_NilRepositoriesMarshalAsEmptyArray(t *testing.T) {
	doc := inventory.NewDocument("gitlab", "https://gitlab.example.com", time.Now(), nil, nil)

	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("Marshal() returned error: %v", err)
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(out, &raw); err != nil {
		t.Fatalf("Unmarshal() returned error: %v", err)
	}
	if string(raw["repositories"]) != "[]" {
		t.Errorf(`repositories = %s, want []`, raw["repositories"])
	}
}

func TestDocument_JSONFieldNames(t *testing.T) {
	doc := inventory.NewDocument("gitlab", "https://gitlab.example.com", time.Now(), []inventory.Repository{
		{
			Provider:          "gitlab",
			ProviderID:        "42",
			Name:              "example",
			PathWithNamespace: "group/example",
			DefaultBranch:     "main",
			WebURL:            "https://gitlab.example.com/group/example",
			Archived:          false,
			LastActivityAt:    "2026-01-01T00:00:00Z",
		},
	}, nil)

	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("Marshal() returned error: %v", err)
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(out, &raw); err != nil {
		t.Fatalf("Unmarshal() returned error: %v", err)
	}

	for _, field := range []string{"schema_version", "provider", "instance_url", "collected_at", "status", "repositories"} {
		if _, ok := raw[field]; !ok {
			t.Errorf("expected top-level field %q in JSON output", field)
		}
	}

	var repos []map[string]json.RawMessage
	if err := json.Unmarshal(raw["repositories"], &repos); err != nil {
		t.Fatalf("Unmarshal(repositories) returned error: %v", err)
	}
	for _, field := range []string{"provider", "provider_id", "name", "path_with_namespace", "default_branch", "web_url", "archived", "last_activity_at", "top_level_entries"} {
		if _, ok := repos[0][field]; !ok {
			t.Errorf("expected repository field %q in JSON output", field)
		}
	}
}

func TestDocument_NilTopLevelEntriesMarshalAsEmptyArray(t *testing.T) {
	doc := inventory.NewDocument("gitlab", "https://gitlab.example.com", time.Now(), []inventory.Repository{
		{Provider: "gitlab", ProviderID: "1", Name: "example"},
	}, nil)

	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("Marshal() returned error: %v", err)
	}

	var raw struct {
		Repositories []map[string]json.RawMessage `json:"repositories"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		t.Fatalf("Unmarshal() returned error: %v", err)
	}
	if string(raw.Repositories[0]["top_level_entries"]) != "[]" {
		t.Errorf(`top_level_entries = %s, want []`, raw.Repositories[0]["top_level_entries"])
	}
}

func TestDocument_StructureErrorOmittedWhenEmpty(t *testing.T) {
	doc := inventory.NewDocument("gitlab", "https://gitlab.example.com", time.Now(), []inventory.Repository{
		{Provider: "gitlab", ProviderID: "1", Name: "ok", StructureError: ""},
		{Provider: "gitlab", ProviderID: "2", Name: "broken", StructureError: "gitlab API request failed with status 404"},
	}, nil)

	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("Marshal() returned error: %v", err)
	}

	var raw struct {
		Repositories []map[string]json.RawMessage `json:"repositories"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		t.Fatalf("Unmarshal() returned error: %v", err)
	}
	if _, ok := raw.Repositories[0]["structure_error"]; ok {
		t.Errorf("structure_error present for a repository with no error: %s", raw.Repositories[0]["structure_error"])
	}
	if string(raw.Repositories[1]["structure_error"]) != `"gitlab API request failed with status 404"` {
		t.Errorf("structure_error = %s, want the error message quoted", raw.Repositories[1]["structure_error"])
	}
}

func TestEntry_JSONFieldNames(t *testing.T) {
	doc := inventory.NewDocument("gitlab", "https://gitlab.example.com", time.Now(), []inventory.Repository{
		{
			Provider:   "gitlab",
			ProviderID: "1",
			Name:       "example",
			TopLevelEntries: []inventory.Entry{
				{Name: "cmd", Path: "cmd", Type: "directory"},
			},
		},
	}, nil)

	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("Marshal() returned error: %v", err)
	}

	var raw struct {
		Repositories []struct {
			TopLevelEntries []map[string]json.RawMessage `json:"top_level_entries"`
		} `json:"repositories"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		t.Fatalf("Unmarshal() returned error: %v", err)
	}

	entry := raw.Repositories[0].TopLevelEntries[0]
	for _, field := range []string{"name", "path", "type"} {
		if _, ok := entry[field]; !ok {
			t.Errorf("expected entry field %q in JSON output", field)
		}
	}
}

func TestEcosystem_JSONFieldNames(t *testing.T) {
	doc := inventory.NewDocument("gitlab", "https://gitlab.example.com", time.Now(), []inventory.Repository{
		{
			Provider:   "gitlab",
			ProviderID: "1",
			Name:       "example",
			Ecosystems: []inventory.Ecosystem{
				{Name: "go", Evidence: []string{"go.mod"}},
			},
		},
	}, nil)

	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("Marshal() returned error: %v", err)
	}

	var raw struct {
		Repositories []struct {
			Ecosystems []map[string]json.RawMessage `json:"ecosystems"`
		} `json:"repositories"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		t.Fatalf("Unmarshal() returned error: %v", err)
	}

	eco := raw.Repositories[0].Ecosystems[0]
	for _, field := range []string{"name", "evidence"} {
		if _, ok := eco[field]; !ok {
			t.Errorf("expected ecosystem field %q in JSON output", field)
		}
	}
}

func TestDocument_NilEcosystemsMarshalAsEmptyArray(t *testing.T) {
	doc := inventory.NewDocument("gitlab", "https://gitlab.example.com", time.Now(), []inventory.Repository{
		{Provider: "gitlab", ProviderID: "1", Name: "example"},
	}, nil)

	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("Marshal() returned error: %v", err)
	}

	var raw struct {
		Repositories []map[string]json.RawMessage `json:"repositories"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		t.Fatalf("Unmarshal() returned error: %v", err)
	}
	if string(raw.Repositories[0]["ecosystems"]) != "[]" {
		t.Errorf(`ecosystems = %s, want []`, raw.Repositories[0]["ecosystems"])
	}
}

func TestDocument_EcosystemDetectionErrorOmittedWhenEmpty(t *testing.T) {
	doc := inventory.NewDocument("gitlab", "https://gitlab.example.com", time.Now(), []inventory.Repository{
		{Provider: "gitlab", ProviderID: "1", Name: "ok", EcosystemDetectionError: ""},
		{Provider: "gitlab", ProviderID: "2", Name: "broken", EcosystemDetectionError: "gitlab: authentication failed"},
	}, nil)

	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("Marshal() returned error: %v", err)
	}

	var raw struct {
		Repositories []map[string]json.RawMessage `json:"repositories"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		t.Fatalf("Unmarshal() returned error: %v", err)
	}
	if _, ok := raw.Repositories[0]["ecosystem_detection_error"]; ok {
		t.Errorf("ecosystem_detection_error present for a repository with no error: %s", raw.Repositories[0]["ecosystem_detection_error"])
	}
	if string(raw.Repositories[1]["ecosystem_detection_error"]) != `"gitlab: authentication failed"` {
		t.Errorf("ecosystem_detection_error = %s, want the error message quoted", raw.Repositories[1]["ecosystem_detection_error"])
	}
}

func TestNewDocument_SortsEcosystemsAndEvidenceForDeterminism(t *testing.T) {
	repos := []inventory.Repository{
		{
			Provider:   "gitlab",
			ProviderID: "1",
			Name:       "example",
			Ecosystems: []inventory.Ecosystem{
				{Name: "python", Evidence: []string{"requirements.txt"}},
				{Name: "go", Evidence: []string{"backend/go.mod", "go.mod"}},
			},
		},
	}

	doc := inventory.NewDocument("gitlab", "https://gitlab.example.com", time.Now(), repos, nil)

	eco := doc.Repositories[0].Ecosystems
	if len(eco) != 2 || eco[0].Name != "go" || eco[1].Name != "python" {
		t.Fatalf("Ecosystems order = %+v, want [go, python]", eco)
	}
	if eco[0].Evidence[0] != "backend/go.mod" || eco[0].Evidence[1] != "go.mod" {
		t.Errorf("go Evidence order = %v, want [backend/go.mod, go.mod]", eco[0].Evidence)
	}
}

func TestDockerfile_JSONFieldNames(t *testing.T) {
	doc := inventory.NewDocument("gitlab", "https://gitlab.example.com", time.Now(), []inventory.Repository{
		{
			Provider:   "gitlab",
			ProviderID: "1",
			Name:       "example",
			Dockerfiles: []inventory.Dockerfile{
				{
					Path:         "Dockerfile",
					Stages:       []inventory.DockerfileStage{{Name: "builder", BaseImage: "golang:1.25"}},
					ExposedPorts: []string{"8080"},
				},
			},
		},
	}, nil)

	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("Marshal() returned error: %v", err)
	}

	var raw struct {
		Repositories []struct {
			Dockerfiles []map[string]json.RawMessage `json:"dockerfiles"`
		} `json:"repositories"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		t.Fatalf("Unmarshal() returned error: %v", err)
	}

	df := raw.Repositories[0].Dockerfiles[0]
	for _, field := range []string{"path", "stages", "exposed_ports"} {
		if _, ok := df[field]; !ok {
			t.Errorf("expected dockerfile field %q in JSON output", field)
		}
	}

	var stages []map[string]json.RawMessage
	if err := json.Unmarshal(df["stages"], &stages); err != nil {
		t.Fatalf("Unmarshal(stages) returned error: %v", err)
	}
	for _, field := range []string{"name", "base_image"} {
		if _, ok := stages[0][field]; !ok {
			t.Errorf("expected stage field %q in JSON output", field)
		}
	}
}

func TestDocument_NilDockerfilesMarshalAsEmptyArray(t *testing.T) {
	doc := inventory.NewDocument("gitlab", "https://gitlab.example.com", time.Now(), []inventory.Repository{
		{Provider: "gitlab", ProviderID: "1", Name: "example"},
	}, nil)

	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("Marshal() returned error: %v", err)
	}

	var raw struct {
		Repositories []map[string]json.RawMessage `json:"repositories"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		t.Fatalf("Unmarshal() returned error: %v", err)
	}
	if string(raw.Repositories[0]["dockerfiles"]) != "[]" {
		t.Errorf(`dockerfiles = %s, want []`, raw.Repositories[0]["dockerfiles"])
	}
}

func TestDocument_DockerfileAnalysisErrorOmittedWhenEmpty(t *testing.T) {
	doc := inventory.NewDocument("gitlab", "https://gitlab.example.com", time.Now(), []inventory.Repository{
		{Provider: "gitlab", ProviderID: "1", Name: "ok", DockerfileAnalysisError: ""},
		{Provider: "gitlab", ProviderID: "2", Name: "broken", DockerfileAnalysisError: "gitlab: API request failed with status 404"},
	}, nil)

	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("Marshal() returned error: %v", err)
	}

	var raw struct {
		Repositories []map[string]json.RawMessage `json:"repositories"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		t.Fatalf("Unmarshal() returned error: %v", err)
	}
	if _, ok := raw.Repositories[0]["dockerfile_analysis_error"]; ok {
		t.Errorf("dockerfile_analysis_error present for a repository with no error: %s", raw.Repositories[0]["dockerfile_analysis_error"])
	}
	if string(raw.Repositories[1]["dockerfile_analysis_error"]) != `"gitlab: API request failed with status 404"` {
		t.Errorf("dockerfile_analysis_error = %s, want the error message quoted", raw.Repositories[1]["dockerfile_analysis_error"])
	}
}

func TestNewDocument_DockerfilesSortedByPathButStagesPreserveOrder(t *testing.T) {
	repos := []inventory.Repository{
		{
			Provider:   "gitlab",
			ProviderID: "1",
			Name:       "example",
			Dockerfiles: []inventory.Dockerfile{
				{
					Path: "backend/Dockerfile",
					Stages: []inventory.DockerfileStage{
						{Name: "final", BaseImage: "nginx:1.27"},
						{Name: "builder", BaseImage: "node:20"},
					},
				},
				{Path: "Dockerfile"},
			},
		},
	}

	doc := inventory.NewDocument("gitlab", "https://gitlab.example.com", time.Now(), repos, nil)

	df := doc.Repositories[0].Dockerfiles
	if len(df) != 2 || df[0].Path != "Dockerfile" || df[1].Path != "backend/Dockerfile" {
		t.Fatalf("Dockerfiles order = %+v, want sorted by path", df)
	}
	// Stage order within a Dockerfile must NOT be reordered - it reflects
	// the build sequence, which is itself meaningful.
	stages := df[1].Stages
	if len(stages) != 2 || stages[0].Name != "final" || stages[1].Name != "builder" {
		t.Errorf("Stages order = %+v, want preserved as given (not sorted)", stages)
	}
}

func TestKubernetesManifest_JSONFieldNames(t *testing.T) {
	doc := inventory.NewDocument("gitlab", "https://gitlab.example.com", time.Now(), []inventory.Repository{
		{
			Provider:   "gitlab",
			ProviderID: "1",
			Name:       "example",
			KubernetesManifests: []inventory.KubernetesManifest{
				{
					Path: "kubernetes/deployment.yaml",
					Resources: []inventory.KubernetesResource{
						{APIVersion: "apps/v1", Kind: "Deployment", Name: "api", Namespace: "default", Images: []string{"nginx:1.27"}},
					},
				},
			},
		},
	}, nil)

	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("Marshal() returned error: %v", err)
	}

	var raw struct {
		Repositories []struct {
			KubernetesManifests []map[string]json.RawMessage `json:"kubernetes_manifests"`
		} `json:"repositories"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		t.Fatalf("Unmarshal() returned error: %v", err)
	}

	km := raw.Repositories[0].KubernetesManifests[0]
	for _, field := range []string{"path", "resources"} {
		if _, ok := km[field]; !ok {
			t.Errorf("expected kubernetes manifest field %q in JSON output", field)
		}
	}

	var resources []map[string]json.RawMessage
	if err := json.Unmarshal(km["resources"], &resources); err != nil {
		t.Fatalf("Unmarshal(resources) returned error: %v", err)
	}
	for _, field := range []string{"api_version", "kind", "name", "namespace", "images"} {
		if _, ok := resources[0][field]; !ok {
			t.Errorf("expected resource field %q in JSON output", field)
		}
	}
}

func TestDocument_NilKubernetesManifestsMarshalAsEmptyArray(t *testing.T) {
	doc := inventory.NewDocument("gitlab", "https://gitlab.example.com", time.Now(), []inventory.Repository{
		{Provider: "gitlab", ProviderID: "1", Name: "example"},
	}, nil)

	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("Marshal() returned error: %v", err)
	}

	var raw struct {
		Repositories []map[string]json.RawMessage `json:"repositories"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		t.Fatalf("Unmarshal() returned error: %v", err)
	}
	if string(raw.Repositories[0]["kubernetes_manifests"]) != "[]" {
		t.Errorf(`kubernetes_manifests = %s, want []`, raw.Repositories[0]["kubernetes_manifests"])
	}
}

func TestDocument_KubernetesAnalysisErrorOmittedWhenEmpty(t *testing.T) {
	doc := inventory.NewDocument("gitlab", "https://gitlab.example.com", time.Now(), []inventory.Repository{
		{Provider: "gitlab", ProviderID: "1", Name: "ok", KubernetesAnalysisError: ""},
		{Provider: "gitlab", ProviderID: "2", Name: "broken", KubernetesAnalysisError: "gitlab: API request failed with status 404"},
	}, nil)

	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("Marshal() returned error: %v", err)
	}

	var raw struct {
		Repositories []map[string]json.RawMessage `json:"repositories"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		t.Fatalf("Unmarshal() returned error: %v", err)
	}
	if _, ok := raw.Repositories[0]["kubernetes_analysis_error"]; ok {
		t.Errorf("kubernetes_analysis_error present for a repository with no error: %s", raw.Repositories[0]["kubernetes_analysis_error"])
	}
	if string(raw.Repositories[1]["kubernetes_analysis_error"]) != `"gitlab: API request failed with status 404"` {
		t.Errorf("kubernetes_analysis_error = %s, want the error message quoted", raw.Repositories[1]["kubernetes_analysis_error"])
	}
}

func TestNewDocument_KubernetesManifestsSortedButResourceOrderAndImagesHandledCorrectly(t *testing.T) {
	repos := []inventory.Repository{
		{
			Provider:   "gitlab",
			ProviderID: "1",
			Name:       "example",
			KubernetesManifests: []inventory.KubernetesManifest{
				{
					Path: "kubernetes/b.yaml",
					Resources: []inventory.KubernetesResource{
						{Kind: "Service", Name: "svc"},
						{Kind: "Deployment", Name: "api", Images: []string{"nginx:1.27", "busybox:1.36"}},
					},
				},
				{Path: "kubernetes/a.yaml"},
			},
		},
	}

	doc := inventory.NewDocument("gitlab", "https://gitlab.example.com", time.Now(), repos, nil)

	km := doc.Repositories[0].KubernetesManifests
	if len(km) != 2 || km[0].Path != "kubernetes/a.yaml" || km[1].Path != "kubernetes/b.yaml" {
		t.Fatalf("KubernetesManifests order = %+v, want sorted by path", km)
	}

	// Resource order within a manifest must NOT be reordered - it
	// reflects the multi-document YAML file's own order.
	resources := km[1].Resources
	if len(resources) != 2 || resources[0].Name != "svc" || resources[1].Name != "api" {
		t.Errorf("Resources order = %+v, want preserved as given (not sorted)", resources)
	}

	// Images have no meaningful order of their own, unlike resources -
	// sorted for determinism.
	images := resources[1].Images
	if len(images) != 2 || images[0] != "busybox:1.36" || images[1] != "nginx:1.27" {
		t.Errorf("Images order = %v, want sorted", images)
	}
}
