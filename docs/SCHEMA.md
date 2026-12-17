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
      "last_activity_at": "2026-05-28T14:12:03Z"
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

## Determinism

`collected_at` will differ between runs by design — it records when
collection happened, not a property of the source data. Given the same
repositories and metadata on the provider side, every other field,
including the order of `repositories`, is identical between runs.

## Partial and failed collection

If collection fails (authentication, network, or API errors), `status`
is `"failed"` and `errors` contains one or more descriptions of what went
wrong. Error descriptions are deliberately generic (e.g. they never
include response bodies) so they cannot leak credentials or
provider-side implementation detail. `repositories` reflects whatever was
successfully gathered before the failure — it may be a non-empty partial
result rather than always being empty.

## Evolution

This schema deliberately only models what increment 1 collects: repository
identity and basic metadata. It is expected to grow additive fields (e.g.
language detection, CI configuration, dependency facts) in later
increments without requiring a schema version bump, as long as existing
fields keep their meaning. A breaking change (renaming or removing a
field, changing its type or semantics) will bump `schema_version`.
