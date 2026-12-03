//! Startup database schema verification across SQLite and PostgreSQL.
//!
//! Ensures forward-only SeaORM migrations cannot silently skip an older
//! un-migrated database (via `CREATE TABLE IF NOT EXISTS`) or allow column
//! drift between [`crate::db::entity`] (31 business tables) + `vibevalley-kit`
//! mechanism tables (`outbox_item`, `seq_counter`) and the live database schema.

use std::collections::{BTreeMap, BTreeSet};
use std::path::Path;

use sea_orm::{ConnectionTrait, DatabaseBackend, DatabaseConnection, EntityName, Iden, Iterable, Statement};
use vibevalley_kit::db::schema::{
    ActualColumn, ExpectedTable, collect_drifts, is_sqlite_fts_auxiliary_table, list_tables_sql, postgres_columns_sql, sqlite_table_info_sql,
};
pub use vibevalley_kit::db::schema::{SchemaMismatchReport, TableDrift};

use crate::db::{DbBackend, DbError, DbResult};

const SERVER_MIGRATIONS_TABLE: &str = "seaql_server_migrations";

#[cfg(test)]
const EXPECTED_KIT_TABLES: &[&str] = &["outbox_item", "seq_counter"];

const EXPECTED_DURABLE_TABLES: &[&str] = &[
    "durable_conversation",
    "durable_document",
    "durable_entry",
    "durable_signal",
    "durable_submission",
    "durable_task",
];

macro_rules! entity_table {
    ($mod_name:ident) => {{
        use crate::db::entity::$mod_name::{Column, Entity};
        ExpectedTable::new(Entity.table_name(), Column::iter().map(|col| Iden::to_string(&col)))
    }};
}

fn expected_server_entity_schema() -> Vec<ExpectedTable> {
    vec![
        entity_table!(attachment),
        entity_table!(channel),
        entity_table!(channel_delivery),
        entity_table!(channel_mention),
        entity_table!(channel_message),
        entity_table!(channel_participant),
        entity_table!(connector_account),
        entity_table!(connector_inbound),
        entity_table!(connector_outbox),
        entity_table!(cron),
        entity_table!(entity_link),
        entity_table!(issue),
        entity_table!(issue_comment),
        entity_table!(media_input),
        entity_table!(media_input_pin),
        entity_table!(media_job),
        entity_table!(media_library_item),
        entity_table!(memory),
        entity_table!(note),
        entity_table!(note_change),
        entity_table!(note_collab),
        entity_table!(note_suggestion),
        entity_table!(note_version),
        entity_table!(pull),
        entity_table!(remote_device),
        entity_table!(session),
        entity_table!(session_event),
        entity_table!(session_mailbox),
        entity_table!(session_run),
    ]
}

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
    all
}

const SQLITE_FTS_PREFIXES: &[&str] = &["channel_message_fts", "memory_fts", "attachment_fts"];

fn to_kit_backend(backend: DatabaseBackend) -> DbBackend {
    match backend {
        DatabaseBackend::Postgres => DbBackend::Postgres,
        _ => DbBackend::Sqlite,
    }
}

async fn list_existing_tables(conn: &DatabaseConnection, backend: DatabaseBackend) -> DbResult<BTreeSet<String>> {
    let sql = list_tables_sql(to_kit_backend(backend));
    let rows = conn.query_all_raw(Statement::from_string(backend, sql)).await?;
    let mut tables = BTreeSet::new();
    for row in rows {
        let name: String = row.try_get_by_index(0)?;
        if backend == DatabaseBackend::Sqlite && is_sqlite_fts_auxiliary_table(&name, SQLITE_FTS_PREFIXES) {
            continue;
        }
        tables.insert(name);
    }
    Ok(tables)
}

