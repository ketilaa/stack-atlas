// Command stack-atlas discovers repositories on a configured Git provider
// and writes a structured JSON inventory. See the README for usage.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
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

func run(args []string, stderr *os.File) int {
	fs := flag.NewFlagSet("stack-atlas", flag.ContinueOnError)
	fs.SetOutput(stderr)
	output := fs.String("output", "inventory.json", "path to write the JSON inventory to")
	fs.StringVar(output, "o", *output, "shorthand for -output")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	cfg, err := config.Load(os.LookupEnv, *output)
	if err != nil {
		fmt.Fprintf(stderr, "stack-atlas: configuration error: %v\n", err)
		return 2
	}

	client := gitlab.NewClient(cfg.GitLabURL, cfg.GitLabToken)
	doc := discovery.Run(context.Background(), client, cfg.GitLabURL, time.Now())

	if err := writeDocument(cfg.OutputPath, doc); err != nil {
		fmt.Fprintf(stderr, "stack-atlas: failed to write inventory: %v\n", err)
		return 2
	}

	if doc.Status != inventory.StatusSuccess {
		fmt.Fprintf(stderr, "stack-atlas: collection failed: %v\n", doc.Errors)
		return 1
	}

	fmt.Fprintf(stderr, "stack-atlas: discovered %d repositories, written to %s\n", len(doc.Repositories), cfg.OutputPath)
	return 0
}

func writeDocument(path string, doc inventory.Document) error {
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o644)
}
