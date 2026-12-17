package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ketilaa/stack-atlas/internal/inventory"
)

func TestRun_HelpFlagExitsZero(t *testing.T) {
	var buf bytes.Buffer
	code := run([]string{"-h"}, &buf)
	if code != 0 {
		t.Errorf("run([-h]) = %d, want 0 (output: %s)", code, buf.String())
	}
}

func TestRun_MissingConfigExitsTwo(t *testing.T) {
	t.Setenv("STACK_ATLAS_GITLAB_URL", "")
	t.Setenv("STACK_ATLAS_GITLAB_TOKEN", "")

	outPath := filepath.Join(t.TempDir(), "inventory.json")
	var buf bytes.Buffer
	code := run([]string{"-o", outPath}, &buf)
	if code != 2 {
		t.Errorf("run() = %d, want 2 (stderr: %s)", code, buf.String())
	}
	if _, err := os.Stat(outPath); err == nil {
		t.Error("expected no output file to be written on a configuration error")
	}
}

func TestRun_SuccessfulDiscoveryWritesInventory(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != "test-token" {
			t.Errorf("PRIVATE-TOKEN header = %q, want test-token", r.Header.Get("PRIVATE-TOKEN"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if strings.Contains(r.URL.Path, "/repository/tree") {
			w.Write([]byte(`[{"id":"a","name":"README.md","type":"blob","path":"README.md"}]`))
			return
		}
		w.Write([]byte(`[{"id":1,"name":"demo","path_with_namespace":"group/demo","default_branch":"main","web_url":"https://example.invalid/group/demo","archived":false,"last_activity_at":"2026-01-01T00:00:00Z"}]`))
	}))
	defer server.Close()

	t.Setenv("STACK_ATLAS_GITLAB_URL", server.URL)
	t.Setenv("STACK_ATLAS_GITLAB_TOKEN", "test-token")

	outPath := filepath.Join(t.TempDir(), "inventory.json")
	var buf bytes.Buffer
	code := run([]string{"-o", outPath}, &buf)
	if code != 0 {
		t.Fatalf("run() = %d, want 0 (stderr: %s)", code, buf.String())
	}

	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("reading output file: %v", err)
	}
	var doc inventory.Document
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}
	if doc.Status != inventory.StatusSuccess {
		t.Errorf("Status = %q, want success", doc.Status)
	}
	if len(doc.Repositories) != 1 || doc.Repositories[0].Name != "demo" {
		t.Errorf("Repositories = %+v, want a single 'demo' repository", doc.Repositories)
	}
	if len(doc.Repositories[0].TopLevelEntries) != 1 || doc.Repositories[0].TopLevelEntries[0].Name != "README.md" {
		t.Errorf("TopLevelEntries = %+v, want a single README.md entry", doc.Repositories[0].TopLevelEntries)
	}
}

func TestRun_SummaryMentionsStructureErrorCount(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "/repository/tree") {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`[{"id":1,"name":"demo","path_with_namespace":"group/demo","default_branch":"main"}]`))
	}))
	defer server.Close()

	t.Setenv("STACK_ATLAS_GITLAB_URL", server.URL)
	t.Setenv("STACK_ATLAS_GITLAB_TOKEN", "test-token")

	outPath := filepath.Join(t.TempDir(), "inventory.json")
	var buf bytes.Buffer
	code := run([]string{"-o", outPath}, &buf)
	if code != 0 {
		t.Fatalf("run() = %d, want 0 (a per-repo structure error must not fail the run; stderr: %s)", code, buf.String())
	}
	if !strings.Contains(buf.String(), "1 with structure errors") {
		t.Errorf("stderr = %q, want it to mention the structure-error count", buf.String())
	}
}

