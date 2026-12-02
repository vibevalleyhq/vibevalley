# vibevalley-kit

Ring 0 batteries-included application kernel and system engineering primitives for VibeValley, structured along a Laravel-inspired primitive hierarchy with zero workspace dependencies, zero ORM entities, and `default = []`.

Architecture, invariants, and design rationale live in [docs/subsystems/kit.md](docs/subsystems/kit.md).

## Feature Flags

| Feature | Enables |
|---|---|
| *(default)* | `prelude`, `app`, `events`, `broadcast`, `queue` (`Job`, `QueueWorker`, `MemoryOutbox`, `KeyedLane`, `BatchCoalescer`), `schedule`, `cache`, `core`, `rt`, `sync`, `task`, `testing`, `trace` |
| `db-sql` | `db` (SQLite WAL split pools, `PostCommitHooks`, `run_with_hooks`, `run_cas_with_hooks`, `retry_cas_locked`, `SeqAllocator`, `SchemaMismatchReport`, `QueryMetrics`, `SqlOutbox`) |
| `postgres` | PostgreSQL pool builder (`connect_postgres_pool`) on top of `db-sql` |
| `storage-fs` | Local filesystem `StorageBackend`, `StagingArea`, `CasGuard`, `OrphanSweeper` |
| `storage-s3` | SigV4 S3 `StorageBackend` and presigned URL support |
| `net-client` | SSRF-guarded outbound HTTP client and bounded body readers |
| `net-gateway` | Gateway RPC dispatcher, `FeedHub` / `FeedChannel`, HTTP byte-range, in-process bridge, and remote pairing primitives |
| `loom` | Test-only `loom` concurrency model checking (`just rust-loom vibevalley-kit`) |

## Primitive Layers (Laravel Counterparts)

```rust
use vibevalley_kit::prelude::*;
```

- **`app`** (`Application::configure`, `ServiceProvider`, `Lifecycle`, `ShutdownPhase`): deterministic boot + phased shutdown (`Modules` -> `TaskGroup` -> `Runtime` -> `Persistence`).
- **`events`** (`Event`, `EventBus`): `TypeId`-routed sync/async domain event listeners and `TaskGroup`-tracked `emit`.
- **`broadcast`** (`Broadcaster<T>`, `BoundedSink`, `LagGuard`, `DirtyMask`): explicit-capacity pub/sub fan-out and backpressure stream sinks.
- **`queue`** (`Job`, `QueueWorker`, `OutboxStore`, `KeyedLane`): bounded-concurrency background jobs with cancellation-aware `RetryPolicy` backoff and transactional outbox.
- **`schedule`** (`Schedule`, `CronExpr`, `CronScheduler`, `Ticker`): `.every(name, interval)` and `.cron_in_zone(name, expr, zone, ...)` with mid-tick cancellation and wake-on-resume.
- **`db`** (`run_with_hooks`, `run_cas_with_hooks`, `retry_cas_locked`): Unit-of-Work transactions with sharded `KeyLock`, bounded CAS conflict retries, and commit-only `PostCommitHooks`.
- **`cache`** / **`storage`** / **`net`** / **`testing`**: `LruCache`/`TtlCache`/`ReadThrough`, multi-backend `StorageBackend`, SSRF-safe HTTP, and `Kit::fake(start_ms)`.

## Verification

```bash
cargo test -p vibevalley-kit
cargo test -p vibevalley-kit --features "db-sql,postgres,storage-fs,storage-s3,net-client,net-gateway"
just rust-loom vibevalley-kit
```
