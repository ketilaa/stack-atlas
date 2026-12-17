# Stack Atlas

Deterministic, evidence-backed technical discovery and inventory for
software repositories and their infrastructure configuration.

Stack Atlas inspects repositories on a Git provider and produces a
structured, machine-readable inventory with clear provenance — built to
support portfolio management, architecture/dependency mapping, technical
debt assessment, change detection over time, and (optionally) AI-assisted
analysis. The tool is useful on its own, independent of any LLM.

> **Status:** early stage. This README describes what is actually
> implemented today, plus near-term plans. See `docs/ROADMAP.md` for the
> full hypothesized sequence of future increments — most of what is
> described in "Vision" below is **not yet built**.

## Vision

The long-term goal is a generic, extensible inventory tool covering:
repository metadata and activity, languages/frameworks, build systems and
dependencies, container and Kubernetes/Helm/Kustomize configuration,
CI/CD pipelines, application integrations, security/maintainability
indicators, and cross-repository relationships — all deterministic,
reproducible, and traceable to source.

## Currently implemented

- Connects to a GitLab instance (self-hosted or GitLab.com) via its REST
  API.
- Discovers repositories (projects) the token owner is a member of, by
  default, following pagination; `-all-projects` widens this to every
  project visible to the token (see [Configuration](#configuration)).
- Collects a minimal metadata set per repository: provider ID, name,
  full path/namespace, default branch, web URL, archived status, and last
  activity timestamp.
- Discovers each repository's top-level structure (file/directory/
  submodule names, not recursive, no content read) without cloning —
  evidence later increments build on instead of re-fetching it
  themselves.
- Detects build-system/language ecosystems (currently: Go, JVM
  (Maven/Gradle), JavaScript, TypeScript, Python, PHP, .NET) from that
  structure. Looks at the root first; if nothing's there, falls back to
  an adaptive, bounded search into subdirectories that stops as soon as
  evidence is found — see `docs/SCHEMA.md`'s "Ecosystem detection"
  section for exactly how facts/unknowns/failures are distinguished
  here.
- Writes a versioned, structured JSON inventory (see `docs/SCHEMA.md`).
- Reports collection failures (authentication, network, API errors)
  clearly, without ever logging, printing, or writing the access token.
  A single repository's structure-fetch or ecosystem-detection failure
  is recorded on that repository only and never fails the whole run.

**Not yet implemented:** cloning or reading repository file *contents*,
unbounded/generic recursive structure discovery, Docker/Kubernetes/Helm
analysis, CI/CD parsing, dependency extraction, cross-repository
relationships, security indicators, AI-assisted analysis, and any Git
provider other than GitLab. See `docs/ROADMAP.md`.

## Prerequisites

- Go 1.25 or later (to build from source).
- Network access from wherever you run Stack Atlas to the target GitLab
  instance's API.
- A GitLab personal access token — see [GitLab token requirements](#gitlab-token-requirements).

## Installation

### Install script

```sh
curl -fsSL https://raw.githubusercontent.com/ketilaa/stack-atlas/main/install.sh | sh
```

This detects your OS/architecture (linux or darwin, amd64 or arm64),
downloads the matching binary from the `latest` release, and verifies it
against the published `checksums.txt`. It **never invokes `sudo`**: it
installs to `/usr/local/bin` only if that's already writable by your
user, and otherwise falls back to `~/.local/bin` (printing a note if you
need to add that to your `PATH`). To install system-wide on a machine
where `/usr/local/bin` requires elevated permissions, run the script
with `sudo` yourself, or set `STACK_ATLAS_INSTALL_DIR` to a directory you
control. As with any installer fetched over the network, you can inspect
[`install.sh`](install.sh) before piping it into a shell.

### Prebuilt binary (manual)

Every push to `main` that passes CI publishes `linux`/`darwin` (amd64 and
arm64) binaries to the repository's **`latest` pre-release** on the
GitHub Releases page (overwritten on each successful build — not a
versioned release). Download the archive matching your platform, extract
it, and run the `stack-atlas` binary inside.

### Build from source

```sh
git clone https://github.com/ketilaa/stack-atlas.git
cd stack-atlas
go build -o stack-atlas ./cmd/stack-atlas
```

This produces a single `stack-atlas` binary with no runtime dependencies.

## Configuration

Stack Atlas is configured via environment variables (for secrets) and a
command-line flag (for the non-secret output path). There is currently no
configuration file — all configuration is flag/environment based.

| Setting           | How to set it                       | Required | Notes                                              |
|--------------------|--------------------------------------|----------|-----------------------------------------------------|
| GitLab base URL     | `STACK_ATLAS_GITLAB_URL` env var     | yes      | e.g. `https://gitlab.example.com`. Trailing slash is trimmed automatically. |
| GitLab access token | `STACK_ATLAS_GITLAB_TOKEN` env var   | yes      | Never pass this as a flag — flags can leak into shell history and process listings. |
| Output path         | `-output` / `-o` flag                | no       | Defaults to `inventory.json`.                       |
| Discovery scope      | `-all-projects` flag                | no       | By default, only projects you are a member of are discovered. Pass this flag to also include public/internal-visibility projects you can see but were never added to. |

The token is only ever sent as the `PRIVATE-TOKEN` header on requests to
the configured GitLab base URL. It is never written to the output file,
never included in log output, and never included in error messages.
Stack Atlas also never follows HTTP redirects on API requests, so a
misconfigured or compromised redirect can't cause the token to be sent to
an unintended host.

### Self-hosted instances and TLS

Stack Atlas does not disable TLS verification and uses your operating
system's trust store. If your self-hosted GitLab instance uses a
certificate from a private/internal CA, add that CA to your OS trust
store, or (on Linux/macOS) point Go's standard library at it directly via
the `SSL_CERT_FILE` or `SSL_CERT_DIR` environment variables — no code
changes are required.

## GitLab token requirements

Create a **personal access token** (User Settings → Access Tokens) with:

- Scope: **`read_api`** (read-only access to the REST API). Do not grant
  `api` (read-write) or any administrative scope.
- No special GitLab role is required beyond whatever role already grants
  you visibility into the projects you want discovered (e.g. being a
  member of those projects/groups).

Stack Atlas only issues `GET` requests and never requests administrative
endpoints.

## Example invocation

```sh
export STACK_ATLAS_GITLAB_URL="https://gitlab.example.com"
export STACK_ATLAS_GITLAB_TOKEN="glpat-xxxxxxxxxxxxxxxxxxxx"

./stack-atlas -o inventory.json
```

On success, this prints a one-line summary to stderr and writes the
inventory to `inventory.json`. Exit code is `0` on success (including
`-h`/`-help`), `1` if collection failed (see the written file's `errors`
field for why), and `2` for anything that prevented a run — invalid
flags, invalid configuration, or a failure to write the output file (no
inventory file is written in that case).

## Example JSON output

```json
{
  "schema_version": "1.0",
  "provider": "gitlab",
  "instance_url": "https://gitlab.example.com",
  "collected_at": "2026-06-01T09:30:00Z",
  "status": "success",
  "errors": [],
  "repositories": [
    {
      "provider": "gitlab",
      "provider_id": "42",
      "name": "payments-service",
      "path_with_namespace": "platform/payments-service",
      "default_branch": "main",
      "web_url": "https://gitlab.example.com/platform/payments-service",
      "archived": false,
      "last_activity_at": "2026-05-28T14:12:03Z",
      "top_level_entries": [
        { "name": "cmd", "path": "cmd", "type": "directory" },
        { "name": "go.mod", "path": "go.mod", "type": "file" }
      ],
      "ecosystems": [
        { "name": "go", "evidence": ["go.mod"] }
      ]
    }
  ]
}
```

See `docs/SCHEMA.md` for the full field reference and determinism/error
semantics.

## Running tests

```sh
go test -count=1 ./...
```

All tests run against mocked HTTP servers (`net/http/httptest`) and do
not require access to a real GitLab instance. Use `-count=1`, not plain
`go test` — one test's correctness depends on files it doesn't
statically import, which Go's result cache can get wrong otherwise (see
`CLAUDE.md`).

## Current limitations

- GitLab only — no GitHub, Azure DevOps, or other provider support yet.
- No configuration file — environment variables and flags only.
- No retry/backoff for transient errors or GitLab rate limiting (HTTP
  429 is currently surfaced as a plain collection failure).
- No repository file *content* access (cloning, reading file bytes) —
  only structure (names/paths/types) and ecosystem markers' presence
  are discovered, never a marker file's actual contents.
- Structure discovery itself (`top_level_entries`) is top-level only,
  not recursive. Ecosystem detection can look deeper than that (an
  adaptive, bounded fallback search), but only as far as it needs to
  find evidence — it stops as soon as it does, so it won't necessarily
  find every component in a repo with multiple ones at different
  depths.
- Structure and ecosystem-detection fetches run one repository at a
  time, sequentially — on an instance with hundreds of repositories,
  total run time scales with repository count. Not optimized yet since
  it hasn't been shown to be a real bottleneck; a bulk/concurrent fetch
  is a candidate if it becomes one.
- Ecosystem detection is filename-based presence detection only (does a
  known marker file exist), not content parsing — no dependency
  extraction from `go.mod`/`package.json`/etc. yet, and Maven/Gradle
  markers are reported as `"jvm"` rather than distinguishing Java from
  Kotlin, which a filename alone can't do.
- No scanning of containers, Kubernetes manifests,
  CI/CD, dependencies, or security indicators yet.
- Only one Git provider's worth of behavior exists today, so the
  provider/inventory separation is informed by a single example and may
  need to flex once a second provider or scanner is added.

## Security

See [`SECURITY.md`](SECURITY.md) for the vulnerability reporting
process and the security properties Stack Atlas commits to.

## Contributing

All changes go through a PR against `main` (direct pushes are blocked)
with CI and an agentic + human review before merge. See
[`CONTRIBUTING.md`](CONTRIBUTING.md) for the process and
[`CLAUDE.md`](CLAUDE.md) for the module boundaries and engineering
principles a change is expected to respect.

## License

MIT — see `LICENSE`.
