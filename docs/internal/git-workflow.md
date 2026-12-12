# Git Workflow — 分支策略与协作规范

**最后更新**：2026-11-18

> 本文定义 metapi-go 的工作项、分支、PR 和发布流程。开放工作以 GitHub Issue 为准；本文只写稳定的决策规则，不复制实时路线图。

## 0. 从用户任务到交付

产品主线是把分散的上游站点、凭据和模型变成一个可调用、可诊断、可恢复的下游入口。决定下一项工作时，先看它影响哪段用户流程：接入上游、发现模型、配置路由与密钥、完成请求、排查与恢复。修复阻断流程的真实缺陷优先于扩展菜单或复制竞品功能。

- **Issue** 记录用户问题、期望行为和验收。围绕少数结果主题维护开放项；小修复可直接关联既有 Issue。只有一项工作能独立交付、独立验证时才建子 Issue，不按页面、文件或测试数量机械拆分。候选调研不自动变成开发承诺。
- **PR** 承载最小可审查的实现与受影响文档，关联 Issue，写明实际验证和未完成边界。大规模改造可在对应 Issue 下按兼容性与回滚边界分多次 PR，不靠一份常驻进度文档复制状态。
- **Project（可选）** 只投影现有 Issue/PR 的当前投入、下一步和候选，不另建一套任务或重复维护状态。没有 Project 权限不阻断 Issue、PR 与代码工作；是否建立看板由维护者按实际协调收益决定。
- **候选发布** 在选定提交上复查受影响的用户流程；确定性 CI、当前上游、真实模型和下游客户端分别记录。发布批准与版本号遵循 §6，不能从合并数量推断。

后续投入按用户结果排序：先修接入、转发和诊断中的已复现缺陷；再验证当前
实际使用的供应商与客户端组合；随后精简这些任务中的重复步骤、设置和入口。
仅当现有路径无法完成明确任务时扩展能力。源运行时残留、未使用的供应商能力
和竞品可选项保持候选，不能自动升级为待开发清单。

界面保持一套语义 token 和组件原语；主操作直接可见，辅助信息按需展开。
移除功能时同时核对其状态、样式、依赖、测试和说明的消费者，保留持久化兼容
及真正的安全边界。性能改善要测构建与实际交互，可靠性结论绑定相应请求行为；
代码量减少、退出码和单个成功截图不能替代这些证据。

## 1. 分支模型：GitHub Flow（单主线）

```
master (唯一长期分支，受保护，持续集成)
   └── feature/<name> / fix/<name> / chore/<name> / docs/<name>  (短命分支)
          └── 开发 → 提交 → push → 开 PR → CI 全绿 → Squash merge 回 master
```

- **master**：唯一长期分支，所有代码的最终归宿；合入表示通过合并门禁，不表示已完成候选验收或已稳定发布。
- **功能分支**：所有工作（无论大小）在短命分支上完成，命名 `feature/`、`fix/`、`chore/`、`docs/` 前缀 + kebab-case 描述。
- **不做的事**：不引入 `dev`/`develop`/`release` 长期分支（单人多仓不需要 GitFlow 的复杂度）；项目流程禁止在 master 直接提交或 push，不因远端保护尚未配置而绕过 PR。

## 2. 分支命名

| 前缀 | 用途 | 示例 |
|:-----|:-----|:-----|
| `feature/` | 新功能 | `feature/model-tester` |
| `fix/` | bug 修复 | `fix/url-sync-nav` |
| `perf/` | 性能优化 | `perf/dashboard-lazy-load` |
| `refactor/` | 重构（行为不变） | `refactor/search-params` |
| `chore/` | 工程维护（CI/依赖/清理） | `chore/ci-git-workflow` |
| `docs/` | 文档 | `docs/git-workflow` |

## 3. master 分支保护（目标配置）

以下是项目要求的配置，不是远端设置快照。实际启用状态须核对 GitHub 的
classic branch protection 和适用于 master 的 rulesets；文档声明或 CI 全绿
不能证明 PR 保护已启用。发现差异时记录并单独处理，不自动修改远端安全设置。

