# Rust 异步并发、网关、虚拟时钟与 Loom 规范

服务端、运行时、CLI 与桌面壳共用单一 Tokio 运行时，围绕强类型边界、双层虚拟时钟、可模型检验状态机与 UI 离线程卸载收敛。模块边界另见 [module-design.md](docs/style/module-design.md) 与 [architecture.md](docs/architecture.md)。

## Tokio 运行时与零阻塞

- **单一共享运行时**：[runtime.rs](crates/kit/src/rt/runtime.rs)（`vibevalley_kit::rt`）维护全局多线程运行时（线程名 `vibevalley-io-<n>`，线程数读 `VIBEVALLEY_IO_WORKERS` 钳位 `1–16`，缺省按核数钳位 `2–4`）。工作区不应引入额外执行器或 `pollster`，跨同步/异步只用四项原语：`rt::handle()`（长期托管监听器）、`rt::current_or_global_handle()`（需附着测试虚拟时钟的后台任务）、`rt::spawn()`（全局长驻动作）、`rt::block_on()`（仅限纯同步入口如 CLI/测试/`Started::close()`，不应进入异步链路）。
- **异步函数与 `Drop` 禁 `rt::block_on`**：持有后台任务或订阅的组件应提供 `close_async(&self)`（见 [lib.rs](crates/server/src/lib.rs)、[outbox.rs](crates/server/src/context/outbox.rs)、[http/mod.rs](crates/server/src/gateway/http/mod.rs)、[repo/local.rs](crates/work/src/repo/local.rs)、[pull/mod.rs](crates/server/src/issue/pull/mod.rs)、[journal.rs](crates/agent/runtime/src/runtime/session/journal.rs)、[remote/mod.rs](crates/server/src/gateway/remote/mod.rs)）。仅释放时取消的结构直接持 `CancellationToken::drop_guard()`，不手写只调 `cancel()` 的 `impl Drop`（例：[mcp_proxy.rs](crates/cli/src/machine_agent/mcp_proxy.rs)）。
- **`apps/mac/src` 零 `rt::handle` 与 GPUI 隔离**：桌面宿主不应直调 `rt::handle()`/`rt::spawn()`，后台动作走 `cx.background_executor()`，服务端请求走 `Server::call_with_async` 或桥接。GPUI 任务不在 Tokio 上下文内，其中直接 await Tokio I/O（计时器/`tokio::process`/`fs`/`net`/`reqwest`/sqlx）会 panic：应包进 `vibevalley_kit::rt::on_runtime(..)`（`Server` 四异步入口已内置），等待用 `cx.background_executor().timer(..)`（`no-tokio-io-in-gpui-task` 守卫）。
- **`BridgeHub` 配额**：[hosted/mod.rs](apps/mac/src/hosted/mod.rs) 以 `BRIDGE_CONCURRENCY = 16` 初始化桥接并发，配 [bridge.rs](apps/mac/src/hosted/bridge.rs) `Outbox` 按 topic 去重，防止慢握手饿死高频 RPC。
- **`tokio-util` 流式 I/O**（根 [Cargo.toml](Cargo.toml) 启用 `rt`/`io`/`io-util`/`codec`）：SSE/NDJSON 行解码用 `FramedRead::new(StreamReader::new(stream), LinesCodec::new())`（[deepseek.rs](crates/agent/brain/src/ai/providers/deepseek.rs)、[remote.rs](apps/mac/src/hosted/remote.rs)），禁对单片字节调 `from_utf8_lossy`；`spawn_blocking` 消费异步流用 `SyncIoBridge::new(StreamReader::new(stream))`（[media.rs](crates/server/src/gateway/http/media.rs)、[http.rs](crates/server/src/context/http.rs)）；范围文件流用 `ReaderStream::with_capacity(file.take(length), 64 * 1024)`（[http/mod.rs](crates/server/src/gateway/http/mod.rs) `file_range_stream`）。

## Hub 与 Axum 网关收敛

- **派发与阻塞池**：[lib.rs](crates/server/src/lib.rs) 对 I/O 或长耗时端点用 `Hub::on_async` / `on_subscription_async`，极短内存读保留 `Hub::on`；同步文件/外部调用走 `spawn_blocking_traced`（自动传播 `Dispatch` 与 `Span`）；数据库查询用异步 `vibevalley_kit::db::SqlPool` 直接 `.await`。
- **强类型鉴权提取器**（[auth.rs](crates/server/src/gateway/http/auth.rs)，处理函数内不再手写 header 校验）：

| 提取器 | 校验规则 | 典型路由 |
|---|---|---|
| `Authenticated(CallerContext)` | Bearer 令牌（含配对握手）或本机 `from_the_farm` | `command`、`slice`、`live`、`subscribe`、`artifact_*`、`issue_watch` |
| `AuthenticatedQuery(CallerContext)` | 同上，额外允许 `?token=` | `/api/v1/attachment/{id}` |
| `LocalOnly` | `!state.is_remote && from_the_farm`（否则 `BizCode::Forbidden`） | `mcp` |
| `MachineAuth(RemoteDeviceIdentity)` | 强制 Bearer/`?token=` 且校验 `SCOPE_REMOTE_MACHINE`（不回落 `LocalOwner`） | `/api/v1/machine/ws`（[machine_ws.rs](crates/server/src/gateway/http/machine_ws.rs)） |

