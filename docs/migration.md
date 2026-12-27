# 迁移指南：TypeScript → Go

**Last updated**: 2026-12-27

本文覆盖把 TypeScript 版 Metapi 部署迁到 Go 版的完整过程。走哪条路取决于旧版使用哪种数据库：SQLite 与 PostgreSQL 库**停止旧服务后由 Go 直接接管**；MySQL 库必须**先在 TypeScript 版内完成转换**。文末是 `metapi-migrate` CLI 参考、镜像版本锁定与故障排查。

Direct Responses 压缩和 WebSocket 使用新增独立协议位及已有 `endpoint_config`
JSON 字段。升级不会给存量 HTTP grant 自动增加权限；需要显式配置端点、grant
及成员协议，或重新导入声明该能力的源备份。完整备份保留这些字段；回退到不认识
新协议位的版本前，应恢复升级前备份，不能让旧程序忽略新限制后继续提供服务。

## 签到状态与回退

升级会自动创建 `account_checkin_state`。每个账号保存一份签到状态、重试时间与已核验记录，
删除账号时级联清理。跨方言迁移会复制该表，便携备份不导入其他部署的自动重试任务。
已有签到日志保留，历史奖励不会自动补记。升级后先在[签到页](api/checkin.md)只读核验。
如需回退，请先停掉新版调度器。旧版不会处理待核验任务，重新启用签到前请核对当天的上游记录。

## 从新版 TypeScript 数据库或备份迁移

先停写并在副本上验证。接管会保留数据库中 Go 未使用的列，复制只迁移
Go 支持的列。`--verify` 比较迁移表的行数和双方共有列的值。核对未复制列的
告警后再切换实例，保留原始数据库以便回退。

新版 TS 仍可能标为 JSON v2.1。先通过导入预览检查账号、令牌和渠道归属。
Go 无法等价执行上游令牌的模型白名单，也无法沿用被隔离或已失效的账号身份。
遇到非空策略字段（包括空数组）、非活动身份或令牌与账号的代次不一致时，
应在源站核对授权并重新导出。不要直接删除限制字段或手工修改代次。

## 渠道 provider driver 与回退

视频 provider 可显式声明 `deleteTask` / `remix` hooks；旧模块不自动启用。
复用现有程序档案、任务身份和累计账本，不新增表或列。remix 在派发前保存
来源公共 ID 与原程序引用，当前安装升级不会替换旧任务程序。回退前须替换
含新 hook 的模块并处理已捕获这些程序的任务；旧 host 明确拒绝未知 hook，
不能靠只替换当前安装让旧任务自动使用新代码。

