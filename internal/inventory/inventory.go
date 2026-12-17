// Package inventory defines the provider-agnostic, versioned schema that
// stack-atlas emits as its output, independent of any Git provider's
// native API representation.
package inventory

import (
	"sort"
	"strconv"
	"time"
)

// SchemaVersion identifies the shape of Document. It is bumped whenever a
// change would be incompatible with a consumer written against an earlier
// version.
const SchemaVersion = "1.0"

// Status describes whether a discovery run completed successfully.
type Status string

const (
	StatusSuccess Status = "success"
	StatusFailed  Status = "failed"
)

// Repository is a single discovered repository, normalized to a
// provider-agnostic shape. ProviderID is the provider's own stable
// identifier (not assumed unique across providers or instances).
//
// TopLevelEntries is always present (an empty array for a genuinely
// empty repository, which is a fact, not a failure). StructureError is
// set only when fetching the structure itself failed for this specific
// repository; it never affects the Document-level Status, since a
// single repository's structure-fetch failure shouldn't invalidate the
// rest of an otherwise-successful run.
//
// Ecosystems is always present (an empty array when none were detected
// - a fact, same reasoning as an empty TopLevelEntries). It's derived
// from TopLevelEntries plus, when nothing is found there, a bounded
// fallback lookup into subdirectories; EcosystemDetectionError is set
// only if that fallback lookup itself failed - distinct from having
// genuinely found no evidence. Like StructureError, it's per-repository
// and never affects the Document-level Status.
type Repository struct {
	Provider                string      `json:"provider"`
	ProviderID              string      `json:"provider_id"`
	Name                    string      `json:"name"`
	PathWithNamespace       string      `json:"path_with_namespace"`
	DefaultBranch           string      `json:"default_branch"`
	WebURL                  string      `json:"web_url"`
	Archived                bool        `json:"archived"`
	LastActivityAt          string      `json:"last_activity_at"`
	TopLevelEntries         []Entry     `json:"top_level_entries"`
	StructureError          string      `json:"structure_error,omitempty"`
	Ecosystems              []Ecosystem `json:"ecosystems"`
	EcosystemDetectionError string      `json:"ecosystem_detection_error,omitempty"`
}

// Entry is a single top-level repository entry, normalized to a
// provider-agnostic shape. Type is "file", "directory", or "submodule".
type Entry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Type string `json:"type"`
}

// Ecosystem is a single detected build-system/language/framework
// ecosystem (e.g. "go", "python"), carrying the specific file path(s)
// that proved it - evidence-backed, not inferred from a label alone.
type Ecosystem struct {
	Name     string   `json:"name"`
	Evidence []string `json:"evidence"`
}

// Document is the top-level, versioned inventory output.
type Document struct {
	SchemaVersion string       `json:"schema_version"`
	Provider      string       `json:"provider"`
	InstanceURL   string       `json:"instance_url"`
	CollectedAt   string       `json:"collected_at"`
	Status        Status       `json:"status"`
	Errors        []string     `json:"errors"`
	Repositories  []Repository `json:"repositories"`
}

// NewDocument assembles a Document, sorting repositories by provider ID,
// and each repository's top-level entries by path, so that equivalent
// source data always produces byte-equivalent output regardless of the
// order a provider's API happened to return results in - GitLab's tree
// API in particular documents no guaranteed stable order, so relying on
// it would make snapshot diffs noisy even when nothing actually changed.
//
// A non-empty errs marks the document as StatusFailed; collected
// repositories (if any were gathered before the failure) are still
// included so partial results are not silently discarded.
func NewDocument(provider, instanceURL string, collectedAt time.Time, repos []Repository, errs []string) Document {
	sorted := make([]Repository, len(repos))
	copy(sorted, repos)
	for i := range sorted {
		if sorted[i].TopLevelEntries == nil {
			sorted[i].TopLevelEntries = []Entry{}
		}
		entries := make([]Entry, len(sorted[i].TopLevelEntries))
		copy(entries, sorted[i].TopLevelEntries)
		sort.Slice(entries, func(a, b int) bool {
			return entries[a].Path < entries[b].Path
		})
		sorted[i].TopLevelEntries = entries

		if sorted[i].Ecosystems == nil {
			sorted[i].Ecosystems = []Ecosystem{}
		}
		ecosystems := make([]Ecosystem, len(sorted[i].Ecosystems))
		copy(ecosystems, sorted[i].Ecosystems)
		for j := range ecosystems {
			evidence := make([]string, len(ecosystems[j].Evidence))
			copy(evidence, ecosystems[j].Evidence)
			sort.Strings(evidence)
			ecosystems[j].Evidence = evidence
		}
		sort.Slice(ecosystems, func(a, b int) bool {
			return ecosystems[a].Name < ecosystems[b].Name
		})
		sorted[i].Ecosystems = ecosystems
	}
	sort.Slice(sorted, func(i, j int) bool {
		return providerIDLess(sorted[i].ProviderID, sorted[j].ProviderID)
	})

	status := StatusSuccess
	if len(errs) > 0 {
		status = StatusFailed
	}

	normalizedErrs := make([]string, len(errs))
	copy(normalizedErrs, errs)

	return Document{
		SchemaVersion: SchemaVersion,
		Provider:      provider,
		InstanceURL:   instanceURL,
		CollectedAt:   collectedAt.UTC().Format(time.RFC3339),
		Status:        status,
		Errors:        normalizedErrs,
		Repositories:  sorted,
	}
}

// providerIDLess orders provider IDs numerically when both sides are
// numeric (the common case for GitLab's integer project IDs), falling
// back to a lexicographic comparison otherwise.
func providerIDLess(a, b string) bool {
	an, aerr := strconv.ParseUint(a, 10, 64)
	bn, berr := strconv.ParseUint(b, 10, 64)
	if aerr == nil && berr == nil {
		return an < bn
	}
	return a < b
}