- **SSE、Range 与 CLI 代理**：全量 SSE 经 `sse_with_shutdown`（[http/mod.rs](crates/server/src/gateway/http/mod.rs)）挂停机打断与 `20 s` 心跳；范围请求统一用 `parse_byte_range`（越界 `416`）；CLI MCP 代理（[mcp_proxy.rs](crates/cli/src/machine_agent/mcp_proxy.rs)）用 `axum::Router` + `DefaultBodyLimit` + `with_graceful_shutdown` + `PendingGuard`。
- **三阶段优雅停机**：[app.rs](crates/server/src/app.rs) `ShutdownList`（`SHUTDOWN_GRACE = 10 s`）依次跑 `pre_drain`（FIFO 取消根 token、卸脊柱钩子）→ `concurrent`（`JoinSet` 并行关模块、`bus`、`runtime_inbox`）→ `finalizers`（LIFO 刷盘 `trajectories` → `hub` → `db`）。
- **连续 Tracing Span**：`Hub` 四派发路径对 `trace_id == 0` 原子分配非零 `next_trace_id` 并建 `hub.op` span；HTTP 中间件建低基数 `http.request` span（禁写完整请求体）；后台 Actor 与 [outbox.rs](crates/server/src/context/outbox.rs) `EventBus` 跨任务传播 `Span` 与 `Dispatch`。

## 虚拟时钟双层测试与零睡眠

| 层次 | 机制 | 覆盖与写法 |
|---|---|---|
| Layer 1（单调异步） | `#[tokio::test(start_paused = true)]` + `rt::current_or_global_handle()` + `tokio::time::Instant` | 超时/重试/心跳/去抖/`AbortWatchdog`/静默计时；用 `tokio::time::advance` 推进，结束前显式 `await close_async()` 防 `CurrentThread` 死锁 |
| Layer 2（墙钟日历） | [time/mod.rs](crates/kit/src/core/time/mod.rs) `Clock` / `ManualClock`（经 `ServerConfig.clock` 注入） | `cron`、`remote` 过期、`media` TTL、巡查、账本；调 `set()`/`advance()` 越过时间窗 |

`tokio/test-util` 仅放 `[dev-dependencies]`（[server/Cargo.toml](crates/server/Cargo.toml)、[oar/Cargo.toml](crates/agent/oar/Cargo.toml)）。禁 `std::thread::sleep`；HTTP 桩统一用进程内 `axum::Router` + `127.0.0.1:0` + `CancellationToken::drop_guard()`（[http.rs](crates/server/src/context/http.rs) `spawn_mock`）。

## Loom 并发状态机内核

根 [Cargo.toml](Cargo.toml) 定义 `[profile.loom]`（`opt-level=2`），在 [oar](crates/agent/oar/Cargo.toml)/[kit](crates/kit/Cargo.toml)/[machine](crates/agent/machine/Cargo.toml)/[server](crates/server/Cargo.toml) 以可选特性 `--features loom` 启用（避开全局 `--cfg loom` 与 `event-listener` 冲突），运行 `just rust-loom [package]`。`#[cfg(feature = "loom")]` 仅限 [loom_sync.rs](crates/agent/oar/src/loom_sync.rs) 与 `mod loom_models`，3 线程模型应设 `preemption_bound = Some(2)`。

| 内核 | 位置 | 核心不变量 |
|---|---|---|
| `AsyncTeardownGate` | [gate/mod.rs](crates/kit/src/sync/gate/mod.rs) | `ARMED -> TERMINATING -> TERMINATED` + `RollbackGuard`：并发不重入、关闭中不早返、失败回滚唤醒 |
| `AcpTurnMachine` | [turn_state.rs](crates/agent/oar/src/acp/turn_state.rs) | 单 `AtomicU64` 位压缩 + 单 CAS：`TurnFinished` 精确一次、计数永不下溢 |
| `SliceWakeGate` | [feed.rs](crates/server/src/context/feed.rs) | 全局 `seq` + 6 域单调 `dirty_seqs` + `pending_mask`（仅 `0 -> 非零` 触发 `Notify`）：零丢失唤醒、序号不倒退 |
| `SessionGenerationTable` | [gen_table.rs](crates/agent/runtime/src/runtime/session/gen_table.rs) | `remove_if_current(id, generation)` 校验代次：杜绝旧泵误逐新会话与双释放 |

## 原生富内容离线程卸载

`crates/rich` 重组件（[code_block.rs](crates/rich/src/code_block.rs)、[diagram.rs](crates/rich/src/diagram.rs)、[canvas.rs](crates/rich/src/canvas.rs)、[chart.rs](crates/rich/src/chart.rs)）未命中 [lru/mod.rs](crates/kit/src/cache/lru/mod.rs) `LruCache::get_by` 且超阈值（高亮 `4_096` 字节 / `120` 行，Canvas / Chart `4_096` 字节）时，应经 [highlight.rs](crates/rich/src/highlight.rs) `run_offloaded`（Tokio 内走 `spawn_blocking`，否则走 2 线程 `vv-rich-offload` 池）与 `AtomicU64` 代次守卫卸载离主线程，首帧渲染占位。不应在 `highlight.rs` 外用 `Handle::try_current()` 失败回退同步执行。

## 静态护栏清单

| 检查 | 守卫范围 | 命令 |
|---|---|---|
| [ratchets.rs](xtask/src/ratchets.rs) | 禁 `pollster`、`SERVER_BLOCK_ON_CEILING = 0`（仅 `main.rs`）、禁 `apps/mac/src` 用 `rt::handle`、`no-tokio-io-in-gpui-task`、零容忍区禁 `thread::sleep`、禁 `rich` 同步回退、`kit` 三条零天花板棘轮 | `just audit-ratchets` |
| [boundaries.rs](xtask/src/boundaries.rs) | Ring 0 `kit` 三边界、服务端 `L0–L4` 无环 DAG、零破环 trait、脊柱与 `apps/mac/src` 不导具体业务域 | `just audit-boundaries` |
| Rust 全检 / Loom | `fmt`、`clippy -D warnings`、测试 / 4 个状态机内核穷举检验 | `just check --only rust` / `just rust-loom` |
