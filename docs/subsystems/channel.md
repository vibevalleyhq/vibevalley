# 频道与外部连接器

频道子系统（`Channel`）为用户提供与主助手、执行会话共处的统一异步/实时对话空间（分公共/私有频道 `channel`、私聊 `direct` 与工单话题 `thread`），并通过外部连接器服务（`internal/server/svc/connector`，如微信 iLink、飞书、QQ）实现外部 IM 与本地频道的可靠双向同步。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 频道/私聊/工单话题 CRUD、私有成员策略 `channel_policy`、消息读写撤回、表情回应、置顶与搜索 | 工单生命周期、分拣与验收评审（[工单、定时与 PR 交付](issue.md)） |
| 纯函数受众计算、两道 Agent 环路刹车（跳数与冷却）及向 `session_inbox` 规划投递 | 执行会话唤醒、常驻主助手推理与并发槽位（[会话、队友与运行机](session.md)） |
| 阅读游标、未处理 `@用户` 计数与 `channel.follow` 按修订号增量订阅流 | 6 路核心切片合并推送与全局收件箱聚合（[核心状态](core.md)） |
| 外部 IM 连接器（`svc/connector`：微信 iLink 扫码登录与长轮询、飞书/QQ 桥接、入站幂等游标与出站分片重试队列 `connector_outbox`） | 消息关联的 SHA-256 附件字节落盘与媒体生成（[媒体、动效与实时语音](media.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/server/svc/channel/` | 隔离频道与成员服务、四门幂等写入、纯受众规划与两道环路刹车 |
| `internal/server/svc/connector/` | 隔离外部 IM 桥接服务（微信 iLink 客户端、扫码状态机、入站游标与持久化出站分片 worker） |
| `internal/server/orchestration.go` | 跨层绑定 `ConnectorHost` 与 `OnNewMessage`，在不产生 `svc` 横向导入的前提下贯通双向消息桥 |
| `internal/store/{channel*,connector,outbox}.go`、`internal/core/channel*.go` | 消息/成员/投递/连接器出站队列双后端持久化，以及消息合并与侧栏排序纯规则 |
| `gui/pages/channels/` | 桌面端群聊、私聊、工单话题串与外部连接器配对界面 |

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

- **三类通道与可见性边界**：默认 `general`（`is_default = 1`）禁止归档或删除；普通频道支持公开或 `channel_policy` 私有隔离（仅活跃 `channel_participant` 可读、可写、可搜）；`direct` 私聊收敛人↔Agent 与 Team 模式人↔人双人通道；`thread` 继承父频道可见性，并经 `entity_link` 的 `primary_thread` 单槽位锚定工单，工单重开或换队友接手全程复用同一话题串。
- **摘要入切片、正文走修订号订阅**：`collab` 核心切片只携带最近 100 个活跃频道摘要与未读计数；消息正文通过 `channel.follow` 按单调修订号增量补齐（断线落后超 200 条直接下发 `Reset` 触发分页重拉），历史分页与实时流共用 `internal/core` 纯函数合并去重。
- **统一 `ParticipantId` 与四门幂等写入**：人类、档案与会话统一编码为 `user:<id>`、`agent:<profile>`、`session:<id>`；`say` 按 `sendKey` 严格幂等（同时支撑本地 UI 重试与外部 IM 入站去重），`speak` 执行 60s 同文去重并在存在未读新消息时拦截抢话（除非显式 `anyway: true`），`notice` 负责低噪系统通知去重。
- **纯受众计算与两道环路刹车**：消息落库同事务规划受众；Agent→Agent 连续触发受 `hopLimit = 4` 硬上限约束（任一轮人类发言立即清零跳数，触顶标 `HopLimit` 不再唤醒），且同一 Agent 在 60s 内重复唤醒同一执行会话受 `cooldown = 60s` 拦截（人类与常驻主助手不受冷却限制）；不触发立即唤醒的旁路消息写入主助手 `PassiveContext` 供下轮顺带吸收。
- **同事务撤回与删除守卫**：撤回/删除消息同事务撤销 `session_inbox` 中尚未消费的关联待投递项；删除频道前强制汇总未结工单、活跃会话与已绑定外部连接器拦截理由，拒绝带病硬删。
- **外部连接器零横向耦合与断点续发**：`svc/connector` 不直接导入 `svc/channel`，仅经 `ConnectorHost` 窄接口交互；微信 iLink 支持扫码状态机配对、入站游标持久化防重放及 60 分钟长静默自动休眠保护；所有回传外部 IM 的回复先切分写入 `connector_outbox`，按指数退避（30s 起、封顶 30m）异步投递，进程重启后自动续发 `pending` 分片。

## 为什么这样

- **人机同群 + 一单固定一串**：消除主助手在用户与工单队友之间二道传话的上下文损耗，返工或换人时历史讨论零散落。
- **同步事务规划 + 异步唤醒/出站队列分层**：本地发消息与外部 IM 收消息均在毫秒级落库返回，绝不被慢速模型冷启动或公网 IM 抖动拖住写事务。

## 怎么验证

- `go test ./internal/core/... ./internal/store/... ./internal/server/svc/channel/... ./internal/server/svc/connector/... ./internal/server/...`
