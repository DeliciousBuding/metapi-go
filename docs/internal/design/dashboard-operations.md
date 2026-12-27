# 首页运营概览

`/dashboard/overview` 同时承接首次接入和日常运营。保留现有仪表盘分区，按当前任务安排首屏。

## 首次调用

引导按顺序展示四步，只给第一个待办提供操作。

1. **接入上游**。账号（包括 OAuth）和独立上游都算已配置。空站点不计入。进入 `/channels?connect=true`。
2. **配置路由**。从 `/token-routes` 配置客户端使用的模型名和上游候选。
3. **签发下游密钥**。从 `/downstream-keys` 创建客户端使用的密钥。
4. **验证下游调用**。由用户从客户端发起真实请求。只有一把密钥且已启用、存在启用的精确模型路由时，链接携带 `?verify=<id>&model=<publicModel>`。其余情况进入密钥列表选择。链接只传 ID 和公开模型名，首页不读明文密钥，不触发调用。

验证入口复用密钥的连接窗口。管理员重新确认后，先检查密钥实际列出的模型。
指定模型不在清单时清空选择，避免误测其他模型。终端示例只引用环境变量 `METAPI_API_KEY`。
用户明确发起的测试会消耗上游额度。可按响应的 `X-Request-Id` 和密钥查找日志，
请求详情仍使用内部记录 ID。只读路由预览和渠道诊断都不能代替这次验证。

前三项只统计已保存的配置。当前统计窗口的 `gatewayRequestSummary.completedCount` 大于零即可收起引导，即使配置后来发生变化。这个结论适用于整个部署，不能证明某把密钥、某条路由当前可用或客户端已收妥响应。渠道诊断、旧尝试成功、HTTP 200、收到首字节、失败、取消和拒绝都不能单独证明完成。

`coverageStartedAt` 是所有保留模型调用的最早时间。所选窗口内没有完成记录，且覆盖起点早于窗口时，额外读取一次 `GET /api/stats/requests?kind=usage&status=completed&limit=1`，核对已完成的模型调用。该查询复用请求列表缓存，不轮询。已有完成证据的部署跳过路由与密钥清单查询。旧服务缺少请求终态时标记结果未知，读取失败提供重试。只使用保留的记录，不在浏览器持久化成功标记。

## 日常操作

- 当前风险在时间选择器前展示。账号过期、余额和站点状态与未读事件、站点公告分组。复用页头铃铛的 `attentionQuery(20)` 和轮询，按已有规则合并相邻重复项，每组最多展示三条。通知数量不代表故障总数。已读操作只影响通知，实际状态由数据源更新。没有事项时收起面板。
- 今日签到失败显示次数，恢复入口和失败的签到任务都进入 `/checkin?view=accounts&focus=attention`。同一面板有今日失败汇总时，省略重复的未读签到失败提示，完整通知仍可从可用性页查看。
- 请求量和完成率、上游尝试平均耗时和首字节耗时、估算成本优先。保留尝试次数、有效 Token 和覆盖起点，再看趋势、模型消耗、上游失败与资源维护。无流量时收起空图表；尚无上游且没有调用记录时，同时收起统计范围、资源和调度表。

## 数据范围与职责

`overview-section.tsx` 组织页面和统计范围，默认近七天。`use-overview-report.ts` 为所有分析面板共享 `GET /api/stats/overview?period=24h|7d|30d|all`。诊断链接保持响应的 `window.from` 和 `window.to`。全部时段仅包含保留的日志。当前资源和余额来自仪表盘快照，通知和调度状态也独立于历史窗口。

- `gatewayRequestSummary` 和 `gatewayRequestPoints` 按模型调用的协议终态统计，覆盖未派发的拒绝。完成率下钻保留所有终态，避免只查看上游失败而漏掉输出中断或网关错误。没有请求时无完成率。
- 旧服务的 `requestSummary` 和 `requestPoints` 只按非空 `requestId` 分组，以最高重试序号的末次尝试统计。缺少关联的旧尝试不进入该分母。界面保留末次尝试标签。
- `summary` 和 `points` 统计上游尝试，包含重试、未分配记录和已禁用站点。模型排行保留其他模型，成本为估算值。上游表只列启用的站点，先按失败数、再按调用量排序。模型、站点和延迟链接进入尝试记录。
- `overview-trend.ts` 按 UTC 填充缺口，24 小时用小时桶，其余用日桶。空桶的请求数为零，完成率留空。首尾桶可能不完整。查询失败保留错误，缺失的测量值显示未知。

## Reference implementation review

Official source was reviewed on 2026-10-06, pinned to these revisions:

- [AxonHub dashboard](https://github.com/looplj/axonhub/blob/5c78997798b40e44788c38bd6720c0b9c156f26b/frontend/src/features/dashboard/index.tsx)
  places request metrics above a request-trend/channel-success split and
  progressively discloses deeper analytics. Its channel table retains success
  and failure counts beside percentages. Borrow that decision structure, not
  arbitrary success thresholds or cumulative/today metric mixing.
- [Octopus overview at the reviewed revision](https://github.com/bestruirui/octopus/tree/0538c3e715e529e3a1f3a2b1229addb8ca4357ea)
  uses trend and ranking components that
  use compact period summaries and cost/request/token dimensions. Its
  year-long activity display is better suited to an analysis view than this
  overview's incident-oriented first screen.
- [New API performance overview](https://github.com/QuantumNous/new-api/blob/973cf8ef4600947a4270e95ada7916740fa8264c/web/src/features/dashboard/components/overview/performance-health-panel.tsx)
  and [flow analysis](https://github.com/QuantumNous/new-api/blob/973cf8ef4600947a4270e95ada7916740fa8264c/web/src/features/dashboard/components/flow/flow-charts.tsx)
  connect service quality, model use and upstream/downstream relationships.
  Its unified user wallet and runway assumptions do not transfer directly to
  independent upstream balances in Metapi.

These references motivate the hierarchy; the data contracts above remain the
authority for what Metapi can actually show.
