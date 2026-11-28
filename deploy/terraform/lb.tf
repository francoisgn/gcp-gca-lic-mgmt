# =============================================================================
# Optional exposure through an external HTTPS load balancer
# (var.enable_load_balancer, off by default: Cloud Run with its built-in IAP).
#
#   users ─▶ global HTTPS load balancer ─▶ URL map ─┬─▶ backend "gcalm-web"         ─▶ Cloud Run gcalm-web
#            (custom domain, managed cert)          └─▶ backend "gcalm-maintenance" ─▶ Cloud Run gcalm-maintenance
#
# Single IAP: Identity-Aware Proxy is enabled on the backend services ONLY.
# On this path run.tf disables IAP on the Cloud Run service and restricts its
# ingress to "internal and load balancer" in the same resource update, so the
# run.app URL is never reachable from the Internet without IAP. Internal
# requests do not pass through this IAP: Cloud Run IAM (run.invoker for the
# IAP service agent only) and the application's validation of the IAP
# assertion cover them. Never enable IAP on both layers: requests can then
# fail before they reach the application.
#
# Maintenance: a second Cloud Run service runs the same image with
# APP_MODE=maintenance (HTTP 503 + Retry-After, no database, no secret, a
# service account without any role). var.maintenance_portal and
# var.maintenance_umbrella point the path matcher of a domain to it.
# =============================================================================

locals {
  lb       = var.enable_load_balancer
  lb_count = local.lb ? 1 : 0

  # Host names served by the load balancer, each with its own path matcher
  # and maintenance switch. The umbrella domain is optional.
  lb_all_hosts = {
    portal   = { domain = var.lb_domain, maintenance = var.maintenance_portal }
    umbrella = { domain = var.lb_umbrella_domain, maintenance = var.maintenance_umbrella }
  }
  lb_hosts   = { for name, host in local.lb_all_hosts : name => host if local.lb && host.domain != "" }
  lb_domains = [for name in sort(keys(local.lb_hosts)) : local.lb_hosts[name].domain]

  maintenance_name = "gcalm-maintenance"
  # Empty values are not passed to the container.
  maintenance_all_env = {
    APP_MODE                   = "maintenance"
    MAINTENANCE_PORTAL_HOSTS   = var.lb_domain
    MAINTENANCE_UMBRELLA_HOSTS = var.lb_umbrella_domain
    MAINTENANCE_RETRY_AFTER    = var.maintenance_retry_after
  }
  maintenance_env = { for name, value in local.maintenance_all_env : name => value if value != "" }

  # Audience of the IAP assertion: the backend service on the load balancer
  # path, the Cloud Run service otherwise. On the load balancer path the app
  # also accepts the Cloud Run audience, so the revisions overlap cleanly
  # while IAP moves from one layer to the other.
  run_iap_audience = "/projects/${data.google_project.portal.number}/locations/${var.region}/services/${local.web_name}"
  iap_audience     = local.lb ? "/projects/${data.google_project.portal.number}/global/backendServices/${google_compute_backend_service.web[0].generated_id},${local.run_iap_audience}" : local.run_iap_audience

  iap_service_agent = "serviceAccount:service-${data.google_project.portal.number}@gcp-sa-iap.iam.gserviceaccount.com"
}

# --- Maintenance service ------------------------------------------------------

# No role at all: the maintenance pages need no Google API, no database and
# no secret.
resource "google_service_account" "maintenance" {
  count        = local.lb_count
  account_id   = "gcalm-maintenance"
  display_name = "GCA license portal — maintenance pages (no role)"
}

resource "google_cloud_run_v2_service" "maintenance" {
  count               = local.lb_count
  name                = local.maintenance_name
  location            = var.region
  ingress             = "INGRESS_TRAFFIC_INTERNAL_LOAD_BALANCER"
  deletion_protection = false # stateless

  template {
    service_account = google_service_account.maintenance[0].email
    scaling {
      min_instance_count = 0
      max_instance_count = 2
    }
    containers {
      image = var.image
      ports {
        container_port = 8080
      }
      resources {
        # Request-based billing (CPU only during requests), scales to zero.
        limits   = { cpu = "1", memory = "512Mi" }
        cpu_idle = true
      }
      dynamic "env" {
        for_each = local.maintenance_env
        content {
          name  = env.key
          value = env.value
        }
      }
      startup_probe {
        http_get {
          path = "/healthz"
        }
      }
    }
  }
  # As for the portal: later images are rolled out by scripts/rollout.sh.
  lifecycle {
    ignore_changes = [template[0].containers[0].image, client, client_version]
  }
  depends_on = [google_project_service.apis]
}

# IAP (on the backend service) invokes the maintenance service.
resource "google_cloud_run_v2_service_iam_member" "maintenance_iap_invoker" {
  count    = local.lb_count
  name     = google_cloud_run_v2_service.maintenance[0].name
  location = var.region
  role     = "roles/run.invoker"
  member   = local.iap_service_agent
}

# The CI/CD deployer rolls the image of the maintenance service out as well.
resource "google_service_account_iam_member" "deployer_acts_as_maintenance" {
  count              = local.lb ? local.cicd : 0
  service_account_id = google_service_account.maintenance[0].name
  role               = "roles/iam.serviceAccountUser"
  member             = "serviceAccount:${google_service_account.deployer[0].email}"
}

# --- Backends -----------------------------------------------------------------

# The portal endpoint group refers to the service by name (not by resource):
# the portal service itself needs the backend service ID (IAP audience).
resource "google_compute_region_network_endpoint_group" "web" {
  count                 = local.lb_count
  name                  = local.web_name
  region                = var.region
  network_endpoint_type = "SERVERLESS"
  cloud_run {
    service = local.web_name
  }
  depends_on = [google_project_service.apis]
}

