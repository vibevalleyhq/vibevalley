//! Startup database schema verification across SQLite and PostgreSQL.
//!
//! Ensures forward-only SQL migrations cannot silently skip an older
//! un-migrated database (via `CREATE TABLE IF NOT EXISTS`) or allow column
//! drift between [`crate::db::entity`] (29 business tables), `v-db`
//! mechanism tables (`outbox_item`, `seq_counter`), and `v-agent` durable tables (6).

use std::collections::{BTreeMap, BTreeSet};
use std::path::Path;

use v_db::schema::{ActualColumn, ExpectedTable, collect_drifts, is_sqlite_fts_auxiliary_table, list_tables_sql, postgres_columns_sql, sqlite_table_info_sql};
pub use v_db::schema::{SchemaMismatchReport, TableDrift};
use v_db::{SqlPool, query_all};

use crate::db::entity::expected_server_entity_schema;
use crate::db::migration::SERVER_MIGRATIONS_TABLE;
use crate::db::{DbBackend, DbError, DbResult};

#[cfg(test)]
const EXPECTED_KIT_TABLES: &[&str] = &["outbox_item", "seq_counter"];

fn expected_kit_schema() -> Vec<ExpectedTable> {
    vec![
        ExpectedTable::new(
            "outbox_item",
            [
                "id",
                "topic",
                "payload_json",
                "status",
                "attempts",
                "available_at",
                "created_at",
                "last_error",
                "locked_until",
            ],
        ),
        ExpectedTable::new("seq_counter", ["name", "last_number"]),
    ]
}

fn expected_full_schema() -> Vec<ExpectedTable> {
    let mut all = expected_server_entity_schema();
    all.extend(expected_kit_schema());
    all.extend(v_agent::durable::entities::expected_durable_schema());
    all
}

const SQLITE_FTS_PREFIXES: &[&str] = &["channel_message_fts", "memory_fts", "attachment_fts"];

async fn list_existing_tables(pool: &SqlPool, backend: DbBackend) -> DbResult<BTreeSet<String>> {
    let rows = query_all(pool, list_tables_sql(backend), &[]).await?;
    let mut tables = BTreeSet::new();
    for row in rows {
        let name: String = row.get_index(0)?;
        if backend == DbBackend::Sqlite && is_sqlite_fts_auxiliary_table(&name, SQLITE_FTS_PREFIXES) {
            continue;
        }
        tables.insert(name);
    }
    Ok(tables)
}

async fn list_applied_migrations(pool: &SqlPool, existing_tables: &BTreeSet<String>) -> DbResult<Vec<String>> {
    if !existing_tables.contains(SERVER_MIGRATIONS_TABLE) {
        return Ok(Vec::new());
    }
    let sql = format!("SELECT version FROM {SERVER_MIGRATIONS_TABLE} ORDER BY version");
    let rows = query_all(pool, &sql, &[]).await?;
    let mut versions = Vec::with_capacity(rows.len());
    for row in rows {
        versions.push(row.get_index::<String>(0)?);
    }
    Ok(versions)
}

async fn load_actual_columns(pool: &SqlPool, backend: DbBackend, existing_tables: &BTreeSet<String>) -> DbResult<BTreeMap<String, Vec<ActualColumn>>> {
    let mut out: BTreeMap<String, Vec<ActualColumn>> = BTreeMap::new();
    match backend {
        DbBackend::Postgres => {
            let rows = query_all(pool, postgres_columns_sql(), &[]).await?;
            for row in rows {
                let table_name: String = row.get_index(0)?;
                let column_name: String = row.get_index(1)?;
                let is_nullable: String = row.get_index(2)?;
                let column_default: Option<String> = row.get_index(3)?;
                let required_without_default = is_nullable.eq_ignore_ascii_case("NO") && column_default.is_none();
                out.entry(table_name).or_default().push(ActualColumn {
                    name: column_name,
                    required_without_default,
                });
            }
        }
        DbBackend::Sqlite => {
            for table in existing_tables {
                let sql = sqlite_table_info_sql(table);
                let rows = query_all(pool, &sql, &[]).await?;
                let mut cols = Vec::with_capacity(rows.len());
                for row in rows {
                    let name: String = row.get_index(1)?;
                    let notnull: i64 = row.get_index(3)?;
                    let dflt_value: Option<String> = row.get_index(4)?;
                    let pk: i64 = row.get_index(5)?;
                    cols.push(ActualColumn {
                        name,
                        required_without_default: notnull != 0 && dflt_value.is_none() && pk == 0,
                    });
                }
                out.insert(table.clone(), cols);
            }
        }
    }
    Ok(out)
}

