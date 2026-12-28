-- Wave 2: Bot registry table, symmetric dual mailboxes (inbox + outbox),
-- channel metadata & reply_policy, durable session pending actions,
-- canonical 'bot' CHECK constraints, and retirement of 6 legacy tables.

-- 1. Create bot, inbox, and outbox tables.
CREATE TABLE bot (
    id          TEXT    NOT NULL PRIMARY KEY,
    name        TEXT    NOT NULL,
    avatar      TEXT    NOT NULL DEFAULT '',
    runtime     TEXT    NOT NULL,
    model       TEXT    NOT NULL DEFAULT '',
    effort      TEXT    NOT NULL DEFAULT '',
    prompt      TEXT    NOT NULL DEFAULT '',
    skills_json TEXT    NOT NULL DEFAULT '[]',
    enabled     BOOLEAN NOT NULL DEFAULT TRUE,
    updated_at  INTEGER NOT NULL
);

CREATE TABLE inbox (
    id               TEXT    NOT NULL PRIMARY KEY,
    idempotency_key  TEXT    NOT NULL UNIQUE,
    recipient_kind   TEXT    NOT NULL CHECK (recipient_kind IN ('user', 'bot')),
    recipient_id     TEXT    NOT NULL,
    kind             TEXT    NOT NULL CHECK (kind IN (
                         'message', 'mention', 'handoff', 'cron', 'issue',
                         'approval', 'question', 'review', 'suggestion', 'alert'
                     )),
    subject_kind     TEXT    NOT NULL CHECK (subject_kind IN ('channel', 'issue', 'session', 'note')),
    subject_id       TEXT    NOT NULL,
    trigger_id       TEXT,
    sender_kind      TEXT    NOT NULL CHECK (sender_kind IN ('user', 'bot', 'system')),
    sender_id        TEXT    NOT NULL,
    sender_name      TEXT    NOT NULL DEFAULT '',
    title            TEXT    NOT NULL DEFAULT '',
    body             TEXT    NOT NULL DEFAULT '',
    payload_json     TEXT    NOT NULL DEFAULT '{}',
    status           TEXT    NOT NULL DEFAULT 'pending' CHECK (status IN (
                         'pending', 'working', 'done', 'cancelled', 'failed'
                     )),
    attempts         INTEGER NOT NULL DEFAULT 0,
    available_at     INTEGER NOT NULL,
    locked_until     INTEGER,
    result           TEXT,
    created_at       INTEGER NOT NULL,
    settled_at       INTEGER
);
CREATE UNIQUE INDEX inbox_one_working_bot_lane
    ON inbox (recipient_id, subject_kind, subject_id)
    WHERE recipient_kind = 'bot' AND status = 'working';
CREATE INDEX inbox_active_by_recipient
    ON inbox (recipient_kind, recipient_id, status, available_at, created_at);
CREATE INDEX inbox_by_trigger
    ON inbox (trigger_id, status)
    WHERE trigger_id IS NOT NULL;
CREATE INDEX inbox_by_subject
    ON inbox (subject_kind, subject_id, status);
CREATE INDEX inbox_settled_prune
    ON inbox (settled_at)
    WHERE status IN ('done', 'cancelled', 'failed') AND settled_at IS NOT NULL;

CREATE TABLE outbox (
    id               TEXT    NOT NULL PRIMARY KEY,
    topic            TEXT    NOT NULL,
    idempotency_key  TEXT    NOT NULL UNIQUE,
    payload_json     TEXT    NOT NULL,
    ext_id           TEXT,
    status           TEXT    NOT NULL DEFAULT 'pending' CHECK (status IN (
                         'pending', 'processing', 'done', 'failed'
                     )),
    attempts         INTEGER NOT NULL DEFAULT 0,
    available_at     INTEGER NOT NULL,
    locked_until     INTEGER,
    last_error       TEXT,
    created_at       INTEGER NOT NULL,
    settled_at       INTEGER
);
CREATE INDEX outbox_claim
    ON outbox (topic, status, available_at, created_at);
CREATE INDEX outbox_ext
    ON outbox (topic, ext_id)
    WHERE ext_id IS NOT NULL;
CREATE INDEX outbox_settled_prune
    ON outbox (settled_at)
    WHERE status IN ('done', 'failed') AND settled_at IS NOT NULL;

