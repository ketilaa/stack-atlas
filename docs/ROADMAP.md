# Roadmap

Stack Atlas is developed as a sequence of small, independently useful
increments. Each increment should produce behavior that is testable and
valuable on its own, not a partial feature that only matters once later
increments land.

This is a working hypothesis, not a committed backlog — ordering may
change as earlier increments reveal better next steps.

## Done

1. **GitLab repository discovery.** Connect to a self-hosted or
   GitLab.com instance, enumerate accessible repositories, and emit a
   versioned JSON inventory with basic metadata. See the README and
   `docs/SCHEMA.md`.
2. **Repository file and structure discovery.** Enumerate each
   repository's top-level structure (file/directory/submodule names,
   not recursive, no content read) without a full clone, so later
   detection increments have real evidence to build on rather than
   guesses. A repository's own structure-fetch failure is recorded on
   that repository only (`structure_error`) and never fails the whole
   run; an empty repository (no commits) is reported as a fact
   (`top_level_entries: []`), not an error. See `docs/SCHEMA.md`.

   Known, deliberately deferred gap: some real repositories keep
   classification-relevant files in subfolders rather than at the
   root. This increment doesn't look there.

   **Update:** a first real-world inventory run (64 repositories)
   confirmed this gap actually matters — several repositories exposed
   no build-system evidence at the root, only directories that may
   hold it. Rather than retroactively widening this increment's scope
   with generic recursion, increment 3 took on a bounded, targeted
   lookup of its own instead.
3. **Build systems, languages and frameworks detection.** Detects
   ecosystems (Go, JVM, JavaScript, TypeScript, Python, PHP, .NET) via
   marker filenames in the structure from (2), as a pure, I/O-free
   function (`internal/detect`) over already-fetched data. When root
   evidence is absent, `internal/discovery` falls back to an adaptive,
   bounded breadth-first search into subdirectories that stops the
   moment it finds evidence (not a fixed depth number, and not a
   generic recursive structure-discovery increment under another name)
   — confirmed by a real case at least two directory levels deep. A
   search that can't be completed (a fetch fails) is reported as
   unknown (`ecosystem_detection_error`), distinct from a search that
   completes and genuinely finds nothing. See `docs/SCHEMA.md`'s
   "Ecosystem detection" section.

   Known, deliberately deferred: detection is filename-presence only,
   not content parsing (no distinguishing Java from Kotlin via a
   Maven/Gradle marker alone - reported as `"jvm"`), and the adaptive
   search stops at first evidence, so a monorepo with multiple
   components at different depths may not have all of them detected -
   that's increment 11's concern (sub-repository granularity), not
   this one's.
