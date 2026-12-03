use serde::{Deserialize, Serialize};

use crate::db::engine::{DbBackendKind, SqlPool, SqlitePoolConfig, connect_sqlite_pool};
use crate::db::migrate::{SqlMigration, has_pending_migrations, pending_migrations, run_migrations};
use crate::db::qb::{
    IntoSqlVal, Json, QbError, RawQuery, SqlNullKind, SqlTx, SqlVal, exec_raw_sql, exec_sql, fetch_all_sql, fetch_built_sql, fetch_optional_sql, query_all,
    query_optional, query_scalar, query_scalar_params, table,
};
use crate::db::query::{QuerySpec, QueryValue, SqlQueryBuilder};

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Payload {
    tag: String,
    count: u32,
}

crate::sql_table! {
    pub items("items") -> ItemRow {
        pub id: i64,
        pub name: String,
        pub note: Option<String>,
        pub meta: Json<Payload>,
        pub enabled: bool,
        pub revision: i64,
    }
}

async fn setup_pool() -> SqlPool {
    let pool = SqlPool::Sqlite(connect_sqlite_pool(&SqlitePoolConfig::in_memory()).await.unwrap());
    exec_raw_sql(
        &pool,
        r#"
        CREATE TABLE items (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            name TEXT NOT NULL UNIQUE,
            note TEXT,
            meta TEXT NOT NULL,
            enabled INTEGER NOT NULL,
            revision INTEGER NOT NULL
        );
        "#,
    )
    .await
    .unwrap();
    pool
}

#[test]
fn dialect_renders_sqlite_and_postgres_placeholders_and_when_clauses() {
    let q = table(items::TABLE)
        .where_eq(items::enabled, true)
        .when(false, |q| q.where_eq(items::name, "ignored"))
        .when_some(Some("alpha"), |q, name| q.where_starts_with(items::name, name))
        .where_in(items::id, [1i64, 2, 3])
        .order_asc(items::id)
        .limit(10);

    let (sqlite_sql, sqlite_params) = q.build_select(DbBackendKind::Sqlite, items::COLUMNS).unwrap();
    assert_eq!(
        sqlite_sql,
        "SELECT \"id\", \"name\", \"note\", \"meta\", \"enabled\", \"revision\" FROM \"items\" \
         WHERE \"enabled\" = ? AND \"name\" LIKE ? ESCAPE '\\' AND \"id\" IN (?, ?, ?) \
         ORDER BY \"id\" ASC LIMIT 10"
    );
    assert_eq!(sqlite_params.len(), 5);

    let (pg_sql, pg_params) = q.build_select(DbBackendKind::Postgres, items::COLUMNS).unwrap();
    assert_eq!(
        pg_sql,
        "SELECT \"id\", \"name\", \"note\", \"meta\", \"enabled\", \"revision\" FROM \"items\" \
         WHERE \"enabled\" = $1 AND \"name\" LIKE $2 ESCAPE '\\' AND \"id\" IN ($3, $4, $5) \
         ORDER BY \"id\" ASC LIMIT 10"
    );
    assert_eq!(pg_params, sqlite_params);

    let (empty_in_sql, empty_in_params) = table(items::TABLE)
        .where_in(items::id, Vec::<i64>::new())
        .build_select(DbBackendKind::Postgres, items::COLUMNS)
        .unwrap();
    assert!(empty_in_sql.ends_with("WHERE 1 = 0"));
    assert!(empty_in_params.is_empty());
}

