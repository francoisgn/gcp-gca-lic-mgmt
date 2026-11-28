# Security policy

## Reporting a vulnerability

Please **do not open a public issue, pull request or discussion** for a security problem. Use GitHub's
[private vulnerability reporting](../../security/advisories/new) instead (*Security → Report a vulnerability*).
The report is only visible to you and the maintainers.

Include the version or the commit, the file or route concerned, the steps to reproduce and the effect (what an
attacker gets). Never paste a real token, account, domain or project identifier. You should get an answer within
a week; the project is maintained in spare time, so there is no guaranteed delay for the fix. Please disclose
nothing before the fix is published.

## Supported versions

The `master` branch and the latest tagged version (see [CHANGELOG](CHANGELOG.md)). Earlier versions get no fix.

## Scope

| In scope | Examples |
|---|---|
| Application code (Go service, templates, JavaScript) | bypass of authentication or of the administrator check, CSRF, injection (SQL, template, header), a license assigned or removed without the audit entry |
| Google writes | a write to Google that escapes the read-only shadow mode, or more privilege used than the documented IAM roles |
| Terraform configuration in `deploy/terraform` | a default that exposes the service publicly, an over-broad IAM binding, a secret outside Secret Manager |
| Workflows and scripts | injection through a title, a branch name or a comment; an over-broad token; a secret printed in a log |

Out of scope: Google Cloud, GitHub, GitLab and the other third-party services themselves (report them to their
vendor), the settings of a particular deployment, and findings from automated tools without an exploitation
scenario.

## Automated checks

- Every pull request and the default branch: `govulncheck` (known vulnerabilities reachable from the code),
  `staticcheck`, gitleaks (secrets), `zizmor` (workflows) — see the
  [Continuous Integration](../../wiki/Continuous-Integration) page of the wiki.
- Every week on the default branch: `govulncheck`, Trivy (dependencies) and gitleaks on the whole history
  (`.github/workflows/security.yml`); Dependabot proposes the updates (`.github/dependabot.yml`).

## Design notes

The security model (IAP authentication, authorization, CSRF, CSP, secrets in Secret Manager, least-privilege
IAM, audit log) is described in the [Security](../../wiki/Security) page of the wiki. No secret is stored in
this repository: integration settings in `config/settings*.yaml` only name the environment variables that hold
secrets.
