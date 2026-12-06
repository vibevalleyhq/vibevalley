use v_db::sql_table;
use v_db::{SqlPool, SqlTx, exec_raw_sql, query_scalar};

use super::{Result, StoreError};

pub(crate) const SCHEMA_VERSION: i64 = 1;

sql_table! {
    pub(crate) projects("projects") -> ProjectRow {
        pub(crate) id: i64,
        pub(crate) path: String,
        pub(crate) name: String,
        pub(crate) position: i64,
        pub(crate) last_opened_ms: i64,
    }
}

sql_table! {
    pub(crate) layouts("layouts") -> LayoutRow {
        pub(crate) project_id: i64,
        pub(crate) json: String,
    }
}

sql_table! {
    pub(crate) terminals("terminals") -> TerminalRow {
        pub(crate) project_id: i64,
        pub(crate) id: String,
        pub(crate) ord: i64,
        pub(crate) cwd: String,
        pub(crate) title: Option<String>,
        pub(crate) scrollback: String,
    }
}

sql_table! {
    pub(crate) settings("settings") -> SettingRow {
        pub(crate) key: String,
        pub(crate) value: String,
    }
}

const V1_DDL: &str = r#"
CREATE TABLE IF NOT EXISTS "projects" (
    "id" INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
    "path" TEXT NOT NULL UNIQUE,
    "name" TEXT NOT NULL,
    "position" INTEGER NOT NULL,
    "last_opened_ms" INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS "layouts" (
    "project_id" INTEGER PRIMARY KEY NOT NULL REFERENCES "projects"("id") ON DELETE CASCADE,
    "json" TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS "terminals" (
    "project_id" INTEGER NOT NULL REFERENCES "projects"("id") ON DELETE CASCADE,
    "id" TEXT NOT NULL,
    "ord" INTEGER NOT NULL,
    "cwd" TEXT NOT NULL,
    "title" TEXT,
    "scrollback" TEXT NOT NULL,
    PRIMARY KEY ("project_id", "id")
);
CREATE INDEX IF NOT EXISTS "terminals_project_ord" ON "terminals" ("project_id", "ord");
CREATE TABLE IF NOT EXISTS "settings" (
    "key" TEXT PRIMARY KEY NOT NULL,
    "value" TEXT NOT NULL
);
PRAGMA user_version = 1;
"#;

pub(crate) async fn migrate(pool: &SqlPool) -> Result<()> {
    let mut tx = SqlTx::begin_write(pool).await?;
    let current = query_scalar::<i64>(&mut tx, "PRAGMA user_version")
        .await?
        .ok_or_else(|| StoreError::Db("missing PRAGMA user_version result".into()))?;
    if !(0..=SCHEMA_VERSION).contains(&current) {
        return Err(StoreError::Db(format!(
            "unsupported database schema version {current}, this build supports 0 through {SCHEMA_VERSION}"
        )));
    }
    if current < SCHEMA_VERSION {
        exec_raw_sql(&mut tx, V1_DDL).await?;
    }
    tx.commit().await?;
    Ok(())
}
