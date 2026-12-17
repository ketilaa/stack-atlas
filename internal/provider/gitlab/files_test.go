package gitlab_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ketilaa/stack-atlas/internal/provider/gitlab"
)

func TestGetRawFile_ReturnsContent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("PRIVATE-TOKEN"); got != testToken {
			t.Errorf("PRIVATE-TOKEN header = %q, want %q", got, testToken)
		}
		wantPath := "/api/v4/projects/42/repository/files/Dockerfile/raw"
		if r.URL.Path != wantPath {
			t.Errorf("request path = %q, want %q", r.URL.Path, wantPath)
		}
		if got := r.URL.Query().Get("ref"); got != "main" {
			t.Errorf("ref query param = %q, want main", got)
		}
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("FROM golang:1.25\n"))
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	content, err := client.GetRawFile(context.Background(), 42, "main", "Dockerfile")
	if err != nil {
		t.Fatalf("GetRawFile() returned unexpected error: %v", err)
	}
	if string(content) != "FROM golang:1.25\n" {
		t.Errorf("content = %q, want %q", content, "FROM golang:1.25\n")
	}
}

func TestGetRawFile_EncodesNestedPath(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wantPath := "/api/v4/projects/42/repository/files/backend%2FDockerfile/raw"
		if r.URL.EscapedPath() != wantPath {
			t.Errorf("escaped request path = %q, want %q", r.URL.EscapedPath(), wantPath)
		}
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("FROM node:20\n"))
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	if _, err := client.GetRawFile(context.Background(), 42, "main", "backend/Dockerfile"); err != nil {
		t.Fatalf("GetRawFile() returned unexpected error: %v", err)
	}
}

func TestGetRawFile_NeverLeaksTokenInURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.RawQuery, testToken) {
			t.Errorf("token leaked into request URL: %s", r.URL.String())
		}
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("FROM scratch\n"))
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	if _, err := client.GetRawFile(context.Background(), 42, "main", "Dockerfile"); err != nil {
		t.Fatalf("GetRawFile() returned unexpected error: %v", err)
	}
}

func TestGetRawFile_NotFound(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	_, err := client.GetRawFile(context.Background(), 42, "main", "Dockerfile")
	var apiErr *gitlab.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v (%T), want *gitlab.APIError", err, err)
	}
	if apiErr.StatusCode != http.StatusNotFound {
		t.Errorf("StatusCode = %d, want 404", apiErr.StatusCode)
	}
}

func TestGetRawFile_AuthenticationFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	_, err := client.GetRawFile(context.Background(), 42, "main", "Dockerfile")
	if !errors.Is(err, gitlab.ErrAuthentication) {
		t.Fatalf("err = %v, want ErrAuthentication", err)
	}
	if strings.Contains(err.Error(), testToken) {
		t.Errorf("error message leaks the access token: %v", err)
	}
}

func TestGetRawFile_RefusesOversizedFile(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write(make([]byte, 2<<20)) // 2 MiB, over the 1 MiB limit
	}))
	defer server.Close()

	client := gitlab.NewClient(server.URL, testToken, false)
	_, err := client.GetRawFile(context.Background(), 42, "main", "Dockerfile")
	if err == nil {
		t.Fatal("GetRawFile() expected an error for an oversized file, got nil")
	}
}

func TestGetRawFile_DoesNotFollowCrossHostRedirect(t *testing.T) {
	var otherHostHit bool
	otherHost := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherHostHit = true
		w.WriteHeader(http.StatusOK)
	}))
	defer otherHost.Close()

	redirecting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, otherHost.URL+"/elsewhere", http.StatusFound)
	}))
	defer redirecting.Close()

	client := gitlab.NewClient(redirecting.URL, testToken, false)
	_, err := client.GetRawFile(context.Background(), 42, "main", "Dockerfile")
	if err == nil {
		t.Fatal("GetRawFile() expected an error for a redirect response, got nil")
	}
	if otherHostHit {
		t.Error("client followed the redirect to a different host")
	}
}
