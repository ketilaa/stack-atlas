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

func TestRun_DetectsEcosystemFromRootEvidence(t *testing.T) {
	calls := newTreeCallRecorder()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if strings.Contains(r.URL.Path, "/repository/tree") {
			calls.record(r.URL.Query().Get("path"))
			w.Write([]byte(`[{"id":"a","name":"go.mod","type":"blob","path":"go.mod"}]`))
			return
		}
		w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
			{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
		})))
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	eco := doc.Repositories[0].Ecosystems
	if len(eco) != 1 || eco[0].Name != "go" || eco[0].Evidence[0] != "go.mod" {
		t.Fatalf("Ecosystems = %+v, want a single go ecosystem evidenced by go.mod", eco)
	}
	if doc.Repositories[0].EcosystemDetectionError != "" {
		t.Errorf("EcosystemDetectionError = %q, want empty", doc.Repositories[0].EcosystemDetectionError)
	}
	if got := calls.count(); got != 1 {
		t.Errorf("tree endpoint called %d times, want exactly 1 (root only - no fallback needed)", got)
	}
}

func TestRun_FallsBackOneLevelWhenRootHasNoEvidence(t *testing.T) {
	calls := newTreeCallRecorder()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if strings.Contains(r.URL.Path, "/repository/tree") {
			path := r.URL.Query().Get("path")
			calls.record(path)
			switch path {
			case "":
				w.Write([]byte(`[{"id":"a","name":"backend","type":"tree","path":"backend"}]`))
			case "backend":
				w.Write([]byte(`[{"id":"b","name":"go.mod","type":"blob","path":"backend/go.mod"}]`))
			default:
				t.Errorf("unexpected tree request for path %q", path)
			}
			return
		}
		w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
			{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
		})))
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	eco := doc.Repositories[0].Ecosystems
	if len(eco) != 1 || eco[0].Name != "go" || eco[0].Evidence[0] != "backend/go.mod" {
		t.Fatalf("Ecosystems = %+v, want a single go ecosystem evidenced by backend/go.mod", eco)
	}
	// root (1) + ecosystem detector's own fallback walk into backend (1)
	// + the Dockerfile detector's own, independent fallback walk into
	// backend again (1), since root has no Dockerfile either in this
	// fixture. Each detector walks independently - this redundancy for
	// repos lacking both kinds of evidence is an accepted, documented
	// cost of keeping the two detectors decoupled rather than merging
	// them into one combined walk.
	if got := calls.count(); got != 3 {
		t.Errorf("tree endpoint called %d times, want exactly 3 (root + backend, visited once per detector)", got)
	}
}

func TestRun_FallsBackTwoLevelsWhenNeeded(t *testing.T) {
	calls := newTreeCallRecorder()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if strings.Contains(r.URL.Path, "/repository/tree") {
			path := r.URL.Query().Get("path")
			calls.record(path)
			switch path {
			case "":
				w.Write([]byte(`[{"id":"a","name":"backend","type":"tree","path":"backend"}]`))
			case "backend":
				w.Write([]byte(`[{"id":"b","name":"src","type":"tree","path":"backend/src"}]`))
			case "backend/src":
				w.Write([]byte(`[{"id":"c","name":"pom.xml","type":"blob","path":"backend/src/pom.xml"}]`))
			default:
				t.Errorf("unexpected tree request for path %q", path)
			}
			return
		}
		w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
			{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
		})))
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	eco := doc.Repositories[0].Ecosystems
	if len(eco) != 1 || eco[0].Name != "jvm" || eco[0].Evidence[0] != "backend/src/pom.xml" {
		t.Fatalf("Ecosystems = %+v, want a single jvm ecosystem evidenced by backend/src/pom.xml", eco)
	}
	// root (1) + ecosystem detector's walk into backend/backend-src (2)
	// + the Dockerfile detector's own, independent walk into the same
	// two directories (2), since root has no Dockerfile either. See the
	// comment in TestRun_FallsBackOneLevelWhenRootHasNoEvidence.
	if got := calls.count(); got != 5 {
		t.Errorf("tree endpoint called %d times, want exactly 5 (root, backend, backend/src - each subdirectory visited once per detector)", got)
	}
}

func TestRun_NoEvidenceAnywhereReportsEmptyWithoutError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if strings.Contains(r.URL.Path, "/repository/tree") {
			path := r.URL.Query().Get("path")
			if path == "" {
				w.Write([]byte(`[{"id":"a","name":"docs","type":"tree","path":"docs"}]`))
				return
			}
			w.Write([]byte(`[{"id":"b","name":"README.md","type":"blob","path":"docs/README.md"}]`))
			return
		}
		w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
			{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
		})))
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	repo := doc.Repositories[0]
	if len(repo.Ecosystems) != 0 {
		t.Errorf("Ecosystems = %+v, want empty", repo.Ecosystems)
	}
	if repo.EcosystemDetectionError != "" {
		t.Errorf("EcosystemDetectionError = %q, want empty - genuinely confirmed no evidence, not a failure", repo.EcosystemDetectionError)
	}
}

