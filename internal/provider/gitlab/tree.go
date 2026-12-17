package gitlab

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
)

// ListTopLevelTree returns the top-level entries (files, directories, and
// submodules) at the root of the given project's repository, at ref,
// transparently following pagination via the X-Next-Page response
// header. It does not recurse into subdirectories.
//
// If a page fails, the entries already gathered from prior pages are
// still returned alongside the error, matching ListProjects's partial-
// result behavior.
func (c *Client) ListTopLevelTree(ctx context.Context, projectID int, ref string) ([]TreeEntry, error) {
	return paginate(ctx, func(ctx context.Context, page int) ([]TreeEntry, string, error) {
		return c.listTreePage(ctx, projectID, ref, page)
	})
}

func (c *Client) listTreePage(ctx context.Context, projectID int, ref string, page int) ([]TreeEntry, string, error) {
	q := url.Values{}
	q.Set("ref", ref)
	q.Set("per_page", strconv.Itoa(defaultPerPage))
	q.Set("page", strconv.Itoa(page))

	path := fmt.Sprintf("/api/v4/projects/%d/repository/tree", projectID)

	var entries []TreeEntry
	nextPage, err := c.doGet(ctx, c.buildURL(path, q), &entries)
	if err != nil {
		return nil, "", err
	}
	return entries, nextPage, nil
}
