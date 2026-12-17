// Package inventory defines the provider-agnostic, versioned schema that
// stack-atlas emits as its output, independent of any Git provider's
// native API representation.
package inventory

import (
	"sort"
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
type Repository struct {
	Provider          string `json:"provider"`
	ProviderID        string `json:"provider_id"`
	Name              string `json:"name"`
	PathWithNamespace string `json:"path_with_namespace"`
	DefaultBranch     string `json:"default_branch"`
	WebURL            string `json:"web_url"`
	Archived          bool   `json:"archived"`
	LastActivityAt    string `json:"last_activity_at"`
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

// NewDocument assembles a Document, sorting repositories by provider ID so
// that equivalent source data always produces byte-equivalent output
// regardless of the order the provider API returned results in.
//
// A non-empty errs marks the document as StatusFailed; collected
// repositories (if any were gathered before the failure) are still
// included so partial results are not silently discarded.
func NewDocument(provider, instanceURL string, collectedAt time.Time, repos []Repository, errs []string) Document {
	sorted := make([]Repository, len(repos))
	copy(sorted, repos)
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
	an, aok := parseUint(a)
	bn, bok := parseUint(b)
	if aok && bok {
		return an < bn
	}
	return a < b
}

func parseUint(s string) (uint64, bool) {
	if s == "" {
		return 0, false
	}
	var n uint64
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
		n = n*10 + uint64(r-'0')
	}
	return n, true
}
