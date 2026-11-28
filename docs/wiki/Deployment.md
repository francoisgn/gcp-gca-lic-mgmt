# Deployment

Infrastructure as code: `deploy/terraform` (providers google / google-beta 8.x, validated with `terraform validate`).

## 1. Prerequisites (one-off, with the platform team)

| # | Action | Who |
|---|---|---|
| 1 | Project for the portal; project for Gemini (`gca_project_id`, can be the same) | platform |
| 2 | Gemini Code Assist subscription purchased; license pool in **manual** assignment mode | licensing owner |
| 3 | Rights to apply: Owner on the project, `roles/iam.organizationRoleAdmin` (custom role), Billing Account Administrator (IAM on the billing account) — what the portal receives and why: [[Authorizing the Portal]] | platform |
| 4 | IAM bundle group: either let Terraform create it (`create_gca_users_group = true`, `customer_id`) or create it in the Admin console and add the two portal service accounts as **managers** | Workspace admin |
| 5 | SMTP relay allowing the portal sender; GitLab (or Jira) technical account and token | Workspace admin / tooling |
| 6 | Enterprise directory endpoint, contract and API key | directory owner |
| 6b | `config/settings.yaml` filled (directory, tracker, mail — connection details only) through a pull request | portal team |
| 7 | Remote Terraform state bucket (`backend "gcs"` in `versions.tf`) | platform |

## 2. Build the image

Every merge on `master` and every `v*` tag publishes `ghcr.io/francoisgn/gcp-gca-lic-mgmt` (see [[Continuous Integration]]). Cloud Run pulls from Artifact Registry: either copy the image there, or build it directly:

```bash
REGION=europe-west1; PROJECT=my-gca-portal; VERSION=1.0.0
gcloud artifacts repositories create gcalm --repository-format=docker --location=$REGION   # or let Terraform do it
gcloud builds submit --tag $REGION-docker.pkg.dev/$PROJECT/gcalm/gcalm:$VERSION .
```

## 3. Apply

```bash
cd deploy/terraform
cp example.tfvars prod.tfvars     # edit (git-ignored)
terraform init
terraform apply -var-file=prod.tfvars -var image=$REGION-docker.pkg.dev/$PROJECT/gcalm/gcalm:$VERSION
```

Creates: APIs, Artifact Registry, 3 service accounts, custom role + billing account bindings, group bindings on the Gemini project, Cloud SQL (PostgreSQL 16, PITR), secrets, Cloud Run `gcalm-web` (IAP) and one Cloud Run job per scheduled task (`gcalm-*`), IAP access for `portal_users`, optionally the HTTPS load balancer and the maintenance service (`enable_load_balancer`, see below), Cloud Scheduler jobs, keyless CI/CD from GitLab when `gitlab_project_path` is set (`cicd.tf`), log-based metrics and alert policies.

## 4. Fill the secrets

```bash
printf '%s' "$DIRECTORY_KEY" | gcloud secrets versions add gcalm-directory-api-key --data-file=-
printf '%s' "$GITLAB_TOKEN"  | gcloud secrets versions add gcalm-tracker-token     --data-file=-
printf '%s' "$SMTP_PASSWORD" | gcloud secrets versions add gcalm-smtp-password     --data-file=-
gcloud run services update gcalm-web --region $REGION   # new revision: picks up the new secret versions
```

The Cloud Run jobs read `latest` at each execution: nothing to do for them.

The environment variable names (`DIRECTORY_API_KEY`, `GITLAB_TOKEN`, `SMTP_PASSWORD`) are the ones referenced by the `*_secret_env` keys of `config/settings.yaml` ([[Configuration]]).

Directory behind an OAuth2 gateway (optional): create the client secret **before** setting the Terraform variable `directory_oauth_client_secret` to its name — Terraform does not create it, it grants read access to the runtime service accounts and injects it as `DIRECTORY_OAUTH_CLIENT_SECRET` ([[Enterprise Directory]]).

## 5. First run checklist

- [ ] Open the portal: SSO through IAP, top bar counter shows `assigned / total`.
- [ ] Links of `config/policy.yaml` filled in for your organization (training, usage policy, guides): each one set shows up in the top bar, the landing page or the e-mails; a placeholder or non-`https` value stops the start ([[Configuration]]).
- [ ] Super admin → *Observability* → **Force subscription refresh**: the active order appears with its dates and seats.
- [ ] Existing licenses (assigned before the portal) appear as **GOOGLE_ONLY deviations** → *Back-port* them (or let them be removed by the 7-day rule).
- [ ] *Admin → Role codes*: load the role codes allowed for automatic approval (otherwise every request is escalated).
- [ ] Request a license with a test account; check the group membership and the confirmation e-mail (*Admin → Notifications*).
- [ ] *Scheduled jobs* table: every job ran once (*Run now*).

## Optional: parallel run in read-only shadow mode

To run the portal next to another tool that stays the only writer of the licenses, deploy it with:

```hcl
read_only_shadow = true # default false
```

The Cloud Run service and jobs get `GCP_READ_ONLY_SHADOW=true`: they read Google as usual, and every write (license assign / unassign, IAM bundle group membership) is logged, audited (`shadow_skip`) and skipped. Administrators see a *Shadow mode* banner. The IAM setup is unchanged (the write permissions are simply not used), so switching over is only `read_only_shadow = false` and `terraform apply` — after stopping the other tool and reviewing the purge summary and the open deviations ([[Runbook]]). What the portal does and does not do meanwhile: [[Functional Specification]], *Read-only shadow mode*.

## Optional: custom domain behind a load balancer