/// Verifies after running migrations that every business entity table (29), mechanism table (2),
/// and durable execution table (6) exists with all expected columns and no blocking legacy columns.
pub(crate) async fn verify_schema(pool: &SqlPool, backend: DbBackend, db_path: Option<&Path>) -> DbResult<()> {
    let existing_tables = list_existing_tables(pool, backend).await?;
    let applied_migrations = list_applied_migrations(pool, &existing_tables).await?;
    let actual_columns = load_actual_columns(pool, backend, &existing_tables).await?;
    let expected = expected_full_schema();
    let drifts = collect_drifts(&expected, &[], &existing_tables, &actual_columns);
    if drifts.is_empty() {
        return Ok(());
    }
    let report = SchemaMismatchReport {
        backend,
        db_path: db_path.map(Path::to_path_buf),
        migrations_table: SERVER_MIGRATIONS_TABLE.to_owned(),
        legacy_untracked: false,
        applied_migrations,
        drifts,
    };
    Err(DbError::from_schema_mismatch(report))
}

#[cfg(test)]
mod tests {
    use std::collections::BTreeSet;
    use std::path::Path;

    use v_db::{SqlitePoolConfig, connect_sqlite_pool, exec_raw_sql, query_scalar};

    use super::*;
    use crate::db::Database;

    #[tokio::test]
    async fn fresh_migrations_match_all_entities_exactly() {
        let dir = tempfile::tempdir().unwrap();
        let db = Database::open(dir.path()).await.unwrap();

        let existing = list_existing_tables(db.write_pool(), DbBackend::Sqlite).await.unwrap();
        let expected_entity_names: BTreeSet<String> = expected_server_entity_schema().into_iter().map(|t| t.name).collect();
        let kit_names: BTreeSet<&str> = EXPECTED_KIT_TABLES.iter().copied().collect();
        let durable_names: BTreeSet<String> = v_agent::durable::entities::expected_durable_schema().into_iter().map(|t| t.name).collect();

        let entity_dir = Path::new(env!("CARGO_MANIFEST_DIR")).join("src/db/entity");
        let mut entity_files = BTreeSet::new();
        for entry in std::fs::read_dir(&entity_dir).unwrap() {
            let entry = entry.unwrap();
            let name = entry.file_name().to_string_lossy().into_owned();
            if name != "mod.rs" && name.ends_with(".rs") {
                entity_files.insert(name.trim_end_matches(".rs").to_owned());
            }
        }

        assert_eq!(
            entity_files.len(),
            29,
            "expected 29 business entity files (channel_delivery & session_mailbox unified into session_inbox; channel_member/read_cursor/seen consolidated into channel_participant)"
        );
        assert_eq!(
            expected_entity_names, entity_files,
            "expected_server_entity_schema must list every db/entity/*.rs file"
        );
        for kit_table in EXPECTED_KIT_TABLES {
            assert!(existing.contains(*kit_table), "kit mechanism table `{kit_table}` must exist in migrated DB");
        }

        let applied = list_applied_migrations(db.read_pool(), &existing).await.unwrap();
        let expected_migrations: Vec<String> = crate::db::migration::MIGRATIONS.iter().map(|m| m.version.to_string()).collect();
        assert_eq!(applied, expected_migrations);

        let server_tables: BTreeSet<String> = existing
            .into_iter()
            .filter(|name| {
                name != "seaql_migrations" && name != SERVER_MIGRATIONS_TABLE && !durable_names.contains(name.as_str()) && !kit_names.contains(name.as_str())
            })
            .collect();
        assert_eq!(
            server_tables, expected_entity_names,
            "migrations must create exact same business tables as entities"
        );

        let fts_tables: BTreeSet<String> = query_all(
            db.read_pool(),
            "SELECT name FROM sqlite_master WHERE type = 'table' AND name IN ('channel_message_fts', 'memory_fts', 'attachment_fts')",
            &[],
        )
        .await
        .unwrap()
        .into_iter()
        .map(|r| r.get_index::<String>(0).unwrap())
        .collect();
        assert_eq!(
            fts_tables,
            BTreeSet::from(["attachment_fts".to_string(), "channel_message_fts".to_string(), "memory_fts".to_string()]),
            "baseline migration must create all SQLite FTS5 virtual tables"
        );

        // Partial unique index must reject a second primary_thread for the same issue.
        exec_raw_sql(
            db.write_pool(),
            "INSERT INTO entity_link (source_kind, source_id, kind, target_kind, target_id, origin, created_by, created_at)
             VALUES ('issue', 'i1', 'primary_thread', 'channel', 'th_1', 'explicit', 'user:self', 1000)",
        )
        .await
        .unwrap();
        let slot_conflict = exec_raw_sql(
            db.write_pool(),
            "INSERT INTO entity_link (source_kind, source_id, kind, target_kind, target_id, origin, created_by, created_at)
             VALUES ('issue', 'i1', 'primary_thread', 'channel', 'th_2', 'explicit', 'user:self', 2000)",
        )
        .await;
        assert!(slot_conflict.is_err(), "partial unique index must reject second primary_thread");

        db.close().await;
    }

