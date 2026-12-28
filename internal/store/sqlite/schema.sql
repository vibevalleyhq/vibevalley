-- Kit mechanism tables
CREATE TABLE IF NOT EXISTS seq_counter (
    name TEXT NOT NULL PRIMARY KEY,
    last_number INTEGER NOT NULL
);

-- Bot registry & symmetric dual mailboxes
CREATE TABLE IF NOT EXISTS bot (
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

CREATE TABLE IF NOT EXISTS inbox (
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
CREATE UNIQUE INDEX IF NOT EXISTS inbox_one_working_bot_lane
    ON inbox (recipient_id, subject_kind, subject_id)
    WHERE recipient_kind = 'bot' AND status = 'working';
CREATE INDEX IF NOT EXISTS inbox_active_by_recipient
    ON inbox (recipient_kind, recipient_id, status, available_at, created_at);
CREATE INDEX IF NOT EXISTS inbox_by_trigger
    ON inbox (trigger_id, status)
    WHERE trigger_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS inbox_by_subject
    ON inbox (subject_kind, subject_id, status);
CREATE INDEX IF NOT EXISTS inbox_settled_prune
    ON inbox (settled_at)
    WHERE status IN ('done', 'cancelled', 'failed') AND settled_at IS NOT NULL;

CREATE TABLE IF NOT EXISTS outbox (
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
CREATE INDEX IF NOT EXISTS outbox_claim
    ON outbox (topic, status, available_at, created_at);
CREATE INDEX IF NOT EXISTS outbox_ext
    ON outbox (topic, ext_id)
    WHERE ext_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS outbox_settled_prune
    ON outbox (settled_at)
    WHERE status IN ('done', 'failed') AND settled_at IS NOT NULL;

-- Note & entity graph
CREATE TABLE IF NOT EXISTS note (
    id TEXT NOT NULL PRIMARY KEY,
    title TEXT NOT NULL,
    note_type TEXT NOT NULL CHECK (note_type IN ('doc', 'base', 'canvas', 'media')),
    parent_id TEXT,
    sort_order INTEGER NOT NULL DEFAULT 0,
    in_tree BOOLEAN NOT NULL DEFAULT TRUE,
    preview_json TEXT,
    by_id TEXT NOT NULL,
    by_name TEXT NOT NULL,
    version INTEGER NOT NULL,
    seq INTEGER NOT NULL DEFAULT 0,
    human_touched_paths TEXT NOT NULL DEFAULT '[]',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS note_by_parent ON note (parent_id, sort_order, updated_at);
CREATE INDEX IF NOT EXISTS note_by_tree_parent ON note (in_tree, parent_id, sort_order, updated_at);
CREATE INDEX IF NOT EXISTS note_by_type ON note (note_type, updated_at);

CREATE TABLE IF NOT EXISTS note_version (
    note_id TEXT NOT NULL,
    version INTEGER NOT NULL,
    storage_id TEXT NOT NULL,
    size INTEGER NOT NULL,
    note TEXT,
    by_id TEXT NOT NULL,
    by_name TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (note_id, version),
    FOREIGN KEY (note_id) REFERENCES note (id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS note_change (
    note_id TEXT NOT NULL,
    seq INTEGER NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('files')),
    batch_id TEXT,
    actor TEXT NOT NULL,
    targets TEXT NOT NULL,
    payload TEXT NOT NULL,
    created_at INTEGER NOT NULL,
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
    at_rev INTEGER NOT NULL,
    base_hash TEXT,
    change TEXT NOT NULL,
    cursor_start TEXT,
    cursor_end TEXT,
    start_offset INTEGER,
    end_offset INTEGER,
    status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'accepted', 'rejected')),
    created_at INTEGER NOT NULL,
    resolved_at INTEGER,
    resolved_by TEXT,
    FOREIGN KEY (note_id) REFERENCES note (id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS note_suggestion_by_note ON note_suggestion (note_id, created_at);
CREATE INDEX IF NOT EXISTS note_suggestion_by_note_created_id ON note_suggestion (note_id, created_at, id);

CREATE TABLE IF NOT EXISTS note_collab (
    note_id TEXT NOT NULL PRIMARY KEY,
    snapshot BLOB NOT NULL,
    updated_at INTEGER NOT NULL,
    FOREIGN KEY (note_id) REFERENCES note (id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS note_collab_updated ON note_collab (updated_at DESC, note_id);

CREATE TABLE IF NOT EXISTS note_comment (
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
CREATE INDEX IF NOT EXISTS note_comment_by_note ON note_comment (note_id, created_at, id);

CREATE TABLE IF NOT EXISTS entity_link (
    source_kind TEXT NOT NULL CHECK (source_kind IN ('channel', 'message', 'issue', 'project', 'note', 'session', 'pull')),
    source_id TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('link', 'embed', 'mentions', 'primary_thread', 'discusses', 'primary_project', 'in_project', 'related', 'duplicate')),
    target_kind TEXT NOT NULL CHECK (target_kind IN ('channel', 'message', 'issue', 'project', 'note', 'session', 'pull')),
    target_id TEXT NOT NULL,
    origin TEXT NOT NULL DEFAULT 'explicit' CHECK (origin IN ('parsed', 'explicit', 'agent')),
    reason TEXT,
    created_by TEXT NOT NULL DEFAULT 'user:self',
    created_at INTEGER NOT NULL,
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
    number INTEGER NOT NULL UNIQUE,
    title TEXT NOT NULL,
    repo TEXT,
    machine_id TEXT,
    priority TEXT NOT NULL CHECK (priority IN ('urgent', 'high', 'medium', 'low')),
    status TEXT NOT NULL DEFAULT 'backlog' CHECK (status IN ('backlog', 'todo', 'in_progress', 'in_review', 'done', 'canceled')),
    rank INTEGER,
    deliver TEXT NOT NULL CHECK (deliver IN ('change', 'branch', 'answer', 'pull_request')),
    parent TEXT,
    created_at INTEGER NOT NULL,
    queued_at INTEGER,
    closed_at INTEGER,
    reviewed_at INTEGER,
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
    start_at INTEGER,
    due_at INTEGER,
    owner TEXT,
    body_note_id TEXT NOT NULL,
    auto_review TEXT,
    acceptance_note_id TEXT,
    acceptance TEXT,
    revision INTEGER NOT NULL DEFAULT 1,
    refining TEXT,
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
    created_at INTEGER NOT NULL,
    updated_at INTEGER,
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
    created_at INTEGER NOT NULL,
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
    created_at INTEGER NOT NULL,
    last_run INTEGER,
    set_by TEXT NOT NULL DEFAULT 'user' CHECK (set_by IN ('user', 'bot', 'system')),
    pending BOOLEAN NOT NULL DEFAULT FALSE,
    revision INTEGER NOT NULL DEFAULT 1,
    FOREIGN KEY (issue_id) REFERENCES issue (id) ON DELETE SET NULL
);
CREATE INDEX IF NOT EXISTS cron_by_channel ON cron (channel_id);
CREATE INDEX IF NOT EXISTS cron_by_issue ON cron (issue_id);

-- Session & execution
CREATE TABLE IF NOT EXISTS session (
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
CREATE INDEX IF NOT EXISTS session_departed_hired_id ON session (departed, hired_at, id);
CREATE INDEX IF NOT EXISTS session_owner ON session (owner_type, owner_id, departed, hired_at DESC);
CREATE UNIQUE INDEX IF NOT EXISTS session_one_active_channel_bot
    ON session (owner_id, profile)
    WHERE owner_type = 'channel' AND profile IS NOT NULL AND departed = FALSE AND archived_at IS NULL;

CREATE TABLE IF NOT EXISTS session_event (
    session_id TEXT NOT NULL,
    seq INTEGER NOT NULL,
    run_id TEXT,
    event_type TEXT,
    payload TEXT NOT NULL,
    PRIMARY KEY (session_id, seq)
);
CREATE INDEX IF NOT EXISTS session_event_run ON session_event (session_id, run_id, seq);
CREATE INDEX IF NOT EXISTS session_event_telemetry ON session_event (session_id, seq) WHERE event_type IN ('llm/usage', 'llm/retry', 'run/error');

-- Channels
CREATE TABLE IF NOT EXISTS channel_participant (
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
CREATE INDEX IF NOT EXISTS channel_participant_by_participant ON channel_participant (participant_id, channel_id);

CREATE TABLE IF NOT EXISTS channel (
    id TEXT NOT NULL PRIMARY KEY,
    "type" TEXT NOT NULL CHECK ("type" IN ('channel', 'direct', 'thread')),
    is_default BOOLEAN NOT NULL DEFAULT FALSE,
    root_id TEXT UNIQUE,
    root_number INTEGER,
    last_number INTEGER,
    reply_count INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    name TEXT,
    description TEXT,
    repo TEXT,
    parent_id TEXT,
    revision INTEGER NOT NULL DEFAULT 0,
    category TEXT,
    position INTEGER,
    archived_at INTEGER,
    notify TEXT NOT NULL DEFAULT 'all' CHECK (notify IN ('all', 'mentions', 'none')),
    visibility TEXT NOT NULL DEFAULT 'public' CHECK (visibility IN ('public', 'private')),
    machine_id TEXT,
    permission_mode TEXT CHECK (permission_mode IS NULL OR permission_mode IN ('ask', 'acceptEdits', 'bypass', 'plan')),
    issue_id TEXT,
    FOREIGN KEY (parent_id) REFERENCES channel (id)
);
CREATE UNIQUE INDEX IF NOT EXISTS channel_by_name ON channel (name) WHERE name IS NOT NULL AND "type" <> 'thread';
CREATE UNIQUE INDEX IF NOT EXISTS channel_one_default ON channel (is_default) WHERE is_default = TRUE;
CREATE INDEX IF NOT EXISTS channel_by_parent ON channel (parent_id) WHERE parent_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS channel_one_issue_thread ON channel (issue_id) WHERE issue_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS channel_message (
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

-- Connectors
CREATE TABLE IF NOT EXISTS connector_account (
    connector TEXT NOT NULL PRIMARY KEY,
    secrets TEXT NOT NULL,
    user_id TEXT,
    pair_code TEXT,
    cursor TEXT NOT NULL DEFAULT '',
    reply_context TEXT,
    last_inbound INTEGER,
    paused_until INTEGER,
    connected_at INTEGER NOT NULL,
    channel_id TEXT
);

CREATE TABLE IF NOT EXISTS connector_inbound (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    connector TEXT NOT NULL,
    ext_id TEXT NOT NULL,
    from_id TEXT NOT NULL,
    body TEXT NOT NULL,
    reply TEXT NOT NULL,
    quoted TEXT NOT NULL,
    message_id TEXT,
    created_at INTEGER NOT NULL,
    delivered BOOLEAN NOT NULL DEFAULT FALSE
);
CREATE UNIQUE INDEX IF NOT EXISTS connector_inbound_ext_uidx ON connector_inbound (connector, ext_id);
CREATE INDEX IF NOT EXISTS connector_inbound_pending ON connector_inbound (connector, seq) WHERE delivered = FALSE;

-- Media & attachments
CREATE TABLE IF NOT EXISTS attachment (
    id TEXT NOT NULL PRIMARY KEY,
    name TEXT NOT NULL,
    "type" TEXT NOT NULL,
    size INTEGER NOT NULL,
    created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS attachment_created_at ON attachment (created_at, id);

CREATE TABLE IF NOT EXISTS media_library_item (
    attachment_id TEXT NOT NULL PRIMARY KEY,
    kind TEXT NOT NULL CHECK (kind IN ('generated', 'uploaded', 'fetched')),
    origin TEXT NOT NULL,
    added_at INTEGER NOT NULL,
    last_at INTEGER NOT NULL,
    source_job_id TEXT,
    removed_at INTEGER
);
CREATE INDEX IF NOT EXISTS media_library_item_recent ON media_library_item (last_at DESC, attachment_id) WHERE removed_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS media_library_item_by_job ON media_library_item (source_job_id) WHERE source_job_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS media_library_item_kind_recent ON media_library_item (kind, last_at DESC, attachment_id) WHERE removed_at IS NULL;

CREATE TABLE IF NOT EXISTS media_input (
    id TEXT NOT NULL PRIMARY KEY,
    metadata TEXT NOT NULL,
    size INTEGER NOT NULL,
    phase TEXT NOT NULL CHECK (phase IN ('reserved', 'uploading', 'ready', 'failed', 'deleting')),
    hash TEXT,
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL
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
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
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
    author TEXT NOT NULL CHECK (author IN ('user', 'bot', 'system')),
    importance INTEGER NOT NULL DEFAULT 0,
    replaced_by TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    recalled INTEGER NOT NULL DEFAULT 0,
    recalled_at INTEGER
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
    created_at INTEGER NOT NULL,
    last_seen_at INTEGER,
    expires_at INTEGER,
    revoked_at INTEGER
);

CREATE INDEX IF NOT EXISTS connector_inbound_created_at ON connector_inbound (created_at);
CREATE INDEX IF NOT EXISTS media_input_expires_at ON media_input (expires_at);
CREATE INDEX IF NOT EXISTS media_input_phase ON media_input (phase);
CREATE INDEX IF NOT EXISTS media_input_pin_holder ON media_input_pin (holder);
CREATE INDEX IF NOT EXISTS issue_parent_closed_number ON issue (parent, closed_at, number);
CREATE INDEX IF NOT EXISTS issue_acceptance_note_id ON issue (acceptance_note_id);

CREATE TABLE IF NOT EXISTS domain_kv (
    namespace TEXT NOT NULL,
    key TEXT NOT NULL,
    value_json TEXT NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (namespace, key)
);

CREATE INDEX IF NOT EXISTS "issue_open_number"
    ON "issue" ("number" ASC) WHERE "closed_at" IS NULL;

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

CREATE TABLE IF NOT EXISTS app_user (
    id TEXT NOT NULL PRIMARY KEY,
    handle TEXT NOT NULL UNIQUE,
    display_name TEXT NOT NULL,
    email TEXT UNIQUE,
    avatar_url TEXT,
    password_hash TEXT,
    role TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'member')),
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS app_user_role_status ON app_user (role, status);

CREATE TABLE IF NOT EXISTS user_identity (
    provider TEXT NOT NULL,
    subject TEXT NOT NULL,
    user_id TEXT NOT NULL REFERENCES app_user (id) ON DELETE CASCADE,
    email TEXT,
    profile_json TEXT NOT NULL DEFAULT '{}',
    created_at INTEGER NOT NULL,
    PRIMARY KEY (provider, subject)
);
CREATE INDEX IF NOT EXISTS user_identity_by_user ON user_identity (user_id);

CREATE TABLE IF NOT EXISTS user_token (
    id TEXT NOT NULL PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES app_user (id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('session', 'pat')),
    name TEXT NOT NULL,
    platform TEXT NOT NULL DEFAULT 'other',
    token_hash TEXT NOT NULL UNIQUE,
    token_prefix TEXT NOT NULL,
    scope TEXT NOT NULL DEFAULT 'remote:default',
    created_at INTEGER NOT NULL,
    last_used_at INTEGER,
    expires_at INTEGER,
    revoked_at INTEGER
);
CREATE INDEX IF NOT EXISTS user_token_by_user ON user_token (user_id, created_at DESC);

CREATE TABLE IF NOT EXISTS user_invite (
    code TEXT NOT NULL PRIMARY KEY,
    role TEXT NOT NULL CHECK (role IN ('admin', 'member')),
    created_by TEXT NOT NULL REFERENCES app_user (id),
    max_uses INTEGER NOT NULL DEFAULT 1,
    used_count INTEGER NOT NULL DEFAULT 0,
    expires_at INTEGER,
    revoked_at INTEGER,
    created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS user_invite_created_by ON user_invite (created_by);

CREATE TABLE IF NOT EXISTS project (
    id TEXT NOT NULL PRIMARY KEY,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    repositories_json TEXT NOT NULL DEFAULT '[]',
    default_repository TEXT,
    archived BOOLEAN NOT NULL DEFAULT FALSE,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS project_created_name ON project (created_at ASC, name ASC);

-- sqlc type-checking stubs for SQLite FTS5 virtual tables (real FTS5 DDL is in migrations/0001_init.up.sql)
CREATE TABLE IF NOT EXISTS channel_message_fts (rowid INTEGER PRIMARY KEY, body TEXT NOT NULL, channel_message_fts TEXT);
CREATE TABLE IF NOT EXISTS memory_fts (rowid INTEGER PRIMARY KEY, title TEXT, body TEXT NOT NULL, memory_fts TEXT);
CREATE TABLE IF NOT EXISTS attachment_fts (rowid INTEGER PRIMARY KEY, name TEXT NOT NULL, attachment_fts TEXT);
