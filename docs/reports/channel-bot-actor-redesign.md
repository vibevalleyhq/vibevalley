# Channel / Bot / Actor / Session 100 处不一致全仓审计与第二轮重设计（Design-It-Twice v2）

> 归档位置说明：本报告为实施前的全仓审计与架构重设计规范，置于 `docs/reports/`（已在 `cse.toml` 的 `skip_dirs` 中豁免 L3 字节预算与孤儿检查，不污染 `docs/subsystems/*.md` 现状文档）。

---

## 1. 审计基线与执行摘要

- **代码基线**：`main @ 0924f86ef`
- **`go run ./cmd/cse metrics` 基线**：
  - `118` packages · `1,466` Go files · `484,685` lines
  - `internal/protocol`：`15,999` lines / `3,111` exports（`Ca = 47`，高爆炸半径核心包）
  - `23` 个 C1 单实现假接口 · `76` 个可变全局状态 · `209` 个历史 Uber 命名问题
  - `9` 个跨 10+ 文件的分散 God Struct：`gui/pages/projects.Page`（35 文件 / 290 方法）、`gui/pages/board.Page`（25 / 226）、`gui/pages/notes.Page`（23 / 167）、`gui/pages/channels.Page`（17 / 137）、`pkg/motion.Project`（16 / 80）、`gui/pages/settings.Page`（14 / 159）、`gui/desktop.Shell`（13 / 95）、`gui/engine.Surface`（13 / 41）、`internal/agent.Service`（13 / 123）
- **核心架构公理**（对齐仓库红线与本轮决策）：
  1. **彻底消融「主助手 / `orchestrator`」**：不存在中心化特权 Agent，不留任何兼容层或兜底回退。
  2. **废除 `resident_agent` / `channel_agent_binding` 心智，频道内 Bot 回归 `channel_participant` 一等参与方**：人与 Bot 在频道中平等在场，私聊即 `user + agent` 的两方频道，群聊即 `N 人 + M 个 Bot` 的多参与方频道。
  3. **先做减法，单一存储真源 `internal/store`，进门一次强类型解码**：零内存影子库、零请求体自报身份、零未接线死表。
- **第二轮重设计结论（含最终减法收口）**：推荐采用 **方案 B2（极简 10 列 `bot` 表 + `channel_participant.reply_policy` + 对称双信箱原语 `inbox` / `outbox` + 内置巡检 `Cron` + `Suggestion` 卡片）**。它彻底消除 `agent` 一词的四重过载，删净 6 张冗余/死表（`session_run`、`session_inbox`、`pull`、`channel_policy`、`outbox_item`、`connector_outbox`）与纸娃娃 `Look`、`AgentTemplate` 等过度设计，以极简的 `bot`、`inbox`、`outbox` 3 张标准表取而代之（SQLite 总表数净减 3 张），零自造 `turn_queue` 新词，同时一举贯通 `user` 待办通知、`bot` 静默巡检与异步派工、外部微信重试及跨工单/频道解耦（闭环 `#259`、`#063`）。

---

## 2. 四大复杂度病根与接缝四分类

### 2.1 Painful Center（为什么同时冒出 100 处不一致）

100 处不一致并非零散 Bug，而是由 **4 个结构性病根** 放射出的连锁症状：

1. **病根 1：主助手「脑死亡但未拔管」** — `0002`/`0003` 迁移与 `normalizeAgentDefaults` 已在存储层清除 `orchestrator`，但协议（`CallerOrchestrator`、`AgentRoleOrchestrator`、`DefaultOrchestrator`）、核心投影（`BoardSummaryOf`、`InboxItems`）、服务端回退（`mcp_bot_tools`、`voice_action_runner`）与桌面 UI（`channels`、`agents`、`board`、`settings`、`island`）仍在伪造或强跳 `"orchestrator"`，直接引发点击 404、权限倒挂与工单卡片误标。
2. **病根 2：身份七裂 + 信请求体不信凭据** — 同一参与者在全仓分裂为 `ParticipantId`、`Actor`、`ActorRef`、`Caller`、`req.From`、`noteengine.Actor`、裸 `ActorKind` 七套编码；同时 `/mcp` 与 `channel.*` 信任未鉴权的 `x-vibevalley-caller` 和客户端传入的 `req.From`，进程内 `vivian` 使用 `"worker:vv-*"` 与 SQLite `sess_*` 脱节，形成越权提权与自激死循环。
3. **病根 3：旧持久层死而不僵，新调度悬在内存** — `session_run` 零写入、`session_inbox` 零生产调用、`rules.go` + `gse.go` 998 行零调用、`InboxItems` 8 类传 `nil`、`ChannelEvent` 订阅契约失配；真正运行的 `channelAgentDispatcher`、`pendingPerm`、`heartbeatSeen`、`machineBindings`、`threadReplies` 却挂在易失内存 Map 或 `domain_kv` 大 JSON 旁路。
4. **病根 4：档案（Agent）、参与方席位（Participant）、常驻 Bot、执行会话（Session）四者混同** — `Agent` 既当能力模板又当频道实例；`Session` 叠了 5 套分类轴 + 4 套仓库字段 + 3 套关闭机制；前端按 `members[0]` 单驻场假设渲染多成员 `channel_participant`，导致多 Bot 频道、话题抽屉、跨端 UI 全部失真。

```mermaid
flowchart TB
  R1["病根 1: 主助手脑死亡但未拔管 (DB 已删 / 上层仍伪造)"]
  R2["病根 2: 身份七裂 + 信请求体不信凭据 (x-vibevalley-caller / req.From)"]
  R3["病根 3: 旧持久层死而不僵 + 新调度悬在内存 (dead tables / volatile maps)"]
  R4["病根 4: Agent / Participant / Bot / Session 四者混同 (5 轴重叠)"]

  C1["A: 主助手残留 (#001-#012)"]
  C2["B: 身份七裂与伪造 (#013-#024)"]
  C3["C: RBAC 与 MCP 失衡 (#025-#035)"]
  C4["D: Session 五轴与死表 (#036-#046)"]
  C5["E: 频道与驻场双管道 (#047-#058)"]
  C6["F: Cron / Heartbeat / Memory (#059-#068)"]
  C7["G: 连接器与订阅契约 (#069-#075)"]
  C8["H: 桌面 GUI 精神分裂 (#076-#086)"]
  C9["I: CLI / Mobile / 灵动岛 (#087-#093)"]
  C10["J: 用语表与文档失真 (#094-#100)"]

  R1 --> C1
  R1 --> C3
  R1 --> C8
  R1 --> C10
  R2 --> C2
  R2 --> C3
  R2 --> C9
  R3 --> C4
  R3 --> C5
  R3 --> C6
  R3 --> C7
  R4 --> C4
  R4 --> C5
  R4 --> C8
  R4 --> C9
```

### 2.2 接缝四分类与删除测试（`vv-arch` C1–C4）

| 分类 | 对象 | 裁决与处理 |
| :--- | :--- | :--- |
| **C1 进程内（删除假接缝）** | `noteengine.Actor` 镜像身份、`defaultBotAgentID`、`AgentRole`（`orchestrator` / `worker`）、`Session.Controller` / `Role` / `Mode` 重叠枚举、前端 `defaultSeededAgents()` / `defaultIslandAgents()` 内存影子表 | **全部删除**。进程内直接共用 `protocol.ActorRef` 与 `internal/store` 真源，消除无意义转换税。 |
| **C2 本地可替身（收拢进 `internal/store`）** | `domain_kv("channel/machines")` + 内存 `machineBindings`、`agent_profile` 无表 KV、内存 `pendingPerm`、内存 `heartbeatSeen`、死表 `session_run`、死表 `pull`、自相矛盾的 `session_inbox`、5 列单字段 `channel_policy`、单用途 `outbox_item`、重复造轮子的 `connector_outbox` | 收归 SQLite 强类型表/列（极简 `bot`、`channel.visibility`/`machine_id`/`issue_id`、`session.pending_action`、统一 Actor 收件箱 `inbox` + 统一事务发件箱 `outbox`）与 `WriteTx` 脏掩码；**删除 6 张旧表**（`session_run`、`session_inbox`、`pull`、`channel_policy`、`outbox_item`、`connector_outbox`）以及独立 `heartbeat_cursor`（Heartbeat 并入普通 `Cron`）。 |
| **C3 自有跨进程（`/api/v1`、`/mcp`、CLI）** | 请求体内 `req.From`、不可信 `x-vibevalley-caller` Header、`mcpToolDefs` / `botMcpToolDefs` / `mcpToolPolicies` / `dispatchTool` 四处同步、CLI 手写匿名请求 struct | 废除全部 `req.From` 与 `x-vibevalley-caller`；每个 live 会话签发绑定 `(session_id, bot_id)` 的内存短令牌 `vv_mcp_*`（进程内 `vivian` 注入同一 `SessionPrincipal`）；收口单一 `ToolSpec` 表并让 `Endpoint.Can` 成为唯一 RBAC 真源；CLI 直接复用 `internal/protocol` 强类型请求体。 |
| **C4 真实外部桥（保留窄接口）** | `pkg/oar`（外部编码 CLI）、微信 iLink（`internal/connector`）、Swift `apps/island` | 保留窄接口并补齐离线契约测试；未实现的飞书/QQ **诚实标为 `unimplemented` / `coming_soon` 或移除假 `Connected` 状态**，禁止伪造成功。 |

---

## 3. 全仓 100 处不一致完整证据账本（`#001`–`#100`）

> 每条编号均为独立核验的事实矛盾（含精确仓库相对路径与行号、A-vs-B 冲突点及运行期后果）。

### A. 「主助手 / `orchestrator`」半死不活（`#001`–`#012`）