    #[tokio::test]
    async fn drifted_db_with_missing_column_is_rejected() {
        let dir = tempfile::tempdir().unwrap();
        let db_path = dir.path().join("server.db");
        let db = Database::open_at(&db_path).await.unwrap();
        db.close().await;
        drop(db);

        let pool = SqlPool::Sqlite(connect_sqlite_pool(&SqlitePoolConfig::writer(&db_path)).await.unwrap());
        exec_raw_sql(&pool, "ALTER TABLE issue DROP COLUMN machine_id;").await.unwrap();
        pool.close().await;

        let err = Database::open_at(&db_path).await.err().expect("drifted db must fail verify_schema");
        let report = err.schema_mismatch().expect("expected SchemaMismatch DbError");
        assert!(!report.legacy_untracked);
        assert!(!report.applied_migrations.is_empty());
        assert_eq!(report.drifts.len(), 1);
        assert_eq!(report.drifts[0].table, "issue");
        assert!(!report.drifts[0].missing_table);
        assert_eq!(report.drifts[0].missing_columns, vec!["machine_id".to_string()]);
        let detail = report.format_detail();
        assert!(detail.contains("machine_id"));
        assert!(detail.contains("m20261203_000001_baseline"));
    }

    #[tokio::test]
    async fn drifted_db_with_missing_table_is_rejected() {
        let dir = tempfile::tempdir().unwrap();
        let db_path = dir.path().join("server.db");
        let db = Database::open_at(&db_path).await.unwrap();
        db.close().await;
        drop(db);

        let pool = SqlPool::Sqlite(connect_sqlite_pool(&SqlitePoolConfig::writer(&db_path)).await.unwrap());
        exec_raw_sql(&pool, "DROP TABLE issue_comment;").await.unwrap();
        pool.close().await;

        let err = Database::open_at(&db_path).await.err().expect("missing table must fail verify_schema");
        let report = err.schema_mismatch().expect("expected SchemaMismatch DbError");
        assert_eq!(report.drifts.len(), 1);
        assert_eq!(report.drifts[0].table, "issue_comment");
        assert!(report.drifts[0].missing_table);
    }

