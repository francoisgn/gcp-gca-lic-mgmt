# Functional specification

UI language: **English only**. Every page shows the top bar: logo, navigation (*My license*, *Feedback*; *Admin* and *Observability* for admins), **pool counter** `assigned / total` (Google counters, visible to everyone) and the user. Two optional entries open external guides in a new tab when their link is set in `policy.yaml` (`links`): **Help** (user guide, everyone) and **Admin guide** (admins only). An empty link shows no entry — see [[Configuration]].

## 1. Landing page

![Request form](images/landing-request.png)

Layout: **left panel = progress** (steps 1 → 9), **centre = subscription**. The form sections carry the same numbers as the progress panel. The user is identified by Google SSO (IAP).

### Progress steps

| # | Spec ref | Step | Turns green when | Other states |
|---|---|---|---|---|
| 1 | a | Identity | "This is me" clicked (e-mail from SSO) | — |
| 2 | b | Gemini Code Assist training | "Yes, I completed it" | 🔴 "Not yet" → link to the training (when `links.training` is set), process blocked |
| 3 | c | Duration | 7 days · 1 month · 3 months · 6 months · 1 year | — |
| 4 | d | Usage details | every question valid (questions from `policy.yaml`, each answer unlocks the next) | — |
| 5 | W | Directory validation | account OK + eligible role code | 🔴 functional KO · 🟠 directory unavailable (the process stops, the user tries again — not buffered) |
| 6 | W1 | Admin validation | approved | ⚪ grey when not needed · 🔵 waiting · 🔴 rejected |
| 7 | X | Cloud credentials | IAM bundle granted | 🟠 timeout → buffer |
| 8 | Y | License assignment | license assigned in Google | 🔵 waiting list · 🟠 timeout → buffer |
| 9 | Z | Confirmation e-mail | e-mail sent | 🟠 will be retried |

### States of the centre frame

