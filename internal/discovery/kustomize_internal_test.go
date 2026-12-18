package discovery

import (
	"testing"

	"github.com/ketilaa/stack-atlas/internal/inventory"
)

// Internal (white-box) test so it can call kustomizationFiles directly
// - targets the file-name-priority behavior its own doc comment
// claims, without needing a full discovery.Run httptest fixture.
func TestKustomizationFiles_AmbiguousDirectoryPicksOnlyHighestPriority(t *testing.T) {
	entries := []inventory.Entry{
		{Name: "kustomization.yml", Path: "overlay/kustomization.yml", Type: "file"},
		{Name: "kustomization.yaml", Path: "overlay/kustomization.yaml", Type: "file"},
		{Name: "deployment.yaml", Path: "overlay/deployment.yaml", Type: "file"},
	}
	got := kustomizationFiles(entries)
	if len(got) != 1 {
		t.Fatalf("kustomizationFiles(...) = %+v, want exactly 1 - a directory with both kustomization.yaml and kustomization.yml is ambiguous, and kustomize itself would only ever use one", got)
	}
	if got[0].Path != "overlay/kustomization.yaml" {
		t.Errorf("got %q, want kustomization.yaml (higher priority than kustomization.yml per detect.KustomizationFileNames)", got[0].Path)
	}
}

func TestKustomizationFiles_NoMatchesReturnsEmpty(t *testing.T) {
	entries := []inventory.Entry{
		{Name: "deployment.yaml", Path: "overlay/deployment.yaml", Type: "file"},
	}
	if got := kustomizationFiles(entries); len(got) != 0 {
		t.Errorf("kustomizationFiles(...) = %+v, want empty", got)
	}
}
