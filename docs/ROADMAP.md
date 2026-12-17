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
   with generic recursion, increment 3 below takes on a bounded,
   targeted lookup of its own.

## Hypothesized next increments

3. **Build systems, languages and frameworks detection.** Identify
   language/build-tool signals (e.g. `go.mod`, `package.json`,
   `pom.xml`) from the structure discovered in (2). Includes its own
   bounded, targeted descent into subdirectories that look like
   component roots when root-level evidence is absent — scoped to what
   detection actually needs, rather than first building a generic
   "deep structure discovery" increment on top of (2). Confirmed real
   case: at least two directory levels deep, not just one — the
   lookup depth needs to actually cover that, not just nominally
   gesture at "deeper than root."
4. **Dockerfile analysis.** Parse Dockerfiles for base images, exposed
   ports, and build stages.
5. **Kubernetes manifest analysis.** Discover and parse plain Kubernetes
   YAML manifests, plus OpenShift-specific resources (e.g. Routes,
   Templates under `openshift/`) — real inventory data showed these
   alongside plain Kubernetes manifests on the same instance.
6. **Helm, Kustomize, and ArgoCD support.** Extend (5) to templated/
   overlay deployment configuration (Helm, Kustomize), plus parsing
   ArgoCD `Application` manifests (`argocd/`) as GitOps orchestration
   objects in their own right — each one references a Helm chart or
   Kustomize overlay rather than being one itself, so it needs its own
   handling, not just lumping it in as another overlay format. Both
   observed directly in real repositories, not hypothesized.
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