func TestRun_EcosystemDetectionSkippedWhenStructureFetchFailed(t *testing.T) {
	calls := newTreeCallRecorder()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/repository/tree") {
			calls.record(r.URL.Query().Get("path"))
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

	repo := doc.Repositories[0]
	if repo.StructureError == "" {
		t.Fatal("StructureError is empty, want a recorded failure")
	}
	if repo.EcosystemDetectionError != repo.StructureError {
		t.Errorf("EcosystemDetectionError = %q, want it to match StructureError (%q) - same root cause", repo.EcosystemDetectionError, repo.StructureError)
	}
	if got := calls.count(); got != 1 {
		t.Errorf("tree endpoint called %d times, want exactly 1 (no wasted fallback attempt after the root fetch already failed)", got)
	}
}

func TestRun_EcosystemFallbackStopsOnAuthFailureAndShortCircuitsLaterRepos(t *testing.T) {
	calls := newTreeCallRecorder()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/repository/tree") {
			path := r.URL.Query().Get("path")
			calls.record(path)
			if path == "" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"a","name":"backend","type":"tree","path":"backend"}]`))
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
			{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
			{ID: 2, Name: "beta", PathWithNamespace: "team/beta", DefaultBranch: "main"},
		})))
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	if doc.Status != inventory.StatusSuccess {
		t.Fatalf("Status = %q, want success - project listing itself succeeded", doc.Status)
	}
	for _, r := range doc.Repositories {
		if r.EcosystemDetectionError == "" {
			t.Errorf("repository %q: EcosystemDetectionError is empty, want the auth failure recorded", r.Name)
		}
	}
	// repo 1: root (no evidence) + backend (401) = 2 calls. repo 2 must not
	// repeat any of that once the first auth failure is seen.
	if got := calls.count(); got != 2 {
		t.Errorf("tree endpoint called %d times, want exactly 2 (repo 1's root + backend only)", got)
	}
}

func TestRun_EcosystemFallbackPartialFailureStillFindsEvidence(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/repository/tree") {
			path := r.URL.Query().Get("path")
			w.Header().Set("Content-Type", "application/json")
			switch path {
			case "":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"a","name":"flaky","type":"tree","path":"flaky"},{"id":"b","name":"backend","type":"tree","path":"backend"}]`))
			case "flaky":
				w.WriteHeader(http.StatusInternalServerError)
			case "backend":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"c","name":"go.mod","type":"blob","path":"backend/go.mod"}]`))
			default:
				t.Errorf("unexpected tree request for path %q", path)
			}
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

	repo := doc.Repositories[0]
	if len(repo.Ecosystems) != 1 || repo.Ecosystems[0].Name != "go" {
		t.Fatalf("Ecosystems = %+v, want go found via backend/go.mod despite flaky/ failing", repo.Ecosystems)
	}
	if repo.EcosystemDetectionError != "" {
		t.Errorf("EcosystemDetectionError = %q, want empty - evidence was found, so the unrelated failure elsewhere doesn't matter", repo.EcosystemDetectionError)
	}
}

func TestRun_EcosystemFallbackAllDirectoriesFailReportsUnknown(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/repository/tree") {
			path := r.URL.Query().Get("path")
			if path == "" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"a","name":"backend","type":"tree","path":"backend"}]`))
				return
			}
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

	repo := doc.Repositories[0]
	if len(repo.Ecosystems) != 0 {
		t.Errorf("Ecosystems = %+v, want empty", repo.Ecosystems)
	}
	if repo.EcosystemDetectionError == "" {
		t.Error("EcosystemDetectionError is empty, want it set - we never actually confirmed there's no evidence, the lookup failed")
	}
}

func TestRun_EcosystemFallbackSiblingOrderIsDeterministic(t *testing.T) {
	// Root has two sibling directories with different ecosystem evidence,
	// deliberately returned in reverse-alphabetical order - as if that's
	// just how the provider's API happened to order an unordered response
	// this run. The result must not depend on that order.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if strings.Contains(r.URL.Path, "/repository/tree") {
			switch r.URL.Query().Get("path") {
			case "":
				w.Write([]byte(`[{"id":"a","name":"frontend","type":"tree","path":"frontend"},{"id":"b","name":"backend","type":"tree","path":"backend"}]`))
			case "backend":
				w.Write([]byte(`[{"id":"c","name":"pom.xml","type":"blob","path":"backend/pom.xml"}]`))
			case "frontend":
				w.Write([]byte(`[{"id":"d","name":"package.json","type":"blob","path":"frontend/package.json"}]`))
			default:
				t.Errorf("unexpected tree request for path %q", r.URL.Query().Get("path"))
			}
			return
		}
		w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
			{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
		})))
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	eco := doc.Repositories[0].Ecosystems
	if len(eco) != 1 || eco[0].Name != "jvm" {
		t.Fatalf("Ecosystems = %+v, want deterministically jvm (backend sorts before frontend, regardless of API response order)", eco)
	}
}

