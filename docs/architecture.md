# 架构

## 总图

```mermaid
flowchart LR
  CLI[apps/mac · apps/mobile · vibevalley CLI]
  GW[gateway/bridge + http + remote<br/>127.0.0.1 + 受控远程门 · /api/v1 · SSE · /mcp]
  RT_CORE[router.rs + app.rs + boot.rs<br/>穷尽路由 · Context · projection.rs · Outbox]
  SVC[(crates/store-sql<br/>SQLite / PostgreSQL · 30 业务表 + 2 机制表 + 6 durable 表)]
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

目录总览见 [AGENTS.md](AGENTS.md#目录)。工作区按两层根划分：顶层 `v/`（25 个零业务依赖的通用框架与引擎包，含 `v-pty`/`v-term-vt`/`v-gpui`）与 `crates/`（11 个 1:1 `<dir> == vibevalley-<dir>` 扁平产品包），遵循 4 层持久化与确定性 DAG（`L0` `protocol/core` 纯同步确定性内核 ← `L1` `note/media/agent` 禁横向互赖 ← `L2` `store-sql` ← `L3` `server`），由 [guard.rs](v/ward/src/guard.rs) 与 [ward.toml](ward.toml) 在 `just guard` 中静态校验。

| 层 / 包 | 职责与边界 |
|---|---|
| `v/`（通用框架与引擎） | 100% 零 `vibevalley-*` 业务依赖、零 ORM 实体：`v-geom`（纯 2D 几何原语）、`v-audio`（零依赖 PCM16 WAV 编码、29 组 UI 音效合成器与纯 Rust DSP/混音引擎）、`v-cache`（纯同步有界 LRU / 字节权重缓存）、`v-core`（`rt`/`core`/`sync`/`cache`/`trace`/`task`/`queue`/`fs`/`process`/`git`/`storage`）、`v-net`（`http`/`web`/`ws`/`net`/`s3`）、`v-db`（SQLite 必选内置底座 `SqlPool::open_sqlite*` + `qb`/CAS/`SqlOutbox`；`postgres` 为按需可选特性）、`v-vfs`（文件索引/搜索/监听/LOC）、`v-pty`（纯 OS PTY 进程控制与 scoped shell hooks）、`v-term-vt`（纯同步 VT 状态机、选区/OSC/链接解析与终端语义）、`v-term`（组合 `v-pty` + `v-term-vt` 的会话编排器）、`v-oar`（外部 Agent 驱动 + `mcp` 协议栈）、`v-agent`（自研 Durable Agent 构建块，`[自研 agent](docs/subsystems/brain.md)`）、`v-shiki`（TextMate + Oniguruma 高亮）、`v-pele`（纯 Rust Mermaid 排版与流式渲染）、`v-chart`（类 ECharts 交互图表引擎）、`v-canvas`（JSON Canvas 1.0 引擎）、`v-genui`（声明式 JSONL 增量 UI 运行时）、`v-markdown`（`O(n)` 流式 Markdown 边界扫描/自适应节拍/半成品 JSON 补全/行内 span 与图片分段）、`v-component`（零业务依赖通用 GPUI/`nsh` 富媒体与数据组件库，含 `VvMotionStage` 与 [icon.rs](v/component/src/icon.rs) 114 枚 reicons 路径单源）、`v-whiteboard`（零业务依赖无限白板 IR/编解码/交互/导出与渲染引擎，`default-features = false` 供服务端零 UI 复用）、`v-gfx`（2D Metal 栅格化、手绘 `marks`、CSS/SVG `style` 与 3D `geo3d` 图形核）、`v-dolly`（统一 Dolly 动效引擎：`core`/`scene`/`video`/`runtime`/`poster`）、`v-pixel`（纯 Rust Pixelcore 2:1 等距像素农场渲染、程序化开场画与 16-bit 拟音）、`v-gpui`（三层跨平台 GPUI 组件与界面库：Tier 1 `components/` 原子原语、Tier 2 `widgets/` 通用组合件、Tier 3 `surfaces/` 终端/查看器/Diff/白板/Dolly 封装视图，零业务与零 ObjC FFI）、`v-ward`（声明式四角色代码库治理引擎）。 |
| `crates/protocol` → `packages/protocol` | 共享契约 Rust 单源（零异步/IO 纯数据契约）：`src/contract/`（5 域切片、`FarmFrame`、`DebugKit`、`remote.rs`、`EndpointId`、`NativeEndpointId`、`SUBSCRIPTIONS`、GPUI `host.rs` / `HOST_ENDPOINTS`）与 `crates/env`（家目录、`server.json`、语言）。`just gen-protocol` 生成 TS 类型、Zod（`schema.gen.ts`）、端点表（`endpoints.gen.ts`）与客户端树（`client.gen.ts`）；进程内桥直接信任生成类型，远程门用 Zod 解码（[契约](docs/subsystems/foundation.md#契约规则和数据库)）。`@vibevalley/protocol/remote`（[transport.ts](packages/protocol/src/remote/transport.ts)）提供纯 Web Fetch `HttpRemoteTransport`（Bearer、`Last-Event-ID` 续读、`vibevalley://pair`）。 |
| `crates/core`（L0 纯内核） | 类 TLA+ 纯同步规则、状态折叠与中英词典真源（禁 `.await`、锁、挂钟与文件/网络 IO，由 `core-purity` 门禁强拦）：6 路切片投影（`projection.rs`）、排期汇总（`schedule.rs`）、`compare` 解析（`compare.rs`）、轨迹折叠与遥测（`trajectory.rs`）、双向链接解析（`links.rs`）、工单状态、收件箱（`inbox.rs`）、简报、农场画面（[核心状态](docs/subsystems/core.md)）、定时规则（`cron/`）与双语词典（`locales/`）。 |
| `crates/note` · `media` · `agent`（L1） | 零 SQL 实体、零 `Context`、互不依赖的业务领域包：`note`（3+1 原语 `doc/base/canvas/media`、30 块 Doc、Base 公式、验收表 `acceptance.rs`/`review.rs`、Loro 协同 `collab/` `PresenceHub`/`CollabDoc`）；`media`（媒体校验、厂商、11 状态任务机、跨平台语音运行时 `voice/` 与统一实时语音客户端 `moss`）；`agent`（经 `ProfileHost`/`MemoryHost`/`MachineHost`/`RuntimeHost`/`WorkspaceRepoResolver` 管角色档案、记忆、执行机池 `machine/pool` 与会话运行时）。 |
| `crates/store-sql`（L2） | 仅服务 `crates/server` 的双后端持久化（默认 `solo` 形态单机 SQLite `server.db`，Server + Client 一体部署且支持跨机 CLI 跑 Agent；多人 `team` 形态按 `--features team` 叠加拉起 PostgreSQL 实现 Server / Client / CLI 分离部署，由 `team-server-only` 门禁强拦下渗至 CLI、目标机节点或桌面壳）：`db/entity/` 宏单源声明 29 张业务表（`sql_table!`，含统一收件箱 `session_inbox`；另含 `v-db` 2 张机制表与 `v-agent` 6 张 durable 表，启动跑 `migration::up` 与全量 37 表列级校验），`service/` 提供纯持久化 `Service`（零 L1/L3 运行时宿主耦合）。**硬规矩**：`crates/store-sql/src/{db,service}/` 外禁导 `db::entity` 或 `crate::db::`；CLI/目标机节点与桌面壳本机状态直接用 `v-db` 内置 SQLite，禁引 `store-sql`。 |
| `crates/rich` · `workspace`（原生工作台组件） | 基于 `v-{component,whiteboard,markdown,chart,canvas,genui,pele,shiki,gfx}` 与 `nsh` 的业务工作台包：`rich` 提供 VibeValley 富内容业务绑定（`VvMarkdown` 实体引用/工单芯片、`VvGenUi`、`VvWidget` QuickJS 沙箱、`VvCore` 桥、`VvI18n` 与 `pinyin`），图标路径单源位于 [icon.rs](v/component/src/icon.rs) 供 [icons.ts](scripts/gen/icons.ts) 导出；`workspace` 提供本机/远程工作区文件树与监听服务。 |
| `crates/server`（L3） | 扁平全单数服务端：`main.rs` → `log::init` → `create_app`（`app.rs`）→ `gateway::serve`；`boot.rs` 装配监听与事件桥；`router.rs` + `router/glue.rs` 守 `check_can`、`trace_id`、`FaultGate`、`InvokeObserver` 与穷尽分发（非 RPC 拆为 `GatewayPorts`）；`projection.rs` 跑 6 路投影；`debug_sources.rs` 供 DevTools；`log/` 管日志与跨任务 span；`context/` 持 `service`/`task`/`live`/`outbox`/`feed`/`clock`；独立设施模块 `storage/`（文件与笔记目录）、`outbox/`（事务发件箱）与 `inbox/`（会话投递收件箱）；`gateway/`（`api/bridge/http/remote`，含 `Range` 附件流与 6 类 `RemotePlatform`）与薄 `mcp/` 网关；顶层业务与执行域为 `agent/`、`issue/`、`note/`（含 `export_html/`）、`channel/`、`connector/`、`cron/`、`voice/`、`debug/`（仅 `VIBEVALLEY_DEBUG=1`）、`game/`、`fake/` 及 `setting.rs`/`provider.rs`/`repo/`；跨领域流程统一收口于 L4 `orchestration/`，由 `just guard` / `just doctor` 守住。 |
| `packages/ui` · `apps/mac` · `apps/mobile` · `crates/cli` | 计算、解析、聚合与投影留在 Rust，TS 只做视图绑定与本地 UI 交互态。`@vibevalley/ui`（`packages/ui`）收敛桌面与移动端共用的三层强类型前端 UI 库：`components/`（令牌/图标/色彩/动效）、`widgets/`（`act`/`action`/`intent`/`media`）、`agent/`（头像/形象/运行时/轨迹语义）。`apps/mac` 壳遵循严格 4 层 DAG（`L0 platform` ← `L1 hosted` ← `L2 shell` ← `L3 debug`），消费 `v-gpui`、`gateway::api` 与 `crates/workspace`，工作台 `ui/` 为 nsh TSX（[客户端](docs/subsystems/app.md)、[农场的皮](docs/subsystems/farm.md)）；`apps/mobile` 为 4 标签页 `nsh/mobile` 应用；`crates/cli` 支持 `server.json` 与远程 `auth.json`（`--server`/`--token`、`auth`/`remote` 子命令）。 |

