variable "project_id" {
  description = "Project hosting the portal (Cloud Run, Cloud SQL, Scheduler)."
  type        = string
}

variable "region" {
  description = "Region of Cloud Run, Cloud SQL and Cloud Scheduler (the default is only an example)."
  type        = string
  default     = "europe-west1"
}

variable "org_id" {
  description = "Organization ID (numeric), used for the license manager custom role."
  type        = string
}

variable "billing_account_id" {
  description = "Billing account holding the Gemini Code Assist orders (XXXXXX-XXXXXX-XXXXXX)."
  type        = string
}

variable "gca_project_id" {
  description = "Project where the Gemini for Google Cloud API is enabled and that users select in their IDE."
  type        = string
}

variable "gca_users_group_email" {
  description = "Google group carrying the IAM bundle (created if create_gca_users_group = true)."
  type        = string
}

variable "create_gca_users_group" {
  description = "Create the IAM bundle group with Cloud Identity (needs customer_id)."
  type        = bool
  default     = false
}

variable "customer_id" {
  description = "Cloud Identity customer ID (C0xxxxxxx), only when create_gca_users_group = true."
  type        = string
  default     = ""
}

variable "portal_users" {
  description = "Principals allowed through IAP (e.g. [\"domain:example.com\"] or a group)."
  type        = list(string)
}

variable "image" {
  description = "Container image (Artifact Registry) to deploy."
  type        = string
}

variable "base_url" {
  description = "Public URL of the portal (used in e-mails). Defaults to the Cloud Run URL."
  type        = string
  default     = ""
}

variable "db_tier" {
  description = "Cloud SQL machine tier."
  type        = string
  default     = "db-custom-1-3840"
}

variable "time_zone" {
  description = "Time zone (IANA name) of the KPIs and of the scheduler."
  type        = string
  default     = "UTC"
}

variable "alert_email" {
  description = "E-mail notified by the alerting policies."
  type        = string
}

variable "gitlab_project_path" {
  description = "GitLab project allowed to deploy without key (group/project). Empty: no CI/CD resources."
  type        = string
  default     = ""
}

variable "gitlab_url" {
  description = "GitLab instance URL, issuer of the CI/CD OIDC tokens (e.g. https://gitlab.example.com)."
  type        = string
  default     = "https://gitlab.com"
}

variable "gitlab_jwks_json" {
  description = "Public keys of the GitLab instance (content of <gitlab_url>/oauth/discovery/keys) when Google cannot reach it. Empty: Google fetches them."
  type        = string
  default     = ""
}

variable "read_only_shadow" {
  description = "Read-only shadow mode: the portal and its jobs run and read Google, but every write (license assign / unassign, IAM bundle group grant / revoke) is logged, audited and skipped. To run the portal next to another tool that stays the only writer, before switching over."
  type        = bool
  default     = false
}

variable "enable_load_balancer" {
  description = "Expose the portal through an external HTTPS load balancer (custom domain, IAP on the backend service only, request logs, maintenance pages) instead of the Cloud Run URL with built-in IAP."
  type        = bool
  default     = false
}

variable "lb_domain" {
  description = "Host name of the portal on the load balancer (e.g. gca-licenses.example.com). Required when enable_load_balancer = true; its DNS A record must point to the load balancer address."
  type        = string
  default     = ""
}

variable "lb_umbrella_domain" {
  description = "Optional second host name served by the same load balancer: the umbrella portal the license portal is published under. Empty: none."
  type        = string
  default     = ""
}

variable "maintenance_portal" {
  description = "Route lb_domain to the maintenance pages (HTTP 503 + Retry-After). Only with enable_load_balancer."
  type        = bool
  default     = false
}

variable "maintenance_umbrella" {
  description = "Route lb_umbrella_domain to the maintenance pages (HTTP 503 + Retry-After). Only with enable_load_balancer."
  type        = bool
  default     = false
}

variable "maintenance_retry_after" {
  description = "Retry-After announced by the maintenance pages, as a Go duration (e.g. 30m, 2h). Empty: 1h."
  type        = string
  default     = ""
}

variable "deploy_branch" {
  description = "Only pipelines of this branch may deploy (the deployer is bound to the subject project_path:<gitlab_project_path>:ref_type:branch:ref:<deploy_branch>); it must be a protected branch, e.g. main. Tag pipelines can then no longer deploy. Empty: every pipeline of the project accepted by the dedicated provider (protected branches and tags). Required with wif_pool_name."
  type        = string
  default     = ""
  validation {
    condition     = can(regex("^[^*[:space:]]*$", var.deploy_branch))
    error_message = "deploy_branch is one exact branch name (no wildcard, no space)."
  }
}

variable "wif_pool_name" {
  description = "Existing workload identity pool to use instead of creating a dedicated one, e.g. a pool shared by several projects: projects/PROJECT_NUMBER/locations/global/workloadIdentityPools/POOL_ID. Its provider must map google.subject to the GitLab id_token sub claim. Empty: a dedicated pool and provider are created."
  type        = string
  default     = ""
  validation {
    condition     = var.wif_pool_name == "" || can(regex("^projects/[0-9]+/locations/global/workloadIdentityPools/[a-z0-9-]+$", var.wif_pool_name))
    error_message = "wif_pool_name must look like projects/PROJECT_NUMBER/locations/global/workloadIdentityPools/POOL_ID."
  }
}

variable "wif_provider_name" {
  description = "Provider of the existing pool (wif_pool_name) trusting the GitLab instance: projects/PROJECT_NUMBER/locations/global/workloadIdentityPools/POOL_ID/providers/PROVIDER_ID. Only used for the GCP_WIF_PROVIDER CI variable (audience of the id_token)."
  type        = string
  default     = ""
  validation {
    condition     = var.wif_provider_name == "" || can(regex("^projects/[0-9]+/locations/global/workloadIdentityPools/[a-z0-9-]+/providers/[a-z0-9-]+$", var.wif_provider_name))
    error_message = "wif_provider_name must look like projects/PROJECT_NUMBER/locations/global/workloadIdentityPools/POOL_ID/providers/PROVIDER_ID."
  }
}

variable "directory_oauth_client_secret" {
  description = "Name of an existing Secret Manager secret of this project holding the client secret of the OAuth2 client-credentials grant that protects the enterprise directory (directory.auth.oauth2 in config/settings.yaml). The secret and its first version are created out-of-band, before this variable is set; the runtime service accounts get read access and the value is injected as DIRECTORY_OAUTH_CLIENT_SECRET. Empty: the directory is called with the static key only (gcalm-directory-api-key)."
  type        = string
  default     = ""
  validation {
    condition     = can(regex("^[A-Za-z0-9_-]{0,255}$", var.directory_oauth_client_secret))
    error_message = "directory_oauth_client_secret is a secret name (letters, digits, - and _), not a resource path and not a secret value."
  }
}