func TestRun_EcosystemFallbackSkipsVendorAndNodeModulesDirectories(t *testing.T) {
	vendorRequested := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if strings.Contains(r.URL.Path, "/repository/tree") {
			switch r.URL.Query().Get("path") {
			case "":
				w.Write([]byte(`[{"id":"a","name":"vendor","type":"tree","path":"vendor"},{"id":"b","name":"app","type":"tree","path":"app"}]`))
			case "vendor":
				vendorRequested = true
				w.Write([]byte(`[{"id":"c","name":"go.mod","type":"blob","path":"vendor/go.mod"}]`))
			case "app":
				w.Write([]byte(`[{"id":"d","name":"main.go","type":"blob","path":"app/main.go"}]`))
			default:
				t.Errorf("unexpected tree request for path %q", r.URL.Query().Get("path"))
			}
			return
		}
		w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
			{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
		})))
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	repo := doc.Repositories[0]
	if vendorRequested {
		t.Error("vendor/ was fetched; it should be skipped as a known dependency-vendoring directory, not treated as source evidence")
	}
	if len(repo.Ecosystems) != 0 {
		t.Errorf("Ecosystems = %+v, want empty (the only evidence is inside vendor/, which doesn't count)", repo.Ecosystems)
	}
	if repo.EcosystemDetectionError != "" {
		t.Errorf("EcosystemDetectionError = %q, want empty - app/ was fully explored with no evidence, confirmed empty", repo.EcosystemDetectionError)
	}
}

func TestRun_ParsesDockerfileAtRoot(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/repository/files/"):
			if got := r.URL.Query().Get("ref"); got != "main" {
				t.Errorf("ref query param = %q, want main", got)
			}
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("FROM golang:1.25 AS builder\nEXPOSE 8080\n"))
		case strings.Contains(r.URL.Path, "/repository/tree"):
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`[{"id":"a","name":"Dockerfile","type":"blob","path":"Dockerfile"}]`))
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
				{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
			})))
		}
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	repo := doc.Repositories[0]
	if len(repo.Dockerfiles) != 1 {
		t.Fatalf("got %d dockerfiles, want 1", len(repo.Dockerfiles))
	}
	df := repo.Dockerfiles[0]
	if df.Path != "Dockerfile" {
		t.Errorf("Path = %q, want Dockerfile", df.Path)
	}
	if len(df.Stages) != 1 || df.Stages[0].Name != "builder" || df.Stages[0].BaseImage != "golang:1.25" {
		t.Errorf("Stages = %+v, want a single builder/golang:1.25 stage", df.Stages)
	}
	if len(df.ExposedPorts) != 1 || df.ExposedPorts[0] != "8080" {
		t.Errorf("ExposedPorts = %v, want [8080]", df.ExposedPorts)
	}
	if repo.DockerfileAnalysisError != "" {
		t.Errorf("DockerfileAnalysisError = %q, want empty", repo.DockerfileAnalysisError)
	}
}

func TestRun_NoDockerfileReportsEmptyWithoutError(t *testing.T) {
	server := newGitLabStub(t, []gitlabProjectJSON{
		{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
	})
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	repo := doc.Repositories[0]
	if len(repo.Dockerfiles) != 0 {
		t.Errorf("Dockerfiles = %+v, want empty", repo.Dockerfiles)
	}
	if repo.DockerfileAnalysisError != "" {
		t.Errorf("DockerfileAnalysisError = %q, want empty - genuinely no Dockerfile-named file at root", repo.DockerfileAnalysisError)
	}
}

func TestRun_DockerfileFallsBackOneLevelWhenRootHasNone(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/repository/files/"):
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("FROM node:20\n"))
		case strings.Contains(r.URL.Path, "/repository/tree"):
			switch r.URL.Query().Get("path") {
			case "":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"a","name":"backend","type":"tree","path":"backend"}]`))
			case "backend":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"b","name":"Dockerfile","type":"blob","path":"backend/Dockerfile"}]`))
			default:
				t.Errorf("unexpected tree request for path %q", r.URL.Query().Get("path"))
			}
		default:
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
				{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
			})))
		}
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	repo := doc.Repositories[0]
	if len(repo.Dockerfiles) != 1 || repo.Dockerfiles[0].Path != "backend/Dockerfile" {
		t.Fatalf("Dockerfiles = %+v, want a single backend/Dockerfile entry", repo.Dockerfiles)
	}
	if repo.DockerfileAnalysisError != "" {
		t.Errorf("DockerfileAnalysisError = %q, want empty", repo.DockerfileAnalysisError)
	}
}

