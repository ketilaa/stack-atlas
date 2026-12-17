// Command stack-atlas discovers repositories on a configured Git provider
// and writes a structured JSON inventory. See the README for usage.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/ketilaa/stack-atlas/internal/config"
	"github.com/ketilaa/stack-atlas/internal/discovery"
	"github.com/ketilaa/stack-atlas/internal/inventory"
	"github.com/ketilaa/stack-atlas/internal/provider/gitlab"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stderr))
}

func run(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("stack-atlas", flag.ContinueOnError)
	fs.SetOutput(stderr)
	output := fs.String("output", "inventory.json", "path to write the JSON inventory to")
	fs.StringVar(output, "o", *output, "shorthand for -output")
	allProjects := fs.Bool("all-projects", false, "include every project visible to the token, not just ones you are a member of")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	cfg, err := config.Load(os.LookupEnv, *output)
	if err != nil {
		fmt.Fprintf(stderr, "stack-atlas: configuration error: %v\n", err)
		return 2
	}

	client := gitlab.NewClient(cfg.GitLabURL, cfg.GitLabToken, *allProjects)
	doc := discovery.Run(context.Background(), client, cfg.GitLabURL, time.Now())

	if err := writeDocument(cfg.OutputPath, doc); err != nil {
		fmt.Fprintf(stderr, "stack-atlas: failed to write inventory: %v\n", err)
		return 2
	}

	if doc.Status != inventory.StatusSuccess {
		fmt.Fprintf(stderr, "stack-atlas: collection failed: %v%s\n", doc.Errors, errorSummaries(doc.Repositories))
		return 1
	}

	fmt.Fprintf(stderr, "stack-atlas: discovered %d repositories%s, written to %s\n", len(doc.Repositories), errorSummaries(doc.Repositories), cfg.OutputPath)
	return 0
}

// errorSummaries returns a parenthetical like " (2 with structure errors)
// (1 with ecosystem detection errors)" covering whichever per-repository
// error counts are non-zero, or "" if none are.
func errorSummaries(repos []inventory.Repository) string {
	return errorCountSummary(repos, "structure errors", func(r inventory.Repository) bool { return r.StructureError != "" }) +
		errorCountSummary(repos, "ecosystem detection errors", func(r inventory.Repository) bool { return r.EcosystemDetectionError != "" }) +
		errorCountSummary(repos, "dockerfile analysis errors", func(r inventory.Repository) bool { return r.DockerfileAnalysisError != "" }) +
		errorCountSummary(repos, "kubernetes analysis errors", func(r inventory.Repository) bool { return r.KubernetesAnalysisError != "" })
}

// errorCountSummary returns a parenthetical like " (2 with <label>)" when
// hasError reports true for any repository, or "" otherwise.
func errorCountSummary(repos []inventory.Repository, label string, hasError func(inventory.Repository) bool) string {
	n := 0
	for _, r := range repos {
		if hasError(r) {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(" (%d with %s)", n, label)
}

func writeDocument(path string, doc inventory.Document) error {
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o644)
}
