# GCA License Portal

[![CI](https://github.com/francoisgn/gcp-gca-lic-mgmt/actions/workflows/ci.yml/badge.svg)](https://github.com/francoisgn/gcp-gca-lic-mgmt/actions/workflows/ci.yml)
[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)](go.mod)
[![Buy Me a Coffee](https://img.shields.io/badge/Buy%20me%20a%20coffee-%E2%98%95-FFDD00?logo=buymeacoffee&logoColor=black)](https://buymeacoffee.com/francoisgn)
![CodeRabbit Pull Request Reviews](https://img.shields.io/coderabbit/prs/github/francoisgn/gcp-gca-lic-mgmt?utm_source=oss&utm_medium=github&utm_campaign=francoisgn%2Fgcp-gca-lic-mgmt&labelColor=171717&color=FF570A&link=https%3A%2F%2Fcoderabbit.ai&label=CodeRabbit+Reviews)

**Self-service portal to govern Gemini Code Assist Standard / Enterprise licenses in a Google Cloud organization**: eligible employees get a license in seconds, unused licenses go back to the pool automatically, administrators keep control and Google stays the source of truth.

> **Status: alpha** — `0.1.0-alpha.1` ([changelog](CHANGELOG.md)). Complete feature set validated with the simulators; not yet run against the real Google APIs and directory.

![Landing page of a user with an active license](docs/wiki/images/landing-active.png)

## Why

Gemini Code Assist seats are bought as a subscription with a fixed license pool, and assigned by hand in the Google Cloud console. That does not scale: requests pile up, seats stay with people who stopped using them, and nobody knows who is still eligible. This portal automates the whole loop on top of the official Cloud Commerce Consumer Procurement API:

1. An employee signs in with Google SSO and fills a short form.
2. The portal checks the enterprise directory. Eligible → the license and the IAM roles are granted on the spot. Not eligible → an administrator decides.
3. No free seat → waiting list. Google too slow → the request is buffered with its seat reserved and retried in the background. Directory unavailable → the user is asked to try again.
4. Licenses unused for 7 days, or past the requested duration, are removed and given to the next person waiting.

## Features

- **Self-service** — progressive request form (training, duration, usage details), automatic approval when the user's directory attribute (called *role code* in the UI) is in the allowlist. License, IAM roles and confirmation e-mail are delivered within a 10-second budget.
- **Fair pool** — waiting list when the pool is exhausted, buffer when Google times out (retried every 7 min, the seat stays reserved), removal after 7 days without usage or at expiry.
- **Admin control** — escalations (external `*.external@` accounts always go through an admin), approve / reject with history, manual assignment that reserves the license (*Assign / reserve*: kept when unused), atomic transfer, criteria-based mass removal, allowlist managed in the UI, audit log.
- **Continuous compliance** — monthly re-check of every license against the enterprise directory (assignment anniversary), drift and "no longer eligible" flags in the inventory.
- **Subscription lifecycle** — the newest subscription wins (checked every 3 h), licenses migrate with the most recent users first; deviations with Google are tracked until resolved; the IAM group is reconciled with the licenses so roles never accumulate.
- **Observability** — license flow waterfall, queue / buffer / deviation depth, external license ratio, directory errors and response times, e-mail journal.

| Request form | Admin approvals |
|---|---|
| ![Request form](docs/wiki/images/landing-request.png) | ![Admin approvals](docs/wiki/images/admin-approvals.png) |

More screens: [observability](docs/wiki/images/observability.png) · [mobile](docs/wiki/images/mobile.png).

## Try it in 1 minute (everything simulated)

Requires Docker with Compose. No Google Cloud account needed.

```bash
git clone https://github.com/francoisgn/gcp-gca-lic-mgmt && cd gcp-gca-lic-mgmt
docker compose up --build        # → http://localhost:8080
```

This starts PostgreSQL, the enterprise directory simulator and the portal with a fake Google API and 30 days of demo data. The **DEV** bar at the top switches identity (super admin, admin, users in every state) — the list is in [Local development](docs/wiki/Local-Development.md). E-mails are written to the container logs.

## Architecture

![Architecture](docs/architecture.svg)

- **One Go binary, one container image.** It runs as the Cloud Run service `gcalm-web` behind Identity-Aware Proxy, and as six Cloud Run jobs (`gcalm job <name>`) started by Cloud Scheduler: `buffer-retry`, `queue`, `subscription-refresh`, `purge`, `directory-recheck`, `housekeeping`.
- **State** in Cloud SQL for PostgreSQL 16; migrations are embedded and run at start-up.
- **Google side**: Cloud Commerce Consumer Procurement API (orders, license pool, assign / unassign) and Cloud Identity Groups API (the group that carries the Gemini IAM roles).
- **Your side**: an enterprise directory reachable over HTTP (path, authentication and field names are configurable), an SMTP relay for notifications, optionally GitLab or Jira for user feedback.
- **Delivery**: GitHub Actions runs lint, tests and publishes the image to GHCR. `.gitlab-ci.yml` deploys to Cloud Run without any key, through Workload Identity Federation.

No front-end build chain: server-rendered `html/template`, vanilla JavaScript, everything embedded in the binary. Details: [Architecture](docs/wiki/Architecture.md) · [Architecture decisions](docs/wiki/Architecture-Decisions.md) · [Scheduled jobs](docs/wiki/Scheduled-Jobs.md). Diagram source: [`docs/architecture.excalidraw`](docs/architecture.excalidraw) (open it on [excalidraw.com](https://excalidraw.com), export as SVG).

## Develop

Requires Go 1.26+ and Docker.

```bash
make db        # PostgreSQL (docker compose) + test database
make run       # portal on :8080 with demo data, fake Google API, simulated directory
make test      # unit tests only
make test-int  # unit + integration tests, race detector (needs `make db`)
make lint      # gofmt + go vet
```

`make help` lists the other targets. More in [Local development](docs/wiki/Local-Development.md) and [Testing](docs/wiki/Testing.md).

## Configure

Precedence: environment variable > YAML file > built-in default. Nothing secret is stored in git.

| File | Content |
|---|---|
| [`config/roles.yaml`](config/roles.yaml) | Super admins and admins (changed by pull request) |
| [`config/policy.yaml`](config/policy.yaml) | Business rules: durations, unused-days threshold, eligibility, notifications, form questions, links |
| [`config/settings.yaml`](config/settings.yaml) | Production integrations: directory, tracker, SMTP — connection details and the *names* of the secret variables |
| [`config/settings.dev.yaml`](config/settings.dev.yaml) | Local integrations (simulated / logged) |

Reference: [Configuration](docs/wiki/Configuration.md) · [Enterprise directory](docs/wiki/Enterprise-Directory.md).

## Deploy

Terraform in [`deploy/terraform`](deploy/terraform) creates the Cloud Run service and jobs, IAP access, Cloud SQL, Secret Manager secrets, Cloud Scheduler, service accounts, the custom license role, alerting and (optionally) keyless CI/CD from GitLab.

```bash
cd deploy/terraform
cp example.tfvars prod.tfvars     # edit (git-ignored)
terraform init
terraform apply -var-file=prod.tfvars
```

Read [Deployment](docs/wiki/Deployment.md) first: prerequisites, image build, secrets, first-run checklist. The rights the portal needs are in [Authorizing the portal](docs/wiki/Authorizing-the-Portal.md).

## Security model

- **Authentication**: Identity-Aware Proxy (Google SSO). The app verifies the signed IAP JWT and never trusts plain identity headers; the dev identity switcher is refused when `APP_ENV=prod`.
- **Authorization**: roles from `config/roles.yaml`, checked server-side on every page and API call.
- **Least privilege**: a custom role limited to seven license permissions on the billing account; users get the Gemini IAM roles through a group and lose them with the license.
- **Secrets**: Secret Manager → environment variables. No service account key: Cloud Run identities at runtime, Workload Identity Federation for delivery.
- **Web hardening**: CSRF protection, strict CSP, per-user rate limit, audit log of admin actions.

Full table: [Security](docs/wiki/Security.md). Report vulnerabilities privately: [SECURITY.md](SECURITY.md).

## Documentation

All documentation is versioned in [`docs/wiki/`](docs/wiki) and mirrored to the **[wiki](../../wiki)**: [functional specification](docs/wiki/Functional-Specification.md), [request lifecycle](docs/wiki/Request-Lifecycle.md), [notifications](docs/wiki/Notifications.md), [Google APIs and permissions](docs/wiki/Google-APIs-and-Permissions.md), [KPIs](docs/wiki/KPIs-and-Observability.md), [runbook](docs/wiki/Runbook.md), [CI](docs/wiki/Continuous-Integration.md), [open questions](docs/wiki/Open-Questions.md). Design language: [`DESIGN.md`](DESIGN.md).

## Contributing

Issues and pull requests are welcome. Run `make lint` and `make test-int` before opening a pull request.

## Support

If this project saves you time, you can [buy me a coffee ☕](https://buymeacoffee.com/francoisgn).

## License

[Apache License 2.0](LICENSE). Google, Google Cloud, Gemini and Gemini Code Assist are trademarks of Google LLC; this project is not affiliated with or endorsed by Google (see [NOTICE](NOTICE)).
