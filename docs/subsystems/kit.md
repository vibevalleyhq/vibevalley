# 基础组件包（`vibevalley-kit`）

`vibevalley-kit` 是 VibeValley 的 Ring 0 全栈基础设施组件包，对照 Laravel（`laravel-rust`）的应用原语分层，把生命周期容器、事件总线、实时广播、作业队列、周期调度、事务与乐观并发、缓存、存储和确定性测试收拢成一套无业务耦合的标准原语。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `prelude` 单一标准入口与 `Kit` 内核句柄（时钟、任务树、事件总线、生命周期） | 服务端业务上下文 `Context` 与 6 路切片投影（[核心状态](docs/subsystems/core.md)） |
| 声明式应用容器 `Application`、`ServiceProvider` 与三阶段停机 `Lifecycle` | 服务端各业务域构造顺序与路由表（[地基](docs/subsystems/foundation.md)） |
| 进程内按 `TypeId` 路由的强类型 `EventBus`、背压实时广播 `Broadcaster` 与受管订阅循环 `subscribe_loop` | 跨重启持久工作流与模型工具循环（[自研 agent](docs/subsystems/brain.md)） |
| 后台作业 `Job` + `QueueWorker`、事务性 `OutboxStore` + `OutboxDispatcher`、声明式调度 `Schedule` 与有界并发 `task::map_bounded` | 定时任务业务规则与工单派发（[工单](docs/subsystems/issue.md)） |
| SQLite/PostgreSQL 连接池构建、后端无关 `QuerySpec` / `CursorPage` 与方言感知 `SqlQueryBuilder`、`PostCommitHooks`、`run_with_hooks` 与 `run_cas_with_hooks` | SeaORM 业务表实体与类型化查询服务 `crates/store-sql`（[地基](docs/subsystems/foundation.md)） |
| 门面缓存 `Cache<K, V>`、原子落盘 `fs::write_atomic*`、有界子进程 `process::command`、统一 HTTP/WS/SSE/Web 门面 `http` / `ws` / `web` / `stream`、并发工具箱 `sync`（`Snapshot` / `Mutex` / `RwLock` / `CancellationToken`）、TLS 初始化 `net::install_default_tls`、虚拟时钟门面 `time`、多后端存储与 `Kit::fake` 测试替身 | 前后端线上契约与 Zod 生成（`crates/protocol`） |

## 在哪

包根目录为 [Cargo.toml](crates/kit/Cargo.toml)，入口为 [lib.rs](crates/kit/src/lib.rs)，对外导出以 [prelude.rs](crates/kit/src/prelude.rs) 为统一门面。原语层次与 Laravel（`laravel-rust`）一比一对照如下：

