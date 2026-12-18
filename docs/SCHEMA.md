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
      "dockerfiles": [],
      "kubernetes_manifests": [],
      "kustomize_overlays": []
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
      "dockerfile_analysis_error": "gitlab: API request failed with status 404",
      "kubernetes_manifests": [],
      "kubernetes_analysis_error": "gitlab: API request failed with status 404",
      "kustomize_overlays": [],
      "kustomize_analysis_error": "gitlab: API request failed with status 404"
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
      "dockerfiles": [],
      "kubernetes_manifests": [],
      "kustomize_overlays": []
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
| `kubernetes_manifests` | array  | Parsed Kubernetes/OpenShift manifests found under a top-level `kubernetes/`, `k8s/`, or `openshift/` directory. Always present (an empty array when none were found). |
| `kubernetes_analysis_error` | string | Present only if a manifest directory was found but a file inside it couldn't be listed, fetched, or read. Omitted on success, including when there's genuinely no such directory. |
| `kustomize_overlays`  | array   | Rendered Kustomize overlays found under the same `kubernetes/`/`k8s/`/`openshift/` directories as `kubernetes_manifests`. Always present (an empty array when no kustomization file was found). |
| `kustomize_analysis_error` | string | Present only if a kustomization file was found but it, or any file its graph transitively references, couldn't be resolved or rendered - see "Kustomize overlay rendering" below for exactly what that covers. Omitted on success, including when there's genuinely no kustomization file. |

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

`stages` are recorded in file order with no classification of which
stage is build-time-only versus the one that actually ships as the
runtime image — a multi-stage build's compiler/build-tool base images
are reported identically to its final stage's base image. Consumers
that care about runtime dependencies specifically (as opposed to the
full build), should not assume the last stage is always the runtime
one without checking the Dockerfile themselves (e.g. a `docker build
--target` invocation elsewhere in CI could ship an earlier stage).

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

### Kubernetes manifest fields

| Field       | Type   | Description                                                              |
|-------------|--------|----------------------------------------------------------------------------|
| `path`      | string | Path of the YAML file this manifest was parsed from.                     |
| `resources` | array  | One entry per YAML document in the file that looked like a Kubernetes/OpenShift resource, **in the file's own document order** — like Dockerfile `stages`, this order is not sorted, since it reflects the file's own structure rather than an API response order. |

### Kubernetes resource fields

| Field         | Type     | Description                                                              |
|---------------|----------|---------------------------------------------------------------------------|
| `api_version` | string   | The document's `apiVersion`, exactly as written (e.g. `"apps/v1"`, `"route.openshift.io/v1"`). |
| `kind`        | string   | The document's `kind`, exactly as written (e.g. `"Deployment"`, `"Route"`). |
| `name`        | string   | The resource's `metadata.name`.                                          |
| `namespace`   | string   | The resource's `metadata.namespace`, if set. Omitted when absent.        |
| `images`      | string[] | Every `image` field found under any `containers`/`initContainers`/`ephemeralContainers` list anywhere in the document's `spec` (recursively, not a fixed per-`kind` path), deduplicated against itself only in that it's taken as written, sorted. Empty for a resource kind that has no pod spec (e.g. a `Service`). |

### Kubernetes manifest analysis

Manifest discovery looks at top-level directories named `kubernetes`,
`k8s`, or `openshift` — all three are treated as equivalent evidence of
the same thing, since OpenShift manifests are ordinary
Kubernetes-shaped YAML — and then descends into every one of those
directories' own subdirectories via the same adaptive, bounded walk
ecosystem/Dockerfile detection use (see "Ecosystem detection"), bounded
the same way. The difference from those two detectors: this walk never
stops at the first subdirectory with evidence. Real repositories keep a
directory's own manifest (e.g. `kubernetes/service.yaml`) alongside
`base/`/`overrides/` children that each hold more manifests - a real
Kustomize-style layout - so finding evidence at one level must not stop
the search from also finding evidence at another. Every subdirectory
within the bound is visited and contributes its own `.yaml`/`.yml`
candidates, however many levels deep that takes - the walk also stops
once it has accumulated too many total candidates across every
directory it has visited, the same "unknown, not confirmed absent"
outcome as hitting the directory-visit bound. Like every other
fallback search, this descent skips `vendor`/`node_modules`
directories too; that exclusion's original purpose (avoiding a
false-positive ecosystem from a vendored dependency's own manifest)
doesn't obviously apply to Kubernetes manifests, but it's reused as-is
since no real-world evidence has shown manifests living under a
`vendor/`-named directory - revisit if that changes.

