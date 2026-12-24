<p align="center">
  <img src="docs/assets/header.png" width="100%" alt="GCA License Portal banner: an isometric desk where three employees, drawn as pawns, stand before a beige 1980s computer, the portal, next to a tray of green keycaps, the seat pool; one keycap is on its way from the tray to an employee">
</p>

<h1 align="center">GCA License Portal</h1>

<p align="center">
  <strong>A self-service portal that governs Gemini Code Assist seats in a Google Cloud organization: eligible employees get one in seconds, unused seats go back to the pool, Google stays the source of truth.</strong><br>
  <sub>self-service requests · waiting list and buffer · reclaim and audit · Go on Cloud Run behind IAP · Terraform · organization-agnostic</sub>
</p>

<p align="center">
  <a href="https://buymeacoffee.com/francoisgn"><img alt="Buy me a coffee" src="https://img.shields.io/badge/Buy%20me%20a%20coffee-%E2%98%95-FFDD00?logo=buymeacoffee&amp;logoColor=black"></a>
</p>

<p align="center"><sub>English &nbsp;|&nbsp; license <a href="LICENSE">Apache-2.0</a></sub></p>

<p align="center">
  <a href="go.mod"><img alt="Go 1.26" src="https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&amp;logoColor=white"></a>
  <a href="deploy/terraform"><img alt="Terraform Google Cloud" src="https://img.shields.io/badge/Terraform-Google_Cloud-844FBA?logo=terraform&amp;logoColor=white"></a>
  <a href="deploy/terraform"><img alt="Cloud Run service and jobs" src="https://img.shields.io/badge/Cloud_Run-service_%2B_jobs-4285F4?logo=googlecloud&amp;logoColor=white"></a>
  <a href="docker-compose.yml"><img alt="PostgreSQL 16" src="https://img.shields.io/badge/PostgreSQL-16-4169E1?logo=postgresql&amp;logoColor=white"></a>
  <a href="https://github.com/francoisgn/gcp-gca-lic-mgmt/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/francoisgn/gcp-gca-lic-mgmt/actions/workflows/ci.yml/badge.svg"></a>
  <a href="https://coderabbit.ai"><img alt="CodeRabbit reviews" src="https://img.shields.io/coderabbit/prs/github/francoisgn/gcp-gca-lic-mgmt?label=CodeRabbit%20reviews&amp;labelColor=171717&amp;color=FF570A"></a>
  <a href="LICENSE"><img alt="license Apache-2.0" src="https://img.shields.io/badge/license-Apache--2.0-blue"></a>
</p>

> [!IMPORTANT]
> Status: **alpha** (`0.1.0-alpha.1`, see the [changelog](CHANGELOG.md)). The feature set is complete and validated
> with the simulators, not yet run against the real Google APIs and a real directory. An independent community tool,
> not a Google product.

## TL;DR

- 🟢 One Go binary on Cloud Run behind Identity-Aware Proxy, a PostgreSQL database, Terraform for the whole deployment.
- 🟢 Plugs into your enterprise directory to decide who is eligible, and into the official Cloud Commerce Consumer Procurement API to assign and remove licenses.
- 🟠 Alpha: validated with simulators only; the first run against the real Google APIs is still to do.
- 🔴 Never stores a secret in git or a service account key; every decision is taken and checked on the server.

![Landing page of a user with an active license: progress panel on the left, license dates, last usage and the removal date if unused on the right](docs/wiki/images/landing-active.png)

In words: the landing page shows the user's request progress, the license dates, the last usage and the date the
license is removed if it stays unused.

## Why

**License seats do not manage themselves.** Gemini Code Assist is bought as a subscription with a fixed license
pool, and seats are assigned by hand in the Google Cloud console. That does not scale: requests pile up, seats
stay with people who stopped using them, and nobody knows who is still eligible.

**The portal automates the whole loop:**

1. An employee signs in with Google SSO and fills a short form.
2. The portal asks the enterprise directory. Eligible: the license and the IAM roles are granted on the spot. Not
   eligible: the employee can escalate, with a reason, and an administrator decides.
3. No free seat: waiting list. Google too slow: the request is buffered with its seat reserved and retried in the
   background. Directory unavailable: the user is asked to try again.
