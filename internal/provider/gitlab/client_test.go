package gitlab_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ketilaa/stack-atlas/internal/provider/gitlab"
)

const testToken = "glpat-super-secret-test-token"

func TestListProjects_SinglePage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assertRequest(t, r)
		writeProjectsPage(w, []gitlab.Project{
			{ID: 1, Name: "alpha", PathWithNamespace: "group/alpha", DefaultBranch: "main", WebURL: "https://gitlab.example.com/group/alpha", Archived: false, LastActivityAt: "2026-01-01T00:00:00Z"},
			{ID: 2, Name: "beta", PathWithNamespace: "group/beta", DefaultBranch: "main", WebURL: "https://gitlab.example.com/group/beta", Archived: true, LastActivityAt: "2026-01-02T00:00:00Z"},
		}, "")
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken)
	projects, err := client.ListProjects(context.Background())
	if err != nil {
		t.Fatalf("ListProjects() returned unexpected error: %v", err)
	}
	if len(projects) != 2 {
		t.Fatalf("got %d projects, want 2", len(projects))
	}
	if projects[0].Name != "alpha" || projects[1].Name != "beta" {
		t.Errorf("unexpected project contents: %+v", projects)
	}
}

func TestListProjects_MultiplePages(t *testing.T) {
	pages := [][]gitlab.Project{
		{{ID: 1, Name: "p1"}, {ID: 2, Name: "p2"}},
		{{ID: 3, Name: "p3"}, {ID: 4, Name: "p4"}},
		{{ID: 5, Name: "p5"}},
	}
	requestCount := 0

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assertRequest(t, r)
		page := r.URL.Query().Get("page")
		if page == "" {
			page = "1"
		}
		var idx int
		fmt.Sscanf(page, "%d", &idx)
		idx-- // zero-based

		requestCount++
		if idx < 0 || idx >= len(pages) {
			t.Fatalf("unexpected page requested: %s", page)
		}

		next := ""
		if idx+1 < len(pages) {
			next = fmt.Sprintf("%d", idx+2)
		}
		writeProjectsPage(w, pages[idx], next)
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken)
	projects, err := client.ListProjects(context.Background())
	if err != nil {
		t.Fatalf("ListProjects() returned unexpected error: %v", err)
	}
	if len(projects) != 5 {
		t.Fatalf("got %d projects across pages, want 5", len(projects))
	}
	if requestCount != 3 {
		t.Errorf("got %d requests, want 3 (one per page)", requestCount)
	}
}

func TestListProjects_EmptyList(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assertRequest(t, r)
		writeProjectsPage(w, []gitlab.Project{}, "")
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken)
	projects, err := client.ListProjects(context.Background())
	if err != nil {
		t.Fatalf("ListProjects() returned unexpected error: %v", err)
	}
	if len(projects) != 0 {
		t.Errorf("got %d projects, want 0", len(projects))
	}
}

func TestListProjects_AuthenticationFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"message":"401 Unauthorized"}`))
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken)
	_, err := client.ListProjects(context.Background())
	if err == nil {
		t.Fatal("ListProjects() expected error for 401 response, got nil")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "auth") {
		t.Errorf("expected error to mention authentication, got: %v", err)
	}
	if strings.Contains(err.Error(), testToken) {
		t.Errorf("error message leaks the access token: %v", err)
	}
}

func TestListProjects_ServerError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("internal server error"))
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken)
	_, err := client.ListProjects(context.Background())
	if err == nil {
		t.Fatal("ListProjects() expected error for 500 response, got nil")
	}
	if strings.Contains(err.Error(), testToken) {
		t.Errorf("error message leaks the access token: %v", err)
	}
}

func TestListProjects_NeverLeaksTokenInErrorOnMalformedBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("not json"))
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken)
	_, err := client.ListProjects(context.Background())
	if err == nil {
		t.Fatal("ListProjects() expected error for malformed body, got nil")
	}
	if strings.Contains(err.Error(), testToken) {
		t.Errorf("error message leaks the access token: %v", err)
	}
}

func TestListProjects_UsesPrivateTokenHeaderNotURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.RawQuery, testToken) {
			t.Errorf("token leaked into request URL: %s", r.URL.String())
		}
		if got := r.Header.Get("PRIVATE-TOKEN"); got != testToken {
			t.Errorf("PRIVATE-TOKEN header = %q, want %q", got, testToken)
		}
		writeProjectsPage(w, nil, "")
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken)
	if _, err := client.ListProjects(context.Background()); err != nil {
		t.Fatalf("ListProjects() returned unexpected error: %v", err)
	}
}

func assertRequest(t *testing.T, r *http.Request) {
	t.Helper()
	if got := r.Header.Get("PRIVATE-TOKEN"); got != testToken {
		t.Errorf("PRIVATE-TOKEN header = %q, want %q", got, testToken)
	}
	if r.URL.Path != "/api/v4/projects" {
		t.Errorf("request path = %q, want /api/v4/projects", r.URL.Path)
	}
	if r.URL.Query().Get("membership") != "true" {
		t.Errorf("expected membership=true query parameter, got %q", r.URL.Query().Get("membership"))
	}
}

func writeProjectsPage(w http.ResponseWriter, projects []gitlab.Project, nextPage string) {
	if nextPage != "" {
		w.Header().Set("X-Next-Page", nextPage)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if projects == nil {
		projects = []gitlab.Project{}
	}
	_ = json.NewEncoder(w).Encode(projects)
}
