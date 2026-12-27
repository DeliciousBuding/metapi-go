# Configuration Reference

**Last updated**: 2026-10-19

Complete environment-variable reference. The single machine-readable source
is [`.env.example`](../.env.example); this page groups and explains every
knob a deployment is likely to touch. The repository Compose file passes the
runtime variables through `env_file`; its own three Compose-only variables are
listed separately below.

Every runtime variable listed here is checked against `.env.example` and
against the keys `config.Load` actually reads, by `docs/env_parity_test.go`.
The three Compose-only variables are checked against `.env.example` and
`docker-compose.yml` instead. If you add a knob, add it in all required places
or that test fails — names must be written out in full (no `SOME_PREFIX_*`
shorthand) so they stay greppable.

> **How to read this page**: first-time deployment only needs the
> [Required](#required) variables (plus the
> [Recommended](#recommended) credential secret). Everything else is optional
> and grouped by area — [Server](#server), [Database](#database),
> [Scheduling](#scheduling), [Notifications](#notifications),
> [Proxy behavior](#proxy-behavior), [Routing](#routing) and so on. When in
> doubt, `.env.example` is the source of truth for names and defaults.

## Required

| Variable | Default | Description |
|:---------|:--------|:------------|
| `AUTH_TOKEN` | auto-generated | Admin web UI login token and management API bearer. Leave it unset (or at the shipped placeholder) and the first startup generates a 32-byte random token, persists it, and writes it to `DATA_DIR/admin-token` (0600). An explicit value shorter than 8 bytes refuses startup; shorter than 16 bytes logs a weak-token warning. A token rotated through the admin API is persisted in settings and overrides the environment value on restart. |

## Legacy upgrade imports

| Variable | Default | Description |
|:---------|:--------|:------------|
| `PROXY_TOKEN` | empty | 升级导入用的旧根密钥。首次启动迁入 API 密钥后由数据库管理；此变量不再参与鉴权，也不会在重启时覆盖、恢复或新建密钥。新安装可留空，在 API 密钥页创建访问令牌。 |

## Recommended

| Variable | Default | Description |
|:---------|:--------|:------------|
| `ACCOUNT_CREDENTIAL_SECRET` | falls back to `AUTH_TOKEN` | Independent secret for encrypting stored upstream credentials (AES key derived via SHA-256). Set a unique 32+ byte random value in production; empty falls back to `AUTH_TOKEN` with a startup warning, short values log weak-secret warnings. |
| `TZ` | system local time | Timezone for cron schedules and daily aggregation. No code-level default; `.env.example` presets `Asia/Shanghai`, and the Compose file passes it through. |

## Docker Compose only

These variables are read by `docker compose`, not by `config.Load`. They live
in `.env` so the same file drives both the Compose interpolation and the
container environment.

| Variable | Default | Description |
|:---------|:--------|:------------|
| `METAPI_IMAGE` | required | Image reference for the service. Pin a release tag or digest; `edge` tracks master and is not a stable channel. |
| `METAPI_BIND_ADDRESS` | `127.0.0.1` | Host address for the published port. Keep loopback unless a reverse proxy on another host reaches this port directly. |
| `METAPI_PORT` | `4000` | Host port. The container always listens on `4000`, so changing this moves only the host side. |

## Server

| Variable | Default | Description |
|:---------|:--------|:------------|
| `PORT` | `4000` | HTTP listen port. |
| `HOST` | platform-dependent | Empty = `127.0.0.1` on Windows dev builds (avoids firewall prompts), `0.0.0.0` on server platforms; IPv6 addresses with or without brackets are supported. An explicit value takes precedence; the shipped container configs set `0.0.0.0`. |
| `DATA_DIR` | `./data` | SQLite database and upload storage directory. |
| `LOG_LEVEL` | `info` | slog threshold: `debug` / `info` / `warn` / `error`. |
| `METAPI_HEALTHCHECK_URL` / `METAPI_HEALTHCHECK_PATH` | — / `/ready` | Override the container healthcheck target. The default `/ready` probe checks both status and database. An explicit URL or a different path accepts a direct 2xx response. Redirects are never followed. |
| `SYSTEM_NAME`, `LOGO`, `FOOTER`, `ABOUT` | brand defaults | Optional site branding; runtime settings in the admin UI override these. |
| `SERVER_ADDRESS` | empty | Public base URL used when the server has to build an absolute link back to itself (OAuth callbacks, exported key/backup URLs). Empty = derived from the request's `Host`; the scheme is direct TLS, or `X-Forwarded-Proto` when the request arrived from a `TRUSTED_PROXY_CIDRS` peer. `X-Forwarded-Host` is only a fallback (trusted proxy, empty `Host`) — direct clients cannot steer the exported URL. |

## Database

| Variable | Default | Description |
|:---------|:--------|:------------|
| `DB_TYPE` | `sqlite` | `sqlite` or `postgres`; auto-inferred as `postgres` when a PostgreSQL URL is provided. |
| `DATABASE_URL` / `DB_URL` | empty | PostgreSQL connection string (or SQLite file path). `DB_URL` wins; `DATABASE_URL` exists for platform compatibility. Empty = single-node SQLite at `DATA_DIR/hub.db`. |
| `DB_SSLMODE` | empty | PostgreSQL TLS mode: `disable` / `allow` / `prefer` / `require` / `verify-ca` / `verify-full`; overrides the DSN `sslmode` when set. |
| `DB_SSL` | empty | Legacy PostgreSQL toggle. `true` selects `require`. Use `DB_SSLMODE=verify-full` to verify the CA and server hostname. For a private CA, supply `sslrootcert` in the DSN using the PEM file path visible to the gateway. |
| `DB_PROFILE` / `METAPI_DB_PROFILE` | `normal` | Pool preset: `shared-tiny` (2/1) / `normal` (10/3) / `dedicated` (20/5). `DB_PROFILE` wins when both are set; unknown values fall back to `normal`. |
| `DB_MAX_OPEN_CONNS` / `DB_MAX_IDLE_CONNS` | per profile | Application pool limit overriding the profile. Allow one additional scheduler connection per instance within the database role limit. |
| `DB_CONN_MAX_LIFETIME_SEC` | `1800` | PostgreSQL connection max lifetime (seconds). |
| `DB_CONN_MAX_IDLE_TIME_SEC` | `300` | PostgreSQL idle connection reaper (seconds). |
| `DB_APPLICATION_NAME` / `METAPI_DB_APPLICATION_NAME` | `metapi-<hostname>` | `application_name` shown in `pg_stat_activity`. `DB_APPLICATION_NAME` wins when both are set. |
| `REDIS_URL` / `METAPI_REDIS_URL` | empty | Optional Redis for **multi-instance shared RPM/TPM admission** of downstream keys. Empty = process-local counters only. Unreachable Redis fails open back to process-local windows. Sticky sessions remain process-local regardless of Redis. |

## Scheduling

| Variable | Default | Description |
|:---------|:--------|:------------|
| `CHECKIN_CRON` | `0 8 * * *` | Daily check-in cron. |
| `CHECKIN_ENABLED` | `true` | Global kill switch for the automatic check-in scheduler. `false` stops every automatic check-in request to upstream sites; the admin UI (Settings → Operations → Scheduling) can override it at runtime. |
| `CHECKIN_SCHEDULE_MODE` | `cron` | `cron`, `interval`, or `window` scheduling modes (other values are rejected at startup). |
| `CHECKIN_INTERVAL_HOURS` | `6` | Interval-mode period. |
| `CHECKIN_WINDOW_START` / `CHECKIN_WINDOW_END` | `00:00` / `23:59` | Random-window mode bounds. |
| `BALANCE_REFRESH_CRON` | `0 * * * *` | Balance refresh cron (hourly). |
| `BALANCE_REFRESH_ENABLED` | `true` | Global kill switch for the periodic balance-refresh scheduler. `false` stops scheduled upstream balance queries; runtime-overridable in the admin UI. |
| `MODEL_SYNC_CRON` | `0 4 * * *` | Periodic upstream model-list sync. The stored `model_sync_cron` setting overrides this value once an admin has saved one. |
| `LOG_CLEANUP_CRON` | `0 6 * * *` | Retention pruning cron. |
| `LOG_CLEANUP_USAGE_LOGS_ENABLED` / `LOG_CLEANUP_PROGRAM_LOGS_ENABLED` | `false` | Which log families the cleanup prunes. Off by default: the cleanup regime owns the log tables only when a toggle is `true` here or an admin-saved log-cleanup setting exists; otherwise the legacy `PROXY_LOG_RETENTION_DAYS` pruner handles proxy logs. `LOG_CLEANUP_RETENTION_DAYS` / `LOG_CLEANUP_CRON` alone do not switch the regime, and an explicit `false` never does. Startup logs the winner as `settings: log retention regime`. |
| `LOG_CLEANUP_RETENTION_DAYS` | `30` | Proxy/program log retention. |
| `USAGE_PROJECTION_INTERVAL_MS` | `5000` | Usage-aggregation projection cadence (`proxy_logs` → site/model rollups). Clamped to 1000–3600000 ms; raise it on small single-node deployments to trade dashboard freshness for fewer passes. |

## Notifications

`WEBHOOK_ENABLED`, `BARK_ENABLED` and `SERVERCHAN_ENABLED` all default to
`true`, so those three providers have no separate opt-in flag: they stay
silent until their URL/key is set. Every other provider needs its
`*_ENABLED` toggle *and* its URL/key. Alert cooldown:
`NOTIFY_COOLDOWN_SEC` (default `300`).

| Provider | Variables |
|:---------|:----------|
| Webhook | `WEBHOOK_ENABLED`, `WEBHOOK_URL` |
| Bark | `BARK_ENABLED`, `BARK_URL` |
| ServerChan | `SERVERCHAN_ENABLED`, `SERVERCHAN_KEY` |
| Telegram | `TELEGRAM_ENABLED`, `TELEGRAM_BOT_TOKEN`, `TELEGRAM_CHAT_ID`, `TELEGRAM_MESSAGE_THREAD_ID`, `TELEGRAM_USE_SYSTEM_PROXY` |
| Feishu | `FEISHU_ENABLED`, `FEISHU_WEBHOOK`, `FEISHU_SECRET` (HMAC signing) |
| DingTalk | `DINGTALK_ENABLED`, `DINGTALK_WEBHOOK`, `DINGTALK_SECRET` (HMAC signing) |
| WeCom | `WECOM_ENABLED`, `WECOM_WEBHOOK` |
| ntfy | `NTFY_ENABLED`, `NTFY_URL`, `NTFY_TOPIC`, `NTFY_TOKEN` |
| SMTP | `SMTP_ENABLED`, `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASS`, `SMTP_FROM`, `SMTP_TO`, `SMTP_SECURE`, `SMTP_ALLOW_CUSTOM_PORT` |

SMTP and HTTP notification targets are server-side outbound requests configured
through admin settings, so they are pinned to public addresses at dial time:
loopback, RFC1918, ULA/metadata and `0.0.0.0/8` are refused. `SMTP_PORT` is
restricted to 25, 465 and 587; set `SMTP_ALLOW_CUSTOM_PORT=true` only when the
target is trusted and the escape hatch is genuinely needed.


With an SMTP username, delivery requires implicit TLS or STARTTLS. Use the
final webhook URL directly. Webhook redirects are rejected. Telegram,
Feishu, DingTalk and WeCom must acknowledge delivery in a valid response
of at most 64 KiB. An HTTP success status alone is insufficient.

## Proxy behavior

渠道级 provider driver 与有序 wire hooks 分开配置，不新增环境变量。端点和
目录默认值只在新建时补缺，升级不移动已保存 URL；编辑、回读、清除与可执行
范围见[渠道插件合同](api/channel-plugins.md)。插件不拥有凭据、路由或额外网络能力。

| Variable | Default | Description |
|:---------|:--------|:------------|
| `REQUEST_BODY_LIMIT_MB` | `20` | Body limit for `/v1` routes (clamped 1–200). |
| `FILE_UPLOAD_LIMIT_MB` | `100` | Multipart limit for `/v1/files` and `/v1/images/*` (clamped 1–1000). |
| `PROXY_RATE_LIMIT_RPM` | `60` | Per-IP requests/min on `/v1`; `0` disables. |
| `PROXY_GLOBAL_TOKEN_RPM` | `0` | 旧根密钥迁入 API 密钥时使用的 RPM 限额。迁移完成后，在 API 密钥页调整单个令牌的 RPM；修改此变量不影响已迁移密钥。 |
| `PROXY_MAX_CHANNEL_ATTEMPTS` | `3` | Max retry/failover channel attempts per request. |
| `PROXY_DIRECT_ACCOUNT_MAX_CONCURRENCY` | `0` | Direct 渠道按 upstream credential ID 的进程内并发上限；`0`/未配置 = 不限流。见下方“并发上限的三种范围”。 |
| `PROXY_MAX_BUFFERED_RESPONSE_BYTES` | `20971520` | Non-streaming upstream response buffer cap (20 MiB); over → 502. |
| `PROXY_MAX_STREAM_RESPONSE_BYTES` | `67108864` | Bytes relayed per SSE stream before controlled termination. Protocol conversion also caps original upstream bytes, including discarded frames. |
| `PROXY_FIRST_BYTE_TIMEOUT_SEC` | `0` | Upstream response-header deadline in seconds. For SSE, `0` uses a finite 90s default; positive values replace it. The timer stops at headers and never caps an active stream. A positive value also stops another stalled retry after the current wait expires; an immediate error response leaves a fallback's header window available. |
| `PROXY_EMPTY_CONTENT_FAIL` | empty | Treat empty upstream content as failure. |
| `PROXY_ERROR_KEYWORDS` | empty | Extra keywords marking upstream responses as errors. |
| `DISABLE_CROSS_PROTOCOL_FALLBACK` | empty | Disable implemented cross-protocol fallback (Messages → Chat for supported text/function-tool requests); native routing remains enabled. |
| `PROXY_STICKY_SESSION_TTL_MS` | `1800000` | Sticky binding TTL. |
| `PROXY_SESSION_CHANNEL_CONCURRENCY_LIMIT` | `2` | 遗留兼容值；没有会话租约限流。正数只保留 session-scoped 渠道在 `least_busy` 中的历史零负载排序信号。 |
| `PROXY_SESSION_CHANNEL_QUEUE_WAIT_MS` | `1500` | 遗留兼容值；没有会话等待队列，修改不影响请求执行。 |
| `PROXY_CONNECT_TIMEOUT_SEC` | `2` | TCP dial (connect) timeout for outbound upstream requests. |
| `PROXY_TLS_HANDSHAKE_TIMEOUT_SEC` | `10` | TLS handshake timeout. |
| `PROXY_RESPONSE_HEADER_TIMEOUT_SEC` | `30` | Buffered/management transport response-header timeout. SSE instead uses `PROXY_FIRST_BYTE_TIMEOUT_SEC` and its 90s default, without a competing shorter transport timer. |
| `PROXY_IDLE_CONN_TIMEOUT_SEC` | `90` | Idle keep-alive connection TTL in the pooled outbound transports. |
| `PROXY_REQUEST_TIMEOUT_SEC` | `30` | Platform HTTP client timeout; not a lifetime limit for an active SSE stream. |
| `PROXY_STREAM_IDLE_TIMEOUT_SEC` | `300` | Chunk-gap guard for a flowing SSE stream: every relayed chunk resets the window, and a gap longer than this aborts the stream and records it as an upstream timeout fault. It does **not** cap total stream duration. |
| `PROXY_STREAM_WRITE_TIMEOUT_SEC` | `60` | Maximum time for one downstream write+flush on any relayed stream, SSE or native audio/video byte stream. The relay arms it immediately before the write and clears it immediately after, so it never caps total stream duration or the wait for the next upstream chunk; a client that stops reading is disconnected instead of holding the relay and its site slot. |
| `PROXY_SSE_WRITE_TIMEOUT_SEC` | empty | Deprecated alias for `PROXY_STREAM_WRITE_TIMEOUT_SEC`, kept so deployments configured before native media shared the budget keep working. The canonical name wins when both are set; leave this empty. |
| `METAPI_ENABLE_PROXY_STUB` | empty | Test/demo-only local stub; leave empty in production (unconfigured forwarding returns an honest 503). |
| `SYSTEM_PROXY_URL` | empty | Outbound HTTP proxy for upstream calls. |

These `*_SEC` timeouts share one clamp (`config.parseTimeoutSec`): unset,
blank, invalid, zero or negative values fall back to the listed default, so a
typo can never disable a timeout entirely.

### 实际生效的并发上限

| 机制 | 范围与键 | 生效方式 |
|:-----|:---------|:---------|
| `sites.max_concurrency`（数据库字段） | 单个站点的所有 regular 渠道 | 管理 API 修改后即时生效 |
| `PROXY_DIRECT_ACCOUNT_MAX_CONCURRENCY` | 本进程全局，按 `upstream_credentials.id` 计数，跨模型/grant/协议共享 | 启动时读取，重启生效；`0`/未配置 = 不限流 |

渠道级并发/RPM 与 TPM 观测由渠道的 `rateLimit` 配置和
`internal/channellimit` 执行，见[渠道管理 API](api/routes.md)。
`PROXY_SESSION_CHANNEL_CONCURRENCY_LIMIT` 与 `PROXY_SESSION_CHANNEL_QUEUE_WAIT_MS`
不属于实际限流机制，已从普通设置表单移除。环境变量、runtime API 字段和已存值
继续读写兼容；修改其他设置不会重置它们。不要用它们判断容量或等待时长。

Direct 渠道没有 `sites` 行，因此 `sites.max_concurrency` 不适用；上面的环境变量
是它们的等价隔离项。它只统计**同一进程内、同一 credential ID** 正在进行的
attempt（含 SSE 流的整个生命周期），不同 credential 各自独立。direct 路由查询
始终 JOIN `upstream_credentials`，因此每个 direct 候选都有正数 credential ID；
`kind=none` 的 Ollama 条目同样计入（ID<=0 只是内部 no-op，不在生产路由路径）。
饱和时该候选只被跳过，继续尝试下一个渠道；不会写 `RecordFailure`、不会进入
cooldown，也不消耗真实 upstream retry 预算。全部候选都因 direct 账号饱和而无法
尝试时，仍返回既有的 503（
`No available channels` / `All channels exhausted` 语义不变），生命周期记录为
`rejected_no_route` / `direct_account_concurrency_saturated`，`AttemptCount=0`。

### Upstream content encoding

`gzip` and `deflate` answers are decoded with the standard library before Metapi
parses them, so usage accounting, `PROXY_ERROR_KEYWORDS` and
`PROXY_EMPTY_CONTENT_FAIL` read the same text the client reads; the response is
then re-framed without `Content-Encoding`.

An encoding Metapi does not decode (`br`, `zstd`, a stacked encoding list), or a
decode that fails on a corrupt or oversized body, leaves the answer unreadable on
purpose: it is relayed to the client verbatim under its own `Content-Encoding`,
it is never parsed, its usage is recorded as `unknown` instead of invented, and
neither the keyword rule nor the empty-content rule can fire on bytes nobody
read. Each such response logs one WARN with a stable message:
`upstream response uses a content encoding metapi does not decode; usage
accounting and content-failure judgement were skipped`.

`Accept-Encoding` is not site-configurable. An entry in a site's
`custom_headers` is dropped when the proxy config is assembled
(`service.filterPlatformCustomHeaders`, `platform.IsDeniedCustomHeader`) and
stripped again from the outbound request, because that single header decides
whether net/http transparently decodes the answer — i.e. whether Metapi can read
the body it is about to bill for, judge and health-check. The strip logs one WARN
per site/channel/value (`site custom_headers set Accept-Encoding on a data-plane
upstream request; …`), since it describes a static misconfiguration.

### Proxy log writer & retention

| Variable | Default | Description |
|:---------|:--------|:------------|
| `PROXY_LOG_ASYNC` | `true` | Request outcomes and attempts share a bounded async batch writer; set `false` for write-through visibility. Graceful shutdown drains both; abrupt process loss may lose queued observations. |
| `PROXY_LOG_BATCH_SIZE` | `50` | Flush threshold observations across requests and attempts (1–1000). |
| `PROXY_LOG_FLUSH_INTERVAL_MS` | `1000` | Flush period (1–60000 ms). |
| `PROXY_LOG_RETENTION_DAYS` | `30` | Proxy log retention in days (`0` = keep forever). |
| `PROXY_LOG_RETENTION_PRUNE_INTERVAL_MINUTES` | `30` | How often the proxy-log pruner runs; floored at 1 minute. |
| `PROXY_VIDEO_TASK_RETENTION_DAYS` | `7` | Video task mapping retention: prunes `proxy_video_tasks` rows and bounds the in-process rewrite cache TTL; `0` = keep forever (explicit opt-out). |
| `PROXY_VIDEO_TASK_RETENTION_PRUNE_INTERVAL_MINUTES` | `60` | How often the video-task pruner runs; floored at 1 minute. |

## Routing

| Variable | Default | Description |
|:---------|:--------|:------------|
| `COST_WEIGHT` / `BALANCE_WEIGHT` / `USAGE_WEIGHT` | tuned | Channel weighting inputs for probability allocation. |
| `BASE_WEIGHT_FACTOR` / `VALUE_SCORE_FACTOR` | tuned | Weight shaping factors. |
| `ROUTING_FALLBACK_UNIT_COST` | — | Unit cost used when no price signal exists. |
| `TOKEN_ROUTER_CACHE_TTL_MS` | `1500` | Router decision cache. |
| `TOKEN_ROUTER_FAILURE_COOLDOWN_MAX_SEC` | — | Upper bound for failure cooldown. |
| `PRICING_CATALOG_ENABLED` | on | models.dev catalog as cold-start price signal; third-party relays are always labeled `catalog_estimate`. |
| `PRICING_CATALOG_REFRESH_MIN` / `PRICING_CATALOG_URL` | — | Catalog refresh period / mirror. |
| `PRICING_CATALOG_ALLOW_PRIVATE` | off | Allow catalog sources on loopback/RFC1918 (operator-hosted internal mirror). Imports cannot enable it. |
| `MODEL_AVAILABILITY_PROBE_ENABLED` | `false` | Background channel health probing (off by default). |
| `MODEL_AVAILABILITY_PROBE_INTERVAL_MS` | `1800000` | Probe period; floored at 60000 ms (60 s). |
| `MODEL_AVAILABILITY_PROBE_TIMEOUT_MS` | `15000` | Per-probe timeout; floored at 3000 ms (3 s). |
| `MODEL_AVAILABILITY_PROBE_CONCURRENCY` | `1` | Parallel probes; clamped to 1–16. |
| `ROUTE_REBUILD_PROBE_FILTER_ENABLED` | empty | Rebuild only routes whose probe status changed. |
| `ROUTE_REBUILD_PROBE_FILTER_INCLUDE_MODELS` | empty | CSV allowlist restricting the probe-filter rebuild to these models; empty = no restriction. |
| `ROUTE_REBUILD_PROBE_FILTER_EXCLUDE_MODELS` | empty | CSV denylist removing these models from the probe-filter rebuild. |
| `PAYLOAD_RULES` / `PAYLOAD_RULES_JSON` | empty | Per-model payload rewrite rules. |
| `OPENAI_SERVICE_TIER_RULES` | empty | Per-model `service_tier` injection rules (JSON document). |
| `OPENAI_SERVICE_TIER_RULES_JSON` | empty | Legacy alias for `OPENAI_SERVICE_TIER_RULES`; wins when both are set. |

## Security & network

| Variable | Default | Description |
|:---------|:--------|:------------|
| `ADMIN_IP_ALLOWLIST` | empty | CSV of allowed admin IPs/CIDRs. Applies to the whole admin surface including the public session lifecycle (`/api/auth/login`, `/api/auth/logout`, `/api/auth/session`) and `/api/oauth/callback/*`, so an allowlisted deployment also restricts where sign-in and OAuth callbacks can come from. `/health`, `/ready` and `/metrics` are outside the allowlist. Empty = every IP. A malformed list denies every IP. Saving `adminIpAllowlist` takes effect on the next request. |
| `ADMIN_RATE_LIMIT_RPS` / `ADMIN_RATE_LIMIT_BURST` | `100` / `200` | Admin per-IP token bucket. |
| `AUTH_RATE_LIMIT_RPS` / `AUTH_RATE_LIMIT_BURST` | `10` / `20` | Stricter per-IP token bucket applied only to `/api/auth/*`, which is the only surface accepting the master token. Values ≤ 0 fall back to the defaults at mount time. |
| `ADMIN_SESSION_TTL_MINUTES` | `720` | Sliding TTL of the server-side admin UI session minted by `POST /api/auth/login`; floored at 1 minute. |
| `ADMIN_SESSION_COOKIE_SECURE` | `auto` | `Secure` flag of the `metapi_session` cookie. Accepted values: `true`/`1`/`yes` → always secure, `false`/`0`/`no` → never secure, anything else (including `auto`) → `auto`. Direct TLS, trusted forwarded HTTPS or an accepted HTTPS Origin matching the request host and port sets Secure. The same mode applies to user sessions. |
| `OAUTH_RATE_LIMIT_RPS` / `OAUTH_RATE_LIMIT_BURST` | `10` / `20` | OAuth per-IP token bucket. |
| `TRUSTED_PROXY_CIDRS` | empty | Reverse-proxy CIDRs allowed to supply `X-Forwarded-For` / `X-Real-IP`; empty ignores forwarded headers. When the peer is trusted the chain is walked right-to-left and trusted hops are skipped, so a client-supplied left-most value cannot forge identity. The same trusted-peer gate controls whether `X-Forwarded-Proto` may set the `Secure` cookie flag / export scheme and whether `X-Forwarded-Host` may be used as an export-base fallback; direct clients cannot spoof them. Use the peer seen by the application (often a bridge gateway with Docker). List every controlled proxy layer. A layer missing here becomes the resolved client for the traffic behind it and its forwarding headers are ignored. |
| `ADMIN_CORS_ALLOWED_ORIGINS` | empty | Exact `http(s)` origins allowed for `/api/*`; empty = same-origin admin UI only (`*` rejected). |
| `PROMPT_FILTER_ENABLED` | empty | Opt-in pattern filter blocking jailbreak/exfiltration prompts before shared OAuth upstreams; `PROMPT_FILTER_DENY_PATTERNS` extends the seed list. |

## Upstream transport hardening

| Variable | Default | Description |
|:---------|:--------|:------------|
| `RESIN_ENABLED` / `RESIN_URL` / `RESIN_PLATFORM_NAME` | off | Sticky residential proxy pool pinning OAuth accounts to stable IPs; per-site `resin_enabled` overrides the global flag. |
| `UTLS_ENABLED` | `false` | uTLS Chrome ClientHello fingerprint masking for outbound platform requests; per-site `use_utls` overrides. |

## OAuth overrides

| Variable | Description |
|:---------|:------------|
| `CLAUDE_CLIENT_ID` | Override bundled Claude OAuth app (PKCE public client; no secret). |
| `CODEX_CLIENT_ID` | Override bundled Codex OAuth app. |
| `GEMINI_CLI_CLIENT_ID` / `GEMINI_CLI_CLIENT_SECRET` | Gemini CLI override (set both). |
| `ANTIGRAVITY_CLIENT_SECRET` | Required for Antigravity authorization-code exchange and token refresh; no built-in default. Inject through the deployment's secret environment. |

## Codex / Responses compatibility

| Variable | Default | Description |
|:---------|:--------|:------------|
| `CODEX_UPSTREAM_WEBSOCKET_ENABLED` | empty | Codex upstream WebSocket transport (C3); non-upgrade GETs get an honest 426. |
| `CODEX_RESPONSES_WEBSOCKET_BETA` | empty | Responses-over-WS beta header. |

## Misc

| Variable | Default | Description |
|:---------|:--------|:------------|
| `LDOH_BASE_URL` | `https://ldoh.105117.xyz` | Upstream dashboard proxied by the monitor surface; point at a self-hosted instance. |
| `LDOH_PROXY_TIMEOUT_SEC` | `30` | LDOH upstream timeout. |
