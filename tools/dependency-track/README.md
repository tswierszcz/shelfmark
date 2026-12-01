# Reference contract: Dependency-Track 5.2.2

This disposable environment verifies Shelfmark against the stable DT release selected on 2026-11-30. It uses PostgreSQL 18 and the official `ghcr.io/dependencytrack/apiserver:5.2.2` image. It never uses organizational data. The internal Docker network blocks container egress; there is no public API binding or frontend. The probe resolves the dedicated API container's IP and connects from the Docker host. Run on a local Docker Engine host with container IP routing.

```sh
docker compose -f tools/dependency-track/compose.yaml up -d
python3 tools/dependency-track/probe.py
cd backend
SHELFMARK_DT_LIVE_MANIFEST=/tmp/shelfmark-dt-5.2.2/live.json go test ./internal/catalog -run 'TestDependencyTrack(522Exports|Live)$' -count=1 -v
```

The probe creates synthetic CycloneDX 1.5 inputs, uploads them, waits for processing, exports inventory version 1.5 and captures the actual results in `backend/internal/catalog/testdata/dependency-track/5.2.2/`. It verifies two-item pagination with `X-Total-Count`, project metadata, and a dedicated API key with only `VIEW_PORTFOLIO`. A write using that key must return 403. The login account and password are disposable and specific to this environment. The generated API key stays in the mode-0600 runtime manifest under `/tmp`; do not commit that file. Repeated probes create another isolated set of projects within this disposable database and replace the captured samples.

The Go live test uses Shelfmark's actual HTTP adapter against DT, then imports each retrieved inventory into a temporary PostgreSQL 16 container. It verifies separate UUID/version identities, repeat import without duplicate libraries, report contents, refusal of unconfirmed empty inventories and preservation after a recorded failure. Failure preservation here tests the store; upstream outage behavior is covered by the existing mock E2E. Ordinary CI runs `TestDependencyTrack522Exports` against the captured exports and skips the live test unless the manifest variable is explicitly set. No live DT is required for normal CI.

| Sample | DT components | Shelfmark Maven libraries | Skipped | Direct | Transitive | Unknown |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| full-graph | 3 | 3 | 0 | 2 | 1 | 0 |
| no-graph | 3 | 3 | 0 | 0 | 0 | 3 |
| incomplete-graph | 3 | 3 | 0 | 2 | 1 | 0 |
| mixed | 4 | 3 | 1 | 2 | 1 | 0 |
| empty | 0 | 0 | 0 | 0 | 0 | 0 |

DT rewrites component references to its own UUIDs and supplies dependency entries for all components. In the incomplete input the leaf entry is absent; DT emits an explicit leaf and Shelfmark consequently recognizes a complete graph. An input without graph edges remains unreachable from the exported root and all three roles stay unknown. These are observations for this exact release and these fixtures, not a guarantee of reconstructing missing edges in arbitrary inventories. The empty sample is parsed but cannot replace a report without manual digest confirmation.

Stop and remove this disposable environment after testing:

```sh
docker compose -f tools/dependency-track/compose.yaml down -v
```

The database has no persistent named volume. Removing these containers removes only the synthetic contract data. This environment verifies the reference release; an organization's network, TLS/CA, access-control configuration and existing database migration remain deployment-specific checks.