async fn list_applied_migrations(conn: &DatabaseConnection, backend: DatabaseBackend, existing_tables: &BTreeSet<String>) -> DbResult<Vec<String>> {
    if !existing_tables.contains(SERVER_MIGRATIONS_TABLE) {
        return Ok(Vec::new());
    }
    let sql = format!("SELECT version FROM {SERVER_MIGRATIONS_TABLE} ORDER BY version");
    let rows = conn.query_all_raw(Statement::from_string(backend, sql)).await?;
    let mut versions = Vec::with_capacity(rows.len());
    for row in rows {
        let version: String = row.try_get_by_index(0)?;
        versions.push(version);
    }
    Ok(versions)
}

async fn load_actual_columns(
    conn: &DatabaseConnection,
    backend: DatabaseBackend,
    existing_tables: &BTreeSet<String>,
) -> DbResult<BTreeMap<String, Vec<ActualColumn>>> {
    let mut out: BTreeMap<String, Vec<ActualColumn>> = BTreeMap::new();
    match backend {
        DatabaseBackend::Postgres => {
            let rows = conn.query_all_raw(Statement::from_string(backend, postgres_columns_sql())).await?;
            for row in rows {
                let table_name: String = row.try_get_by_index(0)?;
                let column_name: String = row.try_get_by_index(1)?;
                let is_nullable: String = row.try_get_by_index(2)?;
                let column_default: Option<String> = row.try_get_by_index(3)?;
                let required_without_default = is_nullable.eq_ignore_ascii_case("NO") && column_default.is_none();
                out.entry(table_name).or_default().push(ActualColumn {
                    name: column_name,
                    required_without_default,
                });
            }
        }
        _ => {
            for table in existing_tables {
                let sql = sqlite_table_info_sql(table);
                let rows = conn.query_all_raw(Statement::from_string(backend, sql)).await?;
                let mut cols = Vec::with_capacity(rows.len());
                for row in rows {
                    let name: String = row.try_get_by_index(1)?;
                    let notnull: i64 = row.try_get_by_index(3)?;
                    let dflt_value: Option<String> = row.try_get_by_index(4)?;
                    let pk: i64 = row.try_get_by_index(5)?;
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

/// Verifies after running migrations that every business entity table (31), kit mechanism table (2),
/// and durable execution table (6) exists with all expected columns and no blocking legacy columns.
pub(crate) async fn verify_schema(conn: &DatabaseConnection, backend: DbBackend, db_path: Option<&Path>) -> DbResult<()> {
    let raw_backend = conn.get_database_backend();
    let existing_tables = list_existing_tables(conn, raw_backend).await?;
    let applied_migrations = list_applied_migrations(conn, raw_backend, &existing_tables).await?;
    let actual_columns = load_actual_columns(conn, raw_backend, &existing_tables).await?;
    let expected = expected_full_schema();
    let drifts = collect_drifts(&expected, EXPECTED_DURABLE_TABLES, &existing_tables, &actual_columns);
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

    use sea_orm::{ConnectionTrait, Database as SeaDatabase, Statement};

    use super::*;
    use crate::db::Database;

    #[tokio::test]
    async fn fresh_migrations_match_all_entities_exactly() {
        let dir = tempfile::tempdir().unwrap();
        let db = Database::open(dir.path()).await.unwrap();

        let existing = list_existing_tables(db.write_conn(), DatabaseBackend::Sqlite).await.unwrap();
        let expected_entity_names: BTreeSet<String> = expected_server_entity_schema().into_iter().map(|t| t.name).collect();
        let kit_names: BTreeSet<&str> = EXPECTED_KIT_TABLES.iter().copied().collect();
        let durable_names: BTreeSet<&str> = EXPECTED_DURABLE_TABLES.iter().copied().collect();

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
            "expected 29 business ORM entity files (incl. issue_comment; outbox_item & seq_counter retired to kit; channel_member/read_cursor/seen consolidated into channel_participant)"
        );
        assert_eq!(
            expected_entity_names, entity_files,
            "expected_server_entity_schema must list every db/entity/*.rs file"
        );
        for kit_table in EXPECTED_KIT_TABLES {
            assert!(existing.contains(*kit_table), "kit mechanism table `{kit_table}` must exist in migrated DB");
        }

        let applied = list_applied_migrations(db.read_conn(), DatabaseBackend::Sqlite, &existing).await.unwrap();
        assert_eq!(applied, vec!["m20261203_000001_baseline".to_string()]);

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

        let fts_tables: BTreeSet<String> = db
            .read_conn()
            .query_all_raw(Statement::from_string(
                DatabaseBackend::Sqlite,
                "SELECT name FROM sqlite_master WHERE type = 'table' AND name IN ('channel_message_fts', 'memory_fts', 'attachment_fts')",
            ))
            .await
            .unwrap()
            .into_iter()
            .map(|r| r.try_get_by_index::<String>(0).unwrap())
            .collect();
        assert_eq!(
            fts_tables,
            BTreeSet::from(["attachment_fts".to_string(), "channel_message_fts".to_string(), "memory_fts".to_string(),]),
            "baseline migration must create all SQLite FTS5 virtual tables"
        );

        // Partial unique index must reject a second primary_thread for the same issue.
        db.write_conn()
            .execute_unprepared(
                "INSERT INTO entity_link (source_kind, source_id, kind, target_kind, target_id, origin, created_by, created_at)
                 VALUES ('issue', 'i1', 'primary_thread', 'channel', 'th_1', 'explicit', 'user:self', 1000)",
            )
            .await
            .unwrap();
        let slot_conflict = db
            .write_conn()
            .execute_unprepared(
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

        let url = format!("sqlite://{}?mode=rwc", db_path.display());
        let conn = SeaDatabase::connect(&url).await.unwrap();
        conn.execute_unprepared("ALTER TABLE issue DROP COLUMN machine_id;").await.unwrap();
        conn.close().await.unwrap();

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

        let url = format!("sqlite://{}?mode=rwc", db_path.display());
        let conn = SeaDatabase::connect(&url).await.unwrap();
        conn.execute_unprepared("DROP TABLE issue_comment;").await.unwrap();
        conn.close().await.unwrap();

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
        db.write_conn()
            .execute_unprepared(
                "INSERT INTO channel (id, type, is_default, created_at, name)
                 VALUES ('general', 'channel', 1, 100, 'general')",
            )
            .await
            .unwrap();
        db.close().await;
        drop(db);

        // Normal re-open on an already-migrated DB succeeds and preserves rows.
        let reopened = Database::open_at(&db_path).await.unwrap();
        let name: String = reopened
            .read_conn()
            .query_one_raw(Statement::from_string(DatabaseBackend::Sqlite, "SELECT name FROM channel WHERE id = 'general'"))
            .await
            .unwrap()
            .unwrap()
            .try_get_by_index(0)
            .unwrap();
        assert_eq!(name, "general");
        reopened.close().await;
        drop(reopened);

        // Simulate an already up-to-date local dev DB that recorded historical migration
        // names prior to the pre-release baseline squash: running the IF NOT EXISTS baseline
        // must succeed without data loss and pass verify_schema.
        let url = format!("sqlite://{}?mode=rwc", db_path.display());
        let conn = SeaDatabase::connect(&url).await.unwrap();
        conn.execute_unprepared(
            "DELETE FROM seaql_server_migrations;
             INSERT INTO seaql_server_migrations (version, applied_at)
             VALUES ('m20261203_100001_create_issue_comment', 1700000000);",
        )
        .await
        .unwrap();
        conn.close().await.unwrap();

        let squashed = Database::open_at(&db_path)
            .await
            .expect("idempotent baseline must succeed against up-to-date pre-squash DB");
        let name_after: String = squashed
            .read_conn()
            .query_one_raw(Statement::from_string(DatabaseBackend::Sqlite, "SELECT name FROM channel WHERE id = 'general'"))
            .await
            .unwrap()
            .unwrap()
            .try_get_by_index(0)
            .unwrap();
        assert_eq!(name_after, "general");
        squashed.close().await;
    }
}