func TestRun_DockerfileFallsBackTwoLevelsWhenNeeded(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/repository/files/"):
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("FROM nginx:1.27\n"))
		case strings.Contains(r.URL.Path, "/repository/tree"):
			switch r.URL.Query().Get("path") {
			case "":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"a","name":"backend","type":"tree","path":"backend"}]`))
			case "backend":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"b","name":"docker","type":"tree","path":"backend/docker"}]`))
			case "backend/docker":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"c","name":"Dockerfile","type":"blob","path":"backend/docker/Dockerfile"}]`))
			default:
				t.Errorf("unexpected tree request for path %q", r.URL.Query().Get("path"))
			}
		default:
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
				{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
			})))
		}
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	repo := doc.Repositories[0]
	if len(repo.Dockerfiles) != 1 || repo.Dockerfiles[0].Path != "backend/docker/Dockerfile" {
		t.Fatalf("Dockerfiles = %+v, want a single backend/docker/Dockerfile entry", repo.Dockerfiles)
	}
}

func TestRun_DockerfileFallbackNoneFoundAnywhereReportsEmptyWithoutError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "/repository/tree") {
			switch r.URL.Query().Get("path") {
			case "":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"a","name":"docs","type":"tree","path":"docs"}]`))
			default:
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"b","name":"README.md","type":"blob","path":"docs/README.md"}]`))
			}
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

	repo := doc.Repositories[0]
	if len(repo.Dockerfiles) != 0 {
		t.Errorf("Dockerfiles = %+v, want empty", repo.Dockerfiles)
	}
	if repo.DockerfileAnalysisError != "" {
		t.Errorf("DockerfileAnalysisError = %q, want empty - genuinely confirmed no Dockerfile anywhere reachable", repo.DockerfileAnalysisError)
	}
}

func TestRun_MatchesDockerfileSuffixVariant(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/repository/files/"):
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("FROM node:20\n"))
		case strings.Contains(r.URL.Path, "/repository/tree"):
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`[{"id":"a","name":"Dockerfile.dev","type":"blob","path":"Dockerfile.dev"}]`))
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
				{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
			})))
		}
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	repo := doc.Repositories[0]
	if len(repo.Dockerfiles) != 1 || repo.Dockerfiles[0].Path != "Dockerfile.dev" {
		t.Fatalf("Dockerfiles = %+v, want a single Dockerfile.dev entry", repo.Dockerfiles)
	}
}

func TestRun_MultipleDockerfilesAggregated(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/Dockerfile/raw"):
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("FROM golang:1.25\n"))
		case strings.Contains(r.URL.Path, "/Dockerfile.ci/raw"):
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("FROM golang:1.25-alpine\n"))
		case strings.Contains(r.URL.Path, "/repository/tree"):
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`[{"id":"a","name":"Dockerfile","type":"blob","path":"Dockerfile"},{"id":"b","name":"Dockerfile.ci","type":"blob","path":"Dockerfile.ci"}]`))
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
				{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
			})))
		}
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	repo := doc.Repositories[0]
	if len(repo.Dockerfiles) != 2 {
		t.Fatalf("got %d dockerfiles, want 2", len(repo.Dockerfiles))
	}
}

func TestRun_DockerfileFetchFailureRecordedWithoutFailingRun(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/repository/files/"):
			w.WriteHeader(http.StatusInternalServerError)
		case strings.Contains(r.URL.Path, "/repository/tree"):
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`[{"id":"a","name":"Dockerfile","type":"blob","path":"Dockerfile"}]`))
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
				{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
			})))
		}
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	if doc.Status != inventory.StatusSuccess {
		t.Fatalf("Status = %q, want success - a single repo's Dockerfile-fetch failure must not fail the whole run", doc.Status)
	}
	repo := doc.Repositories[0]
	if len(repo.Dockerfiles) != 0 {
		t.Errorf("Dockerfiles = %+v, want empty on failure", repo.Dockerfiles)
	}
	if repo.DockerfileAnalysisError == "" {
		t.Error("DockerfileAnalysisError is empty, want a recorded failure")
	}
}

func TestRun_DockerfileAnalysisErrorIsDeterministicAcrossCandidateOrder(t *testing.T) {
	// Two Dockerfile candidates, both failing with different status
	// codes, deliberately listed in reverse-alphabetical order - as if
	// that's just how the provider's unordered tree API happened to
	// respond this run. Which error gets reported must not depend on
	// that order.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/Dockerfile/raw"):
			w.WriteHeader(http.StatusNotFound)
		case strings.Contains(r.URL.Path, "/Dockerfile.ci/raw"):
			w.WriteHeader(http.StatusInternalServerError)
		case strings.Contains(r.URL.Path, "/repository/tree"):
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`[{"id":"a","name":"Dockerfile.ci","type":"blob","path":"Dockerfile.ci"},{"id":"b","name":"Dockerfile","type":"blob","path":"Dockerfile"}]`))
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
				{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
			})))
		}
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	repo := doc.Repositories[0]
	if !strings.Contains(repo.DockerfileAnalysisError, "404") {
		t.Errorf("DockerfileAnalysisError = %q, want it to deterministically reference the 404 from \"Dockerfile\" (sorted before \"Dockerfile.ci\"), regardless of API response order", repo.DockerfileAnalysisError)
	}
}

func TestRun_DockerfileAnalysisSkippedWhenStructureFetchFailed(t *testing.T) {
	dockerfileRequested := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/repository/files/") {
			dockerfileRequested = true
		}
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

	repo := doc.Repositories[0]
	if dockerfileRequested {
		t.Error("a Dockerfile fetch was attempted despite the structure fetch itself having already failed")
	}
	if repo.DockerfileAnalysisError != repo.StructureError {
		t.Errorf("DockerfileAnalysisError = %q, want it to match StructureError (%q) - same root cause", repo.DockerfileAnalysisError, repo.StructureError)
	}
}

func TestRun_DockerfileAnalysisStopsOnAuthFailureAndShortCircuitsLaterRepos(t *testing.T) {
	treeCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/repository/files/"):
			w.WriteHeader(http.StatusUnauthorized)
		case strings.Contains(r.URL.Path, "/repository/tree"):
			treeCalls++
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`[{"id":"a","name":"Dockerfile","type":"blob","path":"Dockerfile"}]`))
		default:
			w.Header().Set("Content-Type", "application/json")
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
		if r.DockerfileAnalysisError == "" {
			t.Errorf("repository %q: DockerfileAnalysisError is empty, want the auth failure recorded", r.Name)
		}
	}
	// Repo 1's structure fetch succeeds, but its Dockerfile fetch 401s -
	// an authentication failure is systemic (same token, every call), so
	// it must also short-circuit repo 2 entirely, including repo 2's own
	// structure fetch, not just its Dockerfile analysis.
	if doc.Repositories[0].StructureError != "" {
		t.Errorf("repo 1 StructureError = %q, want empty - only its Dockerfile fetch failed on auth", doc.Repositories[0].StructureError)
	}
	if doc.Repositories[1].StructureError == "" {
		t.Error("repo 2 StructureError is empty, want the auth failure recorded - the systemic failure from repo 1 must short-circuit repo 2's structure fetch too")
	}
	if treeCalls != 1 {
		t.Errorf("tree endpoint called %d times, want exactly 1 (repo 1's structure fetch only - repo 2 is short-circuited entirely)", treeCalls)
	}
}

func TestRun_ParsesKubernetesManifestInKubernetesDirectory(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/repository/files/"):
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: api\nspec:\n  template:\n    spec:\n      containers:\n        - name: api\n          image: myregistry/api:1.0.0\n"))
		case strings.Contains(r.URL.Path, "/repository/tree"):
			switch r.URL.Query().Get("path") {
			case "":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"a","name":"kubernetes","type":"tree","path":"kubernetes"}]`))
			case "kubernetes":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"b","name":"deployment.yaml","type":"blob","path":"kubernetes/deployment.yaml"}]`))
			default:
				t.Errorf("unexpected tree request for path %q", r.URL.Query().Get("path"))
			}
		default:
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
				{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
			})))
		}
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	repo := doc.Repositories[0]
	if len(repo.KubernetesManifests) != 1 || repo.KubernetesManifests[0].Path != "kubernetes/deployment.yaml" {
		t.Fatalf("KubernetesManifests = %+v, want a single kubernetes/deployment.yaml manifest", repo.KubernetesManifests)
	}
	resources := repo.KubernetesManifests[0].Resources
	if len(resources) != 1 || resources[0].Kind != "Deployment" || resources[0].Name != "api" {
		t.Fatalf("Resources = %+v, want a single Deployment/api", resources)
	}
	if len(resources[0].Images) != 1 || resources[0].Images[0] != "myregistry/api:1.0.0" {
		t.Errorf("Images = %v, want [myregistry/api:1.0.0]", resources[0].Images)
	}
	if repo.KubernetesAnalysisError != "" {
		t.Errorf("KubernetesAnalysisError = %q, want empty", repo.KubernetesAnalysisError)
	}
}

func TestRun_KubernetesAnalysisErrorPrefersFetchErrorOverEarlierListingError(t *testing.T) {
	// kubernetes/ lists fine but contributes no candidates (empty dir);
	// openshift/ lists fine too and contributes one candidate whose
	// content fetch then 404s. If an unrelated directory had instead
	// failed to list (e.g. a transient 500), that listing failure must
	// not end up masking this more relevant, more specific fetch error
	// - the fetch failure is the one actually blocking "no manifests
	// found" from being a confirmed fact here.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/repository/files/"):
			w.WriteHeader(http.StatusNotFound)
		case strings.Contains(r.URL.Path, "/repository/tree"):
			switch r.URL.Query().Get("path") {
			case "":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"a","name":"kubernetes","type":"tree","path":"kubernetes"},{"id":"b","name":"openshift","type":"tree","path":"openshift"}]`))
			case "kubernetes":
				w.WriteHeader(http.StatusInternalServerError)
			case "openshift":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"c","name":"route.yaml","type":"blob","path":"openshift/route.yaml"}]`))
			default:
				t.Errorf("unexpected tree request for path %q", r.URL.Query().Get("path"))
			}
		default:
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
				{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
			})))
		}
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	repo := doc.Repositories[0]
	if !strings.Contains(repo.KubernetesAnalysisError, "404") {
		t.Errorf("KubernetesAnalysisError = %q, want it to reference the 404 from openshift/route.yaml's fetch, not the earlier kubernetes/ listing's 500", repo.KubernetesAnalysisError)
	}
}

func TestRun_NoKubernetesDirectoryReportsEmptyWithoutError(t *testing.T) {
	server := newGitLabStub(t, []gitlabProjectJSON{
		{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
	})
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	repo := doc.Repositories[0]
	if len(repo.KubernetesManifests) != 0 {
		t.Errorf("KubernetesManifests = %+v, want empty", repo.KubernetesManifests)
	}
	if repo.KubernetesAnalysisError != "" {
		t.Errorf("KubernetesAnalysisError = %q, want empty - genuinely no kubernetes/k8s/openshift directory at root", repo.KubernetesAnalysisError)
	}
}

func TestRun_MatchesK8sAndOpenShiftDirectoryNames(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/repository/files/"):
			w.WriteHeader(http.StatusOK)
			switch {
			case strings.Contains(r.URL.Path, "k8s/service.yaml"):
				w.Write([]byte("apiVersion: v1\nkind: Service\nmetadata:\n  name: svc\n"))
			case strings.Contains(r.URL.Path, "openshift/route.yaml"):
				w.Write([]byte("apiVersion: route.openshift.io/v1\nkind: Route\nmetadata:\n  name: rt\n"))
			default:
				t.Errorf("unexpected file request: %s", r.URL.Path)
			}
		case strings.Contains(r.URL.Path, "/repository/tree"):
			switch r.URL.Query().Get("path") {
			case "":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"a","name":"k8s","type":"tree","path":"k8s"},{"id":"b","name":"openshift","type":"tree","path":"openshift"}]`))
			case "k8s":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"c","name":"service.yaml","type":"blob","path":"k8s/service.yaml"}]`))
			case "openshift":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"d","name":"route.yaml","type":"blob","path":"openshift/route.yaml"}]`))
			default:
				t.Errorf("unexpected tree request for path %q", r.URL.Query().Get("path"))
			}
		default:
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
				{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
			})))
		}
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	repo := doc.Repositories[0]
	if len(repo.KubernetesManifests) != 2 {
		t.Fatalf("got %d manifests, want 2 (one from k8s/, one from openshift/)", len(repo.KubernetesManifests))
	}
}

