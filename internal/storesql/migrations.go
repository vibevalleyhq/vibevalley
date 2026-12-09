package storesql

import (
	"context"
	"fmt"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/kit/db"
)

const (
	ServerMigrationsTable    = "seaql_server_migrations"
	DurableMigrationsTable   = "seaql_migrations"
	BaselineMigrationVersion = "m20261203_000001_baseline"

	migSplitIssueRefining       = "m20261206_000001_split_issue_refining"
	migPlatformSpineInbox       = "m20261206_000002_platform_spine_and_session_inbox"
	migSessionSpineCleanup      = "m20261206_000003_session_spine_cleanup"
	migIssueCommentMentions     = "m20261207_000001_issue_comment_mentions"
	migSecondaryIndexesDomainKV = "m20261208_000001_secondary_indexes_and_domain_kv"
	migCreateDurableTables      = "m20261124_000001_create_durable_tables"
)

func buildBaselineDDL(pkAuto, intType, blobType, extra string) string {
	r := strings.NewReplacer(
		"{{PK_AUTO}}", pkAuto,
		"{{INT}}", intType,
		"{{BLOB}}", blobType,
	)
	return r.Replace(baselineDDLTemplate) + extra
}

const baselineDDLTemplate = `
-- Kit mechanism tables
CREATE TABLE IF NOT EXISTS seq_counter (
    name TEXT NOT NULL PRIMARY KEY,
    last_number {{INT}} NOT NULL
);
CREATE TABLE IF NOT EXISTS outbox_item (
    id {{PK_AUTO}},
    topic TEXT NOT NULL,
    payload_json TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'processing', 'done', 'failed')),
    attempts {{INT}} NOT NULL DEFAULT 0,
    available_at {{INT}} NOT NULL,
    created_at {{INT}} NOT NULL,
    last_error TEXT,
    locked_until {{INT}}
);
CREATE INDEX IF NOT EXISTS outbox_item_claim ON outbox_item (status, available_at, id);
CREATE INDEX IF NOT EXISTS outbox_item_done_prune ON outbox_item (status, created_at, id) WHERE status = 'done';

-- Note & entity graph
CREATE TABLE IF NOT EXISTS note (
    id TEXT NOT NULL PRIMARY KEY,
    title TEXT NOT NULL,
    note_type TEXT NOT NULL CHECK (note_type IN ('doc', 'base', 'canvas', 'media')),
    parent_id TEXT,
    sort_order {{INT}} NOT NULL DEFAULT 0,
    in_tree BOOLEAN NOT NULL DEFAULT TRUE,
    preview_json TEXT,
    by_id TEXT NOT NULL,
    by_name TEXT NOT NULL,
    version {{INT}} NOT NULL,
    seq {{INT}} NOT NULL DEFAULT 0,
    human_touched_paths TEXT NOT NULL DEFAULT '[]',
    created_at {{INT}} NOT NULL,
    updated_at {{INT}} NOT NULL
);
CREATE INDEX IF NOT EXISTS note_by_parent ON note (parent_id, sort_order, updated_at);
CREATE INDEX IF NOT EXISTS note_by_tree_parent ON note (in_tree, parent_id, sort_order, updated_at);
CREATE INDEX IF NOT EXISTS note_by_type ON note (note_type, updated_at);

CREATE TABLE IF NOT EXISTS note_version (
    note_id TEXT NOT NULL,
    version {{INT}} NOT NULL,
    storage_id TEXT NOT NULL,
    size {{INT}} NOT NULL,
    note TEXT,
    by_id TEXT NOT NULL,
    by_name TEXT NOT NULL,
    created_at {{INT}} NOT NULL,
    PRIMARY KEY (note_id, version),
    FOREIGN KEY (note_id) REFERENCES note (id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS note_change (
    note_id TEXT NOT NULL,
    seq {{INT}} NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('files')),
    batch_id TEXT,
    actor TEXT NOT NULL,
    targets TEXT NOT NULL,
    payload TEXT NOT NULL,
    created_at {{INT}} NOT NULL,
    PRIMARY KEY (note_id, seq),
    FOREIGN KEY (note_id) REFERENCES note (id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS note_change_by_created ON note_change (created_at);

CREATE TABLE IF NOT EXISTS note_suggestion (
    id TEXT NOT NULL PRIMARY KEY,
    note_id TEXT NOT NULL,
    path TEXT NOT NULL,
    author TEXT NOT NULL,
    origin TEXT,
    at_rev {{INT}} NOT NULL,
    base_hash TEXT,
    change TEXT NOT NULL,
    cursor_start TEXT,
    cursor_end TEXT,
    start_offset {{INT}},
    end_offset {{INT}},
    status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'accepted', 'rejected')),
    created_at {{INT}} NOT NULL,
    resolved_at {{INT}},
    resolved_by TEXT,
    FOREIGN KEY (note_id) REFERENCES note (id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS note_suggestion_by_note ON note_suggestion (note_id, created_at);
CREATE INDEX IF NOT EXISTS note_suggestion_by_note_created_id ON note_suggestion (note_id, created_at, id);

CREATE TABLE IF NOT EXISTS note_collab (
    note_id TEXT NOT NULL PRIMARY KEY,
    snapshot {{BLOB}} NOT NULL,
    updated_at {{INT}} NOT NULL,
    FOREIGN KEY (note_id) REFERENCES note (id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS note_collab_updated ON note_collab (updated_at DESC, note_id);

CREATE TABLE IF NOT EXISTS entity_link (
    source_kind TEXT NOT NULL CHECK (source_kind IN ('channel', 'message', 'issue', 'project', 'note', 'session', 'pull')),
    source_id TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('link', 'embed', 'mentions', 'primary_thread', 'discusses', 'primary_project', 'in_project', 'related', 'duplicate')),
    target_kind TEXT NOT NULL CHECK (target_kind IN ('channel', 'message', 'issue', 'project', 'note', 'session', 'pull')),
    target_id TEXT NOT NULL,
    origin TEXT NOT NULL DEFAULT 'explicit' CHECK (origin IN ('parsed', 'explicit', 'agent')),
    reason TEXT,
    created_by TEXT NOT NULL DEFAULT 'user:self',
    created_at {{INT}} NOT NULL,
    PRIMARY KEY (source_kind, source_id, kind, target_kind, target_id)
);
CREATE INDEX IF NOT EXISTS idx_entity_link_target ON entity_link (target_kind, target_id, kind);
CREATE INDEX IF NOT EXISTS idx_entity_link_target_created ON entity_link (target_kind, target_id, created_at);
CREATE INDEX IF NOT EXISTS idx_entity_link_source_origin ON entity_link (source_kind, source_id, origin, created_at);
CREATE INDEX IF NOT EXISTS idx_entity_link_source_created ON entity_link (source_kind, source_id, created_at);
CREATE UNIQUE INDEX IF NOT EXISTS idx_entity_link_primary_slot ON entity_link (source_kind, source_id, kind) WHERE kind IN ('primary_thread', 'primary_project');

-- Work (issue, issue_comment, issue_activity, cron, pull)
CREATE TABLE IF NOT EXISTS issue (
    id TEXT NOT NULL PRIMARY KEY,
    number {{INT}} NOT NULL UNIQUE,
    title TEXT NOT NULL,
    repo TEXT,
    machine_id TEXT,
    priority TEXT NOT NULL CHECK (priority IN ('urgent', 'high', 'medium', 'low')),
    status TEXT NOT NULL DEFAULT 'backlog' CHECK (status IN ('backlog', 'todo', 'in_progress', 'in_review', 'done', 'canceled')),
    rank {{INT}},
    deliver TEXT NOT NULL CHECK (deliver IN ('change', 'branch', 'answer', 'pull_request')),
    parent TEXT,
    created_at {{INT}} NOT NULL,
    queued_at {{INT}},
    closed_at {{INT}},
    reviewed_at {{INT}},
    canceled TEXT CHECK (canceled IS NULL OR canceled IN ('dismissed', 'lost')),
    delivered TEXT CHECK (delivered IS NULL OR delivered IN ('merged', 'pull_request', 'submitted', 'kept', 'none')),
    mandate TEXT NOT NULL,
    constraints TEXT,
    conflict TEXT,
    last_run TEXT,
    answer TEXT,
    delivery_evidence TEXT,
    blocked_by TEXT NOT NULL,
    findings TEXT NOT NULL,
    questions TEXT NOT NULL,
    assignments TEXT NOT NULL,
    attachments TEXT NOT NULL DEFAULT '[]',
    tags_json TEXT NOT NULL DEFAULT '[]',
    start_at {{INT}},
    due_at {{INT}},
    owner TEXT,
    body_note_id TEXT NOT NULL,
    auto_review TEXT,
    acceptance_note_id TEXT,
    acceptance TEXT,
    revision {{INT}} NOT NULL DEFAULT 1,
    FOREIGN KEY (body_note_id) REFERENCES note (id) ON DELETE RESTRICT
);
CREATE INDEX IF NOT EXISTS issue_parent ON issue (parent);
CREATE INDEX IF NOT EXISTS issue_status_rank ON issue (status, rank, number);
CREATE INDEX IF NOT EXISTS issue_by_body_note ON issue (body_note_id);

CREATE TABLE IF NOT EXISTS issue_comment (
    id TEXT NOT NULL PRIMARY KEY,
    issue_id TEXT NOT NULL,
    author TEXT NOT NULL,
    body TEXT NOT NULL,
    mentions TEXT NOT NULL DEFAULT '[]',
    attachments TEXT NOT NULL DEFAULT '[]',
    send_key TEXT,
    created_at {{INT}} NOT NULL,
    updated_at {{INT}},
    FOREIGN KEY (issue_id) REFERENCES issue (id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_issue_comment_issue_created ON issue_comment (issue_id, created_at, id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_issue_comment_issue_send_key ON issue_comment (issue_id, send_key);

CREATE TABLE IF NOT EXISTS issue_activity (
    id TEXT NOT NULL PRIMARY KEY,
    issue_id TEXT NOT NULL,
    kind TEXT NOT NULL,
    actor TEXT NOT NULL,
    payload TEXT NOT NULL,
    created_at {{INT}} NOT NULL,
    FOREIGN KEY (issue_id) REFERENCES issue (id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_issue_activity_issue_created ON issue_activity (issue_id, created_at, id);

CREATE TABLE IF NOT EXISTS cron (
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
    created_at {{INT}} NOT NULL,
    last_run {{INT}},
    set_by TEXT NOT NULL DEFAULT 'user' CHECK (set_by IN ('user', 'agent', 'system')),
    pending BOOLEAN NOT NULL DEFAULT FALSE,
    revision {{INT}} NOT NULL DEFAULT 1,
    FOREIGN KEY (issue_id) REFERENCES issue (id) ON DELETE SET NULL
);
CREATE INDEX IF NOT EXISTS cron_by_channel ON cron (channel_id);
CREATE INDEX IF NOT EXISTS cron_by_issue ON cron (issue_id);

CREATE TABLE IF NOT EXISTS pull (
    id TEXT NOT NULL PRIMARY KEY,
    platform TEXT NOT NULL CHECK (platform IN ('github', 'gitlab')),
    repo TEXT NOT NULL,
    number {{INT}} NOT NULL,
    url TEXT NOT NULL,
    branch TEXT NOT NULL DEFAULT '',
    base TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL CHECK (state IN ('open', 'merged', 'closed')),
    issue_id TEXT,
    check_fingerprint TEXT NOT NULL DEFAULT '',
    check_revision {{INT}} NOT NULL DEFAULT 0,
    known_events TEXT NOT NULL DEFAULT '[]',
    created_at {{INT}} NOT NULL,
    updated_at {{INT}} NOT NULL,
    FOREIGN KEY (issue_id) REFERENCES issue (id) ON DELETE SET NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS pull_repo_number_uidx ON pull (repo, number);
CREATE INDEX IF NOT EXISTS pull_by_issue ON pull (issue_id);
CREATE INDEX IF NOT EXISTS pull_by_state ON pull (state) WHERE state = 'open';

-- Session & execution
CREATE TABLE IF NOT EXISTS session (
    id TEXT NOT NULL PRIMARY KEY,
    controller TEXT NOT NULL CHECK (controller IN ('user', 'issueBoard', 'channel', 'daemon')),
    role TEXT CHECK (role IS NULL OR role IN ('orchestrator', 'worker')),
    name TEXT NOT NULL,
    profile TEXT,
    runtime TEXT NOT NULL,
    brief TEXT NOT NULL,
    cwd TEXT,
    policy TEXT NOT NULL,
    bindings TEXT NOT NULL,
    hired_at {{INT}} NOT NULL,
    runs {{INT}} NOT NULL,
    last_run TEXT,
    spent TEXT,
    tool_connections TEXT,
    machine TEXT,
    phase TEXT NOT NULL,
    departed BOOLEAN NOT NULL DEFAULT FALSE,
    title TEXT,
    model TEXT,
    effort TEXT,
    permission_mode TEXT CHECK (permission_mode IS NULL OR permission_mode IN ('ask', 'acceptEdits', 'bypass', 'readOnly', 'plan')),
    agent_session TEXT,
    run TEXT,
    mode TEXT CHECK (mode IS NULL OR mode IN ('interactive', 'execute', 'draft', 'review', 'collaborate', 'daemon')),
    owner_type TEXT CHECK (owner_type IS NULL OR owner_type IN ('issue', 'channel', 'workspace', 'orchestrator')),
    owner_id TEXT
);
CREATE INDEX IF NOT EXISTS session_departed_hired_id ON session (departed, hired_at, id);
CREATE INDEX IF NOT EXISTS session_owner ON session (owner_type, owner_id, departed, hired_at DESC);

CREATE TABLE IF NOT EXISTS session_run (
    id TEXT NOT NULL PRIMARY KEY,
    session TEXT NOT NULL,
    triggered_by TEXT NOT NULL,
    heard TEXT NOT NULL,
    started_at {{INT}} NOT NULL,
    ended_at {{INT}},
    outcome TEXT CHECK (outcome IS NULL OR outcome IN ('completed', 'failed', 'interrupted')),
    summary TEXT NOT NULL,
    spent TEXT,
    subagent_summary TEXT,
    needs_reconciliation BOOLEAN NOT NULL DEFAULT FALSE,
    fix TEXT,
    pgid {{INT}}
);
CREATE INDEX IF NOT EXISTS session_run_session_started_id ON session_run (session, started_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS session_event (
    session_id TEXT NOT NULL,
    seq {{INT}} NOT NULL,
    run_id TEXT,
    event_type TEXT,
    payload TEXT NOT NULL,
    PRIMARY KEY (session_id, seq)
);
CREATE INDEX IF NOT EXISTS session_event_run ON session_event (session_id, run_id, seq);
CREATE INDEX IF NOT EXISTS session_event_telemetry ON session_event (session_id, seq) WHERE event_type IN ('llm/usage', 'llm/retry', 'run/error');

-- Channels
CREATE TABLE IF NOT EXISTS channel_participant (
    channel_id TEXT NOT NULL,
    participant_id TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('user', 'agent', 'system')),
    name TEXT NOT NULL,
    agent_id TEXT,
    is_home BOOLEAN NOT NULL DEFAULT FALSE,
    from_number {{INT}},
    read_number {{INT}} NOT NULL DEFAULT 0,
    read_at {{INT}},
    joined_at {{INT}} NOT NULL,
    left_at {{INT}},
    PRIMARY KEY (channel_id, participant_id),
    CHECK (kind = 'agent' OR agent_id IS NULL)
);
CREATE INDEX IF NOT EXISTS channel_participant_by_participant ON channel_participant (participant_id, channel_id);

CREATE TABLE IF NOT EXISTS channel (
    id TEXT NOT NULL PRIMARY KEY,
    "type" TEXT NOT NULL CHECK ("type" IN ('channel', 'direct', 'thread')),
    is_default BOOLEAN NOT NULL DEFAULT FALSE,
    root_id TEXT UNIQUE,
    root_number {{INT}},
    last_number {{INT}},
    reply_count {{INT}} NOT NULL DEFAULT 0,
    created_at {{INT}} NOT NULL,
    name TEXT,
    description TEXT,
    repo TEXT,
    parent_id TEXT,
    revision {{INT}} NOT NULL DEFAULT 0,
    category TEXT,
    position {{INT}},
    archived_at {{INT}},
    notify TEXT NOT NULL DEFAULT 'all' CHECK (notify IN ('all', 'mentions', 'none')),
    FOREIGN KEY (parent_id) REFERENCES channel (id)
);
CREATE UNIQUE INDEX IF NOT EXISTS channel_by_name ON channel (name) WHERE name IS NOT NULL AND "type" <> 'thread';
CREATE UNIQUE INDEX IF NOT EXISTS channel_one_default ON channel (is_default) WHERE is_default = TRUE;
CREATE INDEX IF NOT EXISTS channel_by_parent ON channel (parent_id) WHERE parent_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS channel_message (
    id TEXT NOT NULL PRIMARY KEY,
    channel_id TEXT NOT NULL,
    number {{INT}} NOT NULL,
    sender_id TEXT NOT NULL,
    sender_kind TEXT NOT NULL CHECK (sender_kind IN ('user', 'agent', 'system')),
    sender_name TEXT NOT NULL,
    sender_agent TEXT,
    kind TEXT NOT NULL CHECK (kind IN ('chat', 'dispatch', 'report', 'notice')),
    body TEXT NOT NULL,
    meta TEXT,
    system_code TEXT,
    send_key TEXT,
    created_at {{INT}} NOT NULL,
    revision {{INT}} NOT NULL,
    reply_number {{INT}},
    edited_at {{INT}},
    deleted_at {{INT}},
    pinned_at {{INT}},
    reactions TEXT,
    has_file BOOLEAN NOT NULL DEFAULT FALSE,
    has_image BOOLEAN NOT NULL DEFAULT FALSE,
    has_link BOOLEAN NOT NULL DEFAULT FALSE,
    FOREIGN KEY (channel_id) REFERENCES channel (id)
);
CREATE UNIQUE INDEX IF NOT EXISTS channel_message_channel_number_uidx ON channel_message (channel_id, number);
CREATE UNIQUE INDEX IF NOT EXISTS channel_message_channel_revision_uidx ON channel_message (channel_id, revision);
CREATE INDEX IF NOT EXISTS channel_message_by_sender ON channel_message (sender_id, id);
CREATE UNIQUE INDEX IF NOT EXISTS channel_message_send_key ON channel_message (sender_id, send_key) WHERE send_key IS NOT NULL;
CREATE INDEX IF NOT EXISTS channel_message_system_code ON channel_message (channel_id, system_code);
CREATE INDEX IF NOT EXISTS channel_message_kind_id ON channel_message (kind, id DESC);
CREATE INDEX IF NOT EXISTS channel_message_pinned ON channel_message (channel_id, pinned_at DESC) WHERE pinned_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS channel_message_search_active ON channel_message (id DESC, created_at) WHERE deleted_at IS NULL AND kind <> 'notice';
CREATE INDEX IF NOT EXISTS channel_message_has_file ON channel_message (id DESC, created_at) WHERE has_file = TRUE AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS channel_message_has_image ON channel_message (id DESC, created_at) WHERE has_image = TRUE AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS channel_message_has_link ON channel_message (id DESC, created_at) WHERE has_link = TRUE AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS channel_message_channel_sender_id ON channel_message (channel_id, sender_id, id DESC);
CREATE INDEX IF NOT EXISTS channel_message_channel_kind ON channel_message (channel_id, kind);

CREATE TABLE IF NOT EXISTS channel_mention (
    message_id TEXT NOT NULL,
    target_id TEXT NOT NULL,
    PRIMARY KEY (message_id, target_id),
    FOREIGN KEY (message_id) REFERENCES channel_message (id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS channel_mention_by_target ON channel_mention (target_id, message_id);

CREATE TABLE IF NOT EXISTS session_inbox (
    id {{PK_AUTO}},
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
    created_at {{INT}} NOT NULL,
    updated_at {{INT}} NOT NULL,
    locked_until {{INT}},
    FOREIGN KEY (channel_id) REFERENCES channel (id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS session_inbox_pending ON session_inbox (recipient_kind, recipient_id, status, id);
CREATE INDEX IF NOT EXISTS session_inbox_source_message ON session_inbox (source_message_id, status) WHERE source_message_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS session_inbox_channel_pending ON session_inbox (recipient_kind, id) WHERE source = 'channel' AND status = 'pending';
CREATE UNIQUE INDEX IF NOT EXISTS session_inbox_channel_msg_recipient_uidx ON session_inbox (source_message_id, recipient_kind, recipient_id) WHERE source = 'channel' AND source_message_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS session_inbox_settled_prune ON session_inbox (updated_at, id) WHERE status NOT IN ('pending', 'claimed');

-- Connectors
CREATE TABLE IF NOT EXISTS connector_account (
    connector TEXT NOT NULL PRIMARY KEY,
    secrets TEXT NOT NULL,
    user_id TEXT,
    pair_code TEXT,
    cursor TEXT NOT NULL DEFAULT '',
    reply_context TEXT,
    last_inbound {{INT}},
    paused_until {{INT}},
    connected_at {{INT}} NOT NULL,
    channel_id TEXT
);

CREATE TABLE IF NOT EXISTS connector_inbound (
    seq {{PK_AUTO}},
    connector TEXT NOT NULL,
    ext_id TEXT NOT NULL,
    from_id TEXT NOT NULL,
    body TEXT NOT NULL,
    reply TEXT NOT NULL,
    quoted TEXT NOT NULL,
    message_id TEXT,
    created_at {{INT}} NOT NULL,
    delivered BOOLEAN NOT NULL DEFAULT FALSE
);
CREATE UNIQUE INDEX IF NOT EXISTS connector_inbound_ext_uidx ON connector_inbound (connector, ext_id);
CREATE INDEX IF NOT EXISTS connector_inbound_pending ON connector_inbound (connector, seq) WHERE delivered = FALSE;

CREATE TABLE IF NOT EXISTS connector_outbox (
    seq {{PK_AUTO}},
    connector TEXT NOT NULL,
    message_id TEXT NOT NULL,
    body TEXT NOT NULL,
    meta TEXT,
    state TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'processing', 'sent', 'dropped')),
    ext_id TEXT,
    error TEXT,
    created_at {{INT}} NOT NULL,
    available_at {{INT}} NOT NULL DEFAULT 0,
    sent_at {{INT}},
    locked_until {{INT}}
);
CREATE INDEX IF NOT EXISTS connector_outbox_waiting ON connector_outbox (connector, state, available_at, seq);
CREATE INDEX IF NOT EXISTS connector_outbox_ext ON connector_outbox (connector, ext_id);
CREATE INDEX IF NOT EXISTS connector_outbox_message ON connector_outbox (connector, message_id, state);

-- Media & attachments
CREATE TABLE IF NOT EXISTS attachment (
    id TEXT NOT NULL PRIMARY KEY,
    name TEXT NOT NULL,
    "type" TEXT NOT NULL,
    size {{INT}} NOT NULL,
    created_at {{INT}} NOT NULL
);
CREATE INDEX IF NOT EXISTS attachment_created_at ON attachment (created_at, id);

CREATE TABLE IF NOT EXISTS media_library_item (
    attachment_id TEXT NOT NULL PRIMARY KEY,
    kind TEXT NOT NULL CHECK (kind IN ('generated', 'uploaded', 'fetched')),
    origin TEXT NOT NULL,
    added_at {{INT}} NOT NULL,
    last_at {{INT}} NOT NULL,
    source_job_id TEXT,
    removed_at {{INT}}
);
CREATE INDEX IF NOT EXISTS media_library_item_recent ON media_library_item (last_at DESC, attachment_id) WHERE removed_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS media_library_item_by_job ON media_library_item (source_job_id) WHERE source_job_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS media_library_item_kind_recent ON media_library_item (kind, last_at DESC, attachment_id) WHERE removed_at IS NULL;

CREATE TABLE IF NOT EXISTS media_input (
    id TEXT NOT NULL PRIMARY KEY,
    metadata TEXT NOT NULL,
    size {{INT}} NOT NULL,
    phase TEXT NOT NULL CHECK (phase IN ('reserved', 'uploading', 'ready', 'failed', 'deleting')),
    hash TEXT,
    created_at {{INT}} NOT NULL,
    expires_at {{INT}} NOT NULL
);

CREATE TABLE IF NOT EXISTS media_input_pin (
    input_id TEXT NOT NULL,
    holder TEXT NOT NULL,
    PRIMARY KEY (input_id, holder),
    FOREIGN KEY (input_id) REFERENCES media_input (id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS media_job (
    id TEXT NOT NULL PRIMARY KEY,
    kind TEXT NOT NULL,
    phase TEXT NOT NULL,
    data TEXT NOT NULL,
    created_at {{INT}} NOT NULL,
    updated_at {{INT}} NOT NULL
);
CREATE INDEX IF NOT EXISTS media_job_recent ON media_job (created_at DESC, id);
CREATE INDEX IF NOT EXISTS media_job_phase ON media_job (phase);

-- Memory & remote devices
CREATE TABLE IF NOT EXISTS memory (
    id TEXT NOT NULL PRIMARY KEY,
    agent TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('note', 'issue', 'profile', 'episode')),
    scope TEXT NOT NULL DEFAULT 'agent' CHECK (scope IN ('agent', 'repo', 'farm')),
    title TEXT,
    body TEXT NOT NULL,
    repo TEXT,
    session TEXT,
    author TEXT NOT NULL CHECK (author IN ('user', 'agent', 'system')),
    importance {{INT}} NOT NULL DEFAULT 0,
    replaced_by TEXT,
    created_at {{INT}} NOT NULL,
    updated_at {{INT}} NOT NULL,
    recalled {{INT}} NOT NULL DEFAULT 0,
    recalled_at {{INT}}
);
CREATE INDEX IF NOT EXISTS memory_agent ON memory (agent, created_at);
CREATE UNIQUE INDEX IF NOT EXISTS memory_issue_session ON memory (agent, session) WHERE kind = 'issue';
CREATE INDEX IF NOT EXISTS memory_scope_kind ON memory (scope, kind);
CREATE INDEX IF NOT EXISTS memory_agent_active ON memory (agent, created_at DESC, id DESC) WHERE replaced_by IS NULL;
CREATE INDEX IF NOT EXISTS memory_active_created ON memory (created_at DESC, id DESC) WHERE replaced_by IS NULL;
CREATE INDEX IF NOT EXISTS memory_farm_profiles ON memory (scope, kind, importance DESC, updated_at DESC, id DESC) WHERE replaced_by IS NULL;

CREATE TABLE IF NOT EXISTS remote_device (
    id TEXT NOT NULL PRIMARY KEY,
    name TEXT NOT NULL,
    platform TEXT NOT NULL CHECK (platform IN ('ios', 'android', 'cli', 'machine', 'sandbox', 'other')),
    token_hash TEXT NOT NULL UNIQUE,
    scope TEXT NOT NULL,
    created_at {{INT}} NOT NULL,
    last_seen_at {{INT}},
    expires_at {{INT}},
    revoked_at {{INT}}
);
`

