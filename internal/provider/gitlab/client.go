// Package gitlab implements a minimal, read-only client for the GitLab
// REST API, scoped to what stack-atlas needs for repository discovery.
package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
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
	return fmt.Sprintf("API request failed with status %d", e.StatusCode)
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

// buildURL joins a path on the GitLab base URL with an encoded query
// string, escaping values (branch names, paths, etc.) correctly rather
// than relying on manual string concatenation.
func (c *Client) buildURL(path string, query url.Values) string {
	u := c.baseURL + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	return u
}

// paginationQuery returns the per_page/page query parameters shared by
// every paginated list endpoint this client calls. Callers add any
// endpoint-specific parameters on top.
func paginationQuery(page int) url.Values {
	q := url.Values{}
	q.Set("per_page", strconv.Itoa(defaultPerPage))
	q.Set("page", strconv.Itoa(page))
	return q
}

// doRequest issues an authenticated GET request and returns the raw
// response once it's confirmed successful (status 2xx). accept sets the
// Accept header if non-empty - callers reading JSON pass
// "application/json"; callers reading raw file content pass "" to send
// no preference. The caller is responsible for closing resp.Body and
// reading it however it needs to - shared by every GitLab endpoint this
// client calls, regardless of response shape.
func (c *Client) doRequest(ctx context.Context, endpoint, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("gitlab: building request: %w", err)
	}
	req.Header.Set("PRIVATE-TOKEN", c.token)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("gitlab: request to %s failed: %w", c.baseURL, redactError(err, c.token))
	}

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		resp.Body.Close()
		return nil, ErrAuthentication
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		resp.Body.Close()
		return nil, &APIError{StatusCode: resp.StatusCode}
	}

	return resp, nil
}

// doGet issues an authenticated GET request and decodes a JSON response
// into dst, returning the X-Next-Page header for pagination. Shared by
// every paginated GitLab list endpoint this client calls.
func (c *Client) doGet(ctx context.Context, endpoint string, dst any) (nextPage string, err error) {
	resp, err := c.doRequest(ctx, endpoint, "application/json")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if err := json.NewDecoder(resp.Body).Decode(dst); err != nil {
		return "", fmt.Errorf("gitlab: decoding response: %w", err)
	}

	return resp.Header.Get("X-Next-Page"), nil
}

// paginate repeatedly calls fetchPage, following GitLab's X-Next-Page
// response header, accumulating every page's items. If a page fails,
// whatever was gathered from prior pages is still returned alongside the
// error, so a partial failure doesn't discard already-collected evidence.
// It aborts with an error instead of looping forever if the next page
// ever fails to advance (e.g. a misbehaving proxy).
func paginate[T any](ctx context.Context, fetchPage func(ctx context.Context, page int) ([]T, string, error)) ([]T, error) {
	var all []T
	page := 1
	visited := map[int]bool{}

	for {
		if visited[page] {
			return all, fmt.Errorf("gitlab: pagination did not advance past page %d; aborting", page)
		}
		visited[page] = true

		items, nextPage, err := fetchPage(ctx, page)
		if err != nil {
			return all, err
		}
		all = append(all, items...)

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