    #[tokio::test]
    async fn reopen_and_rerun_baseline_on_existing_db_is_idempotent() {
        let dir = tempfile::tempdir().unwrap();
        let db_path = dir.path().join("server.db");

        let db = Database::open_at(&db_path).await.unwrap();
        exec_raw_sql(
            db.write_pool(),
            "INSERT INTO channel (id, type, is_default, created_at, name)
             VALUES ('general', 'channel', 1, 100, 'general')",
        )
        .await
        .unwrap();
        db.close().await;
        drop(db);

        // Normal re-open on an already-migrated DB succeeds and preserves rows.
        let reopened = Database::open_at(&db_path).await.unwrap();
        let name: String = query_scalar(reopened.read_pool(), "SELECT name FROM channel WHERE id = 'general'")
            .await
            .unwrap()
            .unwrap();
        assert_eq!(name, "general");
        reopened.close().await;
        drop(reopened);

        // Simulate an already up-to-date local dev DB that recorded historical migration
        // names prior to the pre-release baseline squash: running the IF NOT EXISTS baseline
        // must succeed without data loss and pass verify_schema.
        let pool = SqlPool::Sqlite(connect_sqlite_pool(&SqlitePoolConfig::writer(&db_path)).await.unwrap());
        exec_raw_sql(
            &pool,
            "DELETE FROM seaql_server_migrations;
             INSERT INTO seaql_server_migrations (version, applied_at)
             VALUES ('m20261203_100001_create_issue_comment', 1700000000);",
        )
        .await
        .unwrap();
        pool.close().await;

        let squashed = Database::open_at(&db_path)
            .await
            .expect("idempotent baseline must succeed against up-to-date pre-squash DB");
        let name_after: String = query_scalar(squashed.read_pool(), "SELECT name FROM channel WHERE id = 'general'")
            .await
            .unwrap()
            .unwrap();
        assert_eq!(name_after, "general");
        squashed.close().await;
    }

