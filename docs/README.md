# docs/ — Metapi Go documentation map

**Last updated**: 2026-11-26
**Purpose**: one-screen orientation for users and contributors.

This directory is split into **public docs** (written for users and
contributors) and **[`internal/`](internal/)** (contributor design notes and
residual caveats). Maintainer process/history/research — product state,
roadmap, progress log, audits, benchmarks — live outside this public repo
(open work in GitHub issues; version narrative in `CHANGELOG.md`). User-facing
documents never deep-link into `internal/` — they state the fact directly.
`docs/doc_hygiene_test.go` enforces these rules in CI.

## Public docs

| If you need…                        | Read                                                                                     |
| :---------------------------------- | :--------------------------------------------------------------------------------------- |
| First upstream → first proxied request | [`getting-started.md`](getting-started.md)                                            |
| Install / Compose / upgrade / rollback | [`deployment.md`](deployment.md)                                                      |
| Environment variable reference      | [`configuration.md`](configuration.md)                                                   |
| Client wiring (Cursor etc.)         | [`client-integration.md`](client-integration.md)                                         |
| Common questions                    | [`faq.md`](faq.md)                                                                       |
| HTTP API surface (index + by-domain) | [`api.md`](api.md) · [`api/`](api/)                                                        |
| Trust boundaries, controls and deliberate limits | [`security-model.md`](security-model.md)                                      |
| Package architecture & request path | [`architecture.md`](architecture.md)                                                     |
| TS→Go migration (SQLite / PG / MySQL) | [`migration.md`](migration.md)                                                           |
| Test layers / real-platform testbed | [`testing.md`](testing.md) |
| Feature map, entrypoints & verification CLI | [`FEATURE_MAP.md`](FEATURE_MAP.md) |
| UI screenshot evidence & golden visual regression | [`visual-regression.md`](visual-regression.md) |
| Version history                     | root [`CHANGELOG.md`](../CHANGELOG.md)                                                   |
| Contribute / report                 | root [`CONTRIBUTING.md`](../CONTRIBUTING.md) · [`SECURITY.md`](../SECURITY.md)           |

## Internal docs (contributor design & residual notes)

| Path                                             | Role                                                        |
| :----------------------------------------------- | :---------------------------------------------------------- |
| [`internal/git-workflow.md`](internal/git-workflow.md) | Branch model, PR flow, protection rules, release cadence |
| [`internal/lessons.md`](internal/lessons.md) | Recurring defects and the behavior each regression check must exercise |
| [`internal/design/`](internal/design/)           | Design source of truth (BACKEND / DESIGN / a11y / components / dashboard-operations / state-stability) |
| [`internal/subsystems/direct-channels-and-import.md`](internal/subsystems/direct-channels-and-import.md) | Direct 渠道、OAuth 凭据族、插件/Provider 驱动与外部备份导入细粒度契约 |
| [`internal/web-package-boundaries.md`](internal/web-package-boundaries.md) | Frontend layering contract (`web/scripts/check-boundaries.mjs` enforces it) |
| [`internal/responses-websocket-residual.md`](internal/responses-websocket-residual.md) | Responses WebSocket transport and single-instance session state |

## Layout

```
docs/
  README.md                 ← this map
  getting-started.md        ← tutorial: upstream → first proxied request
  api.md                    ← public API notes (index + anchor stubs)
  api/                      ← by-domain API files (stats / sites / settings / ...)
  architecture.md           ← as-built package & request path
  client-integration.md     ← client wiring (Cursor / Claude Code / Codex / Open WebUI)
  configuration.md          ← environment variable reference
  deployment.md             ← install / Compose / upgrade owner
  faq.md                    ← common questions
  migration.md              ← TS→Go takeover paths (SQLite / PG / MySQL) + version pinning
  security-model.md         ← trust boundaries, controls and deliberate limits
  testing.md                ← test layers + public real-platform testbed SOP
  FEATURE_MAP.md            ← core views, routes, verification CLI & pitfalls
  visual-regression.md      ← screenshot evidence + golden visual regression SOP
  assets/                   ← public images (hero, screenshots)
  internal/                 ← contributor design notes & residual caveats (never linked from README)
    design/                   living design source of truth
    subsystems/               subsystem-level invariants & ownership references
    git-workflow.md           branch model / PR / protection rules
    web-package-boundaries.md frontend layering gate contract
    responses-websocket-residual.md
```

## Hygiene rules

- Prefer **merge/update** over new parallel analysis files.
- Absolute dates, not "recently".
- Public docs state facts for users. `internal/` holds contributor *design*
  notes and residual caveats — it is tracked and public, so maintainer
  process context (product state, roadmap, progress log, audits,
  benchmarks) belongs outside this repository entirely: open work lives in
  GitHub issues, the version narrative in `CHANGELOG.md`.
- Work-programme vocabulary does not belong in the published tree either:
  the batch, priority and audit labels of an internal plan, or a citation of
  a plan file that was never published. A comment states what the code does,
  not which plan asked for it — the label is unresolvable for anyone outside
  that plan and rots the day the plan is archived.
- `docs/doc_hygiene_test.go` enforces all of the above in CI: public markdown
  hygiene (no local paths / no credential DSNs / no false Redis sticky claims
  / no AI citation artifacts), the README → `internal/` link boundary, and
  the work-programme vocabulary ban.
