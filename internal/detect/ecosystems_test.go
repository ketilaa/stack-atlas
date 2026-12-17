package detect_test

import (
	"testing"

	"github.com/ketilaa/stack-atlas/internal/detect"
	"github.com/ketilaa/stack-atlas/internal/inventory"
)

func entry(path, typ string) inventory.Entry {
	name := path
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' {
			name = path[i+1:]
			break
		}
	}
	return inventory.Entry{Name: name, Path: path, Type: typ}
}

func file(path string) inventory.Entry { return entry(path, "file") }
func dir(path string) inventory.Entry  { return entry(path, "directory") }

func TestDetectEcosystems_Markers(t *testing.T) {
	tests := []struct {
		name string
		path string
		want string
	}{
		{"go module", "go.mod", "go"},
		{"maven", "pom.xml", "jvm"},
		{"gradle groovy", "build.gradle", "jvm"},
		{"gradle kotlin dsl", "build.gradle.kts", "jvm"},
		{"node", "package.json", "javascript"},
		{"python requirements", "requirements.txt", "python"},
		{"python pyproject", "pyproject.toml", "python"},
		{"python setup.py", "setup.py", "python"},
		{"python pipfile", "Pipfile", "python"},
		{"php composer", "composer.json", "php"},
		{"dotnet csproj", "MyApp.csproj", "dotnet"},
		{"dotnet sln", "MyApp.sln", "dotnet"},
		{"dotnet fsproj", "MyApp.fsproj", "dotnet"},
		{"dotnet vbproj", "MyApp.vbproj", "dotnet"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := detect.DetectEcosystems([]inventory.Entry{file(tt.path)})
			if len(got) != 1 || got[0].Name != tt.want {
				t.Fatalf("DetectEcosystems(%q) = %+v, want a single %q ecosystem", tt.path, got, tt.want)
			}
			if len(got[0].Evidence) != 1 || got[0].Evidence[0] != tt.path {
				t.Errorf("Evidence = %v, want [%q]", got[0].Evidence, tt.path)
			}
		})
	}
}

func TestDetectEcosystems_TypeScriptIsSeparateFromJavaScript(t *testing.T) {
	got := detect.DetectEcosystems([]inventory.Entry{file("package.json"), file("tsconfig.json")})

	names := map[string]bool{}
	for _, e := range got {
		names[e.Name] = true
	}
	if !names["javascript"] || !names["typescript"] {
		t.Fatalf("DetectEcosystems() = %+v, want both javascript and typescript", got)
	}
}

func TestDetectEcosystems_TsconfigAloneDoesNotImplyJavaScript(t *testing.T) {
	got := detect.DetectEcosystems([]inventory.Entry{file("tsconfig.json")})

	for _, e := range got {
		if e.Name == "javascript" {
			t.Errorf("DetectEcosystems(tsconfig.json only) = %+v, javascript should require package.json as its own evidence", got)
		}
	}
}

func TestDetectEcosystems_IgnoresDirectoriesAndSubmodules(t *testing.T) {
	got := detect.DetectEcosystems([]inventory.Entry{
		dir("go.mod"),             // a directory happening to be named go.mod - not a file
		entry("go.mod", "commit"), // a submodule reference named go.mod
	})
	if len(got) != 0 {
		t.Errorf("DetectEcosystems() = %+v, want no ecosystems (only file entries count as evidence)", got)
	}
}

func TestDetectEcosystems_MultipleMarkersAggregateEvidence(t *testing.T) {
	got := detect.DetectEcosystems([]inventory.Entry{
		file("go.mod"),
		file("backend/go.mod"),
	})
	if len(got) != 1 || got[0].Name != "go" {
		t.Fatalf("got %+v, want a single go ecosystem", got)
	}
	if len(got[0].Evidence) != 2 {
		t.Errorf("Evidence = %v, want 2 entries", got[0].Evidence)
	}
}

func TestDetectEcosystems_EmptyInputReturnsEmptyNotNil(t *testing.T) {
	got := detect.DetectEcosystems(nil)
	if got == nil {
		t.Fatal("DetectEcosystems(nil) = nil, want an empty (non-nil) slice")
	}
	if len(got) != 0 {
		t.Errorf("got %+v, want empty", got)
	}
}

func TestDetectEcosystems_NoEvidenceReturnsEmpty(t *testing.T) {
	got := detect.DetectEcosystems([]inventory.Entry{file("README.md"), dir("docs")})
	if len(got) != 0 {
		t.Errorf("got %+v, want empty", got)
	}
}

func TestDetectEcosystems_DeterministicOrder(t *testing.T) {
	got := detect.DetectEcosystems([]inventory.Entry{
		file("requirements.txt"),
		file("go.mod"),
		file("composer.json"),
	})
	var names []string
	for _, e := range got {
		names = append(names, e.Name)
	}
	want := []string{"go", "php", "python"}
	if len(names) != len(want) {
		t.Fatalf("got %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Errorf("order = %v, want %v (sorted by name)", names, want)
			break
		}
	}
}