    #[tokio::test]
    async fn regression_pre_spine_alpha_db_upgrades_to_session_inbox_and_owner_spine() {
        let dir = tempfile::tempdir().unwrap();
        let db_path = dir.path().join("server.db");

        let db = Database::open_at(&db_path).await.unwrap();
        db.close().await;
        drop(db);

        // Downgrade the fresh DB to the exact pre-PR#412/PR#413 alpha.18 schema:
        // only m20261203_000001_baseline applied, no issue.refining, no session.owner_*,
        // no connector_outbox.meta/available_at, and legacy channel_delivery + session_mailbox tables.
        let pool = SqlPool::Sqlite(connect_sqlite_pool(&SqlitePoolConfig::writer(&db_path)).await.unwrap());
        exec_raw_sql(
            &pool,
            "PRAGMA foreign_keys = OFF;
             DROP TABLE session_inbox;
             DROP INDEX session_owner;
             ALTER TABLE session DROP COLUMN owner_type;
             ALTER TABLE session DROP COLUMN owner_id;
             ALTER TABLE session DROP COLUMN mode;
             ALTER TABLE session ADD COLUMN base TEXT;
             ALTER TABLE session ADD COLUMN helper_mode TEXT;
             DROP TABLE entity_link;
             CREATE TABLE entity_link (
                 source_kind TEXT NOT NULL,
                 source_id TEXT NOT NULL,
                 kind TEXT NOT NULL,
                 target_kind TEXT NOT NULL,
                 target_id TEXT NOT NULL,
                 origin TEXT NOT NULL,
                 reason TEXT,
                 created_by TEXT NOT NULL,
                 created_at INTEGER NOT NULL,
                 PRIMARY KEY (source_kind, source_id, kind, target_kind, target_id)
             );
             DROP INDEX connector_outbox_waiting;
             ALTER TABLE connector_outbox DROP COLUMN meta;
             ALTER TABLE connector_outbox DROP COLUMN available_at;
             CREATE INDEX connector_outbox_waiting ON connector_outbox (connector, state, seq);
             ALTER TABLE issue DROP COLUMN refining;

             CREATE TABLE channel_delivery (
                 id INTEGER PRIMARY KEY AUTOINCREMENT,
                 message_id TEXT NOT NULL,
                 channel_id TEXT NOT NULL,
                 recipient_kind TEXT NOT NULL,
                 recipient_id TEXT NOT NULL,
                 reason TEXT NOT NULL,
                 wakes BOOLEAN NOT NULL DEFAULT FALSE,
                 held_by TEXT,
                 status TEXT NOT NULL DEFAULT 'pending',
                 created_at INTEGER NOT NULL,
                 settled_at INTEGER
             );
             CREATE TABLE session_mailbox (
                 id INTEGER PRIMARY KEY AUTOINCREMENT,
                 session_id TEXT NOT NULL,
                 idempotency_key TEXT NOT NULL UNIQUE,
                 source TEXT NOT NULL,
                 source_message_id TEXT,
                 payload TEXT NOT NULL,
                 status TEXT NOT NULL,
                 created_at INTEGER NOT NULL,
                 updated_at INTEGER NOT NULL,
                 result TEXT,
                 locked_until INTEGER
             );

             INSERT INTO channel (id, type, is_default, created_at, name)
             VALUES ('general', 'channel', 1, 100, 'general');

             INSERT INTO session (id, controller, role, name, profile, runtime, brief, cwd, policy, bindings, hired_at, runs, phase, departed, base, helper_mode)
             VALUES
                 ('orchestrator', 'daemon', 'orchestrator', 'Orch', 'main', 'claude', '', NULL, '{}', '[]', 100, 0, 'idle', 0, NULL, NULL),
                 ('w1', 'user', NULL, 'W1', NULL, 'claude', '', '/tmp/ws', '{}', '[]', 100, 0, 'idle', 0, 'main', NULL),
                 ('helper-1', 'issueBoard', 'worker', 'Helper', NULL, 'claude', '', NULL, '{}', '[]', 100, 0, 'idle', 0, NULL, 'drafting');

             INSERT INTO entity_link (source_kind, source_id, kind, target_kind, target_id, origin, created_by, created_at)
             VALUES ('issue', 'iss-1', 'helper_session', 'session', 'helper-1', 'explicit', 'user:self', 100);

             INSERT INTO channel_delivery (message_id, channel_id, recipient_kind, recipient_id, reason, wakes, held_by, status, created_at, settled_at)
             VALUES
                 ('m1', 'general', 'agent', 'orchestrator', 'mention', 1, NULL, 'delivered', 1000, 1050),
                 ('m2', 'general', 'user', 'user', 'direct', 0, NULL, 'pending', 2000, NULL);

             INSERT INTO session_mailbox (session_id, idempotency_key, source, source_message_id, payload, status, created_at, updated_at, result, locked_until)
             VALUES
                 ('w1', 'mb-key-1', 'workspace_user', 'm3', '{\"text\":\"hi\"}', 'done', 3000, 3100, NULL, NULL),
                 ('orchestrator', 'mb-key-2', 'channel_orchestrator', 'm4', '{\"text\":\"ping\"}', 'pending', 4000, 4000, NULL, NULL);

             INSERT INTO connector_outbox (connector, message_id, body, state, created_at)
             VALUES ('feishu', 'm1', 'hello', 'sent', 1000);

             DELETE FROM seaql_server_migrations WHERE version <> 'm20261203_000001_baseline';
             PRAGMA foreign_keys = ON;",
        )
        .await
        .unwrap();
        pool.close().await;

        let upgraded = Database::open_at(&db_path)
            .await
            .expect("alpha.18 database must upgrade cleanly through forward migrations");

        let inbox_count: i64 = query_scalar(upgraded.read_pool(), "SELECT COUNT(*) FROM session_inbox").await.unwrap().unwrap();
        assert_eq!(inbox_count, 4, "all channel_delivery and session_mailbox rows must migrate into session_inbox");

        let delivered_status: String = query_scalar(
            upgraded.read_pool(),
            "SELECT status FROM session_inbox WHERE idempotency_key = 'ch:m1:agent:orchestrator'",
        )
        .await
        .unwrap()
        .unwrap();
        assert_eq!(delivered_status, "done", "legacy channel_delivery status 'delivered' maps to 'done'");

        let mailbox_recipient: String = query_scalar(
            upgraded.read_pool(),
            "SELECT recipient_kind || ':' || recipient_id FROM session_inbox WHERE idempotency_key = 'mb-key-1'",
        )
        .await
        .unwrap()
        .unwrap();
        assert_eq!(mailbox_recipient, "session:w1");

        let orch_owner: String = query_scalar(
            upgraded.read_pool(),
            "SELECT owner_type || ':' || owner_id FROM session WHERE id = 'orchestrator'",
        )
        .await
        .unwrap()
        .unwrap();
        assert_eq!(orch_owner, "orchestrator:main");

        let ws_owner: String = query_scalar(upgraded.read_pool(), "SELECT owner_type || ':' || owner_id FROM session WHERE id = 'w1'")
            .await
            .unwrap()
            .unwrap();
        assert_eq!(ws_owner, "workspace:/tmp/ws");

        let helper_owner: String = query_scalar(upgraded.read_pool(), "SELECT owner_type || ':' || owner_id FROM session WHERE id = 'helper-1'")
            .await
            .unwrap()
            .unwrap();
        assert_eq!(helper_owner, "issue:iss-1");

        let helper_mode_migrated: String = query_scalar(upgraded.read_pool(), "SELECT mode FROM session WHERE id = 'helper-1'")
            .await
            .unwrap()
            .unwrap();
        assert_eq!(
            helper_mode_migrated, "draft",
            "legacy helper_mode 'drafting' migrates to canonical mode 'draft'"
        );

        let remaining_helper_links: i64 = query_scalar(upgraded.read_pool(), "SELECT COUNT(*) FROM entity_link WHERE kind = 'helper_session'")
            .await
            .unwrap()
            .unwrap();
        assert_eq!(remaining_helper_links, 0, "retired helper_session links must be purged on upgrade");

        let outbox_avail: i64 = query_scalar(upgraded.read_pool(), "SELECT available_at FROM connector_outbox WHERE message_id = 'm1'")
            .await
            .unwrap()
            .unwrap();
        assert_eq!(outbox_avail, 0);

        upgraded.close().await;
        drop(upgraded);

        // Re-opening after upgrade must be a clean idempotent no-op.
        let reopened = Database::open_at(&db_path).await.expect("reopen after upgrade must succeed");
        reopened.close().await;
    }

