# Runbook

| Symptom | Diagnosis | Action |
|---|---|---|
| 🔴 Top bar shows `— / —` "pool unavailable" | Google Procurement API unreachable or permission missing (`api_calls` outcome `HTTP_4XX` → permissions, `TIMEOUT`/`5XX` → Google side) | Check the custom role on the billing account and the quota project. The landing page degrades gracefully (database view + warning). |
| 🔴 *Inactive — no replacement found* on the subscription card | The current order ended and no new active order matches `GCA_ORDER_MATCH` / `GCA_ORDER_IDS` | Check the new order in the console; adjust the regex or the explicit IDs; *Force subscription refresh*. Licenses are migrated as soon as the new order is seen. |
| 🔴 New revision or job exits at start with `links.<key>: … is not an absolute https URL` / `… points to the placeholder domain …` | A link of `config/policy.yaml` is not an `https` URL or still holds a sample value (`example.com`, `example.org`, `example.net`) | Set the real URL or leave the link empty (nothing is displayed), then redeploy ([[Configuration]]). |
| 🟠 Buffer growing | Timeouts towards Google (*Technical KPIs → Timeouts*) | Usually transient: the job retries every 7 min. If it lasts, check the Google status. *Retry now* per entry from *Admin → Buffer*. |
| 🟠 Users see *"Enterprise directory unavailable"* | Directory down or slow (*Technical KPIs → Enterprise directory — load & availability*, *errors by type*) | Nothing is lost: users retry. Contact the directory owner; if the drop happens during the monthly re-check (02:30), lower `policy.directory_recheck.concurrency`. |
| 🟠 `iam_revoked` > 0 in the *subscription-refresh* summary | Members of the IAM bundle group without a license (failed revocation, member added by hand) were removed | Expected occasionally. Many at once: someone edits the group by hand — the group must be managed by the portal only. Details in the audit log (`credentials.reconcile`). |
| 🔴 Entries in *Abandoned after too many retries* | 30 failed attempts; the request is FAILED, its seat released | Fix the cause, then ask the user to submit again (or *Assign* from the admin page). |
| 🟠 Requests FAILED with `CREDENTIALS: HTTP 403` | The portal service account is not manager of the IAM bundle group | Add it as manager ([[Authorizing the Portal]]), then users resubmit. |
| 🔴 Deviations | GOOGLE_ONLY: license assigned outside the portal (console, another tool); DB_ONLY: license removed outside the portal | Resolve from *Observability → Deviations*: *Back-port* (or *Back-port all*) adopts Google-only licenses after a directory check. Avoid manual console changes: they bypass the rules. |
| 🟠 *"Enterprise directory unavailable"* for every user, with `directory: token request: HTTP 401 (invalid_client)` or similar in the logs | OAuth2 adapter: client secret rotated or wrong, token URL / scopes changed (*errors by type*: 4xx or error) | Add the new client secret as a new version of the secret named by `directory_oauth_client_secret`, then `gcloud run services update gcalm-web --region $REGION` (jobs read `latest`). Nothing is lost meanwhile: a failing token endpoint is never treated as "account not found". |
| 🟠 *Back-port all* reports *pending* | The enterprise directory did not answer for those users | Nothing was back-ported for them; click again later. |
| Parallel run with another license tool | — | Google is the truth: licenses unknown to the portal only show as *Google only* deviations (chart *Open deviations per day*); the portal never touches them until they are back-ported. Back-port when ready (per line or *Back-port all*), then filter the inventory on *Source → back-ported* + *Directory check → No longer eligible* to review the flagged ones. If another system knows when each license was granted, load these dates into `external_grants` **before** the back-port: the adopted licenses keep their real assignment and expiry dates instead of Google's (see [[Functional Specification]], *Purge dates*). Grants loaded or corrected **after** the back-port: super admin → *Observability → Re-date adopted licenses from external grants* → **Dry run**, read the counts and the 14-day purge projection (the *Next run* row shows the licenses the next purge would remove with the new dates, e.g. grants already expired), then **Apply**. Database only, audited as `license.redate`; a second dry run shows 0 changed. |
| Parallel run without any write to Google | — | Read-only shadow mode: `read_only_shadow = true` (Terraform) / `GCP_READ_ONLY_SHADOW=true`. Administrators see the *Shadow mode* banner. Compare: top bar counter and *Open deviations* with the other tool, `shadow_skipped=N` in the *purge* summary (what the portal would remove), `iam_shadow_skipped=N` in *subscription-refresh*, and the `shadow_skip` audit entries (*Admin → Decisions & audit*, or SQL below). Align the portal with *Back-port* (Google only) and *Close the record* (Portal only). **Switch**: stop the other tool, review the purge summary, the open deviations and the buffer, set the variable back to `false`, apply — the next job runs perform the writes. Details: [[Functional Specification]], *Read-only shadow mode*. |
| 🟠 Requests FAILED with `read-only shadow mode: write to Google skipped` | A user or an admin asked for a license while the portal is in shadow mode | Expected for a request **started during** the shadow mode: the portal does not assign yet, nothing was granted. Use the other tool; the user submits a new request after the switch. Requests that were already in the waiting list or in the buffer are not failed: they are kept and resume at the switch. |
| Buffer entries not moving, `buffer-retry` reports `SHADOW_KEPT`, *Retry now* refused | Read-only shadow mode: retrying needs a write to Google | Expected: the entries, their attempts and their reserved seats are kept and retried once the mode is switched off. A user served meanwhile by the other tool needs nothing: at the switch the retry finds the license in Google and only records it. |
| 🔴 Job failing (alert `gcalm/job_errors`) | *Observability → Scheduled jobs* shows the error; *Cloud Run → Jobs → gcalm-<name> → Executions* for the logs | Fix and *Run now* (or *Execute* the Cloud Run job). Jobs are idempotent (safe to re-run). |
| 🔴 Bad release | New image misbehaves | Roll the previous image back: re-run the `deploy` job of the previous tag, or `scripts/rollout.sh <previous image> <region>`. |
| Planned maintenance (load balancer exposure) | — | Merge request: `maintenance_portal = true` → `terraform plan` (only the URL map changes) → `apply`. Users get HTTP 503 + `Retry-After` and the maintenance page. Revert the variable to reopen. Details: [[Deployment]]. |
| 🔴 The portal must be closed immediately (incident, load balancer exposure) | — | *Break-glass maintenance* below. |
| 🔴 HTTP 500 with an empty body before the SSO (load balancer exposure) | IAP may be enabled both on the backend service and on the Cloud Run service | Keep IAP on the backend service only: `terraform apply` (it disables IAP on the service and restricts the ingress in one update). Do not re-enable IAP on the service from the console. |
| 🟠 Users complain about HTTP 429 | Rate limit per user | Raise `RATE_LIMIT_PER_MIN` / `RATE_LIMIT_BURST` if legitimate. |
| Need to free seats quickly | — | *Observability → Inventory*: chip *Unused for ≥ 7 days* (or 14 / 30) → *Remove all matching*. Released seats go to the waiting list automatically. |
| A business unit asks for its consumption | — | *Observability → Consumption* (by business unit or role code) → click its line: the inventory shows its licenses, page by page. |
| Give a license to a specific person when the pool is full | — | *Admin → Assign / reserve & transfer → Transfer* from a holder to the person (atomic; the queue cannot take the seat). The new license is reserved by admin. |
| Keep a license for someone who will not use it for a while (leave, pilot starting later) | It would be removed after `unused_days` | *Admin → Assign / reserve* with the e-mail and a duration, also when the person already holds a license: the license is then **reserved by admin** — never removed as unused, expiry extended if the duration goes further. It ends at its expiry or when an admin removes it. Review them with the inventory chip *Reserved by admin*. |
| 🟠 `admin reservations requeued: they exceed the new pool` in the logs of `subscription-refresh` | The new order has fewer seats than there are licenses reserved by admin | The newest reservations are at the head of the waiting list (audit `subscription.migrate`, `requeued_admin_reserved`). Free seats (remove reservations that are no longer needed) or buy seats. |
| Add / remove an admin | — | Pull request on `config/roles.yaml`, merge, deploy. |