-- 2. Migrate legacy outbox_item and connector_outbox rows into outbox.
INSERT OR IGNORE INTO outbox (
    id, topic, idempotency_key, payload_json, ext_id,
    status, attempts, available_at, locked_until, last_error, created_at, settled_at
)
SELECT
    'ob_legacy_' || id,
    topic,
    'legacy:outbox_item:' || id,
    payload_json,
    NULL,
    status,
    attempts,
    available_at,
    locked_until,
    last_error,
    created_at,
    CASE WHEN status IN ('done', 'failed') THEN created_at ELSE NULL END
FROM outbox_item;

INSERT OR IGNORE INTO outbox (
    id, topic, idempotency_key, payload_json, ext_id,
    status, attempts, available_at, locked_until, last_error, created_at, settled_at
)
SELECT
    'ob_conn_' || seq,
    'connector.' || connector,
    'connector:' || connector || ':' || message_id || ':' || seq,
    json_object('connector', connector, 'messageId', message_id, 'seq', seq, 'body', body, 'meta', meta),
    ext_id,
    CASE state WHEN 'sent' THEN 'done' WHEN 'dropped' THEN 'failed' ELSE state END,
    0,
    available_at,
    locked_until,
    error,
    created_at,
    COALESCE(sent_at, CASE WHEN state IN ('sent', 'dropped') THEN created_at ELSE NULL END)
FROM connector_outbox;

-- 3. Absorb channel_policy, channel machine binding, permission mode, and issue_id onto channel.
ALTER TABLE channel ADD COLUMN visibility TEXT NOT NULL DEFAULT 'public' CHECK (visibility IN ('public', 'private'));
ALTER TABLE channel ADD COLUMN machine_id TEXT;
ALTER TABLE channel ADD COLUMN permission_mode TEXT CHECK (permission_mode IS NULL OR permission_mode IN ('ask', 'acceptEdits', 'bypass', 'plan'));
ALTER TABLE channel ADD COLUMN issue_id TEXT;
CREATE UNIQUE INDEX channel_one_issue_thread ON channel (issue_id) WHERE issue_id IS NOT NULL;

UPDATE channel
SET visibility = COALESCE((SELECT cp.visibility FROM channel_policy cp WHERE cp.channel_id = channel.id), 'public');

UPDATE channel
SET issue_id = (
    SELECT el.source_id FROM entity_link el
    WHERE el.source_kind = 'issue' AND el.kind = 'primary_thread' AND el.target_kind = 'channel' AND el.target_id = channel.id
    ORDER BY el.created_at ASC LIMIT 1
);

-- 4. Drop the 6 retired legacy tables.
DROP TABLE IF EXISTS pull;
DROP TABLE IF EXISTS session_run;
DROP TABLE IF EXISTS session_inbox;
DROP TABLE IF EXISTS channel_policy;
DROP TABLE IF EXISTS outbox_item;
DROP TABLE IF EXISTS connector_outbox;

-- 5. Rebuild channel_participant (no directory rows, 'agent' -> 'bot', agent_id -> bot_id, reply_policy).
CREATE TABLE channel_participant_new (
    channel_id     TEXT    NOT NULL CHECK (channel_id <> ''),
    participant_id TEXT    NOT NULL,
    kind           TEXT    NOT NULL CHECK (kind IN ('user', 'bot')),
    name           TEXT    NOT NULL,
    bot_id         TEXT,
    reply_policy   TEXT    NOT NULL DEFAULT 'mention' CHECK (reply_policy IN ('auto', 'mention', 'mute')),
    from_number    INTEGER,
    read_number    INTEGER NOT NULL DEFAULT 0,
    read_at        INTEGER,
    joined_at      INTEGER NOT NULL,
    left_at        INTEGER,
    PRIMARY KEY (channel_id, participant_id),
    CHECK (kind = 'bot' OR bot_id IS NULL)
);

