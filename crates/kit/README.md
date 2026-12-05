# vibevalley-kit

Ring 0 batteries-included application kernel and system engineering primitives for VibeValley, structured along a Laravel-inspired primitive hierarchy with zero workspace dependencies, zero ORM entities, and `default = []`.

Architecture, invariants, and design rationale live in [docs/subsystems/kit.md](docs/subsystems/kit.md).

## Feature Flags

| Feature | Enables |
|---|---|
| *(default)* | `prelude`, `app`, `events`, `broadcast` (`subscribe_loop`, `subscribe_loop_resync`), `queue` (`Job`, `QueueWorker`, `OutboxDispatcher`, `MemoryOutbox`, `KeyedLane`, `BatchCoalescer`), `schedule`, `cache` (`Cache`, `LruCache`, `TtlCache`), `crypt` (`sha256_hex`, `sha512_hex`, `Sha256`, `Sha512`, `hex_encode`, `hex_decode`, `constant_time_eq`), `id` (`new_v7`, `new_v7_prefixed`, `v7_timestamp_ms`, `new_v4_token`, `Uuid`), `fs` (`write_atomic`, `write_atomic_private_sync`), `storage` (local filesystem `StorageBackend`, `StagingArea`, `CasGuard`, `OrphanSweeper`), `process` (`process::command`), `http` (`SseDecoder`, `SseEvent`), `stream` (`Stream`, `StreamExt`, `StreamReader`, `SyncIoBridge`, `FramedRead`, `LinesCodec`), `net` (`install_default_tls`, `WsFrame`, `WsCloseFrame`), `time` (`Clock`, `ManualClock`, `Instant`, `now_ms`), `core`, `rt`, `sync` (`Snapshot`, `Mutex`, `RwLock`, `CancellationToken`, `DropGuard`, `KeyLock`, `FlightGroup`), `task` (`TaskGroup`, `spawn`, `spawn_blocking`, `sleep`, `timeout`, `map_bounded`, `try_map_bounded`), `testing`, `trace` |
| `db-sql` | `db` (SQLite WAL split pools, `QuerySpec`, `CursorPage`, `SqlQueryBuilder`, `PostCommitHooks`, `run_with_hooks`, `run_cas_with_hooks`, `retry_cas_locked`, `SeqAllocator`, `SchemaMismatchReport`, `QueryMetrics`, `SqlOutbox`) |
| `postgres` | PostgreSQL pool builder (`connect_postgres_pool`) on top of `db-sql` |
| `net` | Full networking & remote storage stack: pooled outbound `http::Client` / `Response` (`bytes_bounded`, `json_bounded`, `chunk`, `sse_lines`, `sse_events`, `SseStream`), SSRF-guarded outbound helpers, SigV4 S3 `StorageBackend`, gateway RPC dispatcher, `FeedHub` / `FeedChannel`, HTTP byte-range, in-process bridge, remote pairing, `web` (`axum` facade, `web::ws::ServerWs`, `web::sse`, `TestServer`), and `ws` (`tokio-tungstenite` facade) |
| `loom` | Test-only `loom` concurrency model checking (`just rust-loom vibevalley-kit`) |

## Primitive Layers (Laravel Counterparts)

```rust
use vibevalley_kit::prelude::*;
```

- **`app`** (`Application::configure`, `ServiceProvider`, `Lifecycle`, `ShutdownPhase`): deterministic boot + phased shutdown (`Modules` -> `TaskGroup` -> `Runtime` -> `Persistence`).
- **`events`** (`Event`, `EventBus`): `TypeId`-routed sync/async domain event listeners and `TaskGroup`-tracked `emit`.
- **`broadcast`** (`Broadcaster<T>`, `subscribe_loop`, `subscribe_loop_resync`, `BoundedSink`, `LagGuard`, `DirtyMask`): explicit-capacity pub/sub fan-out, managed subscriber loops with structured lag logging, and backpressure stream sinks.
- **`queue`** (`Job`, `QueueWorker`, `OutboxStore`, `OutboxDispatcher`, `KeyedLane`): bounded-concurrency background jobs with cancellation-aware `RetryPolicy` backoff and transactional outbox dispatch.
- **`schedule`** / **`task`** (`Schedule`, `CronExpr`, `Ticker`, `TaskGroup`, `spawn`, `spawn_blocking`, `map_bounded`, `try_map_bounded`, `timeout`): periodic/Cron scheduling, span-propagating task spawning, and order-preserving bounded parallel fan-out.
- **`db`** (`QuerySpec`, `CursorPage`, `SqlQueryBuilder`, `run_with_hooks`, `run_cas_with_hooks`, `retry_cas_locked`): backend-agnostic query specs & cursor pagination, dialect-aware parameterized SQL builder (900-param chunked `IN`), and Unit-of-Work transactions with sharded `KeyLock`, bounded CAS conflict retries, and commit-only `PostCommitHooks`.
- **`id`** (`new_v7`, `new_v7_prefixed`, `v7_timestamp_ms`, `new_v4_token`, `Uuid`): monotonic time-sortable UUID v7 entity IDs and random UUID v4 opaque tokens.
- **`cache`** / **`fs`** / **`process`** / **`http`** / **`storage`** / **`testing`**: `Cache<K, V>` (`.remember` single-flight), atomic sibling writes (`fs::write_atomic`), `kill_on_drop` bounded `process::command`, UTF-8-safe `SseDecoder` + `http::Client`, multi-backend `StorageBackend`, and `Kit::fake(start_ms)`.

## Verification

```bash
cargo test -p vibevalley-kit
cargo test -p vibevalley-kit --features "db-sql,postgres,net"
just rust-loom vibevalley-kit
```
