# 架构

## 总图

```mermaid
flowchart LR
  subgraph Clients[客户端]
    MAC[原生应用 apps/mac<br/>GPUI + nsh TSX]
    MOBILE[移动端 apps/mobile<br/>nsh/mobile · iOS/Android]
    CLI[命令行 vibevalley]
  end

  subgraph Server[服务端 vibevalley-server · 在应用的进程里，或单独跑]
    BRIDGE[gateway/bridge<br/>进程内的桥]
    HTTP[gateway/http + gateway/remote<br/>127.0.0.1 + 受控远程门 · /api/v1、/slice、SSE、/mcp]
    ROUTER[router.rs + app.rs + boot.rs<br/>穷尽路由 · Context · projection.rs · Outbox]
    SVC[(service/ Service + db/<br/>SQLite / PostgreSQL · 34 业务表 + 2 kit 机制表)]
    AGENT[agent/ 主助手、记忆与工具<br/>profile · memory · tool · mcp · orchestrator]
    CHAT[channel/ 频道<br/>受众路由与投递]
    ISSUE[issue/ 任务板<br/>board · family · refine · pull]
    ORCH[orchestration/ 应用编排层 L4<br/>issue · chat · cron · connector · note · voice]
    RT[runtime/ 执行运行时<br/>session · worktree]
  end

  AGENTS[(本机引擎<br/>claude、codex、ACP……)]
  DS[(DeepSeek)]

  MAC -->|命令：call| BRIDGE
  MOBILE -->|Bearer / POST| HTTP
  CLI -->|命令：HTTP POST| HTTP
  BRIDGE & HTTP --> ROUTER
  ROUTER -->|6 路域切片 StateFeed| BRIDGE -->|frame:slice:*| MAC
  ROUTER -->|SSE / JSON GET /api/v1/slice/name| CLI & MOBILE
  ROUTER --> ORCH & CHAT & AGENT & ISSUE & RT
  ORCH --> CHAT & AGENT & ISSUE & RT
  CHAT & AGENT & ISSUE & RT -->|ctx.service 事务写入 + Outbox| SVC
  SVC -->|SliceMask 唤醒| ROUTER
  RT -->|oar 会话| AGENTS
  AGENTS -->|带会话令牌 /mcp| AGENT
  AGENT --> DS
```

系统交互走两条线：

