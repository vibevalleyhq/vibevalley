# 频道与外部连接器

频道子系统（`Channel`）承载用户、主助手与执行会话对话（频道 `channel`、私聊 `direct`、工单话题 `thread`）。外部连接器（`internal/server/svc/connector`）双向同步微信 iLink、飞书与 QQ。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 频道/私聊/话题 CRUD、`channel_policy` 私有策略、消息读写撤回、表情回应、置顶与搜索 | 工单生命周期、分拣与验收（[issue.md](issue.md)） |
| 纯函数受众计算、两道 Agent 环路刹车及向 `session_inbox` 规划投递 | 执行会话唤醒、主助手推理与并发上限（[session.md](session.md)） |
| 阅读游标、未读 `@用户` 计数与 `channel.follow` 修订号增量订阅流 | 6 路核心切片推送与收件箱聚合（[core.md](core.md)） |
| `svc/connector`（微信 iLink 扫码与长轮询、飞书/QQ 桥接、入站游标与 `connector_outbox`） | SHA-256 附件落盘与媒体生成（[media.md](media.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/server/svc/channel/` | 频道与成员服务、四门幂等写入、消息交互、受众规划与关联仓库/执行机设置 |
| `internal/server/channel_resident.go`、`internal/server/svc/agent/channel_turn.go` | 按 `(channelID, agentID)` 持久复用 `SessionControllerChannel` 会话、频道成员/话题自动跟进路由与回复回写 |
| `internal/server/svc/connector/`、`internal/server/orchestration.go` | 外部 IM 桥接（微信 iLink、飞书、QQ 入站游标与出站分片）与 `ConnectorHost` 双向总线 |
| `internal/store/{channel*,connector,outbox}.go`、`internal/core/channel*.go` | 消息、`channel_participant` 成员、投递与出站队列持久化，消息合并与侧栏排序纯规则 |
| `gui/pages/channels/` | 桌面频道、AI 队友成员与仓库/执行机弹层、私聊、工单话题、无 `@` 快捷点名条与连接器配对界面 |

## 写入、刹车与连接器主线

```mermaid
flowchart LR
  IM["Weixin iLink / Feishu / QQ"] <-->|"inbound cursor + chunked connector_outbox"| Conn["svc/connector"]
  Conn <-->|"Orchestration ConnectorHost"| Write["svc/channel (say / speak / post / notice)"]
  Write --> Tx["SQL Tx: message + mentions + audience plan"]
  Tx -->|"hopLimit=4 & cooldown=60s"| Inbox["session_inbox (pending / held) + PassiveContext"]
  Tx --> Stream["collab summary slice + channel.follow rev stream"]
```

## 模型和不变量

- 私聊显示对方名称，空会话展示私聊提示。消息列表按加载状态区分等待与已加载空列表，返回空私聊时沿用已完成状态。输入框按当前会话内容筛选命令。
- **频道交互**　草稿按频道、讨论串按源消息隔离。首次回复才创建讨论串，取得服务端 ID 后再投递。超时或发送失败保留草稿，重试复用原发送键。成功仅清理对应版本，晚到的回包保留新输入。正文中的工单补全按字符边界替换。
- **连接与分享**　飞书、QQ 的登录草稿按平台隔离，密钥始终遮蔽。GitHub、MCP 与消息渠道各自显示操作结果。战报和素材共用频道选择与正文预览，按所选频道 ID 确认后发送。

- **三类通道与可见性**：默认频道 `general`（`is_default = 1`）不可归档或删除；普通频道分公开与 `channel_policy` 私有（仅活跃 `channel_participant` 可读写搜）。`direct` 私聊承载人机与 Team 双人对话；`thread` 继承父频道可见性，经 `entity_link` 的 `primary_thread` 单槽位锚定工单，重开或换队友复用同一话题。
- **摘要入切片、正文走修订号**：`collab` 切片只带近 100 个活跃频道摘要与未读数。正文由 `channel.follow` 按单调修订号增量推送（落后超 200 条发 `Reset` 触发分页重拉），分页与实时流经 `internal/core` 纯函数合并去重。
- 发送或编辑消息时按活跃用户的 `@handle` 去重解析提及，随正文同事务写入 `channel_mention`。团队成员不能冒用他人身份发送消息或改写他人的消息。编辑按作者 ID 校验，用户改名后仍可编辑自己的消息。编辑、删除和预览删除均校验当前频道访问权。投影器从当前访问者仍可见、未归档的频道筛出未读且尚未回复的提及，供 `collab.chat.userMentions` 和 `inbox.items` 共用。已读游标推进、撤回、移出私有频道会同步更新两处。团队成员订阅频道时按本人权限重新投影，失去目标频道权限后关闭该订阅。
- **统一 `ParticipantId` 与四门幂等写入**：参与者编码为 `user:<id>`、`agent:<profile>`、`session:<id>`。`say` 按 `sendKey` 幂等（兼顾 UI 重试与 IM 入站去重）；`speak` 做 60 秒同文去重，遇未读新消息则拦抢话（除非传 `anyway: true`）；`notice` 合并系统提醒。
- **纯受众计算与两道刹车**：消息落库同事务算受众。Agent 连续互唤受 `hopLimit = 4` 限制（人类发言清零跳数，触顶标 `HopLimit` 停唤）；同 Agent 60 秒内重唤同一执行会话受 `cooldown = 60s` 拦截（人类与主助手免冷却）。未即时唤醒的旁路消息入主助手 `PassiveContext`。
- **频道成员路由、话题自动跟进与多机器 OAR 会话复用**：所有频道 AI 角色统一来自 `/agents` 已启用真实队友档案（无幽灵 `orchestrator` 或单槽位绑定表）；默认频道 `general` 自动接纳已启用队友为 `channel_participant` 成员（保留用户主动移除的 `left_at` 记录），显式 `@队友` 发言会自动将该队友拉入当前群组频道。唤醒规则按通道类型收敛：`direct` 私聊直达对端队友；`thread` 话题自动跟进已发言或源消息涉及的队友（后续追问免重复 `@`）；普通 `channel` 群内恰有 1 位 AI 队友时免 `@` 自动接话，0 位或 ≥2 位时按 `@队友` 点名唤醒并在桌面输入框上方提供一键点名引导条。每个 `(channelID, agentID)` 组合直接经 `session` 表（`owner_type = 'channel'`）持久复用独立的 `SessionControllerChannel` OAR 会话（关联仓库 `repo` 默认 `acceptEdits`，无仓库默认 `plan`，切换仓库或执行机 `machineId` 时自动关闭旧会话开启新会话）。人类入站消息（含纯附件/图片消息并经 `LiveAttachment` 透传）立即打 `👀` 回应，经防抖合批（默认 600ms）串行投递；运行中实时投影 `SessionView.Phase.Working` 并优先走 OAR `SteerSession` 实时纠偏，支持受控 Agent 互 `@` 交接（上限 `maxAgentHandoffHops = 2`）、MCP `channel_send` 真实 `agent:<id>` 盖章、`/status` `/mode` `/stop` `/reset` `/approve` `/deny` `/machine` `/bash` `!<cmd>` 零 Token 指令与外部 IM 同步回写。
- **同事务撤回与删除守卫**：撤回或删消息同事务撤销 `session_inbox` 未消费投递项；删频道前校验未结工单、活跃会话与已绑连接器，命中任一即拒删。
- **连接器解耦与断点续发**：`svc/connector` 不导入 `svc/channel`，仅经 `ConnectorHost` 交互。微信 iLink 持久化入站游标防重放，静默 60 分钟休眠。外部 IM 回复先切片入 `connector_outbox`，指数退避（30 秒起、上限 30 分钟）投递，重启续发 `pending` 分片。

## 为什么这样

- **人机同频道加一单固定一话题**：省去主助手在用户与执行会话间转述的损耗，返工或换人时历史讨论不散落。
- **同步事务规划加异步队列分层**：本地发消息与 IM 收消息均直接落库返回，不被模型冷启动或公网抖动拖住写事务。

## 怎么验证

- `go test ./internal/core/... ./internal/store/... ./internal/server/svc/channel/... ./internal/server/svc/connector/... ./internal/server/... ./gui/pages/channels/...`
