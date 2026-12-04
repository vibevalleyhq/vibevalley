# 概念

VibeValley 是单人本机运行的 AI 版 [Linear](https://linear.app)（类似 [Multica](https://github.com/multica-ai/multica)），配备统筹派活的主助手与 Papertrails 纸雕农场皮肤。代码与服务端文档用本篇概念，界面与农场用语见 [用语表](docs/README.md#用语)，各层命名映射见 [concept-map.md](docs/reference/concept-map.md)。

## Host 和 Space

**Host**（`$VIBEVALLEY_HOME`，默认 `~/.vibevalley`）存放跨空间共享的密钥、环境探测、全局角色模板与日志。**Space**（`$VIBEVALLEY_WORK_ROOT`，默认 `~/vibevalley-dev`）是一套独立工作目录，含 `repos/<name>`、`worktrees/<repo>.<issue>` 与 `AGENTS.md`，承载多个 Repo、Issue 与 Note（3+1 原语：`doc`、`base`、`canvas`、`media`）。Issue 可指向 Repo（角色开 worktree 时才切出 Worktree）或不指 Repo（纯调研/文档）。目前状态库仍在 Host 的 `$VIBEVALLEY_HOME/server.db`，切 Space 只切 `repos/` 与 `worktrees/`，按空间隔离见 `#36`。

## 一件活怎么走

1. 用户或主助手创建 **Issue**，选定 **Agent** 与可选 **Repo** 后派活。
2. 服务端开启 **Session（执行会话）**，角色在环境（runtime）上接活；开启 worktree 时在分支 `vibevalley/issue-<号>` 作业，否则在仓库目录作业。并发受上限控制，满员排队。
3. 每次触发（派活、评论、前置子工单完成、定时任务）产生一轮 **Run**，结束时汇报并记录全过程轨迹。
4. 用户核对**改动**后选择**完成**（交付另记：本地合入、PR 合入、提 PR、留分支或无改动）或**取消**（保留分支提交）（[完成和交付](docs/subsystems/issue.md#完成和交付)）。所有交流均在 Discord 结构的**频道**（频道 → 消息 → 话题，每工单一话题）中进行。

## Session 和 oar 会话

**Session（执行会话）**是角色跨多轮、休眠与重启持续存活的执行上下文，用于处理工单或频道对话；底层环境会话仅在代码经 `oar` 导入，文档称「oar 会话」（[Session](docs/subsystems/session.md)）。

## 核心概念表

| 概念 | 代码 | 定义 |
|---|---|---|
| Host / Space | `ServerConfig.home` / `workRoot`、`SpaceState` | 本机共享家目录 / 独立工作空间（含并发上限 6、`repos/`、`worktrees/`） |
| 主助手 / 队友 | `Orchestrator` / `Agent` | 统筹拆单派活的 agent / 可派活角色（环境、模型、人设、技能、MCP） |
| 环境 / 执行器 | `RuntimeInfo` / `Drivers`（[driver.rs](crates/agent/runtime/src/runtime/session/driver.rs)） | 本机编码 agent 程序（oar 驱动）/ 将角色装配为 oar 参数并启会话 |
| 仓库 / 工作树 | `Repo`（`repo.max_sessions`）/ `Workplace` | Git 仓库及并发上限 / `<space>/worktrees/<repo>.<issue>` 检出 |
| 工单 / 父子工单 | `Issue` / `parent`、`blockedBy`、`IssueChildDraft` | 带验收与状态机的任务（可重开）/ 按依赖并行执行、先合父分支再统一验收 |
| 派工关联 / 改动 / 完成 | `Assignment` / `Changes` / `complete`→`done` | 角色责任归属（跨会话保留）/ 分支提交、diff 与冲突 / 结论（交付记 `delivered`） |
| Session / Run / 轨迹 | `Session` / `Run`（`session_run`）/ `SessionEvent` | 持久执行上下文 / 单次触发到汇报（`run/start`–`run/end`）/ `<主体>/<动作>` 事件流 |
| 频道 / 任务话题 | `Channel`（`channel`/`direct`/`thread`） | 默认频道、主助手私聊、消息下话题（`subjectKind: issue`）及外部连接器入口 |
| 笔记 / 定时任务 | `Note`（`doc`/`base`/`canvas`/`media`）/ `Cron` | 24 块文档、多维库、画布与媒体工程 / 定时触发工单的一轮 Run |
| 收件箱 / 记忆 / 技能 | `InboxItem` / `Memory` / `Skill` | 由核心状态现算的待办提醒（[收件箱](docs/subsystems/core.md#收件箱)）/ 角色记忆 / 角色技能 |

## 农场是皮

农场皮肤仅按事件与状态映射画面，不持有业务规则；对应关系见 [农场的皮](docs/subsystems/farm.md)。