const sqliteBaselineExtra = `
CREATE VIRTUAL TABLE IF NOT EXISTS channel_message_fts USING fts5(body, content='channel_message', content_rowid='rowid', tokenize='trigram');
CREATE TRIGGER IF NOT EXISTS channel_message_fts_ai AFTER INSERT ON channel_message BEGIN
    INSERT INTO channel_message_fts(rowid, body) VALUES (new.rowid, new.body);
END;
CREATE TRIGGER IF NOT EXISTS channel_message_fts_ad AFTER DELETE ON channel_message BEGIN
    INSERT INTO channel_message_fts(channel_message_fts, rowid, body) VALUES ('delete', old.rowid, old.body);
END;
CREATE TRIGGER IF NOT EXISTS channel_message_fts_au AFTER UPDATE OF body ON channel_message BEGIN
    INSERT INTO channel_message_fts(channel_message_fts, rowid, body) VALUES ('delete', old.rowid, old.body);
    INSERT INTO channel_message_fts(rowid, body) VALUES (new.rowid, new.body);
END;
INSERT INTO channel_message_fts(channel_message_fts) VALUES ('rebuild');

CREATE VIRTUAL TABLE IF NOT EXISTS memory_fts USING fts5(title, body, content='memory', content_rowid='rowid', tokenize='trigram');
CREATE TRIGGER IF NOT EXISTS memory_fts_ai AFTER INSERT ON memory BEGIN
    INSERT INTO memory_fts(rowid, title, body) VALUES (new.rowid, new.title, new.body);
END;
CREATE TRIGGER IF NOT EXISTS memory_fts_ad AFTER DELETE ON memory BEGIN
    INSERT INTO memory_fts(memory_fts, rowid, title, body) VALUES ('delete', old.rowid, old.title, old.body);
END;
CREATE TRIGGER IF NOT EXISTS memory_fts_au AFTER UPDATE OF title, body ON memory BEGIN
    INSERT INTO memory_fts(memory_fts, rowid, title, body) VALUES ('delete', old.rowid, old.title, old.body);
    INSERT INTO memory_fts(rowid, title, body) VALUES (new.rowid, new.title, new.body);
END;
INSERT INTO memory_fts(memory_fts) VALUES ('rebuild');

CREATE VIRTUAL TABLE IF NOT EXISTS attachment_fts USING fts5(name, content='attachment', content_rowid='rowid', tokenize='trigram');
CREATE TRIGGER IF NOT EXISTS attachment_fts_ai AFTER INSERT ON attachment BEGIN
    INSERT INTO attachment_fts(rowid, name) VALUES (new.rowid, new.name);
END;
CREATE TRIGGER IF NOT EXISTS attachment_fts_ad AFTER DELETE ON attachment BEGIN
    INSERT INTO attachment_fts(attachment_fts, rowid, name) VALUES ('delete', old.rowid, old.name);
END;
CREATE TRIGGER IF NOT EXISTS attachment_fts_au AFTER UPDATE OF name ON attachment BEGIN
    INSERT INTO attachment_fts(attachment_fts, rowid, name) VALUES ('delete', old.rowid, old.name);
    INSERT INTO attachment_fts(rowid, name) VALUES (new.rowid, new.name);
END;
INSERT INTO attachment_fts(attachment_fts) VALUES ('rebuild');
`