Resources found at different paths are never correlated by identity:
a `kubernetes/base/deployment.yaml` and a
`kubernetes/overrides/production/deployment.yaml` that patches the
same logical `Deployment` are reported as two independent entries in
two different manifests' `resources`, matched only in that they
happen to share a `kind`/`name`/`namespace` - nothing in this schema
links them as "the same component, patched." (`namespace` matters
here same as it does for real resource identity: two `Deployment`s
both named `api`, one in `staging` and one in `production`, are
different logical components, not the same one patched.) Consumers
must not treat the number of resource entries sharing a
`kind`/`name`/`namespace` across paths as the number of distinct
logical components without correlating identity themselves.

Every `.yaml`/`.yml` file found this way is a candidate. Each candidate
is parsed as a (possibly multi-document) YAML
stream; a document is only treated as a Kubernetes/OpenShift resource
if it has both `apiVersion` and `kind` set — a document missing either
(e.g. a Helm chart's `values.yaml`, or an unresolved Helm template that
isn't valid YAML at all) is silently skipped, not reported as an error,
since it simply isn't manifest evidence. Helm and Kustomize templates
are not rendered or resolved; only literal, already-concrete YAML is
read. This means a value that is itself a placeholder meant to be
replaced by a later deploy step - e.g. a production overlay's
`image: myapp:dev`, left over from a template default or not yet
patched - is valid YAML and reads as a normal, confirmed value; it is
indistinguishable here from an intentional one. This is a different
gap from the unrendered-template case above (that's invalid YAML,
silently skipped) - here the YAML is valid, so there is nothing for
parsing to detect.

Resources and images recorded here describe what is *configured* for
deployment, never what is actually deployed or running. A manifest's
existence in a `production`-named overlay is evidence of intended
configuration, not confirmation that it is live on a cluster;
confirming that would require querying the target runtime itself,
which is out of scope for this schema.

A `kind: List` document (the `kubectl get -o yaml` bulk-export
convention, wrapping several resources under `items:`) is likewise not
unwrapped — it is recorded as a single resource named `"List"` with no
images, not as its embedded items. This is a deliberate scope
limitation (no real-world evidence of this convention has been seen
yet), not a bug.

Image extraction walks the document's `spec` generically rather than
hardcoding a path per `kind`: any `containers`, `initContainers`, or
`ephemeralContainers` list found anywhere in the structure contributes
its items' `image` fields. This means a `Deployment`'s
`spec.template.spec.containers`, a `CronJob`'s deeply nested
`spec.jobTemplate.spec.template.spec.containers`, and any other
pod-spec-shaped nesting are all found the same way, without a
per-`kind` special case — including `kind`s this detector has never
been told about.

The same facts/unknowns/failures distinction applies here as elsewhere:
if a matching directory exists but listing it or fetching one of its
files fails, that's reported as `kubernetes_analysis_error` (unknown),
not treated as "no manifests." If multiple candidate files exist and
only some fail to fetch, the ones that succeeded are still reported
without an error — partial evidence is still evidence. Analysis is
skipped entirely (not attempted) when the root structure fetch itself
already failed, reusing that same error rather than attempting a
pointless fetch with no reliable file list to search. An authentication
failure stops analysis immediately and is treated as systemic, exactly
like the other detectors' own short-circuit.

### Kustomize overlay fields

| Field       | Type   | Description                                                              |
|-------------|--------|----------------------------------------------------------------------------|
| `path`      | string | Path of the kustomization file (`kustomization.yaml`, `kustomization.yml`, or `Kustomization`) this overlay was rendered from. |
| `resources` | array  | One entry per resource in the kustomization's final, rendered output, **in the rendered document's own order** - the same "meaningful order, not sorted" treatment as a Dockerfile's `stages` or a Kubernetes manifest's `resources`. |

### Kustomize resource fields

Every field a [Kubernetes resource](#kubernetes-resource-fields) has
(`api_version`/`kind`/`name`/`namespace`/`images`), plus:

| Field          | Type     | Description                                                              |
|----------------|----------|---------------------------------------------------------------------------|
| `source_paths` | string[] | Every manifest/patch file (never the kustomization file itself) that contributed to this resource's final content, sorted. Never empty - see "Kustomize overlay rendering" below for what this does and doesn't guarantee. |

Unlike a plain `kubernetes_manifests` entry (literal, unpatched YAML),
a Kustomize resource's field values - `images` in particular - are the
*post-patch* values: if an overlay's `patchesStrategicMerge` changes a
base manifest's image tag, `images` reflects the overlay's value, not
the base's.

### Kustomize overlay rendering

Kustomize overlay rendering uses the same directory convention and
descent as Kubernetes manifest analysis: every `kubernetes`/`k8s`/
`openshift` directory, and all of its subdirectories within the same
bound, is searched for a kustomization file (see "Kubernetes manifest
analysis" above). Each kustomization file found - a base *and* any
overlay that references it, independently - is rendered on its own via
[`sigs.k8s.io/kustomize/api`](https://pkg.go.dev/sigs.k8s.io/kustomize/api),
resolving its `resources`/`patchesStrategicMerge`/`patches` fields
(including nested bases, transitively) rather than hand-rolling patch
merge semantics.

**This does not merge a base and the overlays that patch it into one
cross-overlay fact.** A `kubernetes/base/kustomization.yaml` and a
`kubernetes/overlays/production/kustomization.yaml` that references it
both appear as their own independent `kustomize_overlays` entries - the
base's entry shows its own unpatched values, the overlay's entry shows
the patched ones. A consumer comparing the two (matching
`kind`/`name`/`namespace`) can see exactly what an overlay changed;
unifying that into one merged fact is a later increment's concern.

**Fail-closed contract:** unlike every other detector in this schema,
a Kustomize render never produces a partial result. If any file the
kustomization's graph references can't be fetched, if the YAML itself
is invalid, or if any reference looks like it points outside the
repository (an absolute path, a URL, or a remote-repository form like
`github.com/org/repo//path?ref=branch`), the *entire* candidate is
dropped and `kustomize_analysis_error` is set - never a resource
rendered from an incomplete patch set. This is a deliberate asymmetry
with `kubernetes_manifests`' own partial-failure handling (where
candidates that succeed are still reported even if others fail): an
under-patched resource that looks fully resolved is a worse fact than
no rendered fact at all, since nothing distinguishes it from a
correctly-resolved one. One candidate's failure is still recorded
without aborting other candidates in the same repository - a partial
*list* of overlays is fine, a partial *single* overlay never is.

A remote-looking reference is refused outright, not merely skipped:
confirmed against the vendored library's own source, kustomize's
loader will actually clone a real git repository to a real temp
directory on disk for a reference like this, regardless of what
filesystem is otherwise used to render the rest of the kustomization -
Stack Atlas never lets a reference like that reach the renderer at
all, since this project's resource and credential handling never
performs I/O a collected repository's own content didn't explicitly
authorize.

`source_paths`' patch-file attribution has a known precision limit:
kustomize's own provenance tracking records which kustomization file
*configured* a patch, not which specific patch file was responsible,
so `source_paths` attributes every patch file the configuring
kustomization declares. For the common case of one patch per
kustomization this is exact; a kustomization declaring multiple
patches targeting different resources will over-attribute (list a
patch file that didn't actually touch a given resource). Documented as
a known limitation rather than hand-rolling per-patch tracking
ourselves, which would partly defeat the point of using the real
library for merge semantics.

Not supported in this slice, deliberately deferred: Helm chart
rendering, Kustomize generators (`configMapGenerator`,
`secretGenerator`) and other transformers (`images`, `replicas`,
`namePrefix`, …), and ArgoCD `Application` manifests - see
`docs/ROADMAP.md`'s increment 6.

Like every other detector here, resources and images recorded this way
describe what is *configured* for deployment, never what is actually
deployed or running - the same caveat "Kubernetes manifest analysis"
states above.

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
`evidence` sorted too), `dockerfiles` is sorted by `path` (with
each Dockerfile's `exposed_ports` sorted too), `kubernetes_manifests`
is sorted by `path` (with each manifest's `resources[].images` sorted
too), and `kustomize_overlays` is sorted by `path` (with each rendered
resource's `images` and `source_paths` sorted too) — none of these
rely on whatever order the provider's API happened to return results
in (GitLab's tree API in particular documents no guaranteed stable
order). The deliberate exceptions are a Dockerfile's `stages`, a
Kubernetes manifest's `resources`, and a Kustomize overlay's
`resources`: all three orders are the file's own meaningful sequence
(a build order, a document order, a rendered-output order), not an
artifact of API response order, so reordering any of them would
destroy real information rather than protect against noise. This is
what makes two inventory snapshots diffable: an unrelated reordering
in the provider's response never shows up as a spurious change.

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
(increment 3), parsed Dockerfiles (increment 4), parsed
Kubernetes/OpenShift manifests (increment 5), and rendered Kustomize
overlays (increment 6, first slice). It is expected to grow additive
fields (e.g. dependency facts) in later increments without requiring a
schema version bump, as long as existing fields keep their meaning. A
breaking change (renaming or removing a field, changing its type or
semantics) will bump `schema_version`. `dockerfiles`,
`kubernetes_manifests`, and `kustomize_overlays` are themselves
examples of the pattern continuing: all three read `top_level_entries`
(and, for `kustomize_overlays`, `kubernetes_manifests`' same directory
convention) as evidence rather than re-fetching repository structure
on their own, and later increments are expected to keep reading
`ecosystems`/`dockerfiles`/`kubernetes_manifests`/`kustomize_overlays`/
`top_level_entries` the same way.
