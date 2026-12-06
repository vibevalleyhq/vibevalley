//! Splits `issue.refining` out of the packed `issue.auto_review` JSON column so
//! `refining` (`IssueRefining`) and `auto_review` (`IssueAutoReviewState`) are
//! independent strongly-typed columns with zero read-merge-write transactions.

use v_db::SqlMigration;

pub const VERSION: &str = "m20261206_000001_split_issue_refining";

const SQLITE_UP: &str = r#"
ALTER TABLE issue ADD COLUMN refining TEXT;
UPDATE issue
SET refining = json_extract(auto_review, '$.refining'),
    auto_review = NULLIF(json_remove(auto_review, '$.refining'), '{}')
WHERE auto_review IS NOT NULL
  AND json_valid(auto_review)
  AND json_extract(auto_review, '$.refining') IS NOT NULL;
"#;

const POSTGRES_UP: &str = r#"
ALTER TABLE issue ADD COLUMN IF NOT EXISTS refining TEXT;
UPDATE issue
SET refining = (auto_review::jsonb -> 'refining')::text,
    auto_review = NULLIF((auto_review::jsonb - 'refining')::text, '{}')
WHERE auto_review IS NOT NULL
  AND auto_review::jsonb ? 'refining';
"#;

pub const MIGRATION: SqlMigration = SqlMigration {
    version: VERSION,
    sqlite_sql: SQLITE_UP,
    postgres_sql: POSTGRES_UP,
};
