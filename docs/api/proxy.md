# Proxy-Facing Endpoints

> **Index**: back to [API Reference](../api.md). This file owns the whole proxy data plane: which routes a downstream key can call, and the error shape, header policy and timeouts that apply to all of them.

## Endpoint surface

Two mounts, one contract. Everything below sits behind the same downstream-key
proxy auth (`Authorization: Bearer <downstream key>`), the same per-IP and
per-key rate limits, and the error shape,
header policy and timeouts documented in the next three sections. None of it is
admin surface: these routes never accept an admin token, and `/api/*` never
accepts a downstream key.

Downstream keys are accepted from `Authorization: Bearer <key>`, `x-api-key`,
or `x-goog-api-key`. The `?key=` query parameter is accepted only on the GET
model-list routes (`/v1/models`, `/v1beta/models`, `/gemini/{version}/models`);
every other route requires one of the headers, so relay keys do not end up in
reverse-proxy logs or browser history. Browser WebSocket clients may instead
send `Sec-WebSocket-Protocol: openai-insecure-api-key.<key>`; the server echoes
the selected subprotocol during the upgrade.

`/v1` — the OpenAI-compatible surface:

| Route | What it relays |
| :--- | :--- |
| `POST /v1/chat/completions` | Chat Completions — the main surface |
| `POST /v1/completions` | legacy Completions |
| `POST /v1/messages` | Claude Messages |
| `POST /v1/messages/count_tokens` | Claude token counting |
| `POST /v1/responses` | Responses |
| `POST /v1/responses/compact` | Responses, compact mode |
| `GET /v1/responses` | answers `426`: the upstream GET contract is not proxied |
| `GET /v1/models` | models reachable through your enabled routes |
| `POST /v1/embeddings` | embeddings |
| `POST /v1/rerank` | rerank (OpenAI-compatible and Cohere-style) |
| `POST /v1/search` | web search |
| `POST /v1/images/generations` | image generation |
| `POST /v1/images/edits` | image edit |
| `POST /v1/images/variations` | image variations |
| `POST /v1/audio/speech` | speech generation, including binary output |
| `POST /v1/audio/transcriptions` | multipart audio transcription |
| `POST /v1/audio/translations` | multipart audio translation |
| `POST /v1/moderations` | content moderation |
| `POST /v1/videos` | video task creation |
| `GET /v1/videos/{id}` | video task status |
| `DELETE /v1/videos/{id}` | video task cancel |
| `GET /v1/videos/{id}/content` | content of an owned direct-upstream video task |
| `POST /v1/videos/{id}/remix` | remix an owned direct-upstream video task |
| `POST /v1/systemone` | TypeSafe System One native JSON |
| `POST /v1/alpha/search` | Alpha Search native JSON |
| `POST /v1/decisions` | Native synchronous Decisions JSON |
| `POST /v1/files` | file upload |
| `GET /v1/files` | file list |
| `GET /v1/files/{fileId}` | file metadata |
| `GET /v1/files/{fileId}/content` | file download |
| `DELETE /v1/files/{fileId}` | file delete |
| `GET /v1/models/price-compare` | cross-site price catalog visible to downstream keys |
| `GET /v1/pricing` | price catalog for the models a key can call |

Native client paths — the same relay on the paths a vendor CLI already speaks,
so a client can be pointed at Metapi without rewriting its base path. Registered
at the root, not under `/v1`, with the same proxy auth:

| Route | Client it exists for |
| :--- | :--- |
| `POST /chat/completions` | clients that post Chat Completions to the root |
| `POST /responses` | Codex native Responses |
| `POST /responses/{wildcard}` | Codex native Responses sub-paths |
| `GET /responses` | answers `426`, like its `/v1` twin |
| `GET /responses/{wildcard}` | answers `426`, like its `/v1` twin |
| `GET /v1beta/models` | Gemini clients talking to `generativelanguage.googleapis.com/v1beta` |
| `POST /v1beta/models/{wildcard}` | Gemini `models/{model}:{action}` — the model comes from the path, and `:streamGenerateContent` implies streaming |
| `GET /gemini/{geminiApiVersion}/models` | the same list with an explicit API version segment |
| `POST /gemini/{geminiApiVersion}/models/{wildcard}` | the same relay; the version segment is accepted for path compatibility and does not change behaviour |
| `POST /v1internal::generateContent` | Gemini CLI internal protocol |
| `POST /v1internal::streamGenerateContent` | Gemini CLI internal protocol, streaming |
| `POST /v1internal::countTokens` | Gemini CLI internal protocol, token counting |

