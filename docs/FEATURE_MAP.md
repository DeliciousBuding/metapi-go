# Metapi Go Feature Map & Verification Entrypoints

**Last updated**: 2026-11-29  
**Purpose**: 面向贡献者与 AI 代理的一屏产品功能地图——将核心视图、路由入口、后端 API 归属、确定性验证 CLI 与常见雷区对齐，与 [`visual-regression.md`](visual-regression.md) 形成端到端验证闭环。

## 1. 核心视图与路由矩阵

所有认证桌面路由的唯一真相源是 [`web/scripts/route-smoke.mjs`](../web/scripts/route-smoke.mjs) 中的 `DESKTOP_ROUTES`（同时被 `web/scripts/a11y-scan.mjs` 导入）。下表按产品主线（接入 → 调用 → 诊断 → 恢复）归类核心工作区：

| 领域 | 入口路由 | 前端归属 (`web/src/`) | 后端归属 | 关键交互与契约 |
| --- | --- | --- | --- | --- |
| **登录与会话** | `/sign-in` | `features/auth/` | `auth/`、`handler/admin/session_routes.go` | HttpOnly 会话 Cookie，无 refresh token；注销存储故障返回 503 并保留 Cookie；主令牌轮换原子撤销全量会话 |
| **总览与仪表盘** | `/`、`/dashboard/overview`、`/dashboard/traffic`、`/dashboard/models`、`/dashboard/availability` | `features/dashboard/` | `handler/admin/stats_dashboard*.go`、`stats_overview.go`、`stats_balance.go` | 周期切换（`24h`/`7d`/`30d`/`all`）零闪烁静默刷新；告警缓存共享 `['dashboard-attention', 20]`；完成率 KPI 含失败时直达失败日志 |
| **上游站点** | `/sites` | `features/sites/` | `handler/admin/sites*.go`、`platform/` | 单一状态分段条 + 行内直达启停 + 公告抓取与代理配置 |
| **账号与签到** | `/accounts`、`/checkin` | `features/accounts/`、`features/checkin/` | `handler/admin/accounts*.go`、`service/checkin/`、`service/balance/` | 延迟明文揭秘受主令牌 reauth 保护；`/accounts` 卡片与分页须经 `ui:mobile-list` 验证 |
| **OAuth 连接** | `/oauth` | `features/oauth/` | `handler/admin/oauth_connections.go`、`service/oauth/` | 新建与 Rebind 均通过 `OAuthSessionPanel` 支持本地回调、SSH 隧道/手动回调与 Device Flow；刷新族凭据不可逆防二次兑换 |
| **渠道与直连** | `/channels` | `features/channels/` | `handler/admin/channels*.go`、`service/upstream/`、`service/channelplugins/` | 含站点渠道与 Direct 渠道、内联探针、四协议可达性矩阵与插件源码预览 |
| **模型与路由** | `/models`、`/token-routes`、`/price-compare` | `features/models/`、`features/token-routes/`、`features/price-compare/` | `handler/admin/token_routes*.go`、`routing/`、`service/pricing/` | URL 持有筛选与排序态；路由决策与解释共享候选过滤逻辑 |
| **下游密钥与接入** | `/settings/downstream/keys`、`/settings/downstream/proxy-token`、`/user` | `features/downstream-keys/`、`features/user-portal/` | `handler/admin/downstream_keys*.go`、`credential_export.go`、`handler/user/` | `allowedCredentialRefs`/`excludedCredentialRefs` 必须往返保真 `direct_grant` 与未知 `kind`；顶层 `maxRequests=0`/`maxCost=0` 归一化为无限制 |
| **请求日志与审计** | `/proxy-logs`（Requests / Attempts）、`/audit-logs` | `features/proxy-logs/`、`features/audit-logs/` | `handler/admin/stats_requests.go`、`stats_proxy_logs*.go`、`audit_logs.go` | 请求与尝试视图统一双行时间、延迟单位与自适应微额费用；Attempts 时间筛选发往后端前转 UTC RFC3339；支持 `/` 搜索、`j`/`k` 翻页、行选区防误开抽屉 |
| **可观测与健康** | `/observability`（Overview / Health / Flow） | `features/observability/` | `handler/admin/stats_flow.go`、`stats_latency.go`、`monitor_health.go` | `TrafficFlow` 的 `period`/`metric`/`failedOnly` 同步 URL；热力图支持 `site`/`model` 切换与点击下钻；熔断与冷却渠道支持恢复跳转 |
| **渠道诊断** | `/model-tester` | `features/model-tester/` | `handler/admin/test*.go` | 独立通道探针与对比诊断；静态 Markdown 渲染禁止 `dangerouslySetInnerHTML` |
| **系统设置与备份** | `/settings/*`（`basic` / `proxy-models` / `downstream` / `content` / `operations`） | `features/settings/` | `handler/admin/settings*.go`、`service/backup/` | 统一 `useRuntimeSettingsSection` 脏 diff 提交与导航守卫；备份导入事务原子回滚，非法版本/策略返回 400 |

