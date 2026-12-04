# 档案、农机和技能书

队友档案（`Agent`）定义角色、名称、`duty`、匹配词 `tags`、环境、模型、人设、技能、MCP 与外观；环境（`Runtime`）由服务端经 `vibevalley_oar` 后台探测安装、模型与额度。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 档案、技能库（`Skill`）、环境设置的 `config.json` 原子持久化与每日花费 | 主助手编排（[助手](docs/subsystems/orchestrator.md)）、模型路由（[自研 agent](docs/subsystems/brain.md)、[AI 服务](docs/subsystems/provider.md)） |
| 14 套内置模板按需安装/更新、环境探测缓存、派活参数解析与可派性预检 | 会话执行与并发上限（[帮工](docs/subsystems/session.md)）、记忆存储（[记性](docs/subsystems/memory.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/agent/runtime/src/profile/` | `agent.*`/`skill.*`/`runtime.*` 单门入口、`config.json`、模板管理、oar 探测与挑档案 |
| `crates/server/src/agent/drive.rs`、`crates/server/assets/agent/` | 派活前解析档案/技能/记忆为会话参数；编译期嵌入的内置模板与自带技能 |

接口见 [capabilities.md](docs/reference/capabilities.md)（`agent.*`/`skill.*`/`runtime.*`）。

## 模型和不变量

- **单文件副本事务**：档案、技能与环境设置共用 `config.json`，副本修改并原子落盘后替换内存（删技能同事务清档案引用）；遇损坏先备份为 `config.json.unreadable-<ms>` 再初始化，备份失败拒启动。
- **角色与执行模式**：角色为 `orchestrator`（默认主助手不可删/改）与 `worker`；`AgentExecutionMode` 分 `managed`（自动 OAR 调度）与 `external`（`agent.register` 幂等登记，禁入自动派工队列）。
- **挑档案顺序**：点名档案 → 点名环境首个可用档案 → 界面选定档案 → 工单文字命中 `tags` 最多匹配。
- **自带技能只读、模板按需安装**：自带技能（`builtIn: true`）拒改删，档案按 id 引用随版本自动升级；`agent.template.update` 只更新 `duty`/`tags`/人设/`worktree`，保留用户名称、外观、环境与模型。
- **探测防倒退与独立推流**：默认注册 `claude`/`codex`/ACP/SDK/`vibevalley`（`pi` 仅 `VIBEVALLEY_TEST_RUNTIMES=1` 注册）；探测分配递增代数防旧结果覆盖，经 `/api/v1/live` 推送不进 `SpaceState`。

## 为什么这样

- **按档案派活而非按环境**：同环境配不同人设/模型/技能成多工种，支持同档案多并发。
- **模板按需装 + 探测走 `/api/v1/live`**：避免未装环境报错与 token 变动触发全局切片重算。

## 还没做的

- 档案 `toolsets` 与 Agent Skills 文件夹按需加载：`#52`；部分外部 CLI 实网计费验收。

## 怎么验证

- `cargo test -p vibevalley-server --test agent`、`cargo test -p vibevalley-execution`。