const postgresBaselineExtra = `
CREATE INDEX IF NOT EXISTS channel_message_body_tsv_idx ON channel_message USING gin (to_tsvector('simple', body));
`

var postgresPgTrgmIndexes = []string{
	"CREATE INDEX IF NOT EXISTS channel_message_body_trgm_idx ON channel_message USING gin (LOWER(body) gin_trgm_ops)",
	"CREATE INDEX IF NOT EXISTS memory_text_trgm_idx ON memory USING gin (LOWER(COALESCE(title, '') || ' ' || body) gin_trgm_ops)",
	"CREATE INDEX IF NOT EXISTS attachment_name_trgm_idx ON attachment USING gin (LOWER(name) gin_trgm_ops)",
}

const durableTablesSQL = `
CREATE TABLE IF NOT EXISTS "durable_conversation" (
    "id" TEXT NOT NULL PRIMARY KEY,
    "owner_task_id" TEXT NOT NULL DEFAULT '',
    "parent_id" TEXT NOT NULL DEFAULT '',
    "fork_entry_seq" BIGINT NOT NULL DEFAULT 0,
    "head_seq" BIGINT NOT NULL DEFAULT 1,
    "next_seq" BIGINT NOT NULL DEFAULT 1,
    "provider_affinity" TEXT NOT NULL DEFAULT '',
    "metadata_json" TEXT NOT NULL DEFAULT '{}',
    "created_at_ms" BIGINT NOT NULL,
    "updated_at_ms" BIGINT NOT NULL
);

CREATE INDEX IF NOT EXISTS "durable_conversation_owner_idx"
    ON "durable_conversation" ("owner_task_id");

CREATE TABLE IF NOT EXISTS "durable_entry" (
    "conversation_id" TEXT NOT NULL,
    "seq" BIGINT NOT NULL,
    "kind" TEXT NOT NULL,
    "payload_json" TEXT NOT NULL,
    "created_at_ms" BIGINT NOT NULL,
    PRIMARY KEY ("conversation_id", "seq")
);

CREATE TABLE IF NOT EXISTS "durable_document" (
    "scope_kind" TEXT NOT NULL,
    "scope_id" TEXT NOT NULL,
    "doc_kind" TEXT NOT NULL,
    "rev" BIGINT NOT NULL,
    "state_json" TEXT NOT NULL,
    "updated_at_ms" BIGINT NOT NULL,
    PRIMARY KEY ("scope_kind", "scope_id", "doc_kind")
);

CREATE TABLE IF NOT EXISTS "durable_submission" (
    "id" TEXT NOT NULL PRIMARY KEY,
    "conversation_id" TEXT NOT NULL,
    "request_id" TEXT NOT NULL,
    "kind" TEXT NOT NULL,
    "status" TEXT NOT NULL,
    "payload_json" TEXT NOT NULL,
    "notify_task_id" TEXT NOT NULL DEFAULT '',
    "result_json" TEXT NOT NULL DEFAULT '{}',
    "created_at_ms" BIGINT NOT NULL,
    "updated_at_ms" BIGINT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS "durable_submission_conv_req_uidx"
    ON "durable_submission" ("conversation_id", "request_id");

CREATE TABLE IF NOT EXISTS "durable_task" (
    "id" TEXT NOT NULL PRIMARY KEY,
    "conversation_id" TEXT NOT NULL DEFAULT '',
    "owner_task_id" TEXT NOT NULL DEFAULT '',
    "dedup_key" TEXT NOT NULL DEFAULT '',
    "kind" TEXT NOT NULL,
    "is_model_task" BOOLEAN NOT NULL DEFAULT FALSE,
    "status" TEXT NOT NULL,
    "terminal_reason" TEXT NOT NULL DEFAULT '',
    "restart_count" INTEGER NOT NULL DEFAULT 0,
    "restart_limit" INTEGER NOT NULL DEFAULT 5,
    "phase_name" TEXT NOT NULL DEFAULT '',
    "checkpoint_json" TEXT NOT NULL DEFAULT '{}',
    "wake_until_ms" BIGINT NOT NULL DEFAULT 0,
    "wait_mode" TEXT NOT NULL DEFAULT '',
    "wait_task_ids_json" TEXT NOT NULL DEFAULT '[]',
    "wait_signal_name" TEXT NOT NULL DEFAULT '',
    "memo_json" TEXT NOT NULL DEFAULT '{}',
    "result_json" TEXT NOT NULL DEFAULT '{}',
    "error_text" TEXT NOT NULL DEFAULT '',
    "created_at_ms" BIGINT NOT NULL,
    "updated_at_ms" BIGINT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS "durable_task_owner_dedup"
    ON "durable_task" ("owner_task_id", "dedup_key")
    WHERE "dedup_key" <> '';

CREATE INDEX IF NOT EXISTS "durable_task_owner_idx"
    ON "durable_task" ("owner_task_id");

CREATE INDEX IF NOT EXISTS "durable_task_status_idx"
    ON "durable_task" ("status");

CREATE INDEX IF NOT EXISTS "durable_task_conv_idx"
    ON "durable_task" ("conversation_id");

CREATE TABLE IF NOT EXISTS "durable_signal" (
    "id" TEXT NOT NULL PRIMARY KEY,
    "insert_seq" BIGINT NOT NULL,
    "task_id" TEXT NOT NULL,
    "signal_name" TEXT NOT NULL,
    "signal_key" TEXT NOT NULL DEFAULT '',
    "payload_json" TEXT NOT NULL DEFAULT '{}',
    "consumed" BOOLEAN NOT NULL DEFAULT FALSE,
    "consumed_at_ms" BIGINT NOT NULL DEFAULT 0,
    "created_at_ms" BIGINT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS "durable_signal_task_key"
    ON "durable_signal" ("task_id", "signal_name", "signal_key")
    WHERE "signal_key" <> '';

CREATE INDEX IF NOT EXISTS "durable_signal_task_pending_idx"
    ON "durable_signal" ("task_id", "signal_name", "consumed");

CREATE UNIQUE INDEX IF NOT EXISTS "durable_signal_order"
    ON "durable_signal" ("insert_seq");
`

