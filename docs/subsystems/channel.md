# 频道

频道（`Channel`）是用户、主助手与执行会话的统一对话通道，分公共频道 `channel`（默认 `general`）、私聊 `direct` 与工单话题 `thread` 三类；外部 IM（微信、飞书、QQ）经连接器绑定频道双向同步。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 频道/私聊/话题 CRUD、消息读写删、回应、置顶、附件引用、搜索与链接预览 | 工单生命周期与派活（[工单](issue.md)） |
| 纯受众计算、两道环路刹车与统一持久收件箱 `session_inbox` | 执行会话唤醒与私聊休眠（[帮工](session.md)） |
| 阅读游标、未处理 `@用户`（`userMentions`）与 `channel.follow` 订阅流 | 收件箱汇总（[核心状态](core.md#收件箱)）、主助手生成（[助手](orchestrator.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/server/svc/channel/` | `Channel` 核心服务、消息交互、已读游标与驻场 Agent 绑定更新 |
| `internal/server/channel_resident.go`、`internal/server/svc/agent/channel_turn.go` | 频道常驻 Agent 会话复用、按 `(channelID, agentID)` 串行化投递与回复回写 |
| `internal/server/svc/connector/` | 外部 IM 连接器（入站同事务写游标，出站同步频道消息至微信/飞书/QQ） |
| `internal/store/channel.go`、`internal/store/outbox.go` | 双后端持久查询、`channel_agent_binding` 伴随表与投递队列 |
| `gui/pages/channels/`、`internal/core/channel*.go` | 桌面频道时间线、驻场 Agent/仓库绑定弹层与侧栏排序纯规则 |

接口见 [capabilities.md](../reference/capabilities.md)（`channel.*`）。

## 写入与投递主线

```mermaid
flowchart LR
  Write["say / speak / post / notice"] --> Tx["SQL Tx: message + mentions + plan_deliveries"]
  Tx -->|"hopLimit=4 / cooldown=60s"| Deliv["session_inbox (pending / held)"]
  Tx --> Hooks["PostCommit -> Dirty Slice + ChannelEvent"]
  Deliv --> Router["DeliveryRouter (per ParticipantId lane)"]
  Router --> Human["HumanAdapter (Inbox / Connector)"]
  Router --> Agent["AgentAdapter (Orchestrator / SessionChat / IssueChat)"]
  Agent --> Seen["mark_seen + eyes reaction"]
```

## 模型和不变量

- **三类通道与可见性**：`general`（`is_default = 1`）不可归档/删除；普通频道支持公开或 `channel_policy` 私有（仅 `channel_participant` 活跃成员可读/写/搜索）；`direct` 私聊支持人↔Agent 与 Team 模式人↔人（仅双方成员可见）；`thread` 继承父频道可见性并经 `entity_link` `primary_thread` 单槽位绑定工单，重开或换人复用。
- **摘要入切片、正文走订阅**：`collab` 切片只留最近 100 频道摘要与未读数；正文经 `channel.follow` 按修订号增量补齐（落后超 200 条返 `Reset` 重拉），分页与流推共用 `internal/core/channel.go` 合并规则。
- **统一 `ParticipantId` 与四门写入**：参与者统一 `user:<id>`/`agent:<profile>`/`session:<id>`；`say` 带 `sendKey` 幂等，`speak` 60 s 同文去重且有未读先拦（除非 `anyway: true`），`notice` 尽力通知去重。
- **两道环路刹车**：`hopLimit = 4`（仅 Agent → Agent，人类发言清零，达上限标 `HopLimit`）；`cooldown = 60s`（Agent 60 s 内再唤醒同一执行会话标 `Cooldown`，主助手与人类不受限）；非唤醒投递写入常驻主助手 `PassiveContext`。
- **频道驻场 Agent 绑定与微信/工单联动**：每个频道可在 `channel_agent_binding` 伴随表中绑定至多 1 个默认驻场 Agent（`orchestrator` 字段）及可选关联仓库（`repo`），并持久化复用同一个 `SessionControllerChannel` 常驻会话（`resident_session_id`）开展多轮聊天与代码调研；切换驻场 Agent 或关联仓库时自动重置 `resident_session_id`。仅 `ActorKindUser` 人类入站消息（含桌面、CLI、移动端及微信连接器入站）触发驻场唤醒，立即打 `👀` 回应并按 `(channelID, agentID)` 串行合批执行，严禁 Agent 回复自激回环；显式 `@otherAgent` 临时覆盖当轮目标而不篡改默认驻场会话；消息纯透传不强塞建单提示，Agent 通过内置 MCP（`issue_*` / `note_*`）按用户指令联动工单与笔记，回复写回频道后自动经 `OfferChannelMessage` 同步回微信等外部 IM。
- **撤回与删除守卫**：删消息同事务撤回 `session_inbox` 中对应的 `pending` 投递与信箱项；删频道汇总工单/会话/连接器拦截理由。

## 为什么这样

- **人机共处群聊、一单固定一串**：避免主助手转述失真，重开或换人上下文不散。
- **正文走修订号订阅流**：不放大核心切片，支持断线增量补齐。
- **同步策略落盘 + 异步唤醒分层**：写消息毫秒级返回，不阻塞于慢速引擎启动。

## 怎么验证

- `go test ./internal/core/... ./internal/store/... ./internal/server/... ./gui/pages/channels/...`
