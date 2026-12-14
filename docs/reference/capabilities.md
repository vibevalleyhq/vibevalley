# 能力表

以 `internal/protocol/endpoints.go` 的 `Endpoints` 与 `Subscriptions`（每个接口的 `Can` 权限列表）为单一真源；接口分层见 [核心状态](../subsystems/core.md)。机器可读 Schema 可通过 `GET /api/v1/schema` 或 `vibevalley-cli schema --format openapi|jsonschema|mcp` 导出。

| 谁 | 是谁 | 从哪个入口 |
|---|---|---|
| 用户 | 用户在运行 VibeValley 的这台电脑上 | MyGo 桌面端、`vibevalley-cli` |
| 连进来的设备 | 经受控远程监听门（`internal/server/gateway/remote.go`）配对的远程设备 | 远程门 Bearer 认证，仅开放标记 `remote` 的接口与流（不放 `/mcp`） |
| 主助手 | 主助手 | 进程内渐进两工具网关（`vv_list_tools` / `vv_call_tool`，`internal/server/mcp_gateway.go`、`internal/server/mcp.go`） |
| 执行会话 | 运行中的执行会话 | 经带本机 Bearer 令牌的 `/mcp` 渐进两工具网关（`vv_list_tools` / `vv_call_tool`）调用 |

`GET /api/v1/slice/{name}`（`name` 为 `board`、`sessions`、`collab`、`inbox`、`ops`、`farm` 六路切片）、`GET /api/v1/live` 与 `GET /api/v1/schema` 不在 POST RPC 表里：用户和连进来的设备都能读；`/slice/{name}` 带 `Accept: application/json` 或 `?once=1` 返回当前 JSON 快照，否则为支持 `Last-Event-ID` / `?after=<seq>` 续读的 SSE。

## agent

角色与技能：Agent 配置、模板与技能

| 操作 | 做什么 | 路径（POST） | 用户 | 连进来的设备 | 主助手 | 执行会话 |
|---|---|---|---|---|---|---|
| `agent.list` | 列出 agent 列表 | `/api/v1/agent/list` | ✓ | ✓ |   |   |
| `agent.validate` | The issues of each profile as it would be dispatched now; a draft not saved yet too. | `/api/v1/agent/validate` | ✓ | ✓ |   |   |
| `agent.create` | Create allocates an identity; callers with an existing identity use save. | `/api/v1/agent/create` | ✓ |   |   |   |
| `agent.update` | 更新 agent | `/api/v1/agent/update` | ✓ |   |   |   |
| `agent.register` | Idempotently register or update an external coding agent teammate with a W-XX code. | `/api/v1/agent/register` | ✓ | ✓ |   |   |
| `agent.delete` | 删除 agent | `/api/v1/agent/delete` | ✓ |   |   |   |
| `agent.previewDelete` | What delete would do, refused as it would be; nothing changes. | `/api/v1/agent/previewDelete` | ✓ |   |   |   |
| `agent.template.list` | The templates a profile can be installed from: the built-in ones, then those added on this machine. | `/api/v1/agent/template/list` | ✓ | ✓ |   |   |
| `agent.template.install` | A new profile from a template; installing one again makes another. | `/api/v1/agent/template/install` | ✓ |   |   |   |
| `agent.template.update` | A profile made again from its template's version now. | `/api/v1/agent/template/update` | ✓ |   |   |   |
| `agent.template.add` | A template folder on this machine copied in beside the built-in ones; nothing is installed. | `/api/v1/agent/template/add` | ✓ |   |   |   |
| `agent.template.delete` | An added template gone; the profiles installed from it stay. | `/api/v1/agent/template/delete` | ✓ |   |   |   |
| `skill.list` | 列出 skill 列表 | `/api/v1/skill/list` | ✓ | ✓ |   |   |
| `skill.create` | Create allocates an identity; callers with an existing identity use save. | `/api/v1/skill/create` | ✓ |   |   |   |
| `skill.update` | 更新 skill | `/api/v1/skill/update` | ✓ |   |   |   |
| `skill.delete` | 删除 skill | `/api/v1/skill/delete` | ✓ |   |   |   |

## runtime

引擎：机器上的编码 agent 与 MCP 宿主

| 操作 | 做什么 | 路径（POST） | 用户 | 连进来的设备 | 主助手 | 执行会话 |
|---|---|---|---|---|---|---|
| `runtime.list` | 列出 runtime 列表 | `/api/v1/runtime/list` | ✓ | ✓ |   |   |
| `runtime.refresh` | 执行 runtime.refresh 操作 | `/api/v1/runtime/refresh` | ✓ | ✓ |   |   |
| `runtime.setting.update` | 更新 runtime.setting | `/api/v1/runtime/setting/update` | ✓ |   |   |   |
| `runtime.mcp.list` | 列出 runtime.mcp 列表 | `/api/v1/runtime/mcp/list` | ✓ | ✓ |   |   |
| `runtime.mcp.install` | 安装 runtime.mcp | `/api/v1/runtime/mcp/install` | ✓ |   |   |   |
| `runtime.mcp.uninstall` | 卸载 runtime.mcp | `/api/v1/runtime/mcp/uninstall` | ✓ |   |   |   |
| `runtime.mcpServer.list` | 列出 runtime.mcpServer 列表 | `/api/v1/runtime/mcpServer/list` | ✓ | ✓ |   |   |
| `runtime.mcpServer.save` | 保存 runtime.mcpServer 配置 | `/api/v1/runtime/mcpServer/save` | ✓ |   |   |   |
| `runtime.mcpServer.toggle` | 切换 runtime.mcpServer 启用状态 | `/api/v1/runtime/mcpServer/toggle` | ✓ |   |   |   |
| `runtime.mcpServer.remove` | 删除 runtime.mcpServer | `/api/v1/runtime/mcpServer/remove` | ✓ |   |   |   |

## memory

角色的记忆