INSERT INTO channel_participant_new (
    channel_id, participant_id, kind, name, bot_id, reply_policy,
    from_number, read_number, read_at, joined_at, left_at
)
SELECT
    channel_id,
    participant_id,
    CASE WHEN kind = 'agent' THEN 'bot' ELSE 'user' END,
    name,
    CASE
        WHEN kind = 'agent' THEN COALESCE(
            NULLIF(agent_id, ''),
            CASE
                WHEN participant_id LIKE 'agent:%' THEN SUBSTR(participant_id, 7)
                WHEN participant_id LIKE 'bot:%' THEN SUBSTR(participant_id, 5)
                ELSE participant_id
            END
        )
        ELSE NULL
    END,
    CASE
        WHEN kind = 'agent' AND left_at IS NULL AND (ch_type = 'direct' OR rn = 1) THEN 'auto'
        ELSE 'mention'
    END,
    from_number,
    read_number,
    read_at,
    joined_at,
    left_at
FROM (
    SELECT
        cp.channel_id, cp.participant_id, cp.kind, cp.name, cp.agent_id,
        cp.from_number, cp.read_number, cp.read_at, cp.joined_at, cp.left_at,
        COALESCE(c."type", 'channel') AS ch_type,
        ROW_NUMBER() OVER (
            PARTITION BY cp.channel_id, cp.kind, CASE WHEN cp.left_at IS NULL THEN 0 ELSE 1 END
            ORDER BY cp.joined_at ASC, cp.participant_id ASC
        ) AS rn
    FROM channel_participant cp
    LEFT JOIN channel c ON c.id = cp.channel_id
    WHERE cp.channel_id <> ''
      AND cp.kind IN ('user', 'agent')
      AND LOWER(cp.participant_id) NOT IN ('orchestrator', 'agent:orchestrator')
);

DROP TABLE channel_participant;
ALTER TABLE channel_participant_new RENAME TO channel_participant;
CREATE INDEX channel_participant_by_participant ON channel_participant (participant_id, channel_id);

-- 6. Rebuild channel_message (FK-safe for channel_mention, FTS5-safe for channel_message_fts).
CREATE TEMP TABLE _mig_channel_mention AS
SELECT message_id, target_id FROM channel_mention;
DROP TABLE channel_mention;

DROP TRIGGER IF EXISTS channel_message_fts_ai;
DROP TRIGGER IF EXISTS channel_message_fts_ad;
DROP TRIGGER IF EXISTS channel_message_fts_au;

CREATE TABLE channel_message_new (
    id TEXT NOT NULL PRIMARY KEY,
    channel_id TEXT NOT NULL,
    number INTEGER NOT NULL,
    sender_id TEXT NOT NULL,
    sender_kind TEXT NOT NULL CHECK (sender_kind IN ('user', 'bot', 'system')),
    sender_name TEXT NOT NULL,
    sender_agent TEXT,
    kind TEXT NOT NULL CHECK (kind IN ('chat', 'dispatch', 'report', 'notice')),
    body TEXT NOT NULL,
    meta TEXT,
    system_code TEXT,
    send_key TEXT,
    created_at INTEGER NOT NULL,
    revision INTEGER NOT NULL,
    reply_number INTEGER,
    edited_at INTEGER,
    deleted_at INTEGER,
    pinned_at INTEGER,
    reactions TEXT,
    has_file BOOLEAN NOT NULL DEFAULT FALSE,
    has_image BOOLEAN NOT NULL DEFAULT FALSE,
    has_link BOOLEAN NOT NULL DEFAULT FALSE,
    FOREIGN KEY (channel_id) REFERENCES channel (id)
);

INSERT INTO channel_message_new (
    rowid, id, channel_id, number, sender_id, sender_kind, sender_name, sender_agent,
    kind, body, meta, system_code, send_key, created_at, revision, reply_number,
    edited_at, deleted_at, pinned_at, reactions, has_file, has_image, has_link
)
SELECT
    rowid, id, channel_id, number, sender_id,
    CASE WHEN sender_kind = 'agent' THEN 'bot' ELSE sender_kind END,
    sender_name, sender_agent, kind, body, meta, system_code, send_key,
    created_at, revision, reply_number, edited_at, deleted_at, pinned_at,
    reactions, has_file, has_image, has_link
FROM channel_message;

DROP TABLE channel_message;
ALTER TABLE channel_message_new RENAME TO channel_message;

