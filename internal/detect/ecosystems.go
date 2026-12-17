// Package detect contains pure, provider-independent logic for deriving
// facts from repository structure or content already collected
// elsewhere (e.g. ecosystem evidence from internal/inventory.Entry,
// Dockerfile stages/ports from raw file bytes). It has no I/O of its
// own - any network calls needed to gather the data it analyzes belong
// to internal/discovery, which owns orchestration.
package detect

import (
	"path"
	"sort"
	"strings"

	"github.com/ketilaa/stack-atlas/internal/inventory"
)

// exactNameMarkers maps an exact filename to the ecosystem it's evidence
// for. Marker files chosen are ones directly evidenced either by this
// project's own example (go.mod) or by a real-world inventory run
// (.NET, JVM, JavaScript/TypeScript, Python, PHP) - see docs/ROADMAP.md.
//
// "jvm" (not "java" or "kotlin") is used for Maven/Gradle markers since
// a build-file name alone can't distinguish Java from Kotlin - claiming
// more precision than the evidence supports would contradict the
// project's facts-vs-unknowns principle.
var exactNameMarkers = map[string]string{
	"go.mod":           "go",
	"pom.xml":          "jvm",
	"build.gradle":     "jvm",
	"build.gradle.kts": "jvm",
	"package.json":     "javascript",
	"tsconfig.json":    "typescript",
	"requirements.txt": "python",
	"pyproject.toml":   "python",
	"setup.py":         "python",
	"Pipfile":          "python",
	"composer.json":    "php",
}

// suffixMarkers maps a filename suffix to the ecosystem it's evidence
// for, for markers whose name varies (e.g. "MyApp.csproj").
var suffixMarkers = map[string]string{
	".csproj": "dotnet",
	".sln":    "dotnet",
	".fsproj": "dotnet",
	".vbproj": "dotnet",
}

// DetectEcosystems examines entries (only file entries count as
// evidence - directories and submodules never match a marker) and
// returns every detected ecosystem, each carrying the specific path(s)
// that proved it. The result is always non-nil and deterministically
// ordered (by ecosystem name, with each ecosystem's evidence paths
// sorted), regardless of input order.
func DetectEcosystems(entries []inventory.Entry) []inventory.Ecosystem {
	evidence := map[string][]string{}

	for _, e := range entries {
		if e.Type != "file" {
			continue
		}
		name := path.Base(e.Path)

		if eco, ok := exactNameMarkers[name]; ok {
			evidence[eco] = append(evidence[eco], e.Path)
		}
		for suffix, eco := range suffixMarkers {
			if strings.HasSuffix(name, suffix) {
				evidence[eco] = append(evidence[eco], e.Path)
			}
		}
	}

	ecosystems := make([]inventory.Ecosystem, 0, len(evidence))
	for name, paths := range evidence {
		sort.Strings(paths)
		ecosystems = append(ecosystems, inventory.Ecosystem{Name: name, Evidence: paths})
	}
	sort.Slice(ecosystems, func(i, j int) bool {
		return ecosystems[i].Name < ecosystems[j].Name
	})

	return ecosystems
}
