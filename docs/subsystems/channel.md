# 频道

频道（`Channel`）是用户、主助手与执行会话说话的通道，分公共频道 `channel`（默认 `general`）、私聊 `direct` 与工单话题 `thread` 三类。外部 IM（微信、飞书、QQ）经连接器（`crates/work/src/connector/`）绑定频道：入站消息与游标同事务落库，换绑清除旧记录并退役待发，重启仅按序续发 `pending` 分片。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 频道、私聊、话题 CRUD，消息号与地址 `#<频道>:<消息号>` | 工单生命周期与派活（[工单](docs/subsystems/issue.md)） |
| 消息写/改/删、回应、置顶、附件引用、搜索与链接预览 | 工单/执行会话唤醒与单轮汇报（[工单](docs/subsystems/issue.md)、[帮工](docs/subsystems/session.md)） |
| 纯受众计算与环路刹车（`dispatch.rs`）及持久投递表 `channel_delivery` | 执行会话执行与私聊休眠（[帮工](docs/subsystems/session.md)） |
| 阅读游标（`channel_read_cursor`）、未处理 `@用户`（`userMentions`）与订阅流（`channel.follow`/`reports`） | 收件箱汇总（[核心状态](docs/subsystems/core.md#收件箱)）、主助手回复生成（[助手](docs/subsystems/orchestrator.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/work/src/channel/{mod,message,room,types,service,ops,model,words}.rs` | `Chat` 核心、单写锁与 `WriteTx`/`PostCommitHooks`（提交后才改镜像并广播 `ChannelEvent` 与 `subscribe_dispatches()`）、`@`/地址/搜索与链接预览 |
| `crates/work/src/channel/dispatch.rs` | 基于 `ParticipantId` 的纯受众计算（`who_hears`）、环路刹车（`hopLimit = 4`、`cooldown = 60s`）与 `plan_deliveries`，零依赖 `issue`/`session`/`orchestrator` |
| `crates/server/src/orchestration/delivery.rs` | 统一投递路由 `DeliveryRouter`（`KeyedLane<ParticipantId, _>` 保序串行），区分 `HumanAdapter` 与 `AgentAdapter`，启动或滞后时补放 `pending` `channel_delivery` |
| [频道实体](crates/store-sql/src/db/entity/channel.rs)、[频道存储](crates/store-sql/src/service/channel/mod.rs)、`crates/core/src/channel.rs` | 双后端 SeaORM 查询（8 张表：`channel`/`participant`/`message`/`mention`/`member`/`read_cursor`/`seen`/`delivery`）；消息合并 `merge_channel_messages` 与侧栏排序 `sort_channels_for_sidebar` |
| `crates/server/src/gateway/http/mod.rs`、`apps/mac/ui/infra/channelFollow.ts` | SSE 订阅流（[SSE 流](docs/subsystems/core.md#sse-流和其余路由)）与客户端分页/事件合并 |

接口见 [capabilities.md](docs/reference/capabilities.md)（`channel.*`；附件见[附件](docs/subsystems/attachment.md)）。

## 模型和不变量

### 通道、消息、顺序与订阅

- **三类通道**：`channel`（默认 `general` `is_default = 1` 不可归档/删除）；`direct`（与队友私聊直拉绑定 `Session`，独立 `contexts/` 目录，闲置 10 min 休眠，不建隐藏工单）；`thread`（工单主串经 `entity_link` `primary_thread` 单槽位绑定，重开或换人复用；消息中的 `#N`/`[[...]]`/`NoteCard` 同事务写 `entity_link` `parsed` 边）。
- **合并、排序与未读单源于 Rust**：分页（`channel.message.list`）与 `channel.follow` 共用 `merge_channel_messages`（按消息号升序、新修订号覆盖，由 `crates/protocol/golden/channel_messages.json` 钉住一致）。侧栏顺序由 `sort_channels_for_sidebar` 算：默认频道 → 未归档（自定义 `position` 升序，其余按最近活动降序）→ 已归档（归档时间降序）→ id。未读数只读 `collab` 切片的 `channelSummary`。
- **单锁写库、摘要入切片、正文走订阅**：`SpaceState.chat` 仅留最近 100 频道摘要与未处理 `userMentions`；正文经 `channel.follow` 按 `revision` 增量补齐（落后超 200 条返 `Reset` 重拉最新页）。客户端断线 1 s 起翻倍至 30 s 重连；离开频道仅留最新两页；发送中占位与失败重试收在消息流底行（`chatSay`）。
- **统一 `ParticipantId` 与四门写入**：参与者统一为 `user:<id>`/`agent:<profile>`/`session:<id>`（默认本机 `user:self`），游标与未读按参与者独立记账。写入分四门：`say`（用户，带 `sendKey` 唯一幂等）、`speak`（Agent 工具，60 s 同文去重、读串发顶层须 `confirm`、有未读先拦返最旧 3 条除非 `anyway: true`）、`post`（以指定名义落盘）、`notice`（尽力通知，`untilUserSpeaks` 去重）。
- **撤回与删除守卫**：`Chat::remove` 同事务清 `channel_mention`、将 `pending` 投递标 `withdrawn` 并经 `ChannelEvent::Removed` 触发 `withdraw_mailbox_by_message`；删频道经 `guard_removal` 汇总工单/会话/连接器拦截理由。
- **听汇报与链接预览**：开启「听汇报」时对新 `report` 消息按发送档案 `Agent.voice` 串行合成播报，无配置或通话中静默跳过；消息公网 `http(s)` 链接后台抓预览（禁内网/元数据，限 3 跳、3 s、512 KB）。

### 受众计算与环路刹车

频道与话题成员存于 `channel_member`（新/默认频道自带默认主助手）；用户发言带 `to`（须为主助手）时仅交对方。`Chat::orchestrator_in` 单处解析「这里的主助手」。`@` 菜单列在场会话、主助手、`@所有人` 与离线队友（`@agent:<id>`）；`#` 菜单插工单 `#N` 与笔记链接，工单胶囊由 `VvCore.setIssueDirectory` 原生渲染。

| 发言者与位置 | 唤醒目标 | 被动通知 |
|---|---|---|
| 用户在公共频道 | 被 `@` 对象；未 `@` 时为频道成员（主助手） | 在场执行会话 |
| 用户在私聊 / 工单串 | 私聊对象；工单串为被 `@` 对象、当前执行会话与关注者 | — |
| 主助手或执行会话 | 被 `@` 对象；工单串内唤醒当前执行会话 | — |
| 执行会话回合汇报 | 失败时唤醒频道成员 | 完成时捎带摘要 |

- **两道环路刹车（`dispatch::brakes`）**：`hopLimit = 4`（仅限 Agent → Agent，自人类上次发言计，达上限标 `HeldBy::HopLimit` 并写一次 `hop_limit` 通知，人类发言清零）；`cooldown = 60s`（Agent 60 s 内再唤醒同一执行会话标 `HeldBy::Cooldown`，主助手与人类不受限）。非唤醒或被拦投递留 `channel_delivery`（`wakes = 0`），常驻主助手写入持久 `PassiveContext` 随下次唤醒带出。

## 怎么走

1. `Chat::say` 在单写锁事务内写入消息、提及与 `plan_deliveries` 产出的 `channel_delivery`（`pending`）并推游标。
2. 提交后 `PostCommitHooks` 标脏切片、广播 `ChannelEvent` 与 `subscribe_dispatches()` 即返回。
3. L4 `DeliveryRouter`（[delivery.rs](crates/server/src/orchestration/delivery.rs)）经 `KeyedLane<ParticipantId, _>` 保序消费：`HumanAdapter` 交收件箱/连接器，`AgentAdapter` 分派常驻主助手、私聊 `SessionChat` 或工单 `IssueChat`，完成后结算投递、记 `mark_seen` 并贴 👀。

## 和谁打交道

- `channel/` 零导入 `issue`/`session`/`orchestrator`；L4 编排层经事件与原语接入；收件箱读 `userMentions`，连接器/媒体库/`channel.follow` 消费 `ChannelEvent`。

## 为什么这样

- **人机共处群聊、一单固定一串**：避免主助手转述失真，重开或换人上下文不散。
- **正文走修订号订阅流**：避免放大核心切片，支持断线增量补齐。
- **同步策略落盘 + 异步唤醒分层**：写消息 < 1 ms 返回，不阻塞于慢速引擎启动。

## 怎么验证

- `crates/server/tests/{channel,watch}.rs`、`apps/mac/ui/app/{scenarios,interactions}.test.tsx`。