- **#001** `AgentRoleOrchestrator` 写死在 9+ 个协议类型（`internal/protocol/ids.go:109`、`internal/protocol/agent.go:96-99,296-331`、`internal/protocol/issue_activity.go:363`、`internal/protocol/issue_rpc.go:440`、`internal/protocol/session.go:306`、`internal/protocol/setting.go:142`、`internal/protocol/envelope.go:46-47`），但 `internal/agent/service.go:293-299` 的 `normalizeAgentDefaults` 在每次 `Create`/`Update`/`List`/`getAgentLocked` 时**无条件将其改写为 `AgentRoleWorker`**，导致 `ToolsetDefaultsFor(AgentRoleOrchestrator)` 永远不可达。
- **#002** 存储与频道层全面拉黑 `"orchestrator"`（`internal/agent/channel_turn.go:51-55`、`internal/server/domain_channel_user.go:175-177,248,268,322,391,492`），但 `internal/server/voice_action_runner.go:525` 仍调用 `d.Agent.ResolveChannelAgent(ctx, protocol.DefaultOrchestrator)`——**100% 必返 `(Agent{}, false)` 的死代码**。
- **#003** `#general` 无成员时，`internal/server/orchestration.go:194`、`internal/server/router_user.go:193`、`internal/server/voice_moss_port.go:285` 仍回退返回 `"orchestrator"`，导致媒体播报（`drainMediaOutbox`）以 `"agent:orchestrator"` 发消息，而该身份又被 `populateChannelParticipants` 剥离。
- **#004** `/channels` 侧栏 `gui/pages/channels/sidebar.go:263,292,423`（配合 `gui/pages/channels/context.go:128,163,174-188` 字符串匹配 `"dm_orchestrator"` / `"__a_orchestrator"`）因数据库中不存在 `dm_orchestrator`，永久渲染假造的 `channel-item-orchestrator` 行；点击触发 `OpenDirectChannel("orchestrator")`，被服务端 `internal/server/domain_channel_user.go:391-395` 直接拒绝并返回 **`404 BizCodeAgentNotFound: agent not found`**。
- **#005** `availableChannelAgents`（`gui/pages/channels/resident_agent.go:84-103`）在频道成员选择器顶部强行注入假 `{Id: "orchestrator", Role: AgentRoleOrchestrator, Enabled: true}`；用户在驻场弹层或右侧面板点击绑定会调 `OpChannelMemberAdd("agent:orchestrator")`，服务端 `internal/server/domain_channel_user.go:490-492` 必报 `404`；在新建频道对话框勾选它则被 `internal/server/domain_channel.go:260-262` 静默丢弃。
- **#006** 频道输入框 `@` 自动补全（`gui/pages/channels/chatui_models.go:78-102`、`gui/pages/channels/composer.go:462`）把 `@orchestrator` 置顶为第 1 候选并将 `@全能主助手` / `@Omni Orchestrator` 转写为 `@orchestrator`，但服务端 `ExtractExplicitAgentMentions` → `ResolveChannelAgent`（`internal/agent/channel_turn.go:46-53`）直接忽略 `@orchestrator`，发出去唤醒不了任何 Bot。
- **#007** `internal/core/status.go:483-495` 的 `BoardSummaryOf` 初始化 `onDutyAgents := map[string]bool{protocol.DefaultOrchestrator: true}` 并把所有频道 `c.Members` 里的 `"agent:<id>"` 都塞进去；而 `SeedDefaultChannelAgents`（`internal/server/domain_channel_user.go:248-273`）开机把全部启用队友都加入了 `#general`，导致 `isOrch := onDutyAgents[assignedAgent]`（`internal/core/status.go:530-538`）对**所有指派给普通队友的工单全部返回 `true`**，误标为 `IssueCardKindOrchestrator`。
- **#008** `Session.IsOrchestrator()`（`internal/protocol/ext.go:148-150`）定义为 `Controller == daemon && Role == orchestrator`，而 `ProjectSessionView`（`internal/core/projection.go:172-173`）却按 `Subject.Kind == SessionSubjectKindOrchestrator` 计算 `SessionView.Orchestrator`，同一布尔概念两套不等价判定。
- **#009** `/agents` 页面（`gui/pages/agents/view.go:154-169,414,446`）提供 `Orchestrators / Workers` 分栏与「新建主助手」，且新建主助手时隐藏环境选择器（`gui/pages/agents/catalog.go:55`）并默认提交 `"claude"`（`gui/pages/agents/state.go:97`，与 `protocol.OrchestratorRuntime = "vivian"` 矛盾），保存后被服务端 `normalizeAgentDefaults` 强改回 `worker` 并跳进队友栏。
- **#010** 看板详情抽屉「与主助手对话 (`⌘.`)」（`gui/pages/board/full_page_view.go:210`、`gui/pages/board/detail_chat_drawer.go:18-157`、`gui/pages/board/state.go:801-807`）读取从未被写入过的 `conversationByIssue` Map（`gui/pages/board/loaders.go:431`），回退请求不存在的 `"issue-<id>"` 频道，读写必报 `BizCodeChannelNotFound: channel not found`。
- **#011** 看板 `gui/pages/board/detail_todo_orch.go:21-30,88-174` 与 `gui/pages/board/full_page_view.go:527-528` 把任何带 `Cron` 字段的工单强行切入 `detailModeOrchestrator`（「主助手排期」），隐藏常规交付物/活动视图并向轨迹组件硬传 `Orchestrator: true`（`detail_todo_orch.go:168`）。
- **#012** `/projects` 模型选择器（`gui/pages/projects/chat_composer.go:86`、`gui/components/chat/composer_menus.go:425,471-476`）仅凭模型 ID/标签包含子串 `"orch"` 或 `"swarm"` 就标为 `Orchestrator: true` 并归入「主助手 / Orchestrator」分组，把第三方 LLM 命名和系统角色混为一谈。

### B. 身份模型七裂与客户端伪造（`#013`–`#024`）

- **#013** 协议层并存 3 套不兼容结构化身份：`ParticipantId`（`internal/protocol/ids.go:16-82`，字符串 `"user|agent|session:<id>"`，缺 `system` 且 `IsAgent()` 把 `session` 当 `agent`）、`Actor`（`internal/protocol/ids.go:88-175`，对象 `{kind: user|agent|system}`，缺 `session` 且 `agent` 缺 `role` 即 JSON 编解码报错）、`ActorRef`（`internal/protocol/issue.go:30-52`，`{kind: user|agent, id}`，缺 `system` 和 `session`）。
- **#014** `ChatMessage`（`internal/protocol/channel.go:73-91`）同时挂 5 个发送者字段（`From`、`Actor`、`Name`、`Agent`、`Session`）；`msgRowToChatMessage`（`internal/server/domain_channel.go:160-198`）把已带前缀的 `r.SenderID`（如 `"agent:<id>"`）直接塞进 `Actor.ID`，产出 `{kind:"agent", id:"agent:<id>"}` **双重前缀**（与 `ActorRef` 无前缀 `Id` 冲突），且从不填充 `Mentions` 与 `Session`。
- **#015** 6 个频道写请求在 JSON 负载中内嵌 `From *ParticipantId`（`internal/protocol/channel.go:296-297,319,332,399,422,428`）：`ReactionSet`、`MarkRead`、`MarkUnread`（`internal/server/domain_channel_interactions.go:24-27,174-197`）无条件信任 `req.From` 且零 `caller.IsTeam` 校验（任意 Team 成员可伪造表情或篡改他人已读游标），而 `MessageEdit.From` 与 `ChannelDirectCreateInput.From` 则是被完全忽略的死字段。
- **#016** Team 模式下 `channelService.Send`（`internal/server/domain_channel.go:492-495,532-535`）仅在 `senderKind == ActorKindUser || len(targets) > 0` 时拦截身份伪造；普通 Team 成员只要传 `From: "agent:<id>"` 且不 `@` 人类，即可**冒充任意 AI Bot 在频道发言**。
- **#017** `Note` / `NoteVersion` / `NoteComment` / `Suggestion` / `NoteHistoryEntry` / `EntityLink` 又另起 4 套作者编码（`internal/protocol/note.go:130-131,359-360`、`internal/protocol/note_comments.go:31-62`、`internal/protocol/note_rpc.go:303`、`internal/protocol/note_collab.go:147-149,397`）；`internal/server/app.go:388-395` 转 `noteengine.Actor` 时丢弃 `AgentID`/`SessionID`（Agent 调 MCP 改笔记全部记在人类 `"self"` 名下），且 `internal/note/engine/comments.go:27-35` 信任客户端随意传入的 `authorId`/`authorName`/`authorKind`。
- **#018** `Cron.By`（`internal/protocol/cron.go:108`）、`Memory.Author`（`internal/protocol/memory.go:48`）、`BacklogTriageSuggestion.Source`（`internal/protocol/issue_rpc.go:565`）只存 `ActorKind` 丢弃具体 ID；且 `internal/server/domain_cron.go:71`、`internal/agent/catalog.go:499`、`internal/server/domain_issue_inspect.go:240` **全部硬编码写入 `ActorKindUser`**，连 Agent 经 MCP 创建的定时任务与记忆都归属人类（导致 `MemoryDeleteNonUserNotes` 彻底失效）。
- **#019** 工单归属四重并存：`Issue` 同时带 `Assignments`、`AssignedAgent`、`Owner`（`internal/protocol/issue_rpc.go:18-48`），`IssueRequest` / `IssueUpdate` / `IssueUpdateInput` 同时收 `Agent *string` 与 `Owner *ActorRef`（`L89,101,130,141,385,397`）；但 `internal/server/domain_issue.go:114-275` **静默丢弃 `req.Agent`**，导致只暴露 `"agent"` 字段的 MCP `issue_update`（`internal/server/mcp.go:614`）与 `TriageConfirm`（`internal/server/domain_issue_inspect.go:262`）派活全部失效。
- **#020** `InboxFromKind`（`internal/protocol/inbox.go:50-56`）只有 `{session, orchestrator, runtime}`，没有 `user` 与 `agent`；`internal/core/inbox.go:250-271` 把**人类发出的 `@mention`** 序列化成 `{"kind":"orchestrator"}`，把 Agent `@mention` 的 `"agent:<id>"` 塞进类型为 `SessionId` 的 `InboxFromSession.Id`。
- **#021** `ParticipantKind` 缺 `'system'`（`internal/protocol/ids.go:18-22`），迫使系统斜杠指令回执 `sendChannelCommandReply`（`internal/server/channel_resident.go:646-650`）伪装成 `agent:system` 发送，既把系统消息落成 `sender_kind = 'agent'` 并污染 `channel_participant` 表，又使 `/machine @codex` 报错回显里的反引号 `` `@codex` ``（`internal/server/channel_machine_commands.go:93`）满足 `unicode.IsPunct`（`internal/agent/channel_turn.go:103`）误触发 Agent 交接唤醒。
- **#022** 默认用户身份三处漂移：`internal/server/actor.go:27-35` 与 `internal/server/gateway/api.go:59-71` 用 `UserID: "self", DisplayName: "You"`，`internal/store/channel.go:344-345` 硬编码中文 `"用户"`，而 `internal/server/gateway/user_auth.go:79-84` 把任何空 `UserID`（含远程配对设备和未认证调用）全部默认回退为 `"self"`。
- **#023** `DirectCreate`（`internal/server/domain_channel_user.go:395-434`）在 Solo 下铸造 `"dm_<agent>"`，在 Team 下铸造 `"dm_u_<uid>__a_<agent>"`；`ChannelDirectCreateInput`（`internal/protocol/channel.go:419-423`）并存 `Agent`、`Peer`、死字段 `From` 三套入参，且不校验目标 Agent 是否真实存在（除 `"orchestrator"` 外任意 ID 都会建出僵尸私聊）。
- **#024** `resolveSessionActorName`（`internal/server/mcp_gateway.go:400-413`、`internal/server/mcp.go:122-127`）在 `sess.Profile == nil` 时把自由文本会话标题 `sess.Name` 当作 `ActorContext.AgentID` 填入 `ParticipantAgent(...)`。

### C. Endpoint RBAC 与 `/mcp` 鉴权失衡（`#025`–`#035`）

- **#025** `internal/protocol/endpoints.go` 在 73 个端点授权 `CallerOrchestrator`、仅 46 个端点授权 `CallerSession`，但生产环境 `internal/server/app.go:500-515` 给所有外部 OAR 会话一律盖 `"X-VibeValley-Caller": "session"`，**没有任何生产代码产生 `CallerOrchestrator`**。
- **#026** `CallerOrchestrator` 与 `CallerSession` 在 31 个端点上互相锁死（`internal/protocol/endpoints.go:109-153`）：`CallerSession` 能调 `issue.comment.list` 却不能 `issue.get` 或 `issue.comment.create`；能调 `channel.message.send` 却**不能调 `channel.list` 查频道 ID**；反过来 `CallerOrchestrator` 能建/列频道却**禁止调 `channel.message.send`**（使 `stampMcpChannelSender` 的 `CallerOrchestrator` 分支在 `executeEndpoint` 必被 403 拦截）。
- **#027** 同一模块内 `Endpoint.Can` 残缺（`internal/protocol/endpoints.go:80-206`）：允许 Agent `cron.create/delete` 却禁 `cron.update`；允许 `memory.create/search` 却禁 `memory.list/recall/delete`；允许 `note.create/file.write` 却禁 `note.update`；允许 `session.list` 却禁 `session.get/event.list`；`issue.timeline.get` 排除了 `CallerOrchestrator`。
- **#028** 进程内 `vivian` 不走 HTTP `/mcp`（`internal/agent/live_sessions.go:332-336`、`internal/server/app.go:483-487,631-640`），`ctx` 无 `mcpMetaKey{}` 且 `ConversationID = "worker:vv-<token>"`（非 SQLite `sess_*`），同时引发 3 个严重故障：
  1. `mcpMetaFromContext`（`internal/server/mcp_gateway.go:58-68`）默认返回 `CallerUser`（最高人类权限，切一次 runtime 权限突变）；
  2. `vivian` 调 `channel_send` 时被盖成 **`user:self` 人类消息**，触发 `maybeDispatchChannelAgent` **无限自激死循环**；
  3. `vivian` 的 `Crew` 子代理以 `"worker:vv-*"` 存 Map（`internal/server/mcp_crew.go:20-34`），而 UI、关闭回收与报告投递全按 `"sess_*"` 查，导致卡片隐身、子进程泄漏与汇报丢失。