func TestRun_KubernetesManifestsFoundAtMultipleLevelsWithinKubernetesDirectory(t *testing.T) {
	// A real-world Kustomize-style layout: kubernetes/ holds its own
	// service.yaml directly, alongside base/ and overrides/ children
	// that each hold more manifests. Unlike ecosystem/Dockerfile
	// detection's "stop at the first match" search, evidence here can
	// legitimately exist at more than one level at once, so finding
	// kubernetes/service.yaml must not stop the walk from also finding
	// base/ and overrides/'s own files.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/repository/files/"):
			w.WriteHeader(http.StatusOK)
			switch {
			case strings.Contains(r.URL.Path, "kubernetes/service.yaml"):
				w.Write([]byte("apiVersion: v1\nkind: Service\nmetadata:\n  name: svc\n"))
			case strings.Contains(r.URL.Path, "kubernetes/base/deployment.yaml"):
				w.Write([]byte("apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: app\n"))
			case strings.Contains(r.URL.Path, "kubernetes/overrides/service-override.yaml"):
				w.Write([]byte("apiVersion: v1\nkind: Service\nmetadata:\n  name: svc-override\n"))
			default:
				t.Errorf("unexpected file request: %s", r.URL.Path)
			}
		case strings.Contains(r.URL.Path, "/repository/tree"):
			switch r.URL.Query().Get("path") {
			case "":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"a","name":"kubernetes","type":"tree","path":"kubernetes"}]`))
			case "kubernetes":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"b","name":"service.yaml","type":"blob","path":"kubernetes/service.yaml"},{"id":"c","name":"base","type":"tree","path":"kubernetes/base"},{"id":"d","name":"overrides","type":"tree","path":"kubernetes/overrides"}]`))
			case "kubernetes/base":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"e","name":"deployment.yaml","type":"blob","path":"kubernetes/base/deployment.yaml"}]`))
			case "kubernetes/overrides":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"f","name":"service-override.yaml","type":"blob","path":"kubernetes/overrides/service-override.yaml"}]`))
			default:
				t.Errorf("unexpected tree request for path %q", r.URL.Query().Get("path"))
			}
		default:
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
				{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
			})))
		}
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	repo := doc.Repositories[0]
	if repo.KubernetesAnalysisError != "" {
		t.Fatalf("KubernetesAnalysisError = %q, want empty", repo.KubernetesAnalysisError)
	}
	if len(repo.KubernetesManifests) != 3 {
		t.Fatalf("got %d manifests, want 3 (kubernetes/service.yaml, plus base/ and overrides/'s own files): %+v", len(repo.KubernetesManifests), repo.KubernetesManifests)
	}
	var paths []string
	for _, m := range repo.KubernetesManifests {
		paths = append(paths, m.Path)
	}
	want := []string{"kubernetes/base/deployment.yaml", "kubernetes/overrides/service-override.yaml", "kubernetes/service.yaml"}
	for i, w := range want {
		if paths[i] != w {
			t.Errorf("KubernetesManifests[%d].Path = %q, want %q (sorted order) - got paths %v", i, paths[i], w, paths)
		}
	}
}

