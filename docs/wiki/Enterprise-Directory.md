# Enterprise directory

The directory says whether a user can be approved automatically.

## Contract

Default contract (all of it configurable in `config/settings.yaml`, see below):

```
GET https://directory.example.com/api/v1/accounts?email=jane.doe@example.com
Authorization: Bearer <key from Secret Manager>

200 {"email":"jane.doe@example.com","status":"OK","site":"S01","businessUnit":"412","roleCode":"a3f09c1e"}
404 unknown account
```

| Field | Meaning |
|---|---|
| `status` | `OK` / `KO` — account status |
| `site` | site code (free text, e.g. `S01`) |
| `businessUnit` | business unit code (free text, e.g. `412`) |
| `roleCode` | role code (8 hexadecimal characters) — drives the auto-approval |

## Plugging the real directory (no code change)

```yaml
# config/settings.yaml
directory:
  mode: http
  base_url: https://directory.corp.example/api
  timeout: 5s
  lookup:
    path: /v2/people/{email}        # {email} in the path, or a query parameter:
    email_param: email              # used when the path has no {email}
  auth:
    type: header                    # bearer (Authorization: Bearer …) | header | none
    header: X-API-Key
    secret_env: DIRECTORY_API_KEY   # value in Secret Manager: gcalm-directory-api-key
  fields:                           # where to read each value in the JSON answer
    status: account.status          # dotted paths for nested objects
    site: org.site
    business_unit: org.bu
    role_code: org.role
```

```bash
printf '%s' "$KEY" | gcloud secrets versions add gcalm-directory-api-key --data-file=-
```

Numbers are accepted for any field (a numeric business unit loses its leading zeros: prefer a string in the directory). A numeric segment of a path indexes a list (`items.0.status`). A contract that still does not fit (mTLS, POST search…) needs a change in `internal/directory/` only — the rest of the code sees the `Account` struct.

## Directory behind an OAuth2 gateway (optional)

The same HTTP client covers directories that are not reachable with a static key and whose answer has another shape: an identity provider or an HR system exposed through an API gateway, an LDAP directory behind an HTTP facade, or any people API protected by the OAuth2 *client credentials* grant. Everything below is **off by default**; each part can be used alone.

```mermaid
sequenceDiagram
  participant P as Portal
  participant T as Token endpoint
  participant D as Directory API
  P->>P: answer in cache (ttl)? then done
  P->>T: POST client credentials (only without a valid token)
  T-->>P: access token, expires_in
  P->>D: GET person by e-mail (Bearer token)
  D-->>P: status, site, business unit, role code key
  P->>D: GET role code by key (optional second call)
  D-->>P: role code
```

```yaml
# config/settings.yaml
directory:
  mode: http
  base_url: https://directory.example.com/api
  timeout: 5s                       # whole lookup when a user waits: token + person + role code
  lookup:
    path: /people                   # or /people/{email}
    email_param: mail
    exists_field: items.0.id        # empty in a 200 answer = account not found
    status_ok_values: [active]      # raw values (case-insensitive) meaning OK; any other value = KO
  auth:
    type: oauth2
    secret_env: DIRECTORY_API_KEY   # static bearer token, only used without token_url
    oauth2:
      token_url: https://login.example.com/oauth/token
      client_id: gca-license-portal
      client_secret_env: DIRECTORY_OAUTH_CLIENT_SECRET   # env var filled from Secret Manager
      scopes: [people.read]         # optional
      params: { audience: directory }   # optional extra form parameters of the token request
      auth_style: header            # header (HTTP Basic, default) | body (client_id / client_secret in the form)
      expiry_margin: 60s            # the token is renewed this long before its expiry
      timeout: 10s                  # of one token request
  fields:
    status: items.0.state
    site: items.0.site
    business_unit: items.0.unit
    role_code: items.0.roleCode      # ignored when role_code.path is set
  role_code:                        # optional second call
    base_url: ""                    # default: directory.base_url
    path: /positions/{key}          # or without {key}: the key goes in key_param
    key_param: key
    key_field: items.0.position.id  # where the key is in the person answer
    field: role.code                # where the role code is in the second answer
  cache:
    ttl: 10m                        # 0 (default) = no cache
    max_entries: 10000
```