    #[tokio::test]
    async fn regression_delete_channel_cleans_session_inbox_rows() {
        let dir = tempfile::tempdir().unwrap();
        let svc = crate::Service::open(dir.path()).await.unwrap();
        let db = svc.database();

        exec_raw_sql(
            db.write_pool(),
            "INSERT INTO channel (id, type, name, is_default, notify, created_at) VALUES ('ch-del-1', 'channel', 'temp', 0, 'all', 1);
             INSERT INTO session_inbox (recipient_kind, recipient_id, channel_id, idempotency_key, source, source_message_id, reason, wakes, payload, status, created_at, updated_at)
             VALUES ('agent', 'main', 'ch-del-1', 'ch:del-msg:agent:main', 'channel', 'del-msg', 'mention', 1, 'hi', 'pending', 10, 10);",
        )
        .await
        .unwrap();

        let tx = svc.begin_tx().await.unwrap();
        svc.channel.delete_channel_in_tx(&tx, "ch-del-1").await.unwrap();
        tx.commit().await.unwrap();

        let remaining: i64 = query_scalar(db.read_pool(), "SELECT COUNT(*) FROM session_inbox WHERE channel_id = 'ch-del-1'")
            .await
            .unwrap()
            .unwrap();
        assert_eq!(
            remaining, 0,
            "delete_channel must purge session_inbox rows without touching dropped channel_delivery"
        );
        svc.close().await;
    }
}
