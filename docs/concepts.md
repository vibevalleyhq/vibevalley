# 概念

VibeValley 是单人本机运行的 AI 版 [Linear](https://linear.app)（类似 [Multica](https://github.com/multica-ai/multica)），围绕扁平 **Bot** 协作体、对称双信箱（`inbox` + `outbox`）与像素江南农场皮肤运转。代码与服务端文档用本篇概念，界面与农场用语见 [用语表](README.md#用语)，各层命名映射见 [concept-map.md](reference/concept-map.md)。

## Host 和 Space

**Host**（`$VIBEVALLEY_HOME`，默认 `~/.vibevalley`）存放跨空间共享的密钥、环境探测与日志。**Space**（`$VIBEVALLEY_WORK_ROOT`，默认 `~/vibevalley-dev`）是一套独立工作目录，含 `repos/<name>`、`worktrees/<repo>.<issue>` 与 `AGENTS.md`，承载多个 Repo、Issue 与 Note（3+1 原语：`doc`、`base`、`canvas`、`media`）。Issue 可指向 Repo（需要隔离时切出 Worktree）或不指 Repo（纯调研/文档）。状态库位于 Host 的 `$VIBEVALLEY_HOME/server.db`，切 Space 只切 `repos/` 与 `worktrees/`。

## 一件活怎么走

1. 用户或 Bot 创建 **Issue**，选定拥有者 **Bot** 与可选 **Repo** 后通过 `outbox`（`issue.assigned`）投入目标 Bot 的 **Inbox**。
2. 服务端开启或复用 **Session（执行会话）**（`owner_type` 为 `project`、`issue` 或 `channel`），Bot 在环境（runtime）上接活；开启 worktree 时在分支 `vibevalley/issue-<号>` 作业。并发受上限控制，满员排队。
3. 每次触发（派活、评论、前置子工单完成、定时任务）产生一次唤醒，结束时汇报并记录全过程轨迹；后台巡检由可开关的内置定时任务 `cron_patrol` 承担（默认关闭，静默 `HEARTBEAT_OK` 仅结算 `inbox` 不刷屏）。
4. 用户核对**改动**后选**完成**（交付另记合入/PR/留分支）或**取消**（保留分支提交，[工单](subsystems/issue.md)）；交流统一走**频道**（`channel_participant` 同席人类与 Bot，Bot 按 `reply_policy`：`auto` / `mention` / `mute` 响应）。

## Session 和 oar 会话

**Session（执行会话）**是 Bot 跨多轮、休眠与重启持续存活的执行上下文，用于处理项目、工单或频道对话；底层环境会话经 `pkg/oar` 驱动，文档称「oar 会话」（[Session](subsystems/session.md)）。

## 核心概念表

| 概念 | 代码 | 定义 |
|---|---|---|
| Host / Space | `Config.Home` / `WorkRoot`、6 路切片 `SliceBundle` | 本机共享家目录 / 独立工作空间（含并发上限 6、`repos/`、`worktrees/`） |
| Bot | `bot` 表、`ActorKindBot`、`CallerBot` | 扁平对等的 AI 协作者（10 列精简档案：名称、头像、环境、模型、思考、提示词、技能、启停） |
| 环境 / 执行器 | `RuntimeInfo` / `pkg/oar` | 本机编码 agent 程序（oar 驱动）/ 将 Bot 装配为 oar 参数并启会话 |
| 逻辑项目 / 代码库 | `Project` / `Repository`（原简称 `Repo`） | `Project` 是纯逻辑工作区容器（零磁盘 IO，关联 `0..N` 个 `Repository`）；`Repository` 是可选的 Git/目录载体 |
| 工单 / 父子工单 | `Issue` / `parent`、`blockedBy`、`IssueChildDraft` | 带验收与状态机的任务（可重开）/ 按依赖并行执行、先合父分支再统一验收 |
| 派工关联 / 改动 / 完成 | `Assignment` / `Changes` / `complete`→`done` | 责任归属（跨会话保留）/ 分支提交、diff 与冲突 / 结论（交付记 `delivered`） |
| Session / 轨迹 | `Session` / `SessionEvent` | 持久执行上下文（`owner_type`：`project`/`issue`/`channel`）/ `<主体>/<动作>` 事件流 |
| 频道 / 参与方 | `Channel`（`channel`/`direct`/`thread`）/ `channel_participant` | 默认频道、私聊、话题及微信 iLink 入口；同席人类与 Bot（`reply_policy`） |
| 双信箱（Inbox / Outbox） | `inbox` / `outbox` | 统一入站信箱（用户通知与 Bot 串行工作队列）/ 统一出站发件箱（跨域事件与外部 IM 投递） |
| 笔记 / 定时任务 | `Note`（`doc`/`base`/`canvas`/`media`）/ `Cron` | 结构化文档、多维库、画布与媒体工程 / 定时触发与默认关闭的内置 `cron_patrol` 巡检 |
| 记忆 / 技能 | `Memory` / `Skill` | SQLite 内置 `memory` 表（FTS5 检索）/ 只读发现的技能清单 |

## 农场是皮

农场皮肤仅按事件与状态映射画面，不持有业务规则；对应关系见 [农场的皮](subsystems/farm.md)。
