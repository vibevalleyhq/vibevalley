# 频道

频道（`Channel`）是用户、助手和帮工说话的地方，含公共频道 `channel`（默认 `general` 叫「田头」）、私聊 `direct` 和工单串 `thread` 三类通道。外部聊天软件（微信、飞书、QQ）经连接器（`collab/connector`）各接到一个频道上：用户在那边对机器人说的话记成他在这个频道里说的，农场里该用户听的话（助手的话、汇报、派活、`@` 他的）在他还没在农场里读到时发到那边。

连接器按平台和外部消息标识登记入站消息。一批消息与读取游标在同一个数据库事务中保存。换绑账号时，连接器同时清除旧入站记录并退役旧待发消息。重启后只读取 `pending` 状态的出站分片，按序号投递。平台已接收但本地尚未记录回执的分片仍可能重发。[连接器存储](crates/server/src/connector/mod.rs)

## 读取频道消息

原生工作台和手机经 `channel.message.list` 读取最新一页。向前翻页时，`before` 取当前最早的消息号。客户端从已读到的最大修订号订阅 `channel.follow`。分页和事件用同一条合并规则：按消息号一条一份、升序；到达的副本修订号不比手上的旧就替换。分页和事件可能在途中交错，所以不能按到达顺序直接覆盖。规则定义在 `crates/core/src/channel.rs` 的 `merge_channel_messages`；客户端用 `@vibevalley/protocol/store` 的 `mergeChannelMessages`，由 `crates/protocol/golden/channel_messages.json` 钉住两边一致。读取分页和申报已读位置是两次调用。[工作台消息列表](apps/mac/ui/infra/channelFollow.ts) · [频道契约](crates/protocol/src/contract/endpoints/channel.rs)

## 频道顺序与未读

`collab` 切片按一个顺序发送频道，桌面侧栏、手机列表和连接器选择都照这个顺序显示，页面只做筛选、不重排。顺序由 `crates/core/src/channel.rs` 的 `sort_channels_for_sidebar` 计算：

1. 默认频道在最前。
2. 未归档的排在已归档的前面。
3. 未归档的：用户放过位置（`position`，经 `channel.update` 的 `before`）的按位置升序在前，其余按最近活动（`last.at`，没有则 `at`）从新到旧。
4. 已归档的：按归档时间从新到旧。
5. 相同时按 id。

未读总数和每个频道连同其串的未读由切片的 `channelSummary`（`unreadTotal`、`unreadUnder`）给出，这个字段总会发送，页面不自己累加。媒体页「生成中」的任务同理只读 `ops` 切片总会发送的 `mediaSummary.activeIds`。