- **#029** `/mcp`（`internal/server/gateway/http.go:599-626`）共用单一本机 `vv_loc_*` 令牌并清空 `bearerToken := ""`（使 `internal/server/mcp.go:139-148` 的令牌脱敏失效），而 `internal/server/mcp_gateway.go:119,138-156` 盲信 `x-vibevalley-caller` Header——本机任意 `session` 省略或伪造该 Header 即可提权为 `CallerUser`（工单 `#438` 核心漏洞），且 `--team` 下硬编码 `SoloOwnerActor()`。
- **#030** `OpRuntimeMcpInstall` 的 `mcpHTTPConfigForHost`（`internal/agent/mcp.go:173-182`）仅在 `host == oar.McpHostPi` 时写入 `Authorization` Header（导致 Claude / Codex / Cursor / Antigravity 安装后连 `/mcp` 直接 `401`），而 Pi 又未写 `X-VibeValley-Caller` 直接获得 `CallerUser` 删库权限。
- **#031** `mcpBotToolDefs`（`internal/server/mcp_bot_tools.go:89-146`）向频道 Bot 暴露 7 个工具，其中 **5 个（`cron_*` 全部 4 个 + `memory_delete`）对 `CallerSession` 必返权限拒绝**；`defaultBotAgentID`（`L19-24`）回退 `"orchestrator"` 把空参数 `memory_list({})` 锁死在不存在的 `"orchestrator"` 档案上；且 `memory_list` 实际绑到 `OpMemorySearch` 而非 `OpMemoryList`（`internal/server/mcp_gateway.go:219`），`session_list` 误挂在 `"agent"` 命名空间下（`L215`）。
- **#032** MCP `resource_read` / `ReadResource`（`internal/server/mcp.go:171-184,453-540`）绕过 `Router` 与 `Endpoint.Can` 直调内部 Service，使无权调用 `issue_list`/`channel_list`/`agent_list` 的 `CallerSession`/`CallerRemote` 读到全量工作区数据，未实现 `docs/subsystems/session.md:46` 声称的会话范围隔离；且 `ListResources`（含已关闭工单，`mcp.go:416`）与 `ReadResource("vv://issues")`（不含已关闭工单，`L476`）口径冲突。
- **#033** `checkEndpointPolicy`（`internal/server/gateway/api.go:237`）写死 `if ctx.Caller != protocol.CallerUser` 短路放行，导致明确排除 `CallerUser` 的端点（如 `media.understanding.start` `Can: [CallerOrchestrator]`，见 `internal/protocol/endpoints.go:173`）可被任意普通用户调用。
- **#034** Team 模式 `isAdminOnlyOp`（`internal/server/gateway/user_auth.go:108-137`）漏拦 `machine.exec`（**任意普通 `member` 可远程执行 Shell**）、`agent.*`、`skill.*`、`runtime.install/upgrade/auth.*`、`computer.killSwitch`、`voice.call.*`，却去匹配根本不存在的 `connector.*.status/list/get`；且 `vv_pat_*` 的 `Principal.Scope`（`L60-74`）因 `Caller == CallerUser` 在 `internal/server/gateway/api.go:240,280` 被完全跳过。
- **#035** 6 个频道变更端点（`Update`、`Delete`、`PreviewDelete`、`ThreadCreate`、`ArchiveSet`、`NotifySet`，见 `internal/server/domain_channel.go:295-392,683-710` 与 `internal/server/domain_channel_interactions.go:114-170`）漏调 `requireChannelAccess`（非成员可删改私有频道与他人的私聊，`NotifySet` 更是一改全员生效），`MessageDelete`（`domain_channel.go:656`）未校验发送者本人，且 `MemberRemove`（`domain_channel_user.go:504`）未校验 `ch.Type == ChannelTypeChannel`。

### D. `Session` 五轴重叠与死表（`#036`–`#046`）

- **#036** `Session`（`internal/protocol/session.go:426-449`）叠了 **5 套重叠的分类/归属轴**：`Controller`（4 值）、`Role`（2 值）、`Mode`（6 值）、`Subject`（5 值）、`Bindings`（3 值），`SessionView`（`L458-493`）又外挂 7 个投影字段。
- **#037** `Controller` 的 `'issueBoard'`/`'daemon'` 与 `Mode` 的 5 个值（`'execute'`/`'draft'`/`'review'`/`'collaborate'`/`'daemon'`）在生产代码中**零创建者**（`internal/agent/sessions.go:154-161` 与 `internal/agent/channel_turn.go:265-268` 只创建 `user`/`channel` + `interactive`）；依赖 `Controller == issueBoard` 的 `BoardSummary.RunningSlots`（`internal/core/status.go:561-569`）在生产环境**永远等于 `0`**，而 `buildDebugSources`（`internal/server/services.go:83`）又把全部会话硬标成 `DebugTrajectoryKindIssueSession`。
- **#038** `internal/store/sqlite/schema.sql:279` 的 `session.owner_type` `CHECK` 漏了 `'project'`，迫使 `internal/store/session_subject.go:28-48` 把项目会话偷塞进 `owner_type = "workspace", owner_id = "project:" + id`（留下不可达的 `case "project":` 并使 `ListByOwner("project", id)` 永远返回空）。
- **#039** `PermissionMode` 双源落盘：`session.policy` JSON 与 `session.permission_mode` 列并存（`internal/store/sqlite/schema.sql:262,271-274`）；`SessionRepo.Put`（`internal/store/session.go:219-243`）只写 `policy` 不更列，`PutConfig`（`L416-428`）只更列不写 `policy`，读出时列值静默覆盖 `policy`；且 `SessionListActive` 已查出的 `Title`/`Model`/`Effort`/`UserQuestions` 在解码时被丢弃。
- **#040** 仓库绑定在 `SessionOpenWorkspaceInput` 入参三重复（`Repository`、`Repositories`、`Repo`，见 `internal/protocol/session_rpc.go:212-215`），在 `Session` 上四重复（`Bindings`、`Subject.Repo`、`Policy.Repo`、`Cwd`），而 `FindChannelSession`（`internal/agent/channel_turn.go:167-172`）只看 `Policy.Repo`。
- **#041** 会话关闭/隐藏三套机制冲突（`departed` 列 vs `PhaseKindClosed` vs `Archived`）：工作区关闭设 `departed = true` 从 `All`/`Get` 消失（`internal/agent/sessions.go:208-211`）；频道重置设 `Closed` 但 `departed = false` 留在列表里（`internal/agent/channel_turn.go:530-533`）；归档关掉进程却不设 `Closed`（`internal/agent/sessions.go:216-240`）。
- **#042** `session_run` 表（`internal/store/sqlite/schema.sql:289-304`）是 **100% 写死表**（全仓零 `INSERT` / `UPDATE`），但 `issue.timeline`、`issue.digest`（`internal/server/domain_issue_inspect.go:93,199,323`）和 `latestSubagentsForSessionsImpl`（`internal/store/session.go:118-157`）仍在对这张永空表跑窗口查询。
- **#043** `session_inbox` 表（`internal/store/sqlite/schema.sql:406-429`）生产环境**零调用**（`EnqueueMailbox`/`ClaimNextMailbox`/`SettleMailbox` 仅 `store_test.go` 调用），且 SQL 自相矛盾：专为 `WHERE source = 'channel'` 建了两个部分索引，但 `SessionClaimNextMailbox`（`internal/store/sqlite/queries/session.sql:369`）却写死 `AND si.source <> 'channel'`；同时 `Orchestration.RunMaintenance`（`internal/server/orchestration.go:341-343`）每小时仍在空扫清理它。
- **#044** `session.send` 契约（`internal/protocol/endpoints.go:90`、`docs/reference/capabilities.md:93`）声明“运行中则 steer 当前轮”，实际 `Service.SessionSend`（`internal/agent/sessions.go:296-298`）遇活跃轮直接抛 `409 BizCodeSessionRefused`。
- **#045** 工作区轮次（`internal/agent/sessions.go:268-341`）落盘 `user_message` 附件但漏注 `VIBEVALLEY_MCP_URL` 环境变量；频道轮次（`internal/agent/channel_turn.go:336-377`）注入了 `VIBEVALLEY_MCP_URL` 却丢弃 `user_message` 附件元数据。
- **#046** 空 `Runtime` 默认值三处不一：`Agent.Validate`（`internal/agent/service.go:339-345`）报错拒绝，`Agent.Create`（`L369-371`）默认填 `"claude"`，而频道与工作区开会话（`internal/agent/channel_turn.go:29,44`、`internal/agent/sessions.go:126-129`）默认填 `"antigravity"`。

### E. 频道与驻场 Bot 双管道撕裂（`#047`–`#058`）

- **#047** `buildChannelTurnSystemContext`（`internal/server/channel_bot_commands.go:38`）提示词鼓励 Bot 在长任务中途调 `channel_send` 发简短进度，但 `executeChannelAgentBatch`（`internal/server/channel_resident.go:447-449,467-476`）只要检测到本轮中途发过任何一条 `channel_send`，就**直接丢弃 Bot 最终回复**。
- **#048** `channelService.MessageList`（`internal/server/domain_channel.go:599-624`）在 `Before == nil` 时永远只查历史最早的 **`#1..#200` 条消息**（`MessagesAfter(0, 200)`），在 `Before != nil` 时又倒序返回最新在前（违背注释 *"oldest first"*，`internal/store/sqlite/queries/channel.sql:358`）。所有服务端调用（轮末去重、最近 10 条上下文注入、话题根消息查找、MCP 消息读取、移动端聊天）全都没传 `Before`，频道超 200 条后全面失灵。
- **#049** `MessageDelete`（`internal/server/domain_channel.go:656-667`）不撤回 `channelAgentDispatcher.pending` 队列中的待执行消息（删掉的消息照跑 LLM 并回复引用已删消息）；`MessageUpdate`（`L629-653`）编辑消息新增 `@agent` 时不触发唤醒。
- **#050** 频道会话运行中用户追发「文字 + 图片/附件」时，`enqueueChannelTurn`（`internal/server/channel_resident.go:315-322`）只看 `steerText != ""` 就走 `SteerChannelSession` 纯文本插话并提前 `return`（`internal/agent/live_sessions.go:708`），**消息里的附件被静默吞掉**。
- **#051** `pendingPerm`（`internal/server/channel_resident.go:45-47`）以单槽 `channelID` 为 Key：同频道 `@agentA @agentB` 并发触发审批时后一个覆盖前一个（前一个永久卡死，`/approve @agentA` 也忽略 `@agentA`）；桌面 UI 点批准（`internal/agent/sessions.go:421`）不清理 `pendingPerm`；重启后内存清空而 `reconcileSessionsOnBoot`（`internal/agent/live_runtime.go:565-568`）未关闭未决审批事件，留下僵尸审批卡。
- **#052** 频道 / 微信 / Cron 会话未设 `UserQuestions = false`，在 `internal/agent/live_sessions.go:262-265,326-328` 默认开启 `UserQuestionsHost`，但 `internal/server/channel_resident.go:450-462` 未接 `OnInteractionRequest` 回调也无 `/answer` 指令——Bot 一旦调用 `AskUserQuestion`，**该频道车道永久死锁**。
- **#053** `channel.repo` 是 SQL 列，而 `channel.machineId` 却存在 `domain_kv("channel", "machines")` 大 JSON + 内存 `machineBindings` 影子表（`internal/server/domain_channel_machine_binding.go:48-77`）：`Update` 分两个独立事务提交且先改内存后写盘；`Delete` 删频道不清理 `machineBindings` 也不关闭常驻 OAR 进程。
- **#054** 父频道切换 `repo` 或 `machineId`（`internal/server/orchestration.go:80-82`、`internal/server/channel_machine_commands.go:100`）只重置父频道会话，继承父频道仓库/机器的子话题（`th_*`）OAR 进程继续在旧仓库/旧机器上跑；而在话题内执行 `/machine`（`channel_machine_commands.go:95`）又能写入 UI 不可见的隐藏话题级覆盖。
- **#055** 默认频道权限判定 `defaultChannelPermissionMode(cwd)`（`internal/agent/channel_turn.go:16-21`）检查 `cwd != ""` 而非 `repoName != ""`：绑定了仓库的远端机因 `cwd == ""` 被降级为 `plan`；未绑仓库的本机频道只要 `Agent.Workdir != ""` 又在首次开会话时静默升级为 `acceptEdits`（与开会话前 `/status` 显示的 `plan` 相反）。
- **#056** `channelService.Update` 同步成员退出时调用 `UpsertParticipantInTx`（`internal/server/domain_channel.go:360-368` → `internal/store/channel.go:337-345`），把 `LeftAt = now` 污染写进了全局通讯录行 `(channel_id = '', participant_id)`，且无法移除人类成员，移除 Bot 时也不重置其常驻会话。
- **#057** `channel_participant.is_home` 与 `from_number`（`internal/store/sqlite/schema.sql:324-325`）全仓零写入零读取；未读数计算（`internal/store/sqlite/queries/channel.sql:59-74`）完全忽略 `from_number` 与 `left_at`。
- **#058** `Channel.SubjectKind` / `SubjectId`、`SayRequest` 的 `Station` / `Repo` / `To` / `Command`、`MessageEdit.Attachments`（`internal/protocol/channel.go:136-182,300-320`）以及 `RelationKindPrimaryThread` 全部是零读写死字段，`ThreadCreate`（`internal/server/domain_channel_interactions.go:111-130`）从不建工单 `entity_link`。

