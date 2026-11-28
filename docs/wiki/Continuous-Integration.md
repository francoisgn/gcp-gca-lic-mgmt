# Continuous integration

Workflow: `.github/workflows/ci.yml` — runs on every pull request (same repository, forks, Dependabot), on pushes to `master`, on `v*` tags and on demand (*Run workflow*). A branch is checked through its pull request; without one, start the workflow by hand on the branch.

```
changes ──┬─▶ lint       gofmt · go mod tidy · go vet · staticcheck · govulncheck (Go changed)
          ├─▶ test       unit + integration on PostgreSQL 16, -race, coverage  (Go changed)
          ├─▶ terraform  fmt · init · validate                               (Terraform changed)
          └─▶ image      Docker build (buildx cache) → GHCR on master / tags   (Go or Docker changed)
hygiene     actionlint · zizmor · shellcheck · hadolint · markdownlint ·
            tests of scripts/repo-settings.py                                 (always, ~1 min)
secrets     gitleaks on the commits of the push or of the pull request        (always)
CI OK       single result: every job succeeded or was skipped by the filters  (always)
```

**CI OK is never skipped.** GitHub counts a skipped job as passing for a required check, and the latest check run of a name wins on a commit: a workflow that skips its jobs on the pull request event (to avoid running twice) lets a pull request merge whatever the push run said. This is why the workflow runs on pull requests and not on branch pushes, and why *CI OK* runs `always()` and fails when a needed job failed, was cancelled, or when one of the unfiltered jobs (*changes*, *hygiene*, *secrets*) did not succeed.

Second workflow: `.github/workflows/security.yml` — every Monday and on demand, on the default branch: `govulncheck` with the latest Go patch release, **Trivy** on the declared dependencies (HIGH / CRITICAL with a fix; the Terraform and Dockerfile misconfigurations are reported in the run summary, not blocking) and **gitleaks** on the whole history. A vulnerability is published without a commit: this run is what turns red when the code has not changed. It builds, publishes and deploys nothing and needs no secret.

## Why it is fast and cheap

| Measure | Effect |
|---|---|
| Path filters (`dorny/paths-filter`) | a README / wiki change runs only *hygiene* + *secrets* + *CI OK* (~1 min) |
| Jobs in parallel; *image* waits for *lint* + *test* | no image is built from code that fails |
| Go module and build cache (`setup-go`), Docker layer cache (`type=gha`) | incremental builds |
| `concurrency` group | a new push cancels the run in progress on the same pull request (never on `master` or a tag) |
| Pull requests, not branch pushes | a commit is checked once |
| `timeout-minutes` on every job | a hung job stops after minutes, not hours |
| Tools pinned (`staticcheck@v0.8.2`, `govulncheck@v1.9.0`, linters of *hygiene*), actions pinned by commit SHA | reproducible, no surprise upgrade; Dependabot raises the SHA and its version comment |
| Least privilege | no permission at workflow level, each job declares its own; checkouts do not keep the token |
| Dependabot (weekly, grouped, 7-day cooldown) | one PR per ecosystem: Go modules, Actions, Docker, Terraform, npm (`scripts/visuals`) |

Typical durations: *lint* ~2 min, *test* ~3 min (race detector), *terraform* ~10 s, *image* ~1–2 min with a warm cache.

## How to check a result

1. **Repository page** — the icon next to the last commit (🟢 / 🔴 / 🟡); click it for the list of checks.
2. **Actions tab** → workflow **CI** → the run of your commit or branch.
   - The graph shows each job; a skipped job (grey) was not needed by the path filters.
   - **Summary** of the run: *Test coverage* table (total + service / store / web packages) and the `coverage` artifact (7 days).
   - A red job → click it → the failing step is expanded; `govulncheck` prints the vulnerable module and the fixed version, `gofmt` the files to format.