- **命令**：接口表是 `vibevalley-protocol` 的 `ENDPOINTS`（`crates/protocol/src/contract/endpoints/`）与原生端点表 `NATIVE_ENDPOINTS`（`crates/protocol/src/native.rs`）。原生应用的页面经 `gateway/bridge/` 按操作名调（[客户端](docs/subsystems/app.md#桥)），命令行与移动端经 `gateway/http/` 的 `POST /api/v1/<路径>` 调；两条路进入同一个薄入口门 `Router`（`router.rs`），携带调用上下文 `CallerContext` 并按 `EndpointId` / `NativeEndpointId` 编译期穷尽分发到对应业务域处理器。执行会话通过服务端的 `/mcp` 调工具（[频道](docs/subsystems/channel.md)）。
- **状态**：持久化状态以数据库及独立顶层数据服务 `service/`（`Service`，挂载于 `Context::service`）为唯一真源。每次事务写入返回脏切片掩码 `SliceMask`（外部投递在同一事务写入 `Outbox`），由 `StateFeed` 结合 `LiveState` 中的实时运行流与 `crates/core/src/projection.rs` 纯投影函数按需产出 6 路独立切片（`board`、`sessions`、`collab`、`inbox`、`ops`、`farm`）：桥上是 `frame:slice:<name>`，HTTP 上是 `GET /api/v1/slice/{name}`（SSE 或 JSON 快照）。

桌面宿主与服务端运行于 macOS；主 HTTP 门只听 `127.0.0.1`，另提供默认关闭的受控远程监听门（绑定 Tailscale IPv4 `100.64.0.0/10` 或开发用回环地址），供独立原生移动应用 `apps/mobile`（iOS 优先、Android 就绪）经一次性配对与持久 Bearer 令牌访问（[受控远程访问](docs/subsystems/core.md#受控远程访问)、[移动端与远程访问](docs/subsystems/app.md#移动端与远程访问)）。

## 分层

仓库目录结构见根目录 [AGENTS.md](AGENTS.md#目录)。

- **契约与环境约定（`crates/protocol` → `packages/protocol`）**：服务端与客户端唯一的共享契约，以 Rust 为源：`src/contract/` 一个概念一个文件（含 5 域切片、`FarmFrame`、`debug.rs` 的 `DebugKit` 契约、`remote.rs` 的远程访问与配对契约、强类型 `EndpointId`、`crates/protocol/src/native.rs` 的 `NativeEndpointId`、带 `CAN` 的 `SUBSCRIPTIONS`，以及 GPUI 壳 ↔ 托管界面的强类型 `host.rs`：`Host*` 帧、`HostAction`、封闭 `HostOp` 与带结果类型的宿主操作表 `HOST_ENDPOINTS`（`host_api.rs`）），`typescript.rs` 写出 `packages/protocol/src/<概念>/shapes.gen.ts` 与 `endpoints.gen.ts`（`just gen-protocol`）；`home.rs` 约定家目录、`server.json` 与语言；TS 一侧的类型、全部 Zod（`schema.gen.ts`）、端点表与订阅（`endpoints.gen.ts`，含 `OpTypes`、宿主操作 `HOST_ENDPOINTS`、`HostFrameTypes` 与 `HostEventTypes`）和客户端方法树（`client.gen.ts`）都由 Rust 生成，不手写；进程内的桥按生成的类型信任，远程门来的值才用 Zod 解码（[契约](docs/subsystems/foundation.md#契约规则和数据库)）；`@vibevalley/protocol/remote`（[transport.ts](packages/protocol/src/remote/transport.ts)）导出零平台依赖的纯 Web Fetch `HttpRemoteTransport`（支持 Bearer 鉴权、`Last-Event-ID` SSE 断线续读与 `vibevalley://pair` 深链解析）。
- **笔记与内容协同领域包（`crates/note`）**：零 `SeaORM`、零 `Context` 的 L1 内容领域内核：目录化 3+1 笔记原语（`doc`、`base`、`canvas`、`media`）骨架与路径/Manifest 护栏、30 块 `Doc` 解析/投影/Markdown 往返、Base 多维表过滤/排序/分组/汇总/公式求值、工单验收表（`acceptance.rs`）与走查对账（`review.rs`），以及内容平面 Loro 实时协同内核（`crates/note/src/collab/`：`PresenceHub` 与 `CollabDoc`，支撑全类型多人/多 Agent 实时共编）；纯双向链接解析（`links.rs`）已下沉至 `crates/core` 由 `note` 与 `work` 共同复用。
- **规则与切片投影内核（`crates/core`）**：纯函数规则与切片投影层：所有领域计算、解析、折叠与聚合的单一真源——包括 `crates/core/src/projection.rs` 的 6 路切片投影（`board`、`sessions`、`collab`、`inbox`、`ops`、`farm`）、工单排期父子日期汇总与逾期/层级投影（`schedule.rs`）、`compare` Markdown 块解析与卡片预览提取（`compare.rs`）、执行轨迹与聊天会话事件流折叠及遥测聚合（`trajectory.rs`）、双向链接解析（`links.rs`）、任务状态与阶段和可执行动作、收件箱（`crates/core/src/inbox.rs`）、简报与起草、农场的画面计算（[核心状态](docs/subsystems/core.md)）与定时任务规则（`cron/`）。
- **农场领域服务（`crates/farm`）**：收拢 Papertrails 农场的账本（`ledger.jsonl`）持久化与折叠、每日任务自动结算、田头小摊、称号与瞬态工位 `plays` 管理（`Game`），通过窄端口 `FarmHost` 与服务端 `Context` / `SeaORM` / `Repo` 彻底解耦（`crates/server/src/game.rs` 仅保留薄宿主适配）。
- **工作协作与 Agent 执行领域包（`crates/work`、`crates/execution`）**：L1 独立领域包（互不依赖且零 `SeaORM`/`Context`）：`crates/work` 通过 `CronHost`/`ConnectorStore`/`ChannelHost` 收拢仓库与 GitHub PR 发布、定时任务、外部 IM 连接器与频道线程；`crates/execution` 通过 `ProfileHost`/`MemoryHost`/`MachineHost`/`RuntimeHost`（及 `WorkspaceRepoResolver`）收拢 Agent 档案与配额、记忆召回、远端机器代理与会话执行运行时/轨迹/邮箱；`crates/server` 仅保留薄宿主适配与 L4 `orchestration/`。
- **双后端 SQL 持久化与 4 层 Crate DAG（`L0 ← L1 ← L2 ← L3`）**：`L0`（`kit`、`protocol`、`i18n`、`core`）← `L1`（`note`、`farm`、`media`、`work`、`execution`，禁止横向互赖）← `L2`（`store-sql`）← `L3`（`server`），由 `xtask/src/boundaries.rs` 在 `just audit-boundaries` 中静态锁死。
- **服务与网关（`crates/server`）**：扁平、全单数、浅层装配的 Rust 服务端：
  - **入口与浅层装配**：`main.rs` → `log::init(...)` → `create_app(config).await?` → `gateway::serve(...)`；`app.rs` 提供浅层不可变组合根 `App`、`create_app(config)` 与 `App::close()`；`boot.rs` 收拢运行时构建、主助手落座监听、频道/笔记与农场事件桥装配；`router.rs` 与 `router/glue.rs` 构成薄入口门 `Router`，收拢 `check_can`、`trace_id` span、`FaultGate`、`InvokeObserver`、订阅表鉴权以及对全部 `EndpointId` / `NativeEndpointId` 的编译期穷尽分发与端点胶水，非 RPC 流与端口拆出为薄 `GatewayPorts`；`projection.rs` 专注纯 6 路切片投影（`SliceSources`、`project_slice_json`、`finish_boot_and_start_feeds`）；`debug_sources.rs` 承载 DevTools 诊断源（`ServerDebugSources`、`build_debug_kit`）。
  - **共享地基、数据服务与可观测性**：`crates/server/src/log/` 统一日志初始化（`init`）、跨任务 span 传播（`span`、`spawn_traced`、`spawn_blocking_traced`）与 `observer`（`InvokeObserver`）；`crates/store-sql/src/db/` 收拢基于 `vibevalley_kit::db::engine` 的双后端 `Database`、`migration/` 与严格一表一文件的 `db/entity/<table_name>.rs`（全仓共 31 张业务表实体，`outbox_item` 与 `seq_counter` 由 `vibevalley-kit` 参数化 SQL 承接）；**独立顶层 `crates/store-sql/src/service/`** 提供业务视角持久化查询聚合 `Service`（`outbox`、`storage`、`channel`、`connector`、`note`、`link`、`session`、`issue`、`memory`、`cron`、`remote`），**硬规矩：`crates/store-sql/src/{db,service}/` 之外禁止出现任何 `sea_orm::`、`db::entity` 或直接 `crate::db::` 导入（统一经 `crate::service::` 引入 `DbError`、`Tx`、`DatabaseConfig`、`internal_db`），且 `service/` 禁止直接引用 `durable::entities`**；`crates/server/src/context/` 提供共享 `Context`（`ctx` 持有 `service: Arc<Service>`、`task: TaskGroup`、`live: Arc<LiveState>`、`outbox: Arc<Outbox>`、`feed: Arc<StateFeed>`、`clock: SharedClock`）以及 `error.rs`、`http.rs`、`text.rs`（零破环 trait 补丁）；`crates/server/src/storage/` 统一文件、附件、媒体输入与笔记目录（`<storage>/note/<note_id>/{manifest.json,structure/,asset/}`）存储（`Storage`）；顶层基础能力模块为 `setting.rs`、`provider.rs`、`repo/`（`local.rs`、`github.rs`、`stats.rs`）。
  - **外部接入层（`crates/server/src/gateway/`）**：整合 `api/`、`bridge/`、`http/` 与 `remote/`，提供进程内桥、本机回环 Axum HTTP/SSE 门、`/mcp`、带鉴权与 HTTP `Range` 分块流式的 `/api/v1/attachment/{id}`，以及默认关闭的受认证远程监听门（Tailscale 状态探测、5 分钟一次性配对码、按 `scope` 区分的 SHA-256 哈希 `vv_dev_*` 令牌校验与 6 类 `RemotePlatform`）；`gateway/` 只依赖 `Router` 与 `GatewayPorts`，不导入任何业务域模块。
  - **扁平深业务域（L1–L3）与应用编排层（L4 `orchestration/`）**：全部深业务域平铺于 `crates/server/src/` 顶层，目录与对外结构体一律单数（深业务域为 `<domain>::Service` 或朴素单数名 `Storage`、`Setting`、`Provider`、`Repo`、`Game`），彼此无循环依赖且不含跨领域桥接：`runtime/`（`session/` + `worktree/`，纯领域无关执行运行时，经 `SessionDriver` 与 `agent/` 解耦，零工单状态机或农场皮肤逻辑）、`agent/`（`profile/`、`memory/`、`drive.rs`、`tool/`、`mcp/`、`orchestrator/`）、`issue/`（`board`、`edit`、`family`、`refine`、`pull/`，纯工单状态机与交付，不含频道桥或晚绑定钩子）、`note/`（`manager.rs` 目录化存储与 `PageTree` + 24 块 `doc` + 多维库 `base` + 统一多人/多 Agent 实时协同 `collab` + 3+1 `NoteType` 渐进披露技能 `types` + 并列 `library` 与 `media/`，含 5 张笔记表，跨实体关联统一落入 `entity_link`）、`channel/`、`connector/`（纯外部 IM 协议适配器）、`cron/`（纯定时任务 CRUD 与日程计算）、`voice/`（纯 MOSS Live / STT 协议）、`machine/`（薄 WebSocket 与持久化适配器，委托 `vibevalley_machine` 执行远端 OAR 代理）、`debug/`（仅 `VIBEVALLEY_DEBUG=1` 启用 `DebugKit`、故障注入与纯 Rust ZIP 诊断包导出）、`game.rs`（独立持有像素农场瞬态工位状态 `plays`，仅由 `boot.rs` 的会话与实时事件桥驱动）、`fake/`；跨领域协作工作流统一收口于 L4 应用编排层 `crates/server/src/orchestration/`（`issue.rs`、`issue_chat.rs`、`session_chat.rs`、`cron.rs`、`cron_digest.rs`、`connector.rs`、`connector_digest.rs`、`notify.rs`、`note.rs`、`voice.rs`）；无环依赖、L0–L4 分层 DAG、零破环 trait 补丁与 `no-db-outside-service` 边界由 `just audit-boundaries`、`just audit-arch` 与 `just audit-uml`（`uml arch --strict`）静态守住（[xtask/src/boundaries.rs](xtask/src/boundaries.rs)）。
- **Ring 0 通用基础框架与运行引擎（`crates/kit`、`crates/oar`、`crates/machine`、`crates/agent`、`crates/rich`、`crates/engines`）**：工作区遵循四环分层拓扑（Ring 0 `crates/kit` → Ring 1 `crates/{protocol,core,i18n}` → Ring 2 `crates/{oar,machine,agent,realtime,rich,engines,git,files,mcp}` → Ring 3 `crates/{server,cli}` 与 `apps/mac`）。`crates/kit`（`vibevalley-kit`，`default=[]`，零工作区依赖、零 ORM 实体、零可变全局状态）收敛全仓通用的系统工程原语：`rt`（进程级共享 Tokio 运行时 `vibevalley-io-{n}`）、`core`（`Clock`/`ManualClock`/`Secret`/`RetryPolicy`/UTF-16 截断/`ErrorClass`/`DirtyMask`）、`sync`（`loom` 垫片、无泄漏自动回收 `KeyLock<K>`、`FlightGroup`、`WakeGate`、`AsyncTeardownGate`）、`cache`（强制 `NonZeroUsize` 上限的 `LruCache`/`ShardedLruCache`/`TtlCache`/`ReadThrough`）、`trace`（`init_subscriber`/`spawn_traced`/`ObserverSlot`）、`task`（`TaskGroup`/`Ticker`/纯 5 段 `CronExpr`/`CronScheduler`/`QuotaPool`/`DirLease`）、`queue`（`KeyedLane`/`BatchCoalescer`/`ThrottleGate`/`BoundedSink`/`LagGuard`/事务性 `outbox`），以及按需特性 `storage`（`storage-fs`/`storage-s3`）、`db`（`db-sql`/`postgres`）与 `net`（`net-client`/`net-gateway`）；各运行时能力由独立 crate 直接提供：`crates/oar`（Claude Code、Codex、ACP、自研 `vibevalley` 与 scripted，基于 `vibevalley_kit::trace::ObserverSlot` 零开销观测钩子与 `oar-voyage/3` 记录流）、`crates/machine`（`LocalMachine` 与 `RemoteMachine` OAR 代理）与自研 `crates/agent`（经工作区 `reqwest` 与 `vibevalley_kit::core::RetryPolicy` 接 DeepSeek，[自研 agent](docs/subsystems/brain.md)）；`crates/rich` 基于 `crates/engines/{onig,pele,shiki,export}` 提供原生富内容组件与文本引擎（`engine/{canvas,chart,genui,pinyin,whiteboard}`，其中 `canvas` 专注静态 JSON Canvas 1.0 SVG 渲染，交互白板编辑由 `whiteboard` 承接），[icon.rs](crates/rich/src/icon.rs) 亦作为 97 枚 reicons 矢量路径的单一事实源供 [icons.ts](scripts/gen/icons.ts) 导出给 `<Canvas>` + `Path2D` 回退。
- **存储（SQLite / PostgreSQL + 文件）**：服务端全业务表与持久执行引擎统一使用 `SeaORM` + `SeaQuery` 双后端架构，连接池配置与 SQLite WAL / PostgreSQL 调优统一收拢于 `vibevalley_kit::db::engine`（由 `vibevalley-server`、`vibevalley-agent` 与 `apps/mac/crates/workspace` 共同复用）；数据库基础设施位于 `crates/store-sql/src/db/`（`Database`、`migration/`、严格一表一文件的 `entity/` 共 31 张业务表），全部业务查询收拢于独立顶层 `crates/store-sql/src/service/`（`Service`，挂载于 `Context::service`），机制表 `outbox_item` 与 `seq_counter` 经 `vibevalley_kit::{queue::outbox, db::seq}` 参数化 SQL 操作，持久执行引擎位于 `crates/agent/src/durable/`。`Database` 按 `DatabaseConfig` 支持默认本机 SQLite `server.db` 读写分离连接池或 `--database-url` / `VIBEVALLEY_DATABASE_URL` 指定的 PostgreSQL 连接池，启动自动执行 `Migrator::up`，SQLite 停机执行 `PRAGMA wal_checkpoint(TRUNCATE)` / `PRAGMA optimize`；`outbox_item`、`seq_counter`、`issue`、`session` 系列、`channel*`、5 张笔记表（`note`、`note_version`、`note_collab`、`note_change`、`note_suggestion`）、全局单向关联表 `entity_link`、媒体表与远程访问设备表（`remote_device`）都在同一数据库中。
- **客户端（`apps/mac`、`apps/mobile`、`crates/cli`）**：**前后端职责边界**：计算、解析、聚合与投影一律留在 Rust（`crates/core` / `crates/rich`），TS 侧只保留薄类型绑定、视图绑定与本地 UI 交互态（筛选、折叠、选中、草稿、拖拽预览），使桌面端、移动端与命令行/MCP 共享同一份 Rust 真源。macOS 原生应用带着服务端（外壳拆为 `apps/mac/src/shell/` 九个文件，含 `VIBEVALLEY_DEBUG=1` 门控的底边悬浮胶囊、`⇧⌥D` 浮层与独立拆窗 `devtools.rs`，独占支撑库在 `apps/mac/crates/{diorama,terminal,workspace}`），宿主只消费 `vibevalley_server::gateway::api` 窄契约而不导入任何业务域模块；工作台（`apps/mac/ui/{app,workspace,design,features,farm,infra}`，含六视图 `HostedView("devtools")` 与设置页 `/settings/remote`）是 nsh 跑的 TSX（同步原生能力经 `vibevalley/rich` 绑定），3D 纸雕农场与开场由 Rust 画（[客户端](docs/subsystems/app.md)、[农场的皮](docs/subsystems/farm.md)）；独立原生移动端 `apps/mobile/` 基于 `nsh/mobile` 提供 4 标签页（收件箱、频道、会话、任务）与 `<Canvas>` + `Path2D` 图标渲染；命令行 `vibevalley` 支持本机 `server.json` 与远程 Bearer 凭据（`auth.json`、`--server`、`--token`），提供 `vibevalley auth` 与 `vibevalley remote` 子命令。

## 核心状态

持久化数据以数据库与顶层 `service/`（`Service`）为单一真源，不维护内存影子库；实时运行状态按持久与瞬态分离，通过 `StateFeed` 投影为 6 路客户端切片（[核心状态](docs/subsystems/core.md)）：

- **事务写入 + `Outbox` + 脏掩码**：业务域通过 `ctx.service` 在同一数据库事务内提交状态变更并写入需要异步投递的 `Outbox` 条目，返回脏切片掩码 `SliceMask` 后通知 `StateFeed`。
- **瞬态进 `LiveState` 与 `game.rs`**：运行中会话的实时事件流与心跳写入 `LiveState`（`context/live.rs`），不落盘；像素农场的瞬态工位状态 `plays` 由 `game.rs` 独立持有，由 `boot.rs` 的事件桥订阅会话与实时事件更新，并在 `projection.rs` 投影 `farm` 切片时按需拼入。
- **5 域切片 + 独立 `FarmFrame`**：`StateFeed` 维护 6 路基于 `tokio::sync::watch` 的脏合并通道（`board`、`sessions`、`collab`、`inbox`、`ops`、`farm`），仅对 `SliceMask` 命中的切片做单航班合并查询并调用 `crates/core/src/projection.rs` 纯投影函数输出预编码 `Arc<str>` JSON；游戏特效只进入 `farm` 切片，静态成就列表经 `game.achievement.list` 按需查询。HTTP 门通过 `GET /api/v1/slice/{name}` 以 `WatchStream` 提供无阻塞线程的 SSE（带 `Last-Event-ID` 续读）与 JSON 快照，离线夹具与场景导出使用 `SliceBundle`。

## 单向数据流

数据和渲染只朝一个方向走：Rust 投影出切片或帧，客户端拿来展示，原生视图拿来画，结果不再绕回 Rust 重新解析。一份数据如果先被序列化、再交回给本来就拥有它的 Rust 解析，就是「回旋镖」。回旋镖会在 UI 线程上随每次渲染重复付一遍序列化和解码的开销，还会让同一条规则在两端各写一份。

常见的有这几类，各有对应的去处：

- **页面把协议实体 `JSON.stringify` 后交给 `VvCore`，让 Rust 算派生字段**：派生字段放进 `crates/core` 的投影，跟着切片或增量帧一次给出。
- **页面把 Rust 自己读得懂的数据重新拼成 JSON，交给原生视图的 `*Json` 属性**：把原始输入（例如白板笔记里 board.json 的原文）或几个标量交给原生视图，由 Rust 在进门处解码一次。
- **同一进程里的原生模块（Island、Diorama、外壳）把切片 JSON 再反序列化成 Rust 结构体**：用 `StateFeed::subscribe_typed` 直接拿 `Arc` 共享的切片结构体。
- **为了预览把 SVG 栅格化成 PNG data URL 再回传**：只在显式导出时栅格化。

这些规则由静态检查守住，报错会指向本节：

- oxlint 的 `no-bridge-stringify-boomerang` 规则（[oxlint-plugin.ts](scripts/audit/oxlint-plugin.ts)）拦截交给核心/原生桥（`coreBridge()`、`richNative()`、`*.rich()`）、`Vv*` 原生组件以及非 `Vv*` 组件 `*Json` 属性的 `JSON.stringify`；`stringifyBoomerangAllowed` 豁免名单已清零锁死。
- `just audit-arch` 的架构规则（[arch_audit.rs](xtask/src/arch_audit.rs)）禁止 `apps/mac/src` 下的 Island、Diorama 和外壳反序列化进程内切片，并限制 `rasterize_svg_to_png_data_url` 只能在导出路径调用。

## 事件流和接口

HTTP 门上命令走 `POST /api/v1/<路径>`，状态、事件和订阅走 SSE；全部路由、流、权限 `can`、受控远程访问与错误信封见[核心状态和接口](docs/subsystems/core.md)，每个接口的权限见生成的[能力表](docs/reference/capabilities.md)。主监听只听 `127.0.0.1`；远程监听默认关闭，显式开启后仅绑定 Tailscale IPv4（`100.64.0.0/10`）或开发用回环地址，并对每个请求强制校验 Bearer 令牌与 `Caller::Remote` 边界。

## 存了什么

数据分两层：Host（`$VIBEVALLEY_HOME`，默认 `~/.vibevalley`）和 Space（`$VIBEVALLEY_WORK_ROOT`，默认 `~/vibevalley-dev`，原生应用与独立服务端遵循同一约定），各放什么见[概念](docs/concepts.md#host-和-space)。

Host：

| 路径 | 内容 |
|---|---|
| `server.json` | 当前运行服务端的地址与 pid（命令行据此找本机服务端，`crates/protocol/src/home.rs`） |
| `auth.json` | 命令行远程登录凭据（权限 `0600`，由 `vibevalley auth login` 写入，存远程地址、设备标识与 Bearer 令牌） |
| `config.json` | 角色（主助手和执行角色）、技能书、引擎设置 |
| `agent-templates/<id>/` | 从本机导入的角色模板 |
| `settings.json` | 钥匙、AI 服务连接、远程访问配置（权限 `0600`） |
| `server.db` | SQLite（或通过 `--database-url` / `VIBEVALLEY_DATABASE_URL` 接入 PostgreSQL），共 31 张业务 ORM 表 + 2 张 kit 机制表（`outbox_item`、`seq_counter`）：任务、领域无关 `AgentSession`（`session`、`session_run`、`session_mailbox`、`session_event`）、定时任务（`cron`）、PR（`pull`，内置 `known_events` JSON 去重列）、频道与投递队列（`channel*`）、附件、记忆、媒体任务与媒体库、笔记与统一协同及全局单向关联表（`note`、`note_version`、`note_collab`、`note_change`、`note_suggestion`、`entity_link`）、远程已配对设备哈希表（`remote_device`）以及持久执行引擎表 |
| `issues/` | 任务板进程锁、引擎原始记录与结构化汇报文件 |
| `ledger.jsonl` | 游戏账本 |
| `records/` | 执行会话与主助手的 `oar-voyage/3` JSONL 原始记录流（`record_to`） |
| `conversations/` | `vibevalley` 引擎上执行会话的对话 |
| `agent/<角色 id>/` | 主助手的对话 `conversation.jsonl` 和 `MEMORY.md` |
| `attachments/`（`storage/`） | 附件、媒体输入以及按目录托管的笔记实体文件与版本快照（`<storage>/note/<note_id>/{manifest.json,structure/,asset/}`） |
| `debug-bundles/` | `debug.bundle.export` 导出的脱敏诊断包（`debug-bundle-*.zip`，仅 `VIBEVALLEY_DEBUG=1`） |

Space 下：
- `repos/`：仓库的 git 仓库。
- `worktrees/`：任务分支的 git worktree。

## 配置

配置的来源、优先级、校验和配置键说明见[设置和配置](docs/subsystems/setting.md#模型和不变量)。启动流程见[客户端](docs/subsystems/app.md#怎么走)。原生应用外壳自己的项目、布局和设置另存在 `~/Library/Application Support/VibeValley/state.db`。

演进至多端分布式部署的目标逻辑架构与物理部署拓扑见[目标架构与部署拓扑](docs/architecture-topology.md)，笔记目录化存储与统一实时协同细节见[Note](docs/subsystems/note.md)。
