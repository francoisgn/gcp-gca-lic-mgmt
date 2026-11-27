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

Creates: APIs, Artifact Registry, 3 service accounts, custom role + billing account bindings, group bindings on the Gemini project, Cloud SQL (PostgreSQL 16, PITR), secrets, Cloud Run `gcalm-web` (IAP) and one Cloud Run job per scheduled task (`gcalm-*`), IAP access for `portal_users`, Cloud Scheduler jobs, keyless CI/CD from GitLab when `gitlab_project_path` is set (`cicd.tf`), log-based metrics and alert policies.

## 4. Fill the secrets

```bash
printf '%s' "$DIRECTORY_KEY" | gcloud secrets versions add gcalm-directory-api-key --data-file=-
printf '%s' "$GITLAB_TOKEN"  | gcloud secrets versions add gcalm-tracker-token     --data-file=-
printf '%s' "$SMTP_PASSWORD" | gcloud secrets versions add gcalm-smtp-password     --data-file=-
gcloud run services update gcalm-web --region $REGION   # new revision: picks up the new secret versions
```

The Cloud Run jobs read `latest` at each execution: nothing to do for them.

The environment variable names (`DIRECTORY_API_KEY`, `GITLAB_TOKEN`, `SMTP_PASSWORD`) are the ones referenced by the `*_secret_env` keys of `config/settings.yaml` ([[Configuration]]).

## 5. First run checklist

- [ ] Open the portal: SSO through IAP, top bar counter shows `assigned / total`.
- [ ] Links of `config/policy.yaml` filled in for your organization (training, usage policy, guides): each one set shows up in the top bar, the landing page or the e-mails; a placeholder or non-`https` value stops the start ([[Configuration]]).
- [ ] Super admin → *Observability* → **Force subscription refresh**: the active order appears with its dates and seats.
- [ ] Existing licenses (assigned before the portal) appear as **GOOGLE_ONLY deviations** → *Back-port* them (or let them be removed by the 7-day rule).
- [ ] *Admin → GPS codes*: load the GPS codes allowed for automatic approval (otherwise every request is escalated).
- [ ] Request a license with a test account; check the group membership and the confirmation e-mail (*Admin → Notifications*).
- [ ] *Scheduled jobs* table: every job ran once (*Run now*).

## Upgrades
- **Application**: tag `vX.Y.Z` on the GitLab project → the pipeline builds the image and rolls it out to the service and every job (see [[Continuous Integration]]). By hand: `scripts/rollout.sh <image> <region>`. **Rollback** = roll out the previous image tag. Migrations run automatically at start-up (advisory lock, idempotent).
- **Infrastructure** (Terraform): `terraform plan` / `apply` by an administrator; Terraform ignores the image of the service and jobs after their creation, so an apply never rolls an image back.
- Roles / policy / settings changes = merge request + new image.