| 原语层 | Laravel 对位 | `vibevalley-kit` 模块与位置 | 核心类型与职责 |
|---|---|---|---|
| 标准导入层 | `laravel::prelude` | [prelude.rs](crates/kit/src/prelude.rs) | `use vibevalley_kit::prelude::*;` 导出应用、事件、广播、缓存、队列、调度、事务与同步高频原语 |
| 应用与生命周期 | `laravel::app` | [app/mod.rs](crates/kit/src/app/mod.rs)、[lifecycle.rs](crates/kit/src/app/lifecycle.rs)、[builder.rs](crates/kit/src/app/builder.rs) | `Application::configure(kit)`、`ServiceProvider`、`Lifecycle`、`ShutdownPhase`（`Modules` → `TaskGroup` → `Runtime` → `Persistence`） |
| 领域事件层 | `laravel::events` | [events/mod.rs](crates/kit/src/events/mod.rs)、[bus.rs](crates/kit/src/events/bus.rs) | `Event`、`EventBus`（`listen`、`listen_sync`、`dispatch`、`emit`），按 `TypeId` 零字符串分派 |
| 实时广播层 | `laravel::broadcast` | [broadcast/mod.rs](crates/kit/src/broadcast/mod.rs)、[hub.rs](crates/kit/src/broadcast/hub.rs) | `Broadcaster<T>`、`broadcast::subscribe`（`on_start`、`on_lag`、`cancel`、`run`、`spawn_on`）、`bridge_to_mpsc`、`RecvOutcome`、`BoundedSink`、`LagGuard`、`DirtyMask` |
| 队列与 Outbox | `laravel::queue` | [queue/mod.rs](crates/kit/src/queue/mod.rs)、[job.rs](crates/kit/src/queue/job.rs)、[outbox/mod.rs](crates/kit/src/queue/outbox/mod.rs)、[dispatcher.rs](crates/kit/src/queue/outbox/dispatcher.rs) | `Job`、`JobContext`、`QueueWorker`、`OutboxStore`、`OutboxDispatcher`、`SqlOutbox` / `MemoryOutbox`、`KeyedLane`、`BatchCoalescer` |
| 任务与并发调度 | `laravel::schedule` / `concurrency` | [schedule/mod.rs](crates/kit/src/schedule/mod.rs)、[builder.rs](crates/kit/src/schedule/builder.rs)、[task/mod.rs](crates/kit/src/task/mod.rs)、[ops.rs](crates/kit/src/task/ops.rs) | `Schedule`、`ScheduledHandle`、`CronExpr`、`Ticker`、`TaskGroup`、`spawn`（自动透传 span 与 `trace_id`）、`blocking` / `try_blocking`、`map_bounded`、`try_map_bounded`、`timeout`、`sleep` |
| 数据库与事务 | `laravel::db` | [db/mod.rs](crates/kit/src/db/mod.rs)、[query.rs](crates/kit/src/db/query.rs)、[builder.rs](crates/kit/src/db/tx/builder.rs)、[hook.rs](crates/kit/src/db/tx/hook.rs) | SQLite WAL 读写分池与 PostgreSQL 连接池、`QuerySpec` / `CursorPage` / `SqlQueryBuilder`（SQLite `?` 与 PG `$1..$N`、900 参数分片）、`TxBackend`、`db::tx`、`TxContext`、`PostCommitHooks`、`SeqAllocator`、`QueryMetrics` |
| 标识与令牌 | `laravel::support::id` | [id.rs](crates/kit/src/id.rs) | 单调按时间字典序可排的 UUID v7（`new_v7`、`new_v7_prefixed`、`v7_timestamp_ms`）与随机 UUID v4 令牌（`new_v4_token`、`Uuid`） |
| 缓存层 | `laravel::cache` | [cache/mod.rs](crates/kit/src/cache/mod.rs)、[store.rs](crates/kit/src/cache/store.rs) | 线程安全 `Cache<K, V>`（`cache::store`、`cache::builder`、单航班 `.remember` 与同步 `.get_or_insert`）、`LruCache`、`ShardedLruCache`、`TtlCache`、`ReadThrough` |
| 文件与子进程 | `laravel::fs` / `process` | [fs/mod.rs](crates/kit/src/fs/mod.rs)、[atomic.rs](crates/kit/src/fs/atomic.rs)、[json.rs](crates/kit/src/fs/json.rs)、[process/mod.rs](crates/kit/src/process/mod.rs)、[runner.rs](crates/kit/src/process/runner.rs) | 默认原子写盘的 `fs::write` / `fs::write_json` / `fs::WriteFile`（唯一兄弟临时文件 + `sync_all` + `rename`）；默认 `kill_on_drop(true)` 与输出上限守卫的 `process::command`（`.run()` / `.stdout()`） |
| 对象存储 | `laravel::storage` | [storage/mod.rs](crates/kit/src/storage/mod.rs) | `StorageBackend`（`LocalFsStorage`、`MemoryStorage`、`S3Storage`）、路径穿越与内容寻址守卫 `CasGuard`、`StagingArea`、`OrphanSweeper` |
| HTTP/WS/SSE/Web 与网络底座 | `laravel::http` / `routing` / `crypt` | [http/mod.rs](crates/kit/src/http/mod.rs)、[ws/mod.rs](crates/kit/src/ws/mod.rs)、[web/mod.rs](crates/kit/src/web/mod.rs)、[web/ws.rs](crates/kit/src/web/ws.rs)、[web/sse.rs](crates/kit/src/web/sse.rs)、[stream.rs](crates/kit/src/stream.rs)、[net/mod.rs](crates/kit/src/net/mod.rs)、[net/tls.rs](crates/kit/src/net/tls.rs)、[time.rs](crates/kit/src/time.rs)、[sync/mod.rs](crates/kit/src/sync/mod.rs)、[sync/snapshot.rs](crates/kit/src/sync/snapshot.rs) | 抗多字节 UTF-8 分片截断的 `SseDecoder` + `SseEvent`、收口 `reqwest` 的 `http::Client` / `http::blocking`、收口 `tokio-tungstenite` 的 `ws::{connect, accept, WsStream, WsFrame}`、收口 `axum` 与 `tokio-stream` 的 `web` / `web::ws::ServerWs` / `web::sse`、异步流重导出 `stream`、收口 `rustls` 的 `net::install_default_tls()`、虚拟时钟门面 `time`、SSRF 守卫、`Secret` 脱敏、共享 `rt`、统一并发工具箱 `sync`（`Snapshot` / `Mutex` / `RwLock` / `CancellationToken` / `KeyLock` / `FlightGroup`） |
| 确定性测试层 | `laravel::testing` | [testing.rs](crates/kit/src/testing.rs) | `Kit::fake(start_ms)`、`fake_kit`、`ManualClock`、`MemoryOutbox`、`MemoryStorage` |