| 规则 | 值 |
|:-----|:---|
| 要求 PR | ✅ 禁止直接 push，任何改动必须经 PR 合入 |
| 必选状态检查 | 保留 12 个兼容名称（lint / vet / vulncheck / mod-verify / secret-scan / docs-hygiene / frontend / a11y / test-sqlite / test-pg / build / docker-build）；按影响面计划执行，docker-build 汇总严格核对成功与预期跳过 |
| 强制管理员 | ✅ 管理员同样受保护；hotfix 仍走 PR / CI，不通过关闭保护绕过 |
| 要求 approve | ❌ 不强制（个人项目，自己合并自己的 PR） |
| 合并方式 | **Squash only**（仓库级设置：关闭 merge commit 与 rebase merge） |
| 线性历史 | 由 Squash-only 保证 |
| 要求分支最新（strict） | ❌ 不要求；保留 12 项必检 + squash 线性历史，无冲突的并行 PR 可各自检查全绿后合入，无需机械串行 rebase 重跑全量 CI |

> 所有 PR 均触发 workflow，不用 workflow 级 `paths-ignore`。scope 生成计划，非适用 job 可以跳过，但始终执行的 docker-build 汇总必须确认跳过符合计划；不能只凭 GitHub 接受 skipped 就放行。
> 关闭 strict 后，合并以影响面检查及汇总门禁成功为准；squash 合并若有真实文件冲突仍会被 GitHub 拦截。并行开发时优先让各分支文件面不重叠；组合问题由 Nightly 全量验证发现并优先修复。
> lint job 由 workflow 校验固定版本的 schema 和负例，再运行源码 lint；action 设置 `verify: false` 以复用这次校验。

## 4. PR 流程