## 2. 确定性验证 CLI 与门禁清单

修改代码后按影响面运行对应入口；完整分层见 [`testing.md`](testing.md)，截图与像素基线见 [`visual-regression.md`](visual-regression.md)：

| 场景 | 确定性命令 | 覆盖内容 |
| --- | --- | --- |
| **推前默认门禁** | `bash .githooks/pre-push-project </dev/null` | 变更影响面 `docs` 契约、Go `lint`/`vet`/`build`、高风险包行为测试、前端静态检查与构建 |
| **Go 并发 `-race`（全量）** | `bash scripts/go-race.sh` | 全仓 Go 包 `-race -count=1`（Windows TSan 受限时从 WSL 运行） |
| **单大包多进程 `-race` 分片** | `bash scripts/go-race-shards.sh ./handler/proxy 4` | `go test -race -c` 编一次二进制 + `NR % m` 交错分片并行跑，解决含 `t.Setenv` 包无法 `t.Parallel` 的慢测问题 |
| **架构与耦合门禁** | `go test -count=1 ./docs` | 包边界、零 `store.GetDB()`、零非法 `sqlx` 导入、文档卫生与 CHANGELOG 契约 |
| **前端静态与契约门禁** | `cd web && bun run check:static && bun run routes:verify` | `tsgo -b`、`oxlint --deny-warnings`、`check:boundaries`、`check:form-control`、`oxfmt --check`、`knip`、路由树同步 |
| **真机浏览器 smoke + 光学对齐** | `cd web && bun run ui:smoke` | 44 桌面 + 20 移动路由 × 双语崩溃/溢出检查 + `ui-ergonomics-checks.mjs`（按钮居中、图标对齐、HIG `user-select`、静默刷新零闪烁） |
| **真机 axe-core 无障碍扫描** | `cd web && bun run a11y:scan` | 44 认证路由 × 双语，0 serious/critical 违规 |
| **移动端列表交互验证** | `cd web && bun run ui:mobile-list` | 375px 站点/账号卡片分页与选区交互（需 `scripts/e2e/seed-demo-data.py` 演示数据） |
| **视觉截图与 Golden 回归** | `cd web && bun run visual:regression` | 10 关键页空库亮色基线对照；有数据全量亮暗截图见 [`visual-regression.md`](visual-regression.md) |
| **Workflow 语义检查** | `bash scripts/check-workflows.sh` | 固定版本 `actionlint` 校验 `.github/workflows/*.yml` |

## 3. 常见雷区（高频踩坑速查）

1. **`go:embed` 嵌入旧 `web/dist`**：运行 `ui:smoke`、`a11y:scan`、`screenshot-scan.mjs` 或 `visual:regression` 前必须先 `cd web && bun run build:web` 再重启 Go server，否则服务的是旧版 SPA。
2. **SQLite / PostgreSQL 双库方言**：业务层统一走 `*store.DB` / `*store.Tx`（自动 Rebind 与 `IN (?)` 展开）；引用 `PG_TEST_DSN` 的测试包必须有 `TestMain` 调用 `internal/pgtest.Run(m)` 独占临时 schema。
3. **日期时间查询时区**：前端 `datetime-local` 产出无时区本地时间，发往按 UTC RFC3339 比较的后端过滤端点前必须转为 UTC RFC3339。
4. **服务端分页 × 过滤一致性**：开启 `manualPagination: true` 的表格必须把搜索/状态筛选下传后端，避免仅过滤当前页切片。
5. **非零即失败的门禁空扫描保护**：新增静态/浏览器检查必须验证空目录或 0 命中场景失败，且保留已知坏例回归测试（Red/Break Check）。
6. **Windows Worktree 清理**：若临时 worktree 下建了指向主仓 `web/node_modules` 的 junction，移除 worktree 前必须先用非递归删除解绑 junction，避免清空主仓依赖目录。
