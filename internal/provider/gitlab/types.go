package gitlab

// Project is the subset of the GitLab Projects API response
// (GET /api/v4/projects) that stack-atlas currently collects.
//
// See: https://docs.gitlab.com/ee/api/projects.html
type Project struct {
	ID                int    `json:"id"`
	Name              string `json:"name"`
	PathWithNamespace string `json:"path_with_namespace"`
	DefaultBranch     string `json:"default_branch"`
	WebURL            string `json:"web_url"`
	Archived          bool   `json:"archived"`
	LastActivityAt    string `json:"last_activity_at"`
}

// TreeEntry is a single entry from the GitLab Repository Tree API
// (GET /api/v4/projects/:id/repository/tree). Type is "blob" (file),
// "tree" (directory), or "commit" (a submodule reference).
//
// See: https://docs.gitlab.com/ee/api/repositories.html#list-repository-tree
type TreeEntry struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
	Path string `json:"path"`
	Mode string `json:"mode"`
}