func TestRun_KubernetesManifestDescendsMultipleLevelsIntoSubdirectories(t *testing.T) {
	// Confirms the descent isn't hardcoded to one extra level - a
	// manifest nested two levels inside kubernetes/ (e.g.
	// overrides/prod/) must still be found.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/repository/files/"):
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("apiVersion: v1\nkind: Service\nmetadata:\n  name: prod-svc\n"))
		case strings.Contains(r.URL.Path, "/repository/tree"):
			switch r.URL.Query().Get("path") {
			case "":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"a","name":"kubernetes","type":"tree","path":"kubernetes"}]`))
			case "kubernetes":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"b","name":"overrides","type":"tree","path":"kubernetes/overrides"}]`))
			case "kubernetes/overrides":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"c","name":"prod","type":"tree","path":"kubernetes/overrides/prod"}]`))
			case "kubernetes/overrides/prod":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"d","name":"service.yaml","type":"blob","path":"kubernetes/overrides/prod/service.yaml"}]`))
			default:
				t.Errorf("unexpected tree request for path %q", r.URL.Query().Get("path"))
			}
		default:
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
				{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
			})))
		}
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	repo := doc.Repositories[0]
	if len(repo.KubernetesManifests) != 1 || repo.KubernetesManifests[0].Path != "kubernetes/overrides/prod/service.yaml" {
		t.Fatalf("KubernetesManifests = %+v, want a single kubernetes/overrides/prod/service.yaml entry", repo.KubernetesManifests)
	}
}

