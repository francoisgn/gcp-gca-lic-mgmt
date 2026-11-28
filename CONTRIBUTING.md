# Contributing

Issues and pull requests are welcome. Anything beyond a small fix is best discussed in an issue first: what you
want, why, and how we will know it works.

## In short

1. **A branch** from an up-to-date `master`, then **a pull request**: CI runs on the pull request (not on the
   branch push), and **CI OK** must be green.
2. **Commits** in English, imperative subject under 72 characters, a body that says what changes for the user
   and what the defaults are.
3. **Checks before pushing**, the same as CI (details: the
   [Continuous Integration](docs/wiki/Continuous-Integration.md) and [Testing](docs/wiki/Testing.md) pages):

   ```sh
   make lint && go mod tidy -diff
   go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...
   go run golang.org/x/vuln/cmd/govulncheck@v1.9.0 ./...
   make db && make test-int
   terraform -chdir=deploy/terraform fmt -check -recursive    # when Terraform changed
   ```

4. **Documentation with the change**: the pages of `docs/wiki/` concerned and `CHANGELOG.md` (*Unreleased*).

## What a pull request must keep true

- **Organization-agnostic**: no company or person name, real e-mail address or domain (use `example.com` or the
  `.test` TLD), cloud project, billing account or order identifier, in code, tests, documentation or samples.
- **No secret**, anywhere: code, logs, screenshots, pull request text. gitleaks runs in CI.
- **Defaults keep today's behaviour**: a new feature is off by default (application settings and Terraform
  variables) or backward compatible.
- **Database migrations are additive**: a new file with the next free number in `internal/store/migrations`;
  a migration that exists on `master` is never edited.
- **Writes to Google go through the shadow-mode boundary** of `internal/gcp`.
- **Repository settings are a file**: description, topics, branch ruleset and security features are changed
  in `.github/repo-settings.json`, never by hand in *Settings* (see
  [Repository settings](docs/wiki/Continuous-Integration.md#repository-settings)).
- **Templates render nothing for an empty optional link**, in pages and in e-mails (HTML and text).
- **Pinned versions stay pinned**: tool versions, and actions by commit SHA with the version as a comment.

## Reporting a flaw

Never in a public issue: see [SECURITY.md](SECURITY.md) (*Security → Report a vulnerability*).