## 模型和不变量

- **Ring 0 零业务依赖与按需特性裁剪**：`Cargo.toml` 默认 `default = []`，禁止依赖任何工作区业务 crate 或引入 SeaORM 实体（由 [boundaries.rs](xtask/src/boundaries.rs) 的 `kit-zero-product-import` 与 `kit-zero-orm-entity` 静态守卫）；SQL、对象存储与网络网关分别由 `db-sql`、`postgres`、`storage-fs`、`storage-s3`、`net-client`、`net-client-blocking`、`net-gateway`、`net-web`、`net-ws` 按需开启。
- **`Kit` 是唯一基础内核句柄**：`Kit` 聚合 `SharedClock`、`TaskGroup`、`EventBus` 与 `Lifecycle`；服务端 `Context` 内嵌 `Arc<Kit>`，不在进程全局维护可变单例。
- **停机严格遵循四步阶段序**：`Lifecycle::shutdown_all` 固定按 `ShutdownPhase::Modules` 并发排空 → `TaskGroup::shutdown` 取消并等待后台任务 → `ShutdownPhase::Runtime` 关停执行会话监督器 → `ShutdownPhase::Persistence` 关闭数据库连接池的顺序执行；`Application::boot` 中途失败时自动回滚已启动的 `ServiceProvider`。
- **提交后副作用只在事务提交成功后触发**：`run_with_hooks` 与 `run_cas_with_hooks` 保证事务体报错或 `commit` 失败时丢弃全部 `PostCommitHooks`；仅当外层提交成功才按 FIFO 触发回调并返回合并后的 `DirtyMask`。
- **同键串行 + 有界乐观锁冲突重试**：`retry_cas_locked` 与 `run_cas_with_hooks` 在整个重试周期内持有一把无泄漏 `KeyLock<K>`，同进程同键写者排队不互撞，跨路径版本号冲突在 `max_attempts` 内自动重读重折，非冲突错误立即返回。
- **周期任务、广播订阅与队列作业默认可中断且有界**：`Schedule::every` 与 `Schedule::cron_in_zone` 在等待下一轮与执行当轮回调两个阶段均监听取消令牌与系统休眠唤醒；`broadcast::subscribe_loop` / `subscribe_loop_resync` 统一执行 `biased` 取消监听、`RecvError::Lagged` 结构化告警与滞后重同步；`task::map_bounded` 统一基于 `Semaphore + JoinSet` 在共享运行时句柄上保序执行有界扇出；`QueueWorker` 与 `OutboxDispatcher` 在收到取消信号时立即停止。
- **外呼网络、WebSocket、Web 服务、流/同步/任务/加密编码原语、TLS、时钟、原子写盘与子进程边界收口在 `kit`**：`crates/kit` 之外的全部工作区 crate 禁止直接依赖或调用 `reqwest`、`axum`、`tokio-tungstenite`、`parking_lot`、`arc-swap`、`tokio-stream`、`rustls`、`sha2`、`hex`、`subtle`、`tokio-util`、裸 `tokio::spawn` / `tokio::task::spawn_blocking` / `tokio::time::{sleep, timeout}` 以及应用域内的 `std::sync::{Mutex, RwLock}`（由 [boundaries.rs](xtask/src/boundaries.rs) 的 11 条 `no-direct-*` 清单规则、[sgconfig.yml](sgconfig.yml) 下的 24 条 `ast-grep` 规则包与 [clippy.toml](clippy.toml) 共同守卫），统一通过 `kit::http`、`kit::ws`、`kit::web`（含 `web::ws`、`web::sse`）、`kit::stream`（含 `StreamReader` / `SyncIoBridge` / `FramedRead` / `LinesCodec`）、`kit::crypt`（`sha256_hex` / `Sha256` / `Sha512` / `hex_encode` / `constant_time_eq`）、`kit::sync`（`Snapshot` / `Mutex` / `RwLock` / `CancellationToken`）、`kit::task`（`TaskGroup` / `spawn` / `spawn_blocking` / `sleep` / `timeout`）与 `kit::net::install_default_tls()` 收口；生产墙钟统一经 `kit::time::{Clock, now_ms}` 与虚拟时钟兼容的 `kit::time::Instant` 读取；状态文件原子落盘统一走 `kit::fs::write_atomic*`；外部命令调用统一走默认 `kill_on_drop(true)` 与输出上限守卫的 `kit::process::command`。

