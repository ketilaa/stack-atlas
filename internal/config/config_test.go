package config_test

import (
	"testing"

	"github.com/ketilaa/stack-atlas/internal/config"
)

func TestLoad_ValidEnvironment(t *testing.T) {
	env := map[string]string{
		"STACK_ATLAS_GITLAB_URL":   "https://gitlab.example.com",
		"STACK_ATLAS_GITLAB_TOKEN": "glpat-secret-token",
	}

	cfg, err := config.Load(lookup(env), "inventory.json")
	if err != nil {
		t.Fatalf("Load() returned unexpected error: %v", err)
	}

	if cfg.GitLabURL != "https://gitlab.example.com" {
		t.Errorf("GitLabURL = %q, want %q", cfg.GitLabURL, "https://gitlab.example.com")
	}
	if cfg.GitLabToken != "glpat-secret-token" {
		t.Errorf("GitLabToken = %q, want %q", cfg.GitLabToken, "glpat-secret-token")
	}
	if cfg.OutputPath != "inventory.json" {
		t.Errorf("OutputPath = %q, want %q", cfg.OutputPath, "inventory.json")
	}
}

func TestLoad_TrimsTrailingSlashFromURL(t *testing.T) {
	env := map[string]string{
		"STACK_ATLAS_GITLAB_URL":   "https://gitlab.example.com/",
		"STACK_ATLAS_GITLAB_TOKEN": "glpat-secret-token",
	}

	cfg, err := config.Load(lookup(env), "inventory.json")
	if err != nil {
		t.Fatalf("Load() returned unexpected error: %v", err)
	}

	if cfg.GitLabURL != "https://gitlab.example.com" {
		t.Errorf("GitLabURL = %q, want trailing slash trimmed", cfg.GitLabURL)
	}
}

func TestLoad_MissingURL(t *testing.T) {
	env := map[string]string{
		"STACK_ATLAS_GITLAB_TOKEN": "glpat-secret-token",
	}

	_, err := config.Load(lookup(env), "inventory.json")
	if err == nil {
		t.Fatal("Load() expected error for missing URL, got nil")
	}
}

func TestLoad_MissingToken(t *testing.T) {
	env := map[string]string{
		"STACK_ATLAS_GITLAB_URL": "https://gitlab.example.com",
	}

	_, err := config.Load(lookup(env), "inventory.json")
	if err == nil {
		t.Fatal("Load() expected error for missing token, got nil")
	}
}

func TestLoad_MissingTokenErrorDoesNotLeakOtherValues(t *testing.T) {
	env := map[string]string{
		"STACK_ATLAS_GITLAB_URL": "https://gitlab.example.com",
	}

	_, err := config.Load(lookup(env), "inventory.json")
	if err == nil {
		t.Fatal("expected error")
	}
	// Defensive: the error message must never be able to contain a token value,
	// since none was supplied this also guards against accidental interpolation bugs.
	if containsSecret(err.Error(), "glpat") {
		t.Errorf("error message unexpectedly references a token-like value: %v", err)
	}
}

func TestLoad_InvalidURLScheme(t *testing.T) {
	env := map[string]string{
		"STACK_ATLAS_GITLAB_URL":   "ftp://gitlab.example.com",
		"STACK_ATLAS_GITLAB_TOKEN": "glpat-secret-token",
	}

	_, err := config.Load(lookup(env), "inventory.json")
	if err == nil {
		t.Fatal("Load() expected error for invalid URL scheme, got nil")
	}
}

func TestLoad_MissingOutputPath(t *testing.T) {
	env := map[string]string{
		"STACK_ATLAS_GITLAB_URL":   "https://gitlab.example.com",
		"STACK_ATLAS_GITLAB_TOKEN": "glpat-secret-token",
	}

	_, err := config.Load(lookup(env), "")
	if err == nil {
		t.Fatal("Load() expected error for empty output path, got nil")
	}
}

func lookup(env map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		v, ok := env[key]
		return v, ok
	}
}

func containsSecret(haystack, needle string) bool {
	return len(needle) > 0 && (len(haystack) >= len(needle)) &&
		(indexOf(haystack, needle) >= 0)
}

func indexOf(haystack, needle string) int {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return i
		}
	}
	return -1
}
