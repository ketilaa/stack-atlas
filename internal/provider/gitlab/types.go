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
