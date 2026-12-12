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
| `internal/server/svc/channel/` | 频道与成员服务、四门幂等写入、受众规划与环路刹车 |
| `internal/server/svc/connector/` | 外部 IM 桥接（微信 iLink 客户端、扫码状态机、入站游标与出站分片发送器） |
| `internal/server/orchestration.go` | 绑定 `ConnectorHost` 与 `OnNewMessage`，零跨 `svc` 导入打通双向消息桥 |
| `internal/store/{channel*,connector,outbox}.go`、`internal/core/channel*.go` | 消息/成员/投递/出站队列持久化，消息合并与侧栏排序纯规则 |
| `gui/pages/channels/` | 桌面频道、私聊、工单话题与连接器配对界面 |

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

- **三类通道与可见性**：默认频道 `general`（`is_default = 1`）不可归档或删除；普通频道分公开与 `channel_policy` 私有（仅活跃 `channel_participant` 可读写搜）。`direct` 私聊承载人机与 Team 双人对话；`thread` 继承父频道可见性，经 `entity_link` 的 `primary_thread` 单槽位锚定工单，重开或换队友复用同一话题。
- **摘要入切片、正文走修订号**：`collab` 切片只带近 100 个活跃频道摘要与未读数。正文由 `channel.follow` 按单调修订号增量推送（落后超 200 条发 `Reset` 触发分页重拉），分页与实时流经 `internal/core` 纯函数合并去重。
- **统一 `ParticipantId` 与四门幂等写入**：参与者编码为 `user:<id>`、`agent:<profile>`、`session:<id>`。`say` 按 `sendKey` 幂等（兼顾 UI 重试与 IM 入站去重）；`speak` 做 60 秒同文去重，遇未读新消息则拦抢话（除非传 `anyway: true`）；`notice` 合并系统提醒。
- **纯受众计算与两道刹车**：消息落库同事务算受众。Agent 连续互唤受 `hopLimit = 4` 限制（人类发言清零跳数，触顶标 `HopLimit` 停唤）；同 Agent 60 秒内重唤同一执行会话受 `cooldown = 60s` 拦截（人类与主助手免冷却）。未即时唤醒的旁路消息入主助手 `PassiveContext`。
- **同事务撤回与删除守卫**：撤回或删消息同事务撤销 `session_inbox` 未消费投递项；删频道前校验未结工单、活跃会话与已绑连接器，命中任一即拒删。
- **连接器解耦与断点续发**：`svc/connector` 不导入 `svc/channel`，仅经 `ConnectorHost` 交互。微信 iLink 持久化入站游标防重放，静默 60 分钟休眠。外部 IM 回复先切片入 `connector_outbox`，指数退避（30 秒起、上限 30 分钟）投递，重启续发 `pending` 分片。

## 为什么这样

- **人机同频道加一单固定一话题**：省去主助手在用户与执行会话间转述的损耗，返工或换人时历史讨论不散落。
- **同步事务规划加异步队列分层**：本地发消息与 IM 收消息均直接落库返回，不被模型冷启动或公网抖动拖住写事务。

## 怎么验证

- `go test ./internal/core/... ./internal/store/... ./internal/server/svc/channel/... ./internal/server/svc/connector/... ./internal/server/...`