By default the portal is the Cloud Run URL with the built-in IAP (nothing to do). Set `enable_load_balancer = true` to publish it on your own domain through an external HTTPS load balancer (`deploy/terraform/lb.tf`):

```mermaid
flowchart LR
  U["Browser"] -->|"HTTPS, managed certificate"| FR["Forwarding rule<br/>global address"]
  FR --> UM{"URL map<br/>one path matcher per domain"}
  UM -->|"normal"| BW["Backend service gcalm-web<br/>IAP + request logs"]
  UM -->|"maintenance variable = true"| BM["Backend service gcalm-maintenance<br/>IAP + request logs"]
  BW --> W["Cloud Run gcalm-web<br/>ingress: internal + load balancer<br/>IAP off on the service"]
  BM --> M["Cloud Run gcalm-maintenance<br/>APP_MODE=maintenance<br/>no database, no secret, no role"]
```

| Variable | Default | Effect |
|---|---|---|
| `enable_load_balancer` | `false` | creates the address, one managed certificate per domain, URL map, proxies, serverless NEGs, backend services and the maintenance service |
| `lb_domain` | | host name of the portal (required with the load balancer); also the default `BASE_URL` |
| `lb_umbrella_domain` | | optional second host name on the same load balancer (an umbrella portal the license portal is published under) |
| `maintenance_portal` / `maintenance_umbrella` | `false` | route that domain to the maintenance pages |
| `maintenance_retry_after` | `1h` | `Retry-After` announced by the maintenance pages (`30m`, `2h`…) |

**Single IAP.** On this path Identity-Aware Proxy is enabled on the **backend services only**. The same Terraform update of the Cloud Run service disables its own IAP and restricts its ingress to *internal and load balancer*: the `run.app` URL is never public without IAP. Requests from inside Google Cloud (internal ingress) do not pass through the IAP of the backend services: Cloud Run IAM and the application's own validation of the IAP assertion cover them, see [[Security]], *Exposure*. Do not enable IAP on both layers: requests can then fail before they reach the application. The IAP service agent keeps `roles/run.invoker` on the services, `portal_users` receive `roles/iap.httpsResourceAccessor` on the backend services, and the app accepts both audiences (`IAP_AUDIENCE` = backend service, then Cloud Run service) so revisions overlap cleanly during the switch.

**Request logs.** Both backend services log every request (`log_config`, sample rate 1.0): *Logs Explorer* → `resource.type="http_load_balancer"`.

Switching an existing deployment:

1. `terraform apply` with `enable_load_balancer = true` and `lb_domain`. Terraform creates the load balancer first, then updates `gcalm-web` (the `run.app` URL stops answering at that moment).
2. Create the DNS `A` record of each domain to `terraform output load_balancer` → `ip_address`. The managed certificate becomes active once the record resolves (allow up to an hour): plan the switch accordingly, or lower the DNS TTL beforehand.
3. Open `https://<lb_domain>`: SSO, then the portal. `BASE_URL` (links in e-mails) follows `lb_domain` unless `base_url` is set.

**Certificates and domain changes.** Each domain has its own Google-managed certificate (`gcalm-lb-<hash of the domain>`), all attached to the HTTPS proxy. Adding `lb_umbrella_domain` to a running deployment only **adds** a certificate: the plan shows one certificate to create and the proxy updated in place, and `lb_domain` keeps being served by its active certificate while the new one is provisioned (create its DNS record right after the apply). Removing a domain removes its certificate only. Changing the name of a domain creates the certificate of the new name, which is served once provisioned; the other domain is not affected. A plan that **replaces the certificate of a domain you did not change** is not expected: stop and check before applying, the domain would be without a valid certificate during the provisioning (up to an hour). One known case: a deployment created with **both** domains from a revision earlier than this design holds a single certificate for the two; its first apply replaces it by two new ones — run it in a maintenance window, or first remove `lb_umbrella_domain` (apply), then add it back (apply).

### Maintenance pages

`gcalm-maintenance` is the same image started with `APP_MODE=maintenance`: every path answers **HTTP 503** with `Retry-After` and a self-contained page (portal page on `lb_domain`, umbrella page on `lb_umbrella_domain`, generic page on any other host); `/healthz` answers 200. It needs no database, no secret and no API: its service account has no role, it scales to zero (512Mi, CPU allocated during requests only) and stays behind IAP. `scripts/rollout.sh` keeps its image current.

Scheduled jobs are **not** stopped by the maintenance pages: pause the Cloud Scheduler jobs separately when the maintenance requires it (database operation, for instance).

| | Planned maintenance | Break-glass (incident) |
|---|---|---|
| Trigger | announced window | declared incident, the portal must be closed now |
| How | merge request setting `maintenance_portal = true` (and / or `maintenance_umbrella`) → `terraform plan` reviewed (only the URL map changes) → `terraform apply` | by hand on the URL map, see [[Runbook]]: export the URL map first (rollback artifact), a second person confirms the change |
| End | merge request setting the variable back to `false` → plan → apply | re-import the exported URL map, or apply Terraform |
| Trace | the merge requests | incident record + back-port to Terraform **the same day** (variable set to the state actually deployed, plan shows no difference) |

## Upgrades
- **Application**: tag `vX.Y.Z` on the GitLab project → the pipeline builds the image and rolls it out to the service and every job (see [[Continuous Integration]]). By hand: `scripts/rollout.sh <image> <region>` (also updates `gcalm-maintenance` when it exists). **Rollback** = roll out the previous image tag. Migrations run automatically at start-up (advisory lock, idempotent).
- **Infrastructure** (Terraform): `terraform plan` / `apply` by an administrator; Terraform ignores the image of the service and jobs after their creation, so an apply never rolls an image back.
- Roles / policy / settings changes = merge request + new image.
