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
      "top_level_entries": []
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
      "structure_error": "gitlab: API request failed with status 404"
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

### Top-level entry fields

| Field  | Type   | Description                                                      |
|--------|--------|-------------------------------------------------------------------|
| `name` | string | Entry's file or directory name.                                   |
| `path` | string | Entry's path (equal to `name` for a top-level entry).             |
| `type` | string | `"file"`, `"directory"`, or `"submodule"`. An unrecognized provider type is passed through verbatim rather than dropped. |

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
`provider_id`, and each repository's `top_level_entries` is sorted by
`path` — neither relies on whatever order the provider's API happened to
return results in (GitLab's tree API in particular documents no
guaranteed stable order). This is what makes two inventory snapshots
diffable: an unrelated reordering in the provider's response never shows
up as a spurious change.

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
repository identity/metadata (increment 1) and top-level repository
structure (increment 2). It is expected to grow additive fields (e.g.
language detection, CI configuration, dependency facts) in later
increments without requiring a schema version bump, as long as existing
fields keep their meaning. A breaking change (renaming or removing a
field, changing its type or semantics) will bump `schema_version`.
`top_level_entries` is itself an example of this: increment 3 (language/
build-system detection) is expected to read it as evidence rather than
re-fetching repository structure on its own.
