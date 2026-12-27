# Accounts & Credentials

> **Index**: back to [API Reference](../api.md). This file is the Accounts, account tokens & rebind domain split out of the pre-`docs/api/` `docs/api.md`.

## Accounts

### GET /api/accounts, POST /api/accounts

List accounts. Create a new account.

**Query params** (GET): `page`/`pageSize` — when `page` is present the
endpoint returns the shared `{ items, total, page, pageSize, generatedAt,
 sites }` envelope (`page` is 1-based, `pageSize` clamps to 1–200; the
snapshot cache is bypassed so each page uses a bounded query); when `page` is
absent it keeps the legacy `{ generatedAt, accounts, sites }` snapshot shape.

The `sites` array is still returned on paged responses so the page's site
filter and create form keep working without a second full-fleet request. Its
entries follow the site read policy (`apiKeyMasked` / `hasApiKey`, no
`cfClearance`).

**Body** (create, optional): `proxyUrl` — per-account egress proxy stored in `extraConfig.proxyUrl`; accepted schemes are `http://`, `https://`, `socks5://`, `socks5h://` (SOCKS5 runs natively on Go's `net/http` transport). Invalid schemes return `400`.

For a verified Sub2API session (including `auto` detected as `session`), send
`refreshToken` and `tokenExpiresAt` at the top level. The server trims the
refresh token and stores valid values under `extraConfig.sub2apiAuth`. Expiry
uses Unix milliseconds and also accepts legacy Unix seconds. API keys never
acquire managed refresh credentials. Single-account creation returns
`accessTokenMasked` and does not echo the supplied credentials.

### PUT /api/accounts/:id, DELETE /api/accounts/:id

Update or delete an account. This build does not expose `GET /api/accounts/:id`;
read account rows from `GET /api/accounts`, including its paginated form.

**`proxyUrl` update semantics**: field omitted → keep the stored proxy; present with a value → replace (same scheme validation as create); present empty (`""`) → delete `extraConfig.proxyUrl`.

**Credential redaction**: admin account responses never carry plaintext
credentials. The update response carries `accessTokenMasked` / `apiTokenMasked`
instead of plaintext `accessToken` / `apiToken`, and the same policy is applied
recursively inside `extraConfig`: credential-shaped keys (`*token*`, `*secret*`,
`*cipher*`, `*password*`, `apiKey`) are removed, including
`oauth.refreshToken` / `idToken` / `sessionToken` / `accessToken`,
`sub2apiAuth.refreshToken`, and `autoRelogin.passwordCipher`. Display metadata
such as the OAuth provider/e-mail, `tokenExpiresAt`, and proxy settings is
preserved. This is the same contract `GET /api/accounts` and `POST /api/search`
answer with, so a no-op update cannot be used to harvest what the list surface
withholds. Revealing a stored secret stays an explicit act
(`GET /api/account-tokens/{id}/value`). The credential-provisioning responses
keep returning what they obtained — `POST /api/accounts/login` hands back the
session token it just logged in with, `POST /api/accounts/verify-token` the API
token it discovered — because in those two the caller never had it. Account
list responses are sent with
`Cache-Control: no-store, no-cache, must-revalidate, private, max-age=0`.

### GET /api/accounts/probe-history

Recent background model-probe history per account — the data behind the row-level probe health bars on the accounts page. One bounded query covers every account that has history (windowed to the newest `limit` results each); accounts without probes are omitted from `items`. Rows recorded without a channel (account-level probes) are included here.

**Query params**: `limit` — results per account, clamped to 1–50 (default 20).

**Response** (200): `{ "limit": 20, "items": [ { "accountId": 5, "results": [ { "id": 402, "status": "failure", "latencyMs": null, "httpStatus": 401, "errorText": "unauthorized", "modelName": "gpt-4o", "createdAt": "2026-08-28T02:00:00Z" } ] } ] }`

`status` shares the probe vocabulary: `success` | `failure` | `inconclusive` | `skipped`. Results are ordered newest-first within each account.

Account creation (single Session/API-key import and batch API-key import) now
initializes the persisted model inventory immediately. Session relay-token sync
runs before discovery, so a successful token paste does not leave routing empty
until the periodic scheduler. `modelCount` reports the initialized inventory;
`modelRefresh` carries the same detailed result as password login. A discovery
failure is partial initialization: the verified account remains saved and the
failure is explicit. `skipModelFetch: true` performs no model probe and returns
`modelRefresh.skipped: true` rather than claiming model readiness.

### POST /api/accounts/login

Log in against the site with username/password and create the account — or update the existing one for `(siteId, username)` — with the session token and an encrypted `autoRelogin` credential (`extraConfig.credentialMode = session`).

For a modern New API dashboard login, Metapi exchanges the short-lived session
credential for a durable personal access token (PAT), then revokes the temporary
login session. Current New API uses scoped PATs: Metapi requests only the
profile, wallet/check-in and relay-key permissions it uses, with verification
bound to that grant. Rebinding the same account reuses a stored, active PAT
when the upstream listing confirms its ownership and permissions. If the grant
is insufficient, update it in New API or import a suitable PAT; Metapi will
not mint another token on every login. If the exchange cannot complete, binding
fails rather than storing a session that will soon expire. A relay API key is a
separate credential.

AnyRouter uses this same exchange. Its login and password verification use
the site's advertised password encryption key when required. Interactive
verification requires manual PAT import. A new account starts with scheduled
check-in enabled. Rebinding preserves the existing check-in setting, proxy
and other preferences. It replaces the saved login, discards stale refresh
credentials and expiry, and records only the user ID supplied by this login.

The server returns `409` without replacing a credential if multiple accounts
match, the name belongs to an API-key or OAuth connection, the stored and
returned user IDs conflict, or the binding changes during login.

Single-account creation and password login return `checkinStatus`.
AnyRouter and scoped New API sessions probe the profile and wallet by GET.
A failure to read the wallet does not discard the account or imply write
access. Other adapters report `legacy` or `unsupported` without a write probe.

**Body**: `{ "siteId": 3, "username": "me@example.com", "password": "..." }` — `siteId`/`username`/`password` are required. Unsupported platforms return `400`.

An upstream login failure returns `401` with `errorCode: "upstreamLoginFailed"`.
Keep the admin session and display the error. The same endpoint returns
`401` with `authSessionExpired` or `authMissingCredential` when admin
authentication fails. A successful login returns the session it obtained
in `account.accessToken`. The response omits stored password ciphertext and
keeps `account.apiToken` null even if a relay key is present.

**Response** (200, current New API example): `{ "success": true, "account": { "id": 12, "siteId": 3, "username": "me@example.com", "accessToken": "nap_...", "apiToken": null, "balance": 9.5, "status": "active", "isPinned": false, "sortOrder": 1, "checkinEnabled": true, "extraConfig": "{}", "createdAt": "...", "updatedAt": "..." }, "apiTokenFound": false, "tokenCount": 1, "reusedAccount": false }`

### POST /api/accounts/verify-token

Verify an access token against the site (token type, models, user info, balance) without saving it.

For New API and AnyRouter, paste a dashboard personal access token
(`nap_…`) in session mode. Verification uses `profile:read` and checks a
supplied user ID against the profile. Daily check-in additionally needs
`wallet:read` and `wallet:write`. Relay key inventory and reveal are
separate permissions checked by token sync after binding. The API key field
rejects dashboard PATs even when model discovery is disabled. For these PATs,
`apiTokenFound: false` during verification does not describe the key inventory.

**Body**: `{ "siteId": 3, "accessToken": "nap_...", "platformUserId": 123, "credentialMode": "session" }` — `accessToken` is required.
**Response**: `{ success, tokenType, modelCount, models, userInfo, balance, apiToken, apiTokenFound }` — 400 `token verification failed` when the token type is unknown.

### POST /api/accounts/batch, POST /api/accounts/health/refresh

Batch enable/disable/delete/balance-refresh accounts, or refresh runtime health (balance probe + persisted runtime health) for all accounts or one account.

**Body** (batch): `{ "ids": [1, 2], "action": "enable|disable|delete|refreshBalance" }` — deletes trigger a route rebuild; enable/disable invalidate the routing cache. Response: `{ success, successIds, failedItems, skippedItems }` (`skippedItems` only for `refreshBalance`).
**Body** (health): `{ "accountId": 5, "wait": true }` (default `wait: false` = background task).
**Response** (health, wait): `{ success, summary: { total, healthy, unhealthy, degraded, disabled, unknown, success, failed, skipped }, results: [{ accountId, status, state, reason, message, proxyOnly? }], message }` — `status` is `success` | `failed` | `skipped`; `state` is the persisted runtime-health state. Queued: `202 { success, queued, reused, jobId, taskId, status, message }`; progress via `GET /api/tasks/{id}`.

### POST /api/accounts/{id}/balance

Refresh one account's balance now. Disabled accounts or sites and API keys
without a supported wallet return stored values with `skipped: true`.
Use `capabilities.canRefreshBalance` to decide whether to offer a refresh.

DeepSeek and Moonshot API keys can query their own wallets at the official
HTTPS endpoints (`api.deepseek.com`, `api.moonshot.cn`, `api.moonshot.ai`).
Use an OpenAI-compatible root or `/v1` URL, or the Claude-compatible
`/anthropic` URL. This excludes Kimi Coding Plan. These requests cannot sign
in or check in. The same lookup runs for scheduled and batch refreshes.

Official wallets report a balance in USD after conversion. CNY is divided
by a fixed 7 CNY per USD. When applicable, `balanceConversion` contains
`cny`, `cnyPerUsd` and any separate `usd` amount. `balanceUsed` and `quota`
are null when unreported. In that case no daily usage snapshot is inferred.
If the account, credential or site changes during a probe, refresh again
using the current settings. An old response cannot restore a disabled account.

**Response**: `{ balance, balanceUsed, quota, skipped, reason }` — `reason` is `account_disabled` | `site_disabled` | `proxy_only` when skipped; 404 for unknown account or unsupported platform, 502 on upstream failure.

### GET /api/accounts/{id}/models, POST /api/accounts/{id}/models/manual

The account's proven model list (with site-disabled and operator-pinned flags) and the pinned manual-model upsert.

**Response** (GET): `{ siteId, siteName, models: [{ name, latencyMs, disabled, isManual }], totalCount, disabledCount }`.
**Body** (manual): `{ "models": ["gpt-4o"] }` — upserts `model_availability` rows with `is_manual = true`, invalidates the routing cache. `{ "success": true }`; empty model list is 400.

### POST /api/accounts/{id}/rebind-session

Replace a session account's access token (session-credential rebind; Sub2API auth merges `refreshToken`/`tokenExpiresAt` into `extraConfig.sub2apiAuth`).

**Body**: `{ "accessToken": "sk-...", "refreshToken": "...", "tokenExpiresAt": 1710000000 }` — `accessToken` is required (400 otherwise).
**Response**: `{ success, account, tokenType: "session", credentialMode: "session", capabilities, apiTokenFound: false }` — `account` is redacted like the update response (`accessTokenMasked` / `apiTokenMasked`, no plaintext credentials): the caller supplied the new session token itself, and the stored `apiToken` is not this endpoint's to disclose.

---

## Account Tokens

### GET /api/account-tokens, POST /api/account-tokens

List all account tokens, optionally filtered by `accountId`.

Create an upstream token by omitting `token` (or leaving it empty):
`{ "accountId": 7, "name": "relay", "group": "default", "unlimitedQuota": false, "remainQuota": 25000, "allowIps": "127.0.0.1" }`.
The account must have a working management/session credential. The upstream issues
its token, then Metapi synchronizes its real value and selects the account default.
`expiredTime` optionally sets a Unix-seconds expiry; `unlimitedQuota` defaults to
`true`, so a finite token must explicitly send `false` and `remainQuota`.

Supplying `token` instead imports an existing value locally; it does not change
that token's limits at the upstream. The account detail form supports both paths:
leave the value empty to create upstream, or paste an existing value to import.
An API-key-only connection cannot create/manage separate upstream tokens.

### PUT /api/account-tokens/:id, DELETE /api/account-tokens/:id

Update or delete an account token. Updates accept `name`, `token`, `group`,
`enabled`, `isDefault`, and `source`; omitted values are preserved. A metadata-only
edit leaves `token` out of the request, keeping the stored secret unchanged.
Quota, expiry, and IP restrictions are upstream-creation options, not token-update
fields; manage an existing token's restrictions at the upstream site. Updates
return the masked token projection (`tokenMasked`, never the stored `token`); use
the explicit `/value` endpoint when the caller needs to reveal a credential.

For an enabled New API account with a usable credential, deletion resolves masked
list keys through the ownership-checked key endpoint before deleting the matching
upstream token. A refused/incomplete key lookup or a possibly truncated listing
cannot prove absence: the operation fails and retains the local row. Existing
local-only cleanup rules still apply to disabled/unmanaged sites and masked-pending
records; those paths do not claim to remove a remote credential.

### GET /api/account-tokens/{id}/value

Reveal one token for copy, in display and masked forms. API-key connections are refused (400).

**Response**: `{ success, id, name, token, tokenMasked }` — `409` when only a masked placeholder is stored ("待补全令牌").

### GET /api/account-tokens/groups/{accountId}, GET /api/account-tokens/account/{accountId}/default

Upstream token groups of an account, and the account's current default local token (masked).

**Response** (groups): `{ success, groups }`; (default): `{ success, token }` — `token: null` when the account has no default token or is an API-key connection. The default token object uses the masked list shape `{ id, accountId, name, tokenGroup, valueStatus, source, enabled, isDefault, tokenMasked, createdAt, updatedAt }`.

### POST /api/account-tokens/batch, POST /api/account-tokens/{id}/default

Batch enable/disable/delete tokens, or mark one token as the account default (clears the previous default).

**Body** (batch): `{ "ids": [1, 2], "action": "enable|disable|delete" }` — deletion also removes the token upstream; disabling the default token repairs the account default. Response: `{ success, successIds, failedItems }`.
**Response** (default): `{ "success": true }` — 400 for masked-pending tokens and API-key connections.

### POST /api/account-tokens/sync/{accountId}, POST /api/account-tokens/sync-all

Sync one account's tokens from upstream (session credential token list), or all active accounts.

New API listings use 100-token pages and require a stable total, unique token
identities and complete owned-key hydration. Each listing is bounded to 1,000
tokens, 10 listing pages and 8 MiB of decoded token metadata; exceeding a bound
or failing a page/key lookup returns an error, not a partial successful snapshot.
Masked keys are resolved in batches of at most 100 using the same credential.
A legacy flat response is retried with the legacy first-page query. Without a
proven total, those returned tokens can still be synchronized, but absence
cannot revoke or replace the existing default. Deletion may remove a positively
identified owned token; an absent target in an unproven listing is an error,
not proof that the remote credential is gone.

Sub2API follows the selected `/api/v1/keys` or `/api/v1/api-keys` endpoint
through all declared pages, subject to the same limits. A failed or
inconsistent continuation discards the listing. Legacy responses without
a total can add keys but cannot establish that the default key is gone.

**Response** (one): `{ "success": true, "accountId": 12, "status": "synced", "synced": true, "created": 1, "updated": 0, "total": 3, "maskedPending": 0, "defaultTokenId": 7, "message": "..." }` — `status: "skipped"` with `reason` `site_disabled` | `apikey_connection` | `no_access_token` | `no_upstream_tokens` | `unsupported_platform` keeps `synced: false`; sync failures write a `token_sync` error event and answer 502.
**Body** (sync-all): `{ "wait": true }` (default `false` = background task). Wait mode returns `{ success, summary: { total, synced, skipped, failed, created, updated }, results: [...] }`; queued mode returns `202 { success, queued, reused, jobId, taskId, status, message }`.

---
