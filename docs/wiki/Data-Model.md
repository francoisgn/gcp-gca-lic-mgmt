# Data model

PostgreSQL 16, migrations embedded in the binary (`internal/store/migrations`, applied at start-up under an advisory lock). E-mails are stored lower-cased; timestamps are `TIMESTAMPTZ`.

```
subscriptions 1──* license_assignments *──1 license_requests 1──* queue_entries
                                                       └────────1──* buffer_entries
deviations (user, subscription, kind)     api_calls (10 days)     daily_stats (per day)
feedback     audit_log     job_runs     schema_migrations
allowed_role_codes (admin-managed allowlist)     notifications (e-mail journal)
```

| Table | Purpose | Key invariants |
|---|---|---|
| `subscriptions` | every Gemini Code Assist order seen in Google, kept as the **subscriptions history**: state, window, seats at the last refresh (`seats_total`, `seats_available`), **`seats_last_known`** / `seats_known_at` (last pool size read while the order was usable — kept when the pool reads 0), `cancelled`, successor (`replaced_by`) | one `is_current` row; rows are never deleted |
| `license_requests` | one row per form submission / admin assignment / rollover re-queue: answers, directory result, escalation (division, entity, project, **`esc_reason`** — mandatory for new escalations, `NULL` before migration `0007` — and comment), decision, fulfilment timestamps, **seat reservation** (`reserved_at`: a seat held while the request is in flight or buffered), **`admin_reservation`** (unrelated: the license of this request will be recorded as reserved by admin — manual assignment, transfer target, reservation requeued by a rollover) | one open request per user |
| `license_assignments` | licenses granted by the portal: source (`AUTO`, `ADMIN`, `RECONCILED`), **`assigned_by`** (the administrator who provided the license — manual assignment, transfer target, approval, back-port — on every path, empty for automatic assignments), duration, expiry, last usage, directory attributes at assignment (site, BU, role code), end reason; **monthly re-check**: `dir_checked_at`, `dir_check_result` (`OK` / `CHANGED` / `INELIGIBLE` / `ERROR`), `dir_check_error`, current directory values (`dir_current_*`), `drift_fields[]`, `drift_detected_at`, `ineligible_reason`; **`backported_at`**: when a Google-only license was adopted (back-port); **admin reservation**: `admin_reserved` (ends only at its expiry or by an administrator removal — excluded from the unused purge and from the re-check flags), `admin_reserved_by`, `admin_reserved_at` | one active assignment per user |
| `queue_entries` | waiting list (priority, enqueue time, outcome) | one waiting entry per user |
| `buffer_entries` | timed-out operations (stage, attempts, last error) | one pending entry per user |
| `deviations` | differences with Google (`GOOGLE_ONLY`, `DB_ONLY`) and their resolution | one open deviation per (user, subscription, kind) |
| `api_calls` | every outbound call: target, operation, context (UX / JOB / ADMIN), duration, outcome | purged after 10 days |
| `daily_stats` | page views per day, seats total / assigned per day | — |
| `feedback` | user feedback and tracker key | — |
| `audit_log` | admin and system actions | — |
| `job_runs` | scheduled job executions | purged after 30 days |
| `allowed_role_codes` | role codes approved automatically (code, description, added by / at) — managed in *Admin → Role codes* | code stored lower-case, 8 hex characters |
| `notifications` | every e-mail attempt: event, recipient, subject, text body, status (`SENT` / `FAILED` / `DISABLED`), error, request | purged after 90 days |
| `external_grants` | optional reference data, **empty by default**: dates of a license as granted by another system (`user_email`, `assigned_at`, `expires_at`, `duration`, `imported_at`). Read by the back-port to date the adopted license (see [[Functional Specification]], *Purge dates*) and by the super-admin re-date, which gives the licenses already adopted the dates of their grant (*Re-date from external grants*). Filled by a deployment-specific importer (`store.UpsertExternalGrant`, or plain SQL); the portal never writes it | one row per user, e-mail lower-case, `expires_at > assigned_at`, `duration` is a duration code (`7d`, `3M`, `1Y`…) |

Migrations: `0001` (initial schema), `0002` (seat reservation), `0003` (role-code allowlist, directory re-check, notification journal), `0004` (back-port), `0005` (external grants), `0006` (subscription history), `0007` (escalation reason), `0008` (assigned-by backfill), `0009` (admin reservation), `0010` (role-code naming: the allowlist table and the role-code columns were renamed) — files in `internal/store/migrations`, applied once each in lexical order and tracked by file name.

History-based KPIs (flows, queue / buffer / deviation depth per day) are **recomputed from timestamps** (`assigned_at`, `ended_at`, `enqueued_at`, `left_at`, `created_at`, `resolved_at`, `detected_at`), so a missed job never creates a hole in the charts.
