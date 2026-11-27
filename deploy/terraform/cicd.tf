# =============================================================================
# Keyless CI/CD from GitLab — Workload Identity Federation.
#
# GitLab issues an OIDC token to each pipeline job; Google exchanges it for a
# short-lived token of the gcalm-deployer service account, only for pipelines
# of ONE GitLab project running on a protected branch or tag. No service
# account key exists anywhere.
#
# The deployer pushes images and rolls them out to Cloud Run; it cannot
# change the infrastructure (terraform apply stays a reviewed, manual step).
# Created only when var.gitlab_project_path is set.
#
# Pool: a dedicated pool and provider are created by default. An existing
# pool shared with other projects can be used instead (var.wif_pool_name,
# var.wif_provider_name): nothing is created in it.
#
# Who may deploy: by default every pipeline of the project accepted by the
# dedicated provider (protected branches and tags). With var.deploy_branch
# the deployer is bound to ONE subject — the pipelines of that branch only:
#   project_path:<group/project>:ref_type:branch:ref:<deploy_branch>
# Required with a shared pool, whose provider conditions are not managed
# here: a binding on the project path alone would let any ref the provider
# accepts deploy. Trade-off: tag pipelines can no longer deploy.
# =============================================================================

locals {
  cicd = var.gitlab_project_path != "" ? 1 : 0
  # Dedicated pool and provider: only when no existing pool is given.
  cicd_dedicated_pool = var.wif_pool_name == "" ? local.cicd : 0

  wif_pool     = var.wif_pool_name != "" ? var.wif_pool_name : try(google_iam_workload_identity_pool.gitlab[0].name, "")
  wif_provider = var.wif_pool_name != "" ? var.wif_provider_name : try(google_iam_workload_identity_pool_provider.gitlab[0].name, "")

  # One branch (GitLab id_token "sub", mapped to google.subject by the
  # provider) or, without deploy_branch, every pipeline of the project.
  deployer_subject   = "project_path:${var.gitlab_project_path}:ref_type:branch:ref:${var.deploy_branch}"
  deployer_principal = var.deploy_branch != "" ? "principal://iam.googleapis.com/${local.wif_pool}/subject/${local.deployer_subject}" : "principalSet://iam.googleapis.com/${local.wif_pool}/attribute.project_path/${var.gitlab_project_path}"
  # CI variable switching the tag deliveries off when only one branch may deploy.
  deployer_tags = var.deploy_branch != "" ? { GCP_DEPLOY_TAGS = "false" } : {}
}

resource "google_iam_workload_identity_pool" "gitlab" {
  count                     = local.cicd_dedicated_pool
  workload_identity_pool_id = "gitlab"
  display_name              = "GitLab CI/CD"
  description               = "Pipelines of ${var.gitlab_project_path}"
  depends_on                = [google_project_service.apis]
}

resource "google_iam_workload_identity_pool_provider" "gitlab" {
  count                              = local.cicd_dedicated_pool
  workload_identity_pool_id          = google_iam_workload_identity_pool.gitlab[0].workload_identity_pool_id
  workload_identity_pool_provider_id = "gitlab"
  display_name                       = "GitLab"
  attribute_mapping = {
    "google.subject"          = "assertion.sub" # project_path:<group/project>:ref_type:<branch|tag>:ref:<name>
    "attribute.project_path"  = "assertion.project_path"
    "attribute.ref"           = "assertion.ref"
    "attribute.ref_type"      = "assertion.ref_type"
    "attribute.ref_protected" = "assertion.ref_protected"
  }
  # Only this project, only protected branches and tags.
  attribute_condition = "assertion.project_path == \"${var.gitlab_project_path}\" && assertion.ref_protected == \"true\""
  oidc {
    issuer_uri = var.gitlab_url
    # Internal GitLab not reachable by Google: provide its public keys.
    jwks_json = var.gitlab_jwks_json != "" ? var.gitlab_jwks_json : null
  }
}

resource "google_service_account" "deployer" {
  count        = local.cicd
  account_id   = "gcalm-deployer"
  display_name = "GCA license portal — CI/CD deployer (GitLab, keyless)"
}

# GitLab pipelines of the project (of one branch with deploy_branch) may act
# as the deployer.
resource "google_service_account_iam_member" "gitlab_impersonates_deployer" {
  count              = local.cicd
  service_account_id = google_service_account.deployer[0].name
  role               = "roles/iam.workloadIdentityUser"
  member             = local.deployer_principal
  lifecycle {
    precondition {
      condition     = var.wif_pool_name == "" || (var.deploy_branch != "" && var.wif_provider_name != "")
      error_message = "With an existing pool (wif_pool_name), wif_provider_name and deploy_branch are required: the deployer must be bound to one branch subject."
    }
  }
}

# Push images to the portal repository only.
resource "google_artifact_registry_repository_iam_member" "deployer_pushes" {
  count      = local.cicd
  location   = google_artifact_registry_repository.images.location
  repository = google_artifact_registry_repository.images.name
  role       = "roles/artifactregistry.writer"
  member     = "serviceAccount:${google_service_account.deployer[0].email}"
}

# Roll new revisions out to the Cloud Run service and jobs.
resource "google_project_iam_member" "deployer_rolls_out" {
  count   = local.cicd
  project = var.project_id
  role    = "roles/run.developer"
  member  = "serviceAccount:${google_service_account.deployer[0].email}"
}

# Deploying a revision that runs as a service account requires "act as" it.
resource "google_service_account_iam_member" "deployer_acts_as_runtime" {
  for_each = local.cicd == 1 ? {
    web    = google_service_account.web.name
    worker = google_service_account.worker.name
  } : {}
  service_account_id = each.value
  role               = "roles/iam.serviceAccountUser"
  member             = "serviceAccount:${google_service_account.deployer[0].email}"
}