// ServerMigrations is the ordered list of forward-only server schema migrations matching Rust.
var ServerMigrations = []db.Migration{
	db.DialectMigration(
		BaselineMigrationVersion,
		buildBaselineDDL("INTEGER PRIMARY KEY AUTOINCREMENT", "INTEGER", "BLOB", sqliteBaselineExtra),
		buildBaselineDDL("BIGSERIAL PRIMARY KEY", "BIGINT", "BYTEA", postgresBaselineExtra),
	),
	db.DialectMigration(
		migSplitIssueRefining,
		`
ALTER TABLE issue ADD COLUMN refining TEXT;
UPDATE issue
SET refining = json_extract(auto_review, '$.refining'),
    auto_review = NULLIF(json_remove(auto_review, '$.refining'), '{}')
WHERE auto_review IS NOT NULL
  AND json_valid(auto_review)
  AND json_extract(auto_review, '$.refining') IS NOT NULL;
`,
		`
ALTER TABLE issue ADD COLUMN IF NOT EXISTS refining TEXT;
UPDATE issue
SET refining = (auto_review::jsonb -> 'refining')::text,
    auto_review = NULLIF((auto_review::jsonb - 'refining')::text, '{}')
WHERE auto_review IS NOT NULL
  AND auto_review::jsonb ? 'refining';
`,
	),
	db.DialectMigration(
		migPlatformSpineInbox,
		`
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
    recipient_kind, recipient_id, idempotency_key, source, channel_id, source_message_id,
    reason, wakes, held_by, payload, status, result, created_at, updated_at, locked_until
)
SELECT
    recipient_kind, recipient_id,
    'ch:' || message_id || ':' || recipient_kind || ':' || recipient_id,
    'channel', channel_id, message_id, reason, wakes, held_by, '',
    CASE status
        WHEN 'delivered' THEN 'done'
        WHEN 'pending' THEN 'pending'
        WHEN 'withdrawn' THEN 'withdrawn'
        WHEN 'failed' THEN 'failed'
        ELSE 'failed'
    END,
    NULL, created_at, COALESCE(settled_at, created_at), NULL
FROM channel_delivery
WHERE EXISTS (SELECT 1 FROM channel c WHERE c.id = channel_delivery.channel_id);

INSERT OR IGNORE INTO session_inbox (
    recipient_kind, recipient_id, idempotency_key, source, channel_id, source_message_id,
    reason, wakes, held_by, payload, status, result, created_at, updated_at, locked_until
)
SELECT
    'session', session_id, idempotency_key, source, NULL, source_message_id,
    NULL, TRUE, NULL, payload, status, result, created_at, updated_at, locked_until
FROM session_mailbox;

DROP TABLE IF EXISTS channel_delivery;
DROP TABLE IF EXISTS session_mailbox;

DROP INDEX IF EXISTS outbox_item_topic_status;
DROP INDEX IF EXISTS outbox_item_done_prune;
CREATE INDEX IF NOT EXISTS outbox_item_done_prune ON outbox_item (status, created_at, id) WHERE status = 'done';
DROP INDEX IF EXISTS session_run_session;
DROP INDEX IF EXISTS channel_message_by_channel;
`,
		`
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
            recipient_kind, recipient_id, idempotency_key, source, channel_id, source_message_id,
            reason, wakes, held_by, payload, status, result, created_at, updated_at, locked_until
        )
        SELECT
            recipient_kind, recipient_id,
            'ch:' || message_id || ':' || recipient_kind || ':' || recipient_id,
            'channel', channel_id, message_id, reason, wakes, held_by, '',
            CASE status
                WHEN 'delivered' THEN 'done'
                WHEN 'pending' THEN 'pending'
                WHEN 'withdrawn' THEN 'withdrawn'
                WHEN 'failed' THEN 'failed'
                ELSE 'failed'
            END,
            NULL, created_at, COALESCE(settled_at, created_at), NULL
        FROM channel_delivery
        WHERE EXISTS (SELECT 1 FROM channel c WHERE c.id = channel_delivery.channel_id)
        ON CONFLICT (idempotency_key) DO NOTHING;
        DROP TABLE channel_delivery;
    END IF;

    IF to_regclass('session_mailbox') IS NOT NULL THEN
        INSERT INTO session_inbox (
            recipient_kind, recipient_id, idempotency_key, source, channel_id, source_message_id,
            reason, wakes, held_by, payload, status, result, created_at, updated_at, locked_until
        )
        SELECT
            'session', session_id, idempotency_key, source, NULL, source_message_id,
            NULL, TRUE, NULL, payload, status, result, created_at, updated_at, locked_until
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
`,
	),
	db.DialectMigration(
		migSessionSpineCleanup,
		`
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
`,
		`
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
`,
	),
	db.DialectMigration(
		migIssueCommentMentions,
		`ALTER TABLE issue_comment ADD COLUMN mentions TEXT NOT NULL DEFAULT '[]';`,
		`ALTER TABLE issue_comment ADD COLUMN IF NOT EXISTS mentions TEXT NOT NULL DEFAULT '[]';`,
	),
	db.DialectMigration(
		migSecondaryIndexesDomainKV,
		`
CREATE INDEX IF NOT EXISTS connector_inbound_created_at ON connector_inbound (created_at);
CREATE INDEX IF NOT EXISTS connector_outbox_created_at ON connector_outbox (created_at);
CREATE INDEX IF NOT EXISTS media_input_expires_at ON media_input (expires_at);
CREATE INDEX IF NOT EXISTS media_input_phase ON media_input (phase);
CREATE INDEX IF NOT EXISTS media_input_pin_holder ON media_input_pin (holder);
CREATE INDEX IF NOT EXISTS issue_parent_closed_number ON issue (parent, closed_at, number);
CREATE INDEX IF NOT EXISTS issue_acceptance_note_id ON issue (acceptance_note_id);
CREATE INDEX IF NOT EXISTS session_inbox_channel_id ON session_inbox (channel_id);

CREATE TABLE IF NOT EXISTS domain_kv (
    namespace TEXT NOT NULL,
    key TEXT NOT NULL,
    value_json TEXT NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (namespace, key)
);
`,
		`
CREATE INDEX IF NOT EXISTS connector_inbound_created_at ON connector_inbound (created_at);
CREATE INDEX IF NOT EXISTS connector_outbox_created_at ON connector_outbox (created_at);
CREATE INDEX IF NOT EXISTS media_input_expires_at ON media_input (expires_at);
CREATE INDEX IF NOT EXISTS media_input_phase ON media_input (phase);
CREATE INDEX IF NOT EXISTS media_input_pin_holder ON media_input_pin (holder);
CREATE INDEX IF NOT EXISTS issue_parent_closed_number ON issue (parent, closed_at, number);
CREATE INDEX IF NOT EXISTS issue_acceptance_note_id ON issue (acceptance_note_id);
CREATE INDEX IF NOT EXISTS session_inbox_channel_id ON session_inbox (channel_id);

CREATE TABLE IF NOT EXISTS domain_kv (
    namespace TEXT NOT NULL,
    key TEXT NOT NULL,
    value_json TEXT NOT NULL,
    updated_at BIGINT NOT NULL,
    PRIMARY KEY (namespace, key)
);`,
	),
	perfPartialIndexesMigration,
}

