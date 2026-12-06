//! Upgrades pre-spine alpha databases (`m20261203_000001_baseline` + `m20261206_000001_split_issue_refining`)
//! to the platform spine schema:
//! - Adds canonical `session.(owner_type, owner_id)` with `session_owner` index and backfills existing sessions.
//! - Adds `connector_outbox.(meta, available_at)` and updates `connector_outbox_waiting`.
//! - Unifies `channel_delivery` and `session_mailbox` into `session_inbox`, migrating all existing rows
//!   without data loss before dropping the retired tables.
//! - Aligns partial and redundant indexes with the baseline schema.

use v_db::SqlMigration;

pub const VERSION: &str = "m20261206_000002_platform_spine_and_session_inbox";

const SQLITE_UP: &str = r#"
ALTER TABLE session ADD COLUMN owner_type TEXT CHECK (owner_type IS NULL OR owner_type IN ('issue', 'channel', 'workspace', 'orchestrator'));
ALTER TABLE session ADD COLUMN owner_id TEXT;
DROP INDEX IF EXISTS session_departed;
CREATE INDEX IF NOT EXISTS session_owner ON session (owner_type, owner_id, departed, hired_at DESC);

UPDATE session
SET owner_type = 'orchestrator',
    owner_id = COALESCE(profile, id)
WHERE owner_type IS NULL
  AND role = 'orchestrator';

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

UPDATE session
SET owner_type = 'issue',
    owner_id = (
        SELECT id FROM issue
        WHERE refining IS NOT NULL
          AND json_valid(refining)
          AND json_extract(refining, '$.session') = session.id
        LIMIT 1
    )
WHERE owner_type IS NULL
  AND EXISTS (
      SELECT 1 FROM issue
      WHERE refining IS NOT NULL
        AND json_valid(refining)
        AND json_extract(refining, '$.session') = session.id
  );

UPDATE session
SET owner_type = 'workspace',
    owner_id = COALESCE(cwd, id)
WHERE owner_type IS NULL
  AND controller = 'user';

ALTER TABLE connector_outbox ADD COLUMN meta TEXT;
ALTER TABLE connector_outbox ADD COLUMN available_at INTEGER NOT NULL DEFAULT 0;
DROP INDEX IF EXISTS connector_outbox_waiting;
CREATE INDEX IF NOT EXISTS connector_outbox_waiting ON connector_outbox (connector, state, available_at, seq);

