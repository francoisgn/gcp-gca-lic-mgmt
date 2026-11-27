output "portal_url" {
  value = google_cloud_run_v2_service.web.uri
}

output "load_balancer" {
  description = "Load balancer exposure (null unless enable_load_balancer): address for the DNS A records, domains, URL map and backend services."
  value = local.lb ? {
    ip_address          = google_compute_global_address.lb[0].address
    domains             = local.lb_domains
    url_map             = google_compute_url_map.lb[0].name
    portal_backend      = google_compute_backend_service.web[0].name
    maintenance_backend = google_compute_backend_service.maintenance[0].name
    maintenance_service = google_cloud_run_v2_service.maintenance[0].name
    maintenance_domains = [for name in sort(keys(local.lb_hosts)) : local.lb_hosts[name].domain if local.lb_hosts[name].maintenance]
  } : null
}

output "jobs" {
  description = "Cloud Run jobs executed by Cloud Scheduler."
  value       = [for j in google_cloud_run_v2_job.jobs : j.name]
}

output "artifact_registry" {
  value = "${var.region}-docker.pkg.dev/${var.project_id}/${google_artifact_registry_repository.images.repository_id}"
}

output "service_accounts" {
  value = {
    web       = google_service_account.web.email
    worker    = google_service_account.worker.email
    scheduler = google_service_account.scheduler.email
  }
}

output "secrets_to_fill" {
  description = "Secrets whose value must be added manually (gcloud secrets versions add)."
  value       = ["gcalm-directory-api-key", "gcalm-tracker-token", "gcalm-smtp-password"]
}

output "gitlab_ci_variables" {
  description = "CI/CD variables to set in the GitLab project (Settings → CI/CD → Variables). None is secret."
  value = local.cicd == 1 ? {
    GCP_PROJECT_ID   = var.project_id
    GCP_REGION       = var.region
    GCP_WIF_PROVIDER = google_iam_workload_identity_pool_provider.gitlab[0].name
    GCP_DEPLOYER_SA  = google_service_account.deployer[0].email
  } : null
}