## 怎么走

### 应用装配与分阶段停机

1. 启动时构造 `Kit`（或由服务端 [glue.rs](crates/server/src/router/glue.rs) 在 `AppCore::register_lifecycle` 中向 `ctx.kit.lifecycle` 按 `Modules`、`Runtime`、`Persistence` 登记异步与阻塞停机钩子）。
2. 若使用 `Application::configure(kit)`，按注册顺序执行每个 `ServiceProvider::boot(&kit)` 并将 `close` 挂入对应 `ShutdownPhase`。
3. 停机时调用 `lifecycle.shutdown_all(&task, module_grace, task_grace)`，依次排空业务模块、后台任务树、执行环境与数据库池。

### 带 CAS 重试与提交钩子的状态写入

1. 调用方（如服务端工单状态层 [store.rs](crates/server/src/issue/store.rs) 的 `IssueState::change_async`）调用 `vibevalley_kit::db::retry_cas_locked`（或底层 `run_cas_with_hooks`），传入 `KeyLock`、实体主键与 `is_revision_conflict` 判定闭包。
2. 闭包内读取最新实体与 `expected_rev`，折叠领域变更并在同一数据库事务内执行 CAS 写入与 `Outbox` 入队。
3. 若并发路径推进了版本号，自动回到步骤 2 重试；提交成功后才唤醒 `Outbox` 并向上游标记 `DirtyMask`。

### 声明式周期调度与后台作业

1. 固定间隔轮询（如 PR 状态轮询 [poll.rs](crates/server/src/issue/pull/poll.rs) 的 `Pull::start_poller`）通过 `ctx.schedule().every(name, interval).instrument(span).spawn(...)` 挂入 `TaskGroup`，返回 `ScheduledHandle`。
2. 日历型定时触发通过 `kit.schedule().cron_in_zone(name, expr, zone, ...)` 解析 5 段 Cron，并在系统休眠恢复（`TaskGroup::notify_wake`）时立即重算到期时间。
3. 离散后台作业实现 `Job` trait（声明 `NAME`、`retry_policy` 与 `handle`），交由 `QueueWorker::dispatch` 按有界并发与可取消退避执行。

