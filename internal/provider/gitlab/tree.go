package gitlab

import (
	"context"
	"fmt"
)

// ListTree returns the entries (files, directories, and submodules) at
// path within the given project's repository, at ref. path="" lists the
// repository root. It does not recurse into subdirectories on its own -
// callers walk deeper by calling it again with a subdirectory's path.
// Pagination is followed transparently via the X-Next-Page response
// header.
//
// If a page fails, the entries already gathered from prior pages are
// still returned alongside the error, matching ListProjects's partial-
// result behavior.
func (c *Client) ListTree(ctx context.Context, projectID int, ref, path string) ([]TreeEntry, error) {
	return paginate(ctx, func(ctx context.Context, page int) ([]TreeEntry, string, error) {
		return c.listTreePage(ctx, projectID, ref, path, page)
	})
}

func (c *Client) listTreePage(ctx context.Context, projectID int, ref, path string, page int) ([]TreeEntry, string, error) {
	q := paginationQuery(page)
	q.Set("ref", ref)
	if path != "" {
		q.Set("path", path)
	}

	endpoint := fmt.Sprintf("/api/v4/projects/%d/repository/tree", projectID)

	var entries []TreeEntry
	nextPage, err := c.doGet(ctx, c.buildURL(endpoint, q), &entries)
	if err != nil {
		return nil, "", err
	}
	return entries, nextPage, nil
}