## 核心状态

持久化以 `Service` 为单一真源，不建内存影子库（[核心状态](docs/subsystems/core.md)）：

- **事务 + Outbox + 脏掩码**：业务域经 `ctx.service` 同事务提交变更与 `Outbox` 条目，返回 `SliceMask` 唤醒 `StateFeed`。
- **瞬态分离**：运行中事件流与心跳入 `LiveState`（`context/live.rs`）；农场瞬态工位 `plays` 归 `game/`，由 `boot.rs` 事件桥驱动并在投影 `farm` 切片时拼入。
- **6 路切片**：`StateFeed` 维护 6 路 `tokio::sync::watch` 脏合并通道，对 `SliceMask` 命中的切片单航班投影出预编码 `Arc<str>` JSON；游戏特效只进 `farm`，静态成就按 `game.achievement.list` 查询；HTTP `GET /api/v1/slice/{name}` 经 `WatchStream` 提供无阻塞 SSE（含 `Last-Event-ID`）与 JSON 快照，离线夹具用 `SliceBundle`。

## 单向数据流

数据只从 Rust 投影流向客户端展示，不应把 Rust 拥有的数据序列化后回传 Rust 重新解析（「回旋镖」）：

- 派生字段应进 `crates/core` 投影，不在页面 `JSON.stringify` 实体交给 `VvCore`。
- 原生视图 `*Json` 属性只传原始输入（如 `board.json` 原文）或标量，由 Rust 进门解码一次。
- 同进程原生模块（Island、Diorama、外壳）应用 `StateFeed::subscribe_typed` 共享 `Arc` 切片结构体，不反序列化 JSON。
- SVG 仅在显式导出时栅格化为 PNG data URL，不用于预览。