4. Licenses unused for 7 days, or past the requested duration, are removed and given to the next person waiting.

**Organization-agnostic.** Eligibility rules, external-account convention, form questions and links, and the
directory's URL, authentication and field names are configuration; the shipped values are neutral samples.

## Features

| Area | What it does |
|---|---|
| Self-service | Progressive request form (training, duration, usage details). Automatic approval when the user's directory attribute, called *role code*, is in the allowlist. License, IAM roles and confirmation e-mail within a 10-second budget |
| Escalation | A refused request can be escalated with a mandatory reason (10 to 1000 characters), shown on the administrators' approval card and kept in the user's history. External accounts (local part ending in `.external` by default, configurable) are never approved automatically |
| Fair pool | Waiting list when the pool is exhausted, buffer when Google times out (retried every 7 minutes, the seat stays reserved), removal after 7 days without usage or at expiry |
| Admin control | Approve / reject with history, *Assign / reserve* (a license assigned by an administrator is reserved: kept when unused, ended only at expiry or by an administrator), atomic transfer, criteria-based mass removal, role-code allowlist managed in the UI, audit log |
| Continuous compliance | Monthly re-check of every license against the directory (assignment anniversary), drift and "no longer eligible" flags in the inventory |
| Subscription lifecycle | The newest subscription wins (checked every 3 hours) and licenses migrate to it; the subscriptions history keeps what Google stops returning for ended or cancelled orders; deviations with Google are tracked until resolved; the IAM group is reconciled with the licenses |
| Adoption of existing licenses | Licenses assigned outside the portal are back-ported after a directory check. Their dates can come from an optional `external_grants` table, and a super admin can re-date them later (dry run first, then a confirmed apply) |
| Parallel run | Read-only shadow mode (`GCP_READ_ONLY_SHADOW`, off by default): the portal and its jobs read Google, every write is refused, logged and audited. For a run next to another tool that stays the only writer |
| Observability | License flow waterfall, queue / buffer / deviation depth, consumption by business unit or role code, external license ratio, directory errors and response times, e-mail journal |
| Guidance | Links to your training, usage policy, user guide and admin guide in the pages and e-mails. They are validated at start-up (absolute `https`, no placeholder domain); an empty link is not rendered |

| Request form | Admin approvals |
|---|---|
| ![Request form](docs/wiki/images/landing-request.png) | ![Admin approvals](docs/wiki/images/admin-approvals.png) |

More screens: [observability](docs/wiki/images/observability.png), [mobile](docs/wiki/images/mobile.png).

## How it works

### The path of a license

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/diagrams/functional-dark.svg">
    <img src="docs/diagrams/functional.svg" width="100%" alt="How a license reaches an employee: the employee signs in with Google through Identity-Aware Proxy and fills the request form; the directory check sends an eligible request to the seat check and lets a refused one be escalated with a reason to an administrator, whose approval leads to the same seat check; no free seat leads to the waiting list, a reserved seat to the grant of the Gemini IAM roles then the license, retried from a buffer after a timeout; the purge removes expired or unused licenses and the freed seat goes to the next person waiting">
  </picture>
</p>

| Step | What happens |
|---|---|
| Sign-in and form | The employee signs in with Google through Identity-Aware Proxy, confirms the training, then gives a duration and the usage details |
| Directory check | The portal asks the enterprise directory. Eligible: account status, role-code format and business unit accepted by the policy, role code in the allowlist. Directory unavailable: the draft is kept and the user tries again later |
| Escalation | Not eligible, or an external account: the employee can send the request to an administrator with a written reason. Approved, it goes on to the seat check; rejected, it is closed |
| Seat check | The free seats of the Google license pool, minus the seats already reserved. One is free: it is reserved for the request. None: the request joins the waiting list |
| Grant | The user joins the Google group that carries the Gemini IAM roles, then receives the license. Google times out: the request goes to the buffer, keeps its seat, and is retried in the background |
| License active | The user gets a confirmation e-mail |
| Purge | Expired licenses, and unused ones unless an administrator reserved them, are removed. The freed seat goes to the next person on the waiting list |

