# 档案、农机和技能书

队友档案（`Agent`）定义角色、名称、职责 `duty`、匹配词 `tags`、环境、模型（支持 `<连接>/<模型>` 或 `<适配器>/<模型>`）、人设、技能、MCP、环境变量与外观；环境（`Runtime`）由服务端经 `vibevalley_oar` 探测安装、模型与额度。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 档案、技能库（`Skill`）、环境设置的 `config.json` 原子持久化与每日花费 | 主助手编排（[助手](docs/subsystems/orchestrator.md)）、自研内核与路由（[brain](docs/subsystems/brain.md)、[AI 服务](docs/subsystems/provider.md)） |
| 模板读取、按需安装、更新与本地模板导入（`agent-templates/<id>/`） | 会话启动与并发上限（[帮工](docs/subsystems/session.md)） |
| 环境注册表、后台探测、缓存、派活配置解析（`Agent.resolve`）与可派性预检（`agentProblems`） | 记忆存储（[记性](docs/subsystems/memory.md)）、3D 偶人渲染（[农场的皮](docs/subsystems/farm.md)） |

环境详情页（[RuntimesPage.tsx](apps/mac/ui/features/runtime/RuntimesPage.tsx)）区分缺可执行文件（可填路径）、首次登录（开本机终端）与登录失效，探测出错显示原因。

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/execution/src/profile/{mod,profile,runtime,preset}.rs` | `agent.*`/`skill.*`/`runtime.*` 单门入口、`config.json` 与模板管理、oar 探测与花费、预设与挑档案 |
| `crates/server/src/agent/drive.rs`、`crates/server/assets/agent/{templates,skills,presets.json}` | 派活前解析档案/技能/记忆为会话参数；编译期嵌入的内置模板（顺序见 `templates/index.json`）与自带技能 |

接口见 [capabilities.md](docs/reference/capabilities.md)（`agent.*`/`skill.*`/`runtime.*`）。

## 模型和不变量

- **单门单文件副本事务**：档案、技能与环境设置共用 `config.json`，副本修改并原子落盘后替换内存（删技能同事务清档案引用）。启动遇损坏配置先改名备份为 `config.json.unreadable-<ms>` 再初始化，改名失败拒绝启动。
- **角色、编号与执行模式**：角色固定为 `orchestrator`（默认主助手不可删/改，编号 `O-01`…）与 `worker`（编号 `W-01`…）。`AgentExecutionMode` 分 `managed`（自动 OAR 调度）与 `external`（经 `agent.register`/`vv_agent_register` 幂等登记，可作工单 `owner` 与笔记 `origin`，禁入自动派工队列）。`vv_agent_list` 返回紧凑花名册。跨层统一用 `Actor` 与 `ParticipantId`。
- **挑档案顺序与属性**：依次按点名档案 → 点名环境首个可用档案 → 界面选定档案 → 工单文字命中 `tags` 最多匹配。`duty` 供阅读，`voice` 存 MOSS 音色供频道「听汇报」串行播报。缺省外观按 `id` 哈希确定性补齐，头像优先用 `assets/avatars/avatar-*.png`。
- **自带技能只读、模板按需安装**：自带技能（`builtIn: true`）拒绝改删，档案按 id 引用随版本自动升级。新空间仅装 `orchestrator` 与 `agent.starters`；`agent.template.update` 仅覆写 `duty`/`tags`/人设/`worktree`，保留用户名称、外观、环境与模型。
- **环境清单、预检与防倒退**：默认注册 `claude`、`codex`、ACP（`acp:gemini`/`grok`/`kimi`/`codebuddy`/`opencode`）、SDK（`qwen`/`qoder`）、`vibevalley` 与 `scripted`（`pi` 仅 `VIBEVALLEY_TEST_RUNTIMES=1` 注册；协议与用量见[帮工](docs/subsystems/session.md#一次农机执行怎样复核)）。预检与派活共用规则（唤醒已有会话不重检启停与预算）；探测分配递增代数防旧结果覆盖，经 `/api/v1/live` 推送不进 `SpaceState`。

## 内置模板

内置 14 个模板（`crates/server/assets/agent/templates/`）：`orchestrator`（全能助手）、研发工程 6 个（`fullstack`/`architect`/`frontend`/`backend`/`reviewer`[技能 `reviewer`]/`tester`）、产品与设计 4 个（`designer`[`artifacts`]/`product`[`artifacts`]/`pages`[`pages`,`artifacts`]/`slides`[`slides`]）、调研与内容 3 个（`scout`/`docs`/`collector`[`collector`]）。

## 怎么走

1. **后台探测**：启动最多 4 并发探测，未完返 `checking`，完成经 `LiveEvent` 替换；开机、每 5 min 及每轮结束 20 s 后刷新额度（< 15% 标低额度），花费变动 3 s 内合并推送。
2. **派活解析（`drive.rs`）**：校验环境与选项 → 解析模型（内置默认取 `Use::Orchestrator`，前缀不匹配返 `server.orchestrator.unknownProvider`，外部缺失回退默认并 `Notice`）→ 合并环境变量（档案覆盖环境）交工单板。

## 和谁打交道

- `runtime/session`（`Drivers` 拼参数）、主助手与工具（挑档案）、`LiveState`（推环境与回退提醒）。

## 为什么这样

- **按档案派活而非按环境**：同环境配不同人设/模型/技能成多工种，支持同档案多并发。
- **模板按需装、自带技能按 id 引用**：避免未装环境报错与副本失步；主助手 `orchestrator/skills/` 另行按需加载。
- **探测走 `/api/v1/live`**：避免 token 变动触发全局状态折叠。

## 还没做的

- `codebuddy`/`qwen`/`qoder` 未在本机安装，已装外部 CLI 付费计费与跨版本恢复未在实网账户验收（见[帮工](docs/subsystems/session.md#一次农机执行怎样复核)）；档案 `toolsets` 与 Agent Skills 文件夹按需加载：`#52`。

## 怎么验证

- `crates/server/tests/agent.rs`、`crates/execution/src/profile/preset.rs`、`apps/mac/ui/app/scenarios.test.tsx`。