CREATE UNIQUE INDEX channel_message_channel_number_uidx ON channel_message (channel_id, number);
CREATE UNIQUE INDEX channel_message_channel_revision_uidx ON channel_message (channel_id, revision);
CREATE INDEX channel_message_by_sender ON channel_message (sender_id, id);
CREATE UNIQUE INDEX channel_message_send_key ON channel_message (sender_id, send_key) WHERE send_key IS NOT NULL;
CREATE INDEX channel_message_system_code ON channel_message (channel_id, system_code);
CREATE INDEX channel_message_kind_id ON channel_message (kind, id DESC);
CREATE INDEX channel_message_pinned ON channel_message (channel_id, pinned_at DESC) WHERE pinned_at IS NOT NULL;
CREATE INDEX channel_message_search_active ON channel_message (id DESC, created_at) WHERE deleted_at IS NULL AND kind <> 'notice';
CREATE INDEX channel_message_has_file ON channel_message (id DESC, created_at) WHERE has_file = TRUE AND deleted_at IS NULL;
CREATE INDEX channel_message_has_image ON channel_message (id DESC, created_at) WHERE has_image = TRUE AND deleted_at IS NULL;
CREATE INDEX channel_message_has_link ON channel_message (id DESC, created_at) WHERE has_link = TRUE AND deleted_at IS NULL;
CREATE INDEX channel_message_channel_sender_id ON channel_message (channel_id, sender_id, id DESC);
CREATE INDEX channel_message_channel_kind ON channel_message (channel_id, kind);

CREATE TRIGGER channel_message_fts_ai AFTER INSERT ON channel_message BEGIN
    INSERT INTO channel_message_fts(rowid, body) VALUES (new.rowid, new.body);
END;
CREATE TRIGGER channel_message_fts_ad AFTER DELETE ON channel_message BEGIN
    INSERT INTO channel_message_fts(channel_message_fts, rowid, body) VALUES ('delete', old.rowid, old.body);
END;
CREATE TRIGGER channel_message_fts_au AFTER UPDATE OF body ON channel_message BEGIN
    INSERT INTO channel_message_fts(channel_message_fts, rowid, body) VALUES ('delete', old.rowid, old.body);
    INSERT INTO channel_message_fts(rowid, body) VALUES (new.rowid, new.body);
END;
INSERT INTO channel_message_fts(channel_message_fts) VALUES ('rebuild');

CREATE TABLE channel_mention (
    message_id TEXT NOT NULL,
    target_id TEXT NOT NULL,
    PRIMARY KEY (message_id, target_id),
    FOREIGN KEY (message_id) REFERENCES channel_message (id) ON DELETE CASCADE
);
CREATE INDEX channel_mention_by_target ON channel_mention (target_id, message_id);
INSERT INTO channel_mention (message_id, target_id)
SELECT message_id, target_id FROM _mig_channel_mention;
DROP TABLE _mig_channel_mention;

-- 7. Rebuild memory (FTS5-safe for memory_fts).
DROP TRIGGER IF EXISTS memory_fts_ai;
DROP TRIGGER IF EXISTS memory_fts_ad;
DROP TRIGGER IF EXISTS memory_fts_au;

CREATE TABLE memory_new (
    id TEXT NOT NULL PRIMARY KEY,
    agent TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('note', 'issue', 'profile', 'episode')),
    scope TEXT NOT NULL DEFAULT 'agent' CHECK (scope IN ('agent', 'repo', 'farm')),
    title TEXT,
    body TEXT NOT NULL,
    repo TEXT,
    session TEXT,
    author TEXT NOT NULL CHECK (author IN ('user', 'bot', 'system')),
    importance INTEGER NOT NULL DEFAULT 0,
    replaced_by TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    recalled INTEGER NOT NULL DEFAULT 0,
    recalled_at INTEGER
);

INSERT INTO memory_new (
    rowid, id, agent, kind, scope, title, body, repo, session,
    author, importance, replaced_by, created_at, updated_at, recalled, recalled_at
)
SELECT
    rowid, id, agent, kind, scope, title, body, repo, session,
    CASE WHEN author = 'agent' THEN 'bot' ELSE author END,
    importance, replaced_by, created_at, updated_at, recalled, recalled_at
FROM memory;

DROP TABLE memory;
ALTER TABLE memory_new RENAME TO memory;

