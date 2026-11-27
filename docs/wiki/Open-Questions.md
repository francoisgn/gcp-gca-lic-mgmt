# Open questions and assumptions

The portal ships with assumptions that every adopter should review, and with design decisions that explain why it behaves the way it does. Nothing here is specific to one organization: confirm each open point with the people who own the business rules, the platform and security where you deploy it.

## Open — to decide when adopting the portal

| # | Topic | Shipped assumption | To decide |
|---|---|---|---|
| 1 | Step D questions | Placeholder questions (use case, IDE, project, justification) in `config/policy.yaml` | 🟠 The questions your organization wants to ask: edit `policy.yaml` (no code change). |
| 3 | Directory API | Configurable contract in `config/settings.yaml` (path, query parameter, bearer / header key or OAuth2 client credentials, field mapping, optional second call for the role code) — see [[Enterprise Directory]] | Endpoint, authentication and field names of your directory. Another authentication scheme (mTLS…) needs a code change. |
| 7 | Purge of never-used licenses | Same rule as for licenses no longer used: `unused_days` after the assignment (or after an order switch) | A longer grace period for a first use? |
| 10 | E-mail transport and templates | SMTP relay; generic templates | Sender address, relay settings; wording and visual identity (same file names and data fields — see [[Notifications]]). |
| 12 | Expiry reminder | None | E-mail N days before expiry? |
| 15 | External accounts | Identified by a suffix of the e-mail local part (`accounts.external_suffix`, shipped value `.external`) | The convention of your organization. Does your directory also flag externals (a field to use instead of, or on top of, the suffix)? |
| 16 | Directory re-check outcome | Flags only (*changed*, *no longer eligible*); administrators decide | Should a *no longer eligible* license be removed automatically after N days? Notify the user? |
| 17 | Drift reference | Site, business unit and role code compared with the values at assignment | Other fields to watch (manager, contract end date…)? |
| 18 | Re-check of admin-approved exceptions | Same rules: an external account approved by an administrator shows *no longer eligible* every month (a license *reserved by admin* is never flagged) | Exclude admin-approved exceptions from *no longer eligible*? |
| 20 | Command-line usage | Forbidden by policy (e-mail, training) | Cannot be enforced by IAM: the same license and role allow the Gemini CLI. Accept as a usage rule, or monitor? |

## Design decisions

| # | Topic | Decision |
|---|---|---|
| 2 | Eligibility rule | User e-mail → directory lookup → role code → **role code in the allowlist table** (managed by administrators in *Admin → Role codes*) ⇒ automatic approval. Otherwise rejected, escalation to an administrator possible. External accounts are never approved automatically. |
| 4 | Directory technical failure | **The process stops** with *"Enterprise directory unavailable"*; nothing is buffered, the user tries again. Failures are measured in the technical KPIs — *Enterprise directory — load & availability* shows user requests and the monthly re-check side by side, to see whether the directory holds the load. |
| 5 | Credentials bundle | Group bound to the two roles — not granted to everyone. Roles removed at every end of license and **reconciled every 3 hours** with the licenses, so they never accumulate. How to authorize the portal: [[Authorizing the Portal]]. |
| 6 | Renewal policy | Each new subscription makes the previous one inoperative: the **newest active subscription wins** as soon as it appears. Smaller pool: users kept **by most recent usage**; the others are queued first and told their position (#x) by e-mail. |
| 8 | Deviations self-healing | A deviation that disappears by itself (e.g. the console change was reverted) is closed as `SELF_HEALED` and leaves the dashboard. |
| 9 | Feedback tracker | GitLab or Jira, configured in `config/settings.yaml` (token in Secret Manager). |
| 11 | Escalation notification | Administrators (not super admins) receive an e-mail per escalation; the user receives a confirmation. See [[Notifications]]. |
| 13 | Language | English for the wiki, like the UI and the code. |
| 19 | Approval e-mails | One e-mail when the license is active right away, two (approved, then active) when the user has to wait. |
| 21 | Who decides on a non-eligible request | The administrators of `roles.yaml` only — no approval step by the requester's manager. |
| 22 | Quotas per division | **None**: one global waiting list. Consumption is **displayed** per business unit and per role code (*Observability → Consumption*), never enforced. |
| 23 | Directory refresh of license holders | **Monthly**, on the assignment anniversary (no daily refresh of every profile). |
| 24 | Scheduled jobs and delivery | Cloud Run jobs executed by Cloud Scheduler; delivery by CI/CD with Workload Identity Federation (no service account key) — see [[Continuous Integration]]. |
| 25 | Reporting / BI | **No BigQuery / Looker Studio.** Observability stays embedded in the portal. |
| 26 | Scope of administrators | Every administrator of `roles.yaml` sees every business unit; there is no per-business-unit administrator role. |
| 27 | Adopting licenses assigned outside the portal | Google is the truth: a license the portal does not know shows as a *Google only* deviation and is **back-ported** by an administrator — directory check first (technical failure = not back-ported), non-eligible / unknown users back-ported and flagged, `backported_at` recorded (inventory filter), no e-mail, the unused-days rule applies without exception. Dates come from the optional `external_grants` table when it is filled, otherwise from Google's assignment time. The read-only shadow mode lets the portal observe an existing license base before it writes anything. See [[Functional Specification]] and [[Deployment]]. |

## Ideas not implemented

Not scheduled; listed so that adopters know what the portal does not do.

| Idea | Why it may matter |
|---|---|
| Idle warning e-mail before the unused-days removal | fewer surprised users and repeated requests when many licenses are removed every day |
| Alert when few free seats remain (Cloud Monitoring) | the waiting list builds up quickly once the pool is exhausted |
| Other alerts (order change, refusals, drift between pool, database and group) | Cloud Monitoring rather than an in-app page |
| Exceptions registry (externals, technical accounts, permanent list) with owner, reason and review date | governance of non-standard licenses |
| Training completion checked in a learning platform | needs an API on that platform |
| More frequent license and group synchronisation; landing page reading the database only | the 3-hour refresh keeps the number of Google calls low |
| More directory profile fields (division, cost centre, employee type, manager) | consumption is shown by business unit and role code only (#22) |
