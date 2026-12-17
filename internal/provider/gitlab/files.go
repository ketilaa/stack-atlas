package gitlab

import (
	"context"
	"fmt"
	"io"
	"net/url"
)

// maxRawFileSize bounds how much of a single file's content GetRawFile
// will read. Generous for the small text files (e.g. Dockerfiles) this
// client reads, while refusing to read an unbounded amount of data from
// a single response - a defensive bound on a brand new kind of request
// (actual file content, not just metadata).
const maxRawFileSize = 1 << 20 // 1 MiB

// GetRawFile returns the raw content of filePath in the given project's
// repository, at ref. It refuses (returns an error) rather than
// silently truncating a file larger than maxRawFileSize, since parsing
// truncated content could be worse than not parsing it at all.
func (c *Client) GetRawFile(ctx context.Context, projectID int, ref, filePath string) ([]byte, error) {
	q := url.Values{}
	q.Set("ref", ref)

	endpoint := fmt.Sprintf("/api/v4/projects/%d/repository/files/%s/raw", projectID, url.PathEscape(filePath))

	resp, err := c.doRequest(ctx, c.buildURL(endpoint, q), "")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxRawFileSize+1))
	if err != nil {
		return nil, fmt.Errorf("gitlab: reading file content: %w", err)
	}
	if len(data) > maxRawFileSize {
		return nil, fmt.Errorf("gitlab: file %s exceeds %d bytes, refusing to process", filePath, maxRawFileSize)
	}

	return data, nil
}
