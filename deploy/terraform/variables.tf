variable "project_id" {
  description = "Project hosting the portal (Cloud Run, Cloud SQL, Scheduler)."
  type        = string
}

variable "region" {
  description = "Region of Cloud Run, Cloud SQL and Cloud Scheduler."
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
  description = "Time zone of the KPIs and of the scheduler."
  type        = string
  default     = "Europe/Paris"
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
