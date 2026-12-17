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

	"github.com/ketilaa/stack-atlas/internal/detect"
	"github.com/ketilaa/stack-atlas/internal/inventory"
	"github.com/ketilaa/stack-atlas/internal/provider/gitlab"
)

// maxEcosystemSearchDirs bounds the fallback subdirectory walk (see
// detectEcosystemsDeeper) so a pathologically wide/deep repository can't
// turn ecosystem detection into the unbounded "generic deep structure
// discovery" increment that was deliberately not built. It's generous
// relative to any real repository observed so far (which had at most
// dozens of top-level entries) - this is an internal safety valve, not
// a tunable knob, since the right amount of searching depends on
// finding evidence, not on a fixed number chosen in advance.
const maxEcosystemSearchDirs = 200

// Run discovers repositories from the given GitLab client and assembles a
// versioned inventory Document. It never returns an error itself: any
// collection failure is captured as part of the returned Document so
// callers always have a well-formed, traceable result to act on or write
// out, consistent with distinguishing facts, unknowns and failures.
//
// For each discovered repository, Run also fetches its top-level
// repository structure and, from it, detects build-system/language
// ecosystems (Repository.Ecosystems). A single repository's structure-
// fetch or ecosystem-detection failure is recorded on that repository
// only (Repository.StructureError / EcosystemDetectionError) and never
// fails the overall run - the rest of an otherwise-successful discovery
// is still useful evidence.
func Run(ctx context.Context, client *gitlab.Client, instanceURL string, collectedAt time.Time) inventory.Document {
	projects, err := client.ListProjects(ctx)

	repos := make([]inventory.Repository, len(projects))
	// An authentication failure anywhere in this loop is systemic, not
	// repository-specific - the same token is used for every call, so
	// once it fails it will fail identically for every remaining
	// repository and every remaining call for the current one. Stop
	// attempting further fetches rather than repeating the same wasted
	// round-trip once per repository.
	authFailed := false
	for i, p := range projects {
		repos[i] = mapRepository(p)

		structureOK := false
		if authFailed {
			repos[i].TopLevelEntries = []inventory.Entry{}
			repos[i].StructureError = describeError(gitlab.ErrAuthentication)
		} else {
			entries, structErr := fetchStructure(ctx, client, p)
			repos[i].TopLevelEntries = entries
			if structErr != nil {
				repos[i].StructureError = describeError(structErr)
				if errors.Is(structErr, gitlab.ErrAuthentication) {
					authFailed = true
				}
			} else {
				structureOK = true
			}
		}

		var ecoAuthFailed bool
		repos[i].Ecosystems, repos[i].EcosystemDetectionError, ecoAuthFailed = detectRepositoryEcosystems(
			ctx, client, p, repos[i].TopLevelEntries, repos[i].StructureError, structureOK, authFailed,
		)
		if ecoAuthFailed {
			authFailed = true
		}
	}

	if err != nil {
		return inventory.NewDocument("gitlab", instanceURL, collectedAt, repos, []string{describeError(err)})
	}

	return inventory.NewDocument("gitlab", instanceURL, collectedAt, repos, nil)
}

// detectRepositoryEcosystems detects ecosystems for one repository,
// given the structure already fetched (or the circumstances that
// prevented it). It never makes an API call when authFailed is already
// true or the root structure fetch itself failed - in both cases there's
// no reliable data to detect from, so it reports that explicitly
// (EcosystemDetectionError) rather than silently claiming a confirmed
// "no evidence found."
func detectRepositoryEcosystems(
	ctx context.Context,
	client *gitlab.Client,
	p gitlab.Project,
	rootEntries []inventory.Entry,
	structureError string,
	structureOK bool,
	authFailed bool,
) (ecosystems []inventory.Ecosystem, detectionError string, newAuthFailure bool) {
	if authFailed {
		return []inventory.Ecosystem{}, describeError(gitlab.ErrAuthentication), false
	}
	if !structureOK {
		// The root structure fetch itself failed (for a non-auth reason,
		// since authFailed is already handled above) - there's nothing
		// reliable to detect from, and no point in a fallback lookup
		// into subdirectories whose names we never even got to see.
		return []inventory.Ecosystem{}, structureError, false
	}

	if found := detect.DetectEcosystems(rootEntries); len(found) > 0 || p.DefaultBranch == "" {
		return found, "", false
	}

	deeper, err := detectEcosystemsDeeper(ctx, client, p, rootEntries)
	if err != nil {
		return []inventory.Ecosystem{}, describeError(err), errors.Is(err, gitlab.ErrAuthentication)
	}
	if deeper != nil {
		return deeper, "", false
	}
	return []inventory.Ecosystem{}, "", false
}

// detectEcosystemsDeeper performs an adaptive, breadth-first walk of p's
// subdirectories (starting from rootEntries' directories), stopping as
// soon as any ecosystem evidence is found or there's nothing left to
// explore, bounded by maxEcosystemSearchDirs total directory fetches. A
// single subdirectory's fetch failure (other than authentication) is
// skipped rather than aborting the whole walk, since evidence elsewhere
// is still valuable; but if evidence is never found and at least one
// fetch failed along the way, that's reported as an error (we didn't
// confirm there's no evidence, we failed to fully check) rather than a
// silent, confident "none found."
func detectEcosystemsDeeper(ctx context.Context, client *gitlab.Client, p gitlab.Project, rootEntries []inventory.Entry) ([]inventory.Ecosystem, error) {
	queue := directoryPaths(rootEntries)
	visited := 0
	hadFailure := false

	for len(queue) > 0 && visited < maxEcosystemSearchDirs {
		dir := queue[0]
		queue = queue[1:]
		visited++

		tree, err := client.ListTree(ctx, p.ID, p.DefaultBranch, dir)
		if err != nil {
			if errors.Is(err, gitlab.ErrAuthentication) {
				return nil, err
			}
			hadFailure = true
			continue
		}

		entries := mapEntries(tree)
		if ecosystems := detect.DetectEcosystems(entries); len(ecosystems) > 0 {
			return ecosystems, nil
		}
		queue = append(queue, directoryPaths(entries)...)
	}

	if hadFailure {
		return nil, errors.New("gitlab: one or more subdirectories could not be checked for ecosystem evidence")
	}
	return nil, nil
}

func directoryPaths(entries []inventory.Entry) []string {
	var dirs []string
	for _, e := range entries {
		if e.Type == "directory" {
			dirs = append(dirs, e.Path)
		}
	}
	return dirs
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

	tree, err := client.ListTree(ctx, p.ID, p.DefaultBranch, "")
	if err != nil {
		return []inventory.Entry{}, err
	}
	return mapEntries(tree), nil
}

func mapEntries(tree []gitlab.TreeEntry) []inventory.Entry {
	entries := make([]inventory.Entry, len(tree))
	for i, e := range tree {
		entries[i] = mapEntry(e)
	}
	return entries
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