Both Gemini list routes accept `pageSize` and `pageToken`. A positive page
size is capped at 1,000. Omitting it or passing zero returns the full visible
list. Pass back `nextPageToken` with the same size to continue. Each page
uses the current key's visible models, so a cursor cannot restore revoked
access. Discovery follows native upstream pages separately from client pages.

Gemini-native bodies are converted in `transform/gemini/generate_content`; the
`/v1` surfaces relay OpenAI-shaped bodies and convert per upstream platform.
Native `:embedContent` and `:batchEmbedContents` use the dedicated Gemini
embedding capability. Batch item model names follow the selected upstream model;
they cannot override route selection or fall back to generation.

### Independent upstream media

Independent channels require the matching [endpoint and model grant](routes.md).
JSON, multipart files and binary media responses use the normal timeout,
cancellation, usage and health accounting. Media requests cannot fall back to
Chat or Responses when the required endpoint is missing. Provider-specific
image adapters can expose image operations through a different wire protocol.

Codex image generation/editing uses the Responses `image_generation` tool.
It accepts one image result (`n` omitted or `1`), with `b64_json` output.
JSON edits accept data URLs; multipart edits accept `image`/`image[]` and `mask`.
Remote HTTP references, URL output and unsupported parameters return 400.
Streaming relays real partial/completed image events, and JSON waits for a
successful Responses terminal event. Reported usage is preserved; missing usage
does not become invented token counts.

Direct video tasks return an opaque `video_direct_` ID. Polling, content, remix
and deletion reload the saved task identity and current route authorization.
The same credential record may rotate its secret; a changed owner, endpoint,
grant, model, disabled route or expired task cannot reuse the old task. The
database stores references and configuration fingerprints rather than a copied
upstream credential. A mapping write failure after task creation returns 502
without submitting a second task; the upstream task may already exist.
Deletion removes the local mapping only after upstream success.

New direct video tasks keep a cumulative usage ledger in
`proxy_video_tasks.accounting_state`. Repeated polling and content downloads
advance only the newly observed token/cost difference; task state, the managed
key's cost, the grant's cost and the task's quota event update in one transaction.
Proxy-log aggregate columns contain that difference, while `billingDetails.observedUsage`
retains the upstream cumulative observation. A task created without usage remains
unknown until usage is reported; the gateway does not invent zero consumption.

The owning key can read, download or delete its existing task after generation
budget is exhausted. The key must still be enabled and unexpired, pass its IP
and source policies, and retain current route access. Creation and remix keep
their normal quota checks. Deleting the task does not erase its quota event.
Tasks created before this ledger retain an unknown historical baseline: they
are not billed again by guessing that previously reported consumption was zero.
Their log `accountingMode` is `legacy_task_untracked`.

Video support describes compatible upstream APIs. HTTP fixture coverage does
not establish availability of a particular vendor's current video service.

Tasks created through a shared upstream channel (an id that does not start with
`video_direct_`) are owned by the downstream key that created them, recorded in
`proxy_video_tasks.owner`. Polling and deletion require a mapping whose owner
matches the caller: a missing mapping, another key's task, or a row written
before owner tracking existed (NULL owner) is answered with 404 and is never
forwarded to the shared upstream account. The mapping is removed only after the
upstream delete succeeds, so a failed delete can be retried.

