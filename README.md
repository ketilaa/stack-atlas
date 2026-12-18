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
- Parses Dockerfiles for build stages (base images, `AS` stage names)
  and exposed ports. Same root-first, bounded-fallback-search pattern
  as ecosystem detection, searched independently — see
  `docs/SCHEMA.md`'s "Dockerfile analysis" section.
- Parses Kubernetes/OpenShift manifests found anywhere under a
  top-level `kubernetes/`, `k8s/`, or `openshift/` directory — not just
  files directly inside it, but also its subdirectories (e.g. a
  Kustomize-style `base/`/`overrides/` layout), descending as deep as
  evidence exists rather than stopping at the first match — extracting
  each resource's `apiVersion`/`kind`/`name`/`namespace` and every
  container image referenced anywhere in its pod spec (generically, not
  per `kind`) — see `docs/SCHEMA.md`'s "Kubernetes manifest analysis"
  section.
- Renders Kustomize overlays found the same way: resolving a
  kustomization file's `resources`/`patchesStrategicMerge`/`patches`
  fields (including nested bases, transitively) via
  `sigs.k8s.io/kustomize/api` into final, post-patch resources — e.g.
  an overlay that patches a base manifest's image tag is reported with
  the patched value, not the base's literal one. Fails closed on any
  unresolvable reference (never a partially-patched result) and
  refuses to resolve anything that looks like a remote (non-repository)
  reference — see `docs/SCHEMA.md`'s "Kustomize overlay rendering"
  section.
- Writes a versioned, structured JSON inventory (see `docs/SCHEMA.md`).
- Reports collection failures (authentication, network, API errors)
  clearly, without ever logging, printing, or writing the access token.
  A single repository's structure-fetch, ecosystem-detection,
  Dockerfile-analysis, Kubernetes-manifest-analysis, or
  Kustomize-overlay-rendering failure is recorded on that repository
  only and never fails the whole run.

**Not yet implemented:** cloning or reading repository file *contents*
beyond Dockerfiles and Kubernetes/Kustomize manifests, unbounded/
generic recursive structure discovery, Helm chart rendering, Kustomize
generators (`configMapGenerator`/`secretGenerator`) and other
transformers (`images`/`replicas`/`namePrefix`/…), ArgoCD `Application`
manifests, CI/CD parsing, dependency extraction, cross-repository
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
      ],
      "dockerfiles": [
        {
          "path": "Dockerfile",
          "stages": [
            { "name": "builder", "base_image": "golang:1.25-alpine" },
            { "base_image": "alpine:3.20" }
          ],
          "exposed_ports": ["8080"]
        }
      ],
      "kubernetes_manifests": [
        {
          "path": "kubernetes/deployment.yaml",
          "resources": [
            { "api_version": "v1", "kind": "Service", "name": "payments-service", "images": [] },
            {
              "api_version": "apps/v1",
              "kind": "Deployment",
              "name": "payments-service",
              "namespace": "prod",
              "images": ["gitlab.example.com:5050/platform/payments-service:1.2.3"]
            }
          ]
        }
      ],
      "kustomize_overlays": [
        {
          "path": "kubernetes/overlays/production/kustomization.yaml",
          "resources": [
            {
              "api_version": "apps/v1",
              "kind": "Deployment",
              "name": "payments-service",
              "namespace": "prod",
              "images": ["gitlab.example.com:5050/platform/payments-service:1.2.3"],
              "source_paths": [
                "kubernetes/base/deployment.yaml",
                "kubernetes/overlays/production/image-patch.yaml"
              ]
            }
          ]
        }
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

- Everything collected describes what exists in source control and what's
  configured for deployment — never what's actually deployed or running.
  A production-overlay manifest referencing an image is evidence of
  intended configuration, not confirmation that it's live; confirming
  actual running state would mean querying the target runtime (e.g. the
  Kubernetes API itself), which this tool deliberately doesn't do.
- GitLab only — no GitHub, Azure DevOps, or other provider support yet.
- No configuration file — environment variables and flags only.
- No retry/backoff for transient errors or GitLab rate limiting (HTTP
  429 is currently surfaced as a plain collection failure).
- No repository file *content* access (cloning, reading file bytes) —
  only structure (names/paths/types) and ecosystem markers' presence
  are discovered, never a marker file's actual contents.
- Structure discovery itself (`top_level_entries`) is top-level only,
  not recursive. Ecosystem detection, Dockerfile discovery, and
  Kubernetes manifest discovery can each look deeper than that (an
  adaptive, bounded fallback search), but they don't all search the
  same way: ecosystem/Dockerfile detection stops as soon as it finds
  one piece of evidence anywhere, so a repo with multiple components at
  different depths won't necessarily have all of them detected.
  Kubernetes manifest discovery, once it finds a `kubernetes/`/`k8s/`/
  `openshift/` directory, instead keeps descending through *all* of
  that directory's own subdirectories within the search bound, since
  real repositories keep manifests at more than one level at once (a
  Kustomize-style `base/`/`overrides/` layout) rather than evidence
  anywhere being sufficient on its own.
- Ecosystem detection's, Dockerfile discovery's, Kubernetes manifest
  discovery's, and Kustomize overlay discovery's fallback searches are
  all independent of each other — for a repository with no evidence at
  the root for any of them, each one ends up walking the same
  subdirectories separately rather than sharing one combined walk. A
  third detector needing the same pattern (the condition previously
  named as the trigger to revisit this) showed up with Kubernetes
  manifest discovery; a fourth (Kustomize) has now joined it, walking
  the identical `kubernetes/`/`k8s/`/`openshift/` subtree a second time
  just to find kustomization files instead of plain manifests. Still
  accepted for now, since a combined walk would need to reconcile two
  different stopping rules (stop at first match vs. collect everything)
  into one pass, and that redesign hasn't been shown to be worth its
  own risk yet — revisit if it's ever shown to matter in practice (e.g.
  API rate limiting on a real instance).
