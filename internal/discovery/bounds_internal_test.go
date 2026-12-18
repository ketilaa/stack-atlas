package discovery

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ketilaa/stack-atlas/internal/inventory"
	"github.com/ketilaa/stack-atlas/internal/provider/gitlab"
)

// Internal (white-box) test so it can reference maxSearchDirs directly
// rather than duplicating its value. Targets walkSubdirectories itself
// - the shared primitive both detectEcosystemsDeeper and
// dockerfileCandidatesDeeper are built on - rather than testing the
// same bound-exhaustion behavior twice, once per detector.
func TestWalkSubdirectories_BoundExhaustedReportsIncomplete(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		dir := r.URL.Query().Get("path")
		// Every subdirectory contains exactly one more subdirectory and
		// never satisfies `found`, so the walk never finds anything and
		// must exhaust the search bound rather than the queue.
		fmt.Fprintf(w, `[{"id":"a","name":"next","type":"tree","path":"%s/next"}]`, dir)
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, "test-token", false)
	p := gitlab.Project{ID: 1, DefaultBranch: "main"}

	// Seed more root directories than the bound allows visiting, so the
	// queue is guaranteed to still have unexplored entries left when the
	// walk stops.
	var rootEntries []inventory.Entry
	for i := 0; i < maxSearchDirs+5; i++ {
		name := fmt.Sprintf("dir%d", i)
		rootEntries = append(rootEntries, inventory.Entry{Name: name, Path: name, Type: "directory"})
	}

	entries, err := walkSubdirectories(context.Background(), client, p, rootEntries, func(entries []inventory.Entry) ([]inventory.Entry, bool) {
		return entries, false // never satisfied - forces exhausting the bound
	})
	if err == nil {
		t.Fatal("walkSubdirectories() expected an error when the search bound is exhausted with directories still unexplored, got nil")
	}
	if entries != nil {
		t.Errorf("entries = %+v, want nil (the zero value) alongside the error", entries)
	}
}

// Targets walkAllSubdirectories itself - the shared primitive
// kubernetesManifestCandidates is built on. Unlike walkSubdirectories
// (bounded only by the number of directories visited, since it stops
// at the first match), walkAllSubdirectories never stops early on its
// own, so without an independent cap on the total accumulated results,
// a repository with many manifest files spread across many
// subdirectories could turn into an unbounded number of GitLab API
// calls in the caller's later fetch phase.
func TestWalkAllSubdirectories_ResultCapReportsIncompleteAlongsidePartialResults(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		dir := r.URL.Query().Get("path")
		// Every directory has exactly one subdirectory of its own, so
		// the walk never runs out of its own queue - it must be the
		// result cap, not queue exhaustion, that stops it.
		fmt.Fprintf(w, `[{"id":"a","name":"next","type":"tree","path":"%s/next"}]`, dir)
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, "test-token", false)
	p := gitlab.Project{ID: 1, DefaultBranch: "main"}
	rootEntries := []inventory.Entry{{Name: "root", Path: "root", Type: "directory"}}

	results, err := walkAllSubdirectories(context.Background(), client, p, rootEntries, func(entries []inventory.Entry) []string {
		// A large batch per directory so the cap is reached after a
		// handful of visits, well under maxSearchDirs.
		batch := make([]string, 100)
		for i := range batch {
			batch[i] = "x"
		}
		return batch
	})
	if err == nil {
		t.Fatal("walkAllSubdirectories() expected an error once the result cap is exceeded with the walk still incomplete, got nil")
	}
	if len(results) == 0 {
		t.Error("results is empty, want the partial results collected before the cap was hit")
	}
	if len(results) > maxWalkResults {
		t.Errorf("got %d results, want at most maxWalkResults (%d)", len(results), maxWalkResults)
	}
}