CREATE INDEX memory_agent ON memory (agent, created_at);
CREATE UNIQUE INDEX memory_issue_session ON memory (agent, session) WHERE kind = 'issue';
CREATE INDEX memory_scope_kind ON memory (scope, kind);
CREATE INDEX memory_agent_active ON memory (agent, created_at DESC, id DESC) WHERE replaced_by IS NULL;
CREATE INDEX memory_active_created ON memory (created_at DESC, id DESC) WHERE replaced_by IS NULL;
CREATE INDEX memory_farm_profiles ON memory (scope, kind, importance DESC, updated_at DESC, id DESC) WHERE replaced_by IS NULL;

CREATE TRIGGER memory_fts_ai AFTER INSERT ON memory BEGIN
    INSERT INTO memory_fts(rowid, title, body) VALUES (new.rowid, new.title, new.body);
END;
CREATE TRIGGER memory_fts_ad AFTER DELETE ON memory BEGIN
    INSERT INTO memory_fts(memory_fts, rowid, title, body) VALUES ('delete', old.rowid, old.title, old.body);
END;
CREATE TRIGGER memory_fts_au AFTER UPDATE OF title, body ON memory BEGIN
    INSERT INTO memory_fts(memory_fts, rowid, title, body) VALUES ('delete', old.rowid, old.title, old.body);
    INSERT INTO memory_fts(rowid, title, body) VALUES (new.rowid, new.title, new.body);
END;
INSERT INTO memory_fts(memory_fts) VALUES ('rebuild');

-- 8. Rebuild note_comment ('agent' -> 'bot').
CREATE TABLE note_comment_new (
    id TEXT NOT NULL PRIMARY KEY,
    note_id TEXT NOT NULL,
    parent_id TEXT,
    block_id TEXT NOT NULL,
    quote TEXT NOT NULL DEFAULT '',
    cursor_start TEXT,
    cursor_end TEXT,
    start_offset INTEGER NOT NULL DEFAULT 0,
    end_offset INTEGER NOT NULL DEFAULT 0,
    author_id TEXT NOT NULL,
    author_name TEXT NOT NULL,
    author_kind TEXT NOT NULL DEFAULT 'user' CHECK (author_kind IN ('user', 'bot')),
    body TEXT NOT NULL,
    mentions_json TEXT NOT NULL DEFAULT '[]',
    status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'resolved')),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    resolved_at INTEGER,
    resolved_by TEXT,
    FOREIGN KEY (note_id) REFERENCES note (id) ON DELETE CASCADE
);

INSERT INTO note_comment_new (
    id, note_id, parent_id, block_id, quote, cursor_start, cursor_end,
    start_offset, end_offset, author_id, author_name, author_kind, body,
    mentions_json, status, created_at, updated_at, resolved_at, resolved_by
)
SELECT
    id, note_id, parent_id, block_id, quote, cursor_start, cursor_end,
    start_offset, end_offset, author_id, author_name,
    CASE WHEN author_kind = 'agent' THEN 'bot' ELSE author_kind END,
    body, mentions_json, status, created_at, updated_at, resolved_at, resolved_by
FROM note_comment;

DROP TABLE note_comment;
ALTER TABLE note_comment_new RENAME TO note_comment;
CREATE INDEX note_comment_by_note ON note_comment (note_id, created_at, id);

-- 9. Rebuild cron ('agent' -> 'bot').
CREATE TABLE cron_new (
    id TEXT NOT NULL PRIMARY KEY,
    name TEXT NOT NULL,
    body TEXT NOT NULL,
    channel_id TEXT NOT NULL,
    agent TEXT,
    repo TEXT,
    issue_id TEXT,
    spec TEXT NOT NULL,
    tz TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at INTEGER NOT NULL,
    last_run INTEGER,
    set_by TEXT NOT NULL DEFAULT 'user' CHECK (set_by IN ('user', 'bot', 'system')),
    pending BOOLEAN NOT NULL DEFAULT FALSE,
    revision INTEGER NOT NULL DEFAULT 1,
    FOREIGN KEY (issue_id) REFERENCES issue (id) ON DELETE SET NULL
);