### What it is made of

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/diagrams/architecture-dark.svg">
    <img src="docs/diagrams/architecture.svg" width="100%" alt="What the portal is made of: in this repository, the Go code of cmd/gcalm and internal and the YAML files of config go into one container image, built by the GitHub workflows and by the GitLab pipeline, and Terraform creates the Google Cloud project's resources; in that project, the GitLab pipeline pushes the image to Artifact Registry and rolls it out to the Cloud Run service gcalm-web, behind Identity-Aware Proxy, and to the Cloud Run jobs started by Cloud Scheduler, which share Cloud SQL and Secret Manager; the service and the jobs call Google's Consumer Procurement and Cloud Identity APIs and your directory, SMTP relay and GitLab or Jira">
  </picture>
</p>

- **One Go binary, one container image.** It runs as the Cloud Run service `gcalm-web` behind Identity-Aware
  Proxy, and as six Cloud Run jobs (`gcalm job <name>`) started by Cloud Scheduler: `buffer-retry`, `queue`,
  `subscription-refresh`, `purge`, `directory-recheck`, `housekeeping`.
- **State** in Cloud SQL for PostgreSQL 16; migrations are embedded and run at start-up. Secret Manager passes the
  database URL, the directory key, the tracker token and the SMTP password as environment variables.
- **Google side**: Cloud Commerce Consumer Procurement API (orders, license pool, assign / unassign) and Cloud
  Identity Groups API (the group that carries the Gemini IAM roles).
- **Your side**: an enterprise directory reachable over HTTP (path, field names and authentication are
  configurable: static key, custom header or OAuth2 client credentials), an SMTP relay for notifications,
  optionally GitLab or Jira for user feedback.
- **Optional load balancer** (`enable_load_balancer`, off by default): custom domain with a managed certificate,
  a single Identity-Aware Proxy on the backend services, request logs, and maintenance pages served by the same
  image (`APP_MODE=maintenance`: HTTP 503 with `Retry-After`, no database).
- **Delivery**: GitHub Actions runs lint and tests and publishes the image to GHCR. `.gitlab-ci.yml` pushes
  the image to Artifact Registry and rolls it out to Cloud Run (`scripts/rollout.sh`) without any key, through
  Workload Identity Federation; the deployer can be bound to a single branch
  (`deploy_branch`).

No front-end build chain: server-rendered `html/template`, vanilla JavaScript, everything embedded in the binary.

| Path | Role |
|---|---|
| [`cmd/gcalm/`](cmd/gcalm) | The portal: web service, jobs, maintenance mode |
| [`cmd/edsim/`](cmd/edsim) | Enterprise directory simulator, for development and tests |
| [`internal/`](internal) | Application code: web, services, store and migrations, Google clients, directory, mail, policy |
| [`config/`](config) | Roles, business rules and integration settings (YAML) |
| [`deploy/terraform/`](deploy/terraform) | The whole Google Cloud deployment |
| [`docs/wiki/`](docs/wiki) | The documentation, mirrored to the wiki |
| [`scripts/`](scripts) | Rollout, changelog and CI helpers; the diagrams come from [`docs/diagrams/`](docs/diagrams), the banner and the social preview come from [`docs/assets/src/`](docs/assets/src) |

Details: [Architecture](docs/wiki/Architecture.md), [Architecture decisions](docs/wiki/Architecture-Decisions.md),
[Scheduled jobs](docs/wiki/Scheduled-Jobs.md).

## Security model

The portal grants paid licenses and IAM roles, so every decision is taken and checked on the server, with the
smallest set of rights that does the job.

| Layer | Guardrail |
|---|---|
| Authentication | Identity-Aware Proxy (Google SSO). The app verifies the signed IAP JWT and never trusts plain identity headers; the dev identity switcher is refused when `APP_ENV=prod` |
| Authorization | Roles from [`config/roles.yaml`](config/roles.yaml), changed by pull request, checked server-side on every page and API call |
| Least privilege | A custom role limited to seven permissions on the billing account. Users get the Gemini IAM roles through a group and lose them with the license |
| Secrets | Secret Manager → environment variables. The versioned settings only carry the *names* of the secret variables. No service account key: Cloud Run identities at runtime, Workload Identity Federation for delivery |
| Web hardening | CSRF protection, strict Content Security Policy, per-user rate limit |
| Audit | Administrator actions, back-ports, re-dates and writes skipped in shadow mode are recorded in the audit log |