Sources: [5.2.2 release](https://github.com/DependencyTrack/dependency-track/releases/tag/5.2.2), [versioned BOM endpoint](https://github.com/DependencyTrack/dependency-track/blob/5.2.2/apiserver/src/main/java/org/dependencytrack/resources/v1/BomResource.java), [versioned project endpoint](https://github.com/DependencyTrack/dependency-track/blob/5.2.2/apiserver/src/main/java/org/dependencytrack/resources/v1/ProjectResource.java). `openapi-operations.json` is an excerpt of the GET operations from this running server's `/api/openapi.json`, not a standalone full schema; referenced schemas remain in the server's full specification.

## Full worker/API technical pilot

```sh
python3 tools/dependency-track/pilot.py
```

This optional pilot creates a separate compose project named `shelfmark-dt-pilot`, adds a disposable Shelfmark Postgres 16, builds the backend into `/tmp`, seeds local admin/architect/viewer accounts, and exercises the running application's public API and actual synchronization worker. It needs Docker Engine container-IP routing, Go and Python 3. It does not load the repository's `.env` or use organizational accounts. The DT image remains pinned to 5.2.2. API requests use temporary sessions; source mutations use only the disposable DT administrator and Shelfmark reads use a VIEW_PORTFOLIO key.

Scenarios cover manual import and unknown/skipped counts, an updated BOM and source metadata, retained local classification and strategic selection, a stopped DT container with retained viewer report, Shelfmark startup while DT is unavailable, successful retry, expired-lease recovery after restart, one real one-minute scheduled import, refusal of a scheduled empty export, explicit manual empty confirmation, disabled synchronization and unique library counts. The expired lease is inserted into the disposable database to represent a killed process. After the wall-clock schedule check, only the next deadline is advanced in that database to avoid another full-minute wait before checking the empty export. Runtime worker/claim/finalize code is used in both cases. The script waits up to 150 seconds for terminal run status to cover the production two-minute execution budget; a stopped container may cause connection timeouts rather than immediate refusal.

Inputs, logs, the local API-key manifest and `results.json` stay under `/tmp/shelfmark-dt-pilot/`; captured repository fixtures are unchanged. The script always stops the backend and removes its own containers/network in `finally`. The initial import measures synchronization only (enqueue to observed terminal status, with 0.5-second polling), excluding DT upload, image startup and compilation. These small synthetic samples are correctness checks, not production capacity measurements. They cannot establish the business usefulness of consolidation recommendations.

## Joint signed-catalog / DT pilot

```sh
python3 tools/dependency-track/catalog_pilot.py
```

This optional stage-D technical pilot reuses the DT 5.2.2 worker/API setup above and starts the real `catalogctl` and Catalog Server binaries. Each run uses a unique compose project and private temporary directory (`/tmp/shelfmark-catalog-dt-pilot-*`). The catalog and organization have separate databases in the disposable Postgres 16 container; the DT database remains in its own Postgres 18 container. No production settings, repository `.env`, or organization data are used. Requirements are the same as the worker pilot. All subprocesses and the run's containers/network are stopped in `finally`; temporary artifacts remain for inspection.

Three synthetic package classifications are explicitly reviewed and signed for the test, including one package absent from the project's inventory. These labels test propagation and do not claim correct real-world classification of Commons Lang or Guava. The scenario imports three Maven libraries from actual DT, stages without changing the report, and then activates a release to classify two libraries. It verifies that activation and local correction do not add DT sync runs and that cache-only packages do not add inventory libraries. A local correction and strategic selection survive public withdrawals. After explicit rollback and central outage, the organization restarts, accepts another BOM from DT, and classifies a new Guava version from the retained cache; an internal synthetic package stays unclassified.

A local recording proxy observes actual organization requests to the real catalog. Assertions allow only fixed GET paths for the reviewed channel, named releases, manifest and two files, with no request body or query string. Non-authorization header names and values must match static protocol values; authorization values are never retained in the trace. The final DT import must generate zero central requests. `results.json` records those sanitized request envelopes, coverage counts and observed activation/import durations; logs are checked for the temporary DT key, catalog token and account password. The organization runs in `organization` mode without an OpenRouter key. This trace measures traffic to the configured catalog, not arbitrary host-wide network egress or a financial cost benchmark.

The saved result is a technical correctness check with synthetic labels and small BOMs. It does not close the organization portfolio review, migration of an existing production database, IdP acceptance, or production activation. See `context/changes/federated-classification-catalog/plan.md` for the remaining stage-D acceptance criteria.

## Simulated organization portfolio

```sh
python3 tools/dependency-track/organization_pilot.py
```

`organization.json` defines an invented commerce organization with four teams and six services. All Maven names, capabilities and decisions are fictional. Teams are scenario metadata carried in project names, not product tenancy or permission boundaries. The script reuses the real DT 5.2.2, signed catalog and disposable Shelfmark setup, with its own unique compose project and temporary directory. It does not read `.env`. Run with the same Docker/Go/Python and container-IP routing requirements as the other pilots.

The portfolio contains two HTTP clients, two JSON libraries, complementary logging facade/provider packages and an unknown internal ledger SDK. One project has no dependency graph; another contains a transitive HTTP client. A broad JSON classification deliberately creates a review item that an architect corrects to a distinct streaming capability. The simulation verifies that the standard HTTP decision generates three project actions, unknown graph entries do not generate retirement flags, local taxonomy refinement removes the misleading JSON hotspot, and a later signed public release preserves that local decision.

Three subsequent DT BOM updates represent **completed hypothetical code migrations**, replacing the legacy HTTP client with the chosen standard. The script verifies that the direct HTTP hotspot and project candidates disappear while historical library inventory remains. These BOM edits do not prove source compatibility, actual migration effort or financial savings. The catalog is stopped during those updates; the organization restarts with the same final reports. Viewer read access and rejection of viewer policy changes are also checked.

`/tmp/shelfmark-organization-pilot-*/` contains generated BOMs, local credentials, logs, full `snapshots.json` and compact `results.json` with stage-by-stage dashboard and project metrics. Do not commit credentials or runtime manifests. The script stops processes and removes its own containers/network in `finally`. The committed fixture is sufficient to recreate the scenario; a saved result and interpretation live under `context/changes/federated-classification-catalog/`. This simulated review complements the technical pilots; a real organization's classification accuracy, architecture decisions and adoption remain unmeasured.
