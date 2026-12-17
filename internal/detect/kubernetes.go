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

// ParseKubernetesManifest extracts every Kubernetes/OpenShift-shaped
// document (one with both apiVersion and kind set) from content, which
// may contain multiple YAML documents separated by "---". Documents
// missing apiVersion/kind, and content that isn't valid YAML at all
// (e.g. an unresolved Helm template, which is a separate, later
// concern), are silently excluded rather than reported as an error -
// this function has no way to distinguish "not a manifest" from
// "malformed," and neither case is actionable evidence.
//
// Result order matches the document order in content - that order can
// be meaningful (e.g. a Namespace conventionally declared first), so
// it is never reordered, the same reasoning applied to a Dockerfile's
// build stages.
func ParseKubernetesManifest(content []byte) []inventory.KubernetesResource {
	resources := []inventory.KubernetesResource{}

	decoder := yaml.NewDecoder(bytes.NewReader(content))
	for {
		var doc k8sDocument
		if err := decoder.Decode(&doc); err != nil {
			if err == io.EOF {
				break
			}
			// Malformed YAML (e.g. an unresolved Helm template) - stop
			// rather than risk acting on a partially-decoded document;
			// whatever was already found before this point is kept.
			break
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

// extractContainerImages recursively searches v for "containers" or
// "initContainers" keys at any nesting depth, collecting the "image"
// field of each entry found. This is deliberately generic rather than
// hard-coding each Kind's known pod-template path (which varies -
// Deployment/StatefulSet/DaemonSet nest one way, CronJob nests deeper
// still), so OpenShift resources and future workload kinds are covered
// without needing to be named individually.
func extractContainerImages(v any) []string {
	var images []string

	var walk func(v any)
	walk = func(v any) {
		switch val := v.(type) {
		case map[string]any:
			for key, child := range val {
				if key == "containers" || key == "initContainers" {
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
