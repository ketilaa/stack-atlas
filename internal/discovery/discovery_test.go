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

func TestRun_PopulatesTopLevelEntriesFromStructure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		switch {
		case strings.Contains(r.URL.Path, "/repository/tree"):
			if got := r.URL.Query().Get("ref"); got != "main" {
				t.Errorf("tree request ref = %q, want main", got)
			}
			w.Write([]byte(`[{"id":"a","name":"cmd","type":"tree","path":"cmd","mode":"040000"},{"id":"b","name":"go.mod","type":"blob","path":"go.mod","mode":"100644"}]`))
		default:
			w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
				{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
			})))
		}
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	if doc.Status != inventory.StatusSuccess {
		t.Fatalf("Status = %q, want success (errors: %v)", doc.Status, doc.Errors)
	}
	if len(doc.Repositories) != 1 {
		t.Fatalf("got %d repositories, want 1", len(doc.Repositories))
	}

	entries := doc.Repositories[0].TopLevelEntries
	if len(entries) != 2 {
		t.Fatalf("got %d top-level entries, want 2", len(entries))
	}
	if entries[0].Name != "cmd" || entries[0].Type != "directory" || entries[0].Path != "cmd" {
		t.Errorf("unexpected entries[0]: %+v", entries[0])
	}
	if entries[1].Name != "go.mod" || entries[1].Type != "file" || entries[1].Path != "go.mod" {
		t.Errorf("unexpected entries[1]: %+v", entries[1])
	}
	if doc.Repositories[0].StructureError != "" {
		t.Errorf("StructureError = %q, want empty", doc.Repositories[0].StructureError)
	}
}

func TestRun_MapsSubmoduleAndUnknownEntryTypes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if strings.Contains(r.URL.Path, "/repository/tree") {
			w.Write([]byte(`[
				{"id":"a","name":"vendor-lib","type":"commit","path":"vendor-lib"},
				{"id":"b","name":"mystery","type":"future-gitlab-type","path":"mystery"}
			]`))
			return
		}
		w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
			{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
		})))
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	entries := doc.Repositories[0].TopLevelEntries
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2", len(entries))
	}

	byName := map[string]string{}
	for _, e := range entries {
		byName[e.Name] = e.Type
	}
	if byName["vendor-lib"] != "submodule" {
		t.Errorf(`type for "vendor-lib" (GitLab type "commit") = %q, want "submodule"`, byName["vendor-lib"])
	}
	if byName["mystery"] != "future-gitlab-type" {
		t.Errorf(`type for "mystery" (unrecognized GitLab type) = %q, want passed through verbatim`, byName["mystery"])
	}
}

func TestRun_EmptyRepositorySkipsStructureFetchWithoutError(t *testing.T) {
	treeRequested := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/repository/tree") {
			treeRequested = true
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
			{ID: 1, Name: "empty-repo", PathWithNamespace: "team/empty-repo", DefaultBranch: ""},
		})))
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	if doc.Status != inventory.StatusSuccess {
		t.Fatalf("Status = %q, want success (errors: %v)", doc.Status, doc.Errors)
	}
	if treeRequested {
		t.Error("tree endpoint was called for a repository with no default branch; it should be skipped as a known-empty repo")
	}
	repo := doc.Repositories[0]
	if len(repo.TopLevelEntries) != 0 {
		t.Errorf("TopLevelEntries = %+v, want empty", repo.TopLevelEntries)
	}
	if repo.StructureError != "" {
		t.Errorf("StructureError = %q, want empty (an empty repo is a fact, not a failure)", repo.StructureError)
	}
}

func TestRun_StructureFetchFailureRecordedPerRepoWithoutFailingRun(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/repository/tree") {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
			{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
		})))
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	if doc.Status != inventory.StatusSuccess {
		t.Fatalf("Status = %q, want success - a single repo's structure failure must not fail the whole run", doc.Status)
	}
	if len(doc.Errors) != 0 {
		t.Errorf("Document.Errors = %v, want empty - structure errors are per-repository", doc.Errors)
	}
	repo := doc.Repositories[0]
	if repo.StructureError == "" {
		t.Error("StructureError is empty, want a recorded failure")
	}
	if len(repo.TopLevelEntries) != 0 {
		t.Errorf("TopLevelEntries = %+v, want empty on failure", repo.TopLevelEntries)
	}
}

func TestRun_StopsAttemptingStructureFetchAfterAuthFailure(t *testing.T) {
	treeRequests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/repository/tree") {
			treeRequests++
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
			{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
			{ID: 2, Name: "beta", PathWithNamespace: "team/beta", DefaultBranch: "main"},
			{ID: 3, Name: "gamma", PathWithNamespace: "team/gamma", DefaultBranch: "main"},
		})))
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	if doc.Status != inventory.StatusSuccess {
		t.Fatalf("Status = %q, want success - project listing itself succeeded", doc.Status)
	}
	if treeRequests != 1 {
		t.Errorf("tree endpoint was called %d times, want exactly 1 - an auth failure is systemic (same token every call), so later repositories shouldn't repeat it", treeRequests)
	}
	if len(doc.Repositories) != 3 {
		t.Fatalf("got %d repositories, want 3", len(doc.Repositories))
	}
	for _, r := range doc.Repositories {
		if r.StructureError == "" {
			t.Errorf("repository %q: StructureError is empty, want the auth failure recorded", r.Name)
		}
	}
}

func TestRun_ErrorMessagesNeverDoublePrefix(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "/repository/tree") {
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("not valid json")) // triggers the generic decode-error branch
			return
		}
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
			{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
		})))
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	got := doc.Repositories[0].StructureError
	if got == "" {
		t.Fatal("StructureError is empty, want a recorded failure")
	}
	if strings.Contains(got, "gitlab: gitlab:") {
		t.Errorf("StructureError = %q, has a doubled gitlab: prefix", got)
	}
}

func TestRun_MixedStructureResultsAcrossRepositories(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/repository/tree"):
			if strings.Contains(r.URL.Path, "/projects/1/") {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"a","name":"README.md","type":"blob","path":"README.md"}]`))
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
				{ID: 1, Name: "good", PathWithNamespace: "team/good", DefaultBranch: "main"},
				{ID: 2, Name: "bad", PathWithNamespace: "team/bad", DefaultBranch: "main"},
			})))
		}
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	if doc.Status != inventory.StatusSuccess {
		t.Fatalf("Status = %q, want success", doc.Status)
	}
	if len(doc.Repositories) != 2 {
		t.Fatalf("got %d repositories, want 2", len(doc.Repositories))
	}

	byName := map[string]inventory.Repository{}
	for _, r := range doc.Repositories {
		byName[r.Name] = r
	}

	if len(byName["good"].TopLevelEntries) != 1 || byName["good"].StructureError != "" {
		t.Errorf("good repo = %+v, want 1 entry and no error", byName["good"])
	}
	if byName["bad"].StructureError == "" {
		t.Errorf("bad repo = %+v, want a recorded structure error", byName["bad"])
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

// newGitLabStub serves the projects list from projects, and an empty
// repository tree for any project's structure request - sufficient for
// tests that don't care about structure content, without decoding
// garbage into TopLevelEntries.
func newGitLabStub(t *testing.T, projects []gitlabProjectJSON) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if strings.Contains(r.URL.Path, "/repository/tree") {
			w.Write([]byte("[]"))
			return
		}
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
