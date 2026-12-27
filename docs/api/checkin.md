# 签到

[返回管理 API](../api.md) · [绑定账号与凭据](accounts.md)

## 常用操作

| 接口 | 行为 |
| --- | --- |
| `GET /api/checkin/accounts` | 从本地读取账号状态、凭据类型、最近核验、上游记录与下次执行时间。刷新页面不会请求上游。 |
| `POST /api/checkin/trigger/{id}` | 手动签到一个账号。 |
| `POST /api/checkin/trigger` | 对已启用签到的活动账号执行一轮签到。 |
| `POST /api/checkin/retry-failed` | 仅重试当天仍为 `failed` 的可用账号。没有匹配项时各计数均为零。 |
| `POST /api/checkin/reconcile/{id}` | 只核验上游账号和今日状态，不登录、不提交。停用、不支持或正在执行时返回 409，上游核验失败返回 502。 |
| `GET /api/checkin/logs` | 分页查询执行日志和失败原因。 |
| `PUT /api/checkin/schedule` | 设置 cron、固定间隔或随机时间窗，同步旧配置字段和 `checkin_schedule_v2`。 |

批量操作即使部分失败也返回 HTTP 200。`status: completed` 表示本轮已结束。
看 `summary` 中的 `success`、`failed` 和 `skipped` 判断账号结果，三项之和等于 `total`。
账号查询失败返回 500。新失败、需要人工验证和恢复的账号按轮汇总通知，状态未变时不重复发送。

## AnyRouter 和 New API

AnyRouter 及使用控制台 PAT 的 New API 账号先通过 `GET /api/user/self` 核对身份，
再读 `GET /api/user/checkin`。只有 `data.stats.checked_in_today` 明确为 `false` 时才提交。
提交后再次读取，即使提交响应丢失也以当日记录为准。登录成功仅表示身份验证通过。
控制台令牌需要 `profile:read`、`wallet:read`、`wallet:write`。模型调用 API Key 无法签到。

同一进程内，同一站点和上游用户的并发请求返回 `already_in_progress`。
只有提交方记录本次奖励。响应无法确认时，日志写入 `failed` 和 `checkin_unconfirmed`，
账号进入 `pending`。先核验，恢复后只补一条确认记录，不再累计奖励。

## 账号状态和恢复

`GET /api/checkin/accounts` 返回 `{items, automatic, maxAttempts}`。
时间戳使用 Unix 秒，0 表示未知。`nextRun` 是估计值，优先显示 `nextRetry`。
关闭自动签到会暂停计划和重试，仍可手动操作。

每个账号的 `day` 按站点换日，`dayTimeZone` 标明当前 UTC 偏移（如 `UTC` 或
`UTC+08:00`）。管理页的执行时间使用浏览器时区。待处理账号可带
`lastFailureCode`，取最近一次执行日志的失败分类，不包含上游原文。没有分类、
旧格式无法解析或凭据换绑后不返回该字段。可按 `accountId` 查询日志详情。

| `status` | 建议操作 |
| --- | --- |
| `confirmed`、`running` | 今日已确认或正在执行，等待即可。 |
| `due`、`unknown` | 今日可签到或尚无可靠状态。可先核验。 |
| `pending` | 提交结果未确认，自动重试仅回读。手动核验保留原重试时间。手动触发也会跳过待确认项。 |
| `failed` | 查看失败原因，修复后可使用“仅重试失败”。 |
| `auth`、`manual` | 检查凭据和钱包权限，或到站点完成人工验证后再核验。需要人工验证时可返回不含路径和查询参数的站点入口 `siteOrigin`。 |
| `disabled`、`unsupported` | 检查站点、账号开关及凭据支持范围。 |

临时故障后依次间隔 15、60 分钟重试，含首次每天最多三次自动尝试。
重启后保留进度，不跨日补发。AnyRouter 按 UTC 换日，其他站点按服务器本地时间。
鉴权暂停跨日保留，换绑后旧状态失效。

`readAccess` 和 `writeAccess` 分别依据成功读取和已确认提交判断。历史保留最近三个自然月，
日期与奖励额度沿用上游原值。缺少的累计值或记录返回 `null`。
`missed` 只统计账号创建后、有月度记录覆盖且早于核验日的日期，未覆盖日期不会推算为漏签。