| Part | Behaviour |
|---|---|
| Token | Requested on first use, kept in memory until `expiry_margin` before its expiry (`expires_in`; 5 minutes when the endpoint does not say). Concurrent lookups share **one** token request. A `401` of the directory drops the token, requests a new one and retries **once**. The token request never follows a redirect. |
| Static token | `type: oauth2` without `token_url`: the key of `secret_env` is sent as `Authorization: Bearer`, no token request, no retry on 401. |
| Role code | When `role_code.path` is set, the role code comes from the second call. A person without key, or whose key is unknown to the second endpoint (404), has **no role code** (functional KO, like an empty role code in the person answer). Any other failure of the second call is "directory unavailable". |
| Cache | Found accounts only, per e-mail, for `ttl`, at most `max_entries` (expired entries evicted first). *Not found* and failures are never cached. In memory: one cache per Cloud Run instance and per job execution. Within `ttl`, *Re-check directory* and the monthly re-check may see the cached answer: keep it short (minutes). Cached answers are not counted in the technical KPIs. |
| Unavailable vs not found | *Not found* = `404` of the person lookup, or an empty `exists_field`. Everything else — timeout, network, `5xx`, `401` / `403`, token endpoint failure (its `404` included), invalid answer, failed role code call — is **unavailable**: the request stops and the user retries, it is never a functional KO (`directory.IsNotFound` / `directory.IsUnavailable`). |
| Secrets | The client secret only exists in Secret Manager and in the process memory. Tokens, the client secret and `Authorization` headers are never logged; a token endpoint error is reported by its HTTP status and OAuth2 error code only. E-mails and keys are escaped in URLs. |

Client secret: create the secret and its first version, then give its **name** to Terraform (`directory_oauth_client_secret`), which grants read access to the runtime service accounts and fills `DIRECTORY_OAUTH_CLIENT_SECRET`:

```bash
printf '%s' "$CLIENT_SECRET" | gcloud secrets create gcalm-directory-oauth-client-secret --replication-policy=automatic --data-file=-
# terraform.tfvars: directory_oauth_client_secret = "gcalm-directory-oauth-client-secret"
```

`gcalm-directory-api-key` must still hold a version (Cloud Run resolves every declared secret), even if unused with a token endpoint: any placeholder value.

## Outcomes

| Directory answer | Outcome | User sees |
|---|---|---|
| 200 + eligible (`policy.eligibility`) | ✅ OK | site, BU, masked role code, then submission |
| 200 + status KO / no role code / bad format / role code not in the allowlist table | 🔴 functional KO | reason + *Withdraw* / *Escalate* |
| external account (`*.external@`), whatever the answer | 🔴 functional KO | *External accounts are never approved automatically* + *Escalate* |
| 404 (or empty `exists_field`) | 🔴 functional KO | "account not found" |
| timeout (5 s), 5xx, 429, network, 401, token endpoint or role code call failure | 🟠 technical KO → **process stopped** | *"Enterprise directory unavailable — try again in a few minutes"*; nothing buffered |

## Simulator

`DIRECTORY_MODE=simulated` (in-process) or the `cmd/edsim` HTTP server (docker compose). Deterministic per e-mail (placeholder site `S01`…`S12`, 3-digit business unit, 8-hex role code). Markers in the local part (tokens separated by `.`, `+`, `-`, `_`) trigger edge cases:

| Marker | Example | Effect |
|---|---|---|
| `ko` | `john.ko@example.com` | account status KO |
| `norole` | `emma.norole@example.com` | empty role code |
| `ghost` | `max.ghost@example.com` | 404 |
| `edslow` | `lucas.edslow@example.com` | hangs → timeout → "directory unavailable" |
| `ederr` | `a.ederr@example.com` | HTTP 503 → "directory unavailable" |
| `badrole` | `tom.badrole@example.com` | valid role code **not in the allowlist** (`0badc0de`) |

The simulator draws role codes from 12 fixed values (`directory.SimulatorRoleCodes`), all present in the allowlist of the demo data, so ordinary demo users are approved automatically.

`DIRECTORY_SIM_FAILURE_RATE` adds random 500 / 503 / timeouts (feeds the technical KPIs). The fake Google API has its own markers: `slow` (first assign hangs), `iamslow` (first credentials grant hangs), `idle` (never uses the license).

## Load and availability

Two sources of calls: **user requests** (step 5 of the form) and the **monthly re-check** (one call per active license per month, nightly, spread over the month, 4 calls in parallel at most). *Observability → Technical KPIs → Enterprise directory — load & availability* shows both per day with the availability (calls the directory answered — OK or unknown account — divided by all calls). Errors by type (timeout, 5xx, 4xx, network, rate limiting) are in the next chart. A drop of availability during the re-check window (02:30) means the directory does not hold the batch: lower `policy.directory_recheck.concurrency`.
