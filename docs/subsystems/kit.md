# 基础组件包（`vibevalley-kit`）

`vibevalley-kit` 是 Ring 0 全栈基础组件包，对照 Laravel（`laravel-rust`）分层收拢生命周期、事件总线、实时广播、作业队列、调度、事务与乐观并发、缓存、存储、网络与确定性测试原语。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `prelude`、`Kit`、`Application`/`Lifecycle`、`EventBus`、`Broadcaster`、`Job`/`QueueWorker`、`Outbox*`、`Schedule`/`task::map_bounded`、SQLite/PG 连接池与 `PostCommitHooks`/`run_cas_with_hooks`、`Cache`/`fs`/`process`/`http`/`ws`/`web`/`stream`/`sync`/`net`/`time`/`storage`/`Kit::fake` | 业务 `Context` 与 6 路切片（[核心状态](docs/subsystems/core.md)）、路由（[地基](docs/subsystems/foundation.md)）、持久工作流（[自研 agent](docs/subsystems/brain.md)）、定时规则（[工单](docs/subsystems/issue.md)）、SeaORM 实体（`crates/store-sql`）、契约（`crates/protocol`） |

## 在哪

包根目录 [Cargo.toml](crates/kit/Cargo.toml)，入口 [lib.rs](crates/kit/src/lib.rs)，统一导出 [prelude.rs](crates/kit/src/prelude.rs)。

| 原语层 | 模块位置 | 核心类型与职责 |
|---|---|---|
| 导入 / 应用 / 事件 / 广播 | [prelude.rs](crates/kit/src/prelude.rs)、[app/mod.rs](crates/kit/src/app/mod.rs)、[lifecycle.rs](crates/kit/src/app/lifecycle.rs)、[builder.rs](crates/kit/src/app/builder.rs)、[events/bus.rs](crates/kit/src/events/bus.rs)、[broadcast/hub.rs](crates/kit/src/broadcast/hub.rs) | `Kit`、`Application::configure`、`ServiceProvider`、`Lifecycle`、`ShutdownPhase`；按 `TypeId` 路由的 `EventBus`；`Broadcaster<T>`、`broadcast::subscribe`、`bridge_to_mpsc`、`BoundedSink`、`LagGuard`、`DirtyMask` |
| 队列 / 调度 / 数据库 / 标识 | [queue/job.rs](crates/kit/src/queue/job.rs)、[outbox/dispatcher.rs](crates/kit/src/queue/outbox/dispatcher.rs)、[schedule/builder.rs](crates/kit/src/schedule/builder.rs)、[task/ops.rs](crates/kit/src/task/ops.rs)、[db/query.rs](crates/kit/src/db/query.rs)、[db/tx/builder.rs](crates/kit/src/db/tx/builder.rs)、[db/tx/hook.rs](crates/kit/src/db/tx/hook.rs)、[id.rs](crates/kit/src/id.rs) | `Job`/`QueueWorker`、`OutboxStore`/`OutboxDispatcher`/`SqlOutbox`/`KeyedLane`/`BatchCoalescer`；`Schedule`/`CronExpr`/`Ticker`/`TaskGroup`/`spawn`/`blocking`/`map_bounded`/`timeout`/`sleep`；SQLite WAL 分池与 PG 池、`QuerySpec`/`CursorPage`/`SqlQueryBuilder`（900 参数分片）、`PostCommitHooks`/`SeqAllocator`/`QueryMetrics`；UUID v7/v4 |
| 缓存 / 文件 / 进程 / 存储 | [cache/store.rs](crates/kit/src/cache/store.rs)、[fs/atomic.rs](crates/kit/src/fs/atomic.rs)、[fs/json.rs](crates/kit/src/fs/json.rs)、[process/runner.rs](crates/kit/src/process/runner.rs)、[storage/mod.rs](crates/kit/src/storage/mod.rs) | `Cache`（单航班 `.remember`）/`LruCache`/`ShardedLruCache`/`TtlCache`；原子写 `fs::write*`；默认 `kill_on_drop(true)` 与输出上限的 `process::command`；`LocalFsStorage`/`MemoryStorage`/`S3Storage`/`CasGuard` |
| 网络 / 同步 / 测试 | [http/mod.rs](crates/kit/src/http/mod.rs)、[ws/mod.rs](crates/kit/src/ws/mod.rs)、[web/mod.rs](crates/kit/src/web/mod.rs)、[stream.rs](crates/kit/src/stream.rs)、[net/tls.rs](crates/kit/src/net/tls.rs)、[sync/snapshot.rs](crates/kit/src/sync/snapshot.rs)、[time.rs](crates/kit/src/time.rs)、[testing.rs](crates/kit/src/testing.rs) | `SseDecoder`、`http::Client`/`blocking`、`ws`、`web`/`web::{ws,sse}`、`stream`、`crypt`、`net::install_default_tls`、`sync`（`Snapshot`/`Mutex`/`RwLock`/`CancellationToken`/`KeyLock`/`FlightGroup`）、`time`、`Secret`、`rt`、`Kit::fake`/`ManualClock` |