### F. Cron / Heartbeat / Memory / Agent Engine 空转与双轨（`#059`–`#068`）

- **#059** `cron.Repo` 与 `cron.issue_id` 外键列均落了盘（`internal/store/sqlite/schema.sql:218-224`、`internal/server/domain_cron.go:67`），但 `cronRow.toProtocol()`（`internal/store/cron.go:57-81`）丢弃 `issue_id`，`executeChannelAgentBatch`（`internal/server/channel_resident.go:362`）完全忽略 `cron.Repo` 只读频道 `repo`。
- **#060** `RunDueCrons`（`internal/server/bot_scheduler.go:33-54`）在校验目标 Bot 是否存在及真正执行前就提前提交 `MarkRan`（一次性 `once` 任务直接被永久禁用）；若无可用 Bot、中途重启、被 `/stop` 清队列或执行报错，定时任务永久丢失。
- **#061** `resolveBotForChannel`（`internal/server/bot_scheduler.go:60-83`）在多 Bot 频道盲选 `members[0]`，在 **0 Bot 的纯人类私密频道/双人私聊** 回退 `FirstEnabledAgent` 强行拉无关 Bot 闯入发言，在 `cron.Agent` 失效时静默换别的 Bot 顶替，在话题内跳过父频道成员。
- **#062** `maybeRunHeartbeat`（`internal/server/bot_scheduler.go:85-150`）注释写唤醒 Vivian 实际唤醒 `#general` 的 `members[0]`；内存 `heartbeatSeen` 在确认有 Bot 前就记已读，且每次重启清空导致**重启即向 `#general` 和微信重发所有旧告警**；Heartbeat 免打扰用 `time.Local`，而 `cronService.Create`（`internal/server/domain_cron.go:56-59`）省略时区却默认 `"UTC"`。
- **#063** `Projector.inboxSlice`（`internal/server/projector.go:189-198`）调 `core.InboxItems(nil, nil, nil, chat.UserMentions, nil)` 全传 `nil` 且不监听 Board/Sessions/Ops 脏掩码，使 `internal/core/inbox.go:11-252` 中 8 类收件箱（`ask`/`review`/`fix`/`interrupted`/`conflict`/`quiet`/`cron-ask`/`budget_reached`）全部作废。
- **#064** 整套 998 行中文分词记忆引擎（`internal/agent/rules.go:18-593` + `internal/agent/gse.go:1-405` + `Bridge.RecallMemories`）**零生产调用**；线上 `internal/agent/catalog.go:419-511` 不脱敏、不限 300 字、不做 0.8 去重、不淘汰、不保护 `author: "user"`，且频道轮次传 `Text: nil` 盲灌前 12 条。
- **#065** `MemorySearch`（`internal/agent/catalog.go:549-555`）在跑完 SQLite FTS5（匹配 `title + body`）后又用 `strings.Contains(m.Text, qLower)` 二次过滤，扔掉标题命中与多词非连续命中；且把 SQLite `'agent' | 'farm'` 作用域全部硬映射成 `MemoryScopeGlobal()`（四处 `MemoryScope` 枚举互不兼容，见 `internal/protocol/memory.go:63-75` vs `internal/store/sqlite/schema.sql:533`）。
- **#066** `protocol.Agent` 落盘的 `PersonaMode`（`replace` 永远被当 `append`）、`Toolsets`、`McpServers`、`DisallowedTools`、`Mode == External`（`internal/agent/service.go:296-355` vs `internal/agent/channel_turn.go:379-424`）在拉起会话和 MCP 鉴权时**全部被忽略**。
- **#067** `DailyBudget`、`SpentToday`、`Session.Spent`、`MaxWorking`、`RuntimeSettings.Enabled`、`RuntimeInfo.Stop`（`internal/agent/preset.go:208-226`、`internal/agent/live_runtime.go:474-485`）从未累计或拦截；且 Vivian 就绪态仍硬绑 `MissingDeepseekKey`（`internal/agent/service.go:96-101`、`internal/server/orchestration.go:214-216`），无视 14 家多供应商路由。
- **#068** `agent_profile` 存在无表 `domain_kv` 中，且 `saveAgentLocked` / `Delete`（`internal/agent/service.go:289,416`）调 `PutDirty(..., 0, StampAgents)` 传了 `SliceMaskEmpty (0)`，导致增删改 Agent 不触发 `OpsSlice` 广播。

### G. 外部连接器与订阅流契约失配（`#069`–`#075`）

- **#069** 飞书与 QQ 在 `internal/connector/service.go:142-168,313-336` 及 `internal/connector/workers.go:531-561,614-642` 中是**纯空壳 Stub**：无网络客户端、无收发 Worker，`Login` 填任意字符串即标 `Connected`，`Verify` 不校验 `c.pairCodes[id]` 填任意非空码即通过。
- **#070** `ConnectorStatus.Channel` 对微信返回**频道显示名**（`internal/connector/service.go:255`），对飞书/QQ 返回**频道原始 ID**（`L205`）；而 `SetChannel`（`internal/connector/workers.go:591-611`）不校验频道存在性——用户在设置框填频道名 `"dev"` 后，入站回退进 `"general"`，出站因 `"general" != "dev"` **静默丢弃全部微信回复**。
- **#071** 微信连接器 `internal/connector/weixin_client.go:404-419` 把入站图片/语音/文件全部剥成纯文本 `"[图片]"`（违背 `channel.md` 透传 `LiveAttachment` 的描述），出站忽略纯附件消息，且已解析出的引用回复 `QuotedMessageID` 在 `internal/server/orchestration.go:411-434` 被直接丢弃。
- **#072** `connector.*` 只有 5 个写端点，**零查询/状态端点**（`internal/protocol/endpoints.go:154-158`），且输出用强类型 `ConnectorID`、5 个输入全用裸 `string`（`internal/protocol/connector.go:56-108`）。
- **#073** `Router.Subscribe` 的 7 条实时订阅流中有 **6 条**（`channel.follow`、`channel.reports`、`note.follow`、`note.suggestion.follow`、`session.watch`、`issue.watch`，见 `internal/server/router.go:167-272`、`internal/server/router_user.go:57-83`）吐出裸快照而非协议声明的 Tagged Event Union，全部通不过 `internal/protocol/relay.go:60-81` 的 `protocol.CheckEvent` 且忽略 `After` 游标；`core.MergeChannelMessages` / `FoldFeed` 零生产调用。
- **#074** `internal/protocol/endpoints.go` 声明了 6 个不存在的 `DryRun` 端点（`agent.previewDelete`、`cron.previewDelete`、`channel.message.previewDelete`、`media.input.previewDelete`、`library.item.previewDelete`、`note.previewDelete`），`OpChannelMessageList` 粘贴了 `deleteTask` 的错误注释，`OpChannelDelete` 与 `OpChannelPreviewDelete` 借用了 `ChannelPinListInput` 类型。
- **#075** MCP 配置结构双轨（`internal/protocol/agent.go:142-191` `MCPServer` 用 `type: "http"` vs `internal/protocol/runtime_mcp.go:27-35` `McpServerEntry` 用 `transport: "streamableHttp"`）；运行机结构双轨（`internal/protocol/machine.go:109-119` `MachineInfo` vs `internal/protocol/session_events.go:465-476` `Machine`）；`EffortLevel` 枚举在 `Agent`/`ModelEntry`/`RuntimeSettings` 中全退化为裸 `string`。

### H. 桌面 GUI（Channels / Agents / Projects / Board / Settings）精神分裂（`#076`–`#086`）