CREATE TABLE IF NOT EXISTS session_inbox (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    recipient_kind TEXT NOT NULL CHECK (recipient_kind IN ('user', 'agent', 'session')),
    recipient_id TEXT NOT NULL,
    idempotency_key TEXT NOT NULL UNIQUE,
    source TEXT NOT NULL CHECK (source IN ('channel', 'workspace_user', 'channel_direct', 'channel_orchestrator', 'issue_comment', 'passive_context')),
    channel_id TEXT,
    source_message_id TEXT,
    reason TEXT CHECK (reason IS NULL OR reason IN ('mention', 'everyone', 'own_thread', 'member', 'channel', 'direct', 'addressed')),
    wakes BOOLEAN NOT NULL DEFAULT TRUE,
    held_by TEXT CHECK (held_by IS NULL OR held_by IN ('hop_limit', 'cooldown')),
    payload TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'claimed', 'done', 'failed', 'withdrawn')),
    result TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    locked_until INTEGER,
    FOREIGN KEY (channel_id) REFERENCES channel (id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS session_inbox_pending ON session_inbox (recipient_kind, recipient_id, status, id);
CREATE INDEX IF NOT EXISTS session_inbox_source_message ON session_inbox (source_message_id, status) WHERE source_message_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS session_inbox_channel_pending ON session_inbox (recipient_kind, id) WHERE source = 'channel' AND status = 'pending';
CREATE UNIQUE INDEX IF NOT EXISTS session_inbox_channel_msg_recipient_uidx ON session_inbox (source_message_id, recipient_kind, recipient_id) WHERE source = 'channel' AND source_message_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS session_inbox_settled_prune ON session_inbox (updated_at, id) WHERE status NOT IN ('pending', 'claimed');

INSERT OR IGNORE INTO session_inbox (
    recipient_kind,
    recipient_id,
    idempotency_key,
    source,
    channel_id,
    source_message_id,
    reason,
    wakes,
    held_by,
    payload,
    status,
    result,
    created_at,
    updated_at,
    locked_until
)
SELECT
    recipient_kind,
    recipient_id,
    'ch:' || message_id || ':' || recipient_kind || ':' || recipient_id,
    'channel',
    channel_id,
    message_id,
    reason,
    wakes,
    held_by,
    '',
    CASE status
        WHEN 'delivered' THEN 'done'
        WHEN 'pending' THEN 'pending'
        WHEN 'withdrawn' THEN 'withdrawn'
        WHEN 'failed' THEN 'failed'
        ELSE 'failed'
    END,
    NULL,
    created_at,
    COALESCE(settled_at, created_at),
    NULL
FROM channel_delivery
WHERE EXISTS (SELECT 1 FROM channel c WHERE c.id = channel_delivery.channel_id);

INSERT OR IGNORE INTO session_inbox (
    recipient_kind,
    recipient_id,
    idempotency_key,
    source,
    channel_id,
    source_message_id,
    reason,
    wakes,
    held_by,
    payload,
    status,
    result,
    created_at,
    updated_at,
    locked_until
)
SELECT
    'session',
    session_id,
    idempotency_key,
    source,
    NULL,
    source_message_id,
    NULL,
    TRUE,
    NULL,
    payload,
    status,
    result,
    created_at,
    updated_at,
    locked_until
FROM session_mailbox;

DROP TABLE IF EXISTS channel_delivery;
DROP TABLE IF EXISTS session_mailbox;

DROP INDEX IF EXISTS outbox_item_topic_status;
DROP INDEX IF EXISTS outbox_item_done_prune;
CREATE INDEX IF NOT EXISTS outbox_item_done_prune ON outbox_item (status, created_at, id) WHERE status = 'done';
DROP INDEX IF EXISTS session_run_session;
DROP INDEX IF EXISTS channel_message_by_channel;
"#;

const POSTGRES_UP: &str = r#"
ALTER TABLE session ADD COLUMN IF NOT EXISTS owner_type TEXT CHECK (owner_type IS NULL OR owner_type IN ('issue', 'channel', 'workspace', 'orchestrator'));
ALTER TABLE session ADD COLUMN IF NOT EXISTS owner_id TEXT;
DROP INDEX IF EXISTS session_departed;
CREATE INDEX IF NOT EXISTS session_owner ON session (owner_type, owner_id, departed, hired_at DESC);

UPDATE session
SET owner_type = 'orchestrator',
    owner_id = COALESCE(profile, id)
WHERE owner_type IS NULL
  AND role = 'orchestrator';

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

UPDATE session
SET owner_type = 'issue',
    owner_id = (
        SELECT id FROM issue
        WHERE refining IS NOT NULL
          AND (refining::jsonb ->> 'session') = session.id
        LIMIT 1
    )
WHERE owner_type IS NULL
  AND EXISTS (
      SELECT 1 FROM issue
      WHERE refining IS NOT NULL
        AND (refining::jsonb ->> 'session') = session.id
  );

UPDATE session
SET owner_type = 'workspace',
    owner_id = COALESCE(cwd, id)
WHERE owner_type IS NULL
  AND controller = 'user';

ALTER TABLE connector_outbox ADD COLUMN IF NOT EXISTS meta TEXT;
ALTER TABLE connector_outbox ADD COLUMN IF NOT EXISTS available_at BIGINT NOT NULL DEFAULT 0;
DROP INDEX IF EXISTS connector_outbox_waiting;
CREATE INDEX IF NOT EXISTS connector_outbox_waiting ON connector_outbox (connector, state, available_at, seq);

CREATE TABLE IF NOT EXISTS session_inbox (
    id BIGSERIAL PRIMARY KEY,
    recipient_kind TEXT NOT NULL CHECK (recipient_kind IN ('user', 'agent', 'session')),
    recipient_id TEXT NOT NULL,
    idempotency_key TEXT NOT NULL UNIQUE,
    source TEXT NOT NULL CHECK (source IN ('channel', 'workspace_user', 'channel_direct', 'channel_orchestrator', 'issue_comment', 'passive_context')),
    channel_id TEXT,
    source_message_id TEXT,
    reason TEXT CHECK (reason IS NULL OR reason IN ('mention', 'everyone', 'own_thread', 'member', 'channel', 'direct', 'addressed')),
    wakes BOOLEAN NOT NULL DEFAULT TRUE,
    held_by TEXT CHECK (held_by IS NULL OR held_by IN ('hop_limit', 'cooldown')),
    payload TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'claimed', 'done', 'failed', 'withdrawn')),
    result TEXT,
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    locked_until BIGINT,
    FOREIGN KEY (channel_id) REFERENCES channel (id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS session_inbox_pending ON session_inbox (recipient_kind, recipient_id, status, id);
CREATE INDEX IF NOT EXISTS session_inbox_source_message ON session_inbox (source_message_id, status) WHERE source_message_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS session_inbox_channel_pending ON session_inbox (recipient_kind, id) WHERE source = 'channel' AND status = 'pending';
CREATE UNIQUE INDEX IF NOT EXISTS session_inbox_channel_msg_recipient_uidx ON session_inbox (source_message_id, recipient_kind, recipient_id) WHERE source = 'channel' AND source_message_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS session_inbox_settled_prune ON session_inbox (updated_at, id) WHERE status NOT IN ('pending', 'claimed');

DO $$
BEGIN
    IF to_regclass('channel_delivery') IS NOT NULL THEN
        INSERT INTO session_inbox (
            recipient_kind,
            recipient_id,
            idempotency_key,
            source,
            channel_id,
            source_message_id,
            reason,
            wakes,
            held_by,
            payload,
            status,
            result,
            created_at,
            updated_at,
            locked_until
        )
        SELECT
            recipient_kind,
            recipient_id,
            'ch:' || message_id || ':' || recipient_kind || ':' || recipient_id,
            'channel',
            channel_id,
            message_id,
            reason,
            wakes,
            held_by,
            '',
            CASE status
                WHEN 'delivered' THEN 'done'
                WHEN 'pending' THEN 'pending'
                WHEN 'withdrawn' THEN 'withdrawn'
                WHEN 'failed' THEN 'failed'
                ELSE 'failed'
            END,
            NULL,
            created_at,
            COALESCE(settled_at, created_at),
            NULL
        FROM channel_delivery
        WHERE EXISTS (SELECT 1 FROM channel c WHERE c.id = channel_delivery.channel_id)
        ON CONFLICT (idempotency_key) DO NOTHING;
        DROP TABLE channel_delivery;
    END IF;

    IF to_regclass('session_mailbox') IS NOT NULL THEN
        INSERT INTO session_inbox (
            recipient_kind,
            recipient_id,
            idempotency_key,
            source,
            channel_id,
            source_message_id,
            reason,
            wakes,
            held_by,
            payload,
            status,
            result,
            created_at,
            updated_at,
            locked_until
        )
        SELECT
            'session',
            session_id,
            idempotency_key,
            source,
            NULL,
            source_message_id,
            NULL,
            TRUE,
            NULL,
            payload,
            status,
            result,
            created_at,
            updated_at,
            locked_until
        FROM session_mailbox
        ON CONFLICT (idempotency_key) DO NOTHING;
        DROP TABLE session_mailbox;
    END IF;
END $$;

DROP INDEX IF EXISTS outbox_item_topic_status;
DROP INDEX IF EXISTS outbox_item_done_prune;
CREATE INDEX IF NOT EXISTS outbox_item_done_prune ON outbox_item (status, created_at, id) WHERE status = 'done';
DROP INDEX IF EXISTS session_run_session;
DROP INDEX IF EXISTS channel_message_by_channel;
"#;

pub const MIGRATION: SqlMigration = SqlMigration {
    version: VERSION,
    sqlite_sql: SQLITE_UP,
    postgres_sql: POSTGRES_UP,
};