| State | Shown when | Content |
|---|---|---|
| 🟢 **Active** | Google lists the user in the pool | Since · Until (+ relative) · Last usage · Removal date if unused · reminder of the 7-day rule · VS Code set-up · usage rules (CLI forbidden). All steps green. For a license **reserved by admin**, *Reserved by <admin>* replaces the removal date and the 7-day reminder (see [Admin reservation](#admin-reservation-assign--reserve)). |
| 🟠 **Buffer** | a pending buffer entry exists | Date of buffering, pending step, retries, **position x / n**, mention *priority assignment*, "come back in ~10 minutes". The failing step is orange on the left. |
| 🔵 **Case 0.1 — pending admin** | escalated request waiting | State, **greyed read-only form** with the previous answers and the escalation reason, records counter (*n requests · m rejected*), list of admins (not super admins), previous rejections if any. |
| 🔴 **Case 0.2 — rejected** | last request rejected | Rejections counter, table of rejected requests (10 per page): request date, escalation input (with the reason given by the user, *Not provided* for older requests), rejection date / admin, reason. Button *"I think this is not legitimate — submit a new request"* reopens the form (pre-filled). |
| 🔵 **Case 1 — waiting list** | request validated, pool exhausted | "Pool exhausted", request date, queue date, **position #x of n**, *Leave the waiting list*. |
| 🔴 **Directory KO** | functional KO of the directory check, not yet escalated or withdrawn | Reason + *Escalate* / *Withdraw*. |
| **Case 2 — new** | none of the above | If no seat (Google available − reservations ≤ 0): **red box on faded red background** "Pool exhausted — you will join the waiting list at position #X", then the standard process. |

*Case 0.1 — pending admin*: the escalated request, read-only, while an administrator decides.

![Request waiting for an administrator](images/landing-pending-admin.png)

When the user has no active license, a **Previous licenses** table shows each former license (from, to, duration, end reason: *Unused*, *Expired*, *Admin removal*, *Removed outside the portal*, *Subscription ended*).

### Standard process

1. Steps 1 → 4 in the browser (no server call). Server-side validation is repeated on submission.
2. **Step 5** — `POST /api/request/directory`: the request is stored as a draft and the directory is called (5 s).
   - ✅ OK → site, business unit, masked role code; the answers are frozen.
   - 🔴 functional KO (account KO, no / invalid role code, role code not in the allowlist, unknown account, **external account**) → *Withdraw* or *Escalate*. Escalation (**step 6**) asks for division, entity, project, a **reason** (mandatory, 10 to 1000 characters once trimmed, counted in characters; checked in the browser and again by the server, which is the only rule for a direct `POST /api/request/{id}/escalate`) and an optional comment, then lists the admins to contact. The reason is stored with the request (`esc_reason`), shown to the administrators (approval card and e-mail) and kept in the user's history; escalations sent before it became mandatory display *Not provided*.
   - 🟠 technical KO (timeout, 5xx, network; with the optional OAuth2 adapter also a token endpoint or role code call failure — see [[Enterprise Directory]]) → **the process stops**: message *"Enterprise directory unavailable — try again in a few minutes"*, nothing is buffered or reserved, the button stays available. The failure is recorded in the technical KPIs.
3. **Steps 7 · 8 · 9** (one form section, badge *7–9*) — `POST /api/request/{id}/submit` with a loading animation; **10 s budget**:
   - seat available → credentials, license, e-mail → 🟢 *Your license is active*;
   - pool exhausted → 🔵 *You are #x in the waiting list* (+ e-mail);
   - Google too slow → 🟠 buffer, *come back in ~10 minutes* (the seat stays reserved).

### Confirmation e-mail (step 9)
Request date, assignment date, planned end · how to set up Gemini Code Assist in VS Code (extension, sign-in, project) · **command-line usage forbidden (Gemini CLI or any terminal / agent tool)** · link to the company AI usage training · reminder of the 7-day rule · footer pointing to the user guide. Each link appears only when it is set in `policy.yaml`.

## 2. Automatic rules

| Rule | Detail |
|---|---|
| Auto-approval | User e-mail → directory lookup → role code → **role code in the allowlist table** (Admin → Role codes) ⇒ approved. Also required: internal account, training ✓, directory account status `OK`, role code format (`policy.eligibility`), business unit allowed (optional list). Otherwise: functional KO, escalation to an administrator possible. |
| External accounts | Recognised by a configurable suffix of the e-mail local part (`policy.accounts.external_suffix`, shipped value `.external`: `name.external@domain`; empty = no external accounts) → **never auto-approved**: functional KO *"External accounts are never approved automatically"*, escalation possible, an admin decides. |
| Monthly directory re-check | Every active license is re-checked against the directory once a month (assignment anniversary, nightly job). Site / BU / role code changes → flag **Data changed**; would no longer be auto-approved → flag **No longer eligible**. Nothing is removed automatically. A license reserved by admin is never flagged (result *ok*). See [[Scheduled Jobs]]. |
| Unused license | No usage for `unused_days` (7) → removed (*Unused*). Last activity = latest of the database assignment date, the subscription migration date, the last usage stored in the database and Google `recentUsageTime` (refreshed by Google within 24 h). **An order switch restarts the counter of every license** (accepted edge case, see [Purge dates](#purge-dates)). **A license reserved by admin is never removed as unused.** |
| Expiry | Database expiry date (`expires_at`) reached → removed (*Expired*), reserved by admin or not. The date is set once, when the license is recorded (assignment + requested duration; back-port: see below), and is never recomputed from Google. |
| Queue | Served by priority (admin reservation that lost its seat in a rollover 15 > subscription rollover 10 > buffer 5 > normal 0) then FIFO, as soon as a seat is released (event) and every 7 min (job). |
| Buffer | Google timeouts only (credentials, license). Retried every 7 min, before the queue; abandoned after 30 attempts (request FAILED, visible to admins). A directory outage is not buffered: the request stops. |
| Subscription | Refreshed every 3 h (+ button for super admins). Each new subscription makes the previous one inoperative: **as soon as a newer active subscription appears** (or the current one becomes inactive), licenses are migrated to it. If the new pool is smaller, the licenses **reserved by admin are kept first** (oldest reservation first), then the users **by most recent usage** (never-used licenses last); the others go first in the queue (priority) and receive an e-mail with their position. If the reservations alone exceed the new pool, the newest ones are requeued ahead of everybody else and listed in the audit entry `subscription.migrate` (`requeued_admin_reserved`); served again, they are reservations of the same administrator. |
| Cloud roles | Removed at every end of license; reconciled with the licenses every 3 h (see [[Google APIs and Permissions]]). |

### Purge dates

**The database is the source of truth of the dates.** The purge (see [[Scheduled Jobs]]) decides with the dates stored in `license_assignments`; Google only contributes the last usage. Reason: when an order (subscription) is replaced, Google re-assigns every license in the new order — its `assignTime` becomes the switch date and its `recentUsageTime` is empty until the user works again — so Google's dates cannot tell how long a user has held a license.

| Date | Source | Used for |
|---|---|---|
| `assigned_at` | set when the license is recorded: the assignment time (portal), or the back-port dates below. Never changed by a refresh or an order switch | start of the unused counter, monthly re-check anniversary |
| `expires_at` | set at the same time: `assigned_at` + requested duration (portal), or the back-port dates below. Never changed afterwards | *Expired* |
| `migrated_at` | date of the last order switch that moved the license to a new pool | counts as activity (*Unused*) |
| `last_usage_at` | Google `recentUsageTime`, copied by the subscription refresh, which only moves it forward (an empty or older value from Google never erases it) | *Unused* |
| Google `recentUsageTime` | read live by the purge, to catch a usage more recent than the last refresh | *Unused* |

Dates of a **back-ported** license, first source available:

| `dates_source` | When | `assigned_at` | `expires_at` | Duration |
|---|---|---|---|---|
| `external` | the user has a row in `external_grants` | from the grant | from the grant | from the grant |
| `google` | no grant, Google reports an assignment time | Google `assignTime` | back-port time + default duration | default |
| `default` | no grant, no usable Google assignment time | back-port time | back-port time + default duration | default |

**External grants** (`external_grants`: `user_email`, `assigned_at`, `expires_at`, `duration`) are optional reference data for deployments that know, from another system, when each license was really granted — typically when adopting licenses after an order switch, where Google's `assignTime` only shows the switch date. The portal never writes this table: a deployment-specific importer fills it (see [[Data Model]]). **Empty table (the default) = this source is skipped**, back-port behaves as before. A grant whose expiry is already passed is honoured: the license is adopted, then removed as *Expired* by the next purge. Grants imported or corrected **after** the back-port are applied with the [re-date](#re-date-from-external-grants) (super admins).

**Accepted edge case — order switch.** The switch date counts as activity: *an order switch restarts the unused counter of every license, because the last usage reported by Google does not survive the switch; without this rule, active users would be removed in bulk right after a switch.* A license that is really unused is therefore removed `unused_days` after the switch at the latest. Expiry dates are not affected by a switch.

### Read-only shadow mode

`GCP_READ_ONLY_SHADOW=true` (Terraform `read_only_shadow`, **off by default**) runs the portal next to another tool that stays the only writer of the license pool and of the IAM bundle group: to compare what the portal sees and would do with what the other tool does, before switching over. Every page and every job runs and **reads** Google as usual; every **write** to Google — license assign / unassign, IAM bundle group grant / revoke — is refused at the boundary of the Google clients, whoever the caller is, with a log line (`shadow mode: write to Google skipped`) and an audit entry `shadow_skip` (actor `system`, target = order or *IAM bundle group*, details `op` and `users`). Administrators see a **Shadow mode** banner on every page.

```mermaid
flowchart LR
  P[Portal pages and jobs] -->|reads: orders, pool, licensed users, group members| G[(Google)]
  P -->|writes: assign, unassign, grant, revoke| S{Shadow mode?}
  S -->|no| G
  S -->|yes| K[Skipped: log line + audit entry shadow_skip]
  O[Other tool, the only writer] -->|assign, unassign, group| G
  G -->|reconciliation every 3 h: deviations| D[(Portal database)]
  A[Administrator] -->|back-port, close the record| D
```

**One rule keeps the database coherent: a skipped write never records the action it stands for.** No license is recorded as assigned, none is closed as removed, and no e-mail announces an action that did not happen. The license records therefore keep describing Google: they only move through the reconciliation (deviations), the back-port and *Close the record*, which write to the database alone. Nothing can loop or act in bulk — a job that would have written simply reports the same would-be action at its next run.

| Situation | In shadow mode |
|---|---|
| A user submits a request, an admin assigns or approves **during** the shadow mode | The steps run up to the first write, then the request ends as **failed** with an explicit message (*the portal runs in read-only shadow mode… nothing was granted and your request is closed*). No seat stays reserved, no license is recorded, nothing is buffered or queued for a retry. A request that finds the pool full is queued as usual. |
| Request already **in the buffer** when the mode is switched on (Google timeout before the parallel run) | **Kept, not retried**: the request stays *buffered* with its buffer entry, its number of attempts and its reserved seat exactly as they were; `buffer-retry` reports `SHADOW_KEPT` and *Retry now* is refused with a message. The retries resume once the mode is switched off. |
| Waiting list (`queue` job) | **Kept, not served**: the job reports `read-only shadow mode, N waiting`. The list is served once the mode is switched off. |
| Purge | Computes the expired and unused licenses as usual, removes nothing, sends no e-mail; its summary ends with `shadow_skipped=N` — the number of licenses the portal would have removed, to compare with the other tool. The same licenses are reported again every hour until the other tool removes them. |
| Admin removal, mass removal, transfer | Refused per user (*read-only shadow mode: license kept*); the database record stays active. |
| *Assign / reserve* on a current holder | **Works**: it only writes the reservation and the expiry to the database, Google is not called. |
| License assigned by the other tool | *Google only* deviation → **Back-port** works (database only; the IAM bundle grant is skipped). |
| License removed by the other tool | *Portal only* deviation → **Close the record** works (database only). *Remove from Google* and *Assign again* are refused with a message. |
| Order switch | The portal switches to the new order and the database records follow it **with their dates untouched**; nobody is assigned, requeued or notified, even when the new pool is smaller. Users the other tool has not moved yet are *Portal only* deviations, self-healed as it catches up; the ones it never moves stay open for an administrator to close. As for any order switch, the unused counter restarts (see [Purge dates](#purge-dates)). |
| IAM bundle group reconciliation | Reports `iam_shadow_skipped=N` (members it would remove or add) and changes nothing. |
| E-mails | Those that follow a write (license active, removed, requeued) are not sent, since the write does not happen. The others are (directory KO, escalation to administrators, rejection): set `MAIL_MODE=log` to silence them all during the parallel run. |

**What a skipped write does leave in the database.** Two things, and nothing else: (1) one audit entry `shadow_skip` per skipped write (per batch for the jobs); (2) for a request **started during** the shadow mode, the end of that request as *failed*, with the reason `read-only shadow mode: write to Google skipped`. Work that was already waiting — the waiting list and the buffer — is never ended by the mode: the `queue` and `buffer-retry` jobs do not resume it, so they skip no write and add no audit entry.

**Why a new request ends as failed** rather than waiting for the switch. The alternatives keep an open request that nobody serves during a parallel run of unknown length: in the waiting list it would announce a position and an exhausted pool that are not true, and the switch would then assign licenses in bulk to users who meanwhile got theirs from the other tool or no longer need one; in the buffer it would hold a seat and be retried every few minutes for nothing. A failed request is closed, explicit for the user and the administrators (history, runbook), holds nothing, and the user submits a new one after the switch — with a fresh directory validation.

Limits to know: the `shadow_skip` entries of the recurring jobs repeat at every run (one entry per batch, with the list of users: hourly for the purge, every 3 hours for the group), and a request made in the portal during the shadow period ends as failed — users keep using the other tool until the switch. An escalation approved during the period ends the same way: leave the escalations pending (or reject them) until the switch. A request kept in the buffer holds its seat during the whole period: the seat is not offered to the waiting list, and the user is not reported as a *Google only* deviation if the other tool serves them meanwhile. Switching the mode off needs no data migration: the next runs of the jobs perform the writes that were being skipped (purge of what is due, queue served, buffer retried, group aligned) — review the purge summary, the open deviations and the buffer (*Admin → Buffer*) first.

## 3. Administration (admins and super admins)

![Admin](images/admin-approvals.png)

| Tab | Actions |
|---|---|
| Approvals | Directory answer, escalation details (division · entity · project, **Reason**, comment), form answers → **Approve** (assign or queue) / **Reject** (reason mandatory, kept in the user's history, e-mail sent). A card never shows an empty error block: the directory reason when there is one, otherwise a neutral notice — *No directory answer recorded*, or *Imported* when the request did not come from the form (`origin` ≠ `FORM`). Missing escalation details or form answers read *Not provided* |
| Waiting list | Position, waiting since, priority → remove a user |
| Buffer | Stage, attempts, last error → **Retry now**; abandoned entries |
| Assign / reserve & transfer | **Assign / reserve** a license for an e-mail (source admin, reserved by admin — see below) · **Transfer** a license from A to B atomically (A ends with *Admin removal*, B's license is reserved by admin; refused when B already holds a license) |
| Role codes | Allowlist of role codes approved automatically: add one or several codes (comma / space / new line separated, 8 hex characters) with a description, remove a code (existing licenses are kept and flagged by the next directory re-check). Shows the number of active licenses per code. Audited. |
| Notifications | Journal of the e-mails sent (event, recipient, status SENT / FAILED / DISABLED), *View* shows the text. See [[Notifications]]. |
| Decisions & audit | Last decisions and the audit log of every admin / system action |

### Admin reservation (Assign / reserve)

An administrator who assigns a license by hand sets it aside for someone: a pilot, a returning colleague, a user who must not lose the seat during a quiet period. Such a license is **reserved by admin** (`license_assignments.admin_reserved`, with `admin_reserved_by` / `admin_reserved_at`).

> Not to be confused with the **seat reservation** of a request (`license_requests.reserved_at`, *n reserved (in flight or buffered)* on the admin page): that one holds a seat for the seconds or minutes a request takes to be fulfilled. An admin reservation is a lasting property of a license.

| Topic | Rule |
|---|---|
| How a license becomes reserved | **Assign / reserve** (new license, also when it is served later by the waiting list or the buffer), the **target of a transfer**, or **Assign / reserve on a user who already holds a license**. |
| Assign / reserve on a current holder | No error and **no call to Google**: the license is flagged and its expiry becomes `max(current expiry, now + chosen duration)` — **never shortened**; when the expiry is extended, the duration of the license becomes the chosen one. Assignment date, source and *assigned-by* are unchanged. Audit `license.reserve` (duration, expiry before / after, `extended`), e-mail `license_reserved`. A current holder is a user with an active license in the portal; a license Google holds but the portal does not know must be back-ported first. Reserving again (same or another administrator) updates *reserved by* and can only extend. |
| What ends it | **Only** its expiry (`expires_at`, purge *Expired*) or an administrator: removal of the selection, mass removal by criteria, source of a transfer (*Admin removal*), or closing a *Portal only* deviation. |
| Unused purge | **Excluded**: never removed for lack of usage, whatever the dates. |
| Inventory filter *Unused for ≥ N days*, unused counters, mass removal on that filter | **Excluded**: a reservation is never unused, so *Remove all matching* on the unused filter cannot sweep it. Any other criterion (e-mail, site, expiry…) selects it like any license: the confirmation dialog says so. |
| Monthly directory re-check | Never flagged *Data changed* or *No longer eligible*: the administrator decided for that user. The directory values are still read (inventory columns), the result is *ok*. Reserving a flagged license clears its flags. |
| Subscription rollover to a smaller pool | Kept first, oldest reservation first; see *Subscription* in [Automatic rules](#2-automatic-rules). |
| Transfer | The target's license is reserved by the administrator who transfers. **A current holder cannot be the target**: the transfer is refused with a message pointing to *Assign / reserve*. |
| Where it shows | Inventory: badge **Reserved by admin** (hover: who and when) and filter chip *Reserved by admin*; observability: tile **Reserved by admin** (count and share of active licenses); user page: **Reserved by <admin>** instead of the removal date; confirmation e-mail: the reservation replaces the 7-day rule. |
| Shadow mode | Reserving a current holder works (database only); assigning a new user needs a write and ends as failed, like any assignment. |

**Assigned-by.** Every license provided by an administrator records who provided it (`license_assignments.assigned_by`), whatever the path:

| Path | `assigned_by` |
|---|---|
| Manual assignment (*Assign / reserve*, new license) | the administrator who assigns |
| Transfer | the administrator who transfers, on the license of the target |
| Approval of an escalation | the administrator who approves |
| Back-port of a Google-only license | the administrator who back-ports |
| Any of the first three finished later by a job — waiting list served once a seat is free, buffer retried after a Google timeout (including *Retry now* by another administrator) | the administrator who approved or assigned, read from the decision of the request |
| Automatic assignment (form + directory), whoever retries it | empty |

It is displayed in the inventory (*by <admin>*); the decision itself stays in *Latest decisions* (column *By*) and in the audit log (`request.approve`, `license.assign`, `license.transfer`, `deviation.backport` with their actor). A license requeued by a subscription rollover is a new automatic assignment when it is served again — except an admin reservation, which stays a reservation provided by the same administrator. *Assign / reserve* on a current holder does not change `assigned_by`: the reserving administrator is `admin_reserved_by`.

## 4. Observability (admins)

See [[KPIs and Observability]]. Includes:
- **Consumption** per business unit or role code (display only, no quota); a line opens the inventory filtered on it.
- The **inventory** of assigned licenses, **by pages of 200 rows**: filter chips (site, business unit, source, **account: internal / external**, **directory check: data changed / no longer eligible / check failed / never checked**, **reserved by admin**, unused ≥ 7/14/30 days — the [purge rule](#purge-dates) on the database dates: latest of the assignment date, the order switch date and the stored last usage, so a license the purge keeps after an order switch is not listed, and never a license reserved by admin —, expiring within 7/30 days), role-code filter, e-mail search, selection, **Remove selected** (current page) and **Remove all matching** (every page — mass removal by criteria, refused if the matching count changed since the preview). Under the *Source* badge, **by <admin>** names the administrator who provided the license (see *Assigned-by* below); automatic assignments show nothing.

Directory column: badge of the last monthly re-check (hover = changed fields, reason or error). Actions on the selection: **Re-check directory** (now, instead of waiting for the anniversary) and **Accept directory changes** (the current directory values become the reference, flag cleared).

**Deviations and back-port.** A license assigned in Google but unknown to the portal (assigned in the console or by another tool) is a *Google only* deviation. *Back-port* (per line, or **Back-port all** — 200 per click) adopts it:

| Step | Rule |
|---|---|
| Enterprise directory check | first. Technical failure → nothing is back-ported, the deviation stays open (try again). Unknown account, external, role code outside the allowlist, status KO → back-ported **and flagged** *not eligible* (inventory filter *Directory check*), administrators decide. |
| Record | source *back-ported* (`RECONCILED`), `backported_at`, site / BU / role code from the directory, Google's last usage kept: the **7-day usage rule applies at once, no exception**. Dates from the best known source (see [Purge dates](#purge-dates)): the user's **external grant** if there is one, otherwise Google's assignment time with expiry = default duration from the back-port. The source is written to the audit log (`deviation.backport`, detail `dates_source`). |
| IAM bundle group | the user joins it (best effort, the 3-hourly reconciliation catches up). |
| User | **no e-mail**. The progress panel shows the path: form steps not done (red), directory result, *Admin validation — back-ported by an administrator*, credentials and license done. |

Inventory: chip *Source → back-ported* (date of the back-port under the badge). Observability: *Open deviations per day* split *Google only* / *Portal only*, and back-ported licenses per day.

**Subscriptions history.** Every Gemini Code Assist order seen on the billing account is stored (table `subscriptions`) and listed: order ID and name, state (*Active*, *Inactive*, *Cancelled* when every line item is cancelled in Google), start and end, seats, successor order (*Replaced by*). The data comes from the Procurement API listing used to detect the orders — nothing is configured per order. Once an order is ended or cancelled its pool reads 0: the history keeps the **last seat count read while the order was active** (shown as *last known* with its date), as well as the name, offer and dates Google no longer returns. An order stored once stays in the history even if it stops being detected (detection settings narrowed afterwards): it is then listed as inactive and never used for assignments.

Super admins additionally get: **Force subscription refresh**, **Run now** on each job, **Re-date adopted licenses from external grants** (below), and (fake mode only) the simulation panel.

### Re-date from external grants

A back-ported license takes the dates of the user's external grant only if the grant is known at the back-port (see [Purge dates](#purge-dates)). When the grants are imported or corrected afterwards, the licenses already adopted keep the dates they were given — usually Google's assignment time. *Observability → Re-date adopted licenses from external grants* (super admins only) brings them back in line: `assigned_at`, `expires_at` and `duration` of the license become the ones of the grant. Nothing else is touched (last usage, rollover date, reservation, directory data).

**Scope.** The *eligible* licenses are the active licenses **created by a back-port** (`backported_at` set) that are **not reserved by an administrator**. Licenses obtained through the portal have their own, known dates; a reservation carries an expiry chosen by an administrator, which is never shortened — both are left as they are, whatever their grant.

| Count | Meaning |
|---|---|
| Changed | eligible, the user has a grant, and the assignment date, the expiry date or the duration of the license differs from it |
| Unchanged | eligible, the user has a grant, and the license already carries its dates and duration (back-ported after the import, or already re-dated) |
| Without grant | eligible, no row in `external_grants` for the user: the license keeps its dates |
| Reserved by admin | adopted but reserved: not eligible, shown for information |

```mermaid
flowchart LR
  D[Dry run<br/>reads only] --> R[Counts, changed licenses,<br/>14-day purge projection]
  R -->|Apply + confirmation| A{Same number of<br/>changes as confirmed?}
  A -->|no| X[Refused, nothing written:<br/>run the dry run again]
  A -->|yes| W[One transaction:<br/>dates written + audit license.redate]
  W --> D
```

**Dry run — the default.** The button, and a plain call to `POST /api/super/redate`, only read: they return the counts, the changed licenses (the first 50, the ones the next purge would remove first) and the purge projection. With an **empty `external_grants` table** (the default) the dry run says that there is nothing to re-date and offers nothing to apply.

**Purge projection (14 days).** For every active license — adopted or not — the projection replays the hourly purge with **exactly its rule** (see *Unused license* and *Purge dates*), once with the dates as they are and once with the new dates, in the **worst case: nobody uses their license from now on**. The last usage is the one stored in the database (`last_usage_at`); the live value the real purge also reads from Google can only keep a license longer. Licenses reserved by admin are never counted as unused; their expiry applies.

| Row | Purge runs it covers | A license due at… |
|---|---|---|
| *Next run* (day 0) | a purge running at the time of the dry run `T` | `T` or before — e.g. **a grant whose expiry is already passed: *Expired* on day 0 with the new dates** |
| *Day d* (1 to 14) | the hourly runs after `T + (d − 1) × 24 h`, up to and including `T + d × 24 h` | exactly `T + d × 24 h` is in day *d*; any later, in day *d + 1* (after day 14: outside the projection) |

A license is counted **once**, on the day of the first run that removes it and with the reason of that run (*Expired* when both rules are met at the same run, as the purge does): a license removed on day 0 does not appear again on the following days. The days are 24-hour windows from the dry run, not calendar days.

**Apply.** A separate, confirmed step (`POST /api/super/redate/apply` with `expected` = the number of changed licenses shown by the dry run). The changes are **computed again from the current data**, under a lock of the adopted licenses, never taken from the dry run; when their number differs from `expected`, nothing is written and the dry run must be run again. One transaction; the portal database only — **no call to Google, no e-mail** — so it also works in read-only shadow mode. **Idempotent**: a second apply changes 0 license. Audit entry `license.redate` (actor: the super admin) with the counts and, for every changed license, the user and the old and new `[assigned_at, expires_at, duration]`; above 500 licenses the detail is spread over several entries (`part` / `parts`) of bounded size.

The re-date removes no license itself: the next purge applies the new dates, and e-mails the users it removes as usual. Read the *Next run* row and the warning above the projection before applying.

## 5. Feedback

Every user can send an improvement idea, a problem or a question. It becomes a Jira (or GitLab) work item created by a technical account; the SSO e-mail of the requester is attached automatically.

## 6. Roles

| Role | Source | Rights |
|---|---|---|
| User | anyone allowed through IAP | own license, feedback |
| Admin | `config/roles.yaml` → `admins` | + admin page, observability, inventory, deviations — every business unit |
| Super admin | `config/roles.yaml` → `super_admins` | + force refresh, run jobs, re-date from external grants, simulation (dev) |
