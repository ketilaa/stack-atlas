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
//
// For each discovered repository, Run also fetches its top-level
// repository structure. A single repository's structure-fetch failure is
// recorded on that repository (Repository.StructureError) and never
// fails the overall run - the rest of an otherwise-successful discovery
// is still useful evidence.
func Run(ctx context.Context, client *gitlab.Client, instanceURL string, collectedAt time.Time) inventory.Document {
	projects, err := client.ListProjects(ctx)

	repos := make([]inventory.Repository, len(projects))
	// An authentication failure on one repository's structure fetch is
	// systemic, not repository-specific - the same token is used for
	// every call, so once it fails it will fail identically for every
	// remaining repository. Stop attempting further structure fetches
	// rather than repeating the same wasted round-trip once per repo.
	authFailed := false
	for i, p := range projects {
		repos[i] = mapRepository(p)

		if authFailed {
			repos[i].TopLevelEntries = []inventory.Entry{}
			repos[i].StructureError = describeError(gitlab.ErrAuthentication)
			continue
		}

		entries, structErr := fetchStructure(ctx, client, p)
		repos[i].TopLevelEntries = entries
		if structErr != nil {
			repos[i].StructureError = describeError(structErr)
			if errors.Is(structErr, gitlab.ErrAuthentication) {
				authFailed = true
			}
		}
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

// fetchStructure returns the top-level repository structure for p. A
// project with no default branch has no commits yet - that's a fact
// (an empty repository), not a collection failure, so it's reported
// directly as an empty entry list without ever calling the API. The
// raw error (if any) is returned uninterpreted so the caller can decide
// how to classify and react to it (e.g. Run's auth-failure short-circuit).
func fetchStructure(ctx context.Context, client *gitlab.Client, p gitlab.Project) ([]inventory.Entry, error) {
	if p.DefaultBranch == "" {
		return []inventory.Entry{}, nil
	}

	tree, err := client.ListTopLevelTree(ctx, p.ID, p.DefaultBranch)
	if err != nil {
		return []inventory.Entry{}, err
	}

	entries := make([]inventory.Entry, len(tree))
	for i, e := range tree {
		entries[i] = mapEntry(e)
	}
	return entries, nil
}

func mapEntry(e gitlab.TreeEntry) inventory.Entry {
	return inventory.Entry{
		Name: e.Name,
		Path: e.Path,
		Type: mapEntryType(e.Type),
	}
}

// mapEntryType normalizes GitLab's tree entry type to a provider-agnostic
// one. Unrecognized values are passed through verbatim rather than
// dropped, so future GitLab entry types still surface as evidence
// instead of being silently lost.
func mapEntryType(t string) string {
	switch t {
	case "tree":
		return "directory"
	case "blob":
		return "file"
	case "commit":
		return "submodule"
	default:
		return t
	}
}

// describeError turns a provider error into a message safe to include in
// the inventory document. The gitlab client already guarantees its errors
// never contain the access token, so this only adds classification.
//
// Only the APIError case needs a "gitlab: " prefix added here - every
// other error gitlab.Client can return (including the generic default
// case) already self-identifies with that prefix, so adding it again
// here would double it up.
func describeError(err error) string {
	switch {
	case errors.Is(err, gitlab.ErrAuthentication):
		return "gitlab: authentication failed; verify the access token and its read_api scope"
	default:
		var apiErr *gitlab.APIError
		if errors.As(err, &apiErr) {
			return "gitlab: " + apiErr.Error()
		}
		return err.Error()
	}
}