| 操作 | 做什么 | 路径（POST） | 用户 | 连进来的设备 | 主助手 | 执行会话 |
|---|---|---|---|---|---|---|
| `memory.list` | An agent's memories from the database and its configured sources. | `/api/v1/memory/list` | ✓ | ✓ |   |   |
| `memory.recall` | What the agent would recall for this repo and input. | `/api/v1/memory/recall` | ✓ | ✓ |   |   |
| `memory.create` | 创建 memory | `/api/v1/memory/create` | ✓ | ✓ | ✓ | ✓ |
| `memory.search` | Memories whose words match, from every source the agent has; none named is every profile's. | `/api/v1/memory/search` | ✓ | ✓ | ✓ | ✓ |
| `memory.delete` | 删除 memory | `/api/v1/memory/delete` | ✓ | ✓ |   |   |
| `memory.previewDelete` | What delete would do, refused as it would be; nothing changes. | `/api/v1/memory/previewDelete` | ✓ | ✓ |   |   |

## repo

仓库：工作区下的 git 仓库与 GitHub 状态

| 操作 | 做什么 | 路径（POST） | 用户 | 连进来的设备 | 主助手 | 执行会话 |
|---|---|---|---|---|---|---|
| `repo.pr.submit` | 执行 repo.pr.submit 操作 | `/api/v1/repo/pr/submit` | ✓ |   |   |   |
| `github.get` | 获取单个 github 详情 | `/api/v1/github/get` | ✓ | ✓ |   |   |
| `github.refresh` | 执行 github.refresh 操作 | `/api/v1/github/refresh` | ✓ | ✓ |   |   |
| `repo.list` | 列出 repo 列表 | `/api/v1/repo/list` | ✓ | ✓ | ✓ |   |
| `repo.validate` | The first thing Create would refuse in this repo, without making it. | `/api/v1/repo/validate` | ✓ | ✓ |   |   |
| `repo.create` | 创建 repo | `/api/v1/repo/create` | ✓ | ✓ |   |   |
| `repo.mount` | 执行 repo.mount 操作 | `/api/v1/repo/mount` | ✓ |   |   |   |
| `repo.unmount` | 执行 repo.unmount 操作 | `/api/v1/repo/unmount` | ✓ | ✓ |   |   |
| `repo.language.list` | 列出 repo.language 列表 | `/api/v1/repo/language/list` | ✓ | ✓ |   |   |
| `repo.template.list` | 列出 repo.template 列表 | `/api/v1/repo/template/list` | ✓ | ✓ |   |   |
| `repo.activity.get` | 获取单个 repo.activity 详情 | `/api/v1/repo/activity/get` | ✓ | ✓ |   |   |

## session

执行会话：运行中的 agent 工作会话

| 操作 | 做什么 | 路径（POST） | 用户 | 连进来的设备 | 主助手 | 执行会话 |
|---|---|---|---|---|---|---|
| `session.stop` | Stops a session's turn; it stays, and a comment starts the next. | `/api/v1/session/stop` | ✓ | ✓ | ✓ |   |
| `session.list` | 列出 session 列表 | `/api/v1/session/list` | ✓ | ✓ | ✓ | ✓ |
| `session.get` | 获取单个 session 详情 | `/api/v1/session/get` | ✓ | ✓ |   |   |
| `session.event.list` | Its log, oldest first. `run` narrows to one run; cursor fields page history. | `/api/v1/session/event/list` | ✓ | ✓ |   |   |
| `session.openWorkspace` | 执行 session.openWorkspace 操作 | `/api/v1/session/openWorkspace` | ✓ | ✓ |   |   |
| `session.closeWorkspace` | Closes a direct workspace chat session, aborting any running turn without touching the project directory. | `/api/v1/session/closeWorkspace` | ✓ | ✓ |   |   |
| `session.send` | Starts a turn when idle; steers the current turn when working. | `/api/v1/session/send` | ✓ | ✓ |   |   |
| `session.respondPermission` | 执行 session.respondPermission 操作 | `/api/v1/session/respondPermission` | ✓ | ✓ |   |   |
| `session.respondInteraction` | 执行 session.respondInteraction 操作 | `/api/v1/session/respondInteraction` | ✓ | ✓ |   |   |
| `session.setConfig` | 执行 session.setConfig 操作 | `/api/v1/session/setConfig` | ✓ | ✓ |   |   |
| `session.childTranscript` | 执行 session.childTranscript 操作 | `/api/v1/session/childTranscript` | ✓ | ✓ |   |   |
| `session.compact` | Manually triggers context compaction for a durable or runtime session. | `/api/v1/session/compact` | ✓ | ✓ |   |   |
| `session.runCode` | Executes a durable CodeMode JavaScript script in the session's tool context. | `/api/v1/session/runCode` | ✓ | ✓ |   |   |
| `session.eval.create` | Saves the turn begun at a step of a session's log as an eval case with expected behavior. | `/api/v1/session/eval/create` | ✓ | ✓ |   |   |
| `session.approval.list` | Lists pending durable tool approvals for a session. | `/api/v1/session/approval/list` | ✓ |   |   |   |
| `session.approval.resolve` | Approves or rejects a pending durable tool approval for a session. | `/api/v1/session/approval/resolve` | ✓ |   |   |   |

## issue

工单：看板任务、评论、评审与拆解

