# Changelog

All notable changes of the GCA License Portal. Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), versions: [Semantic Versioning](https://semver.org/). Design changes are tracked separately in [DESIGN.md](DESIGN.md).

## [Unreleased]

### Changed
- **Manual assignment becomes *Assign / reserve*** (admin page, `POST /api/admin/assign`): the license an administrator assigns by hand — and the license of a **transfer target** — is now **reserved by admin**. It ends only at its expiry or by an administrator removal (single, mass removal, source of a transfer): it is **no longer removed after `unused_days` without usage**, the monthly directory re-check does not flag it, and a rollover to a smaller pool keeps it first. Licenses assigned before this version are not reserved (migration `0009` defaults to `false`); automatic and approved requests are unchanged.
- ***Assign / reserve* on a user who already holds a license is no longer an error**: nothing is assigned and Google is not called; the license is flagged and its expiry becomes `max(current, now + duration)`, never shortened (audit `license.reserve`, outcome `ADMIN_RESERVED`). **A transfer to a current holder is refused** with a message pointing to *Assign / reserve*.
- **The escalation reason is mandatory**: the escalation form (and `POST /api/request/{id}/escalate`) requires a `reason` of 10 to 1000 characters once trimmed, counted in characters, checked in the browser and by the server. It is stored in `license_requests.esc_reason` (migration `0007`), shown on the approval card, in the administrators' escalation e-mail (escaped in HTML, indented in text) and in the user's history. Escalations sent before display *Not provided*; division, entity, project and the optional comment are unchanged. **API clients that escalate must now send `reason`.**
- **Approval cards never show an empty error block**: the directory reason when there is one, otherwise a neutral notice (*No directory answer recorded*, or *Imported* for a request that did not come from the form); missing escalation details and form answers read *Not provided*.
- **Order detection reads every line item**: `GCA_ORDER_MATCH` is matched against the offers of all the line items of an order, cancelled ones included (formerly the first active line item only), and its display name. A fully cancelled order is therefore still recognised and keeps its dates. `GCA_ORDER_MATCH` and `GCA_ORDER_IDS` keep their meaning and defaults.
- **Links are validated at start-up**: a non-empty link of `policy.yaml` must be an absolute `https` URL and must not point to a placeholder domain (`example.com`, `example.org`, `example.net` and subdomains), otherwise the process refuses to start. The shipped `config/policy.yaml` no longer contains placeholder links: `training`, `ai_usage_training`, `usage_policy` and `support` are empty — **set them for your organization**. An empty link is not rendered (pages and e-mails, HTML and text).
- Scheduled jobs run as **Cloud Run jobs** (`gcalm job <name>`), executed by Cloud Scheduler through the Cloud Run Admin API; a failed run exits non-zero and is retried by Cloud Run. The HTTP worker (`APP_MODE=worker`) remains available.
- Terraform creates the Cloud Run service and jobs, then ignores image changes: images are rolled out by CI/CD or `scripts/rollout.sh`.
- GitLab CI: the environment recorded by the `deploy` job is the variable `DEPLOY_ENVIRONMENT` (default `gcalm`, formerly the fixed name `production`): set it to the name matching the targeted project.

### Added
- **Admin reservation** (migration `0009`: `license_assignments.admin_reserved`, `admin_reserved_by`, `admin_reserved_at`; `license_requests.admin_reservation`), distinct from the in-flight *seat reservation* of a request (`reserved_at`). Excluded from the unused purge, from the inventory filter *Unused for ≥ N days*, the unused counters and the mass removal on that filter, and from the flags of the directory re-check. Rollover to a smaller pool: reservations are kept first, oldest first; when they alone exceed the pool the newest are requeued ahead of everybody (queue priority 15), listed in the audit entry `subscription.migrate` (`requeued_admin_reserved`) and stay reservations of the same administrator once served. Inventory badge and filter chip **Reserved by admin**, observability tile, user page *Reserved by <admin>* instead of the removal date. New e-mail event **`license_reserved`** (templates `reserved.html` / `.txt`, on by default, switch in `policy.yaml` → `notifications`); the confirmation e-mail of a reserved license replaces the 7-day rule by the reservation.
- **Assigned-by on every path**: the administrator who provided a license (manual assignment, transfer target, approval, back-port) is recorded in `license_assignments.assigned_by` also when the license is created later by a job — waiting list served once a seat is free, buffer retried after a Google timeout — where it was left empty before. Migration `0008` fills the existing administrator-provided records from the decision of their request. The inventory shows **by <admin>** under the source; automatic assignments show nothing.
- **Read-only shadow mode** (`GCP_READ_ONLY_SHADOW`, Terraform `read_only_shadow`, **off by default**): the portal and its jobs run and read Google, but every write — license assign / unassign, IAM bundle group grant / revoke — is refused at the boundary of the Google clients, with a log line and an audit entry `shadow_skip`. A skipped write changes nothing in the database (no license recorded or closed, no e-mail), the waiting list is kept, the purge reports `shadow_skipped=N`, and administrators see a *Shadow mode* banner. For a parallel run next to another tool that stays the only writer.
- **Subscriptions history keeps what Google stops returning** (migration `0006`: `subscriptions.seats_last_known`, `seats_known_at`, `cancelled`): an ended or cancelled order keeps its last known seat count (shown as *last known*), name, offer and dates, and a *Cancelled* state; an order stored once stays listed even if it is no longer detected (then inactive, never used for assignments).
- **External grants for back-port dates**: new optional table `external_grants` (`user_email`, `assigned_at`, `expires_at`, `duration`; migration `0005`), filled by a deployment-specific importer. When a Google-only license is back-ported, its dates come from the best known source: the user's external grant, otherwise Google's assignment time, otherwise the back-port time. The source is recorded in the audit log (`deviation.backport`, detail `dates_source` = `external` / `google` / `default`, with the dates). **The table is empty by default: back-port behaves as before.**
- **Re-date adopted licenses from external grants** (super admins, *Observability*): gives the active back-ported licenses that are not reserved by admin the assignment date, expiry date and duration of their external grant, for grants imported or corrected after the back-port. **Dry run by default** (`POST /api/super/redate`): counts *changed / unchanged / without grant*, the changed licenses, and a **14-day purge projection** — expired / unused per day with the current and with the new dates, computed with the purge rule itself in the worst case (nobody uses their license meanwhile; reservations never unused); a grant already expired shows as *Expired* at the next run. **Apply** is a separate, confirmed step (`POST /api/super/redate/apply`): recomputed from the current data, one transaction, database only (no call to Google, no e-mail, works in shadow mode), idempotent, audited as `license.redate` with the old and new dates of every license. **With an empty `external_grants` table (the default) there is nothing to re-date.**
- Documentation of the **purge dates** (functional specification): the database is the source of truth of the assignment and expiry dates, Google only provides the last usage; an order switch restarts the unused counter of every license (accepted edge case, now covered by a test).
- **Guide links** in `policy.yaml`: `links.user_guide` (*Help* entry of the top bar, footer of every user e-mail) and `links.admin_guide` (administrators only: top bar and escalation e-mail). Both are empty by default: nothing is displayed.
- **GitLab CI/CD** (`.gitlab-ci.yml`): lint, vulnerability scan, race tests on PostgreSQL, Terraform validation, secret scan, image to Artifact Registry, rollout to Cloud Run.
- **Keyless delivery**: Workload Identity Federation for one GitLab project and protected refs, `gcalm-deployer` service account limited to image push and rollout (`deploy/terraform/cicd.tf`).
- The release workflow fills in a release drafted in the GitHub UI.

- **Consumption** by business unit or GPS code on the observability page (active, share, unused, external; GPS codes outside the allowlist flagged): display only, no quota. A line opens the inventory filtered on it.
- Inventory by pages of 200 rows (every license reachable at 5,000+ seats) and GPS code filter.
- **Back-port with directory check** (parallel run with the previous tool): Google-only licenses adopted per line or with *Back-port all* (200 per click); directory unavailable = not back-ported; non-eligible / unknown users back-ported and flagged; `backported_at` recorded (inventory *Source → back-ported*), IAM bundle group joined, no e-mail; the user's progress panel shows the form steps as not done and the administrator validation.
- *Open deviations per day* split Google only / portal only, with back-ported licenses per day.
- GitLab CI hardening: `IMAGE_REGISTRY` selects the registry of every Docker Hub image (internal mirror), the Go build cache is kept per job type, and the *Continuous Integration* page gains hardening notes (pull policy, environment naming, Terraform plan / manual apply with a dedicated identity).
- **Deployer bound to one branch** (Terraform `deploy_branch`, empty by default = unchanged): the deployer service account trusts a single subject (`project_path:…:ref_type:branch:ref:<branch>`) instead of the whole project path; tag pipelines then no longer deploy (`GCP_DEPLOY_TAGS=false`). An existing, shared workload identity pool can be used with `wif_pool_name` / `wif_provider_name` (empty = dedicated pool, as before); `deploy_branch` is then required.
- **Maintenance pages**: `APP_MODE=maintenance` serves HTTP 503 + `Retry-After` and a self-contained page per host (portal, umbrella portal, generic) with `/healthz`, without database, secret or settings file.
- **Optional HTTPS load balancer** (Terraform `enable_load_balancer`, off by default): custom domain with managed certificate, Identity-Aware Proxy on the backend services only (IAP disabled on the Cloud Run service and ingress restricted to the load balancer in the same update), request logs on the backend services, `gcalm-maintenance` service with `maintenance_portal` / `maintenance_umbrella` switches. `IAP_AUDIENCE` accepts a comma-separated list; `scripts/rollout.sh` also updates the maintenance service when it exists.
- **Directory behind an OAuth2 gateway** (optional, off by default — `directory.auth.type: oauth2`): the HTTP directory client can obtain an OAuth2 client-credentials token (kept until shortly before its expiry, one token request shared by concurrent lookups, renewed once on a 401 of the directory; without `token_url` the static key is the bearer token), resolve the role code with a second call (`directory.role_code`), read list-shaped answers (numeric path segments, `lookup.exists_field`, `lookup.status_ok_values`) and keep found accounts in a bounded in-memory cache (`directory.cache.ttl`, default 0 = none). A token endpoint, network or role code call failure is "directory unavailable", never "account not found". The client secret comes from the variable named by `client_secret_env` (default `DIRECTORY_OAUTH_CLIENT_SECRET`), filled from the existing Secret Manager secret named by the Terraform variable `directory_oauth_client_secret`. See the *Enterprise Directory* wiki page.

### Fixed
- **The inventory filter *Unused for ≥ N days*, the *unused* counters of the consumption and the mass removal by criteria follow the purge rule**: they compared `COALESCE(last_usage_at, assigned_at)` and ignored the order switch date, so right after an order switch they listed — and *Remove all matching* removed — licenses the purge keeps. Last activity is now the latest of `assigned_at`, `migrated_at` and `last_usage_at`, as in the purge (which additionally reads the last usage Google reports at that moment).
- Flaky tests under the race detector on busy CI runners: realistic time budgets in the test environment (the timeout tests use hanging calls, not short budgets).
- *Publish wiki* no longer fails while the wiki repository does not exist: it warns and skips.

## [0.1.0-alpha.1] - 2026-10-12

First alpha: complete feature set, validated with the simulators (fake Google API, simulated enterprise directory) — **not yet run against the real Google APIs and directory**.

### Self-service
- Landing page showing the state of the user's license (active, buffer, waiting list, pending admin, rejected, new) with a numbered progress panel.
- Progressive request form: identity, training, duration (7 days → 1 year), usage questions from `policy.yaml`, enterprise directory validation, escalation to an administrator.
- Automatic approval: directory lookup → GPS code → GPS code in the allowlist managed by admins. External accounts (`*.ext@`) are never auto-approved.
- License, cloud roles and confirmation e-mail in under 10 seconds; Google timeouts go to a priority buffer retried every 7 minutes with the seat kept.
- Directory unavailable: the request stops with a clear message, the user tries again.

### Automation
- Waiting list served as soon as a seat is free (renewal > buffer > normal priority).
- Removal after 7 days without usage and at expiry.
- Subscription refresh every 3 hours: the newest subscription wins, licenses migrate (most recent users first when the pool shrinks, the others queued with their position by e-mail), deviations with Google tracked until resolved.
- Cloud roles (IAM bundle group) removed at every end of license and reconciled with the licenses every 3 hours.
- Monthly re-check of every license against the directory (assignment anniversary): data drift and "no longer eligible" flags.
- E-mail at every step change, with a journal.

### Administration and observability
- Approvals, waiting list, buffer, assign and atomic transfer, GPS codes allowlist, e-mail journal, audit.
- Observability: license flows and period waterfall, queue / buffer / deviation depth, external license ratio, directory drift, inventory with filters and mass removal, technical KPIs (directory load and availability, errors, response times, timeouts, Google calls).

### Platform
- Go 1.26, Cloud Run (portal behind IAP + worker), Cloud SQL for PostgreSQL 16, Cloud Scheduler, Secret Manager; Terraform for everything, including the least-privilege authorization of the portal.
- Versioned integration settings (`config/settings.yaml`), secrets only in Secret Manager.
- CI: lint, vulnerability scan, race-detector tests on PostgreSQL, Terraform validation, container image on GHCR, secret scan; GitHub release from this changelog on every version tag.

### Known limitations
- E-mail templates are mock-ups (corporate versions to come).
- Questions of the request form are placeholders (`config/policy.yaml`).
- Open points: see the *Open Questions* page of the wiki.

[0.1.0-alpha.1]: https://github.com/francoisgn/gcp-gca-lic-mgmt/releases/tag/v0.1.0-alpha.1