Seedance and ZenMux video profiles translate `/v1/videos` requests to their
native task APIs. Both support creation, polling and content; only Seedance
supports deletion. Unsupported deletion/remix returns 400 before upstream I/O.
Saved tasks retain their selected video format even if member priority changes.

System One and Alpha Search require a nonempty model and independent grants.
They preserve native JSON fields and numeric precision, apply the routed model
and configured overrides, and reject streaming or multipart requests with 400.
They do not fall back to Chat or Responses. Codex Alpha Search uses its existing
credentials/session metadata without forcing a Responses streaming envelope.

Decisions uses its own independent-channel endpoint and model grant; shared
accounts and OAuth pools do not inherit this permission. Requests require `model`,
nonempty `input` (a string, or an array of `message`, `input_text` and
`input_image` structures) and a nonempty `questions` array. Unknown fields and
numeric precision survive native forwarding; only the routed model and explicit
channel overrides change. Streaming and multipart are rejected before dispatch.
Responses retain their original JSON, including `answers` and provider extensions.
Reported `usage.input_tokens` is accounted by the existing usage owner; missing
usage remains unknown. Ordinary user token budgets currently reject Decisions.
Validated nonempty `answers` counts as output for the configured empty-content
failure check; it does not bypass keyword or explicit-error checks.
This is an audited compatible wire contract, not a claim that any named provider
or subscription currently offers this API.

## Error shape (/v1 surface)

Before streaming begins, Metapi-generated `/v1` failures — auth middleware,
rate limits, body limit, and handler errors — use one OpenAI-compatible envelope so SDKs and upstream-relay
integrations (e.g. new-api consuming Metapi as a channel) parse them uniformly:

```json
{
  "error": {
    "message": "Invalid API key",
    "type": "authentication_error",
    "code": "invalid_api_key",
    "request_id": "present when the ingress middleware set one"
  }
}
```

Status conventions (OpenAI-aligned):

| Case | Status | `type` | `code` |
|------|--------|--------|--------|
| Missing credential | 401 | `authentication_error` | `missing_api_key` |
| Unknown/invalid key | 401 | `authentication_error` | `invalid_api_key` |
| Key disabled / expired | 403 | `permission_error` | `key_disabled` / `key_expired` |
| Key IP policy denied | 403 | `permission_error` | `ip_blocked` / `ip_not_allowed` |
| RPM/TPM rate limit | 429 + `Retry-After` | `rate_limit_error` | `over_rpm` / `over_tpm` / `rate_limit_exceeded` / `global_token_rate_exceeded` |
| Budget exhausted (`maxCost` / `maxRequests`) | 429 | `insufficient_quota` | `insufficient_quota` |
| Body too large | 413 | `invalid_request_error` | — |
| Request body read timeout | 408 | `invalid_request_error` | — |

A timeout while reading JSON or multipart input returns
`request body read timed out`. Its request record has
`reasonCode=request_body_timeout` and no upstream attempt. This is separate
from malformed JSON (400) and an upstream generation timeout.

The admin surface (`/api/*`) keeps the flat `{"error", "errorCode"}` body
documented in [conventions.md](conventions.md); the two contracts never mix
(the global body-limit middleware picks the shape by path prefix).

### Compressed JSON requests

JSON POST bodies support `gzip`, `x-gzip`, `deflate` (zlib), `br`, `zstd`
and `identity`. Send up to four encodings in application order. The route's
size limit applies to the wire body and each decoded layer. Unsupported
encodings return 415, invalid data 400, oversized bodies 413 and read
timeouts 408. Multipart and file uploads keep their original handling.

### Errors inside an upstream SSE response

Chat streams that emit choices require a non-empty `finish_reason` before
`[DONE]`. A stream ending with unfinished choices is recorded as interrupted;
parsed usage is retained. Existing explicit error events keep their error
classification.

Native Gemini streams require completion of each observed candidate or an
explicit prompt block. Missing finish reasons and truncated JSON count as
failures even when the client has already received HTTP 200. Observed usage
is retained.

