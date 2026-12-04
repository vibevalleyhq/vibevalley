# 架构

## 总图

```mermaid
flowchart LR
  CLI[apps/mac · apps/mobile · vibevalley CLI]
  GW[gateway/bridge + http + remote<br/>127.0.0.1 + 受控远程门 · /api/v1 · SSE · /mcp]
  RT_CORE[router.rs + app.rs + boot.rs<br/>穷尽路由 · Context · projection.rs · Outbox]
  SVC[(crates/store-sql<br/>SQLite / PostgreSQL · 31 业务表 + 2 机制表)]
  DOM[orchestration L4 → issue · channel · agent · runtime]
  EXT[(本机引擎 claude/codex/ACP · DeepSeek)]

  CLI -->|call / HTTP POST| GW --> RT_CORE --> DOM -->|ctx.service + Outbox| SVC
  SVC -->|SliceMask| RT_CORE -->|6 路切片 StateFeed / SSE| CLI
  DOM -->|oar 会话| EXT -->|带会话令牌 /mcp| DOM
```

交互走两条线：

- **命令**：协议定义在 `crates/protocol/src/contract/endpoints/`（`ENDPOINTS`）与 `crates/protocol/src/native.rs`（`NATIVE_ENDPOINTS`）。桌面端经 `gateway/bridge/`（[客户端](docs/subsystems/app.md#桥)）、CLI 与移动端经 `POST /api/v1/<路径>` 进入薄入口门 `Router`（`router.rs`），按 `CallerContext` 与 `EndpointId` / `NativeEndpointId` 穷尽分发。执行会话经 `/mcp` 调用工具（[频道](docs/subsystems/channel.md)）。
- **状态**：持久化状态以数据库与顶层 `service/`（`Context::service`）为唯一真源。事务写入返回脏掩码 `SliceMask` 并同事务写 `Outbox`，`StateFeed` 结合 `LiveState` 与 `crates/core/src/projection.rs` 按需投影 6 路切片（`board`、`sessions`、`collab`、`inbox`、`ops`、`farm`），经 `frame:slice:<name>` 或 `GET /api/v1/slice/{name}`（SSE / JSON）推送。
- **网络边界**：桌面宿主与服务端运行于 macOS；主 HTTP 门只监听 `127.0.0.1`。受控远程监听门默认关闭，开启后仅绑定 Tailscale IPv4（`100.64.0.0/10`）或开发回环，供 `apps/mobile`（iOS / Android）经一次性配对与持久 Bearer 令牌访问（[受控远程访问](docs/subsystems/core.md#受控远程访问)、[移动端与远程访问](docs/subsystems/app.md#移动端与远程访问)）。

## 分层

目录总览见 [AGENTS.md](AGENTS.md#目录)。工作区遵循四环拓扑（Ring 0 `kit` → Ring 1 `protocol/core/i18n` → Ring 2 `oar/machine/agent/realtime/rich/engines/git/files/mcp` → Ring 3 `server/cli/apps/mac`）与 4 层持久化 DAG（`L0` `kit/protocol/i18n/core` ← `L1` `note/farm/media/work/execution` 禁横向互赖 ← `L2` `store-sql` ← `L3` `server`），由 [boundaries.rs](xtask/src/boundaries.rs) 在 `just audit-boundaries` 中静态校验。

| 层 / 包 | 职责与边界 |
|---|---|
| `crates/kit`（Ring 0） | 零工作区依赖、零 ORM 实体、零可变全局状态、`default=[]`：`rt`（共享 Tokio `vibevalley-io-{n}`）、`core`（`Clock`/`ManualClock`/`Secret`/`RetryPolicy`/`ErrorClass`/`DirtyMask`）、`sync`（`loom` 垫片、`KeyLock<K>`、`FlightGroup`、`WakeGate`、`AsyncTeardownGate`）、`cache`（有界 `LruCache`/`ShardedLruCache`/`TtlCache`/`ReadThrough`）、`trace`（`init_subscriber`/`spawn_traced`/`ObserverSlot`）、`task`（`TaskGroup`/`Ticker`/`CronExpr`/`CronScheduler`/`QuotaPool`/`DirLease`）、`queue`（`KeyedLane`/`BatchCoalescer`/`ThrottleGate`/`BoundedSink`/`LagGuard`/`outbox`）及可选 `storage`/`db`/`net`。 |
| `crates/protocol` → `packages/protocol` | 共享契约 Rust 单源：`src/contract/`（5 域切片、`FarmFrame`、`DebugKit`、`remote.rs`、`EndpointId`、`NativeEndpointId`、`SUBSCRIPTIONS`、GPUI `host.rs` / `HOST_ENDPOINTS`）与 `home.rs`（家目录、`server.json`、语言）。`just gen-protocol` 生成 TS 类型、Zod（`schema.gen.ts`）、端点表（`endpoints.gen.ts`）与客户端树（`client.gen.ts`）；进程内桥直接信任生成类型，远程门用 Zod 解码（[契约](docs/subsystems/foundation.md#契约规则和数据库)）。`@vibevalley/protocol/remote`（[transport.ts](packages/protocol/src/remote/transport.ts)）提供纯 Web Fetch `HttpRemoteTransport`（Bearer、`Last-Event-ID` 续读、`vibevalley://pair`）。 |
| `crates/core`（L0） | 纯函数规则与计算真源：6 路切片投影（`projection.rs`）、排期汇总（`schedule.rs`）、`compare` 解析（`compare.rs`）、轨迹折叠与遥测（`trajectory.rs`）、双向链接解析（`links.rs`）、工单状态、收件箱（`inbox.rs`）、简报、农场画面（[核心状态](docs/subsystems/core.md)）与定时规则（`cron/`）。 |
| `crates/note` · `farm` · `media` · `work` · `execution`（L1） | 零 SQL 实体、零 `Context`、互不依赖的领域包：`note`（3+1 原语 `doc/base/canvas/media`、30 块 Doc、Base 公式、验收表 `acceptance.rs`/`review.rs`、Loro 协同 `collab/` `PresenceHub`/`CollabDoc`）；`farm`（`ledger.jsonl`、每日任务、小摊与 `plays`，经 `FarmHost` 解耦）；`media`（媒体校验、厂商与 11 状态任务机）；`work`（经 `CronHost`/`ConnectorStore`/`ChannelHost` 管仓库、PR、定时、连接器与频道）；`execution`（经 `ProfileHost`/`MemoryHost`/`MachineHost`/`RuntimeHost`/`WorkspaceRepoResolver` 管档案、记忆、机器与会话运行时）。 |
| `crates/store-sql`（L2） | 双后端 SQLite / PostgreSQL 持久化（基于 `vibevalley_kit::db::{engine,qb,migrate}`，启动跑 `migration::up`，SQLite 停机做 `wal_checkpoint(TRUNCATE)` / `optimize`）：`db/entity/<table_name>.rs` 严格一表一文件（`sql_table!`，31 张业务表；`outbox_item` 与 `seq_counter` 由 `vibevalley-kit` 参数化 SQL 承接），`service/` 提供全部业务查询聚合 `Service`。**硬规矩**：`crates/store-sql/src/{db,service}/` 外不应导入 `db::entity` 或 `crate::db::`，且 `service/` 不应引用 `durable::entities`。 |
| `crates/agent`（`oar` · `machine` · `brain`）· `rich` · `engines`（Ring 2） | `agent/oar`（Claude Code/Codex/ACP/`vibevalley`/scripted，`ObserverSlot` 与 `oar-voyage/3`）；`agent/machine`（`LocalMachine`/`RemoteMachine` OAR 代理）；`agent/brain`（DeepSeek 经 `reqwest` + `RetryPolicy` 与 `durable/`，[自研 agent](docs/subsystems/brain.md)）；`rich` 基于 `engines/{onig,pele,shiki,export}` 提供富内容与 `engine/{canvas,chart,genui,pinyin,whiteboard}`，[icon.rs](crates/rich/src/icon.rs) 为 97 枚 reicons 路径单源供 [icons.ts](scripts/gen/icons.ts) 导出。 |
| `crates/server`（L3） | 扁平全单数服务端：`main.rs` → `log::init` → `create_app`（`app.rs`）→ `gateway::serve`；`boot.rs` 装配监听与事件桥；`router.rs` + `router/glue.rs` 守 `check_can`、`trace_id`、`FaultGate`、`InvokeObserver` 与穷尽分发（非 RPC 拆为 `GatewayPorts`）；`projection.rs` 跑 6 路投影；`debug_sources.rs` 供 DevTools；`log/` 管日志与跨任务 span；`context/` 持 `service`/`task`/`live`/`outbox`/`feed`/`clock`；`storage/` 管附件、媒体与笔记目录；`gateway/`（`api/bridge/http/remote`，含 `Range` 附件流与 6 类 `RemotePlatform`）只依赖 `Router` 与 `GatewayPorts`；顶层深业务域为 `runtime/`、`agent/`、`issue/`、`note/`、`channel/`、`connector/`、`cron/`、`voice/`、`machine/`、`debug/`（仅 `VIBEVALLEY_DEBUG=1`）、`game.rs`、`fake/` 及 `setting.rs`/`provider.rs`/`repo/`；跨领域流程统一收口于 L4 `orchestration/`（`issue`/`issue_chat`/`session_chat`/`cron`/`cron_digest`/`connector`/`connector_digest`/`notify`/`note`/`voice`），由 `just audit-boundaries`/`audit-arch`/`audit-uml` 守住。 |
| `apps/mac` · `apps/mobile` · `crates/cli` | 计算、解析、聚合与投影留在 Rust，TS 只做视图绑定与本地 UI 交互态。`apps/mac` 壳（`src/shell/` 9 文件 + `crates/{diorama,terminal,workspace}`）仅消费 `gateway::api`，内嵌服务端、`VIBEVALLEY_DEBUG=1` DevTools 与 3D 纸雕农场，工作台 `ui/` 为 nsh TSX（[客户端](docs/subsystems/app.md)、[农场的皮](docs/subsystems/farm.md)）；`apps/mobile` 为 4 标签页 `nsh/mobile` 应用；`crates/cli` 支持 `server.json` 与远程 `auth.json`（`--server`/`--token`、`auth`/`remote` 子命令）。 |

## 核心状态

持久化以 `Service` 为单一真源，不建内存影子库（[核心状态](docs/subsystems/core.md)）：

- **事务 + Outbox + 脏掩码**：业务域经 `ctx.service` 同事务提交变更与 `Outbox` 条目，返回 `SliceMask` 唤醒 `StateFeed`。
- **瞬态分离**：运行中事件流与心跳入 `LiveState`（`context/live.rs`）；农场瞬态工位 `plays` 归 `game.rs`，由 `boot.rs` 事件桥驱动并在投影 `farm` 切片时拼入。
- **6 路切片**：`StateFeed` 维护 6 路 `tokio::sync::watch` 脏合并通道，对 `SliceMask` 命中的切片单航班投影出预编码 `Arc<str>` JSON；游戏特效只进 `farm`，静态成就按 `game.achievement.list` 查询；HTTP `GET /api/v1/slice/{name}` 经 `WatchStream` 提供无阻塞 SSE（含 `Last-Event-ID`）与 JSON 快照，离线夹具用 `SliceBundle`。

## 单向数据流

数据只从 Rust 投影流向客户端展示，不应把 Rust 拥有的数据序列化后回传 Rust 重新解析（「回旋镖」）：

- 派生字段应进 `crates/core` 投影，不在页面 `JSON.stringify` 实体交给 `VvCore`。
- 原生视图 `*Json` 属性只传原始输入（如 `board.json` 原文）或标量，由 Rust 进门解码一次。
- 同进程原生模块（Island、Diorama、外壳）应用 `StateFeed::subscribe_typed` 共享 `Arc` 切片结构体，不反序列化 JSON。
- SVG 仅在显式导出时栅格化为 PNG data URL，不用于预览。

静态门禁：oxlint `no-bridge-stringify-boomerang`（[oxlint-plugin.ts](scripts/audit/oxlint-plugin.ts)，豁免名单已清零）与 `just audit-arch`（[arch_audit.rs](xtask/src/arch_audit.rs)）。

## 事件流和接口

HTTP 命令走 `POST /api/v1/<路径>`，状态与订阅走 SSE；完整路由、权限 `can`、远程访问与错误信封见 [核心状态](docs/subsystems/core.md)，接口权限见 [能力表](docs/reference/capabilities.md)。远程监听对每个请求校验 Bearer 令牌与 `Caller::Remote` 边界。

## 存了什么

数据分 Host（`$VIBEVALLEY_HOME`，默认 `~/.vibevalley`）与 Space（`$VIBEVALLEY_WORK_ROOT`，默认 `~/vibevalley-dev`），职责见 [概念](docs/concepts.md#host-和-space)。

| 位置 | 路径 | 内容 |
|---|---|---|
| Host | `server.json` / `auth.json` | 本机服务端地址与 pid（`crates/env/src/home.rs`）；CLI 远程凭据（`0600`，`vibevalley auth login`） |
| Host | `config.json` / `settings.json` / `agent-templates/<id>/` | 角色、技能、引擎设置；密钥、AI 服务与远程配置（`0600`）；本机导入的角色模板 |
| Host | `server.db` | SQLite（或 `VIBEVALLEY_DATABASE_URL` / `--database-url` 指定 PostgreSQL）：31 业务表 + 2 机制表（`outbox_item`、`seq_counter`），含工单、`AgentSession`、定时、`pull`（含 `known_events`）、频道、附件、记忆、媒体、5 张笔记表（`note*`）、全局单向关联 `entity_link`、`remote_device` 与持久执行表 |
| Host | `issues/` · `ledger.jsonl` · `records/` · `conversations/` · `agent/<id>/` | 工单锁与原始记录；游戏账本；`oar-voyage/3` JSONL；`vibevalley` 会话对话；主助手 `conversation.jsonl` 与 `MEMORY.md` |
| Host | `attachments/`（`storage/`）· `debug-bundles/` | 附件、媒体输入与笔记目录（`<storage>/note/<note_id>/{manifest.json,structure/,asset/}`）；脱敏诊断包（`debug-bundle-*.zip`，仅 `VIBEVALLEY_DEBUG=1`） |
| Space | `repos/` · `worktrees/` | Git 仓库；工单分支的 git worktree |

## 配置

配置来源、优先级与校验见 [设置和配置](docs/subsystems/setting.md#模型和不变量)，启动流程见 [客户端](docs/subsystems/app.md#怎么走)，笔记目录化存储与协同见 [Note](docs/subsystems/note.md)。桌面外壳自身布局与设置存在 `~/Library/Application Support/VibeValley/state.db`。
