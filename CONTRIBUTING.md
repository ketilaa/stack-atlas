# Contributing

Stack Atlas is early-stage. This document describes the process for
getting a change into `main` — it will grow as the project does.

## Branching and PRs

- `main` is protected: no direct pushes. Every change goes through a
  pull request from a branch (`<topic>`, e.g. `gitlab-rate-limiting`).
- Opening a PR triggers CI (`gofmt -l`, `go vet ./...`,
  `go test -count=1 ./...` — which, as part of compiling the packages
  they run against, already fail on any build break — and
  `shellcheck install.sh`) via the `test` job in
  `.github/workflows/release.yml`. It must pass before merge.
- Merging to `main` additionally builds and publishes linux/darwin
  binaries to the rolling `latest` GitHub Release — this only happens
  on `main`, never on a PR branch.
- Branch protection currently requires 1 approving review — but GitHub
  never lets a PR author approve their own PR, and this repo has a
  solo maintainer, so that requirement is structurally unsatisfiable
  except via the repo admin's bypass of branch protection
  (`enforce_admins: false`). That's a known, intentional-for-now
  tension, not a resolved one: it means every merge today goes through
  an admin bypass rather than a real recorded approval. **Fixing it
  properly needs a human decision** (e.g. drop the required-approval
  count until there's a second maintainer, vs. add one now and accept
  the bypass) — this isn't something to change unilaterally, since it
  touches the repo's actual oversight controls. Until that decision is
  made, treat the human review step below as the real gate in
  practice, not the branch-protection count.

## Before opening a PR

1. Follow TDD: a failing test first, then the minimal change to pass
   it, then refactor. See `CLAUDE.md` for the project's engineering
   principles and module boundaries — read it before touching package
   structure.
2. Run locally:
   ```sh
   go build ./... && go vet ./... && gofmt -l . && go test -count=1 ./...
   shellcheck install.sh   # or at least: sh -n install.sh
   ```
3. Update `docs/SCHEMA.md` / `docs/ROADMAP.md` / `README.md` /
   `CLAUDE.md` if the change affects the output schema, capabilities,
   limitations, or module boundaries described there — docs are
   expected to stay in sync with behavior, not trail behind it.

## Agentic review

Before requesting human review, run an agentic code review against the
PR and post its findings as inline PR comments:

```sh
/code-review <PR-number> --comment
```

Use a higher effort level (`high` or `ultra`) for anything touching
credential handling, the GitLab client, the release workflow, or
`install.sh` — anything in CLAUDE.md's "What a review should weigh
heavily" checklist. `ultra` runs a deeper multi-agent cloud review; use
it for larger or higher-risk PRs, not routine ones.

Address or explicitly respond to every posted finding (fix it, or
explain why it's not applicable) before moving to human review.

The only exception: a genuinely trivial change with zero behavioral or
doc-content risk (e.g. fixing a typo, a broken link) may skip this
step — but that's a narrow judgment call for whoever merges, not a
blanket exemption for anything labeled "docs-only" (this very process
doc was itself docs-only, and the review still found real issues).

## Human review and merge

A human reviews the diff plus the agentic review's comments, weighing
CLAUDE.md's "What a review should weigh heavily" checklist (security
first, then test quality, then DRY/SOLID/modularity) — see that file
for the actual criteria, rather than restating them here.

Once satisfied, the human approves and merges via the GitHub UI
(squash merge preferred, to keep `main`'s history one commit per
logical change). CI must still be green at merge time.
