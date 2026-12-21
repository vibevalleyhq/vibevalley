# 概念在各层的名字

一个概念在每一层叫什么：从农场里看到的，到界面、协议、HTTP、服务端、存储，最后到 `pkg/oar`。概念定义以 [concepts.md](../concepts.md) 为单一真源，叫法与禁用词见 [用语表](../README.md#用语)。分层和存盘见 [架构](../architecture.md#分层) 与 [存了什么](../architecture.md#存了什么)，Session、Run 和 oar 会话见 [执行会话](../subsystems/session.md)。

本页只索引 [concepts.md](../concepts.md) 中的一级概念在各层的名字，不重复解释概念含义，也不列附属子字段。完整接口和权限见 [能力表](capabilities.md)。

## 看得见的几层

农场、桌面界面、协议和代表 HTTP 入口的对照：

| 概念 | 农场里 | 桌面页面（`gui/pages/`） | 协议（`internal/protocol/`） | HTTP |
|---|---|---|---|---|
| Host | — | — | `internal/env`（`$VIBEVALLEY_HOME`，不进协议） | — |
| 空间 | 3D Low-Poly 农场（`pages/farm/` + `gui/engine`） | `/projects` | 6 路切片（`SliceKind` / `SliceBundle`） | `/api/v1/slice/{name}`、`/api/v1/live` |
| 仓库 | 仓库院落 | `pages/projects/` | `RepoSummary`、`RepoActivity`、`RepoLanguages` | `/api/v1/repo/…` |
| 主助手 | 田头的助手 | `pages/channels/` / `pages/agents/` | `SessionsSlice`（`role: "orchestrator"`） | `/api/v1/channel/message/send` |
| 队友、技能 | 小动物、技能书 | `pages/agents/` / `pages/settings/` | `Agent`、`AgentTemplate`、`Skill` | `/api/v1/agent/…`、`/api/v1/skill/…` |
| 环境 | 农具 | `pages/runtimes/` | `RuntimeInfo`、`RuntimeSettings` | `/api/v1/runtime/…` |
| 工单、父子工单 | 图纸桌卡片、一块地 | `pages/board/` | `Issue`（`assignments`、`parent`、`blockedBy`）、`Changes` | `/api/v1/issue/…` |
| 执行会话、一轮 | 地里干活的小动物、一季庄稼 | `pages/projects/` / `pages/board/` / `pages/channels/` | `Session`、`Run`、`SessionEvent` | `/api/v1/session/…`、`/api/v1/issue/run/list` |
| 频道、私聊、工单串 | 田头、频道、工单串 | `pages/channels/` | `Channel`、`ChatMessage`、`Attachment` | `/api/v1/channel/…`、`/api/v1/attachment/…` |
| Note（笔记） | — | `pages/notes/` | `Note`、`DocBlock`、`BaseSheet`、`Suggestion` | `/api/v1/note/…` |
| 记忆 | 记性 | `pages/agents/` | `Memory`、`MemoryList` | `/api/v1/memory/…` |
| 定时任务 | 定时任务 | `pages/channels/` / `pages/board/` | `Cron`（`Issue.cron`） | `/api/v1/cron/…` |

## 服务端以下

服务、存储和 `pkg/oar` 的对照；服务端组合根与扁平 CRUD 位于 `internal/server/`，深域引擎位于 `internal/{agent,note/engine,media,connector,setting}/`，持久化统一经 `internal/store/`，完整存盘见 [架构](../architecture.md#存了什么)。

| 概念 | 服务端 / 深域引擎 | 存储（`internal/store/`） | `pkg/oar` |
|---|---|---|---|
| Host、空间 | `internal/server/{app,services}.go` | `$VIBEVALLEY_HOME`、`$VIBEVALLEY_WORK_ROOT` | — |
| 仓库 | `internal/server/domain_{repo,project}.go` | Space 的 `repos/` 与工单 `worktrees/` | 会话的 `cwd` |
| 主助手 | `internal/agent/` + `internal/server/mcp_gateway.go` | `server.db` + `agent/<id>/` | 运行在 `pkg/agent` Vivian 循环（[Vivian](../subsystems/vivian.md)） |
| 档案、技能 | `internal/agent/` | `server.db`、`assets/server/agent/templates/` | — |
| 环境 | `internal/agent/`（`RuntimePort`） | `settings.json` / `config.json` | `Runtime`、`Registry` |
| 工单、父子工单 | `internal/server/domain_issue*.go` + `orchestration.go` | `server.db`（`issue*`） | — |
| 执行会话、一轮 | `internal/agent/` + `internal/server/orchestration.go` | `server.db`（`session*`、`session_inbox`、`session_event`） | 一个执行会话对应一个 oar `Session`，一轮对应一个 turn |
| 频道、附件 | `internal/server/domain_channel*.go` + `internal/media/storage/` | `server.db`（`channel*`、`attachment`） | 异步投递为会话输入 |
| Note（笔记） | `internal/note/engine/` + `internal/note/` | `server.db`（`note*`）与 `<storage>/note/` | — |
| 记忆 | `internal/agent/` | `server.db`（`memory`） | — |
| 定时任务 | `internal/server/domain_cron.go` + `internal/core/` | `server.db`（`cron`） | — |
| PR 与分支发布 | `internal/server/domain_{issue,repo}.go` | `server.db`（`pull`） | — |

## oar 那一层

oar 是驱动各家编码 agent 的运行时；VibeValley 使用纯 Go 实现 `pkg/oar/`（Claude Code、Codex、ACP、scripted 与内置 `vivian`）。它的术语和 VibeValley 用法对照：

| oar | 是什么 | 我们这边用在哪 |
|---|---|---|
| `Runtime`、`Registry` | 一种编码 agent 程序和它的安装 | 环境的探测和额度 |
| `Session` | 环境原生的一个会话，可续接上轮 | 一个执行会话 |
| turn | 会话里的一轮：prompt 开始到结束/中止/失败 | 执行会话的一轮 `Run` |
| `Event` | 一轮里的文字、思考、工具调用、用量 | 读成事实和轨迹 |
| `prompt`、`steer`、`queue`、`abort` | 往会话送话、插话、排队、叫停 | 带话、叫停 |

详细会话、队友档案与运行机配置见 [执行会话](../subsystems/session.md) 与 [插件网关](../subsystems/plugin.md)。
