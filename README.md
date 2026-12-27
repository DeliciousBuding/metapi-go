<p align="center">
  <img src="docs/assets/hero.png" alt="Metapi Go" width="720">
</p>

<h1 align="center">Metapi Go</h1>

<p align="center">
  <strong>中转站的中转站 —— 把分散的 AI API 站点聚合为一个统一网关</strong>
</p>

<p align="center">
  将你在各处注册的 New API / One API / OneHub / Sub2API 等站点，<br>
  汇聚成<strong>一个 API Key、一个入口</strong>：自动发现模型、智能路由、成本最优。
</p>

<p align="center">
  <a href="README.md"><strong>中文</strong></a> ·
  <a href="README_EN.md">English</a>
</p>

<p align="center">
  <a href="https://github.com/DeliciousBuding/metapi-go/actions/workflows/main.yml"><img alt="CI" src="https://github.com/DeliciousBuding/metapi-go/actions/workflows/main.yml/badge.svg?branch=master"></a>
  <a href="https://github.com/DeliciousBuding/metapi-go/releases/latest"><img alt="Release" src="https://img.shields.io/github/v/release/DeliciousBuding/metapi-go?logo=github&label=release&color=blue"></a>
  <a href="https://github.com/DeliciousBuding/metapi-go/pkgs/container/metapi-go"><img alt="Docker" src="https://img.shields.io/badge/ghcr-latest-2496ED?logo=docker&logoColor=white"></a>
  <img alt="Go" src="https://img.shields.io/badge/Go-1.26.10-00ADD8?logo=go">
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/license-AGPLv3-3DA639?logo=opensourceinitiative&logoColor=white"></a>
</p>

<p align="center">
  <a href="#特性"><strong>特性</strong></a> ·
  <a href="#界面预览">界面</a> ·
  <a href="#快速开始3-分钟"><strong>快速开始</strong></a> ·
  <a href="#部署与配置">部署与配置</a> ·
  <a href="#从-typescript-版迁移">迁移</a> ·
  <a href="#已知限制">限制</a>
</p>

---

## 什么是 Metapi

AI 生态里基于 New API / One API 系列的聚合中转站越来越多，多站点的余额、模型列表和 API 密钥往往分散在各处。**Metapi** 是这些中转站之上的**元聚合层（Meta-Aggregation Layer）**：把多个站点统一到**一个入口**，下游所有工具（Cursor、Claude Code、Codex、Open WebUI 等）即可无感接入全部模型。

支持的上游：

- **聚合面板**：New API、One API、OneHub、DoneHub、Veloera、AnyRouter、Sub2API
- **通用兼容接口**：OpenAI / Claude / Gemini 兼容端点，以及 `cliproxyapi` / CPA
- **OAuth 连接**：Codex、Claude、Gemini CLI、Antigravity、GitHub Copilot

## 特性

| 能力               | 说明                                                                                                   |
| ------------------ | ------------------------------------------------------------------------------------------------------ |
| **17 个上游适配器** | New API / One API / OneHub / DoneHub / Veloera / AnyRouter / Sub2API / OpenAI / Claude / Gemini / Gemini CLI / Codex / Antigravity / Grok / GitHub Copilot / CLIProxyAPI / SenseTime |
| **统一代理**        | OpenAI 与 Claude 双协议：Chat / Responses / Messages / Embeddings / Images / Models / Files，SSE 流式；Messages→Chat 的文本与客户端工具回退支持 JSON/SSE 返回转换 |
| **路由与容错**      | 模型自动发现；通道按账号模型可用性绑定；可在设置中开启自动创建缺失模型路由（默认关闭）；重建在后台执行并可追踪结果；按成本/余额/使用权重分配多通道；失败通道自动冷却并重试下一通道；运行时熔断 + half-open 探测 |
| **计费真值**        | 四级成本信号（实测 → 账号配置 → models.dev 目录参考价 → 兜底）；使用日志逐请求记录 Token 与成本 |
| **管理 UI**         | 站点 / 账号 / 路由 / 模型 / 日志 / 告警一站管理，React SPA 预构建后嵌入二进制，无需额外前端服务 |
| **运营自动化**      | 定时签到、定时余额刷新、九种告警渠道、模型批量验证、审计日志、实时 QPS 面板 |
| **轻量部署**        | 单二进制即跑；SQLite 默认、PostgreSQL 可选；启动自动执行幂等 schema 升级 |
| **TS 版无缝接管**   | 同数据库 Schema、同环境变量名、同 API 契约；停旧服务、用同样环境变量启动即完成接管 |

