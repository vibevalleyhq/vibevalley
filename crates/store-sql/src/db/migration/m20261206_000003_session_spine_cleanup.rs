//! Completes the Session ownership & mode spine (`#437`):
//! - Backfills any remaining `entity_link(kind='helper_session')` rows into `session.(owner_type, owner_id)`
//!   and removes retired `helper_session` edges from `entity_link`.
//! - Replaces legacy `session.helper_mode` (`drafting`/`review`/`collaborator`) with canonical typed `session.mode`
//!   (`interactive`/`execute`/`draft`/`review`/`collaborate`/`daemon`).
//! - Drops dead `session.base` column.

use v_db::SqlMigration;

pub const VERSION: &str = "m20261206_000003_session_spine_cleanup";

const SQLITE_UP: &str = r#"
UPDATE session
SET owner_type = 'issue',
    owner_id = (
        SELECT source_id FROM entity_link
        WHERE kind = 'helper_session'
          AND source_kind = 'issue'
          AND target_kind = 'session'
          AND target_id = session.id
        LIMIT 1
    )
WHERE owner_type IS NULL
  AND EXISTS (
      SELECT 1 FROM entity_link
      WHERE kind = 'helper_session'
        AND source_kind = 'issue'
        AND target_kind = 'session'
        AND target_id = session.id
  );

DELETE FROM entity_link WHERE kind = 'helper_session';

ALTER TABLE session ADD COLUMN mode TEXT CHECK (mode IS NULL OR mode IN ('interactive', 'execute', 'draft', 'review', 'collaborate', 'daemon'));

UPDATE session
SET mode = CASE helper_mode
    WHEN 'drafting' THEN 'draft'
    WHEN 'review' THEN 'review'
    WHEN 'collaborator' THEN 'collaborate'
    ELSE CASE controller
        WHEN 'daemon' THEN 'daemon'
        WHEN 'issueBoard' THEN 'execute'
        WHEN 'user' THEN 'interactive'
        WHEN 'channel' THEN 'interactive'
        ELSE NULL
    END
END
WHERE mode IS NULL;

ALTER TABLE session DROP COLUMN helper_mode;
ALTER TABLE session DROP COLUMN base;
"#;

const POSTGRES_UP: &str = r#"
UPDATE session s
SET owner_type = 'issue',
    owner_id = sub.source_id
FROM (
    SELECT DISTINCT ON (target_id) target_id, source_id
    FROM entity_link
    WHERE kind = 'helper_session'
      AND source_kind = 'issue'
      AND target_kind = 'session'
    ORDER BY target_id, created_at ASC
) sub
WHERE s.id = sub.target_id
  AND s.owner_type IS NULL;

DELETE FROM entity_link WHERE kind = 'helper_session';

ALTER TABLE session ADD COLUMN IF NOT EXISTS mode TEXT CHECK (mode IS NULL OR mode IN ('interactive', 'execute', 'draft', 'review', 'collaborate', 'daemon'));

UPDATE session
SET mode = CASE helper_mode
    WHEN 'drafting' THEN 'draft'
    WHEN 'review' THEN 'review'
    WHEN 'collaborator' THEN 'collaborate'
    ELSE CASE controller
        WHEN 'daemon' THEN 'daemon'
        WHEN 'issueBoard' THEN 'execute'
        WHEN 'user' THEN 'interactive'
        WHEN 'channel' THEN 'interactive'
        ELSE NULL
    END
END
WHERE mode IS NULL;

ALTER TABLE session DROP COLUMN IF EXISTS helper_mode;
ALTER TABLE session DROP COLUMN IF EXISTS base;
"#;

pub const MIGRATION: SqlMigration = SqlMigration {
    version: VERSION,
    sqlite_sql: SQLITE_UP,
    postgres_sql: POSTGRES_UP,
};