## 和谁打交道

- **上游调用方**：`crates/server`（经 `Context.kit` 复用 `Lifecycle`、`Schedule`、`retry_cas_locked`、`Outbox`、`StateFeed` 底座与 HTTP/桥网关原语）、`crates/store-sql`（复用 SQLite/PG 连接池构建、参数分批、结构核验与慢查询指标）、`crates/work` / `crates/execution` / `crates/farm` / `crates/media` / `crates/agent` / `apps/mac`（按特性开关复用 `rt`、`sync`、`cache`、`task`、`net`）。
- **下游依赖**：仅依赖标准库与纯基础第三方库（`tokio`、`parking_lot`、`arc-swap`、`backon`、`jiff`、`tracing`、可选 `sqlx` / `reqwest`），不依赖任何 `vibevalley-*` crate。

## 为什么这样

- **对齐 Laravel 原语分层，但不直接引入第三方 `laravel-rust` 框架**：VibeValley 是嵌入 macOS GPUI 原生应用（`apps/mac`）的本地优先守护进程，同时承载进程内桥、6 路切片推送、Loro CRDT 与本机 `oar` 编码会话，而非传统云端 SSR/CRUD Web 应用。在 Ring 0 自建与 Laravel 同构的 11 层原语（`prelude`、`app`、`events`、`broadcast`、`queue`、`schedule`、`db`、`cache`、`storage`、`net`、`testing`），既消除了各业务模块手写 `JoinSet`、`tokio::select!` 和 CAS 循环的拼装感，又完全贴合进程内桥与双后端本地数据库架构。
- **用显式 Trait 与 Builder 代替重型过程宏**：放弃 `#[job]`、`#[workflow]`、`#[input]` 一类过程宏代码生成，改用普通 trait（`ServiceProvider`、`Event`、`Job`）与链式构建器（`Application::configure`、`Schedule::every`）。这样保持增量编译速度、报错直接指向业务代码行，且编码 agent 只需读一次签名就能写出正确调用。
- **在现有 `crates/kit` 原地演进，不另立 `framework` 新包**：多加一层转发 crate 只会制造双源导入与边界歧义；直接把高层编排原语收敛进 `crates/kit` 并通过 `prelude` 暴露，配合 `xtask` 既有零业务导入守卫即可锁死单向依赖。

## 还没做的

- 全仓深度去重收敛总纲 `#342`：其余子包网络/运行时依赖进一步收口 `#349`、内置/MCP 工具单源化 `#343`、领域包内剩余广播订阅站点与棘轮 `#344`、持久化二传手垫片与成对 `in_tx` 收敛 `#345`、CLI 契约执行器 `#346`、OAR 会话公共骨架 `#347`、双端 UI `createAction`/`createForm` 与结构克隆清理 `#348`。

## 怎么验证

- `cargo test -p vibevalley-kit`：校验默认零可选特性（`default = []`）下 `app`、`events`、`broadcast`、`queue`、`schedule`、`cache`、`fs`、`process`、`http::sse`、`sync`、`task`、`core` 全部单元测试。
- `cargo test -p vibevalley-kit --features "db-sql,postgres,storage-fs,storage-s3,net-client,net-client-blocking,net-gateway,net-web,net-ws"`：校验含 `http::client`、`http::blocking`、`ws`、`web::TestServer`、`db::tx::cas`、`SqlOutbox`、S3 签名、网关流与本地存储一致性套件在内的全部单元测试。
- `just rust-loom vibevalley-kit`：对 `WakeGate`、`AsyncTeardownGate` 等原子并发内核执行 `loom` 穷举交错模型检验。
- `just check --only audit,docs`：静态校验 `kit-zero-product-import`、`kit-zero-orm-entity`、全部 `no-direct-*` 清单守卫、`just audit-ast`（`ast-grep` 规则包）、`ThinModRs`、异步并发棘轮及文档链接。
