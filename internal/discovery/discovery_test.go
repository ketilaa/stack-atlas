package discovery_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ketilaa/stack-atlas/internal/discovery"
	"github.com/ketilaa/stack-atlas/internal/inventory"
	"github.com/ketilaa/stack-atlas/internal/provider/gitlab"
)

const testToken = "glpat-discovery-test-token"

var fixedTime = time.Date(2026, 6, 1, 9, 30, 0, 0, time.UTC)

func TestRun_SuccessfulDiscovery(t *testing.T) {
	server := newGitLabStub(t, []gitlabProjectJSON{
		{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main", WebURL: "https://gitlab.example.com/team/alpha", Archived: false, LastActivityAt: "2026-05-01T00:00:00Z"},
	})
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	if doc.Status != inventory.StatusSuccess {
		t.Fatalf("Status = %q, want success (errors: %v)", doc.Status, doc.Errors)
	}
	if len(doc.Repositories) != 1 {
		t.Fatalf("got %d repositories, want 1", len(doc.Repositories))
	}

	repo := doc.Repositories[0]
	if repo.Provider != "gitlab" {
		t.Errorf("Provider = %q, want gitlab", repo.Provider)
	}
	if repo.ProviderID != "1" {
		t.Errorf("ProviderID = %q, want 1", repo.ProviderID)
	}
	if repo.Name != "alpha" || repo.PathWithNamespace != "team/alpha" || repo.DefaultBranch != "main" {
		t.Errorf("unexpected repository mapping: %+v", repo)
	}
	if repo.Archived {
		t.Errorf("Archived = true, want false")
	}
	if doc.InstanceURL != server.URL {
		t.Errorf("InstanceURL = %q, want %q", doc.InstanceURL, server.URL)
	}
	if doc.Provider != "gitlab" {
		t.Errorf("Document.Provider = %q, want gitlab", doc.Provider)
	}
}

func TestRun_EmptyRepositoryList(t *testing.T) {
	server := newGitLabStub(t, nil)
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	if doc.Status != inventory.StatusSuccess {
		t.Fatalf("Status = %q, want success", doc.Status)
	}
	if len(doc.Repositories) != 0 {
		t.Errorf("got %d repositories, want 0", len(doc.Repositories))
	}
}

func TestRun_AuthenticationFailureProducesFailedStatusWithoutLeakingToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	if doc.Status != inventory.StatusFailed {
		t.Fatalf("Status = %q, want failed", doc.Status)
	}
	if len(doc.Errors) != 1 {
		t.Fatalf("got %d errors, want 1", len(doc.Errors))
	}
	for _, e := range doc.Errors {
		if strings.Contains(e, testToken) {
			t.Errorf("error message leaks the access token: %v", e)
		}
	}
	if len(doc.Repositories) != 0 {
		t.Errorf("got %d repositories on failure, want 0", len(doc.Repositories))
	}
}

func TestRun_PreservesPartialResultsOnLaterPageFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "2" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("X-Next-Page", "2")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
			{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha"},
		})))
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	if doc.Status != inventory.StatusFailed {
		t.Fatalf("Status = %q, want failed", doc.Status)
	}
	if len(doc.Errors) != 1 {
		t.Fatalf("got %d errors, want 1", len(doc.Errors))
	}
	if len(doc.Repositories) != 1 || doc.Repositories[0].Name != "alpha" {
		t.Errorf("Repositories = %+v, want the page-1 result preserved despite the page-2 failure", doc.Repositories)
	}
}

func TestRun_ServerErrorProducesFailedStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	if doc.Status != inventory.StatusFailed {
		t.Fatalf("Status = %q, want failed", doc.Status)
	}
	if len(doc.Errors) != 1 {
		t.Fatalf("got %d errors, want 1", len(doc.Errors))
	}
}

type gitlabProjectJSON struct {
	ID                int
	Name              string
	PathWithNamespace string
	DefaultBranch     string
	WebURL            string
	Archived          bool
	LastActivityAt    string
}

func newGitLabStub(t *testing.T, projects []gitlabProjectJSON) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(buildProjectsJSON(projects)))
	}))
}

func buildProjectsJSON(projects []gitlabProjectJSON) string {
	if len(projects) == 0 {
		return "[]"
	}
	parts := make([]string, len(projects))
	for i, p := range projects {
		parts[i] = `{"id":` + strconv.Itoa(p.ID) +
			`,"name":"` + p.Name + `"` +
			`,"path_with_namespace":"` + p.PathWithNamespace + `"` +
			`,"default_branch":"` + p.DefaultBranch + `"` +
			`,"web_url":"` + p.WebURL + `"` +
			`,"archived":` + strconv.FormatBool(p.Archived) +
			`,"last_activity_at":"` + p.LastActivityAt + `"}`
	}
	return "[" + strings.Join(parts, ",") + "]"
}