3. **Pull request** — the *Checks* section; **CI OK** is the only required check of `master`, set by the ruleset of [Repository settings](#repository-settings) (it is green when every job passed or was legitimately skipped, and it is never skipped itself).
4. **Container image** — after a merge on `master` or a `v*` tag: *Packages* on the repository page → `gcp-gca-lic-mgmt`, tags `sha-xxxxxxx`, `master`, `latest`, `1.2.3`.
   ```bash
   docker run --rm -p 8080:8080 ghcr.io/francoisgn/gcp-gca-lic-mgmt:latest   # needs a DATABASE_URL, see Local Development
   ```
5. **Wiki** — after a merge touching `docs/wiki/`, the *Publish wiki* workflow mirrors it to the wiki (Actions → *Publish wiki*). Until the wiki exists (enable it, create a first page) the run is green with a *Wiki not published* warning.

## Reproduce locally

```bash
make lint                       # gofmt + go vet
go mod tidy -diff               # go.mod / go.sum are tidy
go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...
go run golang.org/x/vuln/cmd/govulncheck@v1.9.0 ./...
make db && make test-int        # same tests as CI, race detector on
terraform -chdir=deploy/terraform fmt -check -recursive
shellcheck $(git ls-files '*.sh')
python3 -m unittest discover -s scripts/tests   # repository settings: script and file
npx --yes markdownlint-cli2@0.24.2   # rules in .markdownlint-cli2.jsonc
```

## Typical failures

| Job | Message | Fix |
|---|---|---|
| lint / govulncheck | `Vulnerability #n … Fixed in: module@vX` | `go get module@vX && go mod tidy` (or Go patch release: CI already uses the latest 1.26.x) |
| lint / gofmt | `gofmt needed on: …` | `gofmt -w .` |
| lint / go mod tidy | a diff of `go.mod` / `go.sum` | `go mod tidy` and commit the result |
| hygiene / zizmor | `unpinned-uses`, `excessive-permissions`, `template-injection` | pin the action by commit SHA (`# vX.Y.Z` comment), declare the job's `permissions`, pass `${{ }}` values through `env:` |
| hygiene / markdownlint | `MD051` / `MD056` | a link to an anchor that does not exist in the page, or a table row with the wrong number of cells |
| Security scan (weekly) | `govulncheck` or Trivy reports a module | merge the pending Dependabot pull request, or `go get module@vX && go mod tidy` |
| test | `TEST_DATABASE_URL` / connection refused | PostgreSQL service not healthy: re-run once |
| test | unexpected `TIMEOUT` outcome | a budget of `internal/testenv` too short for the race detector: tests that need a timeout use the hanging markers (`slow`, `edslow`…), never a short budget |
| secrets | `leaks found` | remove the secret, **rotate it**, rewrite the commit if not pushed to `master`; a false positive goes in `.gitleaksignore` (fingerprint) or gets an inline `# gitleaks:allow` |
| image | push denied | package settings → *Manage Actions access*: give this repository the *Write* role (the job declares `packages: write` itself; the default permission of the workflow token stays read-only, see [Repository settings](#repository-settings)) |
| Settings (weekly) | `Drift` | a setting was changed by hand: set it back, or change `.github/repo-settings.json` by pull request |
| Settings | `security.<setting> not read` / `not applied` … `HTTP 403` or `404` | `REPO_ADMIN_TOKEN` expired or without *Administration: read and write* on this repository; or the feature is not available for the repository |

## Repository settings

The settings of the GitHub repository are a file, `.github/repo-settings.json`, applied by `scripts/repo-settings.py` (Python standard library, no dependency). **A setting is changed by a pull request on that file, never by hand in *Settings***: the change is reviewed, dated and can be reverted like the code.

| Section | What it controls |
|---|---|
| `repository` | description, merge options (`allow_merge_commit`, `delete_branch_on_merge`) — the fields listed in `REPO_FIELDS` of the script |
| `topics` | the full list of topics |
| `rulesets` | the ruleset of the default branch: no deletion, no force-push, changes through a pull request (no approval required — single maintainer — but every review thread resolved), **CI OK** green. No bypass: in an emergency, disable the ruleset in *Settings → Rules*, then run *Settings* again to restore it |
| `security` | Dependabot alerts and security updates, secret scanning and push protection, private vulnerability reporting, default permission of the workflow token (`read`) and *Allow GitHub Actions to approve pull requests* (off), CodeQL default setup |

A section or a setting absent from the file is left as it is; a ruleset absent from the file is never deleted.

Workflow `.github/workflows/settings.yml` (*Settings*):

| When | What |
|---|---|
| Push to `master` changing the file, the script or the workflow; *Run workflow* on `master` | prints the plan and **applies** it |
| Every Monday; *Run workflow* on another branch | **drift check**: compares, changes nothing, fails when a setting differs from the file (changed by hand) |

Each security setting is read and written on its own: a refused call (missing permission, feature not available) is reported for that setting, the others are applied, and the run fails. The required check **CI OK** is not tied to an application id: on a repository where other people or applications can write, add `integration_id` (the id of GitHub Actions) next to `context` in the file.

**One manual step, once** — the token of a workflow cannot administer its repository, so the owner creates one:

1. GitHub → profile picture → *Settings* → *Developer settings* → *Personal access tokens* → *Fine-grained tokens* → *Generate new token*.
2. *Resource owner*: the owner of the repository. *Repository access*: **Only select repositories** → this repository only. Choose an expiration date and note it.
3. *Repository permissions*: **Administration: Read and write**. *Metadata: Read-only* is added automatically. Nothing else, no account permission.
4. Repository → *Settings* → *Secrets and variables* → *Actions* → *New repository secret*: name `REPO_ADMIN_TOKEN`, value the token.
5. *Actions* → *Settings* → *Run workflow* on `master`: the first run applies the file.

Without the secret the run is green with a *Settings not applied* warning. Locally, `GH_TOKEN=… python3 scripts/repo-settings.py --repo owner/name` prints the plan without changing anything (exit code 2 when there are gaps).

Every call is covered by these two permissions, per the GitHub REST documentation ([permissions required for fine-grained tokens](https://docs.github.com/en/rest/authentication/permissions-required-for-fine-grained-personal-access-tokens)):

| Setting | Read (`GET`) | Write | Permission (read / write) |
|---|---|---|---|
| `repository`, secret scanning, push protection | `/repos/{owner}/{repo}` | `PATCH` the same | Metadata: read / Administration: write |
| `topics` | `…/topics` | `PUT` | Metadata: read / Administration: write |
| `rulesets` | `…/rulesets`, `…/rulesets/{id}` | `POST`, `PUT` | Metadata: read / Administration: write |
| Dependabot alerts | `…/vulnerability-alerts` | `PUT`, `DELETE` | Administration: read / write |
| Dependabot security updates | `…/automated-security-fixes` | `PUT`, `DELETE` | Administration: read / write |
| Private vulnerability reporting | `…/private-vulnerability-reporting` | `PUT`, `DELETE` | Metadata: read / Administration: write |
| Workflow token permission, approval of pull requests | `…/actions/permissions/workflow` | `PUT` | Administration: read / write |
| CodeQL default setup | `…/code-scanning/default-setup` | `PATCH` | Administration: read / write |

## Releases

| Step | What happens |
|---|---|
| 1. Add a `## [X.Y.Z]` section to `CHANGELOG.md` (pull request) | — |
| 2. `git tag -a vX.Y.Z -m X.Y.Z && git push origin vX.Y.Z` | **CI** runs every job on the tag and pushes the image `ghcr.io/francoisgn/gcp-gca-lic-mgmt:X.Y.Z` (no `latest` for a tag) |
| | **Release** workflow creates the GitHub release with the changelog section; a suffix (`-alpha.1`, `-rc.1`) makes it a *pre-release* |

A tag without its changelog section fails the *Release* workflow (the image is still built). Check: *Releases* on the repository page, and *Packages* for the image.

## GitLab CI/CD — keyless delivery to Google Cloud

`.gitlab-ci.yml` runs the same Go, Terraform and secret checks as GitHub Actions (with the same tool versions) and delivers the portal from GitLab (GitLab.com or self-managed), with **Workload Identity Federation**: no service account key, anywhere.

```
lint ──┬─ lint:go          gofmt · go mod tidy · go vet · staticcheck · govulncheck
       ├─ lint:terraform   fmt · init · validate
       └─ lint:secrets     gitleaks on the history
test ──── test             go test -race on PostgreSQL 16, coverage
build ─── build:image      image → Artifact Registry               default branch, v* tags
deploy ── deploy           scripts/rollout.sh: service + jobs       v* tags (manual on the default branch)
```

### How the pipeline gets Google credentials

```
GitLab job ── id_token (aud = WIF provider) ──▶ Google STS ──▶ federated token
          ──▶ IAM Credentials: generateAccessToken(gcalm-deployer) ──▶ 1 h access token
```

`scripts/ci/gcp-token.sh` does the two exchanges with `curl`. Google accepts the token only if it comes from **the configured GitLab project** and a **protected branch or tag** (attribute condition of the provider, `deploy/terraform/cicd.tf`).

**Who may deploy.** Two Terraform settings, both optional:

| Setting | Default (empty) | When set |
|---|---|---|
| `deploy_branch` | the deployer is bound to the project path: every pipeline accepted by the provider (protected branches and tags of the project) | the deployer is bound to **one subject**, `principal://iam.googleapis.com/<pool>/subject/project_path:<group/project>:ref_type:branch:ref:<deploy_branch>` — pipelines of that branch only. The branch must be protected. **Trade-off: tag pipelines can no longer deploy**; `terraform output gitlab_ci_variables` then includes `GCP_DEPLOY_TAGS=false`, which removes the build and deploy jobs from tag pipelines (release from the branch, tag afterwards) |
| `wif_pool_name` + `wif_provider_name` | a dedicated pool and provider are created in the portal project, restricted to this GitLab project and protected refs | an **existing pool** is used (for instance one shared by several projects and managed elsewhere); nothing is created in it. `deploy_branch` is then **required** |

Why one subject with a shared pool: the conditions of a shared provider are not under the control of this configuration and may admit other refs of the project (unprotected branches, merge request pipelines). A binding on `attribute.project_path` alone would let all of them act as the deployer; the subject binding does not depend on the provider's conditions. The provider must map `google.subject` to the `sub` claim of the GitLab token (`project_path:<group/project>:ref_type:<type>:ref:<name>`), which is the usual mapping. The pipeline builds and deploys from the default branch of the GitLab project: set `deploy_branch` to that branch.

```mermaid
flowchart LR
  J["GitLab job<br/>id_token sub = project_path:group/project:ref_type:branch:ref:main"] --> P["Workload identity pool<br/>dedicated or shared"]
  P -->|"subject of deploy_branch"| D["gcalm-deployer"]
  P -.->|"other branches, tags, other projects: no binding"| X["denied"]
  D --> AR["Artifact Registry push"]
  D --> CR["Cloud Run rollout"]
```

| The deployer can | The deployer cannot |
|---|---|
| 🟢 push images to the `gcalm` Artifact Registry repository | 🔴 change IAM, Cloud SQL, secrets, the scheduler or any other infrastructure |
| 🟢 roll a new image out to `gcalm-web` and the `gcalm-*` jobs | 🔴 read the secrets |

### One-off set-up

| # | Where | What |
|---|---|---|
| 1 | `prod.tfvars` | `gitlab_project_path = "group/project"`, `gitlab_url = "https://gitlab.example.com"`; if Google cannot reach the GitLab instance, `gitlab_jwks_json` = content of `<gitlab_url>/oauth/discovery/keys` |
| 1b | `prod.tfvars` (optional) | `deploy_branch = "main"` to let one protected branch deploy; `wif_pool_name` / `wif_provider_name` to use an existing pool (see *Who may deploy*) |
| 2 | admin workstation | `terraform apply` → `terraform output gitlab_ci_variables` |
| 3 | GitLab → *Settings → CI/CD → Variables* | `GCP_PROJECT_ID`, `GCP_REGION`, `GCP_WIF_PROVIDER`, `GCP_DEPLOYER_SA`, and `GCP_DEPLOY_TAGS` when present (none is secret; mark them *protected*) |
| 4 | GitLab → *Settings → Repository* | protect the default branch and the tags `v*` |
| 5 | runners without Internet | set `IMAGE_REGISTRY` to the internal mirror of Docker Hub (one variable for every image; `GO_IMAGE`, `DOCKER_IMAGE`… can still be overridden one by one) and `GCLOUD_IMAGE`; set `GOPROXY` for the image build |
| 6 | GitLab → *Settings → CI/CD → Variables* (optional) | `DEPLOY_ENVIRONMENT`: name of the GitLab environment recorded by `deploy` (default `gcalm`), see *Hardening notes* |

Docker builds use Docker-in-Docker (privileged runner). Release = push a tag `vX.Y.Z` (changelog section first, as on GitHub).

### Check a delivery

- *Build → Pipelines*: every stage green; `deploy` shows the image rolled out.
- *Cloud Run*: `gcalm-web` → *Revisions* (new revision, 100 % traffic); *Jobs* → `gcalm-*` → the image tag.
- Rollback: re-run the `deploy` job of the previous tag's pipeline, or `scripts/rollout.sh <previous image> <region>`.

### Hardening notes

Recommendations for shared or small runner fleets and for the delivery jobs. The first four are already in `.gitlab-ci.yml`; the others depend on the runners and on the organization and are left to the operator.

| Topic | Recommendation | In the pipeline |
|---|---|---|
| Image registry | Pull every image through an internal mirror or pull-through cache, selected by **one** variable, so that no job depends on a public registry (availability, rate limits) | `IMAGE_REGISTRY` (default `docker.io`) prefixes all Docker Hub images; `GCLOUD_IMAGE` is set separately |
| Go caches | Cache the Go **build cache** per job type, not only the modules: lint and race tests produce different objects, and a single shared key makes each job overwrite the other's cache | two caches in `.go`: modules keyed by `go.sum`, build cache keyed by `go.sum` + job name |
| Superseded pipelines | `interruptible: true` on lint and test jobs so that a new push frees the runner; never on a rollout | `default: interruptible: true`, `deploy` is `interruptible: false` |
| Environment name | The GitLab environment of the deploy job must describe the project it really targets: do not record deployments as `production` when `GCP_PROJECT_ID` is not the production project (dashboards, protected-environment approvals and audits rely on that name) | `DEPLOY_ENVIRONMENT` (default `gcalm`); protect the environment in *Settings → CI/CD → Protected environments* to require an approval |
| Pull policy | Prefer `if-not-present` to `always` on runners whose image cache is trusted: jobs start faster and survive a registry outage. Pin image tags (already the case) so that a cached image is the expected one | runner configuration (`pull_policy = ["if-not-present"]` in `config.toml`, or `allowed_pull_policies` + `image:pull_policy` per job) — not set here, a job-level policy fails on runners that do not allow it |
| Terraform | Run `terraform plan` on merge requests and keep `apply` a **manual** job on the default branch, each with a dedicated, least-privilege identity distinct from `gcalm-deployer` | not included (see below) |

**Terraform from CI (not included).** The pipeline only validates the Terraform code (`lint:terraform`); it never plans or applies against a project, and `gcalm-deployer` cannot change the infrastructure. To automate it, add the jobs in your own pipeline along these lines:

- two more service accounts, both keyless through the same workload identity pool: a **planner** with read-only roles on the infrastructure, usable from merge request pipelines — on the state bucket it needs more than read access, see below; an **applier** holding the roles of [[Deployment]] §1, bound to the single subject of the protected default branch (same principle as `deploy_branch`);
- `plan` on merge requests, saved as an artifact and shown in the merge request; `apply` on the default branch only, `when: manual`, `interruptible: false`, in a protected environment with approval; the job plans again and applies that plan, since the plan of the merge request may be stale;
- the remote state bucket with versioning and locking; variables files outside the repository (CI/CD *file* variables), never committed;
- **state bucket permissions of the planner**: `terraform plan` takes the state lock, which the `gcs` backend implements by creating then deleting an object `<prefix>/<workspace>.tflock`. Read access alone makes every plan fail at *Acquiring state lock*. Grant, on the state bucket only, object read (`roles/storage.objectViewer`) **plus** object create and delete (`storage.objects.create`, `storage.objects.delete`: `roles/storage.objectUser` or a custom role), ideally under an IAM condition limited to the lock objects (`resource.name.endsWith(".tflock")`, uniform bucket-level access required) so that the planner cannot overwrite or delete the state itself. This is separate from its read-only access to the infrastructure, which stays read-only. Do not work around it with `-lock=false`: a plan could then read a state that an apply is writing.

```yaml
# Sketch — adapt identities, variables and state before use.
terraform:plan:
  stage: test
  image: { name: $TERRAFORM_IMAGE, entrypoint: [""] }
  rules:
    - if: $CI_PIPELINE_SOURCE == "merge_request_event"
      changes: [deploy/terraform/**/*]
  script:
    - cd deploy/terraform && terraform init -input=false
    - terraform plan -input=false -var-file="$TFVARS_FILE" -out=plan.tfplan
  artifacts: { paths: [deploy/terraform/plan.tfplan], expire_in: 7 days }

terraform:apply:
  stage: deploy
  image: { name: $TERRAFORM_IMAGE, entrypoint: [""] }
  rules:
    - if: $CI_COMMIT_BRANCH == $CI_DEFAULT_BRANCH
      changes: [deploy/terraform/**/*]
      when: manual
  interruptible: false
  environment: { name: $DEPLOY_ENVIRONMENT }
  script:
    - cd deploy/terraform && terraform init -input=false
    - terraform plan -input=false -var-file="$TFVARS_FILE" -out=plan.tfplan
    - terraform apply -input=false plan.tfplan
```
