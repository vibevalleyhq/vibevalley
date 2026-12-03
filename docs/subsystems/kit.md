# 基础组件包（`vibevalley-kit`）

`vibevalley-kit` 是 Ring 0 全栈基础原语包，对照 Laravel 分层收拢生命周期、事件总线、广播、队列与 Outbox、调度、双后端 DB 事务/CAS、缓存、存储、网络与确定性测试工具。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `Kit`、`Application`/`Lifecycle`、`EventBus`、`Broadcaster`、`Job`/`Outbox*`、`Schedule`/`TaskGroup`、SQL 池与 `PostCommitHooks`/CAS、`Cache`/`fs`/`process`/`storage`/`http`/`ws`/`web`/`sync`/`time`/`testing` | 业务 `Context` 与 6 路切片（[核心状态](docs/subsystems/core.md)）、SeaORM 实体（`crates/store-sql`）、契约（`crates/protocol`）、业务工作流（[自研 agent](docs/subsystems/brain.md)） |

## 在哪

入口 `crates/kit/src/lib.rs` 与 `crates/kit/src/prelude.rs`，模块按原语分层（`app`/`events`/`broadcast`/`queue`/`schedule`/`db`/`cache`/`fs`/`process`/`storage`/`http`/`ws`/`web`/`sync`/`time`/`testing`）。

## 分层与停机顺序

```mermaid
flowchart LR
  App["Application::boot (rollback on fail)"] --> Kit["Arc<Kit> (embedded in Context)"]
  Kit --> S1["1. Modules"]
  S1 --> S2["2. TaskGroup (cancel + drain)"]
  S2 --> S3["3. Runtime"]
  S3 --> S4["4. Persistence"]
```

## 模型和不变量

- **Ring 0 零业务依赖与按需特性**：`default = []`，禁止依赖业务 crate 或 SeaORM 实体（`xtask/src/boundaries.rs` 强拦）；按需开启 `db-sql`/`postgres`/`storage-*`/`net-*`。
- **提交钩子与同键 CAS 重试**：`run_with_hooks`/`run_cas_with_hooks` 仅在事务提交成功后按 FIFO 执行 `PostCommitHooks` 并返回合并 `DirtyMask`；`retry_cas_locked` 持 `KeyLock<K>` 串行同键写者重折版本冲突。
- **全仓原语收口**：`crates/kit` 外禁止直调裸 `reqwest`/`axum`/`parking_lot`/`arc-swap`/`tokio::spawn`/`std::sync::Mutex` 等底层原语（由 `boundaries.rs`、`sgconfig.yml` 与 `clippy.toml` 守卫）。

## 为什么这样

- **自建显式原语、不用过程宏**：贴合进程内桥、6 路切片与 OAR 并发模型，同时保住增量编译速度。

## 还没做的

- 全仓原语去重收尾：`#342`（`#343`–`#349`）。

## 怎么验证

- `cargo test -p vibevalley-kit`、`just rust-loom vibevalley-kit`、`just check --only audit`。
