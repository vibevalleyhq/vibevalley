use serde::{Deserialize, Serialize};

use crate::db::engine::{DbBackendKind, SqlPool, SqlitePoolConfig, connect_sqlite_pool};
use crate::db::qb::{Json, QbError, SqlTx, SqlVal, exec_raw_sql, query_scalar, table};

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
            |u| u.update_cols(&[items::note.name(), items::meta.name(), items::enabled.name()]).increment(items::revision, 1),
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
                    .set(items::meta, Json(Payload { tag: "b".into(), count: *i as u32 }))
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