- **#076** 同一频道页三套人格并存 + 重复控件：顶栏与弹层上半截叫 `Resident Agent / 驻场 Agent`（`gui/pages/channels/resident_agent.go:164-227`），同一弹层下半截突变为 `Bot Controls / Bot 权限与控制`（`L276-295`），而右侧详情抽屉 `gui/pages/channels/panels.go:467-516` 紧挨着把同一个成员增删列表**上下重复渲染了两遍**。
- **#077** 后端 `channel_participant` 支持多 Bot（且开机把所有启用队友塞进 `#general`，`>=2` 个 Bot 时必须 `@` 才回复），前端 `gui/pages/channels/resident_agent.go:135-137,201-224` 却只取 `members[0]` 装作单驻场 Agent（掩盖 `#general` 不自动回复的原因），点「解绑」又遍历**把频道内所有 Bot 一次性全踢光**。
- **#078** `gui/pages/channels/timeline.go:154` 只要 `!Ops.ChatProviderReady`（未配内置 Vivian API Key）就在所有含 Bot 的频道挂横幅警告“助手不可用”，哪怕频道里的 Bot 跑的是已登录的外部 `claude`/`codex` CLI；且多处头像硬传 `"orchestrator"`（`sidebar.go:356`、`header.go:18,98`、`resident_agent.go:167`）。
- **#079** 话题右侧抽屉 `ChannelPanelThread`（`gui/pages/channels/panels.go:361-413`、`gui/pages/channels/thread.go:15-75`）**从不调用 `OpChannelMessageList` 拉取话题消息**，只渲染本地内存 `ex.threadReplies`，导致 **Bot 在话题里的全部回复 100% 隐身**；同时服务端 `ListForActor` 把 `th_msg_*` 话题混进频道列表，泄漏到左侧主频道栏显示为 `# th_msg_<id>`（`gui/pages/channels/sidebar.go:232-255`）。
- **#080** 表情回应 ID 失配：服务端存 `"user:self"`，前端 `gui/pages/channels/message_row.go:173-196`、`message_tools.go:303`、`gui/pages/channels/chatui_models.go:473-502` 却硬判 `"user"`——导致**点过的表情永远无法取消**，且人类自己点的 `👀` 被当成 Bot 自动回执渲染成 `"user:self 已收到"`。
- **#081** 频道消息点「存入记忆」（`gui/pages/channels/actions.go:530-544`、`message_tools.go:378`）把消息显示昵称 `msg.Author`（如 `"You"` 或中文名，空则 `"orchestrator"`）当成 `AgentID` 存库，导致 `/agents` 面板和频道召回永远查不到。
- **#082** 频道右侧「关联工单」Tab（`gui/pages/channels/detail_tabs.go:14-36`）写的是 `if repoName == "" || ...`，导致未绑仓库的 `#general` 等频道直接倾倒全工作区所有工单。
- **#083** 新库 `agent.Open` 种子化 **0 个**档案（`#general` 开箱无任何 Bot），而 `/agents` 前端 `gui/pages/agents/state.go:273-286,511-650` 在空列表时伪造 14 个仅存在于前端内存的 `defaultSeededAgents()`（违背单一存储红线）：点开关/编辑/删除全报 `404`，一旦新建 1 个真档案其余 13 个瞬间蒸发；`/settings` 灵动岛表格也另造了 3 个 ID 不一致的假 `O-01`/`W-01`/`W-02`（`gui/pages/settings/page_general_appearance.go:71-88`）。
- **#084** `/agents` 详情卡（`gui/pages/agents/detail.go:118-127,297-357`）在当前 Agent 名下无工单时，因 `|| targetIssueID == ""` **随机抓看板上第 1 张无关工单**供用户点「评论 / 提交审阅」；`/agents` 记忆面板的外部记忆源（`EverOS` / `Nowledge Mem`）服务端永远返空，`scope = "*"` 被存为 `"agent"` 而非全局。
- **#085** 看板 `OwnerPicker`（`gui/pages/board/detail_meta.go:16-58`、`new_issue_dialog.go:64-68`）从不调 `OpAgentList`（空闲队友全部选不到），反而遍历活跃会话把**会话标题 `sess.Name`** 当作 Agent ID 提交指派。
- **#086** `/projects` 主对话（`gui/pages/projects/chat_composer.go:154-205`）虽然拉取了 `OpAgentList`，但 `buildAgentOptions` 先判断 `if len(opts.Runtimes) > 0` 直接返回裸 Runtime 列表，使 `len(opts.Agents) > 0` 分支成为死代码——**用户在 `/agents` 配置的角色档案在 `/projects` 里根本选不到**。

### I. 跨端断层：CLI / Mobile / 灵动岛（`#087`–`#093`）

- **#087** CLI `channel` 与 `chat`（`internal/cli/commands.go:474-536`、`internal/cli/run_collab.go:72-113`）发送错误的 JSON 键名（发 `channelId`/`content`/`query`/`pinned`，服务端收 `id`/`text`/`on`），导致 CLI 发消息报错、搜消息永远返回空 `[]`，且缺 `--machine`、`direct`、`thread`、`archive`、`reaction` 子命令。
- **#088** CLI `memory`、`cron`、`session approval`、`runtime refresh`（`internal/cli/run_domains.go:198-290`）请求结构与 `internal/protocol` 全面错位（`memory create/delete` 缺 `agent` 且键名写成 `title/content`；`cron create` 发 `schedule/prompt` 而非 `when/text`；`session approval` 发 `sessionId/decision` 而非 `id/taskId/toolCallId/approved`；`runtime refresh` 发 `nil` 必报 `runtime id is required`）。
- **#089** CLI `agent update`（`internal/cli/run_domains.go:248-265`）只传 `{id, name, runtime}`，而服务端 `Service.Update`（`internal/agent/service.go:397-413`）整结构覆写不合并——执行一次 CLI 更新就会**把该 Agent 自动禁用并清空其人设、模型、工号、技能与职责**。
- **#090** 桌面设置页连接器绑定（`gui/pages/settings/connectors.go:263-286`、`gui/pages/settings/outbox.go:381-391`）不给频道下拉选择器，要求用户手填随机主键 `ch_<nanoid>`。
- **#091** 移动端聊天页（`gui/mobile/screen_chat.go:97-225`）只读 `ch.Name` 回退 `ch.Id`，把所有私聊和泄漏话题渲染成裸 `"dm_<agent>"` / `"th_msg_..."`；无内联 `/approve` `/deny` 按钮、无运行态指示条，收件箱把审批项标为 `"Desktop only"`（`gui/mobile/screen_inbox.go:131`）。
- **#092** 灵动岛 `gui/host/island/island_glance.go:318-352` 只看 `Phase.Tag == Working` 不看 `Doing.Action == SessionActionWait`，把**卡在工具权限审批等待人类拍板的 Bot 标为 `NeedsHuman = false`**（在 `alertsOnly` 模式下彻底隐身、不触发脉冲提醒），且不同步 `CollabSlice` `@mention` 与 `InboxSlice.Items`（`gui/desktop/shell_host.go:108-137`）。
- **#093** 灵动岛忽略设置页保存的 `RingTone` / `ShowRuntimeBadge`（`gui/host/island/island_glance.go:124-198`），且点击 `IslandTargetOrchestrator` 行跳转 `OpenDirectChannel("orchestrator")`（`gui/desktop/registry.go:433-456`）直接 `404`。

### J. 用语表（`docs/README.md`）与架构文档失真（`#094`–`#100`）

- **#094** `Bot` 在 UI、斜杠回执、协议字段与文件名中随处可见，却在官方唯一真源 `docs/README.md:70-129` 与 `docs/concepts.md:22-35` 中**完全缺席**；同时 `/settings/models` 同一张卡片（`gui/pages/settings/cards_models.go:61-295`）对同一事物混用 `编排器`、`主力对话（Vivian）`、`主助手` 三个名字（全仓词典达 6 种叫法）。
- **#095** 用语表「不用」列被大面积违背：禁词 `worker` 写进了 SQL `CHECK` 与 `locales/en.json:1487`（`"New worker teammate"`）；禁词 `turn` 在 `en.json` 出现 10+ 处；禁词 `引擎`/`Runtime`/`运行时`、`任务`（指工单）、`对话`（移动端频道导航）、`通知`（指收件箱）、`素材`/`Media`（指媒体库）遍布 `locales/zh-Hans.json` 与 `locales/en.json`；同时频道页硬编码英文按钮（`gui/pages/channels/channel_draft.go:467,634,714`），服务端斜杠回执硬编码中文（`internal/server/channel_bot_commands.go:228-369`）。
- **#096** `docs/README.md:72-107` 用语表「代码里」列引用了 5 个根本不存在的符号（`Session.hired`、`Session.room`、`repo.max_sessions`、`Issue.hire`、角色为 `orchestrator` 的档案），并规定 `Session` 英文叫 `helper`，而 `internal/protocol/endpoints.go:138` 却把 `Agent` 叫 `"helper profile"`。
- **#097** `docs/subsystems/channel.md:10-48` 描述的 `channel_agent_binding` 表、`resident_session_id`、四门幂等写（`say/speak/post/notice` + `anyway: true`）、`hopLimit=4 & cooldown=60s`、`PassiveContext`、删消息撤回 `session_inbox`、删频道三项守卫、`CollabSlice` 100 条上限，**在现役代码中全部不存在**。
- **#098** `docs/architecture.md:31,51` 与 `docs/subsystems/app.md:11,20,27` 声称有 14 个桌面页面包（含不存在的 `gui/pages/sessions`），声称 `$VIBEVALLEY_HOME/config.json` 与 `agent/<id>/` 存角色配置（实际在 SQLite `domain_kv` 与 `<home>/skills/`、`<home>/templates/`）。
- **#099** `docs/style/naming.md:20` 写“37 张 SQLite 表（不叫 `Repo`）”，`internal/store/api.go:697,714` 写“38 tables + PostgreSQL dual-backend”，而 `internal/store/sqlite/schema.sql` 实际有 **45 张业务表**且 16 个存储类型全叫 `*Repo`。
- **#100** `docs/concepts.md:14,33` 与 `docs/subsystems/{issue,vivian,session}.md` 声称 `Cron` 触发工单 `Run`、开机补跑、自动建 `vibevalley/issue-<号>` 分支、`Grader` 轮末自动验收工单、`CommentCreate` `@mention` 自动派活、`/api/v1/issue/run/list` 接口——全未接线或不存在；且 8 篇子系统文档残留 `## 还没做的` 硬编码旧工单号（违背 `AGENTS.md` 双层 SSOT 红线）。

---

## 4. 第二轮重设计（Round-2 Rethink）：反思与 7 大硬核检验场景

### 4.1 为什么推翻第一轮方案、重做第二轮设计？

第一轮对比了两个极端，各自留有明显结构性隐患：

- **第一轮方案 A（同构参与方 + 内存调度）的盲区**：
  1. 仍保留纯内存 `channelAgentDispatcher`——未能根除 **#049 撤回竞态**、**#060 Cron 提前 `MarkRan` 丢任务**、**#062 重启重发告警**。
  2. 多 Bot 共处一室仍靠隐式规则（`1 个 Bot = 自动回，>=2 个 = 必须 @`）——这解释不了为什么用户在 `#general` 里希望「1 个值班 Bot 默认接话，另外 2 个专家 Bot 只在被 `@` 时才插嘴」，也解释不了 **#077** 的困惑。
- **第一轮方案 B（Orca 式 `AgentProfile ≠ Bot` 双实体分离）的盲区**：
  1. 照搬 Orca 拆出独立 `bot` 大表后，会重新制造 `Issue.Owner` 到底指给 `AgentProfile` 还是 `Bot`、`/agents` 和 `/bots` 两个管理页怎么切分的新割裂税，和刚拔除的 `Orchestrator vs Worker` 如出一辙。

**第二轮洞见**：真正缺失的抽象不是再拆一张平行的模板/实例双大表，也不是另造新词 `turn_queue`，而是 **将协作层角色统一正名为 `Bot`（`ActorKindBot` / `bot` 表）** + **`channel_participant` 上的一等席位策略（`reply_policy`）** + **对称双信箱原语 `inbox`（统一承载 `user` 待办通知与 `bot` 待执行唤醒）+ `outbox`（统一承载跨域事件与外部连接器可靠投递）**！

### 4.2 7 大硬核检验场景（架构验收标尺）

任何合格的 V2 设计，必须**零特判、零补丁**通过以下 7 个场景：

1. **多 Bot 频道与话题继承**：1 个默认接话 Bot + N 个按 `@` 响应的专家 Bot 共处一室互不抢话；话题 `th_*` 继承父频道 `repo`/`machine_id` 但独立持会话、不泄漏至左侧主栏；父频道改 `repo`/`machine_id` 自动级联重置所有子话题活跃会话。
2. **轮中进度、带图插话与撤回原子性**：轮中调 `channel_send` 发进度不吞终稿（#047）；带附件追问不丢图（#050）；撤回尚在队列里的消息 100% 不再触发 LLM（#049）。
3. **多车道并行审批与提问不死锁**：`@botA @botB` 同时请求工具审批或调 `AskUserQuestion` 互不覆盖（#051、#052），重启不丢，桌面/移动/微信/灵动岛四端均可拍板。
4. **零伪造身份与进程内外 MCP 同权**：进程内 `vivian` 与外部 `claude`/`codex` 持有完全一致的 `sess_*` 会话身份与 `CallerBot` 权限，彻底根除 `x-vibevalley-caller` 伪造（#438、#029）与 `vivian` 自激死循环（#028）。
5. **主动巡检闭环（Cron + Heartbeat → `Suggestion` 卡片）**：无事返回 `HEARTBEAT_OK` 零消息零红点；有事吐出结构化建议卡片（`一键执行` / `转工单` / `忽略`），不提前吞 `once` 任务（#060），重启不向微信刷屏旧告警（#062）。
6. **三大工作区心智正交**：`/projects` = 人主导的交互编码台（可选 `Bot` 档案或裸 `Runtime`，修 #086）；`/channels` = 人与多 Bot 异步值班室 + 外部微信入口 + 定时巡检台；`/board` = 结构化交付契约，工单讨论串经真实 `channel.issue_id` 外键关联（消灭虚构 `"issue-<id>"` 404 抽屉 #010）。
7. **跨端契约编译期单源锁死**：CLI、Desktop、Mobile、Island 直接共用 `internal/protocol` 请求/响应类型与 `StateFeed` 6 路切片，编译期消灭手写 JSON 字段名漂移（#087–#089）。

