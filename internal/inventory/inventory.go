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
//
// Dockerfiles is always present (an empty array when none were found at
// the repository root - a fact; Dockerfile discovery is root-level only
// so far, unlike ecosystem detection's bounded fallback).
// DockerfileAnalysisError is set only if a Dockerfile was found but its
// content couldn't be fetched or read; it doesn't affect the Document-
// level Status either.
//
// KubernetesManifests is always present (an empty array when none were
// found - a fact). Discovery only looks inside root-level directories
// conventionally named "kubernetes", "k8s", or "openshift" (confirmed
// real-world convention; no bounded fallback search yet, unlike
// ecosystem/Dockerfile discovery - there's no evidence yet that these
// directories are ever nested). A file inside one of those directories
// that doesn't parse as a Kubernetes-shaped document (missing
// apiVersion/kind, or a Helm template with unresolved {{ }} syntax) is
// silently not evidence, not an error. KubernetesAnalysisError is set
// only if a candidate file was found but couldn't be fetched; it
// doesn't affect the Document-level Status either.
type Repository struct {
	Provider                string               `json:"provider"`
	ProviderID              string               `json:"provider_id"`
	Name                    string               `json:"name"`
	PathWithNamespace       string               `json:"path_with_namespace"`
	DefaultBranch           string               `json:"default_branch"`
	WebURL                  string               `json:"web_url"`
	Archived                bool                 `json:"archived"`
	LastActivityAt          string               `json:"last_activity_at"`
	TopLevelEntries         []Entry              `json:"top_level_entries"`
	StructureError          string               `json:"structure_error,omitempty"`
	Ecosystems              []Ecosystem          `json:"ecosystems"`
	EcosystemDetectionError string               `json:"ecosystem_detection_error,omitempty"`
	Dockerfiles             []Dockerfile         `json:"dockerfiles"`
	DockerfileAnalysisError string               `json:"dockerfile_analysis_error,omitempty"`
	KubernetesManifests     []KubernetesManifest `json:"kubernetes_manifests"`
	KubernetesAnalysisError string               `json:"kubernetes_analysis_error,omitempty"`
	KustomizeOverlays       []KustomizeOverlay   `json:"kustomize_overlays"`
	KustomizeAnalysisError  string               `json:"kustomize_analysis_error,omitempty"`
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

// Dockerfile is a single parsed Dockerfile found in a repository. Path
// identifies which Dockerfile this is, since a repository can have more
// than one (e.g. "Dockerfile", "backend/Dockerfile.prod").
type Dockerfile struct {
	Path         string            `json:"path"`
	Stages       []DockerfileStage `json:"stages"`
	ExposedPorts []string          `json:"exposed_ports"`
}

// DockerfileStage is a single build stage (one FROM instruction) within
// a Dockerfile. Name is empty if the stage has no "AS <name>" clause.
// BaseImage is captured exactly as written, including the case where it
// references an earlier named stage rather than an external registry
// image - that distinction isn't resolved here.
//
// Stages preserve the Dockerfile's own instruction order (the build
// sequence is itself meaningful information), unlike most other lists
// in this schema which are sorted for determinism independent of
// ordering that isn't meaningful.
type DockerfileStage struct {
	Name      string `json:"name,omitempty"`
	BaseImage string `json:"base_image"`
}

// KubernetesManifest is a single YAML file found to contain at least
// one Kubernetes/OpenShift-shaped document. Path identifies which file
// this is, since a repository can have more than one.
type KubernetesManifest struct {
	Path      string               `json:"path"`
	Resources []KubernetesResource `json:"resources"`
}

// KubernetesResource is a single document within a KubernetesManifest -
// one YAML file can contain multiple (separated by "---"). Images lists
// every container/initContainer image referenced anywhere in the
// document's spec, found generically (not via per-Kind-specific paths),
// so OpenShift and future workload kinds are covered without needing to
// be named individually.
type KubernetesResource struct {
	APIVersion string   `json:"api_version"`
	Kind       string   `json:"kind"`
	Name       string   `json:"name"`
	Namespace  string   `json:"namespace,omitempty"`
	Images     []string `json:"images"`
}

// KustomizeOverlay is one discovered kustomization.yaml/.yml/
// Kustomization file (found the same way KubernetesManifests are - a
// top-level kubernetes/k8s/openshift directory and its subdirectories),
// rendered standalone by resolving its own resources/bases and
// applying any patchesStrategicMerge/patches it declares, transitively.
// Path is the kustomization file itself.
//
// A base directory that is also referenced by an overlay still gets
// its own independent KustomizeOverlay entry here (rendered with no
// patches applied) - this does not merge a base and the overlays that
// patch it into one cross-overlay fact. A consumer comparing a base's
// entry against an overlay's entry that references it (matching
// Kind/Name/Namespace) can see what that overlay changed; unifying
// that into a single merged fact is a later increment's concern.
type KustomizeOverlay struct {
	Path      string              `json:"path"`
	Resources []KustomizeResource `json:"resources"`
}

// KustomizeResource is one resource in a KustomizeOverlay's final,
// rendered output. Unlike KubernetesResource (literal, unpatched YAML),
// its field values are the post-patch values - e.g. Images reflects a
// patchesStrategicMerge's overridden tag, not the base manifest's own
// literal value.
//
// SourcePaths is mandatory provenance: every manifest/patch file
// (never the kustomization file itself) that contributed to this
// resource's final content, sorted. A KustomizeResource is never
// produced without it - evidence with no traceable source would
// violate this project's provenance requirement for every collected
// fact.
type KustomizeResource struct {
	KubernetesResource
	SourcePaths []string `json:"source_paths"`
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
		sorted[i].TopLevelEntries = sortedCopy(sorted[i].TopLevelEntries, func(a, b Entry) bool {
			return a.Path < b.Path
		})

		ecosystems := sortedCopy(sorted[i].Ecosystems, func(a, b Ecosystem) bool { return a.Name < b.Name })
		for j := range ecosystems {
			ecosystems[j].Evidence = sortedCopy(ecosystems[j].Evidence, func(a, b string) bool { return a < b })
		}
		sorted[i].Ecosystems = ecosystems

		dockerfiles := sortedCopy(sorted[i].Dockerfiles, func(a, b Dockerfile) bool { return a.Path < b.Path })
		for j := range dockerfiles {
			dockerfiles[j].ExposedPorts = sortedCopy(dockerfiles[j].ExposedPorts, func(a, b string) bool { return a < b })
			// Stages are deliberately not sorted - their order is the
			// Dockerfile's own build sequence, which is meaningful.
			dockerfiles[j].Stages = unsortedCopy(dockerfiles[j].Stages)
		}
		sorted[i].Dockerfiles = dockerfiles

		manifests := sortedCopy(sorted[i].KubernetesManifests, func(a, b KubernetesManifest) bool { return a.Path < b.Path })
		for j := range manifests {
			// Resources are deliberately not sorted - their order is
			// the multi-document YAML file's own order, which is
			// meaningful the same way a Dockerfile's Stages are.
			resources := unsortedCopy(manifests[j].Resources)
			for k := range resources {
				resources[k].Images = sortedCopy(resources[k].Images, func(a, b string) bool { return a < b })
			}
			manifests[j].Resources = resources
		}
		sorted[i].KubernetesManifests = manifests

		overlays := sortedCopy(sorted[i].KustomizeOverlays, func(a, b KustomizeOverlay) bool { return a.Path < b.Path })
		for j := range overlays {
			// Resources are deliberately not sorted - same reasoning as
			// KubernetesManifest.Resources above: this is the rendered
			// document's own meaningful order.
			resources := unsortedCopy(overlays[j].Resources)
			for k := range resources {
				resources[k].Images = sortedCopy(resources[k].Images, func(a, b string) bool { return a < b })
				resources[k].SourcePaths = sortedCopy(resources[k].SourcePaths, func(a, b string) bool { return a < b })
			}
			overlays[j].Resources = resources
		}
		sorted[i].KustomizeOverlays = overlays
	}
	sort.Slice(sorted, func(i, j int) bool {
		return providerIDLess(sorted[i].ProviderID, sorted[j].ProviderID)
	})

	status := StatusSuccess
	if len(errs) > 0 {
		status = StatusFailed
	}

	return Document{
		SchemaVersion: SchemaVersion,
		Provider:      provider,
		InstanceURL:   instanceURL,
		CollectedAt:   collectedAt.UTC().Format(time.RFC3339),
		Status:        status,
		Errors:        unsortedCopy(errs),
		Repositories:  sorted,
	}
}

// sortedCopy returns a non-nil copy of s, sorted by less. Centralizing
// this (rather than repeating "default nil to an empty slice, then
// sort" at each call site) is what guarantees every list in this schema
// is deterministic and never null, regardless of how a Repository was
// constructed before reaching NewDocument.
func sortedCopy[T any](s []T, less func(a, b T) bool) []T {
	out := unsortedCopy(s)
	sort.Slice(out, func(i, j int) bool { return less(out[i], out[j]) })
	return out
}

// unsortedCopy returns a non-nil copy of s, preserving its order - for
// the few lists (e.g. Dockerfile build stages) whose order is itself
// meaningful information and must not be reordered.
func unsortedCopy[T any](s []T) []T {
	out := make([]T, len(s))
	copy(out, s)
	return out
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