func TestRun_SummaryMentionsEcosystemDetectionErrorCount(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "/repository/tree") {
			if r.URL.Query().Get("path") == "" {
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"a","name":"backend","type":"tree","path":"backend"}]`))
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`[{"id":1,"name":"demo","path_with_namespace":"group/demo","default_branch":"main"}]`))
	}))
	defer server.Close()

	t.Setenv("STACK_ATLAS_GITLAB_URL", server.URL)
	t.Setenv("STACK_ATLAS_GITLAB_TOKEN", "test-token")

	outPath := filepath.Join(t.TempDir(), "inventory.json")
	var buf bytes.Buffer
	code := run([]string{"-o", outPath}, &buf)
	if code != 0 {
		t.Fatalf("run() = %d, want 0 (a per-repo ecosystem-detection error must not fail the run; stderr: %s)", code, buf.String())
	}
	if !strings.Contains(buf.String(), "1 with ecosystem detection errors") {
		t.Errorf("stderr = %q, want it to mention the ecosystem-detection-error count", buf.String())
	}
}

func TestRun_SummaryMentionsDockerfileAnalysisErrorCount(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/repository/files/"):
			w.WriteHeader(http.StatusInternalServerError)
		case strings.Contains(r.URL.Path, "/repository/tree"):
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`[{"id":"a","name":"Dockerfile","type":"blob","path":"Dockerfile"}]`))
		default:
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`[{"id":1,"name":"demo","path_with_namespace":"group/demo","default_branch":"main"}]`))
		}
	}))
	defer server.Close()

	t.Setenv("STACK_ATLAS_GITLAB_URL", server.URL)
	t.Setenv("STACK_ATLAS_GITLAB_TOKEN", "test-token")

	outPath := filepath.Join(t.TempDir(), "inventory.json")
	var buf bytes.Buffer
	code := run([]string{"-o", outPath}, &buf)
	if code != 0 {
		t.Fatalf("run() = %d, want 0 (a per-repo Dockerfile-analysis error must not fail the run; stderr: %s)", code, buf.String())
	}
	if !strings.Contains(buf.String(), "1 with dockerfile analysis errors") {
		t.Errorf("stderr = %q, want it to mention the dockerfile-analysis-error count", buf.String())
	}
}

func TestRun_SummaryMentionsKubernetesAnalysisErrorCount(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/repository/tree") && r.URL.Query().Get("path") == "kubernetes":
			w.WriteHeader(http.StatusInternalServerError)
		case strings.Contains(r.URL.Path, "/repository/tree"):
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`[{"id":"a","name":"kubernetes","type":"tree","path":"kubernetes"}]`))
		default:
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`[{"id":1,"name":"demo","path_with_namespace":"group/demo","default_branch":"main"}]`))
		}
	}))
	defer server.Close()

	t.Setenv("STACK_ATLAS_GITLAB_URL", server.URL)
	t.Setenv("STACK_ATLAS_GITLAB_TOKEN", "test-token")

	outPath := filepath.Join(t.TempDir(), "inventory.json")
	var buf bytes.Buffer
	code := run([]string{"-o", outPath}, &buf)
	if code != 0 {
		t.Fatalf("run() = %d, want 0 (a per-repo Kubernetes-analysis error must not fail the run; stderr: %s)", code, buf.String())
	}
	if !strings.Contains(buf.String(), "1 with kubernetes analysis errors") {
		t.Errorf("stderr = %q, want it to mention the kubernetes-analysis-error count", buf.String())
	}
}

func TestRun_FailedRunSummaryAlsoMentionsStructureErrorCount(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/repository/tree"):
			w.WriteHeader(http.StatusInternalServerError)
		case r.URL.Query().Get("page") == "2":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.Header().Set("X-Next-Page", "2")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`[{"id":1,"name":"demo","path_with_namespace":"group/demo","default_branch":"main"}]`))
		}
	}))
	defer server.Close()

	t.Setenv("STACK_ATLAS_GITLAB_URL", server.URL)
	t.Setenv("STACK_ATLAS_GITLAB_TOKEN", "test-token")

	outPath := filepath.Join(t.TempDir(), "inventory.json")
	var buf bytes.Buffer
	code := run([]string{"-o", outPath}, &buf)
	if code != 1 {
		t.Fatalf("run() = %d, want 1 (project-listing page 2 fails; stderr: %s)", code, buf.String())
	}
	if !strings.Contains(buf.String(), "collection failed") {
		t.Errorf("stderr = %q, want it to mention the collection failure", buf.String())
	}
	if !strings.Contains(buf.String(), "1 with structure errors") {
		t.Errorf("stderr = %q, want the failed-run summary to also mention the structure-error count from the repository discovered on page 1", buf.String())
	}
}

func TestRun_AllProjectsFlagOmitsMembershipFilter(t *testing.T) {
	var gotQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`[]`))
	}))
	defer server.Close()

	t.Setenv("STACK_ATLAS_GITLAB_URL", server.URL)
	t.Setenv("STACK_ATLAS_GITLAB_TOKEN", "test-token")

	outPath := filepath.Join(t.TempDir(), "inventory.json")
	var buf bytes.Buffer
	code := run([]string{"-o", outPath, "-all-projects"}, &buf)
	if code != 0 {
		t.Fatalf("run() = %d, want 0 (stderr: %s)", code, buf.String())
	}
	if strings.Contains(gotQuery, "membership") {
		t.Errorf("request query = %q, want no membership parameter when -all-projects is set", gotQuery)
	}
}
