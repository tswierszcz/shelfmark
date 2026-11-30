# Independent public Catalog Server

This is stage B of `context/changes/federated-classification-catalog/plan.md`. Organization-local snapshot download, staging, preview, activation and rollback are stage C. The organization binary does not start this server, read its settings or publish its database. No production deployment is created by this change.

## Applications and databases

Build `backend/cmd/catalog-server` for distribution and `backend/cmd/catalogctl` for the operator control plane. Both require **CATALOG_DATABASE_URL**, pointing to a separate PostgreSQL database; there is no fallback to `DATABASE_URL`. The default HTTP listener is `:8082`, overridden by `CATALOG_ADDR`. Use `127.0.0.1:8082` for local work; use a TLS-terminating proxy for remote installations. HTTP health is `GET /healthz`.

Catalog migrations live in `backend/internal/catalogserver/migrations/`, with their own `catalog_server_schema_migrations` ledger; 0001 up/down is the initial pair for this separate application. Organization migration numbers and ledger are unchanged. Both runners take the same database-scoped session lock before checking application identity. Catalog initialization refuses a database containing organization migration metadata/project tables; organization initialization refuses a catalog ledger, including markers outside the public schema. Concurrent startup of both applications against an empty database permits only one to initialize it. Merely adding the binary does not change the existing Fly Docker image or deploy target.

The catalog database contains public taxonomy, proposals, immutable reviewed/withdrawn revisions, immutable releases, installation IDs and hashed download credentials. It has no organization users, libraries, SBOMs, projects or strategic marks. There is no HTTP endpoint to upload any of those data, administer another installation, review knowledge, issue tokens or publish a release. Only an operator with database access can run `catalogctl`.

## Operator workflow

Run these commands from `backend/`, with `CATALOG_DATABASE_URL` injected through the operator environment. Keep key/token files outside the checkout and out of shared logs. Example paths below are placeholders for a private operator directory.

```sh
go build -o /tmp/catalogctl ./cmd/catalogctl
go build -o /tmp/catalog-server ./cmd/catalog-server
/tmp/catalogctl keygen -private-file /private/catalog/signing.pem -public-file /private/catalog/public.pem
/tmp/catalogctl import -file ../tools/catalog-server/seed.proposals.json -by operator-name
/tmp/catalogctl proposals
```

Import accepts a bounded, strict JSON object with `categories` and `proposals`. The repository seed contains only three **proposals**, prepared from the upstream Commons Lang, Guava and SLF4J documentation, never an export of organization data. It is not automatically imported or approved. A proposal has a canonical version-independent Maven package key, the complete category-key set (possibly an intentional empty array) and public HTTPS evidence. Local taxonomy keys, unknown fields, duplicate references and missing evidence are rejected. In v1 an existing public taxonomy key's label cannot be silently renamed by importing another seed; that requires a later explicit taxonomy-revision workflow. New keys are permitted and change the taxonomy content digest.

Inspect the proposed complete set and evidence. Record a human review explicitly, using the `generation` returned by `proposals` and the actual review timestamp:

```sh
/tmp/catalogctl review -package maven:org.apache.commons:commons-lang3 -generation 1 -by reviewer-name -reason 'Reviewed scope against the upstream documentation' -at 2026-11-30T12:00:00Z
/tmp/catalogctl publish -release-id maven-2026-11-30-1 -key-id catalog-2026 -key-file /private/catalog/signing.pem -at 2026-11-30T12:05:00Z
```

Replace example timestamps and identities with the actual review/publication metadata. Reviewing an outdated generation fails, so a concurrently edited proposal cannot be accidentally approved. Updating an existing proposal leaves the reviewed head active until another explicit review. `publish` includes only reviewed heads and explicit withdrawn heads; new/automated proposals never appear in `maven-reviewed`. There is no automated classifier or automatic review in this release.

Withdrawal records a new immutable head with no categories:

```sh
/tmp/catalogctl withdraw -package maven:org.apache.commons:commons-lang3 -by reviewer-name -reason 'Classification withdrawn after review' -at 2026-11-30T13:00:00Z
```

