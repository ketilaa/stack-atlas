# Inventory schema

Stack Atlas writes a single JSON document per run. The schema is
versioned via the top-level `schema_version` field so that future,
incompatible changes can be detected by consumers.

## Current version: `1.0`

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
      ]
    },
    {
      "provider": "gitlab",
      "provider_id": "43",
      "name": "legacy-import-job",
      "path_with_namespace": "platform/legacy-import-job",
      "default_branch": "",
      "web_url": "https://gitlab.example.com/platform/legacy-import-job",
      "archived": false,
      "last_activity_at": "2024-02-01T00:00:00Z",
      "top_level_entries": [],
      "ecosystems": [],
      "dockerfiles": []
    },
    {
      "provider": "gitlab",
      "provider_id": "44",
      "name": "flaky-mirror",
      "path_with_namespace": "platform/flaky-mirror",
      "default_branch": "main",
      "web_url": "https://gitlab.example.com/platform/flaky-mirror",
      "archived": false,
      "last_activity_at": "2026-04-01T00:00:00Z",
      "top_level_entries": [],
      "structure_error": "gitlab: API request failed with status 404",
      "ecosystems": [],
      "ecosystem_detection_error": "gitlab: API request failed with status 404",
      "dockerfiles": [],
      "dockerfile_analysis_error": "gitlab: API request failed with status 404"
    },
    {
      "provider": "gitlab",
      "provider_id": "45",
      "name": "api-platform",
      "path_with_namespace": "platform/api-platform",
      "default_branch": "main",
      "web_url": "https://gitlab.example.com/platform/api-platform",
      "archived": false,
      "last_activity_at": "2026-05-01T00:00:00Z",
      "top_level_entries": [
        { "name": "backend", "path": "backend", "type": "directory" }
      ],
      "ecosystems": [
        { "name": "jvm", "evidence": ["backend/src/pom.xml"] }
      ],
      "dockerfiles": []
    }
  ]
}
```

### Top-level fields

| Field           | Type     | Description                                                                 |
|-----------------|----------|-------------------------------------------------------------------------------|
| `schema_version`| string   | Version of this document shape.                                             |
| `provider`      | string   | Git provider queried (currently always `"gitlab"`).                         |
| `instance_url`  | string   | Base URL of the specific instance queried.                                  |
| `collected_at`  | string   | UTC timestamp (RFC 3339) when collection ran.                               |
| `status`        | string   | `"success"` or `"failed"`.                                                   |
| `errors`        | string[] | Human-readable, credential-free error descriptions. Empty on success.       |
| `repositories`  | array    | Discovered repositories. Sorted by `provider_id` for deterministic output.  |

### Repository fields

| Field                 | Type    | Description                                                                 |
|-----------------------|---------|------------------------------------------------------------------------------|
| `provider`            | string  | Provider the repository was discovered on.                                 |
| `provider_id`         | string  | The provider's own stable identifier. **Not assumed unique across providers or instances** — treat `(provider, instance_url, provider_id)` as the stable key. |
| `name`                | string  | Repository display name.                                                   |
| `path_with_namespace` | string  | Full path including group/namespace.                                       |
| `default_branch`      | string  | Default branch name.                                                       |
| `web_url`             | string  | Browsable URL for the repository.                                          |
| `archived`            | bool    | Whether the repository is archived.                                        |
| `last_activity_at`    | string  | Provider-reported last activity timestamp.                                 |
| `top_level_entries`   | array   | Entries at the repository root (not recursive). Always present — an empty array for a genuinely empty repository (see below) as well as when `structure_error` is set. |
| `structure_error`     | string  | Present only if fetching this repository's structure failed. Omitted entirely on success — including for a genuinely empty repository, which is a fact, not a failure. |
| `ecosystems`          | array   | Detected build-system/language ecosystems. Always present (an empty array when none were detected — see below). |
| `ecosystem_detection_error` | string | Present only if ecosystem detection itself failed (couldn't fetch the data needed, not "found nothing"). Omitted on success, including when detection genuinely confirmed no evidence exists. |
| `dockerfiles`         | array   | Parsed Dockerfiles found at the repository root. Always present (an empty array when none were found). |
| `dockerfile_analysis_error` | string | Present only if a Dockerfile was found but its content couldn't be fetched or read. Omitted on success, including when there's genuinely no Dockerfile at the root. |

### Top-level entry fields

| Field  | Type   | Description                                                      |
|--------|--------|-------------------------------------------------------------------|
| `name` | string | Entry's file or directory name.                                   |
| `path` | string | Entry's path (equal to `name` for a top-level entry).             |
| `type` | string | `"file"`, `"directory"`, or `"submodule"`. An unrecognized provider type is passed through verbatim rather than dropped. |

### Ecosystem fields

| Field      | Type     | Description                                                              |
|------------|----------|---------------------------------------------------------------------------|
| `name`     | string   | Detected ecosystem: `"go"`, `"jvm"`, `"javascript"`, `"typescript"`, `"python"`, `"php"`, or `"dotnet"`. `"jvm"` (not `"java"` or `"kotlin"`) is used for Maven/Gradle markers, since a build-file name alone can't distinguish Java from Kotlin — naming it more specifically than the evidence supports would misrepresent a fact as more certain than it is. |
| `evidence` | string[] | Path(s) of the marker file(s) that proved this ecosystem's presence, sorted. Never empty. |

### Ecosystem detection

Detection first looks at `top_level_entries` (free — no extra API calls,
since increment 2 already fetched it). If that finds nothing and the
repository has commits, it falls back to an adaptive, bounded search:
breadth-first through subdirectories, stopping as soon as evidence is
found or there's nothing left to explore within an internal safety
bound. It is not a generic recursive structure scan — it exists only to
answer "is there ecosystem evidence here," and stops the moment it has
an answer.

The search visits sibling subdirectories in a deterministic (sorted by
path) order, and skips well-known dependency-vendoring directories
(`vendor/`, `node_modules/`) entirely. Both matter for correctness, not
just style: without a fixed visit order, which of two sibling
directories' evidence "wins" when the search stops early could vary
between runs of an unchanged repository (GitLab's tree API documents no
guaranteed stable order), breaking this schema's determinism guarantee;
and without skipping vendored directories, a vendored dependency's own
manifest (e.g. a Go tool vendored under `vendor/` with its own `go.mod`)
could produce a false-positive ecosystem for a repository that isn't
actually written in that ecosystem at its own source level.

This distinguishes three outcomes per repository, the same facts/
unknowns/failures principle used throughout this schema:

- **Evidence found** (anywhere, root or nested): `ecosystems` is
  non-empty, `ecosystem_detection_error` is omitted.
- **Confirmed no evidence**: the search completed — reached the root
  and *every* reachable subdirectory within the search bound, without
  error — and genuinely found nothing. `ecosystems: []`,
  `ecosystem_detection_error` omitted — this is a fact, not a failure.
- **Unknown**: the search couldn't be completed, for any reason —
  a subdirectory fetch failed, the root structure fetch itself had
  already failed, *or* the internal search bound was reached while
  directories were still left unexplored. `ecosystems: []` with
  `ecosystem_detection_error` set — this is explicitly *not* the same
  as "confirmed no evidence," since the search never actually finished.

A single subdirectory's fetch failure during the fallback search is
skipped rather than aborting the whole search, since evidence found
elsewhere is still valid; it only becomes an "unknown" outcome if
evidence is never found and the search didn't actually finish (a fetch
failed, or the bound was hit first). An authentication failure is
treated as systemic (same token, every call) and stops the search
immediately, short-circuiting remaining repositories' detection too —
matching `structure_error`'s existing authentication short-circuit.

### Dockerfile fields

| Field           | Type   | Description                                                           |
|-----------------|--------|-------------------------------------------------------------------------|
| `path`          | string | Which Dockerfile this is (a repository can have more than one, e.g. `"Dockerfile"` and `"Dockerfile.ci"`). |
| `stages`        | array  | One entry per `FROM` instruction, **in the Dockerfile's own order** — unlike most arrays in this schema, stage order is not sorted, because the build sequence it reflects is itself meaningful information. |
| `exposed_ports` | string[] | Every port from every `EXPOSE` instruction, deduplicated and sorted. Kept as literal strings (e.g. `"8080"`, `"9090/udp"`), not parsed into numbers, since `EXPOSE` can specify a protocol suffix or an unresolved build variable. |

### Dockerfile stage fields

| Field        | Type   | Description                                                                 |
|--------------|--------|-------------------------------------------------------------------------------|
| `name`       | string | The stage's `AS <name>` alias, if any. Omitted for an unnamed stage.        |
| `base_image` | string | The image reference exactly as written after `FROM`. This is captured literally even when it actually refers to an earlier named stage rather than an external registry image (e.g. `FROM builder AS final`) — that distinction isn't resolved here. |

### Dockerfile analysis

Dockerfile discovery looks for files named exactly `Dockerfile` or
matching `Dockerfile.<suffix>` (e.g. `Dockerfile.dev`). It checks the
repository root first (free — already fetched); if that finds none and
the repository has commits, it falls back to the same adaptive, bounded
subdirectory search ecosystem detection uses, stopping as soon as one
directory's entries contain a Dockerfile-named file. It is its own
independent search, not shared with ecosystem detection's — for a
repository with neither kind of evidence at the root, both detectors
end up walking the same subdirectories separately. That redundancy is
an accepted cost of keeping the two detectors decoupled rather than
merging them into one combined walk; revisit if it ever proves to
matter in practice.

Parsing itself is a line-based scan, not a full Dockerfile parser:
multi-line (backslash-continued) `FROM`/`EXPOSE` instructions aren't
handled, and build-arg substitution (e.g. `FROM $BASE_IMAGE`) is
captured literally rather than resolved — both deliberate
simplifications, since real-world Dockerfiles overwhelmingly write
these two instructions on a single line without variable substitution.

The same facts/unknowns/failures distinction applies here as elsewhere:
if a Dockerfile-named file is found but its content can't be fetched,
that's reported as `dockerfile_analysis_error` (unknown), not treated
as "no Dockerfile." If a repository has multiple Dockerfile candidates
and only some fail to fetch, the ones that succeeded are still reported
without an error — partial evidence is still evidence. Detection is
skipped entirely (not attempted) when the root structure fetch itself
already failed, reusing that same error rather than attempting a
pointless fetch with no reliable file list to search. An authentication
failure stops analysis immediately and is treated as systemic, exactly
like `structure_error`/`ecosystem_detection_error`'s own short-circuit.

### Empty repositories

A repository with no commits yet has no default branch. Stack Atlas
treats that as a fact about the repository, not a collection failure: it
reports `top_level_entries: []` without ever calling the provider's
structure API, and `structure_error` is omitted. This is distinct from a
structure **fetch failure** (e.g. a transient API error) on a repository
that does have commits — that case still reports `top_level_entries: []`,
but with `structure_error` set.

A single repository's structure-fetch failure never changes the
Document-level `status` — the rest of an otherwise-successful run is
still useful evidence, so a single flaky/broken repository doesn't
invalidate everything else that was collected.

## Determinism

`collected_at` will differ between runs by design — it records when
collection happened, not a property of the source data. Given the same
repositories and metadata on the provider side, every other field is
identical between runs, including ordering: `repositories` is sorted by
`provider_id`, each repository's `top_level_entries` is sorted by
`path`, `ecosystems` is sorted by `name` (with each ecosystem's
`evidence` sorted too), and `dockerfiles` is sorted by `path` (with
each Dockerfile's `exposed_ports` sorted too) — none of these rely on
whatever order the provider's API happened to return results in
(GitLab's tree API in particular documents no guaranteed stable order).
The one deliberate exception is a Dockerfile's `stages`: that order is
the build sequence itself, not an artifact of API response order, so
reordering it would destroy real information rather than protect
against noise. This is what makes two inventory snapshots diffable: an
unrelated reordering in the provider's response never shows up as a
spurious change.

## Partial and failed collection

If collection fails (authentication, network, or API errors), `status`
is `"failed"` and `errors` contains one or more descriptions of what went
wrong. Error descriptions are deliberately generic (e.g. they never
include response bodies) so they cannot leak credentials or
provider-side implementation detail. `repositories` reflects whatever was
successfully gathered before the failure — it may be a non-empty partial
result rather than always being empty.

## Evolution

This schema deliberately only models what's been collected so far:
repository identity/metadata (increment 1), top-level repository
structure (increment 2), detected build/language ecosystems
(increment 3), and parsed Dockerfiles (increment 4). It is expected to
grow additive fields (e.g. Kubernetes manifests, dependency facts) in
later increments without requiring a schema version bump, as long as
existing fields keep their meaning. A breaking change (renaming or
removing a field, changing its type or semantics) will bump
`schema_version`. `dockerfiles` is itself an example of the pattern
continuing: increment 4 read `top_level_entries` as evidence rather
than re-fetching repository structure on its own, and later increments
are expected to keep reading `ecosystems`/`dockerfiles`/
`top_level_entries` the same way.
