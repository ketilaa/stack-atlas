// Package config loads and validates stack-atlas runtime configuration.
//
// Secrets (the GitLab access token) are only ever accepted via environment
// variables, never via command-line flags, so they cannot leak through
// shell history or process listings.
package config

import (
	"fmt"
	"net/url"
	"strings"
)

const (
	envGitLabURL   = "STACK_ATLAS_GITLAB_URL"
	envGitLabToken = "STACK_ATLAS_GITLAB_TOKEN"
)

// Config holds the resolved settings for a single discovery run.
type Config struct {
	GitLabURL   string
	GitLabToken string
	OutputPath  string
}

// LookupFunc resolves an environment variable by name, mirroring the
// signature of os.LookupEnv so tests can inject a fake environment.
type LookupFunc func(key string) (string, bool)

// Load builds a Config from environment variables and the given output
// path, returning an error describing what is missing or invalid. The
// returned error never includes secret values.
func Load(lookup LookupFunc, outputPath string) (Config, error) {
	rawURL, ok := lookup(envGitLabURL)
	if !ok || strings.TrimSpace(rawURL) == "" {
		return Config{}, fmt.Errorf("%s is required (e.g. https://gitlab.example.com)", envGitLabURL)
	}

	token, ok := lookup(envGitLabToken)
	if !ok || strings.TrimSpace(token) == "" {
		return Config{}, fmt.Errorf("%s is required; use a read-only GitLab personal access token with the read_api scope", envGitLabToken)
	}

	normalizedURL, err := normalizeGitLabURL(rawURL)
	if err != nil {
		return Config{}, fmt.Errorf("%s is invalid: %w", envGitLabURL, err)
	}

	if strings.TrimSpace(outputPath) == "" {
		return Config{}, fmt.Errorf("output path is required")
	}

	return Config{
		GitLabURL:   normalizedURL,
		GitLabToken: token,
		OutputPath:  outputPath,
	}, nil
}

func normalizeGitLabURL(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("not a valid URL: %w", err)
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return "", fmt.Errorf("must use http or https scheme, got %q", parsed.Scheme)
	}
	if parsed.Host == "" {
		return "", fmt.Errorf("must include a host")
	}
	return strings.TrimRight(parsed.String(), "/"), nil
}