#[tokio::test]
async fn crud_upsert_cas_chunked_insert_and_tx_rollback_work_end_to_end() {
    let pool = setup_pool().await;

    let inserted = table(items::TABLE)
        .insert(|r| {
            r.set(items::name, "first")
                .set(items::note, Some("hello"))
                .set(items::meta, Json(Payload { tag: "a".into(), count: 1 }))
                .set(items::enabled, true)
                .set(items::revision, 1)
        })
        .returning_one(&pool)
        .await
        .unwrap();
    assert_eq!(inserted.name, "first");
    assert_eq!(inserted.note.as_deref(), Some("hello"));
    assert_eq!(inserted.meta, Json(Payload { tag: "a".into(), count: 1 }));
    assert!(inserted.enabled);

    // Upsert updates target columns and increments revision.
    let upserted = table(items::TABLE)
        .upsert(
            &[items::name.name()],
            |r| {
                r.set(items::name, "first")
                    .set(items::note, Option::<String>::None)
                    .set(items::meta, Json(Payload { tag: "b".into(), count: 2 }))
                    .set(items::enabled, false)
                    .set(items::revision, 1)
            },
            |u| {
                u.update_cols(&[items::note.name(), items::meta.name(), items::enabled.name()])
                    .increment(items::revision, 1)
            },
        )
        .returning_one(&pool)
        .await
        .unwrap();
    assert_eq!(upserted.id, inserted.id);
    assert_eq!(upserted.note, None);
    assert_eq!(upserted.revision, 2);
    assert!(!upserted.enabled);

    // Optimistic-lock CAS update succeeds on matching revision and rejects stale revision.
    let next_rev = table(items::TABLE)
        .where_eq(items::id, inserted.id)
        .update_cas(items::revision, 2, |u| u.set(items::enabled, true))
        .exec(&pool)
        .await
        .unwrap();
    assert_eq!(next_rev, 3);

    let conflict = table(items::TABLE)
        .where_eq(items::id, inserted.id)
        .update_cas(items::revision, 2, |u| u.set(items::enabled, false))
        .exec(&pool)
        .await
        .unwrap_err();
    assert!(matches!(
        conflict,
        QbError::RevisionConflict {
            table: "items",
            expected: 2,
            actual: Some(3)
        }
    ));

    // Chunked insert_all handles > 900 total bind params (250 rows * 5 cols = 1250 binds).
    let batch: Vec<i64> = (0..250).collect();
    let count = table(items::TABLE)
        .insert_all(
            &batch,
            |r, i| {
                r.set(items::name, format!("batch-{i}"))
                    .set(items::note, Option::<String>::None)
                    .set(
                        items::meta,
                        Json(Payload {
                            tag: "b".into(),
                            count: *i as u32,
                        }),
                    )
                    .set(items::enabled, *i % 2 == 0)
                    .set(items::revision, 1)
            },
            &pool,
        )
        .await
        .unwrap();
    assert_eq!(count, 250);
    assert_eq!(table(items::TABLE).count(&pool).await.unwrap(), 251);
    assert!(table(items::TABLE).where_eq(items::name, "batch-42").exists(&pool).await.unwrap());
    assert_eq!(table(items::TABLE).max(items::id, &pool).await.unwrap(), Some(252));

    // Transaction rollback drops uncommitted writes.
    let mut tx = SqlTx::begin_write(&pool).await.unwrap();
    table(items::TABLE)
        .insert(|r| {
            r.set(items::name, "rolled-back")
                .set(items::note, Option::<String>::None)
                .set(items::meta, Json(Payload { tag: "x".into(), count: 0 }))
                .set(items::enabled, true)
                .set(items::revision, 1)
        })
        .exec(&mut tx)
        .await
        .unwrap();
    assert!(table(items::TABLE).where_eq(items::name, "rolled-back").exists(&mut tx).await.unwrap());
    tx.rollback().await.unwrap();
    assert!(!table(items::TABLE).where_eq(items::name, "rolled-back").exists(&pool).await.unwrap());

    // Scalar raw query helper works for PRAGMAs.
    let uv: Option<i64> = query_scalar(&pool, "PRAGMA user_version").await.unwrap();
    assert_eq!(uv, Some(0));
    let vals = table(items::TABLE).where_eq(items::name, "first").pluck(items::name, &pool).await.unwrap();
    assert_eq!(vals, vec!["first".to_string()]);
    assert_eq!(SqlVal::Int(1), SqlVal::Int(1));
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum DomainKind {
    Issue,
    Note,
}

crate::sql_enum! {
    pub enum DbKind <=> DomainKind {
        Issue = "issue",
        Note = "note",
    }
}

crate::sql_enum! {
    pub enum DbState {
        Open = "open",
        Closed = "closed",
    }
}

crate::sql_table! {
    pub records("records") -> RecordRow {
        pub id: String,
        pub kind as "type": DbKind,
        pub opt_state: Option<DbState>,
        pub count_i32: i32,
        pub opt_i64: Option<i64>,
        pub opt_bool: Option<bool>,
        pub opt_bytes: Option<Vec<u8>>,
        pub head: i64,
        pub next_val: i64,
    }
}

#[test]
fn typed_nulls_int32_and_query_value_conversion() {
    assert_eq!(IntoSqlVal::<i32>::into_sql_val(7i32).unwrap(), SqlVal::Int32(7));
    assert_eq!(IntoSqlVal::<i64>::into_sql_val(7i32).unwrap(), SqlVal::Int(7));
    assert_eq!(
        IntoSqlVal::<Option<String>>::into_sql_val(Option::<String>::None).unwrap(),
        SqlVal::Null(SqlNullKind::Text)
    );
    assert_eq!(
        IntoSqlVal::<Option<i32>>::into_sql_val(Option::<i32>::None).unwrap(),
        SqlVal::Null(SqlNullKind::Int32)
    );
    assert_eq!(
        IntoSqlVal::<Option<i64>>::into_sql_val(Option::<i64>::None).unwrap(),
        SqlVal::Null(SqlNullKind::Int64)
    );
    assert_eq!(
        IntoSqlVal::<Option<f64>>::into_sql_val(Option::<f64>::None).unwrap(),
        SqlVal::Null(SqlNullKind::Float)
    );
    assert_eq!(
        IntoSqlVal::<Option<bool>>::into_sql_val(Option::<bool>::None).unwrap(),
        SqlVal::Null(SqlNullKind::Bool)
    );
    assert_eq!(
        IntoSqlVal::<Option<Vec<u8>>>::into_sql_val(Option::<Vec<u8>>::None).unwrap(),
        SqlVal::Null(SqlNullKind::Bytes)
    );
    assert_eq!(
        IntoSqlVal::<Option<DbState>>::into_sql_val(Option::<DbState>::None).unwrap(),
        SqlVal::Null(SqlNullKind::Text)
    );
    assert_eq!(
        IntoSqlVal::<Option<Json<Payload>>>::into_sql_val(Option::<Json<Payload>>::None).unwrap(),
        SqlVal::Null(SqlNullKind::Text)
    );

    assert_eq!(SqlVal::try_from_query_value(QueryValue::Text("x".into())).unwrap(), SqlVal::Text("x".into()));
    assert_eq!(SqlVal::try_from_query_value(QueryValue::Int(42)).unwrap(), SqlVal::Int(42));
    assert_eq!(SqlVal::try_from_query_value(QueryValue::Bool(true)).unwrap(), SqlVal::Bool(true));
    assert_eq!(SqlVal::try_from_query_value(QueryValue::Null).unwrap(), SqlVal::Null(SqlNullKind::Text));
    assert!(matches!(
        SqlVal::try_from_query_value(QueryValue::TextList(vec!["a".into()])),
        Err(QbError::Codec(_))
    ));
}

#[test]
fn sql_enum_and_column_rename_and_where_groups_and_raw_query_render() {
    assert_eq!(DbKind::from(DomainKind::Issue), DbKind::Issue);
    assert_eq!(DomainKind::from(DbKind::Note), DomainKind::Note);
    assert_eq!(DbKind::Issue.as_str(), "issue");
    assert_eq!(DbKind::from_str_db("note").unwrap(), DbKind::Note);
    assert!(matches!(DbKind::from_str_db("bogus"), Err(QbError::Codec(_))));

    assert_eq!(records::kind.name(), "type");
    assert!(records::COLUMNS.contains(&"type"));

    let q = table(records::TABLE)
        .distinct()
        .where_eq(records::kind, DbKind::Issue)
        .where_any(|sub| {
            sub.where_all(|inner| inner.where_eq(records::count_i32, 3i32).where_null(records::opt_state))
                .where_eq(records::opt_state, Some(DbState::Open))
        })
        .where_not(|sub| sub.where_eq(records::id, "excluded"));
    let (pg_sql, pg_params) = q.build_select(DbBackendKind::Postgres, &[records::id.name()]).unwrap();
    assert_eq!(
        pg_sql,
        "SELECT DISTINCT \"id\" FROM \"records\" \
         WHERE \"type\" = $1 AND ((\"count_i32\" = $2 AND \"opt_state\" IS NULL) OR \"opt_state\" = $3) \
         AND NOT (\"id\" = $4)"
    );
    assert_eq!(
        pg_params,
        vec![
            SqlVal::Text("issue".into()),
            SqlVal::Int32(3),
            SqlVal::Text("open".into()),
            SqlVal::Text("excluded".into()),
        ]
    );

    let mut rq = RawQuery::new(DbBackendKind::Postgres);
    rq.sql("SELECT * FROM \"records\" WHERE \"type\" = ")
        .bind(SqlVal::Text("issue".into()))
        .sql(" AND \"id\" IN (")
        .bind_in(&[SqlVal::Text("a".into()), SqlVal::Text("b".into())])
        .sql(")");
    assert_eq!(rq.as_sql(), "SELECT * FROM \"records\" WHERE \"type\" = $1 AND \"id\" IN ($2, $3)");
    assert_eq!(rq.params().len(), 3);
}

#[tokio::test]
async fn extended_qb_writes_upsert_raw_sql_savepoint_and_migrations_work_end_to_end() {
    let pool = SqlPool::Sqlite(connect_sqlite_pool(&SqlitePoolConfig::in_memory()).await.unwrap());

    // 1. Migrations: non-mutating check before table exists, then apply & re-run idempotently.
    let migrations = [SqlMigration::shared(
        "m20261203_000001_records",
        r#"
        CREATE TABLE IF NOT EXISTS records (
            id TEXT PRIMARY KEY,
            "type" TEXT NOT NULL,
            opt_state TEXT,
            count_i32 INTEGER NOT NULL,
            opt_i64 BIGINT,
            opt_bool BOOLEAN,
            opt_bytes BLOB,
            head BIGINT NOT NULL,
            next_val BIGINT NOT NULL
        );
        CREATE UNIQUE INDEX IF NOT EXISTS records_issue_head_uidx
            ON records ("type", head) WHERE "type" = 'issue';
        "#,
    )];

    assert!(has_pending_migrations(&pool, "seaql_test_migrations", &migrations).await.unwrap());
    // Verify has_pending_migrations did NOT create the history table.
    let history_exists: Option<String> = query_scalar(&pool, "SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'seaql_test_migrations'")
        .await
        .unwrap();
    assert_eq!(history_exists, None);

    let applied = run_migrations(&pool, "seaql_test_migrations", &migrations).await.unwrap();
    assert_eq!(applied, vec!["m20261203_000001_records"]);
    assert!(!has_pending_migrations(&pool, "seaql_test_migrations", &migrations).await.unwrap());
    assert!(pending_migrations(&pool, "seaql_test_migrations", &migrations).await.unwrap().is_empty());
    assert!(run_migrations(&pool, "seaql_test_migrations", &migrations).await.unwrap().is_empty());

    // 2. Insert with renamed column, sql_enum!, Int32, typed NULLs.
    let row = table(records::TABLE)
        .insert(|r| {
            r.set(records::id, "r1")
                .set(records::kind, DbKind::Issue)
                .set(records::opt_state, Option::<DbState>::None)
                .set(records::count_i32, 2i32)
                .set(records::opt_i64, Option::<i64>::None)
                .set(records::opt_bool, Some(true))
                .set(records::opt_bytes, Some(vec![1u8, 2, 3]))
                .set(records::head, 1)
                .set(records::next_val, 5)
        })
        .returning_one(&pool)
        .await
        .unwrap();
    assert_eq!(row.kind, DbKind::Issue);
    assert_eq!(row.opt_state, None);
    assert_eq!(row.count_i32, 2);
    assert_eq!(row.opt_bytes.as_deref(), Some(&[1u8, 2, 3][..]));

    // 3. set_col + UpdateBuilder::returning_one & returning_all.
    let updated = table(records::TABLE)
        .where_eq(records::id, "r1")
        .update(|u| u.set_col(records::head, records::next_val).set(records::opt_state, Some(DbState::Open)))
        .returning_one(&pool)
        .await
        .unwrap()
        .unwrap();
    assert_eq!(updated.head, 5);
    assert_eq!(updated.opt_state, Some(DbState::Open));

    let updated_all = table(records::TABLE)
        .where_eq(records::id, "r1")
        .update(|u| u.increment(records::next_val, 1))
        .returning_all(&pool)
        .await
        .unwrap();
    assert_eq!(updated_all.len(), 1);
    assert_eq!(updated_all[0].next_val, 6);

    // 4. Upsert with target_where + set_val(NULL) + set_raw(COALESCE(...)).
    let upserted = table(records::TABLE)
        .upsert(
            &[records::kind.name(), records::head.name()],
            |r| {
                r.set(records::id, "r1-dup")
                    .set(records::kind, DbKind::Issue)
                    .set(records::opt_state, Some(DbState::Closed))
                    .set(records::count_i32, 9i32)
                    .set(records::opt_i64, Some(99i64))
                    .set(records::opt_bool, Option::<bool>::None)
                    .set(records::opt_bytes, Option::<Vec<u8>>::None)
                    .set(records::head, 5)
                    .set(records::next_val, 10)
            },
            |u| {
                u.target_where("\"type\" = 'issue'")
                    .set_val(records::opt_state, Option::<DbState>::None)
                    .set_raw(records::opt_i64, "COALESCE(EXCLUDED.\"opt_i64\", \"records\".\"opt_i64\")")
            },
        )
        .returning_one(&pool)
        .await
        .unwrap();
    assert_eq!(upserted.id, "r1");
    assert_eq!(upserted.opt_state, None);
    assert_eq!(upserted.opt_i64, Some(99));

    // 5. Chunked insert_all_on_conflict (> 900 binds: 130 rows * 9 cols = 1170 binds).
    let ids: Vec<i64> = (0..130).collect();
    let affected = table(records::TABLE)
        .insert_all_on_conflict(
            &ids,
            &[records::id.name()],
            |r, i| {
                r.set(records::id, format!("n-{i}"))
                    .set(records::kind, DbKind::Note)
                    .set(records::opt_state, Some(DbState::Open))
                    .set(records::count_i32, *i as i32)
                    .set(records::opt_i64, Some(*i))
                    .set(records::opt_bool, Some(*i % 2 == 0))
                    .set(records::opt_bytes, Option::<Vec<u8>>::None)
                    .set(records::head, *i)
                    .set(records::next_val, *i + 1)
            },
            |u| u.update_col(records::next_val),
            &pool,
        )
        .await
        .unwrap();
    assert_eq!(affected, 130);

    // 6. distinct().pluck(), fetch_cursor_page, fetch_built_sql, RawQuery, SqlTx::begin_read & with_savepoint.
    let distinct_kinds = table(records::TABLE)
        .distinct()
        .order_asc(records::kind)
        .pluck(records::kind, &pool)
        .await
        .unwrap();
    assert_eq!(distinct_kinds, vec![DbKind::Issue, DbKind::Note]);

    let page = table(records::TABLE)
        .where_eq(records::kind, DbKind::Note)
        .order_asc(records::head)
        .fetch_cursor_page(5, |r| r.id.clone(), &pool)
        .await
        .unwrap();
    assert_eq!(page.items.len(), 5);
    assert!(page.has_more);
    assert_eq!(page.next_cursor.as_deref(), Some("n-4"));

    let built = SqlQueryBuilder::select(records::NAME, records::COLUMNS)
        .apply_spec(&QuerySpec::new().filter(records::kind.eq(DbKind::Issue)).limit(10))
        .unwrap()
        .build(DbBackendKind::Sqlite)
        .unwrap();
    let via_built: Vec<RecordRow> = fetch_built_sql(&pool, &built).await.unwrap();
    assert_eq!(via_built.len(), 1);
    assert_eq!(via_built[0].id, "r1");

    let mut rq = RawQuery::new(DbBackendKind::Sqlite);
    rq.sql("SELECT COUNT(*) FROM \"records\" WHERE \"type\" = ").bind(SqlVal::Text("note".into()));
    assert_eq!(rq.query_scalar::<i64>(&pool).await.unwrap(), Some(130));
    assert_eq!(
        query_scalar_params::<i64>(&pool, "SELECT COUNT(*) FROM \"records\" WHERE \"type\" = ?", &[SqlVal::Text("issue".into())])
            .await
            .unwrap(),
        Some(1)
    );
    assert_eq!(
        fetch_optional_sql::<RecordRow>(&pool, "SELECT * FROM \"records\" WHERE \"id\" = ?", &[SqlVal::Text("r1".into())])
            .await
            .unwrap()
            .unwrap()
            .id,
        "r1"
    );
    assert_eq!(
        fetch_all_sql::<RecordRow>(&pool, "SELECT * FROM \"records\" WHERE \"type\" = ?", &[SqlVal::Text("issue".into())])
            .await
            .unwrap()
            .len(),
        1
    );
    assert_eq!(
        query_all(&pool, "SELECT \"id\" FROM \"records\" WHERE \"id\" = ?", &[SqlVal::Text("r1".into())])
            .await
            .unwrap()
            .len(),
        1
    );
    assert!(
        query_optional(&pool, "SELECT \"id\" FROM \"records\" WHERE \"id\" = ?", &[SqlVal::Text("missing".into())])
            .await
            .unwrap()
            .is_none()
    );
    assert_eq!(
        exec_sql(
            &pool,
            "UPDATE \"records\" SET \"count_i32\" = ? WHERE \"id\" = ?",
            &[SqlVal::Int32(42), SqlVal::Text("r1".into())],
        )
        .await
        .unwrap(),
        1
    );

    let mut rtx = SqlTx::begin_read(&pool).await.unwrap();
    assert_eq!(table(records::TABLE).count(&mut rtx).await.unwrap(), 131);
    rtx.commit().await.unwrap();

    let mut wtx = SqlTx::begin_write(&pool).await.unwrap();
    let sp_val: i64 = wtx.with_savepoint("sp_check", async |tx| table(records::TABLE).count(tx).await).await.unwrap();
    assert_eq!(sp_val, 131);
    wtx.commit().await.unwrap();
}