## 界面预览

<table>
  <tr>
    <td align="center">
      <img src="docs/assets/screenshots/dashboard.webp" alt="仪表盘" style="width:100%;height:auto;"/>
      <div><b>仪表盘</b> — 余额分布、签到与定时任务健康</div>
    </td>
    <td align="center">
      <img src="docs/assets/screenshots/models.webp" alt="模型市场" style="width:100%;height:auto;"/>
      <div><b>模型市场</b> — 跨站模型覆盖、品牌与实测指标</div>
    </td>
  </tr>
  <tr>
    <td align="center">
      <img src="docs/assets/screenshots/routes.webp" alt="智能路由" style="width:100%;height:auto;"/>
      <div><b>智能路由</b> — 多通道概率分配、成本优先选路</div>
    </td>
    <td align="center">
      <img src="docs/assets/screenshots/accounts.webp" alt="账号管理" style="width:100%;height:auto;"/>
      <div><b>账号管理</b> — 多站点多账号、健康状态追踪</div>
    </td>
  </tr>
  <tr>
    <td align="center">
      <img src="docs/assets/screenshots/sites.webp" alt="站点管理" style="width:100%;height:auto;"/>
      <div><b>站点管理</b> — 上游站点配置与状态一览</div>
    </td>
    <td align="center">
      <img src="docs/assets/screenshots/proxy-logs.webp" alt="使用日志" style="width:100%;height:auto;"/>
      <div><b>使用日志</b> — 代理请求日志与成本明细</div>
    </td>
  </tr>
  <tr>
    <td align="center">
      <img src="docs/assets/screenshots/model-tester.webp" alt="模型操练场" style="width:100%;height:auto;"/>
      <div><b>模型操练场</b> — 在线对比不同通道输出</div>
    </td>
    <td align="center">
      <img src="docs/assets/screenshots/settings.webp" alt="系统设置" style="width:100%;height:auto;"/>
      <div><b>系统设置</b> — 全局参数、主题与安全配置</div>
    </td>
  </tr>
</table>

---

## 快速开始（3 分钟）

推荐从 GHCR 拉取预构建 Docker 镜像，无需在部署机器上安装 Go、Bun 或编译源码。不使用 Docker 时，也可选择 Release 二进制或源码构建。配置 `AUTH_TOKEN` 后启动并登录后台，在「下游密钥」创建下游访问令牌。旧版本的根密钥会在升级时自动迁入。

### 方式一：GHCR Docker 镜像（推荐）

