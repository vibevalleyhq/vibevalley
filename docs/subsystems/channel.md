# 频道与外部连接器

频道子系统（`Channel`）承载用户与多个 Bot 的协作对话（频道 `channel`、私聊 `direct`、工单话题 `thread`）。外部连接器（`internal/connector`）双向同步微信 iLink。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 频道/私聊/话题 CRUD、私有可见性、消息读写撤回、表情回应、置顶与搜索 | 工单生命周期、分拣与验收（[issue.md](issue.md)） |
| 统一 `channel_participant`（人类 + Bot 同席 + `reply_policy`）、`@mention` 代码块剥离、互 `@` 交接刹车及投递至统一 `inbox` | 执行会话唤醒、Bot 推理与并发上限（[session.md](session.md)） |
| 阅读游标、未读 `@用户` 计数与 `collab` 切片摘要投影 | 6 路核心切片推送与收件箱聚合（[core.md](core.md)） |
| `internal/connector`（微信 iLink 扫码与长轮询、入站游标、引用/附件摘要与统一 `outbox`） | SHA-256 附件落盘与媒体生成（[media.md](media.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/server/domain_channel*.go` | 频道与成员处理、四门幂等写入、消息交互、受众规划与 `reply_policy` 更新 |
| `internal/server/channel_bot_commands.go`、`internal/agent/channel_turn.go` | 频道 Bot 零 Token 指令、按 `(channelID, botID)` 串行消费 `inbox` 与回复回写 |
| `internal/connector/`、`internal/server/orchestration.go` | 微信 iLink 桥接（入站游标与出站分片）与 `ConnectorHost` 双向总线 |
| `internal/store/{channel*,connector,outbox,inbox}.go`、`internal/core/channel*.go` | 消息/`channel_participant`/投递/`inbox`/`outbox` 持久化，消息合并与侧栏排序纯规则 |
| `gui/pages/channels/` | 桌面频道、多 Bot 筹码与 `reply_policy` 弹层、私聊、工单话题 |

## 写入、刹车与连接器主线

```mermaid
flowchart LR
  IM["Weixin iLink"] <-->|"inbound cursor + chunked outbox"| Conn["internal/connector"]
  Conn <-->|"Orchestration ConnectorHost"| Write["domain_channel (say / speak / post / notice)"]
  Write --> Tx["SQL Tx: message + mentions + participant routing"]
  Tx -->|"maxAgentHandoffHops=2"| Inbox["inbox (recipient_kind='bot', serial lane)"]
  Tx --> Stream["collab slice summary + UserMentions"]
```

## 模型和不变量

- 私聊显示对方名称，空会话展示私聊提示。消息列表按加载状态区分等待与已加载空列表，返回空私聊时沿用已完成状态。输入框按当前会话内容筛选命令。
- **频道交互**　草稿按频道、讨论串按源消息隔离。首次回复才创建讨论串，取得服务端 ID 后再投递。超时或发送失败保留草稿，重试复用原发送键。成功仅清理对应版本，晚到的回包保留新输入。正文中的工单补全按字符边界替换。
- **连接与分享**　仅提供真实可用的微信 iLink 扫码连接，绑定目标频道经服务端校验存在性并保留引用与附件摘要。战报和素材共用频道选择与正文预览，按所选频道 ID 确认后发送。

- **三类通道与可见性**：默认频道 `general`（`is_default = 1`）不可归档或删除；普通频道分公开与私有（`visibility = 'private'`，仅活跃 `channel_participant` 可读写搜）。`direct` 私聊承载人机与 Team 双人对话；`thread`（`th_msg_*`）继承父频道可见性，在侧栏频道列表中过滤隐藏但保留 `UserMentions` 提醒，经 `entity_link` 的 `primary_thread` 单槽位锚定工单。
- **摘要入切片、正文按需拉取**：`collab` 切片只带活跃频道摘要与未读数，打开频道或讨论串时经 `channel.message.list` 按需拉取并由 `internal/core` 纯函数合并去重（已下线 `channel.follow` / `channel.reports` 假流）。
- 发送或编辑消息时按活跃用户的 `@handle` 去重解析提及，随正文同事务写入 `channel_mention`。团队成员不能冒用他人身份发送消息或改写他人的消息。编辑按作者 ID 校验，用户改名后仍可编辑自己的消息。编辑、删除和预览删除均校验当前频道访问权。投影器从当前访问者仍可见、未归档的频道筛出未读且尚未回复的提及，供 `collab.chat.userMentions` 和 `inbox.items` 共用。已读游标推进、撤回、移出私有频道会同步更新两处并取消该成员的活跃 `inbox` 投递。
- **统一 `ParticipantId` 与四门幂等写入**：参与者编码为 `user:<id>`、`bot:<id>`（兼容解析旧 `agent:<id>` 前缀）。`say` 按 `sendKey` 幂等（兼顾 UI 重试与 IM 入站去重）；`speak` 做 60 秒同文去重，遇未读新消息则拦抢话（除非传 `anyway: true`）；`notice` 合并系统提醒。
- **多 Bot 席位与交接刹车**：不再存在 `channel_agent_binding` 或默认驻场 `orchestrator`。每个频道通过 `channel_participant` 自由加入任意数量 Bot，各自持有 `reply_policy`（`auto` 响应人类消息 / `mention` 仅 `@` 响应 / `mute` 静默）。`@mention` 解析前剥离 Markdown 代码块/行内代码；Bot 间互 `@` 协作受 `maxAgentHandoffHops = 2` 限制（人类发言清零），同频道单 Bot 由 `inbox` 局部唯一索引 `inbox_one_working_bot_lane` 串行消费。无人值守频道/Cron/微信轮次显式置 `UserQuestions = false` 防提问挂起，默认权限按 `repoName` 或本机 `cwd` 判定。支持 `/status`、`/mode`、`/stop`、`/reset`、`/approve`、`/deny`、`/machine [id|name]`、`/bash <cmd>` 与 `!<cmd>` 零 Token 指令，回复经 `OfferChannelMessage` 同步回微信 iLink。
- **同事务撤回与删除守卫**：撤回或删消息同事务撤销 `inbox` 未消费投递项；删频道前校验未结工单、活跃会话与已绑连接器，命中任一即拒删。
- **连接器解耦与断点续发**：`internal/connector` 不导入 `internal/server`，仅经 `ConnectorHost` 交互。微信 iLink 持久化入站游标防重放，静默 60 分钟休眠。外部 IM 回复写入统一 `outbox`（topic `connector.weixin`），指数退避（30 秒起、上限 30 分钟）投递，重启续发 `pending` 分片。

## 为什么这样

- **统一 `channel_participant` 与对称双信箱**：消除独立驻场表与旧 `session_inbox`/`connector_outbox` 双重队列，人类与多 Bot 同席平等协作。
- **同步事务规划加异步队列分层**：本地发消息与 IM 收消息均直接落库返回，不被模型冷启动或公网抖动拖住写事务。

## 怎么验证

- `go test ./internal/core/... ./internal/store/... ./internal/connector/... ./internal/server/... ./gui/pages/channels/...`
