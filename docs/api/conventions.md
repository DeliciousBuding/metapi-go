# Standard Conventions & Patterns

> **Index**: back to [API Reference](../api.md). This file is the Conventions, auth model, response formats, billing, security, CORS & trusted IPs domain split out of the pre-`docs/api/` `docs/api.md`.


**Last updated**: 2026-10-19
**Coverage note**: every `/api` route registered by the Go server gets a `### METHOD /path` detail section — the authoritative route list is the [Admin Route Inventory](routes-inventory.md#admin-route-inventory). Backward-compat aliases (e.g. `GET /api/stats/model-prices`) are documented as aliases rather than duplicating the canonical handler.

Base URL: `http://localhost:4000/api`

All admin endpoints authenticate via the **#1034 session model** (dual track):

1. **Session track (UI)**: `POST /api/auth/login` exchanges the master token
   for a server-side session carried in the HttpOnly `metapi_session` cookie
   (SameSite=Strict; Secure follows the request protocol unless
   `ADMIN_SESSION_COOKIE_SECURE` overrides). Sessions slide on activity
   (`ADMIN_SESSION_TTL_MINUTES`, default 720), die on logout, and are all
   revoked when the master token rotates.
2. **Bearer track (automation)**: `Authorization: Bearer <AUTH_TOKEN>` keeps
   working for external scripts, exactly as before:

```
Authorization: Bearer <AUTH_TOKEN>
```

Failed authentication (401/403) is rate limited — the per-IP limiter runs
**before** auth, and `/api/auth/*` additionally sits behind a strict bucket
(`AUTH_RATE_LIMIT_RPS`/`AUTH_RATE_LIMIT_BURST`, default 10/20).

### Sensitive operations (master-token re-confirmation)

Backup export, downstream-key export and master-token rotation additionally
require the master token in the `X-Admin-Confirm-Token` header, even with a
live session. Without it they answer `403 {"error":"...","reauthRequired":true}`
and the UI prompts for the token:

- `GET /api/settings/backup/export`
- `GET /api/settings/backup/webdav/export`
- `POST /api/settings/backup/import`
- `POST /api/settings/backup/webdav/import`
- `PUT /api/settings/backup/webdav`
- `POST /api/settings/database/migrate`
- `POST /api/settings/database/test-connection`
- `POST /api/settings/system-proxy/test`
- `POST /api/settings/maintenance/factory-reset`
- `POST /api/settings/maintenance/clear-usage`
- `POST /api/settings/auth/change`

Master-token rotation omits `newToken` in the UI: the server generates a
32-byte random token, returns it once in the response (`newToken`), persists
it, and updates `DATA_DIR/admin-token` (0600). Automation may still supply an
explicit `newToken` of at least 16 characters.
- `GET /api/downstream-keys/:id/export`
- `POST /api/downstream-keys`
- `POST /api/downstream-keys/batch`
- `GET /api/account-tokens/:id/value`

Field-level confirmation applies to credential-bearing edits that are part of
otherwise ordinary updates: rotating a downstream key's `key`, setting a
downstream key/site/account `proxyUrl`, and changing egress or notification
destinations in `PUT /api/settings/runtime` (`systemProxyUrl`,
`telegramApiBaseUrl`/`telegramBotToken`/`telegramChatId`, `adminIpAllowlist`,
SMTP fields, webhook URLs).
- `PUT /api/settings/runtime` when the body touches egress/notification
  destinations or the admin IP allowlist
- Site, account, downstream-key and OAuth-connection writes that set a
  non-empty `proxyUrl` (the field reroutes stored upstream credentials);
  downstream-key updates that rotate `key` are gated as well. Clearing a proxy
  or editing unrelated metadata stays available with a session alone.

`proxyUrl` values are validated before they are stored: the accepted schemes
are `http`, `https`, `socks5` and `socks5h`, a host is required, and whitespace
or control characters are rejected with `400`. Private/loopback proxy targets
remain allowed because internal proxies are a legitimate deployment; outbound
destination guarding is a separate control.

## Response Format

All responses are JSON (`Content-Type: application/json`) with camelCase
field names. There is no single global envelope; the shape depends on the
endpoint family (the frontend consumes all of the shapes below):

### Success (2xx)

- **Resource lists (legacy shape)**: a bare JSON array of objects
  (`GET /api/sites`, `GET /api/routes` without `?page`, `GET /api/account-tokens`).
- **Paginated lists**: `{ "items": [...], "total": N, "page": N, "pageSize": N }`
  (`GET /api/channels`, `GET /api/accounts?page=`, `GET /api/routes?page=`,
  `GET /api/downstream-keys?page=`, `GET /api/checkin/logs`).
  `total` is the true filtered row count, not the page size.
- **Snapshot lists**: `{ "generatedAt": "...", "accounts": [...], "sites": [...] }`
  (`GET /api/accounts` without `?page`).
- **Operation results**: `{ "success": true, ... }` with operation-specific
  fields (`POST /api/routes/rebuild`, downstream-keys summary, batch
  endpoints). Batch endpoints report partial failures per item.

### Error (non-2xx)

Failures always use a non-2xx status code (never HTTP 200 with an error
body). The unified error body is:

```json
{
  "error": "Error description",
  "errorCode": "optional machine-readable identifier",
  "request_id": "optional correlation id"
}
```

- `error` is the human-readable message. It is for display only — clients
  must never branch on its text when a registered `errorCode` exists.
- `errorCode` is an **optional, additive** machine-readable identifier for
  the failure class (see the registry below). It is present only on
  endpoints that have registered a code; every other error body is
  byte-identical to the pre-existing shape (no `errorCode` key at all).
  Clients that ignore `errorCode` observe no change.
- `request_id` is additive and omitted when no request ID is present.

A few legacy endpoints (some batch/500 paths under `/api/accounts`, sites
import) still answer with the TS-era `{ "message": "Error description" }`
shape; the frontend reads both keys, so both forms surface identically.

HTTP status codes: 200 (OK), 201 (Created), 202 (Accepted), 400 (Bad Request), 401 (Unauthorized), 404 (Not Found), 500 (Internal Server Error).

#### errorCode convention and registry

`errorCode` values are stable **camelCase** identifiers (matching the
project-wide camelCase JSON rule). Codes are only introduced for real call
sites; this table is the registry and grows deliberately. Constants live in
`handler/admin/error_codes.go` (admin handlers) and `auth/admin.go` +
`auth/reauth.go` (auth middleware) and are pinned by the respective
`*_test.go`.

| errorCode               | Status | Where                                          | Meaning                                                        |
| ----------------------- | ------ | ---------------------------------------------- | -------------------------------------------------------------- |
| `invalidId`             | 400    | any `/api/.../{id}` route (pathID helper)      | path ID missing, non-numeric or non-positive                   |
| `invalidDatabaseType`   | 400    | `/api/settings/database/*`                     | runtime-database dialect is neither `sqlite` nor `postgres`    |
| `emptyMigrationTarget`  | 400    | `POST /api/settings/database/migrate`          | target connection string is blank                              |
| `sameMigrationTarget`   | 400    | `POST /api/settings/database/migrate`          | target resolves to the currently-running database (rejected)   |
| `authSessionExpired`    | 401    | all admin routes (auth middleware)             | session cookie presented but unknown/expired                   |
| `authMissingCredential` | 401    | all admin routes (auth middleware)             | no Authorization header and no session cookie                  |
| `upstreamLoginFailed`   | 401    | `POST /api/accounts/login`                     | upstream password binding failed. Keep the admin session.       |
| `authInvalidToken`      | 403    | all admin routes (auth middleware)             | login or Bearer master-token mismatch                          |
| `authCrossSiteRejected` | 403    | admin and user writes                         | origin check failed. Optional `reason: httpsProxySchemeMismatch` identifies an HTTPS Origin seen by an HTTP backend |
| `authIpBlocked`         | 403    | all admin routes (auth middleware)             | client IP not on the admin allowlist                           |
| `authReauthRequired`    | 403    | sensitive admin routes (reauth gate)           | sensitive op needs master-token confirmation (`reauthRequired`) |
| `invalidSettingsValue` | 400    | `PUT /api/settings/runtime` (apply validation funnel) | settings body carries an invalid field value |
| `operationNotSupported` | 400    | `/api/account-tokens*` (API-key connections)   | operation not supported for this connection type |
| `resourceDisabled`     | 503    | `/api/routes/decision*`, `/api/models/verify-batch` (engine/scheduler not configured) | capability currently unavailable |
| `operationNotImplemented` | 501    | `POST /api/test/chat` without `channelId`/`siteId`/`forcedChannelId` | honest residual — full path/multipart matrix not implemented (no fake success) |
| `accountNotFound`       | 404    | `/api/accounts*`, `/api/account-tokens*`, `/api/accounts/health/refresh` | referenced account does not exist |
| `tokenNotFound`         | 404    | `/api/account-tokens*`                        | referenced account token does not exist |
| `routeNotFound`         | 404    | `/api/routes*`                               | referenced token route does not exist |
| `channelNotFound`       | 404    | `/api/channels/{channelId}`                  | referenced route channel id is missing/non-positive |
| `siteNotFound`          | 404    | `/api/sites*`, `/api/accounts*`, `/api/site-announcements/sync` | referenced site does not exist |
| `resourceLoadFailed`    | 500    | `/api/accounts*`, `/api/sites*`, `/api/channels*`, `/api/stats*`, `/api/token-routes*`, `/api/checkin/*`, `/api/downstream-keys*`, `/api/announcements*`, `/api/events*`, `/api/oauth*`, `/api/models/*`, `/api/tags*`, `/api/probe-history*`, `/api/resin*` | read-path query failed; entity data could not be loaded |

Frontend note: the admin UI historically detected the same-target migration
rejection by substring-matching the message text; it should migrate to
`errorCode === "sameMigrationTarget"`.

The admin JSON client treats a `401` as session expiry except for
`upstreamLoginFailed` on `POST /api/accounts/login`. A `403` with
`authInvalidToken` also clears the session. The `reauthRequired: true`
flag prompts for the master token and keeps the session.

## Request Body Rules

Request bodies are capped at 20 MiB by the HTTP router. Admin JSON handlers also apply the same cap when decoding, so direct route handlers still read bounded input.

Admin JSON requests must contain one JSON value. Duplicate object keys and trailing JSON values are rejected with `400`.

---

## Billing & Currency

All money fields are denominated in **US dollars (USD)** — `balance`, `quota`, `balanceUsed`, `todayIncome`, `todayQuotaConsumption`, `unitCost`, `estimatedCost`, and the per-million pricing rates. There is no RMB path or multi-tenant wallet; the admin console renders `$` as a fixed currency symbol (not translatable interface copy).

Upstream balance semantics: NewAPI/OneAPI-family platforms expose integer `quota` where **1 USD = 500000 quota**; the `veloera` adapter uses **1 USD = 1000000 quota**. Platform adapters normalize to USD at the boundary (`quota / divisor`), so the API and frontend never carry raw upstream quota.

Pricing is ratio-based: `modelRatio` / `completionRatio` / `groupRatio` are multipliers over a base rate. At ratio 1, input costs **$2 per 1M tokens** (the NewAPI `0.002`/1K convention); output uses `modelRatio × completionRatio`, and prompt-cache tiers use `cacheRatio` / `cacheCreationRatio` (Claude defaults 0.10 / 1.25). Per-million rates and `estimatedCost` are estimates, never account-priced; `unitCost` is a display/planning field.

---

## Security Notes

### LDOH monitor proxy

The `/monitor-proxy/ldoh/*` admin surface proxies an upstream LDOH dashboard. The base URL is configurable via `LDOH_BASE_URL` (default `https://ldoh.105117.xyz`). The `LDOH_BASE_URL` env var lets operators redirect the monitor iframe at a self-hosted LDOH instance without rebuilding.

**At-rest cookie concern**: The upstream LDOH session cookie (`ld_auth_session=…`) is stored **plaintext** in the `settings` table (key `monitor_ldoh_cookie`). Anyone with read access to the database can impersonate the LDOH session until it expires upstream. This is an accepted short-term trade-off; a future improvement should encrypt this secret at rest (e.g. AES-GCM keyed by `ACCOUNT_CREDENTIAL_SECRET`). Treat database read access as equivalent to LDOH credential disclosure until then.

**Error leakage**: Upstream request failures return a generic `"LDOH upstream request failed"` message to the browser. The full error (DNS/TLS/network details) is logged server-side via `slog` only, preventing upstream topology leakage to end users.

### Site upstream SSRF hardening (proxy data plane)

Site URLs are operator input, so they are guarded at two layers:

1. **URL validation** on every write path — single-site create/update, bulk site
   import, and both backup import formats (`IsForbiddenSiteTargetURL` /
   `SanitizeImportedSiteRows`, applied to `url`, `externalCheckinUrl`,
   `proxyUrl`, and every `site_api_endpoints.url`). Import preview uses the same
   rule as the import itself, and rejected rows are reported explicitly instead
   of being dropped silently.
2. **Dial-time guard** on the data plane (`internal/ssrf.NewSiteDialContext`,
   enabled through `httpclient.Options.SiteDialGuard` on the proxy executor,
   the SSE stream transport, the fallback dispatch clients, and the channel
   health probe transport). The hostname is resolved exactly once, every answer
   is checked, and the connection is pinned to an already-validated IP — so a
   hostname that passes validation and then re-resolves (DNS rebinding) cannot
   reach a different address. Cross-origin and HTTPS→HTTP redirects are refused
   separately by the shared redirect policy.

Blocked: cloud metadata endpoints (`169.254.169.254`, `100.100.100.200`,
`fd00:ec2::254`, `fd20:ce::254`, and the `metadata` / `metadata.google.internal`
aliases), link-local, multicast, and unspecified/reserved ranges. Backup import
also applies the same rule to `upstream_channels.base_url`.

Deliberately allowed: loopback, RFC 1918, and IPv6 ULA. Self-hosted upstreams
(a local new-api, one-api, sub2api, or LiteLLM gateway) are a first-class
Metapi deployment shape, so the guard blocks metadata exfiltration without
blocking operator infrastructure.

### WebDAV backup SSRF hardening

WebDAV import/export URLs (`fileUrl`) are validated against SSRF at two layers:

1. **URL validation** (`isValidWebdavFileURL`): rejects schemes other than `http`/`https`, embedded userinfo, invalid ports, `localhost` hostnames, and literal IP addresses in private (RFC 1918), loopback (127.0.0.0/8, ::1), link-local (169.254.0.0/16, fe80::/10 — blocks cloud metadata endpoints like 169.254.169.254), multicast, and unspecified (0.0.0.0/8, ::) ranges.
2. **Dial-time guard** (`internal/ssrf.NewPublicOnlyDialContext`, or
   `NewSiteDialContext` when the operator sets the private-target escape hatch):
   resolves the hostname and rejects any resolved IP in the same unsafe ranges,
   then dials the already-checked IP. Validating and re-resolving separately
   would leave a DNS-rebinding TOCTOU window.

Redirect targets are validated with the same `isValidWebdavFileURL` check before being followed (max 5 redirects; HTTPS-to-HTTP downgrades refused).

### Notification, SMTP and catalog-source outbound targets

Targets that a session — not an operator-only data-plane configuration — can
repoint use the stricter public-only policy (`internal/ssrf`): notification
webhooks plus Telegram, the SMTP conversation, and pricing-catalog source
URLs. Loopback, RFC 1918, IPv6 ULA (including metadata endpoints inside it),
link-local/metadata, multicast and the whole `0.0.0.0/8` block are refused at
dial time, and the validated DNS answer is pinned. Telegram responses are
never echoed back into admin-visible errors. SMTP ports are restricted to
25/465/587 unless `SMTP_ALLOW_CUSTOM_PORT=true` is set explicitly.

Site upstreams remain on the operator policy above: private addresses are
allowed because self-hosted gateways are a supported deployment shape.

## Optional request bodies

Admin actions that accept an omitted JSON body also accept an empty body or
JSON whitespace. A supplied body must be a single valid non-null value of the
expected type. Malformed, truncated or duplicate-key input returns 400 before
work starts. Oversized optional bodies return 413. For account token sync,
a failure to list accounts returns 500 with `resourceLoadFailed` in wait mode
or fails the queued task. An empty account list remains a successful result.

## Browser CORS

Admin routes under `/api/*` are same-origin by default. Set `ADMIN_CORS_ALLOWED_ORIGINS` to a comma-separated list of exact trusted `http(s)` browser origins only when the admin UI is hosted separately. Wildcards, paths, query strings, and fragments are rejected. Proxy routes and health/metrics endpoints retain wildcard CORS.

For browser writes, an HTTPS Origin matching the exact request host and port
plus `Sec-Fetch-Site: same-origin` can establish a same-origin request even
when the reverse proxy terminates TLS. A trusted forwarded protocol still
takes precedence. A same-site or cross-site request requires an explicit
admin origin exception. User routes never use those exceptions.

## Trusted Client IPs

Forwarded client IP headers are ignored by default. Set `TRUSTED_PROXY_CIDRS` only for reverse-proxy source ranges you control; admin IP allowlists and rate limits otherwise use the direct peer IP. When the peer is trusted, `X-Forwarded-For` is resolved from the right: trusted proxy hops are skipped and the first address outside `TRUSTED_PROXY_CIDRS` is used, so a client cannot forge its own identity by prepending a value. `X-Real-IP` is only consulted when `X-Forwarded-For` carries no parsable address.

The same trusted-peer gate controls `X-Forwarded-Proto` (whether session/monitor cookies get `Secure` and which scheme exported key URLs use) and `X-Forwarded-Host` (an export-base fallback only when the proxy rewrote `Host` to empty). Direct clients cannot spoof either header into these decisions; `SERVER_ADDRESS` overrides the request-derived export base entirely.