Publish another release to distribute the withdrawal. It is a tombstone, not a request to revive an earlier revision. Full snapshots contain all current reviewed/withdrawn heads; delta semantics are not implemented.

## Immutable releases and verification

A publisher transaction serializes head reads and sequence allocation. IDs cannot be reused, including for identical bytes; database triggers reject edits/deletions of published releases. `release_seq` is strictly increasing, independent of timestamps. With the same explicit metadata, revision IDs, taxonomy and records, the generator produces identical bytes even when input order differs. Category keys, classifications and evidence are sorted before encoding. No wall-clock value or random ID is generated inside the snapshot encoder.

Each release includes:

- Schema 1, channel `maven-reviewed`, release ID/sequence, creation time, signing key ID and minimum client schema 1.
- `taxonomy.json` and `classifications.json` only. Descriptors name byte size and SHA-256; taxonomy version is `sha256:<taxonomy content digest>`.
- Ed25519 signature over the **exact manifest bytes**. HTTP returns an envelope with base64 `manifest` and `signature` fields and `key_id`; no reserialization is needed before verifying.
- Complete reviewed category sets (including deliberately empty sets), reviewed-by/reviewed-at metadata, reason, evidence and explicit withdrawn records.

Distribute the PKIX public PEM/key ID to organization clients through a trusted configuration channel. A public key supplied by the same untrusted snapshot is not a trust anchor. Signing uses a PKCS8 Ed25519 private PEM, accepted only as a private regular file (owner permissions, normally 0600). `keygen` and token delivery refuse existing output files; private key bytes and token secrets are not printed to stdout. The HTTP server does not need a signing key.

The shared `catalogprotocol.Verify` checks trusted key ID, signature, schema/channel, exact file allowlist, byte limits, digests, taxonomy version and classification references before returning data. Limits are 64 KiB signed manifest, two files of at most 16 MiB each, 1,000 categories, 100,000 classifications, 100 category keys/record and 20 evidence items/record. JSON artifacts are not executable and are not archives. Stage C must additionally reject backward `latest` sequences, stage data, preview impact and activate atomically; verification alone does not activate local knowledge.

## Installation credentials and HTTP

Create independent read-only tokens, delivered once to mode-0600 files:

```sh
/tmp/catalogctl issue-token -installation organization-a -expires 2027-01-01T00:00:00Z -token-file /private/catalog/organization-a.token
```

The command prints the nonsecret token ID only; transport the secret file through the installation's backend secret channel. Tokens contain 256 random bits, encoded with the `smc_` prefix. Only SHA-256 digests, scope, installation identity, creation/expiry/revocation metadata are stored in the server database. The organization keeps its own token secret. The HTTP interface accepts `Authorization: Bearer <token>` and checks `catalog:read`, installation enabled state, expiry and revocation on **every request**, before conditional caching or resource lookup.

| Endpoint | Result |
| --- | --- |
| `GET /catalog/v1/channels/maven-reviewed/latest` | Release pointer and manifest SHA-256 |
| `GET /catalog/v1/releases/{id}/manifest` | Exact signed bytes/signature envelope |
| `GET /catalog/v1/releases/{id}/files/taxonomy.json` | Immutable taxonomy bytes |
| `GET /catalog/v1/releases/{id}/files/classifications.json` | Immutable classification bytes |

All installations receive identical release bytes; none can inspect another account's metadata. No package/PURL or project query is accepted; unexpected query parameters return 400. Missing, malformed, expired, revoked or disabled credentials receive 401, and an otherwise valid credential without read scope receives 403. Unknown artifacts/releases return 404 after authentication. Upstream/database errors return generic 503 responses, with no token or connection-string reflection.

ETags use SHA-256 of response bytes. `If-None-Match` supports weak comparison and lists/wildcard for GET, returning 304 only after successful authorization. Responses use `Cache-Control: private, max-age=0, must-revalidate` and `Vary: Authorization`; do not put unauthenticated shared caching in front of this server. TLS is terminated by deployment infrastructure; do not send production tokens over untrusted plaintext HTTP. The application logs startup/failure only and never headers, token issuance values or per-package query data. Configure proxy access logs to omit Authorization, and define their retention before deployment.

