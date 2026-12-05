# v

Domain-agnostic Rust application framework (`v-core`, `v-net`, `v-db`) with zero product dependencies, zero ORM entities, and zero mutable process globals.

Architecture, invariants, and design rationale live in [docs/subsystems/kit.md](docs/subsystems/kit.md).

## Crates

| Crate | Path | Responsibility |
|---|---|---|
| `v-core` | `v/core` | `app` (`Application`, `Lifecycle`), `events` (`EventBus`), `broadcast` (`Broadcaster`, `subscribe`), `queue` (`Job`, `QueueWorker`, `OutboxDispatcher`, `MemoryOutbox`, `KeyedLane`, `BatchCoalescer`), `schedule`, `cache`, `crypt`, `id`, `fs`, `git`, `process`, `storage` (`LocalFsStorage`, `MemoryStorage`, `StagingArea`, `OrphanSweeper`), `time` (`Clock`, `ManualClock`), `core`, `rt`, `sync`, `task`, `testing`, `trace` |
| `v-net` | `v/net` | `http` (`Client`, `SseDecoder`, `SseStream`), `net` (loopback, SSRF outbound, gateway RPC, `FeedHub`, bridge, remote pairing), `web` (`axum` facade, `TestServer`, `ServerWs`), `ws` (`tokio-tungstenite` facade), `s3` (`S3Storage`, SigV4), `stream` |
| `v-db` | `v/db` | SQLite WAL split pools & optional `postgres` pool builder, `QuerySpec`, `CursorPage`, `SqlQueryBuilder`, `tx` (`TxContext`, `PostCommitHooks`, CAS), `outbox` (`SqlOutbox`), `SeqAllocator`, `SchemaMismatchReport`, `QueryMetrics` |

## Verification

```bash
cargo test -p v-core -p v-net -p v-db --features v-db/postgres
just rust-loom v-core
```