An explicit error in a readable HTTP 200 SSE response (such as `event: error`,
`response.failed`, or a non-null top-level `error` payload) records a failed
request with HTTP 502 in the proxy log and does not count as channel success.
This does not require `PROXY_ERROR_KEYWORDS` or `PROXY_EMPTY_CONTENT_FAIL`.
The default log classification is `upstream_error_event`; an explicitly
configured keyword match retains its existing classification.

Once SSE headers have been sent, the downstream HTTP 200 and relayed event
bytes remain intact: no channel retry, protocol fallback, or appended JSON
response is attempted. Only usage actually parsed from the stream is recorded.
Ordinary output containing the word "error", `error: null`, and a healthy
client disconnect are not upstream errors; a disconnect cannot erase an
explicit upstream error already observed.

For native Responses, a structurally complete reasoning item with an explicit
`status:null` is relayed with `status:"completed"` in `response.output_item.done`,
in the `response.completed` document and in buffered responses. The enclosing
response must be `completed`; failed or incomplete responses are unchanged.
Missing, failed or malformed statuses and non-reasoning items are also
unchanged. The repair does not invent or extend a terminal.

---

## Header policy (/v1 surface)

The data plane rebuilds the upstream request instead of tunnelling the client
request, so headers cross the proxy in both directions only by explicit policy.

**Client → upstream (allow-list, fill-only).** Applied in this precedence order,
lowest to highest:

1. Allow-listed client protocol headers — `anthropic-version`, `anthropic-beta`,
   `openai-beta`, `user-agent`, and the `x-stainless-*` SDK telemetry namespace.
   Multi-value headers (e.g. several `anthropic-beta` flags) keep every value.
2. Site `custom_headers` and the per-site anti-bot identity (`cf_clearance`,
   browser UA override). Because step 1 is fill-only, a site-level value always
   wins over the client's.
3. The selected account token as `Authorization: Bearer …`. A client can never
   override it.

Credential-bearing client headers are never forwarded: `authorization`,
`x-api-key`, `cookie`, `proxy-*`, hop-by-hop headers, and `x-forwarded-*`. The
downstream key stays a Metapi secret and never reaches the upstream.