---

## 5. 共性零妥协减法底座（所有 V2 方案共享）

### 5.1 概念与用语表正名（`docs/README.md#用语` 目标口径）

> **为什么 `ActorKindAgent` 是错的，必须叫 `ActorKindBot`？**
> 在现仓里，`"agent"` 一词已经被四重过载：① `pkg/agent`（Go Durable 六阶段推理循环库）、② 外部编码 CLI 的统称（Claude Code / Codex 等）、③ `internal/agent`（运行时桥接引擎包）、④ 工作台里跟人平起平坐的协作主体。把协作主体命名为 **`Bot`**（`ActorKindBot = "bot"`、`CallerBot = "bot"`、SQLite `bot` 表）后，VibeValley 的核心概念真正做到严格**一词一义**：

| 概念 | 中文界面 | English | 代码标识 | 彻底淘汰的旧词 |
| :--- | :--- | :--- | :--- | :--- |
| 运行环境 | 环境 | Runtime | `RuntimeInfo`（由 `pkg/oar` 与 `pkg/agent` 驱动） | 引擎、harness、农机（非农场） |
| AI 协作者（Bot） | Bot | Bot | `Bot`（表 `bot`，`ActorKindBot = "bot"`；含名字、工号、头像、绑定的 `Runtime`+`Model`、人设、技能、工具集与记忆，可加入 `channel_participant`、接手 `Issue.Owner`、编写 `Note`、执行 `Cron`、绑定微信连接器或在 `/projects` 中被选用） | 主助手、orchestrator、worker、帮工档案、`ActorKindAgent`、`resident_agent`、驻场 Agent、`channel_agent_binding` |
| 用户 | 用户 | User | `User`（`ActorKindUser = "user"`） | — |
| 系统 | 系统 | System | `System`（`ActorKindSystem = "system"`） | 伪装的 `agent:system` |
| 执行会话 | 会话 | Session | `Session`（表 `session`，绑定 `Subject` + 可选 `bot_id` + `runtime`） | helper（非农场）、worker session |
| 一轮执行 | 一轮 | Turn / Run | `Run` | （解禁英文 `turn`） |

### 5.2 单一身份原语 `ActorRef` 与零伪造请求体

全仓统一使用无前缀的强类型 `ActorRef`，**彻底删除** `ParticipantId`、`protocol.Actor`、`ActorKindAgent`、`InboxFromOrchestrator`、`noteengine.Actor`：

```go
type ActorKind string

const (
	ActorKindUser   ActorKind = "user"
	ActorKindBot    ActorKind = "bot"
	ActorKindSystem ActorKind = "system"
)

type ActorRef struct {
	Kind ActorKind `json:"kind"`
	ID   string    `json:"id"` // 永远是裸 ID："self"、"u_123"、"shenkuo"、"claude-reviewer"、"server"（严禁 "agent:" 或 "bot:" 双前缀）
}
```

- **删除所有请求体自报身份字段**：清空 `SayRequest.From/FromName`、`MessageEdit.From`、`ReactionSet.From`、`ChannelMarkReadInput.From`、`ChannelMarkUnreadInput.From`、`ChannelDirectCreateInput.From`、`NoteCommentCreateInput.Author*`、`NoteCommentReplyInput.Author*`。
- **全局唯一作者字段**：`ChatMessage.Sender`、`Cron.By`、`Memory.Author`、`Note.By`、`NoteComment.Author`、`InboxItem.From`、`Issue.Owner`、`BacklogTriageSuggestion.Source` 全部统一为 `ActorRef`（写时由鉴权 `CallerContext` 注入，禁止客户端覆写）。

### 5.3 凭据驱动 RBAC 与会话专属 MCP 令牌（闭环 `#438` + `#025–#035`）

- **`Caller` 枚举坍缩为 3 值**：`CallerUser | CallerBot | CallerRemote`（删除 `CallerOrchestrator` 与 `CallerSession`）。
- **会话专属 MCP 令牌（`SessionTokenRegistry`）**：
  - 每次打开 live `sess_*` 会话时签发 256-bit 内存短令牌 `vv_mcp_<rand>`，绑定 `{SessionID, BotID *string, Runtime, UserID, Subject, Toolsets, DisallowedTools}`；会话关闭或重启即失效。
  - 当 `BotID != nil` 时，写操作统一署名 `ActorRef{Kind: ActorKindBot, ID: *BotID}`。
  - 当 `BotID == nil`（在 `/projects` 不选 `Bot`、临时用裸 `Runtime` 开启的交互式编码会话）时，`/mcp` 仍以 **`CallerBot`** 身份运行（**绝不降级/提权为 `CallerUser`**！），审计与写入署名 `ActorRef{Kind: ActorKindBot, ID: sess.Runtime}` 并附 `SessionID`，且禁止调用非本会话归属的 `channel_send`。
  - **外部 OAR 运行时**：仅注入 `Authorization: Bearer vv_mcp_<token>`，**完全删除** `X-VibeValley-Caller` 与 `X-VibeValley-Session-Id` 读取逻辑。
  - **进程内 `vivian`**：`ConversationID` 强制等于 SQLite `sess_*`（彻底废除 `"worker:vv-*"`），工具调用包裹同一 `WithSessionPrincipal(ctx, principal)`——RBAC 权限、`channel_send` 署名、`Crew` 父子会话树与外部 CLI **100% 同构**。
  - **外部 IDE `runtime.mcp.install`**：为全部 5 个宿主（Antigravity、Claude、Codex、Cursor、Pi）统一写入受控 `Authorization: Bearer <scoped_token>`（显式选择 `CallerUser` 或受限 `CallerBot` 作用域）。
- **单一 `ToolSpec` 注册表 + Fail-Closed RBAC**：
  - 在 `internal/server/mcp_tools.go` 收口 `{Name, Namespace, Endpoint, ReadOnly, Destructive, Schema, Handler}`，消除 4 处手工同步。
  - `Endpoint.Can` 是唯一权限真源，未登记策略一律 fail-closed 拒绝；`resource_read` 与普通工具走完全相同的 `AuthorizeEndpoint` 与会话范围隔离（仅限自身/父工单/`blockedBy`/所属频道）。
  - `checkEndpointPolicy` 移除 `CallerUser` 短路特权；Team 模式 `isAdminOnlyOp` 收口至显式白名单（`machine.exec`、`bot.*` / 原 `agent.*`、`skill.*`、`runtime.*`、`computer.killSwitch`、`connector.*` 全量仅限 `admin/owner`），并让 `vv_pat_*` 的 `Principal.Scope` 真正参与校验。

### 5.4 `Session` 五轴坍缩为单轴 `Subject` + 持久交互挂起态

- **删除死表 `session_run`**（#042）。
- **重构 `session` 表**（删 `controller`、`role`、`mode`、`departed`、`policy` 内重复的 `permissionMode`；并将冗余的 `'workspace'` 合并进 `'project'`，`subject_kind` 只留 3 个正交值）：

```sql
CREATE TABLE session (
    id                 TEXT PRIMARY KEY,
    subject_kind       TEXT NOT NULL CHECK (subject_kind IN ('project', 'issue', 'channel')),
    subject_id         TEXT NOT NULL,
    bot_id             TEXT REFERENCES bot(id) ON DELETE SET NULL,
    runtime            TEXT NOT NULL,
    repo               TEXT,
    machine_id         TEXT NOT NULL DEFAULT 'local',
    permission_mode    TEXT NOT NULL DEFAULT 'plan' CHECK (permission_mode IN ('plan', 'ask', 'acceptEdits', 'bypass')),
    phase              TEXT NOT NULL DEFAULT 'resting' CHECK (phase IN ('resting', 'working', 'closed')),
    pending_action     TEXT CHECK (pending_action IN ('approval', 'question')),
    pending_request_id TEXT,
    title              TEXT,
    model              TEXT,
    effort             TEXT,
    spent_cents        INTEGER NOT NULL DEFAULT 0,
    archived_at        INTEGER,
    created_at         INTEGER NOT NULL,
    updated_at         INTEGER NOT NULL
);
CREATE UNIQUE INDEX session_one_active_channel_bot
    ON session (subject_id, bot_id)
    WHERE subject_kind = 'channel' AND phase <> 'closed' AND archived_at IS NULL;
```

- **统一交互挂起态**：`OnPermissionRequest` 与 `OnInteractionRequest`（`AskUserQuestion`）均写入 `session_event(type='interaction.requested', request_id=...)` 并原子置位 `session.pending_action` + `pending_request_id`；桌面、移动、频道 `/approve`/`/answer`、灵动岛统一按 `(session_id, request_id)` 精确结算，重启后 `reconcileSessionsOnBoot` 标记在途轮次 `interrupted` 并清理失效挂起请求。灵动岛只要 `pending_action IS NOT NULL` 即判定 `NeedsHuman = true`（修复 #092）。

---

## 6. Design-It-Twice v2：三套正交方案深度对比

在共享第 5 节减法底座的前提下，唯一的核心架构分叉在于：**频道内 Bot 的配置落点与异步派工机制**。

### 6.1 方案 A2：统一 `Bot` + 内存车道直驱

- **模型**：建 `bot` SQLite 表；`channel` 加 `(repo, machine_id, permission_mode, issue_id)`；删除 `session_inbox`；保留改进后的纯内存 `channelLaneDispatcher`（修复带图 `Steer`、修复轮中进度吞终稿、修复 `MessageList` 游标）。
- **优点**：改动面最小，净减 2 张表，延迟最低。
- **缺点**：重启瞬间排队消息/Cron/告警游标仍可能丢失；`MessageDelete` 需依赖内存回调同步撤回，仍有竞态窗口；多 Bot 频道缺乏显式席位策略（仍是「1 个自动回，多个必须 `@`」）。

### 6.2 方案 B2（推荐胜出方案）：极简 `Bot` + `channel_participant.reply_policy` + 对称双信箱 `inbox` / `outbox` + 内置巡检 `Cron`

**核心理念**：不拆出平行的模板/实例双大表，统一使用 **`Bot`（`ActorKindBot` / 极简 10 列 `bot` 表）** 作为全站 AI 协作者主体，把「Bot 在某个频道怎么值班」精准挂在 **`channel_participant`** 上；用 **对称双信箱原语 `inbox` + `outbox`** 彻底收拢 `session_inbox`、`outbox_item`、`connector_outbox` 与易失内存队列（不另造 `turn_queue` 新词）；将 Heartbeat 收口为一条可开关/调频的内置 `Cron`（省去独立 `maybeRunHeartbeat` 引擎与 `heartbeat_cursor` 表）。

#### 为什么统一为 `inbox` + `outbox` 双原语，而不需要单独发明 `turn_queue`？

