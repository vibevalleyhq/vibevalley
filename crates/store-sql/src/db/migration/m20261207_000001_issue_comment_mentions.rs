//! Adds structured `mentions` JSON column (`Vec<ActorRef>`) to `issue_comment` (#358).

use v_db::SqlMigration;

pub const VERSION: &str = "m20261207_000001_issue_comment_mentions";

const SQLITE_UP: &str = r#"
ALTER TABLE issue_comment ADD COLUMN mentions TEXT NOT NULL DEFAULT '[]';
"#;

const POSTGRES_UP: &str = r#"
ALTER TABLE issue_comment ADD COLUMN IF NOT EXISTS mentions TEXT NOT NULL DEFAULT '[]';
"#;

pub const MIGRATION: SqlMigration = SqlMigration {
    version: VERSION,
    sqlite_sql: SQLITE_UP,
    postgres_sql: POSTGRES_UP,
};
