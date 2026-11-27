# Testing

```bash
make test       # unit tests (integration tests skipped)
make db         # PostgreSQL in docker compose
make test-int   # all tests against PostgreSQL, race detector on (TEST_DATABASE_URL)
```

| Level | Package | Covers |
|---|---|---|
| Unit | `domain`, `policy`, `roles`, `telemetry` | durations, steps, eligibility rules, external accounts, notification switches, links validation (https, placeholder domains), YAML files of the repository, error classification |
| Unit | `mail` | every template in both variants (HTML, text) with and without links: no empty `href`, no dangling label, no stray blank line; user guide footer in user e-mails, administrator guide in the escalation e-mail only; escalation reason escaped (HTML) and indented (text) |
| Unit | `config` | strict parsing of `settings*.yaml`, precedence env > YAML, secrets read from the variable named in the file, missing directory key refused |
| Unit | `directory` | simulator determinism and markers, HTTP client ⇄ simulator contract (httptest), configurable path / auth / field mapping |
| Unit | `gcp` | fake pool capacity, idempotent assign, persistence, rollover, slow marker |
| Integration | `service` (real PostgreSQL + fakes) | automatic assignment, server-side validation, queue order and serving, escalation / approval / rejection history, **admin reservation** (idle purge skipped, unused filter / counter / mass removal exclude it, expiry and admin removal still end it; *Assign / reserve* on a holder: flag, expiry extended and never shortened, no Google call, audit, e-mail and its switch, shadow mode; transfer target reserved, transfer to a holder refused; rollover keeps reservations first and requeues the newest ones with priority; re-check never flags), **the unused filter follows the purge rule after an order switch**, **assigned-by on every path** (manual, transfer, approval served at once or by the queue / buffer jobs, back-port), **escalation reason** (bounds in characters, stored, escaped / indented in the administrators' e-mail), directory unavailable (process stopped, nothing buffered, retry allowed), Google timeout buffer with seat reservation, **no global lock during Google calls**, purge (unused / expired, **order switch: database dates kept, users kept for `unused_days`**), subscription rollover (newest subscription wins, most recent users kept, requeue e-mail with position), **IAM bundle reconciliation** (revocation at end of license, stray member removed, missing roles restored, GOOGLE_ONLY kept), deviations detection / resolution, **back-port dates** (external grant, Google assignment time, back-port time; `dates_source` audited), atomic transfer, mass removal guard, telemetry, **external accounts** (refused, escalated, approved by an admin), **GPS allowlist** (add / remove / effect on eligibility), **notifications** (one vs two e-mails on approval, journal, disabled events), **monthly directory re-check** (anniversary selection, drift, ineligible, error, acknowledge) |
| Integration | `web` | every demo identity renders its landing state, authorization matrix, CSRF, rate limiting, security headers, guide entries of the top bar (admin guide for admins only, nothing when empty), approval cards (directory reason or neutral notice, *Not provided*) |

CI: see [[Continuous Integration]] (lint, vulnerabilities, tests with PostgreSQL and `-race`, coverage summary, Terraform, image, secret scan).

Manual / visual checks were done with Playwright (Chromium) on desktop (1440 px) and mobile (390 px) for every landing state, the admin and observability pages and the full request flows (eligible, functional KO + escalation, Google timeout).
