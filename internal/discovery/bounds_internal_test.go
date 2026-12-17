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
