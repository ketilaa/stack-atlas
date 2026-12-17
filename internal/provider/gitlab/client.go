// Package gitlab implements a minimal, read-only client for the GitLab
// REST API, scoped to what stack-atlas needs for repository discovery.
package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ErrAuthentication indicates the GitLab API rejected the configured
// access token (HTTP 401/403). It never carries the token itself.
var ErrAuthentication = errors.New("gitlab: authentication failed (check the access token and its scope)")

// APIError represents a non-2xx response from the GitLab API that was not
// an authentication failure. It intentionally does not retain the response
// body, since GitLab error payloads can echo back request details.
type APIError struct {
	StatusCode int
}

func (e *APIError) Error() string {
	return fmt.Sprintf("gitlab API request failed with status %d", e.StatusCode)
}

const defaultPerPage = 100

// Client is a read-only GitLab API client.
type Client struct {
	baseURL     string
	token       string
	allProjects bool
	httpClient  *http.Client
}

// NewClient builds a Client for the given GitLab instance base URL
// (e.g. "https://gitlab.example.com") using the provided personal access
// token. The token is only ever sent as the PRIVATE-TOKEN header on
// requests to baseURL.
//
// By default, ListProjects only returns projects the token owner is a
// member of. Passing allProjects=true widens that to every project
// visible to the token (including public/internal-visibility projects
// the owner was never explicitly added to).
func NewClient(baseURL, token string, allProjects bool) *Client {
	return &Client{
		baseURL:     baseURL,
		token:       token,
		allProjects: allProjects,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
			// Never follow redirects: Go's default client only strips
			// Authorization/Cookie headers on a cross-host redirect, not
			// our custom PRIVATE-TOKEN header, which would otherwise risk
			// sending the access token to an unintended host. The GitLab
			// API has no legitimate reason to redirect this endpoint, so
			// a 3xx response is surfaced as an APIError instead.
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// ListProjects returns the projects visible to the authenticated identity
// (GET /api/v4/projects), scoped to membership unless the Client was
// constructed with allProjects=true, transparently following pagination
// via the X-Next-Page response header.
//
// If a page fails, the projects already gathered from prior pages are
// still returned alongside the error, so a partial failure does not
// discard evidence that was already successfully collected.
func (c *Client) ListProjects(ctx context.Context) ([]Project, error) {
	var all []Project
	page := 1
	visited := map[int]bool{}

	for {
		if visited[page] {
			return all, fmt.Errorf("gitlab: pagination did not advance past page %d; aborting", page)
		}
		visited[page] = true

		projects, nextPage, err := c.listProjectsPage(ctx, page)
		if err != nil {
			return all, err
		}
		all = append(all, projects...)

		if nextPage == "" {
			break
		}
		next, err := strconv.Atoi(nextPage)
		if err != nil {
			break
		}
		page = next
	}

	return all, nil
}

func (c *Client) listProjectsPage(ctx context.Context, page int) ([]Project, string, error) {
	url := fmt.Sprintf("%s/api/v4/projects?per_page=%d&page=%d", c.baseURL, defaultPerPage, page)
	if !c.allProjects {
		url += "&membership=true"
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", fmt.Errorf("gitlab: building request: %w", err)
	}
	req.Header.Set("PRIVATE-TOKEN", c.token)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("gitlab: request to %s failed: %w", c.baseURL, redactError(err, c.token))
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, "", ErrAuthentication
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", &APIError{StatusCode: resp.StatusCode}
	}

	var projects []Project
	if err := json.NewDecoder(resp.Body).Decode(&projects); err != nil {
		return nil, "", fmt.Errorf("gitlab: decoding response: %w", err)
	}

	return projects, resp.Header.Get("X-Next-Page"), nil
}

// redactError strips any accidental occurrence of the token from a
// low-level transport error (e.g. a DNS or TLS error that might echo back
// the request URL) before it is wrapped and surfaced.
func redactError(err error, token string) error {
	if err == nil || token == "" {
		return err
	}
	msg := err.Error()
	if !strings.Contains(msg, token) {
		return err
	}
	return errors.New(strings.ReplaceAll(msg, token, "[REDACTED]"))
}