稳定部署使用完整版本标签或 digest；下例使用 `0.27.2`。镜像支持 `linux/amd64` 与 `linux/arm64`，Docker 自动选择匹配架构。`edge` 跟随 master，`latest` 只随稳定发布更新。升级前在 [Releases](https://github.com/DeliciousBuding/metapi-go/releases) 查看版本说明。

```bash
export AUTH_TOKEN=$(openssl rand -hex 32)
export ACCOUNT_CREDENTIAL_SECRET=$(openssl rand -hex 32)

docker pull ghcr.io/deliciousbuding/metapi-go:0.27.2
docker run -d --name metapi \
  -p 127.0.0.1:4000:4000 \
  -e AUTH_TOKEN \
  -e ACCOUNT_CREDENTIAL_SECRET \
  -e TZ=Asia/Shanghai \
  -v metapi_data:/app/data \
  --restart unless-stopped \
  ghcr.io/deliciousbuding/metapi-go:0.27.2
```

默认仅本机可访问。需要从其他设备访问时，经反向代理配置 TLS，或明确调整端口绑定。示例生成的管理令牌与加密密钥应保存到自己的密码管理器；也可先生成并设置为环境变量，再传给容器。

使用 HTTPS 反代时，请按[反向代理指南](docs/deployment.md#nginx-reverse-proxy)核对容器看到的代理地址和登录请求。宿主机绑定 `127.0.0.1` 时，容器看到的来源仍可能是网桥网关。

命名卷首次挂载继承镜像内属主；改用 bind mount（`./data:/app/data`）需先在宿主机 `chown -R 1001:1001 ./data`。使用仓库 Compose（Docker Compose >= 2.24）：

```bash
cp .env.example .env   # 替换管理令牌和独立加密密钥；METAPI_IMAGE 已钉在 0.27.2
# .env 中其他运行配置也会传入容器，包括 PostgreSQL 和签到开关
docker compose pull
docker compose up -d
```

需要从源码构建镜像时使用 `docker build -t metapi-go:dev .`；更多部署选项见 [部署指南](docs/deployment.md)。

### 方式二：Release 二进制

发布页提供 Linux / macOS / Windows 预编译二进制，单文件即跑：

```bash
curl -fsSL https://github.com/DeliciousBuding/metapi-go/releases/latest/download/install.sh | bash

export AUTH_TOKEN=$(openssl rand -hex 16)      # 管理后台登录令牌
metapi
```

脚本自动校验 SHA-256 并安装到 `/usr/local/bin/metapi`（默认安装最新发布，`METAPI_VERSION` 可钉住版本，`METAPI_INSTALL_PREFIX` 可换安装目录）。Windows 直接从 [Releases](https://github.com/DeliciousBuding/metapi-go/releases/latest) 下载 `metapi-windows-amd64.exe`。

### 方式三：源码构建

需要 Go 1.26.10+ 与 Bun 1.x。前端必须先构建——产物经 `go:embed` 打包进二进制，跳过会报 `pattern dist: no matching files found`：

```bash
git clone https://github.com/DeliciousBuding/metapi-go.git
cd metapi-go
cd web && bun install --frozen-lockfile && bun run build:web && cd ..
go build -o metapi ./cmd/server
AUTH_TOKEN=your-admin-token ./metapi
```

### 验证

```bash
curl http://localhost:4000/health
# {"status":"ok"}
curl http://localhost:4000/ready
# {"status":"ok","database":"ok"}
```

打开 `http://localhost:4000`，用 `AUTH_TOKEN` 登录。数据默认存放在 `./data`（SQLite）。端口被占用时用 `PORT=<端口>` 覆盖（默认 4000）。

## 第一个代理请求

1. 在「上游 → 渠道 → 添加上游」选择供应商 API 密钥、站点账号或 OAuth 授权。站点账号绑定后可在「签到管理」核验当日状态。
2. 在「模型与路由 → 路由」确认客户端要调用的模型名及可用候选。直连上游已建好路由时可跳过创建。
3. 在「访问 → 下游密钥」签发允许访问该模型的密钥。打开「连接」，确认模型清单后主动发送一次测试请求。实际调用会消耗额度。
4. 在「使用日志」核对结果和上游尝试。也可以用下面的命令验证，将密钥放入环境变量 `DOWNSTREAM_API_KEY`。

```bash
curl http://localhost:4000/v1/chat/completions \
  -H "Authorization: Bearer $DOWNSTREAM_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "<任意已路由模型>",
    "messages": [{ "role": "user", "content": "hello" }]
  }'
```

Metapi 按路由策略从符合条件的候选中选择通道。没有可用通道时可能返回 HTTP 503。

```json
{ "error": { "message": "No available channels", "type": "server_error", "request_id": "…" } }
```

Claude 原生格式（`/v1/messages`）、Responses、Embeddings、Images、`/v1/models` 与 `/v1/files` 同样支持；完整端点清单见 [HTTP API](docs/api.md)，客户端接入见 [client-integration](docs/client-integration.md)。

---

## 部署与配置

环境变量的名称、alias、优先级、默认值和钳制规则由
[配置参考](docs/configuration.md)统一维护，[`.env.example`](.env.example)
是可直接复制的模板。未设置管理令牌时，首次启动会生成一个并写入
`DATA_DIR/admin-token`；生产环境还应设置独立的上游凭据加密密钥。下游访问令牌
在「下游密钥」页管理，旧根密钥仅在升级时一次性导入。

**健康检查**：`GET /health`（liveness）、`GET /ready`（readiness，检查数据库）；Docker 镜像内置 `metapi healthcheck` 等价探测 `/ready`。

**深入阅读**：

| 文档                                                     | 用途                                                  |
| -------------------------------------------------------- | ----------------------------------------------------- |
| [docs/getting-started.md](docs/getting-started.md)       | **快速上手**：安装到第一个代理请求                    |
| [docs/deployment.md](docs/deployment.md)                 | 反向代理 / TLS / PostgreSQL / 备份 / 升级回滚         |
| [docs/configuration.md](docs/configuration.md)           | 环境变量完整参考                                      |
| [docs/client-integration.md](docs/client-integration.md) | 客户端接入（Cursor / Claude Code / Codex / Open WebUI）|
| [docs/api.md](docs/api.md)                               | HTTP API 端点清单                                     |
| [docs/migration.md](docs/migration.md)                   | TS → Go 迁移（SQLite / PG / MySQL）                   |
| [docs/faq.md](docs/faq.md)                               | 常见问题                                              |
| [docs/api/routes-inventory.md](docs/api/routes-inventory.md) | 已注册 `/api` 路由全量清单（由 `docs/api_inventory_parity_test.go` 与代码对账） |
| [docs/architecture.md](docs/architecture.md)             | 分层与所有权边界、一次 `/v1` 请求经过哪些阶段（改代码或排查归属前读） |
| [CHANGELOG.md](CHANGELOG.md)                             | 版本变更                                              |

## 从 TypeScript 版迁移

数据库 Schema 完全一致：停止旧服务，用同样的环境变量启动 Go 版即可，启动时自动执行幂等迁移。SQLite / PostgreSQL 直接接管，MySQL 需先经 TypeScript 版内置迁移转出。Go 镜像以 uid 1001 运行，旧版 root 写入的 bind mount 目录需先 `chown -R 1001:1001 ./data`（命名卷无需处理）。完整步骤、`metapi-migrate` 工具与回滚方案见 [迁移指南](docs/migration.md)。

## 已知限制

- 少量管理端点当前如实返回 `501`（未实现），清单见 [api.md](docs/api.md) 中的「501 残留」标注。
- 代理上游未配置时返回 503，不做合成成功响应。
- 单进程语义为主；多实例部署的共享语义（Redis 共享 RPM/TPM 准入、PostgreSQL advisory lock）见 [FAQ](docs/faq.md)。

---

## 开发

前端设置、定向检查与完整本地门禁见 [CONTRIBUTING.md](CONTRIBUTING.md)。
常用入口是 `make test`（Go 快速套件）和 `make web-check`（前端完整检查）；
前端本地开发在 `web/` 下运行 `bun run dev`。命令与 `web/package.json` 的脚本
由贡献文档维护，这里不再保留第二份清单。

README 记录的最后一次全链路验收是 v0.19.0（安装器 → 真实中继）；此后变化的
入口按仓库配置和 CI 核对，不据此声称当前版本已完成同样的端到端验收。版本证据
以 [CHANGELOG.md](CHANGELOG.md) 和 release notes 为准。

## 贡献与安全

- [CONTRIBUTING.md](CONTRIBUTING.md) — 分支模型、PR 流程、本地门禁
- [SECURITY.md](SECURITY.md) — 漏洞报告（Security Advisory）
- [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) — 社区行为准则

## 致谢与相关项目

- [Metapi (TypeScript)](https://github.com/cita-777/metapi) — 原版 Node.js 实现，本项目为其 Go 重写
- [New API](https://github.com/QuantumNous/new-api) — 感谢项目及贡献者提供 [RelayKit](https://github.com/QuantumNous/new-api/tree/main/relaykit) 协议转换库。本项目也参考了 New API 的渠道预设、前后端功能、管理界面和交互设计。
- [Magpie](https://github.com/yetone/magpie) — 管理界面的视觉层级、图标使用与交互设计参考；也为供应商、模型与路由的呈现方式提供了借鉴。
- [AxonHub](https://github.com/looplj/axonhub) — 渠道类型、平台适配与导入模型的重要参考。
- [One API](https://github.com/songquanpeng/one-api) — 经典 OpenAI 接口聚合

## 许可证

[GNU AGPLv3](LICENSE)（`AGPL-3.0-only`）。本版本起整体采用 AGPLv3；此前已按 MIT 发布的版本仍保留其原许可。第三方组件及既有版权声明见 [第三方声明](THIRD_PARTY_NOTICES.md)。

Metapi 完全自托管：所有数据存储在你自己的部署环境中，代理请求仅在你的服务器与上游站点之间直连传输。
