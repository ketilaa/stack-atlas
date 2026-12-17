package gitlab_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ketilaa/stack-atlas/internal/provider/gitlab"
)

func TestListTree_SinglePage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assertTreeRequest(t, r, 42, "main")
		writeTreePage(w, []gitlab.TreeEntry{
			{ID: "a1", Name: "cmd", Type: "tree", Path: "cmd", Mode: "040000"},
			{ID: "b2", Name: "go.mod", Type: "blob", Path: "go.mod", Mode: "100644"},
		}, "")
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	entries, err := client.ListTree(context.Background(), 42, "main", "")
	if err != nil {
		t.Fatalf("ListTree() returned unexpected error: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2", len(entries))
	}
	if entries[0].Name != "cmd" || entries[0].Type != "tree" {
		t.Errorf("unexpected entry[0]: %+v", entries[0])
	}
	if entries[1].Name != "go.mod" || entries[1].Type != "blob" {
		t.Errorf("unexpected entry[1]: %+v", entries[1])
	}
}

func TestListTree_MultiplePages(t *testing.T) {
	pages := [][]gitlab.TreeEntry{
		{{ID: "1", Name: "a", Type: "blob", Path: "a"}},
		{{ID: "2", Name: "b", Type: "blob", Path: "b"}},
	}
	requestCount := 0

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assertTreeRequest(t, r, 42, "main")
		page := r.URL.Query().Get("page")
		idx := 0
		if page == "2" {
			idx = 1
		}
		requestCount++
		next := ""
		if idx == 0 {
			next = "2"
		}
		writeTreePage(w, pages[idx], next)
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	entries, err := client.ListTree(context.Background(), 42, "main", "")
	if err != nil {
		t.Fatalf("ListTree() returned unexpected error: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries across pages, want 2", len(entries))
	}
	if requestCount != 2 {
		t.Errorf("got %d requests, want 2", requestCount)
	}
}

func TestListTree_EmptyList(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assertTreeRequest(t, r, 42, "main")
		writeTreePage(w, []gitlab.TreeEntry{}, "")
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	entries, err := client.ListTree(context.Background(), 42, "main", "")
	if err != nil {
		t.Fatalf("ListTree() returned unexpected error: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("got %d entries, want 0", len(entries))
	}
}

func TestListTree_UsesRefQueryParam(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("ref"); got != "release/1.0" {
			t.Errorf("ref query param = %q, want %q", got, "release/1.0")
		}
		writeTreePage(w, nil, "")
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	if _, err := client.ListTree(context.Background(), 42, "release/1.0", ""); err != nil {
		t.Fatalf("ListTree() returned unexpected error: %v", err)
	}
}

func TestListTree_RootPathOmitsPathQueryParam(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("path") {
			t.Errorf("expected no path query param for root, got %q", r.URL.Query().Get("path"))
		}
		writeTreePage(w, nil, "")
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	if _, err := client.ListTree(context.Background(), 42, "main", ""); err != nil {
		t.Fatalf("ListTree() returned unexpected error: %v", err)
	}
}

func TestListTree_SubdirectoryUsesPathQueryParam(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("path"); got != "backend/src" {
			t.Errorf("path query param = %q, want %q", got, "backend/src")
		}
		writeTreePage(w, []gitlab.TreeEntry{
			{ID: "a", Name: "pom.xml", Type: "blob", Path: "backend/src/pom.xml"},
		}, "")
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	entries, err := client.ListTree(context.Background(), 42, "main", "backend/src")
	if err != nil {
		t.Fatalf("ListTree() returned unexpected error: %v", err)
	}
	if len(entries) != 1 || entries[0].Path != "backend/src/pom.xml" {
		t.Errorf("entries = %+v, want a single backend/src/pom.xml entry", entries)
	}
}

func TestListTree_AuthenticationFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	_, err := client.ListTree(context.Background(), 42, "main", "")
	if !errors.Is(err, gitlab.ErrAuthentication) {
		t.Fatalf("err = %v, want ErrAuthentication", err)
	}
	if strings.Contains(err.Error(), testToken) {
		t.Errorf("error message leaks the access token: %v", err)
	}
}

func TestListTree_ServerError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	_, err := client.ListTree(context.Background(), 42, "main", "")
	var apiErr *gitlab.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v (%T), want *gitlab.APIError", err, err)
	}
	if apiErr.StatusCode != http.StatusNotFound {
		t.Errorf("StatusCode = %d, want 404", apiErr.StatusCode)
	}
}

func TestListTree_PartialResultsReturnedOnLaterPageFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "2" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		writeTreePage(w, []gitlab.TreeEntry{{ID: "1", Name: "a", Type: "blob", Path: "a"}}, "2")
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	entries, err := client.ListTree(context.Background(), 42, "main", "")
	if err == nil {
		t.Fatal("ListTree() expected an error from the failing second page, got nil")
	}
	if len(entries) != 1 || entries[0].Name != "a" {
		t.Errorf("entries = %+v, want the single entry from page 1 preserved", entries)
	}
}

func TestListTree_AbortsOnNonAdvancingPagination(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeTreePage(w, []gitlab.TreeEntry{{ID: "1", Name: "a", Type: "blob", Path: "a"}}, "1")
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	done := make(chan struct{})
	var err error
	go func() {
		_, err = client.ListTree(context.Background(), 42, "main", "")
		close(done)
	}()

	select {
	case <-done:
		if err == nil {
			t.Fatal("ListTree() expected an error for non-advancing pagination, got nil")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ListTree() did not terminate on non-advancing pagination")
	}
}

func assertTreeRequest(t *testing.T, r *http.Request, projectID int, ref string) {
	t.Helper()
	if got := r.Header.Get("PRIVATE-TOKEN"); got != testToken {
		t.Errorf("PRIVATE-TOKEN header = %q, want %q", got, testToken)
	}
	wantPath := fmt.Sprintf("/api/v4/projects/%d/repository/tree", projectID)
	if r.URL.Path != wantPath {
		t.Errorf("request path = %q, want %q", r.URL.Path, wantPath)
	}
	if got := r.URL.Query().Get("ref"); got != ref {
		t.Errorf("ref query param = %q, want %q", got, ref)
	}
}

func writeTreePage(w http.ResponseWriter, entries []gitlab.TreeEntry, nextPage string) {
	if nextPage != "" {
		w.Header().Set("X-Next-Page", nextPage)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if entries == nil {
		entries = []gitlab.TreeEntry{}
	}
	_ = json.NewEncoder(w).Encode(entries)
}
