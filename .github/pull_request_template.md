## What changed and why

<!-- One or two sentences. Link an issue if there is one. -->

## Checklist

- [ ] Tests added/updated first (TDD); `go test ./...`, `go vet ./...`,
      `gofmt -l .` are clean locally.
- [ ] Docs (`README.md`, `docs/SCHEMA.md`, `docs/ROADMAP.md`) updated if
      behavior, schema, or limitations changed.
- [ ] Agentic review run (`/code-review <PR#> --comment`) and findings
      addressed — see `CONTRIBUTING.md`.
- [ ] No new secrets/tokens logged, printed, or written to output; no
      new unbounded loops/reads; CI permission scope not widened
      beyond what the job needs.