For rotation, issue a second token to the same installation, deliver it, switch the organization backend, then revoke the old token ID. Both work during overlap. Revocation is immediate for subsequent requests, including cached ETags. Disabling an installation revokes effective access for all its tokens without deleting downloaded local knowledge:

```sh
/tmp/catalogctl revoke-token -id TOKEN_UUID
/tmp/catalogctl set-installation -id organization-a -enabled=false
```

Signing-key rotation is separate: distribute the new public key out of band, retain old trusted keys for retained releases, then publish with the new key ID. Keep the old private key offline if emergency publication rollback is needed. Do not overwrite an existing release to rotate a key.

## Validation and operations

```sh
cd backend
go vet ./...
go test ./...
go test -race ./internal/catalogprotocol ./internal/catalogserver ./cmd/catalogctl -count=1
```

Go integration tests start temporary Postgres containers. They verify review/publish/withdrawal, immutable releases, two installations, wire signature verification, credential expiry/revocation/rotation/scope, ETag authorization and migration refusal in both directions, including concurrent initialization and nondefault schemas. Normal organization tests still use their existing migration runner and tables.

From the repository root, `python3 tools/catalog-server/smoke.py` builds/runs the real CLI and HTTP server against a temporary database, imports the actual proposal seed without approving it, publishes empty reviewed content, then explicitly approves **only a synthetic fixture** and publishes it. It checks two installations, identical artifacts, digests, ETag, revoke/disable and absence of token values in captured logs. Ed25519 verification is tested separately by Go tests over reassembled HTTP response bytes. Its private test artifacts remain under a private `/tmp/shelfmark-catalog-smoke-*` directory; it always removes its own containers/network. It does not touch `.env`, organizational databases or production.

Back up the catalog database and signing-key material separately from organization backups. Retain immutable releases referenced by installations; garbage collection is deliberately absent from v1. Catalog migration down loses this catalog's proposals, review history, releases and credential digests and is an operator-only destructive rollback; it does not touch organization tables. The existing Fly image/deploy workflow still builds only `cmd/shelfmark`; deploying a catalog instance is a separate explicit operation.