| 操作 | 做什么 | 路径（POST） | 用户 | 连进来的设备 | 主助手 | 执行会话 |
|---|---|---|---|---|---|---|
| `issue.conversation.get` | 获取单个 issue.conversation 详情 | `/api/v1/issue/conversation/get` | ✓ | ✓ |   |   |
| `issue.github.list` | The GitHub pull requests and issues an issue delivered or mentions, as cards; fields GitHub could not answer stay empty. | `/api/v1/issue/github/list` | ✓ | ✓ |   |   |
| `issue.comment.list` | Lists standalone comments attached directly to an issue, oldest first. | `/api/v1/issue/comment/list` | ✓ | ✓ | ✓ | ✓ |
| `issue.comment.create` | To the issue's newest session, as the user: a comment is on the issue, not on one step. A closed issue is refused: reopen it. | `/api/v1/issue/comment/create` | ✓ | ✓ | ✓ |   |
| `issue.comment.delete` | Deletes a standalone comment belonging to an issue. | `/api/v1/issue/comment/delete` | ✓ | ✓ | ✓ |   |
| `issue.diff.get` | 获取单个 issue.diff 详情 | `/api/v1/issue/diff/get` | ✓ | ✓ | ✓ |   |
| `issue.history.list` | One joined read of issues and their real sessions, including explicit missing records. | `/api/v1/issue/history/list` | ✓ | ✓ |   |   |
| `issue.list` | The open issues by default, the newest first; the filter narrows them. | `/api/v1/issue/list` | ✓ | ✓ | ✓ |   |
| `issue.review` | A verdict on what was handed back; a pass only makes it ready, completing it is issue.status.update to done. | `/api/v1/issue/review` | ✓ | ✓ | ✓ |   |
| `issue.split` | The issue becomes a parent issue and the split's issues its children, started at once. | `/api/v1/issue/split` | ✓ | ✓ |   | ✓ |
| `issue.get` | 获取单个 issue 详情 | `/api/v1/issue/get` | ✓ | ✓ | ✓ |   |
| `issue.run.list` | 列出 issue.run 列表 | `/api/v1/issue/run/list` | ✓ | ✓ |   |   |
| `issue.timeline.get` | The issue's milestones, newest first, and what all its runs cost. | `/api/v1/issue/timeline/get` | ✓ | ✓ |   |   |
| `issue.create` | 创建 issue | `/api/v1/issue/create` | ✓ | ✓ | ✓ |   |
| `issue.update` | 更新 issue | `/api/v1/issue/update` | ✓ | ✓ | ✓ |   |
| `issue.evidence.attach` | An image on the before or after side of a compare pair in one acceptance table row; returns the row's pairs. | `/api/v1/issue/evidence/attach` | ✓ | ✓ | ✓ | ✓ |
| `issue.delete` | 删除 issue | `/api/v1/issue/delete` | ✓ | ✓ |   |   |
| `issue.previewDelete` | What issue.delete would do, refused as it would be; nothing changes. | `/api/v1/issue/previewDelete` | ✓ | ✓ |   |   |
| `issue.status.update` | Moving an issue is what it does, by where it stands: todo sends it out (or waits for room), or back from review is another round (the words are the findings. | `/api/v1/issue/status/update` | ✓ | ✓ | ✓ |   |
| `issue.status.previewUpdate` | What issue.status.update would do with the same body, refused as it would be; nothing changes. | `/api/v1/issue/status/previewUpdate` | ✓ | ✓ | ✓ |   |
| `issue.refine` | A session reads the code and writes the backlog issue to the issue's format (title, description, acceptance standards), then leaves. | `/api/v1/issue/refine` | ✓ | ✓ | ✓ |   |
| `issue.retro.get` | Deterministic issue cycle-time and retro analytics for a time window. | `/api/v1/issue/retro/get` | ✓ | ✓ | ✓ |   |
| `issue.digest.get` | Three-part morning digest combining overnight progress, repo health, and confirmable backlog triage. | `/api/v1/issue/digest/get` | ✓ | ✓ | ✓ |   |
| `issue.triage.list` | Pending backlog triage suggestions awaiting explicit user confirmation. | `/api/v1/issue/triage/list` | ✓ | ✓ | ✓ |   |
| `issue.triage.suggest` | Proposes a non-destructive triage suggestion for a backlog issue without overwriting its fields. | `/api/v1/issue/triage/suggest` | ✓ | ✓ | ✓ |   |
| `issue.triage.confirm` | Applies a pending backlog triage suggestion after explicit user click/confirmation. | `/api/v1/issue/triage/confirm` | ✓ | ✓ |   |   |
| `issue.triage.dismiss` | Dismisses a pending backlog triage suggestion without modifying the issue. | `/api/v1/issue/triage/dismiss` | ✓ | ✓ |   |   |

## cron

定时任务：按计划触发的频道与工单任务

| 操作 | 做什么 | 路径（POST） | 用户 | 连进来的设备 | 主助手 | 执行会话 |
|---|---|---|---|---|---|---|
| `cron.create` | 创建 cron | `/api/v1/cron/create` | ✓ | ✓ | ✓ |   |
| `cron.list` | 列出 cron 列表 | `/api/v1/cron/list` | ✓ | ✓ | ✓ |   |
| `cron.update` | Only what the body gives changes. | `/api/v1/cron/update` | ✓ | ✓ |   |   |
| `cron.delete` | 删除 cron | `/api/v1/cron/delete` | ✓ | ✓ | ✓ |   |
| `cron.previewDelete` | What delete would do, refused as it would be; nothing changes. | `/api/v1/cron/previewDelete` | ✓ | ✓ | ✓ |   |

## channel

频道：团队协作频道、话题、消息与提醒

| 操作 | 做什么 | 路径（POST） | 用户 | 连进来的设备 | 主助手 | 执行会话 |
|---|---|---|---|---|---|---|
| `channel.message.send` | 执行 channel.message.send 操作 | `/api/v1/channel/message/send` | ✓ | ✓ |   | ✓ |
| `channel.create` | 创建 channel | `/api/v1/channel/create` | ✓ | ✓ | ✓ |   |
| `channel.update` | 更新 channel | `/api/v1/channel/update` | ✓ | ✓ | ✓ |   |
| `channel.message.list` | What deleteTask would do, refused as it would be; nothing changes. | `/api/v1/channel/message/list` | ✓ | ✓ | ✓ | ✓ |
| `channel.markRead` | 执行 channel.markRead 操作 | `/api/v1/channel/markRead` | ✓ | ✓ |   |   |
| `channel.message.update` | The user's own words, changed; nobody is told again. | `/api/v1/channel/message/update` | ✓ | ✓ |   |   |
| `channel.message.delete` | Any message: its words go, its number stays, and what it still had to hand is dropped. | `/api/v1/channel/message/delete` | ✓ | ✓ |   |   |
| `channel.message.previewDelete` | What channel.message.delete would do, refused as it would be; nothing changes. | `/api/v1/channel/message/previewDelete` | ✓ | ✓ |   |   |
| `channel.message.search` | 执行 channel.message.search 操作 | `/api/v1/channel/message/search` | ✓ | ✓ |   |   |
| `channel.reaction.set` | The user's reaction on or off; as it already is, nothing changes. | `/api/v1/channel/reaction/set` | ✓ | ✓ |   |   |
| `channel.pin.set` | The message pinned or not; as it already is, nothing changes. | `/api/v1/channel/pin/set` | ✓ | ✓ |   |   |
| `channel.pin.list` | A channel's pinned messages, newest pinned first. | `/api/v1/channel/pin/list` | ✓ | ✓ |   |   |
| `channel.thread.create` | The thread under a message, made if it has none: its id. requestKey: as IssueRequest's. | `/api/v1/channel/thread/create` | ✓ | ✓ |   |   |
| `channel.archive.set` | Out of the sidebar and the thread lists (on), or back. its messages and address stay. | `/api/v1/channel/archive/set` | ✓ | ✓ |   |   |
| `channel.delete` | A channel nothing points at any more, with its threads and messages. | `/api/v1/channel/delete` | ✓ | ✓ |   |   |
| `channel.previewDelete` | What channel.delete would do, refused as it would be; nothing changes. | `/api/v1/channel/previewDelete` | ✓ | ✓ |   |   |
| `channel.direct.create` | The user's direct channel with a helper profile (or another participant), made if there is none: its id. | `/api/v1/channel/direct/create` | ✓ | ✓ |   |   |
| `channel.notify.set` | 设置 channel.notify | `/api/v1/channel/notify/set` | ✓ | ✓ |   |   |
| `channel.markUnread` | The user's read moved back to just before this message. | `/api/v1/channel/markUnread` | ✓ | ✓ |   |   |
| `channel.list` | Every channel and direct channel, the default first. | `/api/v1/channel/list` | ✓ | ✓ | ✓ |   |
| `channel.unread.list` | The places the caller has not read all of, the newest first. | `/api/v1/channel/unread/list` | ✓ | ✓ |   | ✓ |
| `channel.member.add` | 执行 channel.member.add 操作 | `/api/v1/channel/member/add` | ✓ | ✓ |   |   |
| `channel.member.remove` | 删除 channel.member | `/api/v1/channel/member/remove` | ✓ | ✓ |   |   |

## connector

外部连接器：微信等外部消息网关接入

| 操作 | 做什么 | 路径（POST） | 用户 | 连进来的设备 | 主助手 | 执行会话 |
|---|---|---|---|---|---|---|
| `connector.login` | 执行 connector.login 操作 | `/api/v1/connector/login` | ✓ |   |   |   |
| `connector.verify` | 执行 connector.verify 操作 | `/api/v1/connector/verify` | ✓ |   |   |   |
| `connector.logout` | 执行 connector.logout 操作 | `/api/v1/connector/logout` | ✓ |   |   |   |
| `connector.channel.set` | 设置 connector.channel | `/api/v1/connector/channel/set` | ✓ |   |   |   |
| `connector.outbox.clear` | 清空 connector.outbox | `/api/v1/connector/outbox/clear` | ✓ |   |   |   |

## media

媒体工作流：媒体任务与输入资源管理

| 操作 | 做什么 | 路径（POST） | 用户 | 连进来的设备 | 主助手 | 执行会话 |
|---|---|---|---|---|---|---|
| `media.dialogue.create` | 创建 media.dialogue | `/api/v1/media/dialogue/create` | ✓ |   | ✓ |   |
| `media.voiceDesign.create` | 创建 media.voiceDesign | `/api/v1/media/voiceDesign/create` | ✓ |   | ✓ |   |
| `media.clone.create` | 创建 media.clone | `/api/v1/media/clone/create` | ✓ |   |   |   |
| `media.transcription.create` | 创建 media.transcription | `/api/v1/media/transcription/create` | ✓ |   |   |   |
| `media.audio.resume` | 执行 media.audio.resume 操作 | `/api/v1/media/audio/resume` | ✓ |   |   |   |
| `media.audio.previewCleanup` | 执行 media.audio.previewCleanup 操作 | `/api/v1/media/audio/previewCleanup` | ✓ |   |   |   |
| `media.audio.cleanup` | 执行 media.audio.cleanup 操作 | `/api/v1/media/audio/cleanup` | ✓ |   |   |   |
| `media.input.create` | 创建 media.input | `/api/v1/media/input/create` | ✓ |   |   |   |
| `media.input.adopt` | A kept attachment (a library item) taken as an input, checked as an upload is. | `/api/v1/media/input/adopt` | ✓ |   |   |   |
| `media.input.list` | 列出 media.input 列表 | `/api/v1/media/input/list` | ✓ |   |   |   |
| `media.input.delete` | 删除 media.input | `/api/v1/media/input/delete` | ✓ |   |   |   |
| `media.input.previewDelete` | 执行 media.input.previewDelete 操作 | `/api/v1/media/input/previewDelete` | ✓ |   |   |   |
| `media.image.create` | 创建 media.image | `/api/v1/media/image/create` | ✓ |   | ✓ | ✓ |
| `media.understanding.create` | 创建 media.understanding | `/api/v1/media/understanding/create` | ✓ |   |   |   |
| `media.understanding.authorize` | 执行 media.understanding.authorize 操作 | `/api/v1/media/understanding/authorize` | ✓ |   |   |   |
| `media.understanding.start` | 执行 media.understanding.start 操作 | `/api/v1/media/understanding/start` |   |   | ✓ |   |
| `media.speech.create` | 创建 media.speech | `/api/v1/media/speech/create` | ✓ |   | ✓ |   |
| `media.speech.resume` | 执行 media.speech.resume 操作 | `/api/v1/media/speech/resume` | ✓ |   |   |   |
| `media.understanding.cleanup` | 执行 media.understanding.cleanup 操作 | `/api/v1/media/understanding/cleanup` | ✓ |   |   |   |
| `media.job.get` | 获取单个 media.job 详情 | `/api/v1/media/job/get` | ✓ |   | ✓ | ✓ |
| `media.job.cancel` | 执行 media.job.cancel 操作 | `/api/v1/media/job/cancel` | ✓ |   | ✓ | ✓ |
| `media.job.previewRelease` | 执行 media.job.previewRelease 操作 | `/api/v1/media/job/previewRelease` | ✓ |   |   |   |
| `media.job.release` | 执行 media.job.release 操作 | `/api/v1/media/job/release` | ✓ |   |   |   |
| `media.job.download` | 执行 media.job.download 操作 | `/api/v1/media/job/download` | ✓ |   | ✓ | ✓ |
| `media.job.list` | 列出 media.job 列表 | `/api/v1/media/job/list` | ✓ |   | ✓ | ✓ |
| `library.item.list` | Newest first. | `/api/v1/library/item/list` | ✓ | ✓ | ✓ | ✓ |
| `library.item.add` | 执行 library.item.add 操作 | `/api/v1/library/item/add` | ✓ | ✓ | ✓ | ✓ |
| `library.item.delete` | Only the item goes: a message that has the file still opens it. | `/api/v1/library/item/delete` | ✓ | ✓ |   |   |
| `library.item.previewDelete` | 执行 library.item.previewDelete 操作 | `/api/v1/library/item/previewDelete` | ✓ | ✓ |   |   |

## voice

语音通话：实时语音交互与状态控制

| 操作 | 做什么 | 路径（POST） | 用户 | 连进来的设备 | 主助手 | 执行会话 |
|---|---|---|---|---|---|---|
| `voice.moss.verify` | Whether MOSS Live takes the key: a session is attached and closed again, nothing is said. | `/api/v1/voice/moss/verify` | ✓ |   |   |   |
| `voice.call.start` | Starts a full-duplex MOSS-Live-1.1 voice call coupled with Vivian Browser/Computer Use delegation. | `/api/v1/voice/call/start` | ✓ |   |   |   |
| `voice.call.stop` | Terminates the active MOSS-Live-1.1 voice call and cancels any in-flight delegated action. | `/api/v1/voice/call/stop` | ✓ |   |   |   |
| `voice.call.mute` | Toggles microphone mute on the active MOSS-Live-1.1 voice call. | `/api/v1/voice/call/mute` | ✓ |   |   |   |
| `voice.call.say` | Injects typed user text into the active MOSS-Live-1.1 voice call. | `/api/v1/voice/call/say` | ✓ |   |   |   |
| `voice.call.state` | Returns the current MOSS-Live-1.1 voice call state snapshot. | `/api/v1/voice/call/state` | ✓ | ✓ | ✓ | ✓ |

## note

笔记：块文档、多维表、白板与媒体批注

| 操作 | 做什么 | 路径（POST） | 用户 | 连进来的设备 | 主助手 | 执行会话 |
|---|---|---|---|---|---|---|
| `note.list` | Notes filtered by channel, issue, noteType, or parentId, newest first. | `/api/v1/note/list` | ✓ | ✓ | ✓ | ✓ |
| `note.get` | 获取单个 note 详情 | `/api/v1/note/get` | ✓ | ✓ | ✓ | ✓ |
| `note.content.get` | Reads the note's primary entry file content (optionally at a historical immutable snapshot version). | `/api/v1/note/content/get` | ✓ | ✓ | ✓ | ✓ |
| `note.create` | Creates a new directory-backed note seeded with starter files for its `noteType`. | `/api/v1/note/create` | ✓ | ✓ | ✓ | ✓ |
| `note.version.create` | Cuts a new immutable directory snapshot version over the latest state. | `/api/v1/note/version/create` | ✓ | ✓ | ✓ | ✓ |
| `note.update` | Updates a note's title, parent, sort order, or linked issue. | `/api/v1/note/update` | ✓ | ✓ |   |   |
| `note.delete` | 删除 note | `/api/v1/note/delete` | ✓ | ✓ |   |   |
| `note.previewDelete` | 执行 note.previewDelete 操作 | `/api/v1/note/previewDelete` | ✓ | ✓ |   |   |
| `note.tree.move` | Moves a note within the page tree hierarchy (enforcing cycle protection). | `/api/v1/note/tree/move` | ✓ | ✓ | ✓ | ✓ |
| `note.link.list` | Lists outgoing `[[note:...]]`/`[[issue:...]]` links and backlinks for an entity. | `/api/v1/note/link/list` | ✓ | ✓ | ✓ | ✓ |
| `entity.link.list` | Lists outgoing and incoming canonical `entity_link` edges for any entity. | `/api/v1/entity/link/list` | ✓ | ✓ | ✓ | ✓ |
| `entity.link.upsert` | Explicitly creates or updates a canonical cross-system link edge. | `/api/v1/entity/link/upsert` | ✓ | ✓ | ✓ | ✓ |
| `entity.link.delete` | Deletes a cross-system link edge (normalizing symmetric kinds automatically). | `/api/v1/entity/link/delete` | ✓ | ✓ | ✓ | ✓ |
| `note.doc.view` | Projects a `doc` note's blocks, slide count, word count, and extracted links. | `/api/v1/note/doc/view` | ✓ | ✓ | ✓ | ✓ |
| `note.doc.appendBlock` | Appends a DocBlock to a `doc` note cleanly via Loro CRDT. | `/api/v1/note/doc/appendBlock` | ✓ | ✓ | ✓ | ✓ |
| `note.doc.applyOps` | Applies incremental `DocMutationOp`s to a `doc` note cleanly via Loro CRDT. | `/api/v1/note/doc/applyOps` | ✓ | ✓ | ✓ | ✓ |
| `note.canvas.allocateFrame` | Allocates a non-overlapping Frame (`container`) region on a `canvas` whiteboard and broadcasts live agent presence. | `/api/v1/note/canvas/allocateFrame` | ✓ | ✓ | ✓ | ✓ |
| `note.canvas.drawFlowchart` | Draws an auto-laid-out flowchart (nodes + labeled arrows) inside a target Frame in one atomic CRDT commit. | `/api/v1/note/canvas/drawFlowchart` | ✓ | ✓ | ✓ | ✓ |
| `note.canvas.addSticky` | Posts a categorized sticky note (`topic`, `decision`, `risk`, `todo`) into a Frame or next to a target element. | `/api/v1/note/canvas/addSticky` | ✓ | ✓ | ✓ | ✓ |
| `note.canvas.pinImage` | Pins a generated or local image card into a Frame or next to a target element on a `canvas` whiteboard. | `/api/v1/note/canvas/pinImage` | ✓ | ✓ | ✓ | ✓ |
| `note.canvas.applyTemplate` | Applies a curated 4-zone meeting template (`apply`) or reorganizes existing board elements into it (`organize`). | `/api/v1/note/canvas/applyTemplate` | ✓ | ✓ | ✓ | ✓ |
| `note.canvas.meetingWrapUp` | Archives a collaborative whiteboard into a structured meeting minutes Doc and optionally batch-creates Issues from `todo` stickies. | `/api/v1/note/canvas/meetingWrapUp` | ✓ | ✓ | ✓ | ✓ |
| `note.canvas.patch` | Applies element-level Loro CRDT patches (upsert/delete elements or update meta) to a `canvas` whiteboard without clobbering concurrent peers. | `/api/v1/note/canvas/patch` | ✓ | ✓ | ✓ | ✓ |
| `note.base.view` | Projects a filtered, sorted, grouped, and summarized Multi-Dimensional Base sheet. | `/api/v1/note/base/view` | ✓ | ✓ | ✓ | ✓ |
| `note.base.upsertRow` | Inserts or updates a row in a `base` note sheet. | `/api/v1/note/base/upsertRow` | ✓ | ✓ | ✓ | ✓ |
| `note.base.create` | Creates a Base note with template, decoration, sheets, and backing row pages. | `/api/v1/note/base/create` | ✓ | ✓ | ✓ | ✓ |
| `note.base.mutateColumn` | Mutates Base sheet columns and schema constraints atomically. | `/api/v1/note/base/mutateColumn` | ✓ | ✓ | ✓ | ✓ |
| `note.base.mutateView` | Mutates Base sheet views, filters, sorts, gallery config, or decoration. | `/api/v1/note/base/mutateView` | ✓ | ✓ | ✓ | ✓ |
| `note.base.mutateRow` | Mutates Base rows (upsert, delete, reorder) with schema validation and Row=Page lifecycle. | `/api/v1/note/base/mutateRow` | ✓ | ✓ | ✓ | ✓ |
| `note.base.runAgentColumn` | Runs an Agent Action column across selected or pending rows of a `base` note sheet. | `/api/v1/note/base/runAgentColumn` | ✓ | ✓ | ✓ |   |
| `note.annotation.upsert` | Upserts a non-destructive `MediaAnnotation` on a `doc` media/compare block or `media` note and optionally syncs its linked `base` row. | `/api/v1/note/annotation/upsert` | ✓ | ✓ | ✓ | ✓ |
| `note.annotation.delete` | Deletes a non-destructive `MediaAnnotation` from a `doc` media/compare block or `media` note. | `/api/v1/note/annotation/delete` | ✓ | ✓ | ✓ | ✓ |
| `note.base.syncReview` | Bidirectionally syncs `MediaAnnotation` pins in a `doc` note with an embedded `base` review checklist (creating one when absent). | `/api/v1/note/base/syncReview` | ✓ | ✓ | ✓ | ✓ |
| `note.type.list` | All 4 consolidated note primitives (`doc`, `base`, `canvas`, `media`). | `/api/v1/note/type/list` | ✓ | ✓ | ✓ | ✓ |
| `note.type.read` | A note primitive's SKILL.md guide or one of its named reference chapters. | `/api/v1/note/type/read` | ✓ | ✓ | ✓ | ✓ |
| `note.file.list` | Lists files (`manifest.json`, `structure/*`, `asset/*`) inside a note directory. | `/api/v1/note/file/list` | ✓ | ✓ | ✓ | ✓ |
| `note.file.get` | Reads one file by relative path inside a note directory (or historical version snapshot). | `/api/v1/note/file/get` | ✓ | ✓ | ✓ | ✓ |
| `note.file.write` | Atomically writes one or more files into `structure/` or `asset/` with origin attribution and collab sync. | `/api/v1/note/file/write` | ✓ | ✓ | ✓ | ✓ |
| `note.file.delete` | Deletes a relative path under `structure/` or `asset/` with origin attribution and collab sync. | `/api/v1/note/file/delete` | ✓ | ✓ | ✓ | ✓ |
| `note.suggestion.list` | The open and resolved suggestions on a note, oldest first. | `/api/v1/note/suggestion/list` | ✓ | ✓ | ✓ | ✓ |
| `note.suggestion.create` | A proposed edit to a file or structured target inside a note directory. | `/api/v1/note/suggestion/create` | ✓ | ✓ | ✓ | ✓ |
| `note.suggestion.accept` | Accepts a pending suggestion and applies it to the note directory and collab state. | `/api/v1/note/suggestion/accept` | ✓ | ✓ |   |   |
| `note.suggestion.reject` | 执行 note.suggestion.reject 操作 | `/api/v1/note/suggestion/reject` | ✓ | ✓ |   |   |
| `note.presence.update` | Ephemeral live presence update (cursor, selection, highlight, viewport); never persisted to SQLite. | `/api/v1/note/presence/update` | ✓ | ✓ | ✓ | ✓ |
| `note.history.list` | Collaborative commit history timeline, newest first. | `/api/v1/note/history/list` | ✓ | ✓ |   |   |
| `note.history.preview` | Read-only snapshot projection at the requested Loro frontiers. | `/api/v1/note/history/preview` | ✓ | ✓ |   |   |
| `note.history.restore` | Restore a note to the snapshot at the requested Loro frontiers as a new commit. | `/api/v1/note/history/restore` | ✓ | ✓ |   |   |
| `note.history.fork` | Fork a new note starting from the snapshot at the requested Loro frontiers. | `/api/v1/note/history/fork` | ✓ | ✓ |   |   |
| `note.history.undoOrigin` | Selectively undo commits matching one origin while preserving concurrent edits from other actors. | `/api/v1/note/history/undoOrigin` | ✓ | ✓ |   |   |
| `note.history.compact` | Compact old operation history into a shallow snapshot while keeping current state intact. | `/api/v1/note/history/compact` | ✓ | ✓ |   |   |
| `note.collab.export` | Export incremental Loro CRDT updates (or full snapshot) relative to a client VersionVector. | `/api/v1/note/collab/export` | ✓ | ✓ | ✓ | ✓ |
| `note.collab.import` | Import incremental Loro CRDT updates (or snapshot) into a note and optionally return missing server updates. | `/api/v1/note/collab/import` | ✓ | ✓ |   |   |
| `note.cover.set` | Saves or clears a note cover image (`asset/cover.<hash>.<ext>` or derived capture). | `/api/v1/note/cover/set` | ✓ | ✓ | ✓ | ✓ |
| `note.asset.import` | Imports an image into `asset/` from local path, attachment, media job, or safe URL. | `/api/v1/note/asset/import` | ✓ | ✓ | ✓ | ✓ |
| `note.export.html` | Exports a `doc` note to one self-contained, print-ready HTML file; printing it from a browser makes the PDF. | `/api/v1/note/export/html` | ✓ | ✓ | ✓ | ✓ |
| `note.embed.unfurl` | Unfurls external URL metadata (YouTube, Bilibili, Twitter/X, GitHub, Figma, Web). | `/api/v1/note/embed/unfurl` | ✓ | ✓ | ✓ | ✓ |
| `note.comment.list` | Lists all inline CRDT-anchored text comment threads and replies on a note, oldest first. | `/api/v1/note/comment/list` | ✓ | ✓ | ✓ | ✓ |
| `note.comment.create` | Creates an inline text comment thread anchored to a block rune span via persistent CRDT cursors. | `/api/v1/note/comment/create` | ✓ | ✓ | ✓ | ✓ |
| `note.comment.reply` | Appends a reply to an existing inline note comment thread. | `/api/v1/note/comment/reply` | ✓ | ✓ | ✓ | ✓ |
| `note.comment.resolve` | Marks an inline note comment thread resolved or reopens it. | `/api/v1/note/comment/resolve` | ✓ | ✓ | ✓ | ✓ |
| `note.comment.delete` | Deletes an inline note comment thread and its replies. | `/api/v1/note/comment/delete` | ✓ | ✓ |   |   |
| `note.presence.list` | Returns all active non-expired live presence peers on a note. | `/api/v1/note/presence/list` | ✓ | ✓ | ✓ | ✓ |

## provider

| 操作 | 做什么 | 路径（POST） | 用户 | 连进来的设备 | 主助手 | 执行会话 |
|---|---|---|---|---|---|---|
| `provider.get` | 获取单个 provider 详情 | `/api/v1/provider/get` | ✓ |   |   |   |
| `provider.update` | 更新 provider | `/api/v1/provider/update` | ✓ |   |   |   |
| `provider.verify` | 执行 provider.verify 操作 | `/api/v1/provider/verify` | ✓ |   |   |   |
| `provider.voice.list` | 列出 provider.voice 列表 | `/api/v1/provider/voice/list` | ✓ |   |   |   |

## setting

系统设置：模型密钥、环境与偏好配置

| 操作 | 做什么 | 路径（POST） | 用户 | 连进来的设备 | 主助手 | 执行会话 |
|---|---|---|---|---|---|---|
| `setting.get` | 获取单个 setting 详情 | `/api/v1/setting/get` | ✓ | ✓ |   |   |
| `setting.validate` | The first thing Save would refuse in these settings, without saving them. | `/api/v1/setting/validate` | ✓ | ✓ |   |   |
| `setting.update` | 更新 setting | `/api/v1/setting/update` | ✓ |   |   |   |

## attachment

附件：内容寻址文件上传与导入

| 操作 | 做什么 | 路径（POST） | 用户 | 连进来的设备 | 主助手 | 执行会话 |
|---|---|---|---|---|---|---|
| `attachment.create` | Kept once by its bytes: the same file again is the same attachment. | `/api/v1/attachment/create` | ✓ | ✓ |   |   |
| `attachment.importPath` | Local regular file imported directly into CAS without base64 framing (`Caller::User` only). | `/api/v1/attachment/importPath` | ✓ |   |   |   |

## core

核心服务：健康检查与基础状态

| 操作 | 做什么 | 路径（POST） | 用户 | 连进来的设备 | 主助手 | 执行会话 |
|---|---|---|---|---|---|---|
| `server.health.get` | 获取单个 server.health 详情 | `/api/v1/server/health/get` | ✓ | ✓ |   |   |

## debug

调试诊断：快照、时间线、轨迹与诊断包

| 操作 | 做什么 | 路径（POST） | 用户 | 连进来的设备 | 主助手 | 执行会话 |
|---|---|---|---|---|---|---|
| `debug.snapshot` | 执行 debug.snapshot 操作 | `/api/v1/debug/snapshot` | ✓ |   |   |   |
| `debug.timeline.list` | 列出 debug.timeline 列表 | `/api/v1/debug/timeline/list` | ✓ |   |   |   |
| `debug.timeline.clear` | 清空 debug.timeline | `/api/v1/debug/timeline/clear` | ✓ |   |   |   |
| `debug.trajectory.list` | 列出 debug.trajectory 列表 | `/api/v1/debug/trajectory/list` | ✓ |   |   |   |
| `debug.trajectory.get` | 获取单个 debug.trajectory 详情 | `/api/v1/debug/trajectory/get` | ✓ |   |   |   |
| `debug.trajectory.export` | 导出 debug.trajectory | `/api/v1/debug/trajectory/export` | ✓ |   |   |   |
| `debug.override.set` | 设置 debug.override | `/api/v1/debug/override/set` | ✓ |   |   |   |
| `debug.bundle.export` | 导出 debug.bundle | `/api/v1/debug/bundle/export` | ✓ |   |   |   |

## remote

远程访问：受控远程监听、配对与设备凭证

| 操作 | 做什么 | 路径（POST） | 用户 | 连进来的设备 | 主助手 | 执行会话 |
|---|---|---|---|---|---|---|
| `remote.status` | 查询 remote 状态 | `/api/v1/remote/status` | ✓ |   |   |   |
| `remote.enable` | 启用 remote | `/api/v1/remote/enable` | ✓ |   |   |   |
| `remote.disable` | 停用 remote | `/api/v1/remote/disable` | ✓ |   |   |   |
| `remote.pair.create` | 创建 remote.pair | `/api/v1/remote/pair/create` | ✓ |   |   |   |
| `remote.pair.exchange` | 执行 remote.pair.exchange 操作 | `/api/v1/remote/pair/exchange` | ✓ | ✓ |   |   |
| `remote.device.revoke` | 吊销 remote.device | `/api/v1/remote/device/revoke` | ✓ |   |   |   |
| `remote.device.rotate` | 轮换 remote.device | `/api/v1/remote/device/rotate` |   | ✓ |   |   |
| `remote.media.sign` | 签发 remote.media | `/api/v1/remote/media/sign` | ✓ | ✓ |   |   |
| `remote.whoami` | 执行 remote.whoami 操作 | `/api/v1/remote/whoami` | ✓ | ✓ |   |   |

## machine

执行节点：本机与已连接的远程执行机

| 操作 | 做什么 | 路径（POST） | 用户 | 连进来的设备 | 主助手 | 执行会话 |
|---|---|---|---|---|---|---|
| `machine.list` | 列出 machine 列表 | `/api/v1/machine/list` | ✓ | ✓ |   |   |

## game

像素农场：积分商店与装饰兑换

| 操作 | 做什么 | 路径（POST） | 用户 | 连进来的设备 | 主助手 | 执行会话 |
|---|---|---|---|---|---|---|
| `game.shop.list` | 列出 game.shop 列表 | `/api/v1/game/shop/list` | ✓ | ✓ |   |   |
| `game.shop.buy` | 购买 game.shop 商品 | `/api/v1/game/shop/buy` | ✓ | ✓ |   |   |

## auth

| 操作 | 做什么 | 路径（POST） | 用户 | 连进来的设备 | 主助手 | 执行会话 |
|---|---|---|---|---|---|---|
| `auth.status` | 查询 auth 状态 | `/api/v1/auth/status` | ✓ | ✓ |   |   |
| `auth.bootstrap` | 执行 auth.bootstrap 操作 | `/api/v1/auth/bootstrap` | ✓ | ✓ |   |   |
| `auth.login` | 执行 auth.login 操作 | `/api/v1/auth/login` | ✓ | ✓ |   |   |
| `auth.register` | 执行 auth.register 操作 | `/api/v1/auth/register` | ✓ | ✓ |   |   |
| `auth.logout` | 执行 auth.logout 操作 | `/api/v1/auth/logout` | ✓ | ✓ |   |   |
| `auth.password.change` | 执行 auth.password.change 操作 | `/api/v1/auth/password/change` | ✓ | ✓ |   |   |
| `auth.token.list` | 列出 auth.token 列表 | `/api/v1/auth/token/list` | ✓ | ✓ |   |   |
| `auth.token.create` | 创建 auth.token | `/api/v1/auth/token/create` | ✓ | ✓ |   |   |
| `auth.token.revoke` | 吊销 auth.token | `/api/v1/auth/token/revoke` | ✓ | ✓ |   |   |

## user

| 操作 | 做什么 | 路径（POST） | 用户 | 连进来的设备 | 主助手 | 执行会话 |
|---|---|---|---|---|---|---|
| `user.me` | 执行 user.me 操作 | `/api/v1/user/me` | ✓ | ✓ |   |   |
| `user.list` | 列出 user 列表 | `/api/v1/user/list` | ✓ | ✓ |   |   |
| `user.create` | 创建 user | `/api/v1/user/create` | ✓ | ✓ |   |   |
| `user.update` | 更新 user | `/api/v1/user/update` | ✓ | ✓ |   |   |
| `user.profile.update` | 更新 user.profile | `/api/v1/user/profile/update` | ✓ | ✓ |   |   |
| `user.invite.create` | 创建 user.invite | `/api/v1/user/invite/create` | ✓ | ✓ |   |   |
| `user.invite.list` | 列出 user.invite 列表 | `/api/v1/user/invite/list` | ✓ | ✓ |   |   |
| `user.invite.revoke` | 吊销 user.invite | `/api/v1/user/invite/revoke` | ✓ | ✓ |   |   |

## project

| 操作 | 做什么 | 路径（POST） | 用户 | 连进来的设备 | 主助手 | 执行会话 |
|---|---|---|---|---|---|---|
| `project.list` | 列出 project 列表 | `/api/v1/project/list` | ✓ | ✓ | ✓ |   |
| `project.create` | 创建 project | `/api/v1/project/create` | ✓ | ✓ | ✓ |   |
| `project.update` | 更新 project | `/api/v1/project/update` | ✓ | ✓ | ✓ |   |
| `project.delete` | 删除 project | `/api/v1/project/delete` | ✓ | ✓ |   |   |

## computer

| 操作 | 做什么 | 路径（POST） | 用户 | 连进来的设备 | 主助手 | 执行会话 |
|---|---|---|---|---|---|---|
| `computer.killSwitch` | Human-only desktop takeover emergency stop ('trip') and explicit recovery ('reset'). | `/api/v1/computer/killSwitch` | ✓ |   |   |   |

## subscriptions

实时流订阅（SSE `GET /api/v1/subscribe/{name}`）

| 订阅 | 做什么 | 路径（GET） | 用户 | 连进来的设备 | 主助手 | 执行会话 |
|---|---|---|---|---|---|---|
| `channel.follow` | What changed in a channel after the revision after, then each change from now on, each the message as it now is. | `/api/v1/subscribe/channel.follow` | ✓ | ✓ |   |   |
| `channel.reports` | The turn reports in any channel after the one with this id (by message id, which sorts by time), or the newest when absent, then each report from now on. | `/api/v1/subscribe/channel.reports` | ✓ | ✓ |   |   |
| `note.follow` | A note directory's collaborative file changes after this seq, then each commit from now on. | `/api/v1/subscribe/note.follow` | ✓ | ✓ |   |   |
| `note.suggestion.follow` | A note's suggestions as they now are, then the whole list after each change. | `/api/v1/subscribe/note.suggestion.follow` | ✓ | ✓ |   |   |
| `note.presence.follow` | A note's ephemeral live presence peers as a snapshot, then incremental upserts and removals. | `/api/v1/subscribe/note.presence.follow` | ✓ | ✓ |   |   |
| `session.watch` | One session's state, pending permissions/interactions, and live trajectory events after afterSeq. | `/api/v1/subscribe/session.watch` | ✓ | ✓ |   |   |
| `issue.watch` | 实时订阅 issue 变更流 | `/api/v1/subscribe/issue.watch` | ✓ | ✓ |   |   |
