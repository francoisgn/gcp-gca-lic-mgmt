# Scheduled jobs

Each job is a **Cloud Run job** `gcalm-<name>` running the portal image with `gcalm job <name>`. Cloud Scheduler executes it through the Cloud Run Admin API (`POST https://run.googleapis.com/v2/projects/…/jobs/gcalm-<name>:run`) with an OAuth token of the `gcalm-scheduler` service account — the only principal allowed to run the jobs. Each run takes a dedicated PostgreSQL advisory lock (no overlap, even with a *Run now* in progress) and is recorded in `job_runs` (visible in *Observability → Scheduled jobs*). A run in error exits non-zero: Cloud Run retries the execution once and the `gcalm/job_errors` log metric triggers an alert. Executions and their logs: *Cloud Run → Jobs → gcalm-<name>*.

Seats released by a job (purge, renewal) are served at once: the job runs the queue right after. *Run now* (super admin) executes the job inside the portal process. `APP_MODE=worker` (HTTP endpoints `POST /jobs/{name}`, OIDC-verified) remains available for platforms without Cloud Run jobs.

| Job | Schedule (time zone `TIMEZONE`) | What it does |
|---|---|---|
| `buffer-retry` | `*/7 * * * *` | Retries each pending buffer entry from its stage (credentials → license — Google timeouts only, a directory outage is never buffered); re-sends failed confirmation e-mails; abandons an entry after 30 attempts. |
| `queue` | `3-59/7 * * * *` | Serves the waiting list while seats are available (max 50 per run). Also triggered immediately after any release of seats (admin removal, purge, deviation fix). |
| `subscription-refresh` | `0 */3 * * *` | Lists the orders, stores every Gemini Code Assist order seen (subscriptions history: an ended or cancelled order keeps its last known seat count, name, offer and dates), **switches to the newest active subscription and migrates the licenses** (when the new pool is smaller: licenses reserved by admin first, oldest reservation first, then the most recent users; the others are queued with priority and told their position; reservations that exceed the pool are requeued ahead of everybody and listed in the audit), reconciles with Google (deviations; last usage copied to `last_usage_at`, only ever moved forward), **reconciles the IAM bundle group with the licenses** (removes roles left without a license, restores missing ones), stores daily seat counters. Super admins can run it from the UI (*Force subscription refresh*). |
| `purge` | `15 * * * *` | Removes expired licenses and licenses unused for 7 days, e-mails the users, serves the queue. Decides with the **database dates** (`expires_at`; last activity = latest of `assigned_at`, `migrated_at`, `last_usage_at` and the last usage Google reports at that moment) — Google's assignment time is never used. An order switch restarts the unused counter of every license (see [[Functional Specification]], *Purge dates*). **Licenses reserved by admin are never removed as unused**; their expiry still applies. The super-admin *re-date from external grants* replays this rule over 14 days before changing any date (see [[Functional Specification]]). |
| `directory-recheck` | `30 2 * * *` | Monthly re-check of active licenses against the enterprise directory (see below). Licenses reserved by admin are checked but never flagged. |
| `housekeeping` | `30 3 * * *` | Deletes technical KPIs older than 10 days, job history older than 30 days and the e-mail journal older than 90 days. |

Locally (`INPROCESS_SCHEDULER=true`) the same jobs run on tickers inside the process.

## Read-only shadow mode

With `GCP_READ_ONLY_SHADOW=true` every job still runs on its schedule and reads Google; the writes to Google are logged, audited (`shadow_skip`) and skipped, and a skipped write records no license change — only its audit entry (see [[Functional Specification]], *Read-only shadow mode*).

| Job | In shadow mode |
|---|---|
| `buffer-retry` | Retries nothing: the pending entries are kept as they are (request, attempts and reserved seat untouched) and retried once the mode is switched off — `entries=N map[SHADOW_KEPT:N] emails_resent=M (read-only shadow mode, N kept)`. Still re-sends failed e-mails. |
| `queue` | Serves nobody: `served=0 buffered=0 failed=0 (read-only shadow mode, N waiting)`. The waiting list is kept. |
| `subscription-refresh` | Lists and stores the orders, switches to the newest active order (database records moved with their dates, nobody assigned or requeued), records the deviations and the last usage, stores the seat counters. The IAM bundle group is compared, not changed: `iam_shadow_skipped=N`. |
| `purge` | Computes what is due, removes nothing, sends no e-mail: `expired=0 unused=0 failed=0 shadow_skipped=N`. |
| `directory-recheck`, `housekeeping` | Unchanged (no write to Google). |

## Monthly directory re-check

Goal: a license granted on a directory answer stays justified. Each active license is checked **once a month, on the anniversary day of its assignment** — so the load is spread over the month (~1/30 of the licenses per night).

| Rule | Detail |
|---|---|
| Due tonight | day of month of `assigned_at` = today (licenses assigned on the 29th–31st are checked on the last day of shorter months) |
| Catch-up | no successful check for 35 days (directory errors, missed nights) |
| Guards | never during the first 20 days of a license, never twice within 20 days |
| Volume | `policy.directory_recheck.max_per_run` (2000) per night, `concurrency` (4) parallel calls |

| Result | Meaning | Inventory |
|---|---|---|
| `OK` | same site / business unit / role code, still eligible | badge *ok* |
| `CHANGED` | site, business unit or role code differ from the values recorded at assignment | badge *changed* (fields in the tooltip), filter *Data changed* |
| `INELIGIBLE` | would not be auto-approved today: account KO or not found, external, role code missing / not in the allowlist, BU not allowed | badge *not eligible* (reason in the tooltip), filter *No longer eligible* |
| `ERROR` | directory timeout / 5xx — retried the next night (catch-up rule) | badge *check failed* |

**Nothing is removed automatically.** Administrators filter the inventory, then *Accept directory changes* (new values become the reference), *Re-check directory* on demand, or remove the licenses (mass removal). Licenses assigned by an admin without directory data adopt the first answer as their reference.

**Licenses reserved by admin** (*Assign / reserve*) are checked like the others — their directory values feed the inventory — but the result is always `OK`: neither `CHANGED` nor `INELIGIBLE`, including when the account is not found. An `ERROR` (directory down) is still recorded and retried.

Disable: `policy.directory_recheck.enabled: false`.