resource "google_compute_region_network_endpoint_group" "maintenance" {
  count                 = local.lb_count
  name                  = local.maintenance_name
  region                = var.region
  network_endpoint_type = "SERVERLESS"
  cloud_run {
    service = google_cloud_run_v2_service.maintenance[0].name
  }
}

resource "google_compute_backend_service" "web" {
  count                 = local.lb_count
  name                  = local.web_name
  description           = "GCA license portal"
  load_balancing_scheme = "EXTERNAL_MANAGED"
  backend {
    group = google_compute_region_network_endpoint_group.web[0].id
  }
  # The only IAP of the path (Google-managed OAuth client).
  iap {
    enabled = true
  }
  # Every request is logged (resource type http_load_balancer).
  log_config {
    enable      = true
    sample_rate = 1.0
  }
}

resource "google_compute_backend_service" "maintenance" {
  count                 = local.lb_count
  name                  = local.maintenance_name
  description           = "GCA license portal — maintenance pages"
  load_balancing_scheme = "EXTERNAL_MANAGED"
  backend {
    group = google_compute_region_network_endpoint_group.maintenance[0].id
  }
  # Maintenance pages stay behind the SSO as well.
  iap {
    enabled = true
  }
  log_config {
    enable      = true
    sample_rate = 1.0
  }
}

# Who may reach the portal (and its maintenance pages) through IAP.
resource "google_iap_web_backend_service_iam_member" "portal_users" {
  for_each            = { for pair in setproduct(local.lb ? ["web", "maintenance"] : [], var.portal_users) : "${pair[0]}-${pair[1]}" => { backend = pair[0], member = pair[1] } }
  project             = var.project_id
  web_backend_service = each.value.backend == "web" ? google_compute_backend_service.web[0].name : google_compute_backend_service.maintenance[0].name
  role                = "roles/iap.httpsResourceAccessor"
  member              = each.value.member
}

# --- Front end ----------------------------------------------------------------

resource "google_compute_global_address" "lb" {
  count      = local.lb_count
  name       = "gcalm-lb"
  depends_on = [google_project_service.apis]
}

# Google-managed certificates: ONE PER DOMAIN, all attached to the HTTPS
# proxy. Adding, changing or removing a domain therefore never touches the
# certificate that serves another one: with a single certificate for all the
# domains, adding the umbrella domain replaced it, and the proxy served a
# certificate still being provisioned (HTTPS down on the existing domain until
# then; create_before_destroy does not help, the proxy follows the new one).
# The name follows the domain so that a changed domain creates its new
# certificate before the old one is released.
resource "google_compute_managed_ssl_certificate" "lb" {
  for_each = { for name, host in local.lb_hosts : name => host.domain }
  name     = "gcalm-lb-${substr(sha1(each.value), 0, 8)}"
  managed {
    domains = [each.value]
  }
  lifecycle {
    create_before_destroy = true
  }
  depends_on = [google_project_service.apis]
}

# The certificate of a deployment created with the portal domain alone keeps
# its name and its address: nothing to do, nothing replaced.
moved {
  from = google_compute_managed_ssl_certificate.lb[0]
  to   = google_compute_managed_ssl_certificate.lb["portal"]
}

resource "google_compute_url_map" "lb" {
  count           = local.lb_count
  name            = "gcalm-lb"
  description     = "GCA license portal — one path matcher per domain; maintenance_* variables switch a domain to the maintenance pages"
  default_service = google_compute_backend_service.web[0].id

  dynamic "host_rule" {
    for_each = local.lb_hosts
    content {
      hosts        = [host_rule.value.domain]
      path_matcher = host_rule.key
    }
  }
  dynamic "path_matcher" {
    for_each = local.lb_hosts
    content {
      name            = path_matcher.key
      default_service = path_matcher.value.maintenance ? google_compute_backend_service.maintenance[0].id : google_compute_backend_service.web[0].id
    }
  }
}

resource "google_compute_target_https_proxy" "lb" {
  count            = local.lb_count
  name             = "gcalm-lb"
  url_map          = google_compute_url_map.lb[0].id
  ssl_certificates = [for name in sort(keys(local.lb_hosts)) : google_compute_managed_ssl_certificate.lb[name].id]

  lifecycle {
    precondition {
      condition     = var.lb_domain != ""
      error_message = "lb_domain is required when enable_load_balancer = true."
    }
    precondition {
      condition     = var.lb_umbrella_domain != var.lb_domain
      error_message = "lb_umbrella_domain must differ from lb_domain (leave it empty when there is no umbrella domain)."
    }
  }
}

resource "google_compute_global_forwarding_rule" "https" {
  count                 = local.lb_count
  name                  = "gcalm-lb-https"
  load_balancing_scheme = "EXTERNAL_MANAGED"
  ip_address            = google_compute_global_address.lb[0].id
  port_range            = "443"
  target                = google_compute_target_https_proxy.lb[0].id
}

# Plain HTTP only redirects to HTTPS.
resource "google_compute_url_map" "http_redirect" {
  count = local.lb_count
  name  = "gcalm-lb-http-redirect"
  default_url_redirect {
    https_redirect = true
    strip_query    = false
  }
  depends_on = [google_project_service.apis]
}

resource "google_compute_target_http_proxy" "http_redirect" {
  count   = local.lb_count
  name    = "gcalm-lb-http-redirect"
  url_map = google_compute_url_map.http_redirect[0].id
}

resource "google_compute_global_forwarding_rule" "http" {
  count                 = local.lb_count
  name                  = "gcalm-lb-http"
  load_balancing_scheme = "EXTERNAL_MANAGED"
  ip_address            = google_compute_global_address.lb[0].id
  port_range            = "80"
  target                = google_compute_target_http_proxy.http_redirect[0].id
}
