// Package discovery orchestrates a provider client and maps its
// provider-specific results onto the generic inventory schema. It is the
// only package allowed to depend on both a provider package and the
// inventory package, keeping that mapping concern in one place.
package discovery

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/ketilaa/stack-atlas/internal/inventory"
	"github.com/ketilaa/stack-atlas/internal/provider/gitlab"
)

// Run discovers repositories from the given GitLab client and assembles a
// versioned inventory Document. It never returns an error itself: any
// collection failure is captured as part of the returned Document so
// callers always have a well-formed, traceable result to act on or write
// out, consistent with distinguishing facts, unknowns and failures.
func Run(ctx context.Context, client *gitlab.Client, instanceURL string, collectedAt time.Time) inventory.Document {
	projects, err := client.ListProjects(ctx)

	repos := make([]inventory.Repository, len(projects))
	for i, p := range projects {
		repos[i] = mapRepository(p)
	}

	if err != nil {
		return inventory.NewDocument("gitlab", instanceURL, collectedAt, repos, []string{describeError(err)})
	}

	return inventory.NewDocument("gitlab", instanceURL, collectedAt, repos, nil)
}

func mapRepository(p gitlab.Project) inventory.Repository {
	return inventory.Repository{
		Provider:          "gitlab",
		ProviderID:        strconv.Itoa(p.ID),
		Name:              p.Name,
		PathWithNamespace: p.PathWithNamespace,
		DefaultBranch:     p.DefaultBranch,
		WebURL:            p.WebURL,
		Archived:          p.Archived,
		LastActivityAt:    p.LastActivityAt,
	}
}

// describeError turns a provider error into a message safe to include in
// the inventory document. The gitlab client already guarantees its errors
// never contain the access token, so this only adds classification.
func describeError(err error) string {
	switch {
	case errors.Is(err, gitlab.ErrAuthentication):
		return "gitlab: authentication failed; verify the access token and its read_api scope"
	default:
		var apiErr *gitlab.APIError
		if errors.As(err, &apiErr) {
			return "gitlab: " + apiErr.Error()
		}
		return "gitlab: " + err.Error()
	}
}