// DurableMigrations is the ordered list of durable execution table migrations matching v/agent.
var DurableMigrations = []db.Migration{
	db.SharedMigration(migCreateDurableTables, durableTablesSQL),
}

func sqliteHasColumn(ctx context.Context, pool *db.SqlPool, table, column string) (bool, error) {
	rows, err := pool.Writer().QueryVal(ctx, db.SQLiteTableInfoSQL(table))
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int64
		var name, colType string
		var notNull int64
		var dflt *string
		var pk int64
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

func sqliteHasTable(ctx context.Context, pool *db.SqlPool, table string) (bool, error) {
	var one int
	err := pool.Writer().QueryRowVal(ctx, `SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ? LIMIT 1`, db.TextVal(table)).Scan(&one)
	if db.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func markSQLiteMigrationApplied(ctx context.Context, pool *db.SqlPool, version string, nowSec int64) error {
	script := fmt.Sprintf(
		`CREATE TABLE IF NOT EXISTS "%s" ("version" TEXT NOT NULL PRIMARY KEY, "applied_at" BIGINT NOT NULL);`+
			`INSERT OR IGNORE INTO "%s" ("version", "applied_at") VALUES ('%s', %d);`,
		ServerMigrationsTable, ServerMigrationsTable, version, nowSec,
	)
	return pool.ExecScript(ctx, script)
}

// PendingServerMigrations returns unapplied server migration versions without mutating the database.
func PendingServerMigrations(ctx context.Context, pool *db.SqlPool) ([]string, error) {
	return db.PendingMigrations(ctx, pool, ServerMigrationsTable, ServerMigrations)
}

// HasPendingServerMigrations reports whether any server migration is pending.
func HasPendingServerMigrations(ctx context.Context, pool *db.SqlPool) (bool, error) {
	return db.HasPendingMigrations(ctx, pool, ServerMigrationsTable, ServerMigrations)
}

// HasPendingDurableMigrations reports whether any durable agent migration is pending.
func HasPendingDurableMigrations(ctx context.Context, pool *db.SqlPool) (bool, error) {
	return db.HasPendingMigrations(ctx, pool, DurableMigrationsTable, DurableMigrations)
}

// MigrationUp applies all pending server migrations (29 business + 2 kit tables + FTS5/GIN)
// and durable agent migrations (6 durable tables), matching Rust's migration::up semantics exactly.
func MigrationUp(ctx context.Context, pool *db.SqlPool) ([]string, error) {
	nowSec := time.Now().Unix()

	// 1. Apply baseline first so fresh SQLite databases materialize baseline tables before
	// checking which forward migrations are already satisfied by the squashed baseline DDL.
	applied, err := db.RunMigrations(ctx, pool, ServerMigrationsTable, ServerMigrations[:1], nowSec)
	if err != nil {
		return applied, wrapErr("run baseline migration", err)
	}

	// SQLite lacks ALTER TABLE ADD COLUMN IF NOT EXISTS; mark forward migrations as already
	// applied when a fresh baseline or pre-squash history reset already has the target shape.
	if pool.Backend() == db.BackendSQLite {
		if has, err := sqliteHasColumn(ctx, pool, "issue", "refining"); err != nil {
			return applied, wrapErr("check issue.refining", err)
		} else if has {
			if err := markSQLiteMigrationApplied(ctx, pool, migSplitIssueRefining, nowSec); err != nil {
				return applied, wrapErr("mark split_issue_refining", err)
			}
		}

		hasOwner, err := sqliteHasColumn(ctx, pool, "session", "owner_type")
		if err != nil {
			return applied, wrapErr("check session.owner_type", err)
		}
		hasAvail, err := sqliteHasColumn(ctx, pool, "connector_outbox", "available_at")
		if err != nil {
			return applied, wrapErr("check connector_outbox.available_at", err)
		}
		hasInbox, err := sqliteHasTable(ctx, pool, "session_inbox")
		if err != nil {
			return applied, wrapErr("check session_inbox", err)
		}
		hasOldDeliv, err := sqliteHasTable(ctx, pool, "channel_delivery")
		if err != nil {
			return applied, wrapErr("check channel_delivery", err)
		}
		hasOldMailbox, err := sqliteHasTable(ctx, pool, "session_mailbox")
		if err != nil {
			return applied, wrapErr("check session_mailbox", err)
		}
		if hasOwner && hasAvail && hasInbox && !hasOldDeliv && !hasOldMailbox {
			if err := markSQLiteMigrationApplied(ctx, pool, migPlatformSpineInbox, nowSec); err != nil {
				return applied, wrapErr("mark platform_spine_and_session_inbox", err)
			}
		}

		hasMode, err := sqliteHasColumn(ctx, pool, "session", "mode")
		if err != nil {
			return applied, wrapErr("check session.mode", err)
		}
		hasOldHelper, err := sqliteHasColumn(ctx, pool, "session", "helper_mode")
		if err != nil {
			return applied, wrapErr("check session.helper_mode", err)
		}
		hasOldBase, err := sqliteHasColumn(ctx, pool, "session", "base")
		if err != nil {
			return applied, wrapErr("check session.base", err)
		}
		if hasMode && !hasOldHelper && !hasOldBase {
			if err := markSQLiteMigrationApplied(ctx, pool, migSessionSpineCleanup, nowSec); err != nil {
				return applied, wrapErr("mark session_spine_cleanup", err)
			}
		}

		if hasMentions, err := sqliteHasColumn(ctx, pool, "issue_comment", "mentions"); err != nil {
			return applied, wrapErr("check issue_comment.mentions", err)
		} else if hasMentions {
			if err := markSQLiteMigrationApplied(ctx, pool, migIssueCommentMentions, nowSec); err != nil {
				return applied, wrapErr("mark issue_comment_mentions", err)
			}
		}
	}

	more, err := db.RunMigrations(ctx, pool, ServerMigrationsTable, ServerMigrations[1:], nowSec)
	if err != nil {
		return applied, wrapErr("run forward server migrations", err)
	}
	applied = append(applied, more...)

	// Best-effort PostgreSQL pg_trgm indexes outside transaction.
	if pool.Backend() == db.BackendPostgres {
		if err := pool.ExecScript(ctx, "CREATE EXTENSION IF NOT EXISTS pg_trgm"); err == nil {
			for _, idxSQL := range postgresPgTrgmIndexes {
				if err := pool.ExecScript(ctx, idxSQL); err != nil {
					return applied, wrapErr("create pg_trgm index", err)
				}
			}
		}
	}

	// 2. Apply durable agent migrations (6 tables).
	durableApplied, err := db.RunMigrations(ctx, pool, DurableMigrationsTable, DurableMigrations, nowSec)
	if err != nil {
		return applied, wrapErr("run durable migrations", err)
	}
	applied = append(applied, durableApplied...)

	return applied, nil
}
