package gitlab

import (
	"context"
	"net/url"
	"strconv"
)

// ListProjects returns the projects visible to the authenticated identity
// (GET /api/v4/projects), scoped to membership unless the Client was
// constructed with allProjects=true, transparently following pagination
// via the X-Next-Page response header.
//
// If a page fails, the projects already gathered from prior pages are
// still returned alongside the error, so a partial failure does not
// discard evidence that was already successfully collected.
func (c *Client) ListProjects(ctx context.Context) ([]Project, error) {
	return paginate(ctx, c.listProjectsPage)
}

func (c *Client) listProjectsPage(ctx context.Context, page int) ([]Project, string, error) {
	q := url.Values{}
	q.Set("per_page", strconv.Itoa(defaultPerPage))
	q.Set("page", strconv.Itoa(page))
	if !c.allProjects {
		q.Set("membership", "true")
	}

	var projects []Project
	nextPage, err := c.doGet(ctx, c.buildURL("/api/v4/projects", q), &projects)
	if err != nil {
		return nil, "", err
	}
	return projects, nextPage, nil
}
