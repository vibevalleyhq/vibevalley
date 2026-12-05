# 频道

频道（`Channel`）是用户、主助手与执行会话的统一对话通道，分公共频道 `channel`（默认 `general`）、私聊 `direct` 与工单话题 `thread` 三类；外部 IM（微信、飞书、QQ）经连接器绑定频道双向同步。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 频道/私聊/话题 CRUD、消息读写删、回应、置顶、附件引用、搜索与链接预览 | 工单生命周期与派活（[工单](docs/subsystems/issue.md)） |
| 纯受众计算、两道环路刹车（`dispatch.rs`）与持久投递表 `channel_delivery` | 执行会话唤醒与私聊休眠（[帮工](docs/subsystems/session.md)） |
| 阅读游标、未处理 `@用户`（`userMentions`）与 `channel.follow` 订阅流 | 收件箱汇总（[核心状态](docs/subsystems/core.md#收件箱)）、主助手生成（[助手](docs/subsystems/orchestrator.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/server/src/channel/` | `Chat` 核心、单写锁与 `PostCommitHooks`、纯受众与环路刹车（`dispatch.rs`，零依赖 `issue`/`session`/`orchestrator`） |
| `crates/server/src/connector/` | 外部 IM 连接器（入站同事务写游标，重启续发 `pending` 分片） |
| `crates/server/src/orchestration/delivery.rs` | `DeliveryRouter`（`KeyedLane<ParticipantId, _>` 保序串行分派至人/主助手/会话/工单） |
| `crates/store-sql/src/service/channel/`、`crates/core/src/channel.rs` | 双后端持久查询；消息合并与侧栏排序纯规则 |

接口见 [capabilities.md](docs/reference/capabilities.md)（`channel.*`）。

## 写入与投递主线

```mermaid
flowchart LR
  Write["say / speak / post / notice"] --> Tx["Single-Lock SQL Tx: message + mentions + plan_deliveries"]
  Tx -->|"hopLimit=4 / cooldown=60s"| Deliv["channel_delivery (pending / held)"]
  Tx --> Hooks["PostCommitHooks -> Dirty Slice + ChannelEvent"]
  Deliv --> Router["DeliveryRouter (KeyedLane per ParticipantId)"]
  Router --> Human["HumanAdapter (Inbox / Connector)"]
  Router --> Agent["AgentAdapter (Orchestrator / SessionChat / IssueChat)"]
  Agent --> Seen["mark_seen + eyes reaction"]
```

## 模型和不变量

- **三类通道**：`general`（`is_default = 1`）不可归档/删除；`direct` 私聊直绑 `Session`（闲置 10 min 休眠，不建隐藏工单）；`thread` 经 `entity_link` `primary_thread` 单槽位绑定工单，重开或换人复用。
- **摘要入切片、正文走订阅**：`collab` 切片只留最近 100 频道摘要与未读数；正文经 `channel.follow` 按修订号增量补齐（落后超 200 条返 `Reset` 重拉），分页与流推共用 Rust `merge_channel_messages`。
- **统一 `ParticipantId` 与四门写入**：参与者统一 `user:<id>`/`agent:<profile>`/`session:<id>`；`say` 带 `sendKey` 幂等，`speak` 60 s 同文去重且有未读先拦（除非 `anyway: true`），`notice` 尽力通知去重。
- **两道环路刹车**：`hopLimit = 4`（仅 Agent → Agent，人类发言清零，达上限标 `HeldBy::HopLimit`）；`cooldown = 60s`（Agent 60 s 内再唤醒同一执行会话标 `HeldBy::Cooldown`，主助手与人类不受限）；非唤醒投递写入常驻主助手 `PassiveContext`。
- **撤回与删除守卫**：删消息同事务撤回 `pending` 投递与 `session_mailbox`；删频道经 `guard_removal` 汇总工单/会话/连接器拦截理由。

## 为什么这样

- **人机共处群聊、一单固定一串**：避免主助手转述失真，重开或换人上下文不散。
- **正文走修订号订阅流**：不放大核心切片，支持断线增量补齐。
- **同步策略落盘 + 异步唤醒分层**：写消息毫秒级返回，不阻塞于慢速引擎启动。

## 怎么验证

- `cargo test -p vibevalley-server --test channel --test watch`、`apps/mac/ui/app/scenarios.test.tsx`。