1. **人机同构收件箱（`inbox` 一表贯通 Bot 派工与 User `InboxSlice`）**：`user` 与 `bot` 都是 `ActorRef`。投给 `bot` 的 `inbox` 行就是待执行轮次（支持 `HEARTBEAT_OK` 静默结算 `done` 零聊天脏消息、单条退避重试 `attempts` + `available_at`、原消息撤回同事务 `canceled`、以及部分唯一索引锁死单车道唯一 `working`）；投给 `user` 的 `inbox` 行（`@user` 提及、`approval`、`question`、`review`、`suggestion`、`alert`）直接驱动桌面/移动 `/inbox` 与灵动岛 `NeedsHuman` 提醒，省去 `core.InboxItems` 280 行脆弱内存拼接（根治 `#063`）。
2. **单一事务发件箱（`outbox` 一表贯通 `#259` 跨域事件与外部 IM 出站）**：合并原单用途 `outbox_item`（仅跑 `media.announcement`）与 `connector_outbox`（微信分片重试），使工单指派（`issue.assigned`）、媒体完成（`media.completed`）与外部连接器发送（`connector.weixin`）共用同一套租约（`locked_until`）、退避（`attempts` + `available_at`）与幂等键（`idempotency_key`）。

#### 关键 SQLite Schema（精确 DDL）

```sql
-- 1. Bot 从 domain_kv("agent_profile") 升格为极简强类型表（10 列，写入自动触发 SliceMaskOps | StampBots）
--    删去 code 工号、role、mode:external、voice、defaultRuntime、workdir、personaMode、duty、tags、mcpServers、env 与 2D Look 纸娃娃
CREATE TABLE bot (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    avatar      TEXT,
    runtime     TEXT NOT NULL,
    model       TEXT,
    effort      TEXT,
    prompt      TEXT NOT NULL DEFAULT '',
    skills_json TEXT NOT NULL DEFAULT '[]',
    enabled     BOOLEAN NOT NULL DEFAULT TRUE,
    updated_at  INTEGER NOT NULL
);

-- 2. Channel 收口 visibility / repo / machine_id / permission_mode / issue_id（删 channel_policy 与 domain_kv("channel/machines")）
CREATE TABLE channel (
    id              TEXT PRIMARY KEY,
    "type"          TEXT NOT NULL CHECK ("type" IN ('channel', 'direct', 'thread')),
    visibility      TEXT NOT NULL DEFAULT 'public' CHECK (visibility IN ('public', 'private')),
    is_default      BOOLEAN NOT NULL DEFAULT FALSE,
    name            TEXT,
    description     TEXT,
    repo            TEXT,
    machine_id      TEXT NOT NULL DEFAULT 'local',
    permission_mode TEXT CHECK (permission_mode IN ('plan', 'ask', 'acceptEdits', 'bypass')),
    issue_id        TEXT REFERENCES issue(id) ON DELETE SET NULL,
    parent_id       TEXT REFERENCES channel(id) ON DELETE CASCADE,
    root_id         TEXT UNIQUE,
    root_number     INTEGER,
    last_number     INTEGER NOT NULL DEFAULT 0,
    reply_count     INTEGER NOT NULL DEFAULT 0,
    revision        INTEGER NOT NULL DEFAULT 0,
    archived_at     INTEGER,
    created_at      INTEGER NOT NULL
);
CREATE UNIQUE INDEX channel_one_issue_thread
    ON channel (issue_id) WHERE "type" = 'thread' AND issue_id IS NOT NULL;

-- 3. Participant 一等席位模型（含独立 reply_policy，不再依赖全局 directory 行的 left_at）
CREATE TABLE channel_participant (
    channel_id   TEXT NOT NULL REFERENCES channel(id) ON DELETE CASCADE,
    actor_kind   TEXT NOT NULL CHECK (actor_kind IN ('user', 'bot')),
    actor_id     TEXT NOT NULL,
    reply_policy TEXT NOT NULL DEFAULT 'auto' CHECK (reply_policy IN ('auto', 'mention', 'mute')),
    notify       TEXT NOT NULL DEFAULT 'all' CHECK (notify IN ('all', 'mentions', 'none')),
    from_number  INTEGER NOT NULL DEFAULT 0,
    read_number  INTEGER NOT NULL DEFAULT 0,
    joined_at    INTEGER NOT NULL,
    left_at      INTEGER,
    PRIMARY KEY (channel_id, actor_kind, actor_id)
);

-- 4. 统一 Actor 收件箱 inbox（同时服务 user 待办通知与 bot 工作队列；替代 session_inbox 与自定义 turn_queue）
CREATE TABLE inbox (
    id              TEXT PRIMARY KEY,
    recipient_kind  TEXT NOT NULL CHECK (recipient_kind IN ('user', 'bot')),
    recipient_id    TEXT NOT NULL,
    kind            TEXT NOT NULL CHECK (kind IN (
                        'message', 'mention', 'handoff', 'cron', 'issue',
                        'approval', 'question', 'review', 'suggestion', 'alert'
                    )),
    subject_kind    TEXT NOT NULL CHECK (subject_kind IN ('channel', 'issue', 'session', 'note')),
    subject_id      TEXT NOT NULL,
    trigger_id      TEXT NOT NULL,
    idempotency_key TEXT NOT NULL UNIQUE,
    payload_json    TEXT NOT NULL DEFAULT '{}',
    status          TEXT NOT NULL DEFAULT 'pending'
                    CHECK (status IN ('pending', 'working', 'done', 'canceled', 'failed')),
    attempts        INTEGER NOT NULL DEFAULT 0,
    available_at    INTEGER NOT NULL,
    locked_until    INTEGER,
    last_error      TEXT,
    created_at      INTEGER NOT NULL,
    settled_at      INTEGER
);
CREATE UNIQUE INDEX inbox_one_working_bot_lane
    ON inbox (recipient_id, subject_kind, subject_id)
    WHERE recipient_kind = 'bot' AND status = 'working';
CREATE INDEX inbox_active_by_recipient
    ON inbox (recipient_kind, recipient_id, status, available_at, created_at);
CREATE INDEX inbox_by_trigger
    ON inbox (subject_kind, trigger_id, status)
    WHERE status = 'pending';

-- 5. 统一事务发件箱 outbox（合并 outbox_item 与 connector_outbox：承载跨域事件 #259、媒体通知与外部 IM 可靠投递）
CREATE TABLE outbox (
    id              TEXT PRIMARY KEY,
    topic           TEXT NOT NULL, -- e.g. 'issue.assigned', 'media.completed', 'connector.weixin'
    idempotency_key TEXT NOT NULL UNIQUE,
    payload_json    TEXT NOT NULL,
    ext_id          TEXT,          -- 外部回执 ID（如微信 SvrID）
    status          TEXT NOT NULL DEFAULT 'pending'
                    CHECK (status IN ('pending', 'processing', 'done', 'failed')),
    attempts        INTEGER NOT NULL DEFAULT 0,
    available_at    INTEGER NOT NULL,
    locked_until    INTEGER,
    last_error      TEXT,
    created_at      INTEGER NOT NULL,
    settled_at      INTEGER
);
CREATE INDEX outbox_claim ON outbox (topic, status, available_at, created_at)
    WHERE status IN ('pending', 'processing');
```

> 说明：不再保留独立 `heartbeat_cursor` 表与 `maybeRunHeartbeat` 专用调度器；主动巡检收口为一条默认内置、用户可改频率或关闭的普通 `Cron`（入 `inbox` 时 `recipient_kind = 'bot', kind = 'cron'`，返回 `HEARTBEAT_OK` 时直接结算 `inbox = done` 零消息零红点，有发现时写 `kind = 'suggestion'` 卡片并同时给 `user` 投递 `inbox` 待拍板）。

#### 端到端原子执行流（`sequenceDiagram`）

```mermaid
sequenceDiagram
  participant Src as "用户 / 微信 / Cron / 工单指派"
  participant Tx as "SQLite WriteTx (store)"
  participant W as "Inbox Lane Worker"
  participant Rt as "OAR 或 Vivian (sess_*)"
  participant Out as "outbox (事件与外部 IM)"

  Src->>Tx: "写入 channel_message 或提交 issue/cron 变更"
  Tx->>Tx: "按 channel_participant.reply_policy 计算受众 (剥离反引号)"
  Tx->>Tx: "同事务写入 inbox (bot 工作项 / user 通知) 与 outbox (跨域事件)"
  Tx-->>Src: "立即返回 (不阻塞于模型冷启动)"
  W->>Tx: "600ms 防抖合批 & 原子置位 status=working"
  W->>Rt: "携带 vv_mcp_<token> 执行 Turn (带图走新 Turn, 纯文本走 Steer)"
  Rt-->>W: "轮中 channel_send 进度 (不吞终稿) / interaction.requested (落盘 + 投 user inbox)"
  Rt-->>W: "Turn 结束 (终稿或 HEARTBEAT_OK 静默)"
  W->>Tx: "同事务写入回复/Suggestion 卡 + 结算 inbox=done + 推进 Cron + 写 outbox(connector.weixin)"
  Note over Src,Tx: "若消息在 pending 期被撤回/删除, 同事务 UPDATE inbox SET status='canceled'"
```

#### 方案 B2 关键规则细化

- **多 Bot 席位默认规则**：
  - `reply_policy = 'auto'`：免 `@` 自动回复人类消息（开箱 `#general` 仅种子化 1 个 `auto` 默认 Bot，其余新拉入的专家 Bot 默认 `'mention'`，**彻底终结 #077 全哑巴或抢话**）。
  - `reply_policy = 'mention'`：仅在被 `@bot` 时唤醒（或由同伴在 `maxHandoffHops = 2` 内交接）。
  - `reply_policy = 'mute'`：旁观不发言（仍可读频道历史）。
- **轮中进度与终稿防吞规则**（修复 #047）：不再因为「轮中调过 `channel_send`」就扔掉终稿；仅当 `normalize(finalText) == normalize(lastMidTurnSentText)` 时去重。
- **Cron 与内置巡检持久结算**（修复 #059–#062）：Cron 支持 `cron.repo` 优先于 `channel.repo`；仅在 `inbox` 落盘后才标记 `once` 完成（失败可重试）；巡检返回 `HEARTBEAT_OK` 静默结算 `inbox = done` 且不亮未读红点，有发现则写入 `kind = 'suggestion'` 结构化消息（附 `[一键开始]` / `[转为工单]` / `[忽略]`）并投递 `user` 的 `inbox`。
- **消息分页契约**（修复 #048）：`MessageList` 默认返回最新 N 条（按 `number ASC` 升序返回），支持显式 `Before`（向上翻页）与 `After`（增量同步）。
- **Memory 引擎收口**（修复 #064、#065）：接通已写好的 `rules.go` + `gse.go`（脱敏、300 字上限、0.8 去重、淘汰、保护 `author.kind == 'user'`），移除 `MemorySearch` 破坏 FTS5 的二次 `strings.Contains` 过滤，统一 `MemoryScope` 枚举为 `bot | repo | global`。

### 6.3 方案 B3（Orca 式全分离）：`BotTemplate / Preset` 模板表 × 独立 `Bot` 实例表 + `<home>/bots/<id>/` 文件脑

- **模型**：拆出 `bot_template` / `preset`（无状态运行模板，供 `/projects` 临时开会话或快速克隆）和 `bot`（常驻数字员工实例，独占 `<home>/bots/<id>/SOUL.md` + `MEMORY.md`、微信/Slack 账号、Cron/LookAround 规则）。
- **为什么现阶段暂缓（但保留演进兼容）**：
  - B3 的独特收益仅在「需要用**同一个** `BotTemplate / Preset` 克隆出 N 个**记忆/微信账号完全隔离**的 Bot 分身」时才成立。
  - 在 B2 上，将来若真的需要多微信账号绑定不同分身，只需在 `connector_account` 上加 `bot_id` 或在 B2 上增量引入 `bot_template` + `<home>/bots/<id>/` 文件脑即可，无需现在提前承担 `Issue.Owner` 双实体税。

### 6.4 额外剃除清单：直接整块删除、不做迁移的 8 项过度设计

