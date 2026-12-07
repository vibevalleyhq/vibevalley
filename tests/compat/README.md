# VibeValley M0 Compatibility Harness (`tests/compat/`)

Frozen Rust-to-Go parity fixtures and mechanical verification tests for the MyGo migration (`CGO_ENABLED=0`).

## Frozen Reference Assets (`fixtures/`)

| File / Directory | Source of Truth | Scope |
|---|---|---|
| `fixtures/server_schema.sql` | `crates/store-sql/src/db/migration/*` + `v/agent/src/durable/migration/*` | Exact canonical SQLite DDL for all **37 tables** (29 business + 2 kit mechanism + 6 durable), **407 columns**, **79 named indexes**, **3 FTS5 trigram virtual tables**, **9 FTS5 triggers**, and **2 migration tracking tables** (`seaql_server_migrations`, `seaql_migrations`) |
| `fixtures/server_seed.sql` | `crates/store-sql` + `v/agent` | Deterministic realistic seed populating all 37 tables with Rust JSON encodings, epoch-ms timestamps, 0/1 booleans, valid FKs, and FTS5 searchable content |
| `fixtures/schema_manifest.json` | Extracted from live SQLite + cross-checked vs Rust `sql_table!` entities | Machine-readable expected schema for automated `assertSQLiteSchemaParity` |
| `fixtures/endpoints_manifest.json` | `crates/protocol/src/contract/endpoints/*`, `native.rs`, `envelope.rs` | Exhaustive catalog of **232 RPC endpoints**, **3 native endpoints**, **7 SSE subscriptions**, and **48 BizCodes** (exact op, module, `can` callers, input/result types, HTTP status/kind/retryable) |
| `fixtures/locales_manifest.json` | `crates/core/locales/{zh,en}/*.json` | **51 locale namespaces** (`5,707` keys) with zh/en key-set inventory |
| `fixtures/protocol/` | `crates/protocol/golden/**` | Frozen verbatim copy of all **45 protocol & 6-slice projection golden JSON fixtures** (17 root goldens, 5 projection fold+frame goldens, 23 schema goldens) |

## Running

```bash
CGO_ENABLED=0 go test -race -v ./tests/compat/...
```
