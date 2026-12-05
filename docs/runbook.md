# Shelfmark operations runbook

Status: verified 2026-10-27 (first deploy, CI deploy, rollback and restore drills all run against the real account).

## Overview

- **App**: `shelfmark-tsw` on Fly.io, served at https://shelfmark-tsw.fly.dev.
- **Compute**: one always-on `shared-cpu-1x` / 512 MB Machine in `fra`. Config lives in `fly.toml` (repo root).
- **Database**: Fly Managed Postgres (MPG), PG 16, in `fra`. The major version is fixed at creation; there is no in-place upgrade.
- **Image**: the root `Dockerfile` builds one distroless image. The Go binary serves the API and the built SPA on port 8080. `VERSION` (git sha) is baked in at build time and appears as `version` on every JSON log line.
- **Boot**: connect to Postgres → run migrations → seed accounts (only if `users` is empty) → start the queue's boot sweep → listen. `/healthz` pings the DB and returns `200 ok`.
- **Shutdown**: Fly sends SIGTERM and waits `kill_timeout = 30` s. The app drains HTTP and the catalog queue within a 25 s budget. Libraries left unfinished are re-enqueued by the boot sweep on the next start.
- **HTTPS**: TLS terminates at Fly's proxy; `force_https` redirects plain HTTP. The session cookie is still `Secure` because the app honors `X-Forwarded-Proto: https` from the proxy.

### Who runs what

- **Agent may run unattended**: `fly deploy` to the existing app, `fly logs`, `fly status`, `fly releases`, `fly secrets list`.
- **Human only**: anything that costs money or destroys data — creating or destroying the MPG cluster, `fly apps destroy`, scaling or resizing Machines, rotating DB credentials, and the first production deploy.

## Secrets

Set with `fly secrets set` (stored encrypted, injected as env vars at boot, not readable back through the CLI). Setting a secret restarts the Machine unless `--stage` is used. Never commit values or paste them into logs or chat.

| Name | Required | Notes |
|---|---|---|
| `DATABASE_URL` | yes | Set by `fly mpg attach`. Do not set by hand. |
| `SESSION_SECRET` | yes | Random, at least 32 bytes, e.g. `openssl rand -base64 48`. Rotating it logs everyone out. |
| `OPENROUTER_API_KEY` | legacy only | Must be a **new** key; the old one returns 401 and every library fails categorization. |
| `OPENROUTER_MODEL` | no | Overrides the default model. |
| `GITHUB_TOKEN` | no | Raises GitHub API rate limits for the catalog queue. |
| `ADMIN_EMAIL`, `ADMIN_PASSWORD_HASH` | yes | Seed account (admin). |
| `ARCHITECT_EMAIL`, `ARCHITECT_PASSWORD_HASH` | yes | Seed account (architect). |
| `VIEWER_EMAIL`, `VIEWER_PASSWORD_HASH` | yes | Seed account (viewer). |

Seed accounts are created only when the `users` table is empty (first boot). Changing the seed secrets later has no effect on existing users.

Generate a password hash (reads the password on stdin, prints a bcrypt hash):

```sh
cd backend && go run ./cmd/hashpw
```

**Pitfall: always single-quote bcrypt hashes.** A hash looks like `$2a$10$...`. Unquoted or in double quotes, the shell expands `$2`, `$10` etc. and silently corrupts it, so login then fails.

```sh
fly secrets set ADMIN_PASSWORD_HASH='$2a$10$...'   # correct
fly secrets set ADMIN_PASSWORD_HASH="$2a$10$..."   # WRONG: hash is mangled
```

## Google login and manual account approval

Google login is optional. Leave `GOOGLE_OIDC_CLIENT_ID`, `GOOGLE_OIDC_CLIENT_SECRET` and `GOOGLE_OIDC_REDIRECT_URL` empty to disable it. Set all three together; partial or invalid configuration fails startup. Discovery is lazy, so a Google outage does not prevent startup or password login. The issuer is fixed to Google in production; there is no configurable alternate provider.