`Accept-Encoding` is never forwarded either — not from the client and not from a
site's `custom_headers`. The outbound request reaches the transport without it,
so net/http negotiates `gzip` itself and transparently decodes the answer, which
is what keeps the body readable for usage accounting, `PROXY_ERROR_KEYWORDS` and
the empty-content rule (see
[configuration.md](../configuration.md#upstream-content-encoding)).

Anthropic-native dispatch (`/v1/messages`, including the `/anthropic/v1/messages`
gateway shape) requires `anthropic-version`; when the client does not send one
the API default is used, so an OpenAI-surface request transformed into the
Anthropic shape does not fail upstream validation.

**Upstream → client (allow-list).** Buffered (non-SSE) responses relay only
content-semantic headers: `Content-Type`, `Content-Disposition`,
`Content-Encoding`, `Content-Language`, `Content-Range`, `Accept-Ranges`,
`Cache-Control`, `ETag`, `Last-Modified`, `Location`, `Retry-After`.
`Content-Encoding` only ever describes bytes Metapi actually forwarded: an
encoding Metapi decodes (`gzip`, `deflate`) is re-framed and the header is
dropped, so it survives only when the answer was relayed verbatim because Metapi
does not decode that codec.

Everything else is dropped, which keeps the upstream's identity and state from
leaking through Metapi: vendor fingerprint headers (`X-New-Api-Version` and
similar), `Server` / `Via` / `X-Powered-By` / `Cf-Ray`, upstream `Set-Cookie`,
framing headers (net/http re-frames the buffered body), and upstream
`X-Request-Id` — Metapi's own request id stays authoritative so a client-side
report can be correlated with the proxy log. Upstream rate-limit headers are
dropped for the same reason: the only `X-Ratelimit-*` a client sees describes
its Metapi key/IP budget.

Readable SSE responses are re-framed by Metapi (`text/event-stream`,
`Cache-Control: no-cache`, `X-Accel-Buffering: no`). An unsupported upstream
content encoding stays verbatim with its matching `Content-Encoding` on native
paths; protocol conversion requires a decodable body and fails rather than
leaking an incompatible wire format. Other upstream headers are not relayed.

## Timeouts (/v1 surface)

| Phase | Control | Default |
|---|---|---|
| Request header read | `Server.ReadHeaderTimeout` | 10s |
| Whole request (admin surface) | `Server.ReadTimeout` / `WriteTimeout` | 30s / 60s |
| Upstream connect / TLS | transport dial + handshake | 30s / 10s |
| Upstream response headers | `PROXY_FIRST_BYTE_TIMEOUT_SEC` | SSE: 0 selects 90s; positive values replace it. Buffered calls keep their existing transport/total bounds when 0. |
| Whole upstream request (buffered) | executor ceiling `max(90s, first-byte × 2)` | 90s |
| Response write (proxy surface) | write budget = executor ceiling + 2m | 210s |
| Stream chunk gap | `PROXY_STREAM_IDLE_TIMEOUT_SEC` | see `.env.example` |
| Stream downstream write | `PROXY_STREAM_WRITE_TIMEOUT_SEC` | 60s per write+flush (SSE and native media; `PROXY_SSE_WRITE_TIMEOUT_SEC` is a deprecated alias) |

The proxy surface re-arms its own write deadline (`router.ProxyWriteDeadline`)
from the same source of truth as the executor ceiling, so the write side can
never be shorter than the request side: a buffered response that takes 61–90s
upstream is delivered instead of being cut mid-write. Admin routes keep the
strict 60s `WriteTimeout`.

With a positive `PROXY_FIRST_BYTE_TIMEOUT_SEC`, a conversation request does
not start another full header wait after a stalled attempt exhausts its window.
Receiving an error response such as 401 is already an answer and leaves a
healthy fallback's window available. The observed upstream failure is preserved
instead of being replaced by a generic 503. This budget does not cap a body,
asynchronous media polling/download, or an active SSE stream. Leaving the
setting at `0` retains the historical per-attempt behavior.

Streaming responses are not bounded by total elapsed time at all. Upstream
liveness is enforced per chunk by the idle guard, while the downstream side
re-arms a bounded write deadline around each write+flush and clears it between
chunks. A long reasoning-model stream therefore stays alive as long as chunks
keep arriving, but a client that stops reading cannot pin the relay (and its
concurrency slot) indefinitely.

## Proxy files (`/v1/files`)

OpenAI-compatible Files surface (proxy auth required). Forwards to the selected upstream channel; does not persist customer file bytes on Metapi disk.

| Method | Path | Notes |
|--------|------|--------|
| POST | `/v1/files` | Multipart upload (`file` field). |
| GET | `/v1/files` | List files from upstream. |
| GET | `/v1/files/{fileId}` | File metadata. |
| GET | `/v1/files/{fileId}/content` | File content download. |
| DELETE | `/v1/files/{fileId}` | Delete file. |

Channel selection uses model key: body/multipart `model`, else `?model=`, else `X-Metapi-Files-Model`, else default `gpt-4o`. Residual platforms without a Files API return upstream errors.

Files are isolated per downstream key. An upload records the upstream file id
and the calling key's identity in `proxy_file_objects` (the same owner identity
video tasks use, stable across token rotation). Metadata, content and delete
requests are served only when that record belongs to the caller; everything
else — including files uploaded before ownership tracking existed — is a 404 and
is never forwarded to the shared upstream account. The list response is filtered
to the caller's file ids; a response that cannot be parsed fails with
`502 upstream_error` instead of relaying the account-wide inventory. Delete
removes the record only after upstream success.

Ownership rows ship in `type=all` backups. A backup written before this table
existed restores without them, so those files stay inaccessible (fail closed)
rather than becoming shared.

---

## Downstream Pricing (`/v1/pricing`)

Cross-site effective model price catalog exposed behind downstream-key (ProxyAuth) auth — NOT admin auth. A downstream consumer (中转站) holding a managed key can query effective cross-site model pricing for its own planning. This is a dedicated handler (not the admin `modelPriceCompare` surface): every response is scoped to the key's routing policy, and account identities plus internal cost fields are omitted. The admin `GET /api/models/price-compare` and `GET /api/stats/model-prices` responses are unchanged.

Mounted under `/v1/*` so it inherits ProxyAuth + wildcard CORS.

### GET /v1/pricing

Account prices belong to the account, credential, endpoint and proxy that
produced them. Refresh prices after changing these inputs or upgrading from
snapshots without ownership metadata. A refresh failure can retain an earlier
price only for the same identity.

**Auth**: ProxyAuth (downstream API key), not admin Bearer token.

**Query params**: `model` (optional; exact, case-insensitive model name), `days` (1–30, default 30), `limit` (default 50, max 100), `topModels` (1–12, default 12, used only when `model` is empty), `pricePage` / `pricePageSize` (current-price pagination, page size max 20). The admin-only `exactModel` and substring `%LIKE%` matching are not available here.

**Policy scoping**:

- Sites: `allowedSiteIds` is an allow-list; `excludedSiteIds` is removed. Rows on any other site are never returned, including its `siteId`, `siteName`, `platform` and prices.
- Models: the routing policy's model visibility (`accessPolicy.modelIds`, `supportedModels`, `allowedRouteIds`) decides which models may appear. A request for a model the key cannot call returns `200` with empty results.
- Credentials: `allowedCredentialRefs` / `excludedCredentialRefs` are mapped to accounts (`account_token` and `default_api_key` refs). `direct_grant` refs have no account-level pricing row and therefore authorize/exclude nothing; an allow-list made only of direct grants returns no account pricing. A policy restricted to specific imported upstream channels likewise exposes no account-backed pricing rows.
- Derived structures (`pricingAccounts`, `currentPrices`, `officialPrices`) are filtered with the same scope.

Account identities and internal cost are not part of the contract: rows carry no `accountId` or `username`, no `configuredUnitCost`, and `configured` is not used as a price source downstream. Multiple accounts on one site collapse to the best price per site/model.

**Response** (200):
```json
{
  "model": "",
  "days": 30,
  "limit": 50,
  "sampleUsage": { "promptTokens": 1000, "completionTokens": 500, "totalTokens": 1500 },
  "items": [
    {
      "siteId": 3,
      "siteName": "anthropic",
      "platform": "anthropic",
      "model": "claude-sonnet-4-20250514",
      "inputPerMillion": 3.0,
      "outputPerMillion": 15.0,
      "source": "billing_details",
      "ratesSource": "billing_details",
      "estimatedCostSample": 0.0105,
      "observedSamples": 1200,
      "missingPrice": false,
      "recommended": true
    }
  ],
  "pricingAccounts": [
    { "siteId": 3, "siteName": "anthropic", "platform": "anthropic", "fetchedAt": "2026-10-18T02:00:00Z", "attemptedAt": "", "supported": true }
  ],
  "currentPrices": [],
  "officialPrices": {},
  "currentPage": { "page": 1, "pageSize": 10, "totalModels": 1 },
  "meta": {
    "count": 1,
    "modelsConsidered": 1,
    "sources": ["billing_details", "observed", "fallback"],
    "notes": "Rates/costs from billing_details or observed proxy_logs, or labeled platform fallback. Rows are scoped to this key's sites, models and credentials; account identities and configured unit cost are not exposed."
  }
}
```

`source` is one of `billing_details` | `observed` | `fallback`. Fallback is always labeled; `missingPrice=true` when no billing/observed/fallback signal exists. `pricingAccounts` is site-level and only lists sites that contributed a row to this response (no account identifiers). `currentPrices` is deduplicated per site/model and keeps `pricing`, `groups` and `official` product fields. Rows are sorted cheapest-first and `recommended=true` marks the best site per model. Alias: `GET /v1/models/price-compare` (same handler).

---