Known limits, stated plainly: the project is alpha and has not yet run against the real Google APIs, and the
eligibility decision is only as good as the directory data behind it. Full table: [Security](docs/wiki/Security.md).
Report a flaw privately: [SECURITY.md](SECURITY.md).

## Quick start

Everything simulated, in about a minute. Requirements: Docker with Compose. No Google Cloud account needed.

```bash
git clone https://github.com/francoisgn/gcp-gca-lic-mgmt && cd gcp-gca-lic-mgmt
docker compose up --build        # → http://localhost:8080
```

This starts PostgreSQL, the enterprise directory simulator and the portal with a fake Google API and 30 days of
demo data. The **DEV** bar at the top switches identity (super admin, admin, users in every state): the list is
in [Local development](docs/wiki/Local-Development.md). E-mails are written to the container logs.

## Configuration

Precedence: environment variable > YAML file > built-in default. Nothing secret is stored in git.

| File | Content |
|---|---|
| [`config/roles.yaml`](config/roles.yaml) | Super admins and admins |
| [`config/policy.yaml`](config/policy.yaml) | Business rules: durations, unused-days threshold, eligibility, external accounts, notifications, form questions, links |
| [`config/settings.yaml`](config/settings.yaml) | Production integrations: directory, tracker, SMTP |
| [`config/settings.dev.yaml`](config/settings.dev.yaml) | Local integrations (simulated / logged) |

The shipped files are neutral samples: set the links, the form questions and the directory field names for your
organization. Reference: [Configuration](docs/wiki/Configuration.md),
[Enterprise directory](docs/wiki/Enterprise-Directory.md).

## Deployment

Terraform in [`deploy/terraform`](deploy/terraform) creates the Cloud Run service and jobs, IAP access, Cloud SQL,
Secret Manager secrets, Cloud Scheduler, service accounts, the custom license role and alerting. Optional, off
by default: the HTTPS load balancer with maintenance pages, read-only shadow mode, keyless CI/CD from GitLab.

```bash
cd deploy/terraform
cp example.tfvars prod.tfvars     # edit (git-ignored)
terraform init
terraform apply -var-file=prod.tfvars
```

Read [Deployment](docs/wiki/Deployment.md) first: prerequisites, image build, secrets, first-run checklist. The
rights the portal needs are in [Authorizing the portal](docs/wiki/Authorizing-the-Portal.md); day-to-day
operations are in the [Runbook](docs/wiki/Runbook.md).

## Documentation

All documentation is versioned in [`docs/wiki/`](docs/wiki) and mirrored to the [wiki](../../wiki).

| You want to | Read |
|---|---|
| Know what the portal does, rule by rule | [Functional specification](docs/wiki/Functional-Specification.md), [Request lifecycle](docs/wiki/Request-Lifecycle.md), [Notifications](docs/wiki/Notifications.md) |
| Understand how it is built | [Architecture](docs/wiki/Architecture.md), [Architecture decisions](docs/wiki/Architecture-Decisions.md), [Data model](docs/wiki/Data-Model.md), [Scheduled jobs](docs/wiki/Scheduled-Jobs.md) |
| Connect it to Google and to your directory | [Google APIs and permissions](docs/wiki/Google-APIs-and-Permissions.md), [Authorizing the portal](docs/wiki/Authorizing-the-Portal.md), [Enterprise directory](docs/wiki/Enterprise-Directory.md) |
| Deploy and operate it | [Deployment](docs/wiki/Deployment.md), [Configuration](docs/wiki/Configuration.md), [Runbook](docs/wiki/Runbook.md), [KPIs and observability](docs/wiki/KPIs-and-Observability.md), [Security](docs/wiki/Security.md) |
| Work on the code | [Local development](docs/wiki/Local-Development.md), [Testing](docs/wiki/Testing.md), [Continuous integration](docs/wiki/Continuous-Integration.md), [Design language](docs/wiki/Design-Language.md) and [`DESIGN.md`](DESIGN.md) |
| See what is still undecided | [Open questions](docs/wiki/Open-Questions.md) |