1. 从 master 切分支：`git checkout -b fix/xxx`
2. 按 Conventional Commits 提交，`git push -u origin fix/xxx`，在 PR 中说明已运行和未运行的检查。
   - 本地 hook 的启用方式、完整检查命令和工具链要求见[贡献规范](../../CONTRIBUTING.md#本地验证)。PR 中记录本地结果和未运行项；已启用的检查失败时先修复，紧急例外见 §7。
3. 开 PR（`gh pr create`，模板自动填充），base = master
4. PR 的轻量检查和 `docker-build` 汇总成功后 Squash merge。master push 检查合并提交并发布 edge 镜像。Nightly 发现集成问题后优先修复，暂停发布。
5. 合并时把 PR 标题改写为最终提交信息（符合 Conventional Commits）
6. 删除已合并分支（`gh pr merge --delete-branch` 自动处理；若远端分支残留——如合并时本地有未提交改动——手动 `git push origin --delete <branch>`）。分支检出在独立 worktree 时，先 `git worktree remove <path>`，再删除本地分支。

## 5. 提交信息规范（Conventional Commits）

```
<type>(<scope>): <subject>
```

- **type**：`feat` / `fix` / `perf` / `refactor` / `chore` / `docs` / `polish` / `state`
- **scope**（可选）：`web`（前端）、`store`（DB 层）、`proxy`、`handler`、`scheduler`、`platform`、`service`、`auth`、`config`、`docs`、`release` 等
- **subject**：一句中文说明变更原因或用户可见结果；代码标识、路径和协议名保留英文。Issue/PR 的说明正文使用中文，类型与 scope 前缀仍用英文；Squash 时沿用 PR 标题。
- 示例：`fix(web): 修复 URL 排序参数往返后丢失的问题`

## 6. Release 流程

1. 默认先积累修复，在 GitHub issue / PR 中关联受影响的用户任务与回归证据；维护者选定候选 commit 后，按 [`docs/testing.md`](../testing.md) 核对历史问题及关键任务。候选验收不要求先打 tag，也不为每次合入修改版本号。
2. 在最终源码和构建上验收，记录提交、构建版本和测试结果；镜像可直接使用 digest 标识。fixture、真实模型和下游客户端结果分别列出。输入改变后重跑受影响检查。
3. 维护者审阅范围、剩余风险及证据后，明确决定是否发布和版本号。决定发布后才把 `CHANGELOG.md` 的 `[Unreleased]` 整理为 `## [vX.Y.Z]` 节、更新 `web/package.json` version，经 PR 合入 master；该 PR 合入后，以最终 master commit 重新构建并补跑受影响的候选验收，不能沿用准备前的产物摘要。
4. 仅在明确发布决定后，从干净且 HEAD 等于 `origin/master` 的 checkout/worktree 运行 `bash scripts/release.sh X.Y.Z`；不必切换当前主工作树。助手负责一致性校验、annotated tag 与推送，不负责决定发版。tag、包版本与 CHANGELOG 节须一致；push 仍执行本地门禁。
5. release helper 与 SemVer tag CI 核对候选 SHA 的全量验证。可通过 `gh workflow run nightly.yml --ref master -f ref=<完整提交 SHA>` 手动验证候选；已完成的每日 Nightly 及旧主线全量运行也可提供精确 SHA 证据。tag 不重复完整测试套件，随后由 `.github/workflows/main.yml` 执行产物检查及镜像发布：amd64/arm64 在原生 runner 并行构建，合并为多架构 manifest，匿名回拉并启动两种架构，校验构建版本与 cosign 签名后，才构建五个平台二进制、checksums 和安装脚本并执行发布二进制冒烟。**新建 GitHub Release 使用 `--draft`**；维护者复核最终附件、验收结果和公开说明（含脱敏与已知限制）后，才发布稳定 Release。

### 构建渠道与发布状态（当前 workflow）

- **master 构建**：成功的镜像发布链更新 `edge` 与 `sha-<short>` 标签，构建版本为 `dev`。这不是稳定发布批准。
- **tag 构建**：amd64 与 arm64 分别原生构建，再合并为 `vX.Y.Z`、`X.Y.Z`（精确版本）、`X.Y`（补丁别名）与 `latest` 的多架构 manifest；`latest` 只由稳定 tag 更新，`edge` 不参与。
- **版本不可变**：已发布的 `vX.Y.Z` / `X.Y.Z` 不允许覆盖；发布失败后重跑必须使用新的补丁版本。`X.Y` 与 `latest` 是移动别名。manifest 已发布但回拉或验签失败时，下一次尝试同样需要新补丁版本。
- **发布前验证**：manifest 合并后，两个原生 runner 各自匿名拉取并启动镜像，校验 tag 解析到的 manifest digest、`/ready`、`/api/about` 版本和 cosign 签名；任一步失败都不会创建 Release 草稿。
- **Release 草稿**：镜像在创建草稿之前已发布并验证；草稿不会隔离或回滚镜像。已有同 tag Release 的重跑只覆盖附件、更新说明，不改变其 draft/published 状态；已发布 Release 不会因重跑重新进入审阅。
- **稳定安装**：选维护者已公开发布的非预发布 Release，并固定对应完整版本镜像标签或 digest；开发验证选具体 commit 构建并记录摘要。不要用 `latest` 或仓库 HEAD 代替验收身份。

## 6.1 版本号与发布节奏

> 本节是版本号与发布节奏的决策来源；工具只做计算或校验，不能替维护者作决定。

格式为 `vMAJOR.MINOR.PATCH`（SemVer 2.0）；1.0 前为 `v0.X.Y`。修复通常使用 PATCH，有主题的功能里程碑使用 MINOR，1.0 及之后的不兼容变更使用 MAJOR；最终选择由维护者根据兼容性和发布范围明确决定，不从合并次数、最新 tag 或脚本默认值自动推断。

**默认积累修复 → 候选验收 → 维护者决定稳定发布**。合入不是发版触发器；不要求每波 bump，不强制周/月定时发布。未通过验收或仍有阻塞时继续修复，不为追版本号而发版。安全问题或严重回归可明确走 §7 的 hotfix。

**1.0 就绪标准**：

- 生产多通道级联证据落地（公开记录只保留脱敏结论）
- API / wire 契约冻结（无计划内的破坏性演进）
- 备份 / 迁移双向路径文档化且有实测覆盖

## 6.5 处理 Dependabot 升级（别人追升级时的 SOP）

Dependabot 每周一自动开升级 PR（Go / npm / GitHub Actions / Docker），全部走同一套 12 项 CI。处理顺序：

1. **Go 组（patch/minor）**：CI 全绿 → 直接 squash merge。breaking major 自动关闭，需手动迁移 PR。
2. **GitHub Actions**：patch/minor 已分组为一个 PR；major（如 `setup-go` 5→7）单独开 PR。CI 全绿即可合并；若显示 `BEHIND`，先 `gh pr update-branch <n>` 等 CI 重跑再合并。
3. **npm 组（patch/minor）**：⚠️ **dependabot 不更新 `web/bun.lock`**，`bun install --frozen-lockfile` 必然失败。合并前必须补 lockfile：
   ```bash
   git worktree add .worktrees/fix-frontend-deps -b fix/frontend-deps dependabot/<npm-branch>
   cd .worktrees/fix-frontend-deps/web && bun install      # 重新生成 bun.lock
   bun run typecheck && bun run lint && bun run format:check
   git add web/bun.lock && git commit -m "chore(deps): regenerate bun.lock"
   git push --force origin HEAD:dependabot/<npm-branch>
   ```
   再等 CI 全绿后合并。`oxfmt` 升级可能顺带改格式（`format:check` 失败时跑 `bun run format` 一并提交）。
4. **前端库 major（如 `@tanstack/react-table` 8→9）**：关闭 PR，注明需手动迁移 PR（API 改动 + 重新生成 lockfile），不自动合并。
5. 合并后无需手动重推镜像：master push 会触发单一管道自动推送 `edge` + `sha-<short>`。

## 7. 紧急修复

安全问题或严重回归允许维护者明确决定提前发布 hotfix，不必等待其他积累中的修复。记录影响范围、最小修复、回归证据和未验证项；安全细节走私有报告渠道，公开记录需脱敏。

hotfix 不等于绕过 PR、现有 CI 或发布复核，也不自动授权关闭分支保护。依然按 §6 核对最终产物并由维护者决定发布；不能把“紧急”当成跳过验收的默认理由。

仅工具链回补需要独立 OCI 候选时，可在受保护、短期维护 ref 上通过其未修改的原 CI/CD 手动跑全量验证（该 ref 不上传镜像）。通过普通 PR 在默认分支登记确切维护 ref、SHA、部署父提交和允许的修改。默认分支 CI/CD 的 maintenance 手动模式才可复用同一原生构建、签名和匿名回拉流程；发布仅使用单独的 hotfix tag，不更新 edge/latest、不创建 Git tag 或正式 Release。候选以已签不可变 GHCR digest 和真实运行版本验收，现有部署流程不变。


## 8. 配置与实现入口

| 设置 | 位置 | 值 |
|:-----|:-----|:---|
| 合并策略 | 仓库 Settings → General | 项目要求 Allow squash merging only，启用状态以远端为准 |
| master 保护 | 仓库 Settings → Branches / Rulesets | 目标配置见 §3，核对两类远端规则 |
| PR 模板 | `.github/pull_request_template.md` | 自动填充 |
| CI + CD + Release | `.github/workflows/main.yml` | PR 与 master 编译、静态检查和高风险包定向测试；master 发布 edge；SemVer tag 校验全量证据并生成镜像与 draft Release |
| 全量验证 | `.github/workflows/nightly.yml` | 每日 19:00 UTC 或手动触发；实际测试的提交记录在 `nightly-gate` |
| 本地门禁 | `.githooks/pre-push-project` | 默认按影响面执行静态检查、编译与高风险包定向测试；`--full` 及 `make verify` 保留完整本地检查 |

相关文档：[`deployment.md`](../deployment.md)（部署）· [`CHANGELOG.md`](../../CHANGELOG.md)（版本叙事）· `AGENTS.md`（工程规则）；当前状态以 GitHub issues/releases 为准。