func TestRun_KubernetesManifestsFoundButIncompleteWalkStillReportsError(t *testing.T) {
	// kubernetes/ has its own service.yaml (found immediately) and a
	// sibling subdirectory "flaky" that fails to list. Unlike a known
	// candidate's content fetch failing (where partial success elsewhere
	// is reported without an error, since the missing evidence is a
	// single known file), an incomplete subdirectory walk means there
	// may be manifests this search never even discovered candidates for
	// - that uncertainty must survive even though service.yaml was
	// found, not get silently dropped just because *something* was
	// found.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/repository/files/"):
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("apiVersion: v1\nkind: Service\nmetadata:\n  name: svc\n"))
		case strings.Contains(r.URL.Path, "/repository/tree"):
			switch r.URL.Query().Get("path") {
			case "":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"a","name":"kubernetes","type":"tree","path":"kubernetes"}]`))
			case "kubernetes":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"b","name":"service.yaml","type":"blob","path":"kubernetes/service.yaml"},{"id":"c","name":"flaky","type":"tree","path":"kubernetes/flaky"}]`))
			case "kubernetes/flaky":
				w.WriteHeader(http.StatusInternalServerError)
			default:
				t.Errorf("unexpected tree request for path %q", r.URL.Query().Get("path"))
			}
		default:
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
				{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
			})))
		}
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	repo := doc.Repositories[0]
	if len(repo.KubernetesManifests) != 1 || repo.KubernetesManifests[0].Path != "kubernetes/service.yaml" {
		t.Fatalf("KubernetesManifests = %+v, want the one manifest that was actually found", repo.KubernetesManifests)
	}
	if repo.KubernetesAnalysisError == "" {
		t.Error("KubernetesAnalysisError is empty, want it set - the flaky/ subdirectory was never fully explored, so there may be more manifests this search never discovered")
	}
}

