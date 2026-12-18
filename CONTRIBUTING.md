# Contributing

Stack Atlas is early-stage. This document describes the process for
getting a change into `main` — it will grow as the project does.

## Branching and PRs

- `main` is protected: no direct pushes. Every change goes through a
  pull request from a branch (`<topic>`, e.g. `gitlab-rate-limiting`).
- Opening a PR triggers `.github/workflows/ci.yml`'s `test` job
  (`gofmt -l`, `go vet ./...`, `go test -count=1 ./...` — which, as
  part of compiling the packages they run against, already fail on any
  build break — and `shellcheck install.sh`). It must pass before
  merge.
- Pushing to `main` (i.e. merging a PR) triggers
  `.github/workflows/release.yml` instead, which runs that same `test`
  job (reused via `workflow_call`, not duplicated), then builds and
  publishes linux/darwin binaries to the rolling `latest` GitHub
  Release. `release.yml` has no `pull_request` trigger at all, so this
  never runs on a PR branch — if you see a run on a PR, it'll be
  `ci.yml`, never `release.yml`.
- Branch protection does **not** currently require an approving
  review: GitHub never lets a PR author approve their own PR, and with
  a solo maintainer that requirement would be structurally
  unsatisfiable except via an admin bypass — a bypassed-every-time
  rule is worse than no rule, so it was deliberately left off rather
  than quietly worked around. The human-review step below is still a
  real, manual gate; it's just not enforced by a branch-protection
  review count. **Once a second maintainer joins, add a required
  approval count back**:
  ```sh
  gh api -X PATCH repos/ketilaa/stack-atlas/branches/main/protection/required_pull_request_reviews \
    -f required_approving_review_count=1
  ```
  since at that point the requirement stops being structurally
  unsatisfiable.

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

**Verify the comments actually landed** before relying on them —
`--comment` doesn't always result in anything actually posted, despite
the review reporting findings (this has happened on this repo). Check
a **before/after count**, not just whether the count is non-zero — a
PR can already have prior comments (an earlier review attempt, human
discussion), so a bare non-zero count doesn't prove *this* run posted
anything:
```sh
before=$(gh api repos/ketilaa/stack-atlas/pulls/<PR#>/comments --jq 'length')
# ...run /code-review <PR#> --comment...
after=$(gh api repos/ketilaa/stack-atlas/pulls/<PR#>/comments --jq 'length')
# also check issues/<PR#>/comments for issue-level comments
```
If `after` isn't greater than `before` (on either endpoint) despite
findings being reported, post a manual summary comment covering what
was found and how each item was addressed, rather than treating the
review step as done just because it ran.

*Possible future improvement, deliberately deferred until after the
core tool ships:* a Claude Code hook (e.g. on `SubagentStop`) could
automate this verification, or even auto-post on the review's behalf,
instead of relying on whoever's running the review to remember. Not
worth the added tooling complexity yet for something that's happened
once — revisit if it keeps happening.

Address or explicitly respond to every posted finding (fix it, or
explain why it's not applicable) before moving to human review.

The only exception: a genuinely trivial change with zero behavioral or
doc-content risk (e.g. fixing a typo, a broken link) may skip this
step — but that's a narrow judgment call for whoever merges, not a
blanket exemption for anything labeled "docs-only" (this very process
doc was itself docs-only, and the review still found real issues).

**Once the review-and-fix cycle is actually done, go back and update
the PR description's own checklist** (check the agentic-review item,
replacing "pending" wording with what actually happened) — don't leave
it saying "pending" on a PR that's otherwise ready for human review.
This has been missed twice in practice (PRs #9 and #10 both sat with a
stale/malformed checkbox after the review was already complete and
addressed), so treat updating the PR description as the last step of
the review cycle itself, not an optional afterthought. If a review step
in this checklist can't realistically be followed up on for some PR,
remove that checklist line rather than leave it permanently unchecked
— an unchecked box should mean "not done yet," not "we don't track
this."

## Human review and merge

A human reviews the diff plus the agentic review's comments, weighing
CLAUDE.md's "What a review should weigh heavily" checklist (security
first, then test quality, then DRY/SOLID/modularity) — see that file
for the actual criteria, rather than restating them here.

Once satisfied, the human approves and merges via the GitHub UI
(squash merge preferred, to keep `main`'s history one commit per
logical change). CI must still be green at merge time.
