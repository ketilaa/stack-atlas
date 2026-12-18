# Working in this repository

This file is for any Claude Code session (interactive or an agentic
review) working in stack-atlas. It captures conventions that aren't
obvious from reading any single file.

## Engineering principles

1. Small, independently verifiable vertical slices.
2. Test-driven development: write a failing test first, then the
   minimum code to pass it, then refactor.
3. Deterministic collection, not LLM inference, for anything that ends
   up in the inventory JSON.
4. Every collected fact carries evidence/provenance; distinguish facts,
   unknowns, and collection failures explicitly (see
   `docs/SCHEMA.md`'s "Partial and failed collection" section).
5. Secrets (the GitLab token) are env-var only, never a flag, never
   logged/printed/written, and the HTTP client never follows redirects
   (see `internal/provider/gitlab/client.go`) so a token can't be
   forwarded to an unintended host.
6. Minimal dependencies — think twice before adding a third-party Go
   dependency. Two justified exceptions so far:
   - `gopkg.in/yaml.v3` (Kubernetes manifest parsing): hand-rolling a
     YAML parser the way Dockerfile parsing hand-rolls a line scanner
     would be unsafe given YAML's real complexity (multi-document,
     anchors, quoting), and it has no heavyweight transitive
     dependencies of its own.
   - `sigs.k8s.io/kustomize/api` (Kustomize overlay rendering):
     hand-rolling strategic-merge/JSON6902 patch semantics correctly
     would risk silently-wrong merged "fact" data, worse than not
     having the feature at all. Unlike `yaml.v3`, this one does pull in
     real transitive dependencies (`kyaml`, `sigs.k8s.io/yaml`,
     `evanphx/json-patch`, …) — a deliberate, scoped exception, not a
     precedent lowering this bar. Confined to `internal/detect` by a
     dedicated `internal/archtest` rule so its footprint stays visible
     and checked rather than spreading unnoticed. It also means
     talking to a real, non-trivial library whose own internals can
     surprise you — confirmed empirically (not assumed from docs) that
     its remote-base loader shells out to a real `git clone`
     regardless of the in-memory filesystem otherwise used, which is
     why `internal/discovery` refuses to resolve or fetch anything
     that looks like a remote reference before it ever reaches this
     package. When using a dependency like this for something
     security-relevant, verify its actual behavior against its real
     source rather than trusting documentation or assumptions.

   That's the bar for the next one too - not "a library exists," but
   "hand-rolling this specific thing would be unsafe or unreasonably
   complex."
7. No speculative abstractions. The provider/inventory/discovery
   package split exists because there's a real seam there today, not
   because a second provider is imminent — don't add a plugin
   framework, generic `Provider` interface, or config file support
   until a second concrete need actually shows up.

## Module layout (keep this boundary intact)

- `internal/config` — loads and validates settings from env vars/flags.
  Knows nothing about GitLab or the inventory schema.
- `internal/provider/gitlab` — GitLab REST API client. Speaks GitLab's
  wire format (`Project`) only; never imports `internal/inventory`.
- `internal/inventory` — the versioned, provider-agnostic output
  schema. Never imports a provider package.
- `internal/detect` — pure logic deriving facts (currently: ecosystem
  detection, Dockerfile parsing, Kubernetes/OpenShift manifest parsing,
  Kustomize overlay rendering) from already-fetched data (structure
  entries, raw file bytes, a resolved kustomization file graph). No I/O
  of its own, and never imports a provider package — if a detector
  needs more evidence than it was given, that's `internal/discovery`'s
  job to go fetch, not this package's. `sigs.k8s.io/kustomize` is
  confined to this package alone (see principle 6, and the
  `internal/archtest` rule enforcing it).
- `internal/discovery` — the only package allowed to import both a
  provider package and `internal/inventory`; it's where the mapping
  from provider-specific to generic happens, and where any extra I/O
  a detector's output implies (e.g. ecosystem detection's bounded
  subdirectory fallback) actually lives.
- `cmd/stack-atlas` — thin CLI wiring (flags, exit codes, file I/O).
  Business logic belongs in `internal/*`, not here.

If a change seems to require crossing one of these boundaries the
wrong way (e.g. `internal/inventory` needing to know about GitLab),
that's a signal to stop and reconsider the design rather than push
through it. `internal/archtest` enforces these rules automatically
(via the real import graph, not just this prose) — if you add a new
internal package, decide where it sits in this layout and extend that
test rather than leaving it unchecked.

## Workflow

- All changes land via a PR against `main` — direct pushes to `main`
  are blocked by branch protection (required status check: the `test`
  CI job). No required-approval count is configured yet, deliberately
  — see CONTRIBUTING.md for why, and for the command to add one back
  once there's a second maintainer.
- TDD: new behavior gets a failing test first. `go test -count=1 ./...`
  must be green, `go vet ./...` clean, and `gofmt -l .` empty before a
  PR is considered ready. Use `-count=1`, not plain `go test` — this
  repo has at least one test (`internal/archtest`) whose correctness
  depends on files it doesn't statically import, which Go's test cache
  can silently get wrong otherwise.
- Every package boundary change should still make sense against the
  "Module layout" section above — update it if the boundary itself
  changes, not just when files move.
- After running `/code-review <PR#> --comment`, verify it actually
  posted something before telling anyone review feedback landed — see
  CONTRIBUTING.md's "Agentic review" section for why and how.

## What a review (human or agentic) should weigh heavily

Per the project's stated priorities, in roughly this order:

1. **Security**: credential handling (env-only, never logged, never in
   output/errors), least-privilege API usage, no new unbounded
   resource use (unbounded reads, unguarded loops), no new redirect-
   following or TLS-verification bypass, CI changes don't widen
   `GITHUB_TOKEN` permissions beyond what a job actually needs.
2. **Test quality**: new behavior has a test that would fail without
   the change; tests assert observable behavior, not implementation
   details; HTTP-touching code is tested via `httptest`, never a real
   network call; edge cases (empty results, pagination boundaries,
   partial failures) aren't skipped.
3. **DRY / SOLID / modularity**: no duplicated logic that belongs in
   one place; each package keeps a single, clear responsibility (see
   "Module layout"); prefer small composable functions over large ones;
   don't reach for an interface or abstraction until there are two real
   call sites that need it — one is not a pattern.

A finding that violates (1) blocks merge. Findings on (2)/(3) are worth
raising even when they're not blocking, since the project is still
small enough to fix cheaply.
