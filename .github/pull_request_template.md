## What changed and why

<!-- One or two sentences. Link an issue if there is one. -->

## Checklist

See `CONTRIBUTING.md` for details on each item.

- [ ] Tests added/updated first (TDD); `go build ./...`,
      `go vet ./...`, `gofmt -l .`, and `go test -count=1 ./...` are
      clean locally, and `shellcheck install.sh` if `install.sh`
      changed.
- [ ] Docs (`README.md`, `docs/SCHEMA.md`, `docs/ROADMAP.md`,
      `CLAUDE.md`) updated if behavior, schema, limitations, or module
      boundaries changed.
- [ ] Agentic review run (`/code-review <PR#> --comment`) and findings
      addressed, unless this is a genuinely trivial change (see
      CONTRIBUTING.md's "Agentic review" section).
- [ ] Addressed `CLAUDE.md`'s review checklist (security, test
      quality, DRY/SOLID/modularity).