INSERT INTO cron_new (
    id, name, body, channel_id, agent, repo, issue_id, spec, tz,
    enabled, created_at, last_run, set_by, pending, revision
)
SELECT
    id, name, body, channel_id, agent, repo, issue_id, spec, tz,
    enabled, created_at, last_run,
    CASE WHEN set_by = 'agent' THEN 'bot' ELSE set_by END,
    pending, revision
FROM cron;

DROP TABLE cron;
ALTER TABLE cron_new RENAME TO cron;
CREATE INDEX cron_by_channel ON cron (channel_id);
CREATE INDEX cron_by_issue ON cron (issue_id);

-- 10. Rebuild session (owner_type in ('project','issue','channel'), role='worker', pending_action/request_id).
CREATE TABLE session_new (
    id TEXT NOT NULL PRIMARY KEY,
    controller TEXT NOT NULL CHECK (controller IN ('user', 'issueBoard', 'channel', 'daemon')),
    role TEXT CHECK (role IS NULL OR role IN ('worker')),
    name TEXT NOT NULL,
    profile TEXT,
    runtime TEXT NOT NULL,
    brief TEXT NOT NULL,
    cwd TEXT,
    policy TEXT NOT NULL,
    bindings TEXT NOT NULL,
    hired_at INTEGER NOT NULL,
    runs INTEGER NOT NULL,
    last_run TEXT,
    spent TEXT,
    tool_connections TEXT,
    machine TEXT,
    phase TEXT NOT NULL,
    departed BOOLEAN NOT NULL DEFAULT FALSE,
    title TEXT,
    model TEXT,
    effort TEXT,
    agent_session TEXT,
    run TEXT,
    mode TEXT CHECK (mode IS NULL OR mode IN ('interactive', 'execute', 'draft', 'review', 'collaborate', 'daemon')),
    owner_type TEXT CHECK (owner_type IS NULL OR owner_type IN ('project', 'issue', 'channel')),
    owner_id TEXT,
    user_questions BOOLEAN,
    permission_mode TEXT CHECK (permission_mode IS NULL OR permission_mode IN ('ask', 'acceptEdits', 'bypass', 'plan')),
    crew_state TEXT,
    archived_at INTEGER,
    pending_action TEXT CHECK (pending_action IS NULL OR pending_action IN ('approval', 'question')),
    pending_request_id TEXT
);

INSERT INTO session_new (
    id, controller, role, name, profile, runtime, brief, cwd,
    policy, bindings, hired_at, runs, last_run, spent,
    tool_connections, machine, phase, departed,
    title, model, effort, agent_session, run,
    mode, owner_type, owner_id, user_questions, permission_mode,
    crew_state, archived_at, pending_action, pending_request_id
)
SELECT
    id, controller,
    CASE WHEN role = 'orchestrator' THEN 'worker' ELSE role END,
    name, profile, runtime, brief, cwd,
    policy, bindings, hired_at, runs, last_run, spent,
    tool_connections, machine, phase, departed,
    title, model, effort, agent_session, run,
    mode,
    CASE WHEN owner_type IN ('workspace', 'orchestrator') THEN 'project' ELSE owner_type END,
    CASE
        WHEN owner_type = 'workspace' AND owner_id LIKE 'project:%' THEN SUBSTR(owner_id, 9)
        ELSE owner_id
    END,
    user_questions, permission_mode, crew_state, archived_at, NULL, NULL
FROM session;

UPDATE session_new
SET departed = TRUE
WHERE id IN (
    SELECT id FROM (
        SELECT id, ROW_NUMBER() OVER (
            PARTITION BY owner_id, profile
            ORDER BY hired_at DESC, id DESC
        ) AS rn
        FROM session_new
        WHERE owner_type = 'channel'
          AND profile IS NOT NULL
          AND departed = FALSE
          AND archived_at IS NULL
    )
    WHERE rn > 1
);

DROP TABLE session;
ALTER TABLE session_new RENAME TO session;

CREATE INDEX session_departed_hired_id ON session (departed, hired_at, id);
CREATE INDEX session_owner ON session (owner_type, owner_id, departed, hired_at DESC);
CREATE UNIQUE INDEX session_one_active_channel_bot
    ON session (owner_id, profile)
    WHERE owner_type = 'channel' AND profile IS NOT NULL AND departed = FALSE AND archived_at IS NULL;