命令行通过 HTTP `/api/v1` 访问同一频道服务。执行 `vibevalley channel message list general --limit 10` 可读取田头最近十条消息。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 频道、私聊、串的增删改查，消息号与地址 `#<频道>:<消息号>` | 工单生命周期与派活决策（[工单](docs/subsystems/issue.md)） |
| 消息写入、编辑、删除、回应、置顶、带附件、搜索与链接预览 | 投递后的工单/帮工唤醒与单轮汇报执行（[工单](docs/subsystems/issue.md)、[帮工](docs/subsystems/session.md)） |
| 纯受众计算与环路刹车（`dispatch.rs`：`who_hears`、`hopLimit`、`cooldown`）及持久待发队列表 `channel_delivery` | 会话如何跑一轮、私聊执行器休眠实现（[帮工](docs/subsystems/session.md)） |
| 阅读游标（`channel_read_cursor`）与未处理 `@用户`（`userMentions`） | 哪些未读事项提醒用户（[核心状态的收件箱](docs/subsystems/core.md#收件箱)） |
| 页面按频道的订阅流（`channel.follow`、`channel.reports`）与按修订号（`revision`）补齐 | 助手如何生成回复（[助手](docs/subsystems/orchestrator.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/server/src/channel/` | `Chat` 核心、事务保存点（`WriteTx` 挂载 `vibevalley_kit::db::tx::PostCommitHooks`）、原生异步消息写入/编辑/搜索（`message.rs`）、异步房间/投递/订阅流（`room.rs`）、DTO 与 `ChannelEvent` 定义（`types.rs`）及服务层（`service.rs`、`ops.rs`）；每条消息连同 `channel_delivery` 待发记录在同一个事务里落库，仅在事务提交后由 `PostCommitHooks` 非阻塞广播 `ChannelEvent`（`Chat::subscribe_events()`）并推送有界广播 `Chat::subscribe_dispatches()` |
| `crates/server/src/channel/dispatch.rs` | 基于统一 `ParticipantId`（`user:<id>` · `agent:<profile>` · `session:<id>`）的纯受众规则（`who_hears`）、两道环路刹车（`brakes`：`hopLimit = 4` 仅限 Agent → Agent 唤醒、`cooldown = 60s`）与 `plan_deliveries`，仅读频道模型与参与者表，零依赖 `issue`、`session` 或 `orchestrator` |
| `crates/server/src/orchestration/delivery.rs` | 统一有序投递路由 `DeliveryRouter`：基于 `vibevalley_kit::queue::KeyedLane<ParticipantId, _>` 按参与者保序串行投递并区分 `HumanAdapter`（收件箱 + 外部连接器 Outbox）与 `AgentAdapter`（工单/私聊/常驻助手 `AgentSession`，含 `wakes: false` 被动上下文信箱），启动或广播 lag 时自动补放数据库中的 `pending` `channel_delivery` |
| [频道实体](crates/store-sql/src/db/entity/channel.rs)、[频道存储](crates/store-sql/src/service/channel/mod.rs) | SeaORM + SeaQuery 双后端查询（按 `room`、`participant`、`message` 拆分子模块）。频道连接在共享数据库上读写消息、串与 `channel_delivery` |
| `crates/server/src/channel/model.rs` | 写事务在频道锁内更新镜像。回滚恢复原镜像与环路记账，提交后才向订阅者发布 |
| `crates/server/src/channel/words.rs` | `@` 识别、地址解析、搜索过滤与公网链接预览 |
| `crates/server/src/gateway/http/mod.rs` | 订阅流（SSE，`/api/v1/subscribe/<名字>`，[SSE 流](docs/subsystems/core.md#sse-流和其余路由)） |
| 表 `channel`、`channel_participant`、`channel_message`、`channel_mention`、`channel_member`、`channel_read_cursor`、`channel_seen`、`channel_delivery` | 频道与消息；`channel_seen` 是参与者在聊天之外收下的消息，`channel_delivery` 记录持久 `pending` / `delivered` / `withdrawn` / `failed` 投递 |

接口见 [capabilities.md](docs/reference/capabilities.md)（`channel.*`；附件见[附件](docs/subsystems/attachment.md)）。

## 模型和不变量

### 通道、消息与订阅

- **三种通道类型（`channel.type`）**：
  - `channel`：具名频道，可设说明、分组、排序、默认仓库和负责助手；全农场唯一默认频道（`is_default = 1`，初始 `general`）不可归档或删除。
  - `direct`：用户与单个助手或帮工档案的私聊；与帮工私聊直接拉起绑定该频道的 `Session`（用独立 `contexts/` 目录，闲置 10 分钟休眠），不建隐藏工单。
  - `thread`：挂在父频道某条消息下的串；工单主讨论串（`Issue --[primary_thread]--> Channel`）经 `entity_link` 按需单槽位绑定，重开或换执行会话复用同一串；普通频道/讨论串也可通过 `Channel --[discusses]--> Issue` 挂载多张工单，消息正文的 `#N`、`[[...]]` 与 `NoteCard` 在写库同一事务内自动写入 `entity_link`（`origin = 'parsed'`）。
- **一把锁串行写库，内存镜像提交后才改**：所有写操作在 `Chat` 的锁里串行提交，消息号从 `1` 递增（对外地址 `#<频道>:<消息号>`）；内存镜像（`model.rs`）只在事务提交后改，回滚的不留。
- **核心状态只留近期摘要，正文按频道订阅**：`SpaceState.chat` 仅保留最近 100 个频道/串摘要与全量未处理的 `userMentions`。正文经订阅流 `channel.follow({ id, after })` 读：消息增改删或置顶均递增 `revision`，重连落后 200 条以内按修订号补齐，超出则回 `Reset` 重拉最新页。
- **主动阅读与被动消费分开记账，都在聊天里**：
  - 调读取接口、自己说话推进 `channel_read_cursor.read_number`。
  - 会话收下投递的消息记进 `channel_seen`（`Chat::mark_seen`）：下游消费方（`work/issue`、`team/orchestrator`）成功交出消息后结算 `channel_delivery`、记 `channel_seen` 并贴 👀。未读（`UnreadOf`）和说话前的新鲜度（`UnseenIn`）都排除这两样。
- **统一协作参与者 `ParticipantId`，多人类与多 Agent 对等建模**：频道参与者统一使用类型化 `ParticipantId`（`user:<id>`、`agent:<profile>`、`session:<id>`，本机默认用户为 `user:self`），彻底移除单用户硬编码常量与 4 路 `DeliveryTargetKind` 分支。`channel_participant` 记 `kind`（`user`、`agent`、`system`）、名字、「家」和 agent 席位代哪个档案说话（`agent_id`）；`channel_read_cursor` 与未读/提及按具体 `ParticipantId` 独立记账，支持多人类 `@mention` 与人类对人类 / 人类对 Agent 私聊。消息的 `Actor` 由此得出（代档案说的是 `worker`，否则是 `orchestrator`）。农机、会话里的角色是 `Session` 的事，不记在聊天里；席位由所属领域排（`Chat::seat`：助手在 `channel/`，工单会话在 `orchestration/issue_chat.rs`，私聊会话在 `orchestration/session_chat.rs`）。
- **写话按要做的事分四个门，都落进同一个写**：`say`（用户的话，页面和命令行都走它，农场随之上线）、`speak`（agent 经说话工具说的话：同样的话 60 秒内是同一条，有没看过的新话先给它看、不发，读完串立刻发顶层频道要确认）、`post`（以谁的名义写进一处：它的家、带上做出来的 Artifact 或图片、服务端里跑的 agent 一轮说的话、通话里说的、工单对它的帮工说的；说话的人读到自己这句）、`notice`（农场的通知，尽力而为、不会失败；`untilUserSpeaks` 的在一处只说一次，直到用户再在那里说话）。消息的 `run` 由调用方给（工具、Artifact 的 `Maker`），频道不问会话。
- **频道只靠底座，同步路由与异步唤醒严格分层**：`channel/` 零 import `issue`、`session`、`orchestrator`。每次写入在同一个数据库事务内完成 < 1 ms 的纯策略计算（`dispatch::plan_deliveries`）并落盘 `channel_delivery`（`pending`）；若触发 `hop_limit` 则紧跟原消息写出通知；仅在事务提交后通过 `PostCommitHooks` 非阻塞广播封闭穷尽枚举 `ChannelEvent`（`Posted`、`Edited`、`Removed`、`Reacted`、`Pinned`、`UserRead`，经 `Chat::subscribe_events()` 订阅）并推送有界 `Chat::subscribe_dispatches()` 即返回，绝不等待慢速 `Board::tell_message` 或 `runtime.open`。`Chat::embed_later` 等异步外呼经 `Context::spawn` 纳入 `TaskGroup` 并以有界并发扇出。`Chat::remove` 在同一事务中清除该消息的 `channel_mention` 行并将对应 `pending` 投递标记为 `withdrawn`，提交后同步刷新 `InboxSlice` 的 `userMentions` 并通过 `ChannelEvent::Removed` 触发 `SessionChat` 按 `source_message_id` 调用 `withdraw_mailbox_by_message` 统一撤回私聊、工单与常驻助手的未领用信箱项；`Chat::preview_remove` 直接从 `channel_delivery` 统计待撤回条数。参与者的「家」（`channel_participant.home_id`，`Chat::home_of`）是空目标的去处，由工单与会话模块在开串、拉起私聊时给。删频道时查谁还指着它：频道只数自己的话题串，工单、帮工与连接器各自通过 `guard_removal` 登记理由。
- **频道「听汇报」（`reportPlayback.ts`）**：频道顶栏提供「听汇报」开关；开启后仅针对新到达的帮工 `report` 消息，读取发送档案的 `Agent.voice` 与 Speech（`moss-tts-1.5-flash`）绑定，经 `media.speech.create` + `host.speechStart` 按到达顺序严格串行排队播报（不重叠）。若档案未设音色、未配语音合成连接/Key、合成失败或 MOSS Live 通话正在占用音频，均静默跳过、绝不打断阅读且不阻塞实时通话。
- **帮工回合结束汇报**（`issue` / `session`）：失败时唤醒所在频道的成员，完成时作为摘要捎带给成员。
- **发送幂等键 `sendKey`**：用户发言带 `sendKey`（唯一索引 `(sender, send_key)`），重发返回原消息；帮工 60 秒内向同处发相同正文也自动去重。
- **消息列表**：滚到顶附近自动读上一页（同一频道只有一个在途读取，读时顶部写「正在读取」）；同一人连发的后续消息悬停时在头像位写时刻；`⌘F` 打开频道内搜索、`Esc` 关闭，结果行写命中条数；链接预览带图时画在右侧；并排打开的笔记栏可拖宽并记住宽度。
- **跟随与内存**：订阅断开后从 1 秒起翻倍、最长 30 秒重连，收到事件即复位；收到 `Reset` 时旧内容留在屏上，读到最新一页后整体替换；离开的频道只留最新两页，滚回去时再读。
- **发送中的行**：桌面输入框与消息里生成式 UI 的按钮都经同一个发送意图（`chatSay`）发出：落地前在消息下方画一行发送中的消息（正文照落地后一样渲染 Markdown），失败时原因、重试和丢弃只在这一行，输入框不再弹提示；听写的轮询只在听写进行时运行。

### 受众计算与说话防撞

输入框的 `@` 菜单列出在场的会话、助手、`@所有人`，最后是还没有会话在场的队友（以 `@agent:<id>` 插入，即服务端的规范参与者 id，标「不在此频道」）；`#` 菜单按编号或标题列工单（插入 `#12`）、按标题列笔记（插入 `[[note:<id>|标题]]`）。消息里的 `#12` 由原生 Markdown 画成工单胶囊（状态点、编号、短标题，悬停看全称和状态）：页面把看板的工单交给 `VvCore.setIssueDirectory`（[issue_chip.rs](crates/rich/src/issue_chip.rs)），返回的修订号让所有 Markdown 的胶囊重画，页面不拼标题也不判状态。

频道和串都有成员，记在同一张 `channel_member`：串的成员是开串的人、回过话的、被 `@` 的和手动加的；频道的成员是用户放进来的助手（只有助手能放），新频道和默认频道一开始就有默认助手。私聊的成员就是对面。没人点名的话发给成员，被 `@` 的另外加上；一个成员都没有的频道，要 `@` 才有人接。

用户发言可带 `to`（一个助手的档案 id）：只交给他，不交给成员，`to` 不是助手就拒绝；输入框的 `/imagegen` 用它把生图交给这里的助手（[媒体](docs/subsystems/media.md)）。

「这里的助手」（`Chat::orchestrator_in`，`T.Channel.orchestrator`）由频道一处算（`crates/server/src/channel/mod.rs`，按助手的席位认谁是助手）：私聊是对面（他是助手时），否则是频道成员里的默认助手或第一个助手，都没有就是默认助手；泛称的「@助手」、派活说明的署名、没指定人的工单和定时任务、没人收的机器事件都交给它。

| 发言者与位置 | 唤醒目标 | 被动通知（仅知晓） |
|---|---|---|
| 用户在公共频道 | 被 `@` 的对象；未 `@` 他人时为频道里的成员（用户放进来的助手） | 该频道内的在场帮工 |
| 用户在私聊 | 私聊对象（对应助手或帮工档案 `Session`） | — |
| 用户在工单串 | 被 `@` 的对象、该工单当前帮工、关注该串的对象 | — |
| 助手或帮工发言 | 被 `@` 的对象；在工单串内发言唤醒该工单当前帮工 | — |
| 帮工回合结束汇报 | 失败时唤醒所在频道的成员 | 完成时作为摘要捎带给成员 |

- **两道环路刹车（`dispatch::brakes`）**：
  - **跳数上限 `hopLimit` = 4（仅限 Agent → Agent）**：同一处（`channel:<id>`）自人类上次发言起，Agent 发言叫醒其他 Agent 累计达 4 次后，后续 Agent → Agent 唤醒标记 `HeldBy::HopLimit`（`wakes = false`）并在频道写出一次 `hop_limit` 通知（`untilUserSpeaks`），直到人类再次发言清零。人类发起的发言与 Agent → 人类 `@mention` 永不受 `hopLimit` 限制。
  - **冷却 60 秒**：Agent 发言 60 秒内再次叫醒同一帮工会话（常驻助手与人类不受冷却）标记 `HeldBy::Cooldown`。
  - 非唤醒或被拦下的投递保留在 `channel_delivery`（`status = 'pending', wakes = 0`）：对常驻助手由 `AgentAdapter` 写入持久 `MailboxSource::PassiveContext`（不唤醒），随下一次 `wakes = true` 回合带出；对帮工会话随下一次合法唤醒一并带出。
- **帮工说话前新鲜度拦截**：帮工刚读串却要发往顶层频道时先要求 `confirm`；目标通道有未读新消息时先拦截并返回最旧 3 条未读，帮工可改后再发或带 `anyway: true` 照发。
- **附件与公网链接预览**：消息只带附件的 id，存和读归[附件](docs/subsystems/attachment.md)；消息中的公网 `http(s)` 链接在后台抓取标题与摘要（拦截内网与云元数据地址，限 3 次跳转、3 秒、512KB）。

## 怎么走

**用户发送消息**

1. `Chat::say` 在单写锁内将消息、提及、关注与 `dispatch::plan_deliveries` 算出的 `channel_delivery`（`pending`，收件人为 `ParticipantId`）在同一个事务里写入库，推进发言者已读游标。
2. 事务提交后，`PostCommitHooks` 触发状态切片脏标记，非阻塞广播 `ChannelEvent`（供 `channel.follow`、素材库、`SessionChat` 与连接器订阅）并推送有界 `Chat::subscribe_dispatches()`（若触发 `hop_limit` 则紧跟写出通知）后立即返回。
3. 编排层的统一 `DeliveryRouter`（[orchestration/delivery.rs](crates/server/src/orchestration/delivery.rs)）经 `vibevalley_kit::queue::KeyedLane<ParticipantId, _>` 按参与者保序串行消费 `Chat::subscribe_dispatches()`（启动与广播滞后时自动补读数据库全部 `pending` `channel_delivery`）：`HumanAdapter` 结算人类投递并交由 `InboxSlice` / 连接器 Outbox；`AgentAdapter` 按 `ParticipantId` 统一分派给常驻助手 `AgentSession`（`wakes: false` 写入 `MailboxSource::PassiveContext`，`wakes: true` 唤醒回合）、私聊 `SessionChat` 或工单 `IssueChat`；消费完成后结算 `channel_delivery`、记 `mark_seen` 并贴 👀。

派活开串、单轮汇报与 `issue.report` 补投由 L4 编排层（[orchestration/issue_chat.rs](crates/server/src/orchestration/issue_chat.rs)）协调[工单](docs/subsystems/issue.md)与频道，私聊席位清理、删频道守卫与帮工回复桥接归 [orchestration/session_chat.rs](crates/server/src/orchestration/session_chat.rs) 与[帮工](docs/subsystems/session.md)，频道只提供 `note`、`seat`、`leave`、`thread_about` 与 `channel_delivery` 原语。

## 和谁打交道

- **工单、帮工与助手（`issue`、`session`、`orchestrator`）**：频道不 import 它们；编排层 `DeliveryRouter` 经 `Chat::subscribe_dispatches()`、`pending_deliveries_all_async`、`settle_delivery_async`、`mark_seen_async`、`react_async`、`note`、`seat` 与 `guard_removal` 异步接入；常驻助手经 `Chat::post_async` 写回复。
- **收件箱、素材库与连接器（`core`、`library`、`connector`）**：收件箱读 `userMentions`（[核心状态](docs/subsystems/core.md#收件箱)）；外部聊天连接器、素材库（含消息编辑附件同步）与 `channel.follow` 订阅流统一经 `Chat::subscribe_events()` 消费 `ChannelEvent`。

## 为什么这样

- **人与 agent 共处群聊，一张工单固定一个工单串**：帮工直接在串内汇报和提问，避免助手转述失真；重开或换人复用原串，上下文不散落。
- **消息不进 `CollabSlice`，走按修订号的订阅流**：避免数百条消息放大核心切片体积，同时支持断线后按 `revision` 增量补齐。
- **帮工说话前拦截未读，末尾汇报自动贴出**：防止多帮工并发抢答或误发顶层频道，也省去每轮末尾额外调一次说话工具。

## 怎么验证

- `crates/server/tests/channel.rs`：频道、私聊、串、消息与订阅经端点走一遍。
- `crates/server/tests/watch.rs`：写话等路由、交给帮工。
- `apps/mac/ui/app/scenarios.test.tsx`、`apps/mac/ui/app/interactions.test.tsx`：聊天页渲染与消息发送/实时推流的虚拟时钟页面测试（`nsh/test`）。