4. **Dockerfile analysis.** Parses Dockerfiles for build stages (base
   images, `AS` names, in file order since the build sequence is
   itself meaningful) and exposed ports (deduplicated, sorted), as a
   pure line-based scan in `internal/detect`. Uses the same root-first,
   adaptive-bounded-fallback-search pattern as (3) — extracted into a
   shared `walkSubdirectories` helper once Dockerfile discovery became
   a second real caller needing it, per a direct instruction mid-
   implementation ("I know docker-files are present in subfolders. You
   might as well descend now") rather than waiting for a separate
   future increment the way (3)'s fallback was added after (2) shipped
   root-only. See `docs/SCHEMA.md`'s "Dockerfile analysis" section.

   Known, deliberately deferred: parsing is line-based, not a full
   Dockerfile parser (no multi-line/backslash-continued instructions,
   no build-arg substitution). The fallback search is independent per
   detector, not shared between ecosystem detection and Dockerfile
   discovery - a repository with neither kind of evidence at its root
   gets walked twice. Accepted as the cost of keeping the two
   decoupled; worth merging into one combined walk only if a third
   detector needing the same pattern shows up and makes the redundancy
   actually expensive.

   **Update:** a third detector needing the same pattern (Kubernetes
   manifest discovery, increment 5) has since shown up. Still not
   merged - the two search styles (stop at first match vs. collect
   everything, added for increment 5's own reasons) would need
   reconciling into one combined walk, and the redundancy hasn't been
   shown to be expensive enough in practice (e.g. via API rate
   limiting) to justify that redesign's own risk yet. See README's
   "Current limitations".

   **Update:** feedback from reviewing real inventory output flagged
   that `stages` doesn't distinguish build-time-only stages from the
   one that actually ships as the runtime image - a multi-stage
   build's compiler/build-tool dependencies are reported the same way
   as its final base image. Noted as a known, deliberately deferred
   gap (see README's "Current limitations" and `docs/SCHEMA.md`'s
   "Dockerfile analysis") rather than fixed now, since which stage
   "ships" isn't always the last one (e.g. a `docker build --target`
   elsewhere in CI) and inferring that correctly is a bigger change
   than this feedback pass justifies on its own.
5. **Kubernetes manifest analysis.** Discovers and parses plain
   Kubernetes YAML manifests, plus OpenShift-specific resources (e.g.
   Routes), found under a top-level `kubernetes/`, `k8s/`, or
   `openshift/` directory — real inventory data showed these alongside
   plain Kubernetes manifests on the same instance. Extracts each
   resource's `apiVersion`/`kind`/`name`/`namespace`, plus every
   container image referenced anywhere in its pod spec, via a generic
   recursive walk (`containers`/`initContainers` anywhere in `spec`)
   rather than a path hardcoded per `kind` — this is what lets an
   OpenShift `Route` or a `CronJob`'s deeply nested pod spec be handled
   without a special case for either. See `docs/SCHEMA.md`'s
   "Kubernetes manifest analysis" section.

   **Update:** a real-world inventory run confirmed manifests do nest
   below a `kubernetes/`/`k8s/`/`openshift/` directory in practice (a
   Kustomize-style layout: a directory's own `service.yaml` alongside
   `base/`/`overrides/` children each holding more manifests), the
   same kind of evidence that justified (3)/(4)'s own bounded fallback
   search. Extended discovery to descend into those directories'
   subdirectories via the same bounded walk - but, unlike (3)/(4),
   never stopping at the first subdirectory with evidence, since here
   evidence legitimately exists at more than one level at once rather
   than any one piece being sufficient on its own.

   Known, deliberately deferred: Helm charts and Kustomize overlays are
   not rendered or resolved — a template file that isn't valid
   standalone YAML is silently skipped, not reported as an error;
   that's (6)'s concern. A `kind: List` document (the `kubectl get -o
   yaml` bulk-export convention) is recorded as one resource named
   `"List"` with no images rather than its embedded `items` being
   unwrapped — no real-world evidence of that convention has been seen
   yet.

   **Update:** feedback from reviewing real inventory output
   identified two further gaps, both documented (README's "Current
   limitations", `docs/SCHEMA.md`'s "Kubernetes manifest analysis")
   rather than fixed now:

   - Resources are never correlated by identity across paths — the
     same logical `Deployment` defined once in a `base/` directory and
     patched by a `production` overlay is reported as two independent
     resource entries with no link between them. Resolving this
     properly needs an actual overlay-merge concept, which is (6)'s
     concern (rendering Kustomize overlays), not a quick addition here.
   - Manifests are read as literal YAML, so a field that is itself a
     placeholder a later deploy step is meant to replace (e.g. a
     production overlay's `image: myapp:dev`) is valid YAML and reads
     as a normal, confirmed value — indistinguishable from an
     intentional one. Concretely observed: a production overlay
     referencing a development-tagged image.

   Both gaps are instances of a broader standing limitation worth
   stating plainly: this inventory describes what's in source control
   and what's configured for deployment, never what's actually
   deployed or running. Confirming the latter would mean querying the
   target runtime itself, which is out of scope for every increment on
   this roadmap, not just (5) — later increments that derive
   indicators from configuration (9, 10) inherit this same caveat.

   **Update:** (6)'s first slice (below) now renders Kustomize
   overlays, which resolves the valid-but-placeholder-value half of
   this gap for Kustomize-rendered overlays specifically (a
   `patchesStrategicMerge`/`patches` override is applied, so the final
   value is what's reported). The resource-identity-correlation half
   remains open — see (6)'s own deferred note.
6. **Kustomize overlay rendering (first slice).** Resolves a
   kustomization file's `resources`/`patchesStrategicMerge`/`patches`
   fields (including nested bases, transitively) into final, post-patch
   resources, via `sigs.k8s.io/kustomize/api` rather than hand-rolled
   merge logic — a deliberate, scoped dependency exception (see
   CLAUDE.md principle 6), confined to `internal/detect` by a dedicated
   `internal/archtest` rule (verified RED/GREEN while implementing: a
   temporary violating import was confirmed caught, then reverted).
   Each kustomization file found (a base *and* any overlay that
   references it, independently) is rendered on its own. Confirmed
   end-to-end against the concrete "production overlay references a
   dev-tagged image" finding from real-world feedback that prompted
   this increment — the patched value is now what's reported, with
   provenance (`source_paths`) tracing back to every contributing file.
   See `docs/SCHEMA.md`'s "Kustomize overlay rendering" section.

   Fails closed on any unresolvable reference — never a partial
   render — and refuses to resolve anything that looks like a remote
   (non-repository) reference. This isn't a theoretical precaution:
   confirmed against the vendored library's own source that
   kustomize's loader will actually clone a real git repository to a
   real temp directory on disk for a reference like that, regardless
   of what filesystem is otherwise used to render the rest of the
   kustomization — so the guard lives in `internal/discovery`, before
   any such reference is ever fetched or included, not left to the
   library's own sandboxing.

   Known, deliberately deferred: this does not merge a base and the
   overlays that patch it into one cross-overlay fact — each
   kustomization is rendered standalone, so (5)'s resource-identity gap
   is only partially addressed (a consumer can correlate by matching
   `kind`/`name`/`namespace` across entries themselves; the schema
   doesn't do it for them). Helm chart rendering, Kustomize generators
   (`configMapGenerator`/`secretGenerator`) and other transformers
   (`images`/`replicas`/`namePrefix`/…), and ArgoCD `Application`
   manifests are all still open — later slices of this same increment.
   `source_paths`' patch-file attribution is also an approximation,
   not exact: kustomize's own provenance tracking records which
   kustomization file *configured* a patch, not which specific patch
   file was responsible, so a kustomization declaring multiple patches
   targeting different resources can over-attribute.

## Hypothesized next increments

7. **CI/CD configuration analysis.** Parse `.gitlab-ci.yml` (and later
   other CI systems) for pipeline structure.
8. **Dependency extraction.** Extract declared dependencies from the
   build systems identified in (3) (e.g. parsing `go.mod`,
   `package.json`, `pom.xml` contents, not just detecting their
   presence). A related but distinct, weaker signal also worth
   capturing somewhere in this area: inferring a database technology
   from a directory name alone (e.g. `postgres/`, `mysql/`) is
   structure-based inference, not build-system dependency extraction —
   keep it heuristic and explicitly labeled as such, not folded into
   this increment's authoritative dependency list, consistent with the
   facts/unknowns/failures principle.
9. **Integration and relationship discovery.** Infer relationships
   between repositories/applications from evidence gathered so far.
10. **Security and maintainability indicators.** Derive indicators (e.g.
    staleness, missing CI, absence of tests) from existing facts —
    deliberately last among the "facts" increments, since it is most
    useful once there is a broad evidence base to draw on.

    Explicitly reconsidered after the same real-world inventory showed
    a usable staleness/archival signal is already mostly computable
    from increment 1 data alone (`last_activity_at` + `archived`) — the
    decision was to keep this increment where it is rather than pull
    it forward, on the reasoning that a derived indicator is more
    useful combined with the richer evidence increments 3–9 add than
    shipped early and thin.
11. **Cross-repository and application-level inventory.** Aggregate
    repository-level facts into an application/portfolio view. Real
    inventory data showed some repositories hosting multiple distinct
    components (separate backend/frontend/database/API directories) —
    this increment needs sub-repository granularity, not just one
    "application" per repository.
12. **Change detection and historical comparison.** Diff inventories
    over time.
13. **AI-assisted interpretation of collected facts.** Use collected,
    evidence-backed facts as grounded input to LLM-based analysis — the
    tool must remain useful without this step.
14. **Additional Git providers** (GitHub, Azure DevOps, GitLab.com
    nuances beyond what self-hosted already covers). Deferred
    deliberately: a second provider is what validates whether the
    provider/inventory separation established in increment 1 actually
    holds, so it's more useful once there are a few scanner increments
    to also prove out than if it were done immediately after increment 1.
15. **Live OpenShift/Kubernetes state correlation.** Query a target
    OpenShift/Kubernetes cluster's API directly — not just source
    control — for what's actually deployed and running, and link that
    back to the configuration already discovered in (5)/(6). This is
    the increment that would resolve the standing "configured vs.
    running" limitation flagged throughout (5)'s docs and README's
    "Current limitations" — identified as the highest-value gap by
    real-world feedback on the inventory's output.

    Deliberately placed after (6) completes, not next: (6)'s first
    slice renders overlay patches, but still doesn't merge a base and
    the overlays that patch it into one cross-overlay fact (see (6)'s
    own deferred note) — without that resource-identity correlation,
    there's no reliable way to know which configured resource a live
    one corresponds to. It's also a materially bigger step than any
    increment so far — a new credential type (cluster API access, not
    GitLab's `read_api`) with a much higher blast radius, since live
    cluster state can expose actual Secret values and running env vars
    in a way source control never does. Needs its own explicit security
    design (RBAC scoping, excluding Secret contents, credential
    handling matching the GitLab token's env-var-only/never-logged
    treatment) worked out before implementation starts, not just an
    extension of (5)/(6)'s pattern.

## Notes on ordering

The original hypothesis placed "additional Git providers" last; this
version keeps that but makes the reasoning explicit — provider breadth
and scanning depth are independent axes, and depth is more urgent for
validating the inventory schema's ability to hold richer facts (the
stated long-term goal) than breadth is. Re-evaluate this once increments
2–4 land and reveal whether the current provider/inventory boundary
actually survives contact with a second scanner, let alone a second
provider.

Each increment above is intentionally described at the level of "what
new capability does this unlock," not broken into implementation tasks —
those are defined when that increment is actually started.