func TestRun_NonManifestYAMLFileSilentlySkipped(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/repository/files/"):
			w.WriteHeader(http.StatusOK)
			// A Helm template with unresolved {{ }} syntax - not valid
			// standalone YAML.
			w.Write([]byte("apiVersion: v1\nkind: {{ .Values.kind }}\n"))
		case strings.Contains(r.URL.Path, "/repository/tree"):
			switch r.URL.Query().Get("path") {
			case "":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"a","name":"kubernetes","type":"tree","path":"kubernetes"}]`))
			case "kubernetes":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"b","name":"deployment.yaml","type":"blob","path":"kubernetes/deployment.yaml"}]`))
			default:
				t.Errorf("unexpected tree request for path %q", r.URL.Query().Get("path"))
			}
		default:
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
				{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
			})))
		}
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	repo := doc.Repositories[0]
	if len(repo.KubernetesManifests) != 0 {
		t.Errorf("KubernetesManifests = %+v, want empty (unparseable, not valid evidence)", repo.KubernetesManifests)
	}
	if repo.KubernetesAnalysisError != "" {
		t.Errorf("KubernetesAnalysisError = %q, want empty - an unparseable file is not a fetch failure", repo.KubernetesAnalysisError)
	}
}

func TestRun_KubernetesManifestFetchFailureRecordedWithoutFailingRun(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/repository/files/"):
			w.WriteHeader(http.StatusInternalServerError)
		case strings.Contains(r.URL.Path, "/repository/tree"):
			switch r.URL.Query().Get("path") {
			case "":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"a","name":"kubernetes","type":"tree","path":"kubernetes"}]`))
			case "kubernetes":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"b","name":"deployment.yaml","type":"blob","path":"kubernetes/deployment.yaml"}]`))
			default:
				t.Errorf("unexpected tree request for path %q", r.URL.Query().Get("path"))
			}
		default:
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(buildProjectsJSON([]gitlabProjectJSON{
				{ID: 1, Name: "alpha", PathWithNamespace: "team/alpha", DefaultBranch: "main"},
			})))
		}
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	doc := discovery.Run(context.Background(), client, server.URL, fixedTime)

	if doc.Status != inventory.StatusSuccess {
		t.Fatalf("Status = %q, want success - a single repo's manifest-fetch failure must not fail the whole run", doc.Status)
	}
	repo := doc.Repositories[0]
	if len(repo.KubernetesManifests) != 0 {
		t.Errorf("KubernetesManifests = %+v, want empty on failure", repo.KubernetesManifests)
	}
	if repo.KubernetesAnalysisError == "" {
		t.Error("KubernetesAnalysisError is empty, want a recorded failure")
	}
}

func TestRun_KubernetesDirectoryListingFailureRecordedWithoutFailingRun(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "/repository/tree") {
			switch r.URL.Query().Get("path") {
			case "":
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`[{"id":"a","name":"kubernetes","type":"tree","path":"kubernetes"}]`))
			case "kubernetes":
				w.WriteHeader(http.StatusInternalServerError)
			default:
				t.Errorf("unexpected tree request for path %q", r.URL.Query().Get("path"))
			}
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

	if doc.Status != inventory.StatusSuccess {
		t.Fatalf("Status = %q, want success", doc.Status)
	}
	repo := doc.Repositories[0]
	if len(repo.KubernetesManifests) != 0 {
		t.Errorf("KubernetesManifests = %+v, want empty on failure", repo.KubernetesManifests)
	}
	if repo.KubernetesAnalysisError == "" {
		t.Error("KubernetesAnalysisError is empty, want a recorded failure - the kubernetes/ directory listing itself failed")
	}
}

func TestRun_KubernetesAnalysisSkippedWhenStructureFetchFailed(t *testing.T) {
	k8sRequested := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/repository/files/") || strings.Contains(r.URL.Path, "kubernetes") {
			k8sRequested = true
		}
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

	repo := doc.Repositories[0]
	if k8sRequested {
		t.Error("a Kubernetes-related fetch was attempted despite the structure fetch itself having already failed")
	}
	if repo.KubernetesAnalysisError != repo.StructureError {
		t.Errorf("KubernetesAnalysisError = %q, want it to match StructureError (%q) - same root cause", repo.KubernetesAnalysisError, repo.StructureError)
	}
}

func TestRun_KubernetesAnalysisStopsOnAuthFailureAndShortCircuitsLaterRepos(t *testing.T) {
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
		if r.KubernetesAnalysisError == "" {
			t.Errorf("repository %q: KubernetesAnalysisError is empty, want the auth failure recorded", r.Name)
		}
	}
	if doc.Repositories[1].StructureError == "" {
		t.Error("repo 2 StructureError is empty, want the systemic auth failure from repo 1 to have short-circuited repo 2's structure fetch too")
	}
}

type treeCallRecorder struct {
	paths []string
}

func newTreeCallRecorder() *treeCallRecorder { return &treeCallRecorder{} }

func (r *treeCallRecorder) record(path string) { r.paths = append(r.paths, path) }
func (r *treeCallRecorder) count() int         { return len(r.paths) }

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