## 模型和不变量

- **Ring 0 零业务依赖与按需特性**：`default = []`，不应依赖业务 crate 或 SeaORM 实体（由 [boundaries.rs](xtask/src/boundaries.rs) `kit-zero-product-import`/`kit-zero-orm-entity` 守卫）；按需开启 `db-sql`/`postgres`/`storage-{fs,s3}`/`net-{client,client-blocking,gateway,web,ws}`。
- **`Kit` 句柄与四阶段停机**：`Context` 内嵌 `Arc<Kit>`，无全局可变单例。停机（服务端经 [glue.rs](crates/server/src/router/glue.rs) 注册）固定按 `Modules` → `TaskGroup` → `Runtime` → `Persistence` 排空；`Application::boot` 失败自动回滚。
- **提交钩子与同键 CAS 重试**：`run_with_hooks`/`run_cas_with_hooks` 仅在提交成功后按 FIFO 触发 `PostCommitHooks` 并返回合并 `DirtyMask`。`retry_cas_locked`（如 [store.rs](crates/server/src/issue/store.rs)）持 `KeyLock<K>` 串行同键写者，在 `max_attempts` 内重读重折版本冲突，非冲突错误立即返回。
- **可中断、有界与边界全收口**：`Schedule::every`/`cron_in_zone`（如 [poll.rs](crates/server/src/issue/pull/poll.rs)）监听取消与 `TaskGroup::notify_wake`；`broadcast::subscribe_loop*` 统一 `biased` 取消与滞后重同步；`task::map_bounded` 保序扇出；`QueueWorker`/`OutboxDispatcher` 取消即停。`crates/kit` 外不应直调 `reqwest`/`axum`/`tokio-tungstenite`/`parking_lot`/`arc-swap`/`tokio-stream`/`rustls`/`sha2`/`hex`/`subtle`/`tokio-util`、裸 `tokio::{spawn,task::spawn_blocking,time::{sleep,timeout}}` 及应用域 `std::sync::{Mutex,RwLock}`（由 [boundaries.rs](xtask/src/boundaries.rs)、[sgconfig.yml](sgconfig.yml) 与 [clippy.toml](clippy.toml) 守卫）。

## 为什么这样

- **自建 Laravel 同构原语 + 显式 Trait/Builder**：贴合进程内桥、6 路切片、Loro CRDT 与本机 OAR，消除手写并发模板；弃用过程宏以保增量编译速度，不另立 `framework` 转发包。
- **待办与验证**：全仓去重 `#342`（`#343`–`#349`）；跑 `cargo test -p vibevalley-kit`（默认与全特性）、`just rust-loom vibevalley-kit` 与 `just check --only audit,docs`。