- Structure, ecosystem-detection, Dockerfile, Kubernetes-manifest, and
  Kustomize-overlay fetches all run one repository at a time,
  sequentially — on an instance with hundreds of repositories, total
  run time scales with repository count. Not optimized yet since it
  hasn't been shown to be a real bottleneck; a bulk/concurrent fetch is
  a candidate if it becomes one.
- Ecosystem detection is filename-based presence detection only (does a
  known marker file exist), not content parsing — no dependency
  extraction from `go.mod`/`package.json`/etc. yet, and Maven/Gradle
  markers are reported as `"jvm"` rather than distinguishing Java from
  Kotlin, which a filename alone can't do.
- Dockerfile parsing is a line-based scan, not a full parser:
  multi-line (backslash-continued) `FROM`/`EXPOSE` instructions aren't
  handled, and build-arg substitution (e.g. `FROM $BASE_IMAGE`) is
  captured literally rather than resolved.
- Dockerfile `stages` are recorded in build order but not classified as
  build-time-only versus the final runtime stage — a multi-stage
  build's intermediate compiler/build dependencies are reported the
  same way as its final, actually-shipped base image, with nothing
  indicating which stage is the one that ends up running.
- Kubernetes/Kustomize resources found at different paths (e.g. a
  `base/` directory and a `production` overlay that patches it) are
  still recorded independently, as separate `kustomize_overlays`
  entries each with their own fully-resolved values — rendering an
  overlay does not merge it with the base it patches into one
  cross-overlay fact. A consumer comparing a base's entry against an
  overlay's entry that references it (matching `kind`/`name`/
  `namespace`) can see what that overlay changed; resource counts
  still must not be read as distinct logical components without doing
  that correlation themselves.
- Kustomize overlay rendering (resolving `resources`/
  `patchesStrategicMerge`/`patches`, including nested bases) is
  implemented; Helm chart rendering, Kustomize generators
  (`configMapGenerator`/`secretGenerator`) and other transformers
  (`images`/`replicas`/`namePrefix`/…), and ArgoCD `Application`
  manifests are not. `kubernetes_manifests` (plain, literal YAML) is
  unaffected either way — a template file that isn't valid standalone
  YAML (e.g. containing unresolved `{{ ... }}` placeholders) is
  silently skipped there, not reported as an error.
- Kustomize's own patch-provenance tracking records which
  kustomization file *configured* a patch, not which specific patch
  file was responsible, so a rendered resource's `source_paths`
  attributes every patch file the configuring kustomization declares.
  Exact for the common case of one patch per kustomization; a
  kustomization with multiple patches targeting different resources
  will over-attribute (list a patch file that didn't actually touch a
  given resource).
- For a plain (non-Kustomize) manifest, a field that *is* valid YAML
  but is itself a placeholder a later deploy step is meant to replace
  (e.g. `image: myapp:dev`, left over from a template default) reads
  as a normal, confirmed value — it is indistinguishable from an
  intentional one. This is resolved for Kustomize-rendered overlays
  specifically (a `patchesStrategicMerge`/`patches` override is
  applied, so the final value is the one reported), but still applies
  to any manifest reached only via `kubernetes_manifests`.
- A `kind: List` document (the `kubectl get -o yaml` bulk-export
  convention, wrapping several resources under `items:`) is recorded as
  one resource named `"List"` with no images — its embedded `items` are
  not unwrapped into their own entries. Not yet implemented because no
  real-world evidence has shown this convention in use; revisit once it
  does.
- Kubernetes manifest discovery's subdirectory descent skips `vendor/`
  and `node_modules/` directories, the same exclusion ecosystem/
  Dockerfile detection use to avoid false-positive ecosystem evidence
  from a vendored dependency's own manifest. That original reasoning
  doesn't obviously apply to Kubernetes manifests (a vendored Helm
  chart's rendered output under `vendor/` could be real evidence), but
  it's reused as-is rather than special-cased, since no real-world
  evidence has shown manifests actually living under a `vendor/`-named
  directory; revisit if that changes.
- No CI/CD parsing, dependency extraction, or security indicators yet.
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
