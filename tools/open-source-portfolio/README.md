# Public Maven portfolio study

This study uses actual source-derived dependency inventories from three released Apache Commons library projects. It complements the fictional organization simulation. It measures the import/classification flow and manually reviews capability overlap; it does not assert that upstream projects should remove dependencies.

## Inputs and provenance

`projects.json` pins upstream tags to full commit IDs. `manifest.json` records source archive and original BOM SHA-256 digests, component counts, generator and scopes. `boms/` contains the unmodified generated CycloneDX JSON files, including dependency graphs, component scopes, licenses and original metadata. Files are renamed for stable fixture paths; their bytes are preserved. No dependencies are injected or changed to manufacture redundancy.

| Project | Release | Module | Components |
| --- | --- | --- | ---: |
| Apache Commons Configuration | 2.15.1 | root | 22 |
| Apache Commons VFS | 2.10.0 | commons-vfs2 | 15 |
| Apache Commons DBCP | 2.14.0 | root | 3 |

Generate from the exact source commits:

```sh
python3 tools/open-source-portfolio/collect.py
```

Requirements: Maven, Java, Python 3.12+ (`tarfile` data extraction filter), and access to GitHub source archives/Maven Central. Tested with Maven 3.9.16, OpenJDK 25.0.5 and Python 3.14. The collector invokes only CycloneDX Maven plugin **2.9.1:makeBom**, without compiling or testing upstream application code. It uses a minimal settings file and `/tmp/shelfmark-open-source-m2` for downloaded dependencies, and writes source archives/logs into a private temporary directory. It does not read repository `.env` or use private Maven settings. Maven dependencies and profiles remain those of the pinned upstream POMs under the recorded Java environment.

Scope is compile/runtime, with test/provided/system excluded; generated metadata confirms `maven.scopes=compile,runtime`. Maven-declared optional dependencies remain in the BOM and retain `scope=optional`. This is a declared library dependency inventory, not evidence that every optional feature is deployed. Recollection replaces `boms/` and `manifest.json`; review fixture changes before committing. Two collections in the tested environment produced identical source archive digests and BOM bytes. This observation does not guarantee byte equality with a different Maven/JDK environment or changed remote artifacts.

## Reviewed research catalog

`classifications.json` contains 34 package assignments and 28 principal capabilities, with upstream documentation links, review date and boundary notes. These are source-reviewed assignments for this isolated study, not held-out predictions of an automatic classifier. They do not enumerate every API of a package. Jackson streaming/annotations/databinding, logging API/engine/bridge, and HTTP client/transport/extensions are distinguished.

The runner provisions a **new disposable catalog database**, imports these entries and explicitly reviews them under the research reviewer/purpose before signing a local release. Categories use `public:study-*` identities and `Study /` names. It does not import, approve or modify `tools/catalog-server/seed.proposals.json`, an existing catalog, or a production release. The common catalog pilot accepts reviewer metadata so that this research is not incorrectly attributed to the synthetic-fixture reviewer.

## Actual services and evaluation

```sh
python3 tools/open-source-portfolio/run.py
```

Requirements additionally include Go and Docker Engine with host routing to container IPs, as in the DT pilots. The runner verifies fixture digests and exact observed/reviewed package sets, then uses the actual DT 5.2.2, Organization Server and Catalog Server binaries with disposable databases. Its shared bootstrap also creates the existing DT contract fixtures, which are not selected into the study portfolio. Only the three real BOMs supply study membership. Credentials, sessions, keys and runtime manifests remain in a private `/tmp/shelfmark-public-source-study-*` directory. Processes and the run's containers/network are removed in `finally`.

Scenarios verify real import, staging without report changes, signed activation, full prepared-set coverage, repeat-import stability, and restart/reimport with the catalog offline. A **counterfactual HTTP standard** produces flags for manual interpretation. A proposed SLF4J standard is excluded because it has no direct occurrence in the observed portfolio. Policy flags are not accepted migrations. `results.json` records actual roles, original optional/required scopes, package/version diagnostics, per-project coverage and flags. The `source_scope` field in this result is joined from the original BOM by the study tool; it is **not a new Shelfmark API field**. The production importer/report does not yet retain that context.

The study's source-level interpretation is in `review.json`; its readable report and saved measurements are in `context/changes/open-source-portfolio/`. Coverage on the same packages used to prepare a catalog is not an estimate of out-of-sample precision. Related library projects are not a representative enterprise workload. Zero accepted migrations is a valid result; no source compatibility checks, downstream application migrations or financial savings are claimed.

## Package and version regression

```sh
python3 tools/open-source-portfolio/run.py --verify-package-signals --browser
```

This follow-up checks the dashboard after the package-identity correction: one HTTP hotspot containing three different packages, and three separate version-drift groups (Commons Logging, IO and Lang). The browser option builds the production SPA, checks the architect's version-to-project links and report navigation, checks that the admin has no inaccessible report links, and saves `dashboard.png` in the run's private artifacts directory. It uses `web/playwright.portfolio.config.ts` against the real services; ordinary Playwright runs skip the scenario without its provisioning environment. The original study measurements remain historical; the follow-up result is recorded in `context/changes/package-redundancy-version-drift/`.