以下模块与字段在全仓核验为死代码、零引用、假实现或纯仪式感，实施时**直接删除**（不做兼容或迁移）：

1. **180 行 2D 纸娃娃 `Look` 换装系统**（`internal/protocol/agent.go:188-341` 的 `Species` / `Outfit` / `OrchestratorLook` / `Build` / `Head` / `Body` / `Trim` / `Hat` / `Eye`）—— 除自身外非测试代码 0 处引用，仅保留 `Bot.Avatar`。
2. **6 张冗余 / 死 SQLite 表（收口为 3 张标准表，净减 3 张）**：
   - `pull`（12 列，全仓 0 条 SQL 查询、0 文件引用）
   - `session_run`（13 列，全仓 0 写入）
   - 旧 `session_inbox`（16 列，生产 0 调用且 SQL 自相矛盾）
   - `channel_policy`（5 列，只为存一个 `visibility`，合并入 `channel.visibility`）
   - `outbox_item`（9 列，全仓仅服务 `"media.announcement"` 唯一 topic，并入统一 `outbox`）
   - `connector_outbox`（12 列，重复实现退避重试与租约，并入统一 `outbox`）
   - *注*：仅保留/新建 `bot`、`inbox`、`outbox` 3 张职责对称的标准表（零自造 `turn_queue` 新词），**数据库总表数净减 3 张**；后续亦可评估将 `issue_comment` 并入工单关联的 1:1 `thread`。
3. **两段式 `AgentTemplate` 模板商店安装体系**（`OpAgentTemplate*`、`AgentFrom` 0 引用、`assets/server/agent/templates/` 14 目录安装仪式）—— 改为「已就绪 `Runtime` 自动暴露同名默认 Bot + 新建 Bot 弹窗内置轻量预设」。
4. **`Bot` 僵尸与越界字段**：`Code`（`O-01` / `W-01` 工号）、`Role`、`Mode: external`、`Voice`、`DefaultRuntime`、`Workdir`（归 `Project`/`Channel.repo`）、`PersonaMode`（`prompt` / `replace`）、`Duty`（与 `Prompt` 重复）、`Tags`、`McpServers`、`Env`（与 Runtime 层双源且底层未透传）。
5. **自建 `<home>/skills/` CRUD（`OpSkillCreate` / `Update` / `Delete`）**：OAR 已原生零轮次发现 `.agents/skills`、`~/.claude/skills`、`~/.codex/skills`、`~/.gemini/config/skills`，无需再造私有技能增删改查。
6. **设置页外部记忆空壳（`EverOS` / `Nowledge Mem`）**：后端 0 实现，`memory` 表同步精简 `importance`、`replaced_by`、`scope='farm'`。
7. **飞书 / QQ 假连接器界面与假 `Connected` Stub**：删掉设置页输入框与 `ConnectorIDFeishu` / `ConnectorIDQq`，仅保留真实运行的微信 iLink。
8. **6 条破损的 `Router.Subscribe` 旧事件流**：双端 UI 已全走 `StateFeed` 6 路切片，直接删除 `channel.follow`、`channel.reports`、`note.follow`、`note.suggestion.follow`、`session.watch`、`issue.watch`，仅保留协作光标 `note.presence.follow`。

---

## 7. 量化对比、红蓝对抗与 4-PR 落地蓝图

### 7.1 四方案横向对比

| 维度 | 现行混合态（否决） | 方案 A2（内存车道） | **方案 B2（推荐）** | 方案 B3（Template ≠ Bot） |
| :--- | :--- | :--- | :--- | :--- |
| **SQLite 表净变化** | 48 表（含 3 死表 + 2 套重复 outbox） | 净 `-5` 表 | **净 `-3` 表**（删 6 旧表，建 `bot` / `inbox` / `outbox`） | 净 `-1~0` 表 |
| **身份编码数量** | 7 套 | **1 套（`ActorRef`）** | **1 套（`ActorRef`）** | 1 套（`ActorKindBot`） |
| **Session 分类轴** | 5 轴 + 3 套关闭态 | **1 轴（`Subject` 3 值）+ 1 `Phase`** | **1 轴（`Subject` 3 值）+ 1 `Phase`** | 1 轴 + `bot_work` |
| **崩溃/重启防丢与撤回原子性** | 差（内存 Map + 提前 `MarkRan`） | 弱（排队消息易失） | **极强（`inbox` + `outbox` 事务入队/退避/撤回）** | 极强（`bot_work`） |
| **静默巡检与跨工单解耦** | 差（硬编码 Heartbeat 重启刷屏） | 一般 | **优（内置 `Cron` + 统一 `inbox`/`outbox`，闭环 `#259`/`#063`）** | 优 |
| **多 Bot 同室 UX** | 坏（`members[0]` + 全哑巴/抢话） | 一般（隐式数量规则） | **优（`reply_policy: auto/mention/mute`）** | 优 |
| **同一模板克隆隔离分身** | 不支持 | 需复制 `Bot` | 需复制 `Bot` | 原生支持 |
| **改造爆炸半径** | 持续腐烂 | 中 | **可控（4 个独立 PR）** | 大（重切全仓域模型） |

### 7.2 红蓝对抗审查（Red-Team / Blue-Team）

| 攻击/失效向量（Red-Team） | 防御设计（Blue-Team） | 残余风险 |
| :--- | :--- | :--- |
| 本机子进程拿到 `/mcp` 后伪造 `x-vibevalley-caller: user` 或省略 Header 越权删单 | 彻底删除 `x-vibevalley-caller` 与 `CallerUser` 默认值；仅接受绑定 `(session_id, bot_id)` 的内存随机令牌 `vv_mcp_<rand>`（`CallerBot`）；未登记工具 fail-closed 拒绝 | 同一宿主 OS 用户若读取进程内存仍可越权（属 OS 边界外） |
| Team `member` 调 `machine.exec` RCE 或传 `From: "bot:xxx"` / `"agent:xxx"` 冒充 Bot 发言 | `isAdminOnlyOp` 收口为白名单；删除全部 `req.From` 线字段，作者永远由鉴权 `CallerContext` 注入；`vv_pat_*` Scope 强制校验 | 管理员需显式授予 `admin` 才能调用本机/远端 Shell |
| 用户发 `/machine @codex` 或 Bot 回复含代码块 `` `@codex` `` 引发无限互唤与账单爆炸 | 系统回执走 `ActorKindSystem`（永不入 `inbox`）；`@mention` 解析前剥离 fenced codeblock / 行内反引号；硬锁 `maxHandoffHops = 2` | 恶意提示词诱导 Bot 连续纯文本 `@` 交接最多 2 跳即强停 |
| 频道超 200 条消息后上下文冻结、轮中发进度吞终稿、带图追问丢附件 | `MessageList` 默认取最新 N 条升序返回；仅终稿与上条进度完全同文时去重；`len(attachments) > 0` 禁用纯文本 `Steer` 改入新 `Turn` | 超长会话需配合既有上下文压缩策略 |
| 并发 `@botA @botB` 同时触发工具审批或 `AskUserQuestion`，期间服务端崩溃重启 | 挂起态落盘 `session.(pending_action, pending_request_id)` 与 `session_event`，按 `(session_id, request_id)` 路由；重启后 `reconcileSessionsOnBoot` 标 `interrupted` 并过期陈旧挂起 | 重启前的 OAR 外部进程交互需由用户重新触发一轮 |

### 7.3 4-PR 收口路线图（完整映射 `#001`–`#100`）

| PR | 主题 | 核心交付 | 覆盖问题编号 |
| :--- | :--- | :--- | :--- |
| **PR 1** | **Identity & Security Spine**（First Proof Point） | 统一 `ActorRef`（`ActorKindUser`/`ActorKindBot`/`ActorKindSystem`）、删全部 `req.From`、签发 `vv_mcp_*` 会话令牌（`CallerBot`，修复 `vivian` 自激死循环与 `Crew` ID 失配）、合并单一 `ToolSpec` fail-closed RBAC（闭环 `#438`）、消融 `CallerOrchestrator` 与 `AgentRole` 二分、修齐 Team `isAdminOnlyOp` 与 `runtime.mcp.install`、删 2D `Look` / `AgentFrom` / `OpSkillCreate/Update/Delete` 与 `endpoints.go` 死 `DryRun` | `#001`–`#003`, `#008`, `#013`–`#035`, `#074`（共 28 项） |
| **PR 2** | **Store, Session & Dual Mailbox (`inbox` / `outbox`) Engine** | 建极简 10 列 `bot` 表（删 `code`/`workdir`/`persona_mode` 等僵尸字段与 KV 漏刷）、`channel` 吸收 `visibility` 并加 `machine_id`/`issue_id`/`permission_mode`、`channel_participant` 加 `reply_policy` 并隔离通讯录、建对称双信箱 `inbox`（统一 `user` 通知与 `bot` 派工，支持 `channel`/`issue` 与退避重试，闭环 `#259`/`#063`）与 `outbox`（合并 `outbox_item` + `connector_outbox`）、删 6 张旧表（`session_run`/`session_inbox`/`pull`/`channel_policy`/`outbox_item`/`connector_outbox`）、`Session` 坍缩为 3 值 `Subject`（`project`/`issue`/`channel`）+ 持久 `pending_action` 审批/提问、修 `MessageList` 游标/排序/防吞终稿/带图插话、Heartbeat 收口为内置 `Cron`（零 `heartbeat_cursor`）、接通 `rules.go`+`gse.go`、打通 `InboxSlice` 全量 9 类与 `Suggestion` 卡片 | `#007`, `#036`–`#068`（共 34 项） |
| **PR 3** | **Desktop GUI, Mobile, Island & Connector Truthfulness** | `/channels` 改多 Bot 参与方顶栏 + 席位 `reply_policy` 菜单 + 真实话题抽屉 + 过滤 `# th_msg_*` + 修 `"user:self"` 表情回应 + 记忆保存传 `BotID` + 关联工单空仓过滤；`/agents` 统一正名为 `/bots` 平铺列表 + 删两段式 `AgentTemplate` 安装商店 + 已就绪 `Runtime` 自动暴露同名默认 Bot（删 14 个假 `defaultSeededAgents` 与随机抓工单）；`/projects` 允许选 `Bot`；`/board` 接真实 `issue_id` 话题抽屉 & `OpBotList` `OwnerPicker`；设置页频道下拉 + 删飞书/QQ 假 `Connected` 与 `EverOS`/`Nowledge` 空壳；微信附件/引用上下文；移动端 DM 标题与审批按钮；灵动岛 `pending_action` `NeedsHuman` 与设置项同步 | `#004`–`#006`, `#009`–`#012`, `#069`–`#072`, `#076`–`#086`, `#090`–`#093`（共 26 项） |
| **PR 4** | **Typed CLI, Subscriptions, Locales & Docs SSOT** | `internal/cli` 直接绑定 `internal/protocol` 强类型请求（修 `channel`/`chat`/`memory`/`cron`/`bot update`/`runtime refresh`）；删除 6 条破损旧订阅事件流（仅留 `note.presence.follow`）与双轨 `MCPServer`/`Machine` 类型；中英文词典清零禁词与双语硬编码（统一 `Bot`）；重写 `docs/README.md#用语`（确立 `Bot` / `ActorKindBot`、废除「主助手」）、`docs/concepts.md`、`docs/architecture.md`、`docs/style/naming.md` 与 `docs/subsystems/{channel,session,vivian,issue,core,app}.md` | `#073`, `#075`, `#087`–`#089`, `#094`–`#100`（共 12 项） |

- **每批门禁验证**：每批合入均须通过最窄包单测、`make check`（含 `go vet`、`mygo i18n/vet`、`cse all --strict`）与 `go run ./cmd/cse docs`；涉及桌面/移动端/灵动岛/微信链路的 PR 3 须补跑 `vv-acceptance` 实机取证。