持久捕获复用已有 `proxy_video_tasks`，未确认行的上游 ID 为空，旧任务读取器
同样拒绝访问。新响应只 CAS 确认原行；旧保留清理器若移除了未确认行，晚到结果
不能重新创建它。新清理器不按年龄删除未确认捕获，崩溃遗留仍须在证明工作已停止
后维护，不把超时当作停止证明。没有新任务表或版本轴。
`meta.taskCapture:"durable"` 是显式的新宿主能力声明，旧 manifest 编译器拒绝；
回退前处理相关模块与在途工作，不删除声明或重写指纹以冒充兼容。
旧档案不自动变为可回收，未知/未结束捕获和仍有内容读取需求的任务继续保护程序。
停止全部网关实例并备份后，可使用独立 `channel-plugin-maintain` 的
inspect/check/apply 精确维护旧档案和初始未确认捕获；不按时间删除、不变更
当前安装或用量。操作和结果未知时的处理见[插件合同](api/channel-plugins.md#离线维护旧档案和遗留捕获)，
数据库锁不证明跨主机在途工作已停止，不在在线 API 提供该停机回收能力。

API v2 provider 绑定保存在已有 `upstream_channels.request_config`；
旧渠道不自动绑定 provider。新建的默认端点/目录成为持久配置，自定义 URL
优先，升级插件不重写它们。可移植备份保留绑定但不安装代码，恢复后需单独
重新安装已审核的模块；源数据与代码版本都应保留。

持久视频 driver 使用 `channel_plugin_versions` 保存实际被任务捕获的不可变代码，
启动自动创建，跨方言迁移保留。可移植备份不携带这些本地可信代码；还原任务后
缺少原代码档案时拒绝执行，不能自动用最新插件替代。任务身份版本 3 仍按当前
归属、端点与安装启用状态验证，回退前停止这些任务或保留可恢复的新版本数据库。

新增原始任务 `taskIdPath` 选择器与两阶段 `{query:true}` / `{url:string}` content
不新增任务版本或数据库列。使用这些能力的模块回退前须替换，持久任务仍需其原
审核程序与受支持的宿主；旧 manifest/描述符不能静默降级。CDN 下载的公网校验和
TLS 校验默认启用，HTTP(S) 代理须允许 CONNECT 到目标端口，不继承渠道认证头。

视频 multipart provider 使用显式 `requestKinds` 与请求内文件引用，仍使用任务
身份版本 3，不新增表/列或复制文件到任务代码档案。旧模块默认 JSON，不自动接受
multipart；回退旧 host 前须替换声明 requestKinds 的模块并处理其持久任务。
宿主在文件编码之前保留审核与授权边界，不能把取消/编码失败的 submit 当作成功。

provider 的 `authentication` 声明保存在原安装 manifest，不新增凭据或任务表/列。
自定义 Key 头和 HS256 签名只消费当前 API Key 材料；OAuth/GCP 仍由原 owner 解析。
WS 的短期签名头仅属于当前下游会话，进程重启后重新签发，不作为持久凭据恢复。
回退到不认识该声明的 host 前，替换相关安装模块或移除绑定，并先完成/停用
捕获该认证声明的持久任务；只替换当前安装记录不会改写旧任务的不可变档案。
旧 host 明确拒绝未知声明，不能通过原始 Key 或无认证回退来恢复这类任务。

异步图片 `imageTasks` 属于原安装 manifest，查询模板与认证保存于绑定
`imageQueries`，不新增表/列或持久任务身份。每槽 `stream:true` 为额外宿主能力声明，
旧 host 拒绝该字段；回退前替换声明流式的模块，不能只省略客户端 stream 以恢复兼容。
新建按对应图片端点 origin 保存默认
目标，升级不重写。回退不支持该扩展的 host 前，替换相关模块、移除查询配置或
整个 provider 绑定；旧 host 拒绝未知字段，不能用隐式内置轮询代替。可移植备份
保留查询配置但仍不携带代码；图片 HTTP 请求断开不获得持久视频任务的恢复语义。

回退到只支持 wire hooks 的版本前，先移除全部 provider 绑定，替换或卸载
API v2 manifest。只停用不等于解除绑定，停用后新请求会明确失败。协议与操作
范围见[渠道插件合同](api/channel-plugins.md)，不能依靠旧程序忽略新字段恢复服务。

## OAuth 消费事实与回退

启动自动创建 `credential_refresh_families` 与 `credential_refresh_aliases`；它们
保存签发供应商/client 作用域、指纹、generation、退休标记和不确定消费事实，
不保存 token 原文。完整/账号备份和双方言迁移携带这些事实，临时
`credential_refresh_leases` 仍不迁移。迁移前停止所有使用源库的服务实例，不能
让兑换与数据库搬运同时运行。

lease 到期、服务重启或恢复较旧备份不会使已退休/结果未知的 refresh token
重新可用；应重新授权或替换凭据。若回退到不认识消费事实的旧版本，先停用
OAuth 渠道并取得新凭据，不能直接重放升级前备份中的旧 refresh token。

## 根下游密钥升级

首次升级启动时，SQLite 与 PostgreSQL 都会自动把旧根密钥迁入「API 密钥」：
优先使用数据库 `proxy_token`，没有有效保存值时使用 `PROXY_TOKEN`。原值保持不变，
现有客户端可继续调用；新迁入的密钥允许所有模型，原有 `PROXY_GLOBAL_TOKEN_RPM`
转为该密钥的 RPM 限额。若同值密钥已存在，保留其名称、启用状态、权限及限额。
默认占位密钥不会导入。

迁移与完成标记在同一事务内写入，失败时启动终止。升级完成后，原根密钥设置及
独立鉴权入口移除，旧设置链接跳转到 `/downstream-keys`。页面会提示迁移结果并
提供权限调整入口。停用或删除迁入密钥后，重启和旧环境变量都不会恢复它。
由该密钥持有的原生视频任务会转到受管密钥身份，保留升级后的读取权限。

新安装只需配置管理后台 `AUTH_TOKEN`，随后在 API 密钥页创建下游访问令牌。
管理后台访问令牌与下游 API 密钥用途保持独立。

升级前备份数据库及环境配置；回退旧版本时同时恢复升级前数据库，避免旧程序
重新启用环境变量中的根密钥。导出的完整备份会保留迁移标记和受管密钥；备份
导入继续跳过旧 `proxy_token`，不会借旧设置写入新的下游凭据。
在新安装中导入只含旧根密钥设置的备份时，该设置计入导入结果的跳过项；如需
沿用它，请在 API 密钥页显式创建令牌并填写原值。直接接管旧数据库的自动迁移
与备份导入采用各自现有的凭据处理方式。

## 三种场景总览

直接上游渠道新增 `upstream_channels.stream_policy`，双方言自动补列，现有
渠道默认 `unlimited`。重新导入 AxonHub 备份会应用源 `require` / `forbid`
策略；完整备份和跨数据库迁移保留该字段，无需手动 DDL。

站点公告时间线升级会自动把同站点的旧 `notice:<内容哈希>` 记录合并为一条
当前通知，旧内容保留在 `site_announcement_history`。独立上游公告 ID 保持独立。
迁移选择最后观察到的内容作为当前版本，保留该版本的已读与忽略状态，系统事件
关联到合并后的公告。旧记录无法还原同一内容多次出现的完整过程；升级后的每次
内容变化均单独保留。完整备份与跨数据库迁移包含历史表。回退旧版本应恢复升级前备份。

请求终态采用新增 `gateway_requests` 表与 `proxy_logs.gateway_request_id`
可空列，双方言首次启动自动创建/补齐。旧尝试保留原值，不依据外部 request ID
或末次尝试回填终态；升级前记录继续在尝试日志中查询。跨方言迁移与完整备份
携带新表及关联列。请求终态沿用现有使用日志保留策略：按 `endedAt` 删除过期
请求及其关联尝试；仍保留请求的尝试随请求保留。没有请求关联的历史尝试仍按
原 `createdAt` 策略清理。保留窗口外的数据不是完整历史。

| 旧版数据库 | 路径 | 关键步骤 |
| ---------- | ---- | -------- |
| SQLite | 直接接管（场景 A） | 停 TS → 备份 `hub.db` → bind mount 目录 `chown -R 1001:1001` → 用同样环境变量启动 Go（首启自动补列） |
| PostgreSQL | 直接接管（场景 B） | 停 TS → `pg_dump` 备份 → `DB_TYPE=postgres` + `DB_URL` 指向同一库 → 启动 Go（首启自动迁移） |
| MySQL | 两段式（场景 C） | 在 TS 版「设置 → 数据库」把库迁到 SQLite 或 PostgreSQL → 停 TS → 按场景 A / B 接管 |

为什么 MySQL 特殊：Go 版只支持 SQLite 与 PostgreSQL 两种运行数据库（启动时对未知 `DB_TYPE` 直接报错），`metapi-migrate` 工具同样只在 SQLite 与 PostgreSQL 之间搬运数据，**不支持 MySQL 源**。MySQL 用户不要试图用 `metapi-migrate` 读 MySQL 库——正确的转换入口是 TS 版自己的迁移功能（见场景 C）。

## 场景 A：TS SQLite 库 → 直接接管

Go 启动时自动执行 schema 升级。老 TS 库缺的列——包括 TS 历史迁移加过、Go 早期 registry 漏掉的 34 个 TS-heritage 列（additive 步骤 `sc2_017`~`sc2_024` 补齐，见 v0.16.2 CHANGELOG）——会在首次启动时自动补上，**无需任何手动 DDL**。

### A.1 备份

```bash
cp data/hub.db "backups/hub-pre-migration-$(date +%Y%m%d-%H%M%S).db"
```

这份副本同时是回滚依据。TS 与 Go 使用同样的文件名约定（`DATA_DIR` 默认 `./data`、库文件 `hub.db`）。

### A.2 停止 TS 服务

```bash
docker compose down     # 或 systemctl stop metapi，按原部署方式
```

必须停止后再启动 Go：两边会读写同一个 `hub.db` 文件，不能同时运行。

### A.3 数据目录权限（Docker 部署最常见的坑）

Go 镜像以**非 root 用户（uid 1001）**运行；旧 TS 容器以 root 写入的 bind mount 目录归 root 所有，Go 进程写不进去：

- **bind mount**（`./data:/app/data`）：先在宿主机执行一次

  ```bash
  sudo chown -R 1001:1001 ./data
  ```

  否则启动会被写权限探针拦下，直接报可操作的修复提示（而不是裸 SQLite 错误）：
  `store: data directory "/app/data" is not writable by the current process (uid ...) ... 'chown -R 1001:1001 <host-data-dir>'`。
  只有以 root 直接运行二进制（探针的权限检查对 root 不生效）且目录确实不可写时，
  才会落到裸错误 `attempt to write a readonly database`（带旧库）或 `unable to open database file`（新目录）。
- **命名卷**（`-v metapi_data:/app/data`）：属主自动从镜像继承，**无需 chown**。把 TS 的 `hub.db` 放进卷后直接可用。

### A.4 用同样的环境变量启动 Go 版

环境变量名与 TS 版一致（`DATA_DIR`、`DB_TYPE`、`DB_URL`、`AUTH_TOKEN`、`PROXY_TOKEN`、`ACCOUNT_CREDENTIAL_SECRET` 等），指向同一数据目录即可：

使用仓库的 [`docker-compose.yml`](../docker-compose.yml)，把
`metapi_data:/app/data` 换成 `./data:/app/data`，并在 `.env` 中把
`METAPI_IMAGE` 固定到迁移后的版本。其余环境变量与 TS 版同名，直接复用。

首次启动日志应出现：

```
store: running auto-migration
store: applying additive migration ...   # 仅当有未应用的补列步骤
store: converged legacy schema ...       # 仅当确实收敛了旧 schema（打印本次应用的补列步数）
store: auto-migration complete
```

老库不需要任何手动操作；补列的默认值保证旧行、旧客户端行为不变。

### A.5 验证

```bash
curl http://localhost:4000/ready
# {"status":"ok","database":"ok"}
```

打开 `http://localhost:4000`，用 `AUTH_TOKEN` 登录，确认站点、账号、路由、下游密钥与使用日志都在。

### A.6 回滚

Go 的补列是 additive（只加列、不改旧数据），但最稳妥的回滚还是用 A.1 的副本：停 Go，把 `hub.db` 副本放回原路径，重启 TS 即可。TS 不会因为多出的列受影响。

## 场景 B：TS PostgreSQL 库 → 直接接管

Go 原生支持 PostgreSQL，TS 与 Go 的连接串格式一致（`postgres://` / `postgresql://`）。停掉 TS 后让 Go 指向同一个库即可。

### B.1 备份

```bash
pg_dump -Fc metapi -f "backups/hub-pre-migration-$(date +%Y%m%d-%H%M%S).dump"
```

### B.2 停止 TS 服务

同 A.2。TS 与 Go 不能同时连同一个库跑调度任务。

### B.3 让 Go 指向同一库

设置 `DB_TYPE=postgres` 与 `DB_URL`（或 `DATABASE_URL`，二者等效）为同一连接串。只提供 `postgres://` URL 时不写 `DB_TYPE` 也会自动推断为 postgres：

```
DB_TYPE=postgres
DB_URL=postgres://USER:PASS@HOST:5432/metapi?sslmode=require
```

### B.4 启动 Go 版并观察首次迁移

镜像与 compose 结构同场景 A（把 `DB_TYPE` / `DB_URL` 加进 environment）。首次启动对 PG 库执行同样的自动迁移（基础 DDL 幂等 + additive 补列），日志同样以 `store: auto-migration complete` 收尾。

> PG 直接接管的列兼容由启动自动迁移处理。若启动或查询报错（如 `no such column`），先看日志定位：这类报错通常意味着 TS 库比当前 Go 版本新（TS 后续迁移加过列而 Go 还没跟上），把 Go 升级到更新版本（见「版本锁定与升级」）。其它错误从日志的 `store: ...` 行入手，必要时回滚到 B.1 的备份。

### B.5 验证

`curl http://localhost:4000/ready` → `{"status":"ok","database":"ok"}`；管理界面核对站点、账号与路由。

### B.6 回滚

停 Go，用 B.1 的备份恢复库（`pg_restore`），重启 TS。

## 场景 C：TS MySQL 库 → 两段式迁移

**Go 版不支持 MySQL，`metapi-migrate` 也不支持 MySQL 源。** MySQL 用户的路径是：

1. 在 TS 版管理界面里用其内置迁移功能，把库迁成 SQLite（或 PostgreSQL）；
2. 停止 TS；
3. 按场景 A（SQLite）或场景 B（PostgreSQL）接管。

### C.1 TS 版操作要点

TS 版管理界面的「设置 → 数据库」卡片（标题「数据库迁移（SQLite / MySQL / PostgreSQL）」）提供完整的库间迁移功能，源库是 TS 当前正在运行的库（即你的 MySQL 库）：

1. 打开 TS 管理界面 → **设置**，找到 **数据库迁移** 卡片。
2. **目标方言**选 `SQLite`（推荐：迁移产物是一个 SQLite 文件，之后按场景 A 接管）；也可以选 `PostgreSQL`（之后按场景 B 接管）。
3. 填目标连接：
   - 选 `SQLite` 时填目标文件路径（如 `./data/hub-go.db` 或 `file://` 绝对路径）；
   - 选 `PostgreSQL` 时填 `postgres://` 连接串（TS 界面提供简写模式：host / user / password）。
4. 点 **测试连接**，确认目标可达。
5. 保持 **允许覆盖目标数据库现有数据** 勾选（默认勾选），点 **开始迁移**。
6. 迁移完成后卡片会显示各表行数（站点 / 账号 / 令牌 / 路由 / 通道 / 设置）。此时得到：
   - 一个 SQLite 文件（步骤 3 填的路径），或
   - 一个已写入数据的 PostgreSQL 库。

> SQLite 产物文件名若不是 Go 默认的 `hub.db`：把该文件复制到 Go 的 `DATA_DIR` 下并命名为 `hub.db`，或直接用 `DB_URL` 指向该文件路径（Go 的 `DB_URL` 支持普通文件路径与 `sqlite://` 前缀）。
>
> 「保存为运行数据库（重启后生效）」按钮不是本路径必需——它只是让 TS 自己换库运行；迁移完成后直接停 TS 即可。

### C.2 停 TS、按场景 A / B 接管

C.1 完成后停止 TS 服务，然后按场景 A（SQLite 产物）或场景 B（PostgreSQL 产物）继续。

### C.3 额外保险：JSON 备份

TS 版还提供 JSON 备份（Schema v2.1）导出/导入，可作为 MySQL 数据的离线副本；但主路径是 C.1 的库间迁移，不要用 JSON 导出代替迁移。

> 转换必须在 TS 版还在运行、还能连上 MySQL 时完成。停掉 TS 之后，没有任何本仓库工具能直接读 MySQL 库。

## metapi-migrate CLI 参考

`metapi-migrate`（`make migrate-build` 构建）在 SQLite 与 PostgreSQL 之间搬运全部应用表的数据（含逐列类型转换与 JSON 列序列化，行为对齐 TS 原版 databaseMigrationService）；表集合由 `store.AllTableNames()` 维护，不在文档里复制数量。支持的方向：

| 方向 | 说明 |
| ---- | ---- |
| SQLite → PostgreSQL | 正向迁移 |
| PostgreSQL → SQLite | 反向迁移 |
| SQLite → SQLite | 复制 / 方言校验 |
| PostgreSQL → PostgreSQL | **不支持**（工具直接报错拒绝） |
| MySQL → 任意 | **不支持**（工具只能读 SQLite 文件或 `postgres://` 源） |

### Flags

| Flag | 说明 |
| ---- | ---- |
| `--from` | 源库：SQLite 路径（`sqlite://path` 或普通路径）或 `postgres://` URL |
| `--to` | 目标库，编码规则同上 |
| `--overwrite` | 迁移前按 FK 安全顺序清空目标数据（默认 true，与 TS 一致） |
| `--dry-run` | 只打印迁移计划，不写数据 |
| `--progress` | 每 100 行打印一次进度 |
| `--verify` | 迁移后做行数 + 校验和核对 |
| `--batch-size N` | 每条多行 INSERT 最多 N 行（默认 1 = 逐行插入，与 TS 默认一致）；兼容 TS CLI 保留 |

### 示例：SQLite → PostgreSQL

```bash
# 先 dry-run 看迁移计划
./metapi-migrate \
  --from sqlite://data/hub.db \
  --to 'postgres://USER:PASS@HOST:5432/metapi?sslmode=require' \
  --dry-run

# 实际迁移（overwrite 默认开启），带进度与校验
./metapi-migrate \
  --from sqlite://data/hub.db \
  --to 'postgres://USER:PASS@HOST:5432/metapi?sslmode=require' \
  --overwrite \
  --progress \
  --verify
```

`--verify` 迁移完成后输出 `Verifying checksums...`，确认无误时打印 **`All checksums match.`**。
校验失败时打印 `Verification failed: ...`（含失败表与 source/target 校验和）并以非零码退出。
注意 `--verify` 是**随本次迁移执行**的核对（拷贝完成后立即比对源快照与目标）；工具没有
独立的「只复核已迁移目标」模式——迁移完成后对目标库的外部改动，要靠备份/再次迁移发现。

### 示例：PostgreSQL → SQLite

```bash
./metapi-migrate \
  --from 'postgres://USER:PASS@HOST:5432/metapi?sslmode=require' \
  --to sqlite://data/hub-go.db \
  --overwrite \
  --progress \
  --verify
```

### 说明

- 迁移只搬运数据行；目标库的 schema 由迁移器调用 `AutoMigrate` 建立（基础 DDL + additive 补列一步到位，迁移日志可见 `store: converged legacy schema`）；迁移完成后启动 Go 服务是幂等的。
- settings 表的运行时键（`db_type`、`db_url`、`db_ssl`）会被过滤，不会覆盖目标库的连接配置。
- 源 SQLite 文件只读、不会被修改；目标库已有数据且未开 `--overwrite` 时迁移会拒绝执行。

## 版本锁定与升级

生产环境**不要用 `:latest`**，把镜像固定到具体版本标签：

```dotenv
METAPI_IMAGE=ghcr.io/deliciousbuding/metapi-go:<release-tag>
```

升级步骤：

1. **读 [CHANGELOG](../CHANGELOG.md)**：确认目标版本对老库 / 迁移的改动（例如 v0.16.2 补齐了 34 个 TS-heritage 列，老 TS 库无需手动操作）。
2. **备份**：SQLite 复制 `hub.db`；PostgreSQL `pg_dump -Fc`。
3. **换 tag**：改 `.env` 的 `METAPI_IMAGE` 后 `docker compose up -d`。
4. **观察日志**：启动日志应出现 `store: running auto-migration` / `store: auto-migration complete`，然后 `curl http://localhost:4000/ready` 确认 `database` 为 `ok`。

schema 升级是 forward-only（只加列 / 表，不做自动降级）；回退版本时旧二进制会忽略新列，数据回滚靠步骤 2 的备份。

**用户 Key 的回退边界**：启用 `keyOwnerType=user` 后，不能直接运行不认识用户归属的旧
二进制，它会忽略组权限。必须恢复升级前的一致整库快照，或使用仍能识别归属的版本。
可移植 JSON 导出不包含用户身份、用户 Key 及其请求/尝试记录，并在 metadata 中说明；
它不能替代完整用户数据备份。整库迁移与一致数据库快照保留归属；可移植导入拒绝带
用户归属的 Key/记录，不会将其转换成系统 Key。

## 故障排查

| 现象 | 处理 |
| ---- | ---- |
| 启动报 `store: data directory ... is not writable by the current process` | 数据目录权限：bind mount 目录归 root 所有（#849/#875 探针，报错自带修复提示）。宿主机执行 `chown -R 1001:1001 ./data`；全新部署改用命名卷免配置 |
| 启动报 `attempt to write a readonly database` 或 `unable to open database file` | 同上（以 root 运行绕过探针时才会看到的裸 SQLite 错误）。宿主机执行 `chown -R 1001:1001 ./data`；全新部署改用命名卷免配置 |
| 查询报 `no such column: <列名>` | 老 TS 库缺列，正常情况首启自动补列（additive `sc2_001`~`sc2_024`）。**仍出现**说明 TS 库比当前 Go 版本新（TS 后续迁移加过列），升级 Go 到更新版本 |
| `metapi-migrate` 报 `target database already contains data` | 目标库已有数据且未开 `--overwrite`。确认覆盖意图后加 `--overwrite`（默认即开启） |
| `metapi-migrate` 报 `unsupported direction: PostgreSQL source to PostgreSQL target` | PG→PG 数据搬运不支持；PG 库用场景 B 直接接管 |
| `metapi-migrate` 对 MySQL URL 报错 | 工具不支持 MySQL 源；MySQL 库走场景 C（TS 版内迁移） |
| 启动报 `persisted auth_token resolves to the built-in default` 或 `admin auth_token is shorter than 8 bytes` | 数据库中的管理令牌被降级为默认值或弱令牌。轮换管理令牌后重启；令牌规则见[配置参考](configuration.md#required) |
| 迁移后数据对不上 | 先看 `metapi-migrate --verify` 的输出；仍不对就用 A.1 / B.1 的备份回滚重来 |

## 附：Go 版内的其它迁移

与 TS→Go 迁移无关、但同属「迁移」主题的三个入口：

- **Additive 列升级**：由服务启动自动执行，记录在 `schema_migrations` 表；forward-only，失败不会写记录、下次启动自动重试。运维细节见上文各场景与「版本锁定与升级」。
- **Settings schema v1 升级**：Go 版管理界面的「设置 → 定时任务 → 升级旧版计划」，或调用 `GET /api/settings/migration/preview` + `POST /api/settings/migration/apply`；additive 且事务化，重复执行返回 `applied: 0`（接口见 [API 文档](api.md)）。
- **从其它网关导入**：管理界面「设置 → 导入与导出」先预览再提交，或调用 `POST /api/settings/backup/import/preview` 与 `POST /api/settings/backup/import`。识别 Metapi 完整备份、TypeScript 版 v2.1、Octopus v5、AxonHub v1.4 和 Magpie `.magpie-backup`。Magpie 备份是口令加密的，请求体须为 `{"data": <备份信封>, "passphrase": "..."}`，口令不走 URL 或请求头；预览会列出可迁移的渠道、路由、分组与网关密钥，以及无法等价迁移的残余项和策略近似。导入按来源隔离，重复导入更新同一批记录；映射细节见 [设置 API](api/settings.md#magpie-backup-import)。