静态门禁：`ward guard`（[guard.rs](v/ward/src/guard.rs)、[ts_guard.rs](v/ward/src/ts_guard.rs) 与 [ward.toml](ward.toml)）与 `ward doctor`（[doctor.rs](v/ward/src/doctor.rs)）。

## 事件流和接口

HTTP 命令走 `POST /api/v1/<路径>`，状态与订阅走 SSE；完整路由、权限 `can`、远程访问与错误信封见 [核心状态](docs/subsystems/core.md)，接口权限见 [能力表](docs/reference/capabilities.md)。远程监听对每个请求校验 Bearer 令牌与 `Caller::Remote` 边界。

## 存了什么

数据分 Host（`$VIBEVALLEY_HOME`，默认 `~/.vibevalley`）与 Space（`$VIBEVALLEY_WORK_ROOT`，默认 `~/vibevalley-dev`），职责见 [概念](docs/concepts.md#host-和-space)。

| 位置 | 路径 | 内容 |
|---|---|---|
| Host | `server.json` / `auth.json` | 本机服务端地址与 pid（`crates/env/src/home.rs`）；CLI 远程凭据（`0600`，`vibevalley auth login`） |
| Host | `config.json` / `settings.json` / `agent-templates/<id>/` | 角色、技能、引擎设置；密钥、AI 服务与远程配置（`0600`）；本机导入的角色模板 |
| Host | `server.db` | SQLite（或 `VIBEVALLEY_DATABASE_URL` / `--database-url` 指定 PostgreSQL）：30 业务表 + 2 机制表（`outbox_item`、`seq_counter`）+ 6 durable 表，含工单、`AgentSession`、定时、`pull`（含 `known_events`）、频道、附件、记忆、媒体、5 张笔记表（`note*`）、全局单向关联 `entity_link`、`remote_device` 与持久执行表 |
| Host | `issues/` · `ledger.jsonl` · `records/` · `conversations/` · `agent/<id>/` | 工单锁与原始记录；游戏账本；`oar-voyage/3` JSONL；`vibevalley` 会话对话；主助手 `conversation.jsonl` 与 `MEMORY.md` |
| Host | `attachments/`（`storage/`）· `debug-bundles/` | 附件、媒体输入与笔记目录（`<storage>/note/<note_id>/{manifest.json,structure/,asset/}`）；脱敏诊断包（`debug-bundle-*.zip`，仅 `VIBEVALLEY_DEBUG=1`） |
| Space | `repos/` · `worktrees/` | Git 仓库；工单分支的 git worktree |

## 配置

配置来源、优先级与校验见 [设置和配置](docs/subsystems/setting.md#模型和不变量)，启动流程见 [客户端](docs/subsystems/app.md#怎么走)，笔记目录化存储与协同见 [Note](docs/subsystems/note.md)。桌面外壳自身布局与设置存在 `~/Library/Application Support/VibeValley/state.db`。