## Roadmap

- [x] Self-service, waiting list, buffer, purge, subscription rollover, monthly re-check (`0.1.0-alpha.1`)
- [x] Terraform deployment, keyless delivery from GitLab, Cloud Run jobs
- [x] Admin reservation, subscriptions history, back-port and re-date from external grants
- [x] Read-only shadow mode for a parallel run
- [x] Optional load balancer with a single IAP and maintenance pages
- [ ] First run against the real Google APIs and a real enterprise directory
- [ ] The points listed in [Open questions](docs/wiki/Open-Questions.md)

Everything after `0.1.0-alpha.1` is under *Unreleased* in the [changelog](CHANGELOG.md), with the breaking
changes called out.

## Source map

<!-- readme:begin sitemap -->
```text
cmd/                  — gcalm (the portal: web service, jobs, maintenance mode) and edsim (enterprise directory simulator)
internal/             — application code: web, services, store and migrations, Google clients, directory, mail, policy
config/               — roles, business rules and integration settings (YAML)
deploy/               — the whole Google Cloud deployment (Terraform)
docs/                 — wiki pages (docs/wiki, mirrored to the wiki), README diagrams (docs/diagrams), banner and social preview (docs/assets)
scripts/              — rollout, changelog and CI helpers
Makefile              — db, run, test, test-int, lint, visuals
Dockerfile            — the single container image (service and jobs)
docker-compose.yml    — local stack: PostgreSQL, directory simulator, portal
.gitlab-ci.yml        — keyless deployment to Cloud Run through Workload Identity Federation
go.mod                — Go module (Go 1.26)
go.sum                — pinned module checksums
DESIGN.md             — design language of the pages
CLAUDE.md             — rules for Claude Code (rules for every coding agent: AGENTS.md)
AGENTS.md             — rules for coding agents
CONTRIBUTING.md       — how to contribute
SECURITY.md           — private vulnerability reporting
CHANGELOG.md          — release notes
NOTICE                — trademarks and attributions
THIRD_PARTY_NOTICES.md — third-party licences
LICENSE               — Apache-2.0
README.md             — this page
```
<!-- readme:end sitemap -->

## Development

Requirements: Go 1.26 or later, and Docker for the database.

```bash
make db        # PostgreSQL (docker compose) + test database
make run       # portal on :8080 with demo data, fake Google API, simulated directory
make test      # unit tests only
make test-int  # unit + integration tests, race detector (needs `make db`)
make lint      # gofmt + go vet
```

`make help` lists the other targets. More in [Local development](docs/wiki/Local-Development.md) and
[Testing](docs/wiki/Testing.md); see also [SECURITY.md](SECURITY.md) and [CHANGELOG.md](CHANGELOG.md).

## Contributing

Issues and pull requests are welcome: run `make lint` and `make test-int` before opening a pull request. The rules
are in [CONTRIBUTING.md](CONTRIBUTING.md); coding agents follow [AGENTS.md](AGENTS.md).

**Running a fork?** Tell upstream what you change in it: a bug fixed, a rule adjusted, something that was hard to
adapt. Open a [fork notice](https://github.com/francoisgn/gcp-gca-lic-mgmt/issues/new?template=fork-change.yml)
with the intent, no code required; it is triaged here and what helps every adopter is taken upstream, so your fork
carries one patch less. Coding agents working in a fork do it for you, as described in [AGENTS.md](AGENTS.md).

## License

[Apache License 2.0](LICENSE). Google, Google Cloud, Gemini and Gemini Code Assist are trademarks of Google LLC;
this project is not affiliated with or endorsed by Google (see [NOTICE](NOTICE)).

## Support

If the portal saves you an afternoon of assigning licenses by hand, you can buy me a coffee:

<p align="center">
  <a href="https://buymeacoffee.com/francoisgn"><img alt="Buy me a coffee" src="https://img.shields.io/badge/Buy%20me%20a%20coffee-%E2%98%95-FFDD00?logo=buymeacoffee&amp;logoColor=black"></a>
</p>
