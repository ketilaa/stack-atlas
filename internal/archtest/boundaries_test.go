// Package archtest enforces, as an automated check, the package
// boundaries that CLAUDE.md's "Module layout" section documents as
// prose. It has no production code of its own.
package archtest

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	// Blank-imported so this package at least has a real build
	// dependency on each of them. That alone was NOT enough, empirically,
	// to make `go test`'s result cache reliably invalidate when one of
	// these packages' imports change: the actual check below inspects
	// the live import graph via `go list`, which the cache doesn't fully
	// account for. The real guarantee is `-count=1` on every `go test`
	// invocation for this repo (see CLAUDE.md's Workflow section and the
	// CI `test` job) - without it, this test can report a stale pass
	// after a real violation is introduced elsewhere.
	_ "github.com/ketilaa/stack-atlas/internal/config"
	_ "github.com/ketilaa/stack-atlas/internal/detect"
	_ "github.com/ketilaa/stack-atlas/internal/discovery"
	_ "github.com/ketilaa/stack-atlas/internal/inventory"
	_ "github.com/ketilaa/stack-atlas/internal/provider/gitlab"
)

const modulePath = "github.com/ketilaa/stack-atlas"

type pkgInfo struct {
	ImportPath string
	Imports    []string
}

func listPackages(t *testing.T) map[string]pkgInfo {
	t.Helper()

	cmd := exec.Command("go", "list", "-json", modulePath+"/...")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("go list failed: %v\n%s", err, stderr.String())
	}

	pkgs := map[string]pkgInfo{}
	dec := json.NewDecoder(&stdout)
	for dec.More() {
		var p pkgInfo
		if err := dec.Decode(&p); err != nil {
			t.Fatalf("decoding go list output: %v", err)
		}
		pkgs[p.ImportPath] = p
	}
	return pkgs
}

func forbidden(imports []string, prefixes ...string) []string {
	var hits []string
	for _, imp := range imports {
		for _, prefix := range prefixes {
			if strings.HasPrefix(imp, prefix) {
				hits = append(hits, imp)
			}
		}
	}
	return hits
}

// TestModuleBoundaries encodes CLAUDE.md's stated rule that
// internal/discovery is the only package allowed to import both a
// provider package and internal/inventory; every other package must
// stay on one side of that seam.
func TestModuleBoundaries(t *testing.T) {
	pkgs := listPackages(t)

	inventoryPkg := modulePath + "/internal/inventory"
	configPkg := modulePath + "/internal/config"
	providerPrefix := modulePath + "/internal/provider"

	if p, ok := pkgs[inventoryPkg]; ok {
		if hits := forbidden(p.Imports, providerPrefix); len(hits) > 0 {
			t.Errorf("%s must stay provider-agnostic, but imports: %v", inventoryPkg, hits)
		}
	}

	if p, ok := pkgs[configPkg]; ok {
		if hits := forbidden(p.Imports, providerPrefix, inventoryPkg); len(hits) > 0 {
			t.Errorf("%s must not know about a provider or the inventory schema, but imports: %v", configPkg, hits)
		}
	}

	for path, p := range pkgs {
		if !strings.HasPrefix(path, providerPrefix) {
			continue
		}
		if hits := forbidden(p.Imports, inventoryPkg); len(hits) > 0 {
			t.Errorf("%s must not import the inventory schema directly, but imports: %v", path, hits)
		}
	}

	detectPkg := modulePath + "/internal/detect"
	if p, ok := pkgs[detectPkg]; ok {
		if hits := forbidden(p.Imports, providerPrefix); len(hits) > 0 {
			t.Errorf("%s must stay pure (no provider I/O), but imports: %v", detectPkg, hits)
		}
	}

	// sigs.k8s.io/kustomize/api is a deliberate, scoped exception to
	// this project's minimal-dependencies bar (see CLAUDE.md principle
	// 6) - hand-rolling its strategic-merge/JSON6902 semantics would
	// risk silently-wrong merged output. Confining the import to one
	// package keeps that exception's blast radius visible and checked,
	// rather than letting it spread unnoticed.
	const kustomizeImportPrefix = "sigs.k8s.io/kustomize"
	for path, p := range pkgs {
		if path == detectPkg {
			continue
		}
		if hits := forbidden(p.Imports, kustomizeImportPrefix); len(hits) > 0 {
			t.Errorf("%s must not import the kustomize library (only %s may), but imports: %v", path, detectPkg, hits)
		}
	}
}