## Break-glass maintenance (load balancer exposure)

For a declared incident only; the planned path is the Terraform variable. Two people: one acts, one confirms each command before it runs.

```bash
# 1. Rollback artifact first: export the URL map as it is and attach it to the incident.
gcloud compute url-maps export gcalm-lb --global --destination=url-map-before.yaml

# 2. Copy it, and in the path matcher of the domain ("portal", "umbrella")
#    replace defaultService …/backendServices/gcalm-web by …/backendServices/gcalm-maintenance.
cp url-map-before.yaml url-map-maintenance.yaml && "${EDITOR:-vi}" url-map-maintenance.yaml

# 3. Second person reviews `diff url-map-before.yaml url-map-maintenance.yaml`, then:
gcloud compute url-maps import gcalm-lb --global --source=url-map-maintenance.yaml

# Reopen: gcloud compute url-maps import gcalm-lb --global --source=url-map-before.yaml
```

- The change takes a few minutes to propagate; check in the request logs (`resource.type="http_load_balancer"`, backend `gcalm-maintenance`, status 503) or in a signed-in browser.
- **Back-port the same day**: set `maintenance_portal` / `maintenance_umbrella` to the deployed state in the tfvars (merge request); `terraform plan` must show no change on the URL map. Until then any `terraform apply` silently reopens the portal.
- The scheduled jobs keep running: pause them in Cloud Scheduler if the incident requires it, and resume them afterwards.

## Useful SQL (read-only)

```sql
-- requests stuck in flight (reservation older than 15 min, ignored by the seat accounting)
SELECT id, user_email, status, reserved_at FROM license_requests
 WHERE reserved_at < now() - interval '15 minutes' AND license_at IS NULL AND status <> 'BUFFERED';

-- licenses expiring this week
SELECT user_email, expires_at FROM license_assignments WHERE ended_at IS NULL AND expires_at < now() + interval '7 days';

-- read-only shadow mode: writes the portal would have sent to Google, last 24 hours
SELECT ts, target, details->>'op' AS op, jsonb_array_length(details->'users') AS users
  FROM audit_log WHERE action = 'shadow_skip' AND ts > now() - interval '24 hours' ORDER BY ts DESC;

-- subscriptions history (seats_last_known survives the end of an order)
SELECT id, state, cancelled, start_time, end_time, seats_last_known, seats_known_at, replaced_by
  FROM subscriptions ORDER BY start_time DESC NULLS LAST;

-- outbound errors of the last hour
SELECT target, operation, outcome, count(*) FROM api_calls WHERE ts > now() - interval '1 hour' AND outcome <> 'OK' GROUP BY 1,2,3;
```
