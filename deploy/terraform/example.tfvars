# Copy to <env>.tfvars (git-ignored) and adapt.
project_id             = "my-gca-portal"
region                 = "europe-west1"
org_id                 = "123456789012"
billing_account_id     = "000000-000000-000000"
gca_project_id         = "my-gemini-project"
gca_users_group_email  = "gca-users@example.com"
create_gca_users_group = false
portal_users           = ["domain:example.com"]
image                  = "europe-west1-docker.pkg.dev/my-gca-portal/gcalm/gcalm:1.0.0"
alert_email            = "platform-team@example.com"
# Observe only, next to another tool that stays the only writer of the licenses (default false):
# read_only_shadow = true
# Directory, GitLab and SMTP endpoints: config/settings.yaml (versioned).
# Directory behind an OAuth2 gateway (optional): NAME of the existing secret holding the client secret.
# directory_oauth_client_secret = "gcalm-directory-oauth-client-secret"
# Keyless CI/CD from GitLab (optional): project allowed to deploy, instance URL.
gitlab_project_path = "platform/gca-license-portal"
gitlab_url          = "https://gitlab.example.com"
# Restrict deliveries to one protected branch (recommended; then tags no longer deploy):
# deploy_branch = "main"
# Existing pool shared with other projects, instead of a dedicated one (deploy_branch is then required):
# wif_pool_name     = "projects/123456789012/locations/global/workloadIdentityPools/gitlab"
# wif_provider_name = "projects/123456789012/locations/global/workloadIdentityPools/gitlab/providers/gitlab"
# Custom domain behind an external HTTPS load balancer (optional; default: Cloud Run URL with built-in IAP).
# enable_load_balancer = true
# lb_domain            = "gca-licenses.example.com"
# maintenance_portal   = false # true: the domain serves the maintenance pages
