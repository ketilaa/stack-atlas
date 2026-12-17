# Contributing

Stack Atlas is early-stage. This document describes the process for
getting a change into `main` — it will grow as the project does.

## Branching and PRs

- `main` is protected: no direct pushes. Every change goes through a
  pull request from a branch (`<topic>`, e.g. `gitlab-rate-limiting`).
- Opening a PR triggers CI (`go build`, `go vet`, `gofmt -l`,
  `go test ./...`, `shellcheck install.sh`) via the `test` job in
  `.github/workflows/release.yml`. It must pass before merge.
- Merging to `main` additionally builds and publishes linux/darwin
  binaries to the rolling `latest` GitHub Release — this only happens
  on `main`, never on a PR branch.
- One approving review is required before merge. GitHub does not let a
  PR author approve their own PR, so for now (solo maintainer) merging
  your own PR after review comments are addressed is done via the
  repository admin's bypass — once there's more than one maintainer,
  that bypass should be reconsidered.

## Before opening a PR

1. Follow TDD: a failing test first, then the minimal change to pass
   it, then refactor. See `CLAUDE.md` for the project's engineering
   principles and module boundaries — read it before touching package
   structure.
2. Run locally:
   ```sh
   go build ./... && go vet ./... && gofmt -l . && go test ./...
   sh -n install.sh   # and shellcheck install.sh, if installed
   ```
3. Update `docs/SCHEMA.md` / `docs/ROADMAP.md` / `README.md` if the
   change affects the output schema, capabilities, or limitations
   described there — docs are expected to stay in sync with behavior,
   not trail behind it.

## Agentic review

Before requesting human review, run an agentic code review against the
PR and post its findings as inline PR comments:

```sh
/code-review <PR-number> --comment
```

Use a higher effort level (`high` or `ultra`) for anything touching
credential handling, the GitLab client, the release workflow, or
`install.sh` — anything in the "Security" section of `CLAUDE.md`'s
review checklist. `ultra` runs a deeper multi-agent cloud review; use
it for larger or higher-risk PRs, not routine ones.

Address or explicitly respond to every posted finding (fix it, or
explain why it's not applicable) before moving to human review.

## Human review and merge

A human reviews the diff plus the agentic review's comments, weighing:

1. **Security** — credential handling, least privilege, resource
   bounds, CI permission scope. Blocking if violated.
2. **Test quality** — new behavior is covered by a test that fails
   without the change; tests exercise observable behavior via mocked
   HTTP, not real network calls.
3. **DRY / SOLID / modularity** — no duplicated logic, each package
   keeps one clear responsibility, no speculative abstractions.

Once satisfied, the human approves and merges via the GitHub UI
(squash merge preferred, to keep `main`'s history one commit per
logical change). CI must still be green at merge time.
