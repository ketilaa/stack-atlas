package detect

import (
	"bytes"
	"io"
	"sort"

	"github.com/ketilaa/stack-atlas/internal/inventory"
	"gopkg.in/yaml.v3"
)

// k8sDocument is the minimal shape this project reads from a
// Kubernetes/OpenShift-style YAML document. Everything else in the
// document (status, labels, the rest of spec) is ignored.
type k8sDocument struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string `yaml:"kind"`
	Metadata   struct {
		Name      string `yaml:"name"`
		Namespace string `yaml:"namespace"`
	} `yaml:"metadata"`
	Spec map[string]any `yaml:"spec"`
}

// maxManifestDocuments bounds how many documents ParseKubernetesManifest
// will attempt to decode from a single file - a safety valve, not a
// realistic limit (real manifest files have at most a handful of
// documents). Without it, a document that can never be fully consumed
// (e.g. an unresolved Helm template whose unclosed flow syntax runs to
// EOF) can make the decoder report the identical error on every
// subsequent Decode call without ever advancing, turning "skip this
// malformed document and keep reading" into an infinite loop.
const maxManifestDocuments = 1000

// ParseKubernetesManifest extracts every Kubernetes/OpenShift-shaped
// document (one with both apiVersion and kind set) from content, which
// may contain multiple YAML documents separated by "---". A document
// missing apiVersion/kind, or one that isn't valid YAML at all (e.g. an
// unresolved Helm template, which is a separate, later concern), is
// silently skipped on its own rather than reported as an error - this
// function has no way to distinguish "not a manifest" from "malformed,"
// and neither case is actionable evidence. Skipping is per-document: a
// later, independently valid document in the same file is still read
// and returned, since the whole point of a malformed document being
// "not actionable evidence" is that it says nothing about any other
// document in the file.
//
// Result order matches the document order in content - that order can
// be meaningful (e.g. a Namespace conventionally declared first), so
// it is never reordered, the same reasoning applied to a Dockerfile's
// build stages.
func ParseKubernetesManifest(content []byte) []inventory.KubernetesResource {
	resources := []inventory.KubernetesResource{}

	decoder := yaml.NewDecoder(bytes.NewReader(content))
	for attempt := 0; attempt < maxManifestDocuments; attempt++ {
		var doc k8sDocument
		if err := decoder.Decode(&doc); err != nil {
			if err == io.EOF {
				break
			}
			continue
		}
		if doc.APIVersion == "" || doc.Kind == "" {
			continue
		}

		images := extractContainerImages(doc.Spec)
		sort.Strings(images)

		resources = append(resources, inventory.KubernetesResource{
			APIVersion: doc.APIVersion,
			Kind:       doc.Kind,
			Name:       doc.Metadata.Name,
			Namespace:  doc.Metadata.Namespace,
			Images:     images,
		})
	}

	return resources
}

// podSpecContainerListKeys are PodSpec's three real container lists -
// containers and initContainers are the common case, ephemeralContainers
// holds debug containers attached via "kubectl debug". All three are
// treated identically since the whole point of this generic walk is to
// not need a separate per-field special case.
var podSpecContainerListKeys = map[string]bool{
	"containers":          true,
	"initContainers":      true,
	"ephemeralContainers": true,
}

// extractContainerImages recursively searches v for a PodSpec container
// list key (see podSpecContainerListKeys) at any nesting depth,
// collecting the "image" field of each entry found. This is
// deliberately generic rather than hard-coding each Kind's known
// pod-template path (which varies - Deployment/StatefulSet/DaemonSet
// nest one way, CronJob nests deeper still), so OpenShift resources and
// future workload kinds are covered without needing to be named
// individually.
func extractContainerImages(v any) []string {
	var images []string

	var walk func(v any)
	walk = func(v any) {
		switch val := v.(type) {
		case map[string]any:
			for key, child := range val {
				if podSpecContainerListKeys[key] {
					if list, ok := child.([]any); ok {
						for _, item := range list {
							if m, ok := item.(map[string]any); ok {
								if img, ok := m["image"].(string); ok && img != "" {
									images = append(images, img)
								}
							}
						}
						continue
					}
				}
				walk(child)
			}
		case []any:
			for _, item := range val {
				walk(item)
			}
		}
	}
	walk(v)

	return images
}