Prepare a Google OAuth web client and consent screen using the [Google OpenID Connect setup guide](https://developers.google.com/identity/openid-connect/openid-connect#settingup). Register the exact callback `https://<demo-host>/api/auth/google/callback` and put that same value in `GOOGLE_OIDC_REDIRECT_URL`. The application requests only `openid email`. Store the client ID, client secret and redirect URL in deployment secrets; never in SPA settings or committed files. Apply secret changes through the operator's deployment procedure. Keep `GOOGLE_OIDC_ALLOW_LOCAL_HTTP=false` in production; `true` permits only loopback HTTP callbacks for local development. Client secret rotation requires restarting the app with the new value.

Before opening a demo, inspect its database and retain only public sample data. All approved users see the same portfolio: viewer is read-only, architect can change shared data. Approval does not create a tenant. Keep a working local admin account and verify password login before enabling Google. Existing local accounts are not automatically linked by email; a collision blocks approval and requires a separate identity verification process, which this feature does not implement.

First Google login creates a pending request and no app session. Admin opens Users → Google access requests, refreshes and approves viewer (default) or architect, or denies access. The user signs in with Google again after approval. Revoke invalidates existing Google sessions on their next protected request. Reapproval does not revive old sessions. Denied/revoked requests stay closed on subsequent login until an admin explicitly approves them. Decisions are recorded in `access_request_reviews`; local password accounts are unaffected by Google revocation. Google-only users have no password and cannot use password login.

### Connect Google to an existing administrator

Sign in with the existing administrator's email and password, then open Users → Your Google login. Confirm that administrator password and choose Connect Google. Select the intended Google account; its verified email can differ from the local administrator email. Both authentication methods then resolve the existing user UUID and its current role. This creates no duplicate user and does not change the local email or password. No extra OAuth client, callback URL or secrets are needed.

A pending, unbound Google request can be claimed through this explicit flow. An identity already assigned to another user cannot be transferred, even if its access was revoked; merging accounts is not supported. Denied unbound requests are also not claimed. The access-request reviewer cannot modify self-linked identities or downgrade the linked administrator. Manage these under Your Google login instead.

Disconnect Google requires a local administrator session and password confirmation. It revokes existing Google sessions on their next protected request, invalidates pending link flows, and preserves local password access. A Google-authenticated administrator must sign out and sign in with their local password before managing the connection. Reconnecting does not revive old Google sessions. Link/unlink decisions are audited in `identity_link_events`.

Migration 0014 adds the connection marker, link-flow target/session binding and audit table. Its downgrade refuses while any self-linked identity exists, including disconnected identities, to avoid exposing privileged identities to the older access-review flow. Do not remove identities to force a downgrade. Once administrator linking is used, do not roll back to an application version that lacks the self-linked identity guard; fix forward instead. Deployment acceptance: local admin → password confirmation → Google selection → same admin account via Google → disconnect locally → old Google session rejected → password login still works.

### Delete users

An administrator opens Users → Existing users, selects Delete user and confirms the displayed email. Their own account has no delete action; the API also refuses self-deletion and protects the last administrator. Concurrent deletions recheck the acting administrator inside a serialized transaction.

Deletion removes the user, attached Google identities and outstanding link flows. Password and Google sessions lose authorization on their next protected request. Shared projects, libraries and reports remain; historical `created_by` values are preserved. Returning Google accounts start a new pending request or can be explicitly connected to an existing admin; previous sessions cannot regain access through a recreated email or a new approval. New local accounts can reuse a deleted email but receive a new UUID.

Migration 0015 adds `user_deletions`. It records the deleted UUID/email/role, acting administrator and a snapshot of the removed Google identity/review/link history. Password hashes, login-flow verifiers and tokens are never copied. This is an administrative audit, not a backup or an undo feature. Dropping the audit table does not restore accounts.

Password sessions now include the user's immutable UUID and resolve the current user/role on each protected request. **On first deployment of this version, existing email-only password sessions must sign in again.** Existing Google sessions keep their format and remain valid unless their identity is revoked/deleted. Do not roll back to a binary without UUID session validation after enabling deletion: older email-only cookies could otherwise authorize a deleted or recreated account. Fix forward; an emergency binary rollback also needs a reviewed session-key rotation to invalidate all old cookies.

Migration 0013 adds external identities, review history and short-lived, single-use login flows, and allows null password hashes for Google-only accounts. It preserves existing password hashes. Its downgrade refuses while any Google-only account exists; provision credentials through a separately reviewed process before downgrade. Do not remove user records to force a production rollback. Rolling back only the binary leaves the new schema in place and disables Google login if that binary predates the feature.

Local verification uses disposable Postgres containers and a signing OIDC fixture, never Google credentials:

```sh
cd web && npm run typecheck && npm test && npm run build
cd ../backend && go vet ./... && go test ./...
GOOGLE_APPROVAL_BROWSER=1 go test ./internal/auth -run TestGoogle -v -count=1
```

Install the Playwright Chromium browser first if it is absent (`cd web && npx playwright install chromium`). `TestGoogleBrowser` provisions the local provider, API and database and invokes `web/playwright.google.config.ts` against the built SPA; dashboard data alone is stubbed. Running that Playwright config directly without the harness skips the test. Real deployment acceptance remains separate: verify HTTPS cookies, pending → approval → fresh Google login → viewer restrictions → revoke, including an already open session. Confirm public demo contents before inviting users. This change does not set OAuth secrets or publish a demo.

## Classification modes and migration 0008

`CLASSIFICATION_MODE=legacy` is the default and preserves the current external classification pipeline. `organization` uses only the local resolver and does not construct metadata or LLM clients; `OPENROUTER_API_KEY` is unused and optional. Unknown imported libraries settle to `needs_manual` while project import can succeed. `automatic` checks effective local/public knowledge first, then uses the existing deps.dev/GitHub/OpenRouter pipeline for unknown libraries. It requires `OPENROUTER_API_KEY`; package coordinates are sent to those providers. Reviewed empty decisions and withdrawn public entries are treated as known and preserved. Existing legacy classifications remain local version overrides, with original sources, until an admin explicitly restores inheritance. A package override does not supersede a version override.

Migration 0008 adds package identity and revision history, preserving library/project/category IDs, effective attachments and strategic marks. Classification changes that remove a strategic category suspend the affected mark for explicit architect review; returning the category does not reactivate it. The admin catalog editor distinguishes an intentionally empty override from restoring inheritance.

Before production rollout: back up the database, run the migration on an isolated copy, compare effective categories, project reports and strategic marks, then run a smoke upload in organization mode with outbound metadata access disabled. Fixture tests are not evidence of migration on a production copy. Do not set organization mode on the current deployment without this check. No mode switch is made by this change itself.

Downgrading 0008 destroys revision/restoration history, empty overrides, public cache and suspension flags. It retains the current effective categories, converting public provenance to manual for the old schema. Restore from backup if history is needed. Rolling back only the binary does not undo the schema, as described under Deploy.

## First-time setup

Human-run, once. Check each command with `fly <cmd> --help` first.

1. Install `flyctl` and log in: `fly auth login` (a card is required; there is no free tier).
2. Create the app, keeping the committed `fly.toml`: `fly apps create shelfmark-tsw --org personal` (done 2026-10-27; `shelfmark` was already taken on Fly, so the app and host use `shelfmark-tsw`).
3. Validate the config: `fly config validate`.
4. Re-check MPG's release status, then create the cluster in `fra` on PG 16 with the smallest plan and attach it (sets `DATABASE_URL`):
   `fly mpg create --name shelfmark-db --org personal --region fra --plan Basic --pg-major-version 16 --volume-size 10`, then `fly mpg attach <cluster-id> --app shelfmark-tsw`.
   Production cluster: `shelfmark-db`, ID `d2gznoq7ew80pkm8`, fra, Basic (shared-2x, 1 GB, $38/month + $0.28/GB storage), PG 16, 10 GB (created 2026-10-27).
5. Stage the remaining secrets so they apply on the first deploy: `fly secrets set --stage SESSION_SECRET=... OPENROUTER_API_KEY=... ADMIN_EMAIL=... ADMIN_PASSWORD_HASH='...' ...` (see [Secrets](#secrets)).
6. First deploy from a clean working tree: see [Deploy](#deploy) → Manual.
7. Smoke test: `curl -fsS https://shelfmark-tsw.fly.dev/healthz` returns `ok`; log in as admin and check the `shelfmark_session` cookie is `Secure; HttpOnly; SameSite=Lax`; upload `docs/samples/smoke-catalog.csv` and confirm libraries get categorized (no 401 in logs); upload `docs/samples/smoke-sbom.cdx.json` as architect and see the redundancy report (jackson-databind/gson and guava/commons-lang3 overlap on purpose). Done 2026-10-27, first deploy of 55f360d.
8. For CI: create a deploy token (`fly tokens create deploy`) and store it as the GitHub repo secret `FLY_API_TOKEN`.

## Deploy

**CI (normal path).** Every push to `main` runs the backend and web checks, then deploys with:

```sh
flyctl deploy --remote-only --build-arg VERSION=<commit sha>
```

The workflow is `.github/workflows/ci.yml`. The deploy job skips with a notice when `FLY_API_TOKEN` is not set.

**Manual.** From a clean working tree on the commit you want live:

```sh
fly deploy --app shelfmark-tsw --build-arg VERSION=$(git rev-parse HEAD)
```

Every deploy has a short outage: there is one Machine and the `rolling` strategy. Migrations run on boot; a failing migration crash-loops the Machine (see [Rollback](#rollback)).

**Migrations don't roll back.** Rolling back the image leaves the schema where the newer release put it. Keep every migration additive and backward-compatible with the previous release (expand, then contract in a later release). Test `migrate up` against a copy of the data before shipping anything risky.

## Implementation review in CI

`.github/workflows/impl-review.yml` runs the `10x-impl-review-ci` skill on a PR and checks the implementation against its plan. It only runs on same-repo PRs that carry the `impl-review` label.

- **Trigger**: add the label when opening the PR (`gh pr create --label impl-review`) or later (`gh pr edit <n> --add-label impl-review`). Each new push to a labelled PR runs the review again.
- **Report**: Claude commits it to the PR branch as `context/changes/<id>/reviews/impl-review-ci.md`, next to the plan, and posts a summary comment plus inline comments. A local, triaged `reviews/impl-review.md` is never overwritten. Pull the branch to read or triage it.
- **Gate**: the verdict sets the `impl-review-ci/verdict` commit status. `APPROVED` and `NEEDS ATTENTION` pass; `REJECTED` fails it until the `impl-review-override` label is added to the PR (adding it re-runs only the verdict check, not the review).
- **Release PRs** that bundle several changes review one plan: name it with a `Plan: context/changes/<id>/plan.md` line in the PR description. Without that line the skill picks the changed `plan.md` whose path sorts last alphabetically.
- **Cost**: `ANTHROPIC_API_KEY` is a GitHub repo secret (Settings → Secrets and variables → Actions); every run is billed to it.
- **Skill source**: the workflow reads the skill from the PR's **base** branch (`origin/<base>:.claude/skills/10x-impl-review-ci`), so a skill change takes effect only after it is merged into the base branch.

## Observe

The image is distroless: there is no shell, so `fly ssh console` and in-Machine `psql` are not available. Use logs, the health check and a DB proxy instead.

```sh
fly status                      # Machine state, region, check status
fly checks list                 # /healthz check results
fly logs                        # live JSON logs (use --no-tail for a snapshot)
fly releases                    # release history
fly secrets list                # names and digests only, no values
curl -fsS https://shelfmark-tsw.fly.dev/healthz
```

- Every log line carries `version`; confirm it matches the deployed sha.
- Database: `fly mpg list --org personal` (status, attached apps), `fly mpg status d2gznoq7ew80pkm8`, `fly mpg connect d2gznoq7ew80pkm8` (needs a local `psql`, see [Backup & restore](#backup--restore)) or `fly mpg proxy d2gznoq7ew80pkm8`.
- Log `version` is the full commit sha for both CI and manual deploys.
- A boot failure logs `db: ...` or `auth: ...` and exits 1. These messages never contain the `DATABASE_URL` password or seed emails.

## Rollback

Verified by a drill on 2026-10-27 (v2 → v1 image → back to v2; each step ~20 s including the single-Machine restart).

1. Find the previous image reference: `fly releases --app shelfmark-tsw --image`.
2. Deploy it: `fly deploy --app shelfmark-tsw --image registry.fly.io/shelfmark-tsw:deployment-<id>`. No build happens; it only replaces the Machine's image (~20 s, brief outage).
3. Confirm `curl -fsS https://shelfmark-tsw.fly.dev/healthz` returns `ok` and `fly logs --app shelfmark-tsw --no-tail` shows the older `version` on the `listening` line.
4. To roll forward again, deploy the newer image the same way, or re-run the CI deploy for the commit on `main`.

The schema is not rolled back. If the newer release ran a non-additive migration, the old image may fail on it; fix forward instead.

## Backup & restore

MPG takes backups automatically (daily full, plus diff/incremental). Its GA status is unconfirmed, so restores are drilled. A restore always creates a **new** cluster and leaves the source untouched.

1. Optionally take a fresh backup and list them: `fly mpg backup create <cluster-id>`, `fly mpg backup list <cluster-id>`.
2. Restore into a temporary cluster: `fly mpg restore <cluster-id> --backup-id <id> --name shelfmark-db-restore-drill` (or `--pitr-time <RFC3339>` for point-in-time). It is billed separately while it exists; in the drill it was ready in 71 s.
3. Compare row counts with production through `fly mpg connect <cluster-id>`, which needs a local `psql` (any `psql` on PATH works, including a small wrapper that runs `docker run --rm -i --network host postgres:16-alpine psql "$@"`):
   `SELECT 'users', count(*) FROM users UNION ALL SELECT 'libraries', count(*) FROM libraries UNION ALL SELECT 'projects', count(*) FROM projects UNION ALL SELECT 'project_libraries', count(*) FROM project_libraries;`
4. Destroy the temporary cluster (human approves): `fly mpg destroy <restored-cluster-id>`.

To actually recover production, restore into a new cluster as above, then point the app at it (`fly mpg detach` the old one, `fly mpg attach` the new one, which updates `DATABASE_URL` and restarts the Machine).

Last drill: 2026-10-27, full backup `20261027-124033F` restored into `shelfmark-db-restore-drill` (fra, Basic); row counts matched production exactly (users 3, libraries 10, projects 4, project_libraries 27); temporary cluster destroyed afterwards.

## Known limits

- One Machine: brief downtime on every deploy and no failover. Running two Machines needs the double boot-sweep case tested first. **The first `fly deploy` of a new app creates 2 Machines (HA) by default**: pass `--ha=false` on that deploy, or run `fly scale count 1 --app shelfmark-tsw` right after (done on 2026-10-27). Later deploys keep the current count.
- `GITHUB_TOKEN` is not set yet, so repo lookups use GitHub's anonymous limit (60 requests/hour). Add a read-only fine-grained token with `fly secrets set GITHUB_TOKEN=... --app shelfmark-tsw` before uploading large catalogs.
- Migrations run on boot (no `release_command`); a bad one crash-loops the only Machine.
- No staging app and no PR previews. Verify changes locally with the production image.
- MPG major version (PG 16) is fixed; upgrading means dump and restore.
- App and DB must both stay in `fra`: cross-region private traffic is billed.
- Fly health checks don't follow redirects; `/healthz` must keep answering 200 directly.
- `fly mcp server` is experimental; use plain `flyctl` commands in scripts.

## Dependency-Track: synchronization

The optional integration requires `CLASSIFICATION_MODE=organization` (local only) or `automatic` (local knowledge with external fallback), and the three settings `DEPENDENCY_TRACK_API_URL`, `DEPENDENCY_TRACK_API_KEY`, `DEPENDENCY_TRACK_INSTANCE_ID`. Incomplete configuration fails startup with a safe configuration error; remote DT availability is never checked during boot. Leave all three empty to keep the integration disabled. Set `DEPENDENCY_TRACK_UI_URL` only for browser links. URLs must use HTTPS; `DEPENDENCY_TRACK_ALLOW_HTTP=true` is an explicit local/internal exception, with no TLS verification bypass.

Use a read-only API key whose visibility is limited to the intended projects. Store/rotate the key only in backend deployment secrets. Rotation takes effect after restart; never paste keys into logs, URLs, or frontend settings. For a private CA, provide a trusted system CA bundle rather than disabling verification. Keep the stable instance ID when the same DT installation changes address; use a new ID for another installation/organization.

Admin can check read access under Dependency-Track. Architect selects each source UUID, then synchronizes it. Same-name projects and different versions remain separate. Managed project reports can be retained by stopping synchronization; manual deletion/replacement of their memberships is rejected. Manual uploads remain separate projects and do not attach to DT projects by name.

The API worker claims durable Postgres jobs without holding a transaction during network requests. A run has a two-minute execution budget and a three-minute lease. An expired lease is marked interrupted and requeued on restart/poll, with at most two recoveries (three total executions) per request; an old token cannot finalize over a newer run. Stopping a project invalidates queued/running work. Failure retains the previous inventory and last-success time. Empty exports require an explicit, project-bound digest confirmation and a matching re-fetch; a nonempty export containing only unsupported components cannot clear the report.

Only Maven components are imported. Missing/incomplete graphs produce unknown roles, excluded from confirmed direct-library counts and automatic retirement candidates. Existing role data is labelled legacy; re-upload/re-sync to verify it. Inventory success is independent of classification completion. The DT panel shows classified, pending/processing, manual-review and failed counts separately.

In `automatic` mode a successful import requests classification for unknown libraries, in batches of up to 100. Maintenance also requests missing work for already imported, enabled projects on startup and every minute; switching an existing demo to automatic needs no reimport. A durable request marker prevents the same library being retried on each synchronization. The normal worker makes up to three attempts for transient failures; uncertain results become `needs_manual`, exhausted failures become `failed`. Terminal outcomes require review rather than endless automatic retries. Pending jobs survive restart and are recovered by the ten-minute orphan sweep. Reimports preserve queued/running work and failed error details, and never replace local/public decisions. Migration 0017 adds the request marker; downgrade removes the marker, so re-enabling automatic after downgrade/re-upgrade can repeat previously attempted unknown classifications. Roll back the binary/mode without dropping the column to retain deduplication history.

Initial limits: 10 MiB exports, 50,000 components, 20 s per HTTP request, up to 3 bounded retries for transient errors; 401/403/404 are not retried. Safe error codes replace upstream bodies/URLs. API history returns the latest 50 runs. Automatic scheduling is disabled by default. After manual pilot validation, set `DEPENDENCY_TRACK_SYNC_INTERVAL=24h` and restart. Accepted values are whole-second Go durations from `1m` to `720h`; empty or `0` disables scheduling. All selected, enabled projects participate. Stop an individual project in the UI to exclude it. Changing the interval resets deadlines to one full interval from startup. An unchanged interval preserves deadlines across restarts; newly selected/re-enabled projects receive a deadline on the next maintenance pass. Status exposes the configured interval and next deadline.

Maintenance runs at startup and every minute, independently of the single sync worker per process. Postgres serializes schedulers and prevents concurrent active jobs for a project; each pass handles at most 100 due projects. Missed intervals collapse into one job, and an already queued/running manual or recovered job consumes the due slot. No network request occurs in scheduling or startup. Disabling the global schedule clears deadlines and stops creating scheduled jobs; existing queued/running jobs still complete. Use Stop synchronization to invalidate those jobs for an individual project. During a rolling interval change, use identical configuration on all processes; the last startup writes the source's schedule interval.

HTTP transport retries are limited to three attempts per endpoint within the two-minute execution budget; the three-minute lease needs no renewal under that budget. Shutdown leaves interrupted work recoverable after lease expiry. After three lease expirations the terminal code is `recovery_exhausted`; fix the cause and trigger a new manual sync. Scheduled jobs never accept empty exports, even when an earlier manual run requested empty confirmation. A subsequent scheduled run follows the next normal deadline, without retry storms.

Structured sync logs contain source, project-source and run IDs, reason, recovery count, duration, counters, and safe error codes. They omit API keys and upstream bodies. Inspect `unauthorized`/`forbidden` for key rotation or visibility, `unavailable` for connectivity/CA, and `recovery_exhausted` for repeated process interruption. Last-success metadata and the previous report survive errors. Maintenance retries local pending classification resolution independently of DT availability. Terminal run history expires after 90 days in batches of at most 1,000 per minute; the latest terminal result per project and all active runs are retained. This preserves status for stopped projects while bounding cleanup work.

Migration 0010 adds schedule deadlines, the source interval and bounded recovery counters; its downgrade removes those fields while preserving inventories and run history. Disable the schedule before rollback.

Migration 0009 replaces the global name index with uniqueness for manual projects and introduces nullable dependency roles. Downgrade loses sync history/provenance and maps unknown to false. It refuses duplicate project names, requiring an operator decision rather than removing data automatically. Test the migration on an isolated copy before production. The adapter has been verified against a real local Dependency-Track 5.2.2 server with generated CycloneDX inputs and its actual inventory exports. Repeat the reference check using [tools/dependency-track](../tools/dependency-track/README.md). Organizational networking, CA, project visibility and representative sizes still need deployment-specific verification before a production pilot.

Local E2E: `cd web && CI=1 E2E_PORT=8187 npx playwright test --config playwright.dt.config.ts tests/e2e/dependency-track-sync.spec.ts`. Separately run the legacy upload/report regression with the default config and DT settings absent. Both use the local E2E database and the repo's mock, never an organizational DT.


## Independent public catalog

Catalog distribution is a separate application and PostgreSQL database. It is built from `backend/cmd/catalog-server` and administered with `backend/cmd/catalogctl`; the existing organization image/deploy target is unchanged. Both migration runners reject databases belonging to the other application. Public proposal import does not approve or publish knowledge. Operational setup, immutable snapshots, out-of-band signing keys, installation token delivery/rotation, TLS, backup and local smoke tests: [Catalog Server runbook](catalog-server.md). Organization-local stage C is available under Knowledge when PUBLIC_CATALOG_* and trust/token files are configured in organization mode. Downloads stage only; admin previews and explicitly activates/rolls back. No production setting or release is activated by this code change. See the organization section of the catalog runbook.

## Project finding reviews

Architects open Redundancy report, select a project and review the Finding reviews section above the inventory table. A finding groups different confirmed direct packages in one capability/ecosystem, or a direct alternative to an active strategic package. Version drift alone does not create functional overlap.

Save To investigate, Both libraries needed, Migration candidate or Migration rejected with a nonblank reason (maximum 4000 characters). Migration candidate records an investigation proposal. Decisions do not alter classifications, strategic marks, inventory, or the automatic retirement flags. Viewers can read decisions, author/time and earlier context snapshots but cannot save.

GET `/api/projects/{projectID}/findings` supplies current findings and previous findings with review history. POST `/api/projects/{projectID}/finding-reviews` requires an architect, JSON content type, same-origin request, observed fingerprint and expected revision. A newer decision or changed context returns 409. Refresh findings, inspect the current context and provide a new reason; do not retry an old payload blindly.

The context fingerprint includes categorized project memberships, exact PURLs, dependency role/source, scope/evidence, effective classification revisions/provenance and active strategic packages/justifications for the capability and ecosystem. An identical reimport preserves applicability. A different current fingerprint displays Needs review again; the latest decision is applicable only to its matching context. If a finding disappears, its history remains under Previous findings. This does not imply a migration completed. The check compares current content; it is not an event log of every intermediate inventory change between reviews.

Migration 0016 is additive. Its downgrade destroys review history and stored context. A binary rollback leaves the table intact but removes the review interface. Account deletion retains review author UUID/email as recorded at decision time; project deletion cascades its reviews. No new settings, external calls or changes to classification mode are required. Verify migrations on an isolated copy of the target database before a pilot rollout.

Opt-in real-browser check, with a disposable Postgres, production mux/SPA and the three pinned public application BOMs:

```sh
cd web && npm run build
cd ../backend
go test ./cmd/shelfmark -run '^TestFindingReviewBrowser$' -v -count=1 -args -finding-review-browser
```

The fixture checks original BOM hashes and 260 memberships, reuses existing research assignments as local classifications, and adds a clearly counterfactual Ehcache standard. It does not publish to the public catalog or approve organizational policy. Playwright runs save/reload/history, a controlled scope change and re-review, archived findings and viewer access. `-finding-review-artifacts=/absolute/path` retains screenshots (environment aliases `FINDING_REVIEW_BROWSER=1` / `FINDING_REVIEW_ARTIFACTS` also work); otherwise artifacts are temporary. Running `playwright.findings.config.ts` without the Go fixture skips the scenario.