Protocol reference: [RFC 9110 If-None-Match](https://www.rfc-editor.org/rfc/rfc9110.html#section-13.1.2). Public seed evidence: [Commons Lang](https://commons.apache.org/proper/commons-lang/), [Guava](https://github.com/google/guava), [SLF4J](https://www.slf4j.org/manual.html).

## Organization download, preview and activation (stage C)

Organization Server now provides `/public-catalog` (Knowledge in navigation). Configure it with `CLASSIFICATION_MODE=organization` and:

- `PUBLIC_CATALOG_URL`: catalog origin or reverse-proxy base prefix, for example `https://catalog.example.test`; the client appends fixed `/catalog/v1/...` paths.
- `PUBLIC_CATALOG_SOURCE_ID`: stable logical catalog identity, unchanged when the same catalog moves URL. A retained cache is pinned to this identity; an unrelated catalog must not silently reuse its namespace.
- `PUBLIC_CATALOG_TOKEN_FILE`: private regular file, normally mode 0600, holding this installation's token.
- `PUBLIC_CATALOG_TRUSTED_KEYS_FILE`: JSON map of trusted signing key IDs to public PKIX PEM file paths. Prefer absolute paths, e.g. `{"catalog-2026":"/private/catalog/public.pem"}`. These are operator-provisioned local trust anchors, not files downloaded from the service.
- `PUBLIC_CATALOG_ALLOW_HTTP`: false by default; explicit local-test/internal exception. HTTPS uses system CA verification with no bypass.
- `PUBLIC_CATALOG_CHECK_INTERVAL`: empty/0 by default; optional Go duration 5m–720h periodically downloads into staging only. First background check occurs after the interval. It never activates automatically.

All settings absent disables synchronization while preserving retained active classifications. Partial/invalid configuration fails startup with a safe error. Source availability is not checked at startup. Token/key changes take effect on restart; retain old trusted keys while old releases remain eligible for rollback. Removing a key prevents future preview/activation of releases signed by it, but does not erase already activated local knowledge.

The client sends only GETs to the fixed latest, manifest and two full-channel artifact paths, with no project names, PURLs, inventory, query parameters or request bodies. Redirects are refused, including same-host redirects. Each request has a 20 s limit; an overall download/activation handler has a two-minute budget. Active catalog handlers are cancelled with the service lifecycle during shutdown, including when periodic downloads are disabled, so their two-minute request budget cannot hold the database pool past graceful shutdown. Downloaded bytes are bounded after transport decompression. The signature is checked before fetching data files, then the complete bundle's schema, exact file set, hashes, references and pointer/manifest identity are checked again. No network I/O occurs in a database transaction. Concurrent requests in one process receive a safe busy response rather than duplicating work; database constraints/locks coordinate multiple processes.

Migration **0011_public_catalog_cache** belongs to the organization database and keeps exact signed bytes, the highest verified sequence, active release pointer and activation audit. Stage writes are idempotent for identical release ID/sequence/content. Reusing either identity with different content or replaying a lower latest sequence is rejected. A rollback does not lower that high-water mark. Releases are retained, including the active and immediately previous releases in the status view. Retention/garbage collection is not implemented in this release.

Admin workflow:

1. Download latest for preview. A verified bundle enters staging; active categories and reports are untouched.
2. Preview a retained release. The UI shows changed effective library category sets, preserved local/legacy decisions and standards that will require review. At most 100 changed libraries are displayed, with full counts. The preview digest binds the exact target manifest, active pointer, current library/classification revisions, effective categories and active strategic marks.
3. Enter an activation reason and activate. The transaction takes the same projection lock as local corrections, new library versions and strategic confirmations, recomputes the preview, and refuses stale state with 409. It maps public taxonomy keys (never category names), replaces the public head set, reprojects current libraries, updates the active pointer and writes actor/reason audit atomically. A conflicting existing category name rolls the whole transaction back. Local/version/package/legacy overrides keep their priority.
4. For an older release, inspect the rollback preview and explicitly confirm rollback with a reason. Retained signatures are verified against the current configured trust anchors. A previously suspended standard remains suspended after rollback until the architect explicitly confirms it; no automatic retire flags are restored.

Architect can inspect status and impact but cannot fetch/activate. Viewer can inspect active/retained status and report provenance. Role checks are enforced by backend routes as well as the UI. Reports compute categories, strategic flags and public release/origin in one SQL snapshot, avoiding a mixture of old standards and newly activated categories. Each public classification identifies its source release; locally chosen rows identify local origin.

A full snapshot's reviewed empty category set remains a deliberate decision; withdrawn/missing public records do not revive older public heads. Public category records are preserved for historical/local references, never repurposed by name or deleted during activation. Cache-only packages are inserted into package knowledge, **not** into `libraries` or project membership, so dashboard/portfolio inventory counts remain based on actual imports. New versions resolve from the active public head via the existing local trigger, without a package lookup on the network.

Safe failures preserve active data: bad token, untrusted signature/key, oversized/corrupt/unsupported payload, source/identity conflict, sequence rollback, cancelled download, stale preview and activation transaction errors. Last download error/check time is local status metadata; raw upstream bodies and credential values are not returned. Disabling the remote service leaves login, reports, local corrections and imports available from the active cache. Migration down loses retained bundles/download metadata/activation audit but leaves effective public classification revisions and their release IDs; disable synchronization first and treat downgrade as an operator operation.

Validation:

```sh
cd backend
go test -race ./internal/catalog -run '^TestPublicCatalog' -count=1
go test -race ./internal/catalogsync ./cmd/shelfmark -count=1
cd ../web
npm run typecheck
npm test
```

From the repository root, `python3 tools/catalog-server/organization_smoke.py` provisions one real Catalog Server and two Organization Server processes with separate databases in a temporary Postgres, executes browser E2E (`web/playwright.catalog.config.ts`), then checks independent overrides, withdrawal, rollback, inventory counts, central outage and organization restart offline. It approves only synthetic fixtures. Credentials, logs and results stay in its private `/tmp/shelfmark-catalog-organizations-*` directory; all its servers/containers are stopped on completion. The ordinary Playwright configuration explicitly clears public-catalog settings so regression tests cannot accidentally use a configured organizational catalog.
