# Changelog

Metapi-Go 的版本叙事。格式基于 [Keep a Changelog](https://keepachangelog.com/en/1.0.0/)，版本号遵循 [Semantic Versioning](https://semver.org/spec/v2.0.0.html)。

打 tag 时 CI 把 `## [vX.Y.Z]` 段逐字抽成该版本的 GitHub release body。**那是快照，不是引用**：tag 之后再改这里，已发布版本的发布页不跟着变。

**写作契约**（由 `docs/doc_hygiene_test.go` 机械守着，不靠自觉）

- 读者是部署和调用 Metapi 的人。一条只回答两件事：行为怎么变了、我要不要动手。
- 条目形状 `- <主体>：<事实>（#问题 → #PR）`。主体是标识符（端点、环境变量、表名、脚本）或最短名词短语，**不是修辞标题**；粗体只留给运维必须看见的动作，不当语气强调用。
- **必须写进来**：端点路径、环境变量名与默认值变化、表名与列名、HTTP 状态码变化、新增日志级别、升级后要做的动作。这是本文件唯一不可省略的部分。
- **不许写进来**：为什么以前是错的、内部 Go 符号与文件名、测试与门禁的形状、行数与计数。它们在 commit body 与 PR 里，`git log --grep '#1210'` 一步到达。
- 一条 ≤ 170 字符，**这是上限不是配额**。超了只有两条出路：拆条，或指向该事实的 owner 文档——环境变量清单、错误码表、端点清单各有 SSOT 与门禁，本文件指路，不抄第二份。
- 同族合并：同一根因或同一 PR 的多条并成一条。`开发者可见` 每版至多**一节**（门数的是节，不是条）。
- 分节固定 `安全` `修复` `变更` `移除` `开发者可见` `文档` `已知遗留`，空节不写；v0.16.23–v0.16.13 沿用当年的 `Added` / `Changed` / `Fixed` / `Security` / `Docs`，归档区不分节。`已知遗留` 只收**运维可见的残留**（配了不生效、旧数据留一行、会无界增长），有 issue 的开放项看 GitHub issues。

**两个分区**

- **治理区**（v0.16.13 起）：全条目受上述契约与门禁约束。
- **归档区**（v0.16.12 及更早）：每版只留安全修复、破坏性变更与运维动作。这些版本的全文逐字保存在各自的 [release 页](https://github.com/DeliciousBuding/metapi-go/releases)——已逐版核对，发布页与归档前的本文件段落字节一致——UI 与交互级修复因此不在这里抄第二份。

## [Unreleased]

## [v0.30.0] — 2026-12-27

### 安全

- 账号凭据：单条创建账号仅返回掩码。上游登录失败返回 HTTP 401 和 `upstreamLoginFailed`，不再误清管理会话。重绑时若身份有冲突，返回 409 并保留原配置。
- 管理面实时监控：配置 `ADMIN_CORS_ALLOWED_ORIGINS` 后，WebSocket 不再额外放行 localhost 和 127.0.0.1。使用独立开发前端时请显式列出来源。
- 登录与会话：管理会话响应禁止缓存。浏览器通过同主机、同端口的 HTTPS 页面写入时，自动模式下的会话 Cookie 和监控 Cookie 均设置 Secure。

### 变更

- 首页与上游接入：按上游、路由、下游密钥和首次成功调用引导配置。渠道页可选择直连服务、站点账号或 OAuth 授权。已有流量时优先显示运行风险和调用结果。
- 模型与路由：可查看密钥授权、候选和排除原因，使用下游密钥验证实际调用。发送测试请求会消耗额度，打开页面不会自动调用模型。
- 使用日志：串联请求和各次尝试，提供脱敏诊断复制。窄屏列表支持展开长内容，键盘操作保留当前筛选和焦点。
- AnyRouter 与 New API：可用控制台个人访问令牌或账号密码绑定。AnyRouter 通过签到接口核对当日记录，登录成功不会计为签到。模型 API Key 不能签到（#1700）。
- [签到管理](https://github.com/DeliciousBuding/metapi-go/blob/v0.30.0/docs/api/checkin.md)：新增奖励月历和异常处理，保留日志链接。升级创建 `account_checkin_state`，重启后继续当日重试。待确认时只核验，避免重复提交。
- 余额：DeepSeek 与 Moonshot 官方 API Key 可查余额，人民币按 7 元折算 1 美元。刷新期间更改站点或凭据后，请重新刷新余额和价格。
- [迁移和导入](https://github.com/DeliciousBuding/metapi-go/blob/v0.30.0/docs/migration.md)：保留新版 TypeScript 数据库中未使用的列。备份中的令牌限制或账号归属无法安全保留时会阻止导入。
- 通知：配置 SMTP 用户时要求 TLS。Webhook 请使用最终地址，重定向按失败处理。飞书、钉钉、企业微信和 Telegram 缺少有效回执或回执超过 64 KiB 时报告失败。

### 修复

- 调度器：PostgreSQL 每个实例进程需在应用池之外预留 1 条连接。失锁会停止本轮任务。修复零点计划漏补签和手动核验推迟重试的问题（#1701 → #1702、#1703）。
- 启动与健康检查：支持 IPv6 监听。已有 `.env` 无法读取或解析时停止启动。`/ready` 检查数据库，池满或 2 秒超时返回 503。`metapi healthcheck` 限时 3 秒，拒绝重定向。
- 管理会话：活动时续期。退出后同时清除管理和监控 Cookie，撤销失败可重试。浏览器限制本地存储时仍可登录。会话存储故障返回 503，上游令牌报错不再触发误登出。
- HTTPS 反向代理：浏览器确认同源且域名、端口匹配时，管理台与用户门户可直接登录和写入。真实 IP 与转发头仍须配置 `TRUSTED_PROXY_CIDRS`（#1682）。
- 管理操作：并发 GET 独立处理确认令牌和取消信号。可选请求体格式错误返回 400、超限返回 413。同步账号令牌时读取失败返回 500，异步任务显示失败。
- 后台任务：运行期间保留去重，日志截断后序号继续递增。任务执行异常标记为失败，任务列表和详情无法读取存储时返回 500。
- 账号管理：重新登录保留已有签到偏好和代理设置。Sub2API 单条创建可保存会话刷新信息。令牌同步读取所有分页，已匹配账单按上游实扣统计，确认的免费请求保留零金额。
- Gemini：原生模型目录支持分页，流式响应中断时不再误报完成。
- 代理：在请求大小限制内解压压缩 JSON。可用响应头 `X-Request-Id` 定位转发请求。日志区分上游 HTTP 408 与网关首包超时，客户端状态码和响应保持不变。

## [v0.29.4] — 2026-12-06

### 修复

- 下游密钥：修复 SQLite 部署下受限密钥仅修改名称无法保存的问题，同时保持启用状态与允许/排除列表不变（#1681）。
- 代理日志：对齐请求详情与尝试详情中的耗时展示和尝试序号提示（#1680）。
- 管理面同源校验：HTTPS 反向代理未配置 `TRUSTED_PROXY_CIDRS` 触发 403 `authCrossSiteRejected` 时，返回包含 `TRUSTED_PROXY_CIDRS` 与 `ADMIN_CORS_ALLOWED_ORIGINS` 指引的中英文提示（#1682 → #1686）。

### 文档

- 部署指南：在反向代理章节补充 HTTPS 终结场景下 `TRUSTED_PROXY_CIDRS` 与 `ADMIN_CORS_ALLOWED_ORIGINS` 的配置说明（#1682 → #1686）。

## [v0.29.3] — 2026-11-29

### 安全

- IP 白名单与出站访问：白名单统一识别同一 IP 的 IPv6 等价写法及映射 IPv4 地址。仅允许公网的出站请求在 DNS 解析前拒绝云元数据主机名（#1666）。
- 限流与下游配额：IP 达到窗口上限后持续拒绝请求直至窗口重置。预计输入 token 超过剩余额度时返回 429，同一计费事件重复结算只计费一次（#1666）。
- 下游密钥：控制台编辑时保留允许和排除列表中的 `direct_grant` 及未知 `kind` 引用。保存后若返回 `staleRouteIds` 或 `prunedRouteIds`，页面提示检查路由（#1674）。

### 修复

- 管理 API：要求 JSON 对象的写请求收到顶层 `null` 时返回 400。`POST /api/downstream-keys` 和 `PUT /api/downstream-keys/:id` 对无效配额值返回 400，更新时按字段名精确区分大小写（#1672）。
- `POST /api/settings/backup/import`：恢复与 `/api/settings/backup/import/preview` 预览采用相同校验，遇到无效渠道限流、流式策略或密钥配额时均返回 400，保留现有数据（#1672）。
- 模型路由：无效的 `re:` 模式不匹配模型，通配符 `*` 可匹配含星号的模型名（#1666）。
- SSE 流：超长事件的结束符跨越网络分块时，仍能识别后续事件和 `[DONE]` 结束标记（#1669）。
- New API：查询用户分组时支持通过 Cookie 读取 `/api/user_group_map`。创建令牌时，即使后续凭据尝试失败，仍保留上游已明确拒绝创建的结果（#1668）。
- Direct OAuth：刷新异常中断时，并发等待者收到错误，后续请求停止重复兑换状态未明的凭据（#1670）。
- 控制台：路由与 OAuth 页面连续修改筛选时保留各项更改。金额、延迟和百分比舍入到零时显示零，越界日期不再中断页面渲染（#1667）。

### 变更

- `GET /api/channels`：新增 `q`，可按源模型、路由模型模式、站点名、账号用户名、OAuth 路由单元名或令牌名搜索。支持与状态筛选和分页合用，`%` 和 `_` 按字面匹配（#1678）。
- `GET /api/stats/proxy-logs`：`view=meta` 和 `view=full` 的 `clientOptions` 列出日志中的客户端族。尝试视图按 UTC RFC3339 提交 `from` 和 `to`，结束时间包含所选分钟的最后一秒（#1674、#1678）。
- `GET /api/stats/requests/:id`：返回 `downstreamKeyName`，请求未记录 `ownerUserId` 时从关联密钥补齐。请求列表按当前页汇总各次尝试的用量与费用（#1678）。
- `GET /api/oauth/connections`：按账号返回可用模型总数 `modelCount`、按名称排序的 `modelsPreview` 和关联渠道数 `routeChannelCount`。控制台重新绑定时可直接完成授权并查看结果（#1674、#1678）。
- `gateway_requests`：升级自动补建用户分页索引 `(owner_user_id, started_at, id)`，并移除 `proxy_logs_created_at_idx` 和 `proxy_logs_client_app_id_created_at_idx`（#1673）。
- 可观测页：流量图将 `period`、`metric` 和 `failedOnly` 写入 URL，便于分享筛选结果。只看失败时汇总随之更新，用量热图可按站点或模型跳转至 `/proxy-logs`（#1671）。
- 控制台资源：移除 `streamdown` 和 `@hugeicons` 依赖以精简前端包，图标统一使用 `lucide-react`。Markdown 图片仅显示替代文本，链接仅允许 HTTP、HTTPS 和 `mailto`（#1677）。
- 运行时设置：站点、路由、代理和鉴权等表单复用已加载的设置，减少编辑时的重复计算，保存时仅提交改动字段（#1675）。

### 开发者可见

- 功能地图：开发文档按接入、调用、诊断和恢复列出控制台页面、对应的后端 API 与关键交互，方便从页面定位功能入口（#1676）。

## [v0.29.2] — 2026-11-29

### 安全

- 管理与下游 IP 白名单：非法或损坏配置改为拒绝访问并按修改即时生效；管理注销遇存储故障返回 503 并保留会话 Cookie，主令牌轮换原子撤销全量旧会话，管理端同源校验对齐完整协议与端口，备份导入 5xx 隐藏内部错误（#1658）。
- 依赖安全：升级 `pgx/v5` 至 v5.13.0（修复异常响应触发的越界崩溃 GHSA-w9rp-vfrh-q8vv），同步升级 `modernc.org/sqlite`、`x/crypto`、`gjson` 与 `sjson`（#1621）。

### 修复

- 并发与稳定性：消除模型探测热切换死等、OAuth 刷新取消与异常唤醒缺陷及限流器后台协程泄漏；优化 Responses WebSocket 会话缓存满载淘汰与高并发访问性能（#1661）。
- 表单与导航：修正小尺寸下拉选择触发器的垂直内边距裁剪，并修复站点公告提醒链接路径（#1657、#1664）。

### 变更

- 控制台交互：全站切换时间范围与后台轮询改为零闪烁静默刷新；代理日志支持行内拖选防误触抽屉、`/` 快速搜索、`j`/`k` 抽屉翻页与尝试记录直达渠道；`⌘K` 支持冷却与熔断状态直达恢复（#1660）。
- 设计系统与可访问性：声明原生深浅色控件方案并补充等宽字体中文兜底，按控件与数据分区规范文本可选性，统一双通道状态徽章对比度、通知提示无障碍播报与品牌图标光学缩放（#1662）。

### 开发者可见

- 数据库抽象与验证流水线：统一双库事务自动重绑定并清零全局数据库单例；PostgreSQL 测试改用进程独占临时 schema 隔离，高风险包行为测试与工作流检查前移至 PR 门禁，浏览器验收接入光学对齐与静默刷新校验（#1649–#1657、#1659、#1663、#1664）。

## [v0.29.1] — 2026-11-28

### 修复

- 上游故障转移：返回 429 或 5xx 错误信封时改为继续故障转移，不再误把错误信封当作成功响应终止重试（#1636）。
- 发布流水线：修复 SemVer tag 触发时镜像准备与发布作业因前置跳过条件被意外跳过的缺陷（#1634）。

### 变更

- `POST /api/admin/test-channel`：新增对 OAuth 路由单元的显式通道探针支持，便于诊断 OAuth 成员可用性与延迟（#1636）。
- 控制台：优化 `/oauth`、`/user-portal`、`/checkin` 与 `/users` 页面的交互反馈、筛选与空态呈现（#1636）。

### 开发者可见

- 持续集成与架构门禁：PR 与主线推送收口为轻量静态与编译门禁，全量双库集成与浏览器验收迁入独立 Nightly 流水线；清零跨层豁免、全局数据库单例与处理器层直接数据库驱动导入，并锁定前端零警告检查（#1634、#1636–#1647）。

## [v0.29.0] — 2026-11-28

### 安全

- 媒体下载与目录鉴权：拦截媒体下载中的 SSRF 风险与无认证目录请求头泄漏，收紧视频任务归属校验，阻止普通用户绕过配额限制（#1627）。

### 修复

- 代理转发与计费：上游已执行或 WebSocket 已写出后不再跨渠道重放；保留原生 Responses `response.incomplete`、64 位大整数与 Gemini 模态明细；修正显式零价目录计费、超长 SSE 帧后用量保留与 OAuth 成员归因（#1632）。
- Direct 跨协议与流式生命周期：修正跨协议超时预算、客户端取消早退、异常响应导致的预算冻结与压缩流竞争（#1629）。
- OAuth 配额与凭据状态：修复配额刷新覆盖并发更新凭据、并发重绑回滚、跨库备份及刷新族状态机边界（#1628）。
- 对话重试：正数 `PROXY_FIRST_BYTE_TIMEOUT_SEC` 超时后不再反复等待完整首包窗口；快速 401 不消耗备用窗口，耗尽后保留真实上游错误。请求原因保留首个失败的安全分类（#1562）。
- 前端交互：输入法组词按回车保留草稿文本，并为模型移除和表格滚动补充键盘无障碍支持。
- 前端动效：取消表格行进入延迟，并将减弱动态效果收口至各组件自身处理。
- 构建运行时：升级 Go 1.27.4，修复 HTTP/1 请求体限制与响应头并发导致的崩溃（GO-2026-6859）。
- 关于页：许可证显示为仓库声明的 `AGPL-3.0-only`。
- OAuth 派发：HTTP/WS 在凭据解析后重验当前授权，兑换期间撤权、来源/端点或请求配置变化不使用旧准入派发；拒绝不追加上游尝试或重复预算准入（#1589）。
- Responses WebSocket：正常结束会话时先完成关闭握手再停止读取，避免 Key 轮换或撤权后的连接以 EOF 异常结束（#1561）。
- AxonHub 导入：有效条件关联按请求筛选候选并保留源优先级与协议边界；Responses WS 的原生尝试与 HTTP 回退共用每 turn 的条件上下文；缺少请求上下文的解释标为未评估，重新导入保留同一成员身份（#1561）。
- OAuth 账户：刷新后仍能读取规范化存储的 refresh token、到期时间与会话状态，连续刷新可使用轮换后的凭据，账户身份继续以独立列为准。
- 客户端接入：管理员配置与检查共用所选客户端和公共模型，切换后清理旧结果；个人模型页创建 Key 后保留同模型的接入说明，一次性密钥仅留当前对话框（#1568）。

### 变更

- `proxy_logs.conversion_details` 与 `proxy_logs.stream_timing`：自动新增可空列并随跨库迁移保留；`/api/stats/requests/:id` 与 `/api/stats/proxy-logs/:id` 返回分段流式测速、协议桥接轨迹及分层缓存与托管工具计费明细（#1632）。
- 可观测接口：新增 `GET /api/stats/flow` 聚合流量流向；`/api/monitor/health`、`/api/stats/overview` 与 `/api/stats/slow-requests` 补齐站点名、冷却原因、首字节延迟与 24h 样本（#1632）。
- `POST /api/admin/test-channel`：探针响应补齐 `basis`、`firstByteLatencyMs` 与 `upstreamReportedModel` 诊断字段（#1632）。
- 控制台：日志详情新增分段流式瀑布、桥接轨迹、分层计费、键盘翻页与一键复现；可观测页新增流量流向图与静默刷新；渠道页新增内联探针、四协议可达性矩阵与静态插件清单预览；多页面统一双通道状态徽章并收紧密度（#1632）。
- 外观设置：页头与移动侧栏共用单一外观入口，设置精简为浅色、深色、跟随系统和显示大小；统一配色、字体、圆角及自动内容宽度，保留已保存的模式与字号，移除多轴主题覆盖与衬线字体依赖（#1611）。
- 视频 provider：可显式声明 `deleteTask` / `remix`，复用原任务程序、授权与累计用量；删除保留原生 204，remix 创建独立任务且写操作不重放。回退前处理含新 hook 的模块及持久任务（#1589）。
- 渠道图片 provider：逐槽显式 `imageTasks.stream` 支持生成/编辑 SSE 预览与完成，复用原请求取消/用量/网络边界；旧模块不自动启用，回退前需替换含新声明的模块（#1589）。
- 渠道程序档案：提交前持久捕获；新增 `/api/channel-plugin-versions/prune`，仅在线回收声明 `taskCapture:"durable"` 的无引用档案，冲突返回 409；旧档案与遗留捕获使用显式停机维护，见插件合同（#1589）。
- 渠道插件档案恢复：增加历史任务程序索引与精确源码恢复入口，缺失档案按原指纹恢复并保留当前渠道权限，不以最新版替代旧媒体任务程序。
- 渠道 Decisions：新增独立 Decisions HTTP 端点与模型授权，支持原生同步 JSON、输入与问题校验、精确数字、用量和取消；AxonHub `openai/decisions` 按源构造合同导入，不借用生成协议权限。
- 模型目录刷新：OAuth 凭据与转发共用当前状态解析和刷新，预览后应用复用有效 token；拒绝或撤权后不再尝试旧缓存 token，发现的新模型仍不自动授予访问权。
- OAuth 刷新：同一签发方/client 的账号与 direct 副本共享持久消费保护；`credential_refresh_families` / `credential_refresh_aliases` 随备份迁移保留。结果未知或退休 token 需重新授权，不重新兑换；回退旧版须先停用 OAuth 并换新凭据（#1589）。
- 代理设置：移除没有 session 租约或队列执行机制的并发/等待编辑项，保留 API、环境变量与已存值兼容。模型测试场明确为“渠道诊断”，保留原地址、对比工具与深链接，并区分管理审计和普通调用账本。
- 使用日志：按模型请求展示结果、用量与费用，协议/接口移入详情；普通 API 访问与管理操作进入审计日志，模型完成率排除普通访问。
- 依赖：升级 RelayKit 至 v0.3.8，同步更新 pgx 数据库驱动与 JSON/SQLite 修复，保留新增 moego 依赖的 MIT notice（#1612、#1626）。
- 渠道 provider：四个图片槽可显式声明异步 submit/query/taskResult，分别保存查询模板与认证；单次提交不重放，逐次复核当前权限并保留原始累计用量。URL/base64/data URI 复用无凭据媒体下载，流式门面明确拒绝；回退前替换模块与查询配置（#1589）。
- 渠道 provider：新增自定义 Key 头与 HS256 JWT 宿主认证声明，密钥不进入 JS，显式 none 与 CDN 保持无凭据。转发材料非法时派发前返回 503，目录返回 400；回退前需替换模块并处理其持久任务（#1589）。
- 渠道 provider：接通其余原生同步 JSON 与图片/音频 multipart，按已选端点槽绑定共享路径；非 JSON 音频/字幕原样转发，不执行 JS 解码。原始用量及错误仍优先，异步媒体不隐式借内置 profile 轮询（#1589）。
- 渠道 provider：三个视频槽可显式启用 multipart；插件只接收字段/文件引用，宿主编码并保留文件限制。旧模块仍仅 JSON，未声明格式返回 415；回退前须替换声明 `requestKinds` 的模块（#1589）。
- 渠道 provider：接入视频 JSON 提交、查询与内容 hooks，持久任务升级后恢复原程序；原始任务用量在解码失败时仍计累计差额，CDN 下载隔离渠道凭据并固定公网 IP。multipart 尚未接入，回退限制见插件合同（#1589）。
- 渠道 provider：接入现有 Ollama 匿名身份与显式无认证目录，仍校验当前凭据/端点资格；空 Key 或失败解析不放行，回退前需替换声明 `none` 的模块与配置（#1589）。
- 渠道 provider：新增原生 JSON/SSE/WS 与聚合的响应 decoder；按 manifest 观测原始 token 字段，解码失败仍记已收到的用量、不重放请求。使用新字段的模块回退前需替换（#1589）。
- 渠道 provider：新增 API v2 独立绑定与模型目录 hooks，快捷接入/高级编辑支持选项和自定义目录；默认端点仅新建时补缺，升级不移动目标。回退旧版须移除绑定并替换或卸载 v2 模块（#1589）。
- 渠道插件：新增独立 `responsesCompact` / `responsesWebsocket` 绑定；WS 每轮固定版本、原始用量先于事件投影，失败不重放。回退旧版须移除新绑定并替换或卸载含新协议声明的插件（#1589）。
- 渠道高级设置：可编辑流式策略、RPM/实测 TPM、并发与排队；修改单项保留其余策略，全部归零显式清除限流；界面区分本进程硬限制和 TPM 选路偏好（#1589）。
- 渠道插件：新增 `/api/channel-plugins` 管理与有序 HTTP wire hooks；`channel_plugins` 保存本地可信代码，备份导入不安装插件；停用已绑定插件使新请求返回 503（#1589）。
- `upstream_channels.stream_policy`：自动新增并默认 `unlimited`；导入与管理 API 支持 `require` / `forbid`，文本非流请求仅在无原生候选时聚合所需流，完整备份保留策略（#1561）。
- Key 路由：支持 `accessPolicy.routingStrategy` 与 `traceStickyMode`；`token_routes.trace_sticky_mode` 默认禁用，成功会话偏好按 Key/模型隔离；源评分差异继续在导入预览说明（#1561）。
- AxonHub 导入：原生 Responses 压缩与 direct WebSocket 使用独立授权，支持逐轮凭据刷新、撤权和有界连接生命周期（#1561）。
- 渠道导入：支持有序 JSON/header 操作与协议序列化选项，保留导入预览中的授权与不支持边界；普通用户拒绝扩大已准入预算或增加不支持能力的请求变换（#1561）。
- 渠道限流：AxonHub 正数 RPM/TPM/并发与 FIFO 队列可导入；`upstream_channels.rate_limit` 默认 `{}`，管理 API 支持整份替换。计数仅在本进程生效，重启清零（#1561）。
- AxonHub 导入：支持 Antigravity 项目 OAuth 与 Gemini JSON/SSE 转发及协议转换；多源回退仍明确列为残留，测试用 fake providers 不生成供应渠道（#1560）。
- `ANTIGRAVITY_CLIENT_SECRET`：启用 Antigravity token 兑换或刷新前须注入签发客户端的 secret；没有内置默认值，未配置时拒绝兑换。

### 开发者可见

- 工具链与工作流：升级开发和 CI 工具链至 Go 1.27、Bun 1.4、Node 26 LTS 与 golangci-lint v2，分离 PR 影响面与主线全量验证，新增跨平台 `vet`、双语字典与移动布局防回归检查（#1624、#1631、#1632）。

## [v0.28.0] — 2026-11-01

### 变更

- 渠道：新增 Sub2API、vLLM、SGLang 和自定义模板；创建支持多协议选择及高级自定义端点、请求头、参数，预设不再限制可配置协议，存量模型授权保持不变（#1566）。

### 修复

- 客户端配置：导出支持公共模型名，Claude 使用网关根地址与合法 settings JSON；Codex 使用 Responses provider TOML 和独立 `METAPI_API_KEY` 环境变量步骤，凭据不写入 provider 配置（#1568 → #1569）。
- 凭据导出：明文及管理员确认值不再进入请求缓存；关闭或切换 Key 取消导出并重新确认，打开外部应用不再自动复制凭据覆盖剪贴板（#1568 → #1570）。
- 模型发现：已配置协议的目录首请求返回 404/405/501 时尝试下一个目录；鉴权失败、畸形响应、分页失败和权威空目录保持原处理（#1566）。
- 渠道适配：修复 Vertex Gemini 转发与已有适配器表单校验；GCP 高级连接保留延迟兑换令牌，模型建议明确标记为未验证（#1566）。

### 开发者可见

- happy-dom：测试依赖升至 21.0.4，修复导入别名处理导致的代码执行漏洞（GHSA-834v-8h66-3h79）；源码开发者需按锁文件重新安装依赖。

## [v0.27.4] — 2026-10-25

### 修复

- 备份导入：AxonHub 未启用的 `rateLimit` 不再导致整条渠道被跳过；正数限额和未知字段仍跳过渠道，已知限流字段类型错误返回 400（#1561）。

## [v0.27.3] — 2026-10-24

### 修复

- 备份导入：AxonHub 条件已开启但谓词缺失或为 null 的模型与开发者关联按无条件保留；未知 `when` 字段列为 residual 并跳过该关联，避免扩大路由范围（#1561）。

## [v0.27.2] — 2026-10-23

### 修复

- 代理：原生 Responses 的完整 reasoning 输出项在非流式响应和 `response.completed` 文档中也会把显式 `status:null` 修成 `completed`，失败、不完整和畸形项保持原样（#1396）。

## [v0.27.1] — 2026-10-23

### 修复

- 代理：原生 Responses 只把完整 reasoning 输出项的显式 `status:null` 修成 `completed`，失败、缺状态和畸形项保持原样（#1396）。
- 备份导入：AxonHub Codex 的 `openai/responses_websocket` 默认端点会列为未迁移 residual，不再静默丢失或假装支持（#1396）。

## [v0.27.0] — 2026-10-22

### 安全

- 构建工具链：最低 Go 升至 1.26.10，镜像构建使用 1.27.3，修复 crypto/x509 的中间证书信任问题（GO-2026-6809）；源码部署需升级工具链并重新构建。

### 修复

- 代理：客户端请求体不合法导致的上游 4xx 不再记为渠道失败，malformed Responses 请求返回 400 后不会把健康的上游 grant 打入冷却并让后续请求 503。
- 模型探测：探测超时后仍写入健康记录，超时渠道会按失败策略进入冷却，而不是在记录阶段再次超时并丢失结果。
- 界面：路由展开改为紧凑通道行，详情侧栏按容器宽度重排；日志摘要压成单行条，低频筛选与列默认收起。
- 路由工作区：重复检查相同输入会重新评估；检查失败不再显示上次的候选和下游 Key 准入结论，可直接重试。

### 变更

- 个人体验：请求支持本人保留记录的模型/内部 ID 检索、结果与配额状态筛选及安全排障摘要；详情返回保留筛选。Key 显示过期与限额状态，创建中保护一次性响应；改密增加确认，调组刷新清理旧接入缓存。管理员授权支持搜索与仅已授权筛选，配置后返回开通检查。
- 用户配额：个人请求展示请求时倍率、报告用量、预留与结算结果，明确区分零值、未知和待核对；概览请求数改用保留的个人请求记录，轮换或删除 Key 不丢失记录归属。
- 用户开通：管理员可按需检查账号、组授权与额度配置，复制完整的一次性激活说明，并预览额度调整；个人概览按实际模型、Key 与请求提示接入步骤，模型接入明确协议和能力边界。
- 个人接入：`/api/user/models` 增加有配置依据的协议示例、目录参考价与当前组倍率；用户页支持搜索分页、复制请求示例及结果排障提示。参考价不作为用户售价，未知不代表免费。
- 个人密钥：新增 `POST /api/user/keys/{id}/rotate` 与确认界面；保留身份、限制、计数和历史，新密钥仅展示一次，旧密钥不能用于新请求或既有 WebSocket 下一轮。
- 用户管理：新增普通用户、单一用户组与组路由授权 API 及管理界面，写入需管理员再次确认；首次默认组用户创建自动建立空授权分组。现有系统 Key 行为保持兼容。
- 用户 Key：管理员可绑定用户发放 Key；HTTP 请求和 Responses WebSocket 每轮按当前组的硬路由权限执行，调组、停用和撤权对已有 Key 生效。请求/尝试固定历史用户与组归属；可移植备份明确排除用户 Key 和用户记录，导入拒绝丢失归属，整库迁移保留归属。
- 个人控制台：新增独立 `/user` 激活登录、模型目录、个人密钥、请求记录和改密；负责人通过 `/users` 开通账号与发一次性激活/重置码。用户会话独立、服务端可撤销，个人数据查询在存储层强制归属。
- 用户额度：所有 Key 共享 token 配额，组倍率按请求固定，原子预留并幂等结算；默认有限零额度，未知用量保留预留并提供负责人显式核对。配额不是美元余额，不承诺上游单次严格不超报；首版用户 Key 暂不开放媒体、异步与未知用量协议，系统 Key 不受此限制。
- 登录页：移除令牌来源与部署说明，仅保留登录表单、必要状态提示及语言和外观切换。
- 上游凭据：默认显示五项，支持全列表搜索与逐批展开；编辑表单按需加载，筛选和收起列表不会丢失未保存草稿。
- 路由诊断：候选支持按评估状态、身份、模型及原因查找，保留服务端顺序与配置优先级、权重；账号通道禁用及模型不匹配提供命中路由编辑入口。
- 备份导入：支持 Magpie `.magpie-backup`，口令只随请求体发送；渠道、模型、分组、路由与网关密钥在单事务导入，重导入按来源身份更新。
- 备份导入：Magpie 无法等价表达的能力在预览中列为残留项；网关密钥的模型或账户范围无法解析时以阻断状态导入，不扩大权限。

### 文档

- 部署指南：优先推荐从 GHCR 拉取预构建 Docker 镜像，Release 二进制与源码构建保留为备选；中英文 README 补充 Magpie 致谢。

## [v0.26.0] — 2026-10-19

### 安全

- 代理准入：`Upgrade: websocket` 头不再跳过 RPM/TPM 与 `max_requests`；Responses WebSocket 每条消息复查密钥状态、策略与配额（#1499）。
- 代理路径：`/v1/files/{fileId}` 与 `/v1/videos/{id}` 只接受 `[A-Za-z0-9_-]{1,200}`，编码斜杠、双重编码与 `..` 返回 400（#1500）。
- 文件与视频：`/v1/files` 与共享上游视频映射按下游 Key 强制归属；未命中或归属不符返回 404，列表只含本 Key 对象；升级前创建的对象无归属，保持不可见（#1509）。
- 下游价格：`/v1/pricing` 与 `/v1/models/price-compare` 只返回该 Key 可见的站点与模型，移除账号级内部字段；`days`≤30、`topModels`≤12、`limit`≤100、`pricePageSize`≤20（#1510）。
- 管理面：备份导入、WebDAV 配置/导入、数据库迁移与连通性测试、恢复出厂、清空用量、下游 key 创建/轮换、上游 token 明文读取要求 `X-Admin-Confirm-Token`；响应带 `Cache-Control: no-store`（#1502）。
- 管理面：Cookie 写请求校验 `Origin`/`Sec-Fetch-Site`；额外来源用 `ADMIN_CORS_ALLOWED_ORIGINS` 放行，未配置时非浏览器客户端不受影响（#1502）。
- 运行时设置：`systemProxyUrl`、`telegramApiBaseUrl`/`telegramBotToken`/`telegramChatId`、`adminIpAllowlist`、SMTP 与通知目的地变更，及 `POST /api/settings/system-proxy/test` 需主令牌确认（#1502）。
- 代理地址：站点、账号、下游 Key 与 OAuth 连接写入非空 `proxyUrl` 需 `X-Admin-Confirm-Token`；scheme/host 非法或含控制字符返回 400（#1511）。
- 管理员令牌：未设置 `AUTH_TOKEN` 时首次启动生成 32 字节随机令牌并写入 `DATA_DIR/admin-token`（0600）；轮换默认由服务端生成并只返回一次；显式令牌短于 8 字节拒绝启动，短于 16 字节告警（#1512）。
- 启动：数据库 `auth_token` 为内置默认、空值或短于 8 字节时拒绝启动；数据库值覆盖环境变量时记录 WARN（#1511）。
- 凭据回显：账号列表与搜索不再返回 refreshToken、idToken、passwordCipher；站点 `apiKey` 改为 `apiKeyMasked`+`hasApiKey`，`cfClearance` 不再回传（#1503）。
- 敏感读接口：`/api/settings/auth/info` 只返回 `customized`/`configured`/`length`；imported upstream `customHeaders` 值掩码（#1503）。
- 告警放大：模型名在事件消息中截断到 4 KiB，节流表有上限并清理；超大单元格导出改为截断并在 `metadata.warnings` 记录（#1498）。
- 备份导入：拒绝出口代理、通知、管理员 IP 白名单与日志清理设置；配额账本拒绝负值与不合理时间戳（#1501）。
- 出站：Telegram、SMTP、目录源与 WebDAV 默认拒绝环回/私网/metadata；SMTP 仅允许 25/465/587，自建内网目录源用 `PRICING_CATALOG_ALLOW_PRIVATE=true`（#1504）。
- 匿名端点：`/api/auth/login|logout|session` 请求体上限 4–8 KiB；`adminIpAllowlist` 同时约束登录端点（#1504）。
- 媒体：上游响应中的 image/video URL 二次抓取默认仅允许公网目标（#1506）。
- 下游密钥：`?key=` 仅接受于 `GET /v1/models`、`/v1beta/models` 与 `/gemini/{version}/models`；其他路径要求请求头，浏览器 WebSocket 改用 `openai-insecure-api-key.<key>` 子协议（#1515）。
- 配额：`accessPolicy.quota` 的请求数/Token 改为准入事务内预留、完成时结算，新增 `downstream_quota_reservations` 表；成本配额仍在完成后结算（#1513）。
- 数据目录：SQLite 数据目录权限为 `0700`、数据库文件为 `0600`；`/ready` 的数据库探测最多每秒一次（#1515）。

### 修复

- 备份：全量导出不再携带在途配额表 `downstream_quota_reservations`，避免恢复后占用目标实例配额；已结算的 `downstream_quota_usage` 仍保留（#1517）。
- 备份导入：旧导出中的在途配额表在预览和导入时跳过，并以 `ignoredTables` 报告；手写数据和其他排除表仍返回 400（#1517）。
- 备份导入：AxonHub 的 `managementApiKey` 不再导致整条渠道跳过，改为 `management_api_key_not_imported` 残留项（#1396）。
- 站点公告：旧单条通知自动合并，点击列表行就地展开 Markdown 正文与更新历史；重复同步不再新增公告（#1489）。
- 下游密钥：升级时将旧根密钥原值迁入 API 密钥，移除独立设置和鉴权入口；新安装无需 `PROXY_TOKEN`，旧设置写入返回 410，鉴权数据库不可用返回 503（#1491）。
- 模型比价：展示官方目录基准、站点各分组的输入/输出与缓存单价、倍率和计算明细；报价按账号手动刷新，历史平均费用单独标注（#1492）。
- 备份导入：AxonHub 预览优先展示将写入的配置与迁移差异，来源记录数改为展开查看，避免与实际导入数量混淆（#1396）。
- 概览告警：修复同名告警自动刷新和重排后旧行残留，严重级别与跳转目标保持对应。
- 模型数据源：手机端按条目显示完整 URL、同步状态和文字操作按钮，无需横向滚动即可编辑、启用和删除；保留拖动与键盘排序。
- 模型数据源：`PRICING_CATALOG_ENABLED=false` 时仍可管理数据源，`GET /api/models/catalog-sync` 从 409 改为 200 并返回 `enabled: false`；读取失败可重试（#1483）。
- 备份导入：AxonHub 预览用中文或英文解释未迁移项、密钥阻断和选路差异，保留来源渠道与模型标识（#1396）。
- 界面：统一页面边距、字号与控件尺寸，设置表单限制阅读宽度；模型列表减少徽章，手机卡片调整描述字重与菜单位置；概览精简时间选择、手机指标改为两列；详情打开时保留标题并避让关闭按钮；创建 Key 后移除重复提示。
- 列表分页：修复窄屏多页时条数选择器被裁切；窄处显示页数摘要，宽处保留页码直达。
- SSE 与媒体下游：统一用 `PROXY_STREAM_WRITE_TIMEOUT_SEC`（默认 60 秒）逐次限制写入与 Flush；旧 `PROXY_SSE_WRITE_TIMEOUT_SEC` 仍作别名，客户端停止读取后释放上游与站点并发槽（#1519、#1520）。
- 代理日志：请求取消后仍在 1 秒有界窗口写入 request/attempt 完成记录，避免客户端断开造成关联记录缺失（#1520）。
- 模型：点击名称可直接查看详情，关闭后焦点返回原入口；复制模型名和测试入口移到详情顶部，长说明可展开阅读；未知品牌图标统一中性色，修复对比度不足。
- 连接：修复管理令牌输错后无法重试；关闭或切换 Key 后重新解锁，验证接入移到客户端配置之前。
- 接入验证：请求期间禁用模型切换和重复检查，切换模型清除旧结果，关闭对话框取消验证请求（#1518）。
- 密钥复制：剪贴板写入失败时保留复制按钮，成功后才显示勾号并更新按钮提示。

### 变更

- 直连上游：新增 `PROXY_DIRECT_ACCOUNT_MAX_CONCURRENCY`（默认 `0`）按 `upstream_credentials.id` 限制进程内并发；饱和候选跳过且不消耗真实重试预算（#1522）。
- 直连上游：会话头按下游 Key 派生命名空间，同一上游账号下不同 Key 不再共享上游会话（#1515）。
- 接入验证：连接对话框可选择 Chat、Responses 或 Messages，仅向所选协议发送一次非流式请求；空输出、错误和非法响应不再显示成功，切换协议清除旧结果（#1518）。
- 模型测试场：改为对话画布与底部输入框，渠道和参数移入设置；`POST /api/test/chat` 保留多轮上下文和协议参数，默认最多生成 1024 token，请求超时 60 秒（#1490）。
- 路由：点击列表行即可展开渠道、权重、状态与价格来源，可同时查看多条路由；缺失费率保持未知（#1493）。
- OAuth 路由诊断：展开查看各成员的阻断原因和冷却时间，通过 `POST /api/oauth/route-units/{routeUnitId}/members/{memberId}/cooldown/clear` 单独清除成员冷却，保留累计统计（#1396）。
- 模型列表：受限下游 Key 的 `GET /v1/models` 可见结果按策略缓存 15 秒，策略或目录变化立即失效（#1514）。

### 开发者可见

- 发布：GHCR 镜像改为 amd64/arm64 原生并行构建并合并 manifest；发布前匿名回拉冒烟并校验 cosign 签名，已发布版本 tag 不可覆盖（#1496、#1497、#1508）。
- 安全模型：新增 `docs/security-model.md`，记录信任边界、各边界控制点与已知设计限制。
- 本地验证：统一入口 `bash .githooks/pre-push-project`，前端、Go 与双方言集成分 lane 并行；离线 E2E validator 改为 pytest 原生收集。

### 已知遗留

- 成本配额：`max_cost` 在选路前无法获知真实单价，并发在途请求仍有少量超支窗口；请求数与 Token 配额已原子预留（#1513）。
- 升级前的 Files 与托管视频没有归属映射，升级后保持不可见；需要重新上传创建，或由维护者按需补映射（#1509）。

## [v0.25.0] — 2026-10-17

### 变更

- 部署：仓库只保留一个 compose 入口；镜像由 `METAPI_IMAGE` 固定，主机绑定由 `METAPI_BIND_ADDRESS`/`METAPI_PORT` 控制。
- 发布：master 镜像标签改为 `edge`/`sha-*`，稳定 tag 同时发布 `vX.Y.Z`/`X.Y.Z`/`X.Y` 并更新 `latest`。
- 请求日志：新增 `gateway_requests` 与 `proxy_logs.gateway_request_id`，分别记录网关终态和上游尝试；`/api/stats/requests` 提供请求查询，历史日志保持未知、不回填（#1465）。
- 请求诊断：默认按请求展示完成、断流、取消和零派发；概览单独统计请求完成率，历史尝试仍可查询。记录写入失败新增 WARN，不改变代理响应（#1465）。
- 侧边栏：根导航按任务域分组——概览、上游、模型与路由、访问、请求与诊断、设置；仅调整入口组织，不改既有 URL 与深链（#1396）。
- OAuth：新增 GitHub Copilot 设备码接入——展示用户码并按 `retryAfterSeconds` 轮询完成授权，GitHub 令牌仅用于交换短期 Copilot 令牌（#1396）。
- AxonHub 导入：`github_copilot` 翻正为可导入，静态 Key 与自定义端点明确拒绝；直连凭据首次请求时交换 Copilot 令牌（#1396）。
- AxonHub 导入：`xai_subscription` 翻正为可导入，要求结构化 OAuth refresh token 与官方 client；静态 Key、自定义 base/path 明确拒绝（#1396）。
- 直连上游：新增 `xai-subscription` Responses profile，固定 `https://cli-chat-proxy.grok.com/v1/responses` 并发送 xAI Grok CLI 身份头，客户端不能伪造这些身份头（#1396）。
- 直连上游：`github_copilot` Chat 端点固定为 `https://api.githubcopilot.com/chat/completions`，并带 Copilot/VS Code 身份头（#1396）。
- 路由诊断：候选解释投影新增冷却截止时间；账号/OAuth 单元可在候选行清除冷却（`POST /api/channels/{id}/cooldown/clear`，幂等），清除后自动复评（#1396）。
- 路由诊断：直连 grant 成员清除冷却走 `POST /api/imported-upstreams/members/{id}/cooldown/clear`，与账号单元同样按候选类型提供入口（#1396）。
- 路由工作区：`/token-routes` 顶部新增模型/协议/可选下游 Key 的只读诊断面板，直接展示准入结论、候选资格与阻断原因，并保留命中路由与 Key 日志深链（#1396）。
- 路由工作区：Key 准入阻断新增“编辑 Key”深链，按阻断维度定位到对应表单控件；IP/速率等暂无表单入口的维度只打开编辑 Sheet，不伪装定位（#1396）。
- 代理日志：新增可空的 `downstreamPath` 入口字段；详情按已记录接口、模型和可选下游 Key 打开当前路由诊断，未知或不支持的接口不显示入口（#1396 → #1461）。
- 概览：`GET /api/stats/overview` 新增 `requestSummary`/`requestPoints`，按 `requestId` 聚合；缺少 `requestId` 的旧 attempt 以 `legacyAttemptCount` 与 `partial` 标注（#1396）。

### 修复

- 下游 Key：请求入口支持与路由一致的 `*`/`?`/`re:` 模型匹配；指定路由授权正常生效，`GET /v1/models` 展示其可选模型（#1396）。
- OAuth 路由池：成员选择应用下游 Key 的站点、凭据和直连渠道限制；诊断预览与实际转发保持一致（#1396）。
- 清除路由冷却：`POST /api/routes/:id/cooldown/clear` 写入失败时返回 `500`，界面显示失败；数据库恢复后可重试（#1396）。
- 运维 WebSocket：`/api/admin/ops/ws` 正常响应 Ping，并在客户端关闭连接后停止推送，无需调整配置（#1473）。
- Chat 流：已开始返回 choice、但未收到非空 `finish_reason` 就结束的流记录为输出中断；后续 `[DONE]` 不再使其误报完成，已解析用量保留。
- 账号 API Key：支持携带所选 Key ID 新建路由，重选账号保留指定 Key；列表加载失败显示重试。通道新增接口拒绝错账号或不存在的 Key（`400`），凭据读取失败返回 `500`。
- 路由通道：修复 PostgreSQL 下新增通道的查重失效；查重读取失败返回错误，批量添加保留已成功项。
- 管理 API：数据库读取失败返回 `500` / `resourceLoadFailed`，不再误报 `404` 或空结果；比价数据含非法行时显示错误并可重试，不再静默清空（#1396）。
- 代理日志：详情新增 `requestAttempts.lastAttempt`（末次已记录尝试），关联未知时显示未知；概览成功率改按末次尝试统计（#1396）。
- 接入验证：HTTP 200 的非 JSON、错误对象或无有效消息的 Chat 响应不再显示成功；非法模型列表与空目录分别报告（#1396）。

## [v0.24.0] — 2026-10-14

> 接入链闭环：GCP 服务账号凭据与 Vertex（Gemini/Anthropic）预设、通道模型目录重新发现、请求级尝试视图与 Key 情境准入解释；密钥限制徽标与维度筛选；连接对话框内两步验证与按密钥日志深链。

### 变更

- 模型页：`/api/models/marketplace` 新增 `supplyCount`、`supplySources`，展示直连授权与账号来源、上游模型和公共路由绑定；配置与历史请求结果分开标注（#1396）。
- 模型页：`/api/models/marketplace` 支持 `q`/`capability`/`endpointType`/`sourceKind`/`sort` 服务端筛选与排序，`total` 与逐维析取 `facets` 覆盖全库；新增 `/api/models/marketplace/detail` 精确详情（#1396）。
- 模型页：深链 `?model=` 经 detail 端点解析，不在当前页也能打开，找不到时明确提示；品牌列改为纯展示（映射仅在前端图标体系），搜索框覆盖该意图（#1396）。
- 路由诊断：新增 `GET /api/routes/decision/key-context`，按下游 Key 评估准入链（策略封禁/启用/到期/预算/配额窗口/IP/速率窗口）与该 Key 权限下的路由解释；只读，不消耗配额与计数；密钥页新增“权限检查”入口（#1396）。
- 接入：平台预设新增 Anthropic on Vertex——GCP 服务账号 + 项目/区域推导，Messages 按 Vertex 合同适配（模型名入路径、版本注入请求体、客户端版本头不外发）（#1396）。
- AxonHub 导入：`anthropic_gcp` 由不支持翻正为可导入（GCP 凭据载荷 → 服务账号凭据 + Vertex 端点）（#1396）。
- 接入：平台预设新增 Google Vertex AI——区域端点（默认 us-central1）+ GCP 项目，原生 Gemini wire 含 embeddings；目录为策展预设清单并如实标注，不做上游发现（#1396）。
- AxonHub 导入：`gemini_vertex` 翻正为可导入；材料无效、缺项目、自定义端点分别明确拒绝（#1396）。
- 凭据：通道凭据新增 `gcp_service_account` 类型——粘贴 GCP 服务账号 JSON，运行时按 RFC 7523 签名交换访问令牌并按有效期缓存刷新；材料只校验不落日志、不回显（#1396）。
- 通道：模型目录重新发现对 GCP 服务账号凭据按需完成令牌交换（#1396）。
- 通道：模型目录支持重新发现——预览只读给出新增/已下线/保留差异与影响面，应用凭预览基址令牌，基址过期即拒绝（409）（#1396）。
- 通道：重新发现的模型记录发现来源，不自动扩授权；下线只禁用不删除，手工模型不受影响（#1396）。
- 代理日志：详情新增请求级尝试视图（`requestAttempts`）——同一 `requestId` 的逐次派发按序数列出（通道/站点/状态/错误/耗时），终态取序数最大行；序数空洞与缺失 `requestId` 的旧行如实标注记录不完整，不回填不脑补（#1396）。
- 路由诊断：路由详情可按具体模型和接口执行只读当前检查，显示直连授权、OAuth 路由池、阻断原因和未评估项；不选择候选或调用上游（#1396）。
- 首次引导：上游账号、OAuth 与独立连接共用配置清单；直接 Key 用户无需创建站点账号，概览单独展示独立上游数量（#1396）。
- API 密钥：限制编辑器展示已选数量，支持搜索、只看已选和定位；列表补充独立渠道、模型映射、来源阻断与周期限额，保留失效引用（#1430）。
- 代理日志：列表行补齐 `downstreamKeyId`/`downstreamKeyName` 投影（此前令牌列因列表查询未取密钥名而恒为空）；`downstream_api_keys` 连接改为无条件（#1396）。
- 代理日志：列表新增 `downstreamKeyId` 服务端过滤（total/summary 与列表同源）与 `/proxy-logs?downstreamKeyId=<id>` 深链，页面显示可一键清除的密钥过滤标记；密钥列表行操作新增日志入口（#1396）。
- 接入：连接对话框新增「验证接入」——浏览器持密钥真实调用 /v1/models 与一次最小对话（真实消耗、如实入账），失败显示状态与错误并直达该密钥日志；移除页脚跳转模型测试器的按钮（其用管理凭据测通道，从不验证该密钥）（#1396）。
- API 密钥：列表作用域列改为限制徽标行——八个维度（模型/路由/站点/凭据/IP/速率/预算/策略）各一枚含计数，悬浮显示明细，点击打开编辑并定位到对应表单区域；完全无限制的密钥明示「无限制」（#1430）。
- API 密钥：限制筛选支持按维度过滤；徽标、筛选与计数共用同一推导模块；不可读的访问策略按受限呈现（与请求路径的 fail-closed 行为对齐）（#1430）。
- OAuth：`/api/oauth/import` 和 `/api/oauth/route-units` 的创建、更新、删除返回 501 与 `oauth_operation_not_supported`，不再返回空成功；改用授权和托管路由入口。

- 上游管理：接入平台入口在账号与独立上游视图均可见；凭据、模型、路由计数可直达配置，路由映射展示公共模型与候选平台、凭据、优先级和冷却状态（#1396）。

- 许可证：本版本起整体采用 AGPLv3，接入 New API RelayKit 并补充项目致谢；已发布 MIT 版本的许可保持不变，第三方声明随源码保留。
- 编程平台：新增 OpenCode Go、Cline 预设，百炼 Chat 接入专用适配；导入保留平台协议与会话设置，OpenCode 内部模型分流不扩大接口授权（#1396）。
- 独立上游：同产品协议预设合并，选择平台并填写 Key 后经 `/api/imported-upstreams/connect` 自动初始化模型、授权和路由；自建平台另填地址，协议配置收入高级设置（#1396）。
- 平台转发：接入 Moonshot、LongCat、OpenRouter、Cerebras、NanoGPT 专用适配；默认优先原生协议，明确不支持的接口可在渠道授权范围内自动转换（#1396）。
- 来源替换：预览新增 `removalImpact`；涉及本地或其他来源的关联记录时，提交须带 `X-External-Replacement-Revision`，影响变化返回 409；详见 API 文档（#1396）。
- 独立上游：新增媒体、向量、音频与审核端点，导入保留格式权限；New API、Jina、MiniMax、ModelScope 等预设同步能力，配置按类别展开（#1396）。
- 视频任务：新增 `/v1/videos/{id}/content`、`/remix`；`proxy_video_tasks.direct_identity` 保存任务归属并复查授权，创建后映射保存失败返回 502（#1396）。
- 独立上游：新增 Ollama、Bedrock、Seedance、ZenMux 原生接入及预设；支持 Ollama 免密凭据，导入保留禁用状态，视频任务固定原接口格式（#1396）。
- 代理接口：新增 `/v1/systemone` 与 `/v1/alpha/search`，保留原生 JSON 并独立授权；流式与 multipart 请求返回 400（#1396）。

### 修复

- 路由派发：不再误丢弃首次交换令牌前（secret 为空）的 GCP 服务账号凭据候选，GCP 通道首个请求不再必然 503（#1396）。

- 流式代理：Chat、Responses、Messages 缺少结束事件时报告上游失败，并保留已收到的内容与用量（#1396）。
- 视频任务：新增 `accounting_state`，累计用量按任务原子记账，轮询与下载不重复计费；额度用尽后仍可读取本人已创建任务，旧任务不推测历史费用（#1396）。
- OAuth 凭据：过期时间按 Unix 毫秒显示，编辑器将本地日期时间转换为毫秒提交；已有凭据无需迁移。

## [v0.23.0] — 2026-10-09

> 完善代理日志的计时、用量与模型来源，加入 Octopus v5 渠道图导入，修复停用状态与原生协议续轮。

### 安全

- 运行时：升级 Go 标准库安全补丁；使用本版镜像或二进制即可，无需修改配置（#1414）。

### 修复

- 站点与账号停用：关联渠道立即显示继承不可用并退出选路，恢复后重新可用；不改变渠道自身启用配置或共享模型路由（#1416 → #1419）。
- 直连 Responses：保留原生 reasoning、工具结果与续轮字段，不再套用旧站点请求清洗；模型映射和显式参数覆盖仍生效（#1424）。
- 代理日志：列表和详情的 `isStream` 统一返回布尔值，SQLite 非流式记录不再显示多余的数字 0（#1420、#1423）。
- 代理日志：流式耗时颜色跟随首输出而非响应头；CSV 保留原有列序并追加计时、模型来源、重试和缓存用量，未知值保持空白。
- 日志 CSV：按后端分页读取筛选记录，修复超过 100 行静默漏导出；超过 10,000 行时明确提示截断。

### 变更

- 代理日志：区分总耗时、上游首字节与 SSE 首输出；`proxy_logs` 新增可空 `first_output_latency_ms`，API 返回 `firstOutputLatencyMs`，旧记录显示未知（#1415）。
- 代理日志：分别展示请求模型、选路模型与上游自报模型；`proxy_logs` 新增可空 `upstream_reported_model`，API 返回 `upstreamReportedModel`，不将其作为模型身份验证（#1422）。
- 代理日志：展示缓存读取/写入、未知用量与计费明细；无上游用量或费用时不再伪装成 0，详情显示下游密钥名称与 ID，不返回密钥值（#1407、#1415、#1420）。
- `POST /api/settings/backup/import`：支持 Octopus v5 渠道、凭据、模型、授权和分组事务导入，预览与提交须带稳定的 `X-External-Origin-Key`（#1376 → #1418）。
- Octopus 重导入：预览来源快照删除项，移除前须确认 `X-Octopus-Replace-Origin: true`；不删除其他来源或原生记录（#1418）。
- Octopus 导入：API keys、定价和非代理设置不启用，须确认 `X-Octopus-Import-Mode: channels-only`；不能表达的自定义策略仍拒绝导入（#1418）。
- 控制台：整理桌面与移动端信息层级、日志筛选及详情，演示模型更新为现代系列；演示用量与价格不是实时模型报价（#1388 → #1407、#1413）。

### 开发者可见

- 验收：恢复严格的完整管理生命周期矩阵与清理检查，纯逻辑前端测试不再加载浏览器模拟环境（#1421、#1417）。

### 文档

- API：补充日志计时和模型来源口径、Octopus 预览确认与导入边界；数据库新增列在启动时自动迁移，升级前按部署说明备份（#1415、#1418、#1422）。

## [v0.22.1] — 2026-10-08

> 修复站点分布图例溢出，优化 CI 并行。

### 修复

- 站点分布：站点较多时图例移出图表视口，改为卡片内可滚动的多列列表，不再被卡片裁剪（#1411）。

### 开发者可见

- CI：`web-dist` 独立构建并与前端检查并行，SQLite/PG/a11y 不再串行等待 frontend；发布助手支持在 HEAD 等于 `origin/master` 的任意干净 checkout/worktree 打 tag（#1410）。

## [v0.22.0] — 2026-10-07

> 统一管理概览的统计时间范围，兼容 New API scoped PAT，整理桌面管理与模型测试动线。

### 变更

- `GET /api/stats/overview`：新增 `period=24h|7d|30d|all`（默认 `7d`），返回同窗请求、模型与上游聚合；无效值返回 400（#1408）。
- 管理概览：请求、成功率、成本与模型排行共用统计范围；当前余额和通知仍是实时状态，不随历史范围变化（#1408）。
- New API 账号登录：使用所需权限范围的 scoped PAT；重绑时复用已验证的有效 PAT，权限不足须在上游更新或导入合适 PAT（#1399 → #1403）。
- 模型测试器：按供应商分组搜索模型；模板和采样选项收于高级设置，响应阅读暂停跟随用户向上滚动（#1408）。
- 桌面列表：少量行时表格随内容收拢；模型名称改用 14px 中等字重界面字体，详情和辅助信息保留独立层级（#1408）。

### 修复

- 站点与账号导航：站点状态筛选与账号钻取链接保持选中条件和数值 ID，避免筛选丢失或跳转错误（#1408）。

## [v0.21.3] — 2026-09-14

> 代理日志展示下游客户端身份。

### 变更

- 代理日志：新增「客户端」列，以胶囊展示检测到的下游客户端（Codex CLI / Claude Code / Gemini CLI / SDK family），详情抽屉会话区同步升级；未识别的客户端显示纯文本（#1374）。

## [v0.21.2] — 2026-09-14

> 带数据设计评审修复批次：attention 空白行、图表轴刻度、表格横滚提示、设置页保存按钮、OAuth 计数；代理日志模型列改品牌胶囊。

### 修复

- 仪表盘与顶栏「需要关注」：空标题事件不再渲染空白行，回退显示事件内容（#1369）。
- 收支 / 趋势图 Y 轴：刻度精度按轴最大值统一（$160 / $8.00 / $1.2K），长标签不再被裁切（#1369）。
- 设置-数据库：「保存配置」按钮不再被卡片边缘裁切（#1369）。
- 数据表：横向溢出时边缘渐隐提示可滚动；空态在可视区居中，641–1024px 不再隐形（#1369）。
- OAuth 连接：列表计数排除 session 导入账号，不再出现「共计 N」但表格为空（#1369）。
- 签到记录 / 代理日志筛选：新增 今天 / 近 24 小时 / 近 7 天 / 近 30 天 快捷范围（#1369）。

### 变更

- 代理日志「模型」列：渲染为品牌胶囊（品牌图标 + 型号名），未知模型保持纯文本（#1372）。

### 开发者可见

- 尺寸任意值收敛到 Tailwind 动态间距刻度（49 处）；设置区文本空态统一为 EmptyText 配方（#1368 → #1370）。

## [v0.21.1] — 2026-09-13

> 管理界面打磨批次：空态与零值呈现收敛、移动端顶栏瘦身、可观察性导航单套化、品牌 logo 随主题；截图证据管道注入演示数据。

### 修复

- 签到记录 / 代理日志日期范围筛选：移动端竖排堆叠，输入框不再被裁切（#1351 → #1363）。
- 空数据表：空态高度收拢，0 行时首页不再显示分页条，列表页空态补齐实体图标（#1355 → #1365）。
- 汇总指标卡：0 值不再按成功/失败语义着色（代理日志汇总、仪表盘今日快照）（#1352 → #1365）。
- 账号管理：「添加账号」禁用态补充原因提示（#1356 → #1365）。
- 移动端顶栏：操作图标由 7 个收敛为 5 个（语言 / 调色板 / 明暗移入抽屉），触控目标加大（#1357 → #1365）。

### 变更

- 可观察性：移除侧栏钻取导航，页内 tab 为唯一导航（#1353 → #1366）。
- 品牌 logo：改为内联 SVG，渐变跟随主题主色；静态 favicon 同步为默认靛蓝（#1354 → #1366）。

### 开发者可见

- gofmt 全仓统一并纳入 CI 门禁（#1350）；CI 冒烟链覆盖 chat / messages / responses 三协议对账（#1360 → #1362）；截图证据管道采集前注入确定性演示数据（#1364）。

## [v0.21.0] — 2026-09-13

> 站点表单自定义请求头示例；主题调色板与预设集重新设计；Web 源码树完成 feature 化重组；管理文档逐句核校。

### 变更

- 主题：调色板重新设计为靛蓝主色（浅色白字、深色墨字），预设改为 graphite（单色高对比）与 cobalt、lagoon、kelp、moss、ochre、ember、berry、plum 八个色板；已保存的旧预设名回退为默认（#1346）。
- 站点表单「自定义请求头」：新增只读示例插入入口，提供常见 CLI 客户端的 header JSON；字段已有内容时不覆盖（#1132）。
- 管理界面：下游密钥独立为自有 feature 目录；表格工具栏、行列渲染与列模块重写，行为不变（#1336、#1337、#1320–#1327）。
- PostgreSQL：升级时调和 legacy 序列，避免旧库 id 冲突（#1294）。

### 修复

- 站点公告：通知链接指向上游站点，不再指向 /api/notice（#1302）。
- 复合表单控件：补齐屏幕阅读器可访问名称（#1300）。
- 下游密钥页：错误文案与实际失败原因一致（#1335 → #1337）。

### 开发者可见

- Web 源码树按 feature 目录重组，跨 feature 引用一律经各 feature 的公开入口；设计文档与公开说明已逐句对树核校（#1330–#1348）。

### 已知遗留

- `admin_audit_logs` 与 `checkin_logs` 仍无保留期；本版不自动清理已有审计或签到历史。

## [v0.20.0] — 2026-09-09

> 自动路由生命周期、管理界面与 CLI 协议兼容。原生端点优先；未实现完整转换的协议组合不再裸转发。

### 安全

- 站点代理：HTTP(S) 环境代理同样拒绝 metadata/link-local 等禁止目标，保留直连地址校验（#1284）。
- `ACCOUNT_CREDENTIAL_SECRET`：示例改为替换提示；生产须自行生成密钥，已有加密凭据换密钥后的恢复步骤见部署说明（#1237）。

### 修复

- `/v1/messages`：文本及客户端工具可回退到 Chat，并转换 JSON/SSE 返回及工具续轮；不支持的扩展保留原生路径（#1288）。
- SSE：显式上游错误记为失败；工具终止原因与完整参数一致；Messages 代理错误使用原生错误事件，不追加成功终止标记（#1278、#1279、#1288）。
- NewAPI 模型发现：禁用 `/v1/models` 时可使用账号已有 PAT；无效 relay key 不被管理凭据掩盖，管理模型列表不冒充推理健康（#1232）。
- NewAPI 令牌：同步与删除覆盖全分页，掩码原值按最多 100 条分批获取；每次最多 1,000 条、10 页、8 MiB 令牌元数据。不完整或失败列表不驱动默认凭据切换，legacy 列表无法证明目标不存在时删除明确失败（#1289）。
- `/api/accounts/login`：上游轮换默认 relay key 后，重新登录同步可用凭据，不再保留失效默认项（#1266）。
- 管理接口：部分上游登录、余额、模型和令牌写入失败改为分类错误，不再伪装成空列表、零余额或成功；API-key-only 边界保持明确（#1227、#1244、#1246、#1247、#1248、#1251）。
- 签到：无签到能力的上游返回 skipped；成功事件正常进入通知流，重复签到不重复计算奖励（#1267、#1268、#1269）。
- 下游密钥：已删除的路由不再阻止编辑已有密钥策略（#1229）。

### 变更

- `autoCreateModelRoutes`：默认 false；开启后随模型同步创建缺失路由，保留手工绑定、禁用策略和密钥授权，模型退订移除自动通道（#1285）。
- `POST /api/routes/rebuild`：`wait:false` 返回 202 与 taskId；经 `GET /api/tasks/{taskId}` 查询，页面关闭不取消任务，服务器重启不续跑（#1285）。
- `PROXY_FIRST_BYTE_TIMEOUT_SEC`：流式请求的 0 使用 90 秒默认响应头预算；正数覆盖默认值，不再受隐藏 30 秒上限截断；响应开始后由流空闲超时控制（#1288）。
- 管理界面：整理导航层级、路由编辑与批量通道选择；内嵌 Noto Sans SC，中文字体不再依赖操作系统，超时和协议回退说明与行为一致（#1260、#1286、#1288）。

### 移除

- `CLAUDE_CLIENT_SECRET`：移除未消费的变量；Claude OAuth 覆盖仅需 `CLAUDE_CLIENT_ID`，使用 PKCE（#1257）。
- `CODEX_HEADER_DEFAULTS_USER_AGENT`、`CODEX_HEADER_DEFAULTS_BETA_FEATURES`：移除从未生效的配置项（#1257）。
- `PROXY_STICKY_SESSION_ENABLED`、`PROXY_SESSION_CHANNEL_LEASE_TTL_MS`、`PROXY_SESSION_CHANNEL_LEASE_KEEPALIVE_MS`：移除未接线的开关与租约配置；现役 TTL/并发限制不变（#1257）。

### 已知遗留

- Messages 隐藏 reasoning 回放使用进程内缓存与自有工具 ID，经当前授权策略绑定原通道；上限 256 组 / 8 MiB / 单组 512 KiB / 30 分钟。过期、淘汰、重启或换实例会明确拒绝续轮，不承诺集群粘性。转换范围见客户端接入说明。
- `admin_audit_logs` 与 `checkin_logs` 仍无保留期；本版不自动清理已有审计或签到历史。

## [v0.19.0] — 2026-09-04

> 核心链（站点 → 账号 → 长期凭据 → 模型 → 路由 → 可用通道 → 下游密钥 → `/v1/models` → `/v1/chat/completions`）做成可重复、可解释、可恢复的契约（#1215）。无新增产品面。

### 修复

- balance 刷新失败返回分类原因，如 `balance refresh failed: upstream rejected the credential (HTTP 401)`；上游 URL、token 与原文不进 body（原文进 WARN）；余额读库失败不再回 404（#1210 → #1211）。
- PostgreSQL 备份导入后重置 id 序列，恢复后的首次写入不再撞 `sites_pkey` 唯一约束；SQLite 不受影响（#1217 → #1218）。
- `model_probe_results` 有了保留期：7 天窗口、每小时清理，豁免每个 `(account_id, model_name)` 的最新一行（路由重建读它）。无新配置项（#1221 → #1222）。
- 账号详情抽屉逐条报出每个通道实际使用的凭据来源，不再合并成一个笼统状态；下游密钥的空 model policy 显示为 deny-all（#1219 → #1220）。

### 变更

- `scripts/e2e/verify-token-import.sh` 可重跑：账号已存在时用本轮同一枚已验证凭据走 `PUT /api/accounts/{id}` 收敛，不二次签发（#1209 → #1212）。
- 同脚本对 site / account / key / route 逐个打印 `created` / `reused` / `refreshed`（#1212）。

### 开发者可见

- 核心链 CI 门由 Fresh 一态扩为四态：Restart（同一 data dir 重启）、Aged（老化存量凭据）、Restore（备份导入全新 data dir），三态都要求真实 completion 成功（#1213、#1216、#1212）。
- 前端验收补上尾段：UI 签发密钥后由独立 HTTP 客户端（无页面、无 admin token）真调 `/v1/chat/completions`，并按 `EXPECT_SERVER_COMMIT` 对 `/api/about` 做身份 preflight（#1220）。
- 架构边界门扫不到文件时判失败，不再判通过（#1214）。

### 已知遗留

- `admin_audit_logs` 与 `checkin_logs` 无保留期，随运行无界增长；清审计历史是需要运营点头的产品决定，本版未做。

## [v0.18.0] — 2026-09-03

> 减法版本：删掉从未发布或从未接线的面，同时根修 New API 主链。**升级后重新登录一次账号；令牌由账号同步，不需要手工绑定。**

### 修复

- New API 登录凭据持久化：约 15 分钟的登录 JWT 提升为长期 PAT，**发不出持久凭据就拒绝绑定**，并撤销临时上游会话（#1179 → #1187）。
- 掩码显示值不再当 relay key 落库，改经 `POST /api/token/batch/keys` hydrate，hydrate 不出即报错（UI 状态 `masked_pending`）；登录后立即同步模型，不等后台调度（#1179 → #1187）。
- `503 No available channels` 带主候选拒绝原因（无启用路由匹配该模型／通道令牌未绑定或停用／全部冷却或下游密钥策略排除站点），同时进 503 body（#1179 → #1186）。
- `POST /api/routes/rebuild` 脱离请求 context、改 30 分钟独立预算，客户端挂断不再连带取消重建（#1174 → #1185）。
- `POST /api/settings/maintenance/clear-cache` 不再删掉路由重建所需的输入；清业务行是 `factory-reset` 的职责（#1185）。
- 账号编辑的 `credentialMode` 进更新 payload 且在碰任何凭据字段之前解析：切 session 不再把 session 凭据抄进 `api_token`，撑不起的模式回 400（#1176 → #1184）。
- AnyRouter 校验失败改报所需凭据形状：必须 session 模式，字段接受 `session=<value>` 或完整 `Cookie:` 头（原文案只有 `token verification failed`）（#1133 → #1195）。
- 删表后旧备份仍可导入：真导出文件里属于本 build 已删表的未知 key 跳过，import 与 preview 响应报 `ignoredTables`；策略排除表与手写 JSON 的未知 key 仍 400（#1201）。
- 「同步站点令牌」幂等：按精确 key 值匹配已有行并 UPDATE（保留 `value_status`），上游只给掩码 relay key 时不再每次 INSERT 一份副本（#1193 → #1196）。

### 移除

- 未发布的 Electron 桌面外壳，连同公开、未认证、只为托盘而设的 `GET /api/desktop/health`（#1197）。
- proxy debug-trace 子系统：`proxy_debug_traces` / `proxy_debug_attempts` 两表、其读路由、`PROXY_DEBUG_*` 开关族与设置 UI（#1199、#1201）。
- 同批移除 `proxy_files`、`admin_snapshots` 两表及其调度器与 `PROXY_FILE_RETENTION_*`（#1201）。
- update-center 只留只读状态卡：移除 `POST /api/update-center/check`、`PUT /config`、`POST /deploy`、`POST /rollback`、`GET /tasks/{id}/stream`（#1201）。
- 同批移除 `METAPI_ENABLE_UPDATE_CENTER`（#1201）。
- model-tester 的流式与任务臂：`/api/test/proxy`、`/api/test/chat/stream` 及各自 jobs 端点；同步探针 `POST /api/test/chat` 保留（#1201）。
- 无实现者与无调用者的代码：只被测试 mock 养活的路由刷新接口家族、`RESPONSES_COMPACT_FALLBACK_TO_RESPONSES_ENABLED`、死 pricing override 链与一批零引用 helper（#1187、#1190、#1198、#1201、#1204）。
- 16 份维护者过程史移出公开仓；角色由 GitHub issues 与 releases、本文件、`docs/architecture.md` 承接（#1191、#1194）。

### 开发者可见

- 账号 handler 按关注点拆为同包文件族（#1192）；同形测试折成表驱动（#1188、#1189、#1200、#1202、#1203、#1206），用例集合机械比对、差集为空、子测试名保留。
- 前端依赖安装对瞬时故障有界重试：损坏 tarball 报 `Integrity check failed`、重跑即好，却能挂掉必选检查（#1181）。
- `.gitignore` 补 `.env.*`（保留 `!.env.example`）、`*.log`、`/dist-bin/`（#1194）。

### 已知遗留

- 设置键 `payload_rules` 与 `openai_service_tier_rules` 无运行时消费者：**配了不生效**（设置页可写、重启后水合，但没有代码读它做决策）。
- 本版移除的四张表不发 DROP TABLE：老库保留 `proxy_debug_traces` / `proxy_debug_attempts` / `proxy_files` / `admin_snapshots` 孤儿表，无读无写，运营可自行 drop（#1201）。
- 本版之前绑定的账号可能留一条 `masked_pending` 旧令牌行：一次性、不可路由，运营可删。

## [v0.17.1] — 2026-09-03

### 修复

- `/api/settings/backup/export?type=all` 补回五张状态表：`product_announcements`、`announcement_dismissals`、`balance_history`、`model_name_redirects`、`model_verify_history`（#1172）。
- 备份导出 `metadata` 新增 `excluded_tables`（表名 → 理由）；payload 形状、两条导入路径、WebDAV 往返与 TS v2.1 兼容层不变（#1172）。
- 备份导入点名要一张被排除的表：**现在回 400**（此前静默忽略）；旧备份缺表＝跳过。被排除的表逐张列在 `metadata.excluded_tables`，其中 `admin_sessions` 意味着**恢复后需重新登录**（#1172）。
- 设置表里读不出来的行不再清空已配置的值：`payload_rules` / `openai_service_tier_rules` / `checkin_schedule_mode` / `notify_task_toggles` 改为保留旧值。**启动日志可能新增 WARN 行**（#1173）。
- 启动时那条固定出现的假 WARN 消失：SPA fallback 挂着一个内嵌 dist 里不存在的目录挂载点（#1178）。

### 开发者可见

- CI 必选分片 `test-sqlite-shard` 曾跑 0 个测试仍全绿：分片算术错误落在 `set -e` 管不到的条件里，约三十个 tag 的 SQLite 测试与 `-race` 实际未执行；现断言本片应得的包数，选少了和选不到一样红（#1175）。

### 文档

- `docs/api/settings.md` 更正一条不存在的退路：曾写「需要就先导出备份」以保留审计与探测历史，而备份从来不含这两张表（#1172）。

### 已知遗留

- `notify_task_toggles` 的 admin 写路径应当对错误形状返 400（本版只让它不再毁掉 runtime）。
- `POST /api/accounts/verify-token` 失败时只回 400、服务端零日志。

## [v0.17.0] — 2026-09-03

### 安全

- 配置 `TRUSTED_PROXY_CIDRS` 时，转发链客户端 IP 改为从右往左解析 `X-Forwarded-For`（最左段由调用方自填）。修掉三个后果：admin IP 白名单可被一个伪造头绕过、每 IP 限流可无限换桶、审计日志记攻击者自选 IP（#1161）。
- `PUT /api/accounts/{id}` 与 `POST /api/accounts/{id}/rebind-session` 不再回显 `accessToken`、`apiToken` 与自动重登密码密文：此前一次空操作更新就能读出整库凭据（#1163）。
- 凭据发放端点（`POST /api/accounts/login`、`POST /api/accounts/verify-token`）仍回显明文；取回已存密钥仍是显式动作（`GET /api/account-tokens/{id}/value`）。规则见 `docs/api/accounts.md`（#1163）。

### 修复

- `POST /api/settings/maintenance/factory-reset` 的清空表集改为从 schema 注册表派生，仅排除 `schema_migrations`；旧手抄清单少 9 张表且含 `admin_sessions`，**重置后必须重新登录**（#1165）。
- `cmd/migrate` 的方言迁移（SQLite ↔ PostgreSQL）拷贝集与建表序改为从 schema 注册表派生：此前只拷 37 张表里的 20 张，而命令正常退出、checksum 全匹配（#1165）。
- 流式请求的中断、截断与空内容不再记成功：上游中途断连、被 `PROXY_MAX_STREAM_RESPONSE_BYTES` 截断、或返回命中 `PROXY_ERROR_KEYWORDS` 的错误体时，渠道健康度、`proxy_logs` 与终端指标此前全按成功记账（#1159）。
- `checkin_interval_hours` 的越界库值不再被静默丢弃：此前库存 30、进程用 `CHECKIN_INTERVAL_HOURS` 的值、`GET /api/settings/runtime` 回显第三个值（#1166）。
- `GET /api/channels` 的快照缓存改为有界多键（单槽位下 `page=1` 与 `page=2` 互相逐出、几乎从不命中）；TTL、`?refresh=true` 与 `x-channels-snapshot-cache` 语义未变（#1167）。

### 变更

- 站点 `custom_headers` 里的 `Accept-Encoding` 不再可配，装配侧过滤该头，`gzip` / `deflate` 先解码再判定与计费。配了它的部署此前用量提取找不到 token，真实调用计零费（#1168）。
- 解不了的编码不猜：`br`、`zstd`、多层编码栈或解码失败时原样转发（客户端仍能解），用量记为显式 `unknown`，`PROXY_ERROR_KEYWORDS` 与 `PROXY_EMPTY_CONTENT_FAIL` 不在未读过的字节上开火，并打一条稳定文案 WARN（#1168）。
- 两次上游调用之间的等待可被 context 取消：签到重试退避、同站点节奏等待与三个 OAuth onboard 轮询此前不看 context，关机后 worker 仍睡完并发出下一次上游调用。`POST /api/checkin/trigger` 是刻意例外（#1169）。
- Redis 共享计数器的补偿回滚先 `EVALSHA`，仅在服务器答 `NOSCRIPT` 时回退一次 `EVAL`；ACL 禁 scripting 的 Redis 降级为 `INCRBY`（#1170）。

### 移除

- `HOME_PAGE_CONTENT`：Go 实现里从来没有读取点，配了不报错也不做任何事；文档条目一并移除。`SYSTEM_NAME` / `LOGO` / `FOOTER` / `ABOUT` 不受影响（#1166）。

### 开发者可见

- 文档成为可对账的参考：环境变量清单 ↔ 代码读取点、路由清单 ↔ router 注册逐条对账，漂移即 CI 红（#1160）。
- PostgreSQL 门禁可在复用同一个库时重复运行，须 `-count=1 -tags=integration -p 1`（#1164）。
- `scripts/e2e/smoke.sh` 遇 `POST /api/sites` 409 时按后端真实去重键 `(platform, url)` 找回站点（#1162）。

## [v0.16.23] — 2026-09-03

### Added

- `USAGE_PROJECTION_INTERVAL_MS`（默认 5s，钳制 1000–3600000 ms）：用量聚合的投影节奏（`proxy_logs` → 站点/模型汇总）可调（#1151）。
- 启动日志新增一行 `settings: log retention regime`，给出 `regime`（`log_cleanup` / `legacy_fallback`）、`configured`、`source`（`db_settings` / `env_toggle` / `none`）与保留天数（#1156）。

### Fixed

- 老 PostgreSQL 库启动即失败已修：`sites.use_system_proxy`、`sites.post_refresh_probe_enabled`、`model_availability.is_manual` 三列写了数字默认值，增量迁移报 42804。**只影响升上来的库，全新库不复现**（#1153）。
- 管理界面保存的运行时设置重启后生效：33 个键里 27 个此前没有水合分支，本版补齐；6 个进带理由的白名单（`db_type` / `db_url` / `db_ssl` 在水合前就被消费，三个 `*_schedule_v2` 由迁移服务与排班端点自己读）（#1156）。
- `admin_ip_allowlist` 重启后**控制面板的 IP 限制静默消失**已修；同批三个凭据键 `auth_token` / `proxy_token` / `account_credential_secret` 写侧 JSON 编码、读侧只去空格，轮换过的令牌重启后必然比较失配（#1156）。
- `LOG_CLEANUP_CRON` / `LOG_CLEANUP_RETENTION_DAYS` 生效：水合侧读的键名与写侧写的不一致，此前配了不起作用（#1156）。
- 日志表的清理体制（新调度器还是 legacy `PROXY_LOG_RETENTION_DAYS` pruner）不再被 settings 表里任意一行静默开启、顶掉显式配置（#1156）。
- `system_name` / `logo` / `footer` / `about` / `server_address` 接受空值，清空的品牌信息重启后不再复活；`admin_ip_allowlist` 与 `proxy_error_keywords` **写库失败改回 500**（此前 200）（#1156）。
- 并发批：Redis 补偿回滚改单脚本原子完成，窗口期内别人预占的计数不再被一起删掉；已断开的请求不再耗完准入计数器超时、也不再占着该密钥的串行锁；请求路径不再争一把全局库互斥锁（#1154、#1152、#1151）。
- 界面批：导入站点后账号列表不刷新、行内开关不即时翻转（同一动作在 `/sites` 与 `/accounts` 有两套答案）；三个 i18n 键在两个语言包里都不存在，界面渲染出裸键（#1155）。

## [v0.16.22] — 2026-09-02

### Added

- 下游密钥配额字段 `maxRequests` / `maxCost` / `expiresAt` 是累计总量而非每分钟窗口（每分钟限速是另一组 `max_rpm` / `max_tpm`）；金额单位 USD、仅成功请求计费；留空或 0 ＝不限制（#1148）。
- 配额超限回 429 `insufficient_quota`、过期回 403 `key_expired`（#1148）。
- 界面批：仪表盘四步旅程清单（站点 → 账号 → 路由 → 密钥，CTA 只挂在第一个缺口、四步建成后自我退役）；已有路由但下游密钥数为 0 时就地提示如何签发第一把密钥并用它调 `/v1`，签发后永久消失（#1148）。

### Changed

- `/v1` 上行透传 `anthropic-version`、`anthropic-beta`、`openai-beta`、`user-agent`、`x-stainless-*`：此前 Claude Code 的缓存到不了上游（#1145）。
- `/v1` 下行改内容语义白名单：厂商指纹头与上游 `Set-Cookie` 不再泄漏，也不再覆盖 metapi 自己的 `X-Request-Id`（#1145）。
- `/v1` 写超时不再掐断慢响应：61~90s 之间返回的非流式响应此前被 60s 服务器写超时掐断（表现为「拿到结果却连接被重置」），现由专用中间件持有代理写期限（#1145）。
- Redis 共享限流不再全局串行：配置 `REDIS_URL` 后此前是全局一把锁 + 每命令一次 TCP 握手。**语义零漂移**——出错仍 fail-open 回落本地窗口，错误码、`Retry-After` 与全部 env 名不变（#1147）。
- `PROXY_VIDEO_TASK_RETENTION_DAYS` 默认 0 → 7：`0` 等于保留期调度器整条禁用、`proxy_video_tasks` 无界增长；`<=0` 仍是运维显式关闭，只是不再是默认（#1146）。

### Fixed

- 下游密钥的过期时间生效：表单出站是裸 `datetime-local` 串（形如 `2030-01-02T03:04`），两处解析器都不认，而不可解析的过期时间会**跳过整个过期检查**——一把 2020 年就该过期的密钥仍能以 200 调 `/v1/models`（#1148）。
- 内部正确性批：数据面补 dial 级 SSRF 纵深（DNS rebinding，校验通过后重新解析仍可落到不同地址）；视频任务的进程内重写缓存改按保留期做 TTL（此前是无驱逐的包级 map）（#1145、#1146）。

### Docs

- `docs/api/proxy.md` 新增「Header policy」与「Timeouts」两节；`docs/api/conventions.md` 新增站点上游 SSRF 加固一节。

## [v0.16.21] — 2026-09-02

### Security

- 站点批量导入（`POST /api/sites/import`）、原生备份导入、TS v2.1 备份导入三条路径绕过内网地址闸：构造备份即可植入指向云 metadata 的站点，配合下游密钥一次 `/v1` 请求回流 IAM 内容。现三路径统一走同一个净化器（#1139）。

### Added

- 接管库时间戳归一化：启动迁移把 TS 时代写在 TEXT `*_at` / `*_until` 列里的 `'YYYY-MM-DD HH:MM:SS'` 重写为 RFC3339 UTC——混排时字典序比较失真，`ORDER BY created_at` 错排、范围过滤边界失真、checkin 清扫把全部行当成同一时刻（#1142）。

### Changed

- `/v1` 鉴权与限流错误对齐 OpenAI 信封：裸 `{"error":"..."}` 统一为 `{"error":{message,type,code,request_id}}`（#1140）。
- 同批状态码变更：invalid key `403` → `401 authentication_error/invalid_api_key`，配额耗尽 `403` → `429 insufficient_quota`（#1140）。
- `PROXY_MAX_STREAM_RESPONSE_BYTES` 默认 1MB → 64MB：推理模型长输出常态超 1MB，此前被中途截断且错误事件多被 SDK 静默吞掉（表现为「回答戛然而止」）。同批 SSE 响应补 `X-Accel-Buffering: no`，nginx 系反代不再缓冲首 token（#1141）。
- 死码清扫：零引用生产码删除（`/api/oauth/import` 保持文档化 UI-parity 桩）；web 侧一次性脚本目录整体删除，手写 clipboard 收敛为共享实现（#1137、#1138）。

### Fixed

- `GET /v1/pricing` 此前一直 404（真实可达的是 `/v1/v1/pricing`）；`catalog_sources` 写入在 PostgreSQL 必失败；审计日志路径搜索在 PostgreSQL 大小写敏感（#1141）。

### Docs

- `docs/api/proxy.md` 新增「Error shape (/v1 surface)」（OpenAI 信封 + 完整 status/type/code 对照表）；admin 面（`/api/*`）平铺契约不变（#1140）。

## [v0.16.20] — 2026-09-01

### Security

- SPA CSP 去掉 `style-src 'unsafe-inline'`：收紧为 `'self'` + 每响应随机 nonce + 一处 toast CSS 哈希，其余 directive 不变。
- 凭证导出遮罩改真占位符 `••••••••` + `aria-hidden`：此前用 CSS blur 伪掩码，明文仍留在 DOM 与无障碍树里、读屏可读出（#1080）。

### Added

- 运行事件结构化（checkin 事件族先行）：事件写路径在历史英文 title/message 之外新增 `title_key` + `params` JSON，notify / CSV / 历史行等非 UI 消费者字节级不变。
- 界面批：单行删除改 6 秒「撤销」窗口（真实删除延后到窗口关闭）；下游密钥凭证树形选择器（站点 → 账号 → 密钥三级勾选）；Ctrl/⌘+K 可直接执行动作（#1097、#1026、#1072、#1073、#1080、#1087）。
- 同批无障碍：恢复出厂设置改 type-to-confirm（输入 `RESET` + 倒计时）；主图补 sr-only 数据表。

### Changed

- 账号、模型市场、渠道列表改服务端分页；`GET /api/channels` 新增 `status` 过滤与 `GET /api/channels/error-summary`（#1075、#1077、#1122，issue #1108）。
- `GET /api/accounts` 新增 `q` / `status` / `site` 过滤（此前站点不在当前页就永远筛不出来），`total` 是筛选后计数（#1122）。
- 400 错误体统一携带机器可读 `errorCode`，码表见 `docs/api/conventions.md`（#1065）。
- 畸形凭证引用改显式 400：`allowed/excludedCredentialRefs` 里的非对象、未知或缺失 `kind`、非正 `siteId` / `accountId`、`account_token` 缺 `tokenId` 不再被静默丢弃（对允许列表而言等于静默放宽策略）（#1026）。

### Fixed

- 下游密钥的凭证排除项生效：其 JSON 标签是 snake_case 而管理端持久化形状是 camelCase，代理路径解析不出运营刚配好的排除项（#1026）。
- 运行时设置不再并发撕裂读：运行时写字段与热路径无锁读并存，并发下可能读到半更新状态（如代理 token 校验瞬时 401 抖动），现改为不可变快照交换（#1079）。
- 错误 toast 去重与状态感知本地化（502–504 不再泄漏 axios 英文原文）、列表加载失败改整块替换 + 内置重试（#1082、#1084、#1086、#1088、#1091、#1095、#1099、#1101、#1102、#1104、#1123、#1124）。
- 同批界面：浅色主题对比度达 WCAG AA；站点表单改右侧抽屉，筛选与页码写入 URL。

### Docs

- `docs/api.md` 按域拆分为 `docs/api/*.md`：原文件保留为索引并以 stub 承接原标题，旧深链继续解析。

## [v0.16.19] — 2026-08-29

### Security

- 主 token 不再明文存于浏览器 localStorage：登录改为 `POST /api/auth/login` 换取服务端会话（`admin_sessions` 表），凭证经 HttpOnly + SameSite=Strict 的 `metapi_session` cookie 携带（#1034、#1057）。
- 会话在库里只存 SHA-256 哈希，滑动续期（#1034、#1057）。
- 实时运维 WS 不再接受 `?token=<主 token>`：改由 `POST /api/auth/ws-ticket` 签发 60s 单次 ticket，主 token 从此不进 URL（#1034、#1057）。
- per-IP 限速中间件移至认证之前，401/403 不再绕过桶约束；`/api/auth/*` 另加严格桶（#1034、#1057）。
- 备份导出（下载与 WebDAV）、下游密钥导出、主 token 轮换要求 `X-Admin-Confirm-Token` 头，否则 403 `reauthRequired`。**这些操作从此要多带一个头，自动化脚本需跟着改**（#1034、#1057）。

### Added

- `ADMIN_SESSION_TTL_MINUTES`（默认 720）、`ADMIN_SESSION_COOKIE_SECURE`（默认 auto）、`AUTH_RATE_LIMIT_RPS` / `AUTH_RATE_LIMIT_BURST`（默认 10/20）（#1034、#1057）。
- `cmd/migrate` 携带 `admin_sessions`，会话跨 SQLite ↔ PostgreSQL 切换存活（#1034、#1057）。
- 上游账号健康监测全局开关：运行时设置 `checkinEnabled` / `balanceRefreshEnabled`（热生效、持久化）与环境变量 `CHECKIN_ENABLED` / `BALANCE_REFRESH_ENABLED`（#1027、#1056）。
- 账号 `proxyUrl` 接受 `socks5://` 与 `socks5h://`（#1009、#1059）。

### Fixed

- 清空账号代理字段保存即清除：此前前端清空后载荷省略该字段、后端合并又把旧值留下（#1009、#1059）。
- 内部正确性批：job panic 统一 recover、in-flight 标志锁外读竞态修复、`channel_recovery` / `backup_webdav` / `model_probe` 吞没的 DB 错误显性化（#1061、#1052、#1060）。
- 同批 PostgreSQL 方言陷阱清扫：BOOLEAN 整数字面量绑定、管理搜索 LIKE 大小写。

### Changed

- 高频管理读路径加索引（300k 行实测最贵一条 17.9ms → 0.5ms）；出站调用点统一超时与连接池；focus-ring 统一 token，流量与成本图补 sr-only 摘要表（#1054、#1058、#1053、#1055）。
- `rsbuild.config.ts` 成为唯一前端构建配置，`vite.config.ts` 删除（#1053）。

## [v0.16.18] — 2026-08-29

### Added

- `PROXY_STREAM_IDLE_TIMEOUT_SEC`（默认 300）：每转发一个 chunk 重置计时窗，窗口内无新 chunk 即中断卡死的流并按上游超时故障记录（渠道健康、失败日志、终态一致）。只约束 chunk 间隔、不约束流总时长；`0`、负数、非法值回退默认（#1046）。
- `proxyRetryStatusRanges` / `proxyDisableStatusRanges`：运行时设置（设置页可编辑，`PUT /api/settings/runtime` 同契约）——retry 决定哪些上游状态码计为可重试的渠道故障，disable 决定哪些状态码在冷却升级之外直接禁用故障渠道（#1049）。
- `PUT /api/channels/batch` 部分更新：只写字段出现的、载荷校验（空批 / 超 1000 / 重复 id / 无可更新字段）、逐项真值返回；模型测试台出现失败行时提供「禁用失败渠道」动作（#1047）。
- 界面批：渠道页失败横幅 +「只看失败」经可分享的 `?status=` 进入仅失败视图；密钥表单新增「上游站点限制」多选（留空 = 不限制，完整往返既有 `allowedSiteIds`）；CmdK 面板命中直接深链到实体本身；zh-CN 语言下站点表崩溃修复（#1048、#1026、#1039、#1036）。

### Fixed

- `POST /api/routes/rebuild` 消费 `refreshModels`（默认 true：先批量刷新全部活跃账号的上游模型、单账号失败不中断整批，再重建通道）；完成提示读取真实统计并区分三态——成功、无路由可重建、通道无变化（#1024）。

### Security

- CSP 收紧：内联 bootstrap 脚本外部化，移除 `unsafe-inline`（#1041）。同批前端安全、构建、可访问性、卫生与 UX 小修，无对外行为契约变化（#1037、#1040、#1042、#1043、#1044、#1045）。

## [v0.16.17] — 2026-08-28

### Added

- 渠道与账号表格新增探测历史健康条，配只读端点 `GET /api/channels/probe-history` 与 `GET /api/accounts/probe-history`（`limit` 1–50，默认 20）；竖条按时间着色，tooltip 汇总窗口成功率与平均延迟，键盘可达（#1020）。
- `route_channels` 与 `oauth_route_unit_members` 新增可空列 `cooldown_reason_code` / `cooldown_reason` / `cooldown_reason_at`（additive step `sc2_025`，双方言）（#1019）。
- 渠道页冷却/熔断徽章可点开根因弹窗，旧数据如实显示「原因未记录」（#1019）。

### 开发者可见

- 协议转换层补快照回归套件，零生产代码改动（#1018）。

## [v0.16.16] — 2026-08-28

### Added

- `MODEL_SYNC_CRON`（默认 `0 4 * * *`，每日 04:00）：定期批量刷新全部活跃账号的上游模型列表；设置页 `modelSyncCron` 支持运行时热更新；单账号失败不中断整批。手工单账号刷新端点行为与响应载荷不变（#1005）。
- `PROXY_*_TIMEOUT_SEC`（connect 2 / TLS handshake 10 / response header 30 / idle conn 90 / request 30 秒）：非法值回退默认，未配置时零行为变化；完整变量名见 `docs/configuration.md`（#1009）。

## [v0.16.15] — 2026-08-27

### Fixed

- 账号表单验证真值：inline token verification 与账号创建改用表单中尚未保存的 `platformUserId` / `proxyUrl`；显式表单代理覆盖站点、Resin 与系统代理，创建后持久化 `extraConfig.proxyUrl`，非法值 fail-closed（#1007）。
- Accounts 分页：URL 控制的页码选择不再被表格库自动重置，第 2 页稳定渲染第 11–20 行（#1008）。

## [v0.16.14] — 2026-08-27

### Changed

- 账号创建/登录后的 toast 如实报告后端 `tokenSyncStatus` / `tokenCount` / `tokenSyncMessage` 四态：synced 显示真实持久化计数、empty 提示暂无上游令牌、failed 降级为部分初始化警告、skipped 与旧响应保持原引导文案（#1002 后续）。
- 同步 failed 不回滚：账号保留、可在令牌面板重试同步，`/token-routes` CTA 在所有状态保留（#1002 后续）。

## [v0.16.13] — 2026-08-25

### Added

- Session 账号 token 自动同步：账号创建/登录后自动同步上游 token，响应报告真实持久化的 `tokenCount` 与 `tokenSyncStatus` / `tokenSyncMessage`；同步失败仅发出部分初始化警告并保留已验证账号，绝不回滚；API-key 连接显式跳过（#1002）。
- 账号详情新增 Models 面板：手工上游刷新、手工添加与显式移除模型、来源/可用性状态诚实呈现；路由重建与缓存失效每次刷新动作恰好发生一次；上游失败诚实报告且无副作用（#998）。

## [v0.16.12] — 2026-08-25

- 下游密钥模型授权语义：精确模型名、glob（`*`）、`re:` 正则；**留空＝拒绝所有**，`*` 是显式全允许（#999）。
- 公告外链只接受基于受信站点 URL 解析出的 http(s) 地址，不安全来源回退站点首页且不渲染为外链（#1000）。

## [v0.16.11] — 2026-08-25

- 无运维可见变更：均为前端与测试层修复（OAuth start 流、model-tester 行级重跑、视觉回归基线）。

## [v0.16.10] — 2026-08-25

- 安全：站点代理的全部传输（普通 / 池化 / uTLS）在拨号前拒绝云元数据与链路本地目标；站点 URL 校验收紧（拒绝 opaque、内嵌凭据与非法端口）。RFC1918 与 localhost 保留给实验环境。
- 新增 `/site-announcements` SPA 与站点公告 admin API（统一 camelCase、`siteId` 严格校验、未知站点 404）（#986）。

## [v0.16.9] — 2026-08-24

- 模型目录改双源合并（llm-metadata + models.dev），支持自动与手动同步；`newapi` ratio 倍率用于转发成本估算（#971、#972）。
- 设置中心拆为五组，旧 URL 自动重定向（#971）。

## [v0.16.8] — 2026-08-23

- 安全：恶意备份文件可被用来外传凭据，**旧版本应升级**（#941）。
- 后端用户可见消息统一为英文（#938）；停机等待在途调度任务，上限 5 秒（#946）。

## [v0.16.7] — 2026-08-22

- 安全：代理转发路径穿越（#922）、导出文件公式注入（#925）、公共路由危险路径段与私网网段拦截补齐（#917），**旧版本应升级**。
- 迁移前校验备份文件完整性，被篡改的备份会被拒绝（#919）。
- 新增 `install.sh` 安装脚本；Docker 默认改用命名卷持久化数据（#921）。

## [v0.16.6] — 2026-08-21

- 账号令牌接口字段统一 camelCase、布尔字段类型修正，**调用方需跟着改**（#911）。
- 站点 / 账号 / 路由更新不再静默丢弃会话启用与协议限制字段；未传分页参数的频道列表返回全量，不再截断为 50 条（#911）。

## [v0.16.5] — 2026-08-21

- 新增版本信息接口，关于页展示真实版本与构建信息（#904）。

## [v0.16.4] — 2026-08-21

- 未刷新的账号金额显示为占位符，不再伪造「余额归零」（#889）。
- WebDAV 导入与 usage-log 清空前增加确认对话框；路由表单脏值关闭走路由守卫（#889）。
- 登录页补 token 指引，token 轮换后自动登出；会话过期保留返回路径、无效 token 主动登出（#889）。

## [v0.16.3] — 2026-08-21

- 关于页版本号改为构建期注入，不再与实际版本脱节（#891）。
- 新建站点后账号页缓存同步失效，「添加账号」不再被陈旧快照禁用最长 30 秒（#895）。

## [v0.16.2] — 2026-08-20

- Docker 镜像以非 root（uid 1001）运行：**bind mount 数据目录若由 root 写入会触发只读数据库错误**。启动前探测数据目录与库文件可写性并给出 `chown` / `chmod` 提示；命名卷零配置（#875）。
- 从 TS 旧后端迁移的库启动时自动补齐缺失列，老库无需手动操作（#878）。
- `metapi-migrate --verify` 校验和语义修正：列序与行序无关、settings 过滤运行时键、跨方言布尔归一（#875）。

## [v0.16.1] — 2026-08-19

- 无运维可见变更：OAuth start 流断链修复与一批前端错误态、深链、无障碍修复（#862）。

## [v0.16.0] — 2026-08-18

- 代理日志的客户端 / 来源 / 目标过滤改为服务端执行（#832）。
- 下游密钥支持编辑（密钥值不可修改），保存时仅更新变更字段（#835）。

## [v0.15.3] — 2026-08-17

- 无运维可见变更：弹窗滚动与溢出、站点表单校验反馈修复（#822）。

## [v0.15.2] — 2026-08-17

- 无运维可见变更：弹窗长内容溢出修复（#815）。

## [v0.15.1] — 2026-08-17

- PostgreSQL 下 `/api/models/token-candidates` 因布尔列比较写法不兼容返回 500，已修（#805）。
- 接口内部出错时服务端记录错误并附请求 ID（#805）。
- 品牌文案统一为「Metapi」，接口行为不变；Nginx 反代模板补 WebSocket 升级头，避免 WSS 握手在代理层被中断（#805）。

## [v0.15.0] — 2026-08-17

- 站点表单支持按站点覆盖粘性代理与 TLS 指纹（继承全局或强制开启、关闭）（#807、#809）。
- 通知设置重启后不再静默回退（#807）。

## [v0.14.0] — 2026-08-17

- 账号表单新增密码凭证登录模式（#770、#772、#774、#775）。
- 路由策略新增最低成本 / 最少忙 / 最低延迟，成本取自官方价格目录（#783、#790）。
- 站点与模型熔断器支持半开探测，已恢复的通道可重新进入候选（#791）。
- SQLite 默认 `PRAGMA synchronous = NORMAL`（WAL 下仍 crash-safe）与 `cache_size = 10000`；成功请求逐步衰减历史失败计数（#784、#785）。

## [v0.13.0] — 2026-08-15

- 安全：WebDAV SSRF（#741、#761、#763）、OAuth 出站与 WebSocket 来源校验（#702、#726）、管理端列表不再返回明文凭证（#719），**旧版本应升级**。
- `/v1` 支持按 IP 限流，可配令牌频率限额与请求体大小上限（#709）。
- 新增粘性代理池（#693、#698）、Grok/xAI OAuth 设备授权适配器（#696）、图片生成接口透传（#697）、Electron 桌面客户端（#704，已于 v0.18.0 移除）。
- 平台自动识别修复（one-hub / done-hub / veloera / sub2api / cliproxyapi，one-api 不再被误标为 new-api），新增 SenseTime 检测（#684、#689、#706）。

## [v0.12.0] — 2026-08-14

- 离线迁移工具不再静默丢数据：迁移复用正式建表逻辑并加结构一致性守卫（#651）。
- 运行时切换数据库不再丢失 SSL 模式与连接池配置（#651）。

## [v0.11.0] — 2026-08-14

- 安全：生产部署加固（健康检查、no-new-privileges、丢弃 capabilities、只读根文件系统、临时目录隔离、资源限制）（#639）；管理控制台 token 列默认脱敏（#601、#602）。
- 周期任务此前从未执行：余额刷新 / 日志清理 / WebDAV 备份未被调度器注册（#635）。
- 访问日志新增 `status` / `bytes` / `duration_ms`；`/metrics` 新增 Go 运行时指标（goroutine / 内存 / GC）（#593）。
- `.env.example` 补全可选配置项（#640）；发布改为 SemVer tag 触发多平台二进制 + 校验和 + GitHub Release，新增 install.sh（#637）。

## [v0.10.0] — 2026-08-12

- 定时计划新增 v1 格式（每日 / 间隔 / 随机窗口 / 自定义 Cron），旧字段完整兼容。
- 审计日志改服务端分页（`limit` / `offset`）。
- 数据库设置页移除应用内迁移按钮，改为提示通过 CLI 执行迁移。

## [v0.9.0] — 2026-08-11

- 前端整体重写为单页应用（Bun + Rsbuild 2 + TanStack Router/Query + Tailwind 4 + Zustand），构建由 npm 改为 Bun；旧版前端页面与组件移除。
- 嵌入式前端白屏修复：SPA 回退曾把 `/static/*` 静态资源当作 HTML 返回。
- 品牌名统一 MetAPI，透明 SVG 徽标与 favicon 替换旧版 PNG；顶栏语言切换（en / zh-CN）。
