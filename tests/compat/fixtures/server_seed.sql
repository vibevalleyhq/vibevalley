-- VibeValley Canonical Seed Fixture (M0 Compatibility Harness)
-- Populates every one of the 37 tables (29 business + 2 kit mechanism + 6 durable)
-- with realistic Rust-format rows, JSON encodings, timestamps (epoch ms), and FKs.
PRAGMA foreign_keys = ON;

-- 1. Kit mechanism tables (2)
INSERT INTO seq_counter (name, last_number) VALUES
    ('issue', 42),
    ('channel_msg:ch_general', 10);

INSERT INTO outbox_item (id, topic, payload_json, status, attempts, available_at, created_at, last_error, locked_until) VALUES
    (1, 'slice.notify', '{"slice":"board","seq":7}', 'pending', 0, 1765065600000, 1765065600000, NULL, NULL),
    (2, 'connector.dispatch', '{"channelId":"ch_general"}', 'done', 1, 1765065500000, 1765065500000, NULL, NULL);

-- 2. Note & entity graph (6)
INSERT INTO note (id, title, note_type, parent_id, sort_order, in_tree, preview_json, by_id, by_name, version, seq, human_touched_paths, created_at, updated_at) VALUES
    ('note_body_1', 'Issue #1 Spec', 'doc', NULL, 0, 1, '{"_tag":"doc","excerpt":"Spec for issue 1","blockCount":1,"slideCount":0,"outline":[]}', 'user:self', 'Alice', 1, 1, '[]', 1765065600000, 1765065601000),
    ('note_acc_1', 'Issue #1 Acceptance', 'base', 'note_body_1', 1, 0, '{"_tag":"base","columns":["Item"],"rows":[["Parity"]],"totalRows":2,"totalCols":1}', 'user:self', 'Alice', 1, 1, '["structure/rows.json"]', 1765065600000, 1765065601000);

INSERT INTO note_version (note_id, version, storage_id, size, note, by_id, by_name, created_at) VALUES
    ('note_body_1', 1, 'stor_v1', 512, 'initial snapshot', 'user:self', 'Alice', 1765065600000);

INSERT INTO note_change (note_id, seq, kind, batch_id, actor, targets, payload, created_at) VALUES
    ('note_body_1', 1, 'files', 'batch_1', 'user:self', '["structure/doc.json"]', '{"op":"update"}', 1765065601000);

INSERT INTO note_suggestion (id, note_id, path, author, origin, at_rev, base_hash, change, cursor_start, cursor_end, start_offset, end_offset, status, created_at, resolved_at, resolved_by) VALUES
    ('sug_1', 'note_body_1', 'structure/doc.json', 'agent:arch', 'session:sess_1:turn:1', 1, 'sha256:abc123', '{"op":"replace","text":"Updated"}', 'c_start', 'c_end', 0, 7, 'open', 1765065602000, NULL, NULL);

INSERT INTO note_collab (note_id, snapshot, updated_at) VALUES
    ('note_body_1', X'5656435244540001', 1765065602000);

INSERT INTO entity_link (source_kind, source_id, kind, target_kind, target_id, origin, reason, created_by, created_at) VALUES
    ('issue', 'iss_1', 'primary_thread', 'channel', 'ch_thread_1', 'explicit', 'issue discussion thread', 'user:self', 1765065600000),
    ('note', 'note_body_1', 'mentions', 'issue', 'iss_1', 'parsed', NULL, 'user:self', 1765065600500);

-- 3. Work tables: issue, issue_comment, issue_activity, cron, pull (5)
INSERT INTO issue (
    id, number, title, repo, machine_id, priority, status, rank, deliver, parent,
    created_at, queued_at, closed_at, reviewed_at, canceled, delivered,
    mandate, constraints, conflict, last_run, answer, delivery_evidence,
    blocked_by, findings, questions, assignments, attachments, tags_json,
    start_at, due_at, owner, body_note_id, auto_review, acceptance_note_id, acceptance, revision, refining
) VALUES (
    'iss_1', 1, 'Migrate storage layer to Go', 'vibevalley', 'local', 'high', 'in_progress', 100, 'change', NULL,
    1765065600000, 1765065601000, NULL, NULL, NULL, NULL,
    '{"strength":"explicit","maxBotReviewRounds":3,"autoSubmitPr":false}', '{"scope":["kit/db"],"acceptance":true}', NULL, NULL, NULL, NULL,
    '[]', '[]', '[]', '[]', '[]', '["migration","db"]',
    1765065600000, 1765152000000, '{"kind":"user","id":"self"}', 'note_body_1', '{"rounds":0,"lastSessionRuns":0}', 'note_acc_1', '{"passed":1,"failed":0,"pending":1,"notApplicable":0,"total":2}', 1, NULL
);

INSERT INTO issue_comment (id, issue_id, author, body, mentions, attachments, send_key, created_at, updated_at) VALUES
    ('ic_1', 'iss_1', 'user:self', 'Looks great @arch', '[{"kind":"agent","id":"arch"}]', '[]', 'sk_ic_1', 1765065603000, NULL);

INSERT INTO issue_activity (id, issue_id, kind, actor, payload, created_at) VALUES
    ('ia_1', 'iss_1', 'status_changed', 'user:self', '{"from":"todo","to":"in_progress"}', 1765065601000);

INSERT INTO cron (id, name, body, channel_id, agent, repo, issue_id, spec, tz, enabled, created_at, last_run, set_by, pending, revision) VALUES
    ('cron_1', 'Daily digest', 'Summarize open issues', 'ch_general', 'arch', 'vibevalley', 'iss_1', '{"kind":"daily","time":"09:00"}', 'Asia/Shanghai', 1, 1765065600000, NULL, 'user', 0, 1);

INSERT INTO pull (id, platform, repo, number, url, branch, base, state, issue_id, check_fingerprint, check_revision, known_events, created_at, updated_at) VALUES
    ('pr_1', 'github', 'vibevalley', 101, 'https://github.com/org/vibevalley/pull/101', 'feat/go-store', 'main', 'open', 'iss_1', 'fp_1', 1, '[]', 1765065600000, 1765065604000);

-- 4. Session & execution (3)
INSERT INTO session (
    id, controller, role, name, profile, runtime, brief, cwd, policy, bindings,
    hired_at, runs, last_run, spent, tool_connections, machine, phase, departed,
    title, model, effort, permission_mode, agent_session, run, mode, owner_type, owner_id
) VALUES (
    'sess_1', 'issueBoard', 'worker', 'Builder', 'default', 'claude', 'Build store layer', '/tmp/vv', '{"kind":"directCwd","permissionMode":"acceptEdits","repo":"vibevalley"}', '[]',
    1765065600000, 1, NULL, NULL, NULL, 'local', '{"_tag":"resting"}', 0,
    'Store Migration', 'claude-sonnet', 'medium', 'acceptEdits', 'as_1', NULL, 'execute', 'issue', 'iss_1'
);

INSERT INTO session_run (id, session, triggered_by, heard, started_at, ended_at, outcome, summary, spent, subagent_summary, needs_reconciliation, fix, pgid) VALUES
    ('run_1', 'sess_1', 'user:self', 'Start implementing storesql', 1765065600000, 1765065610000, 'completed', 'Implemented schema verify', '{"usd":0.05}', NULL, 0, NULL, 12345);

INSERT INTO session_event (session_id, seq, run_id, event_type, payload) VALUES
    ('sess_1', 1, 'run_1', 'llm/usage', '{"inputTokens":1200,"outputTokens":350}');

-- 5. Channels (5)
INSERT INTO channel (id, "type", is_default, root_id, root_number, last_number, reply_count, created_at, name, description, repo, parent_id, revision, category, position, archived_at, notify) VALUES
    ('ch_general', 'channel', 1, NULL, NULL, 1, 0, 1765065600000, 'general', 'Default channel', NULL, NULL, 1, NULL, 0, NULL, 'all'),
    ('ch_thread_1', 'thread', 0, 'msg_1', 1, 1, 0, 1765065601000, NULL, NULL, 'vibevalley', 'ch_general', 1, NULL, NULL, NULL, 'all');

INSERT INTO channel_participant (channel_id, participant_id, kind, name, agent_id, is_home, from_number, read_number, read_at, joined_at, left_at) VALUES
    ('ch_general', 'user:self', 'user', 'Alice', NULL, 1, 1, 1, 1765065605000, 1765065600000, NULL),
    ('ch_general', 'agent:arch', 'agent', 'Architect', 'arch', 1, 1, 1, 1765065605000, 1765065600000, NULL);

INSERT INTO channel_message (id, channel_id, number, sender_id, sender_kind, sender_name, sender_agent, kind, body, meta, system_code, send_key, created_at, revision, reply_number, edited_at, deleted_at, pinned_at, reactions, has_file, has_image, has_link) VALUES
    ('msg_1', 'ch_general', 1, 'user:self', 'user', 'Alice', NULL, 'chat', 'Hello VibeValley migration @arch', NULL, NULL, 'sk_msg_1', 1765065600000, 1, NULL, NULL, NULL, NULL, NULL, 0, 0, 0);

INSERT INTO channel_mention (message_id, target_id) VALUES
    ('msg_1', 'agent:arch');

INSERT INTO session_inbox (id, recipient_kind, recipient_id, idempotency_key, source, channel_id, source_message_id, reason, wakes, held_by, payload, status, result, created_at, updated_at, locked_until) VALUES
    (1, 'agent', 'arch', 'ch:msg_1:agent:arch', 'channel', 'ch_general', 'msg_1', 'mention', 1, NULL, '{"text":"Hello VibeValley migration @arch"}', 'pending', NULL, 1765065600000, 1765065600000, NULL);

-- 6. Connectors (3)
INSERT INTO connector_account (connector, secrets, user_id, pair_code, cursor, reply_context, last_inbound, paused_until, connected_at, channel_id) VALUES
    ('feishu', '{"encrypted":true}', 'u_ext_1', NULL, 'cur_1', NULL, 1765065600000, NULL, 1765065500000, 'ch_general');

INSERT INTO connector_inbound (seq, connector, ext_id, from_id, body, reply, quoted, message_id, created_at, delivered) VALUES
    (1, 'feishu', 'ext_msg_1', 'u_ext_1', 'Ping from Feishu', '{}', '{}', 'msg_1', 1765065600000, 1);

INSERT INTO connector_outbox (seq, connector, message_id, body, meta, state, ext_id, error, created_at, available_at, sent_at, locked_until) VALUES
    (1, 'feishu', 'msg_1', 'Pong to Feishu', '{}', 'sent', 'ext_out_1', NULL, 1765065601000, 1765065601000, 1765065602000, NULL);

-- 7. Media & attachments (5)
INSERT INTO attachment (id, name, "type", size, created_at) VALUES
    ('att_1', 'architecture-diagram.png', 'image/png', 4096, 1765065600000);

INSERT INTO media_library_item (attachment_id, kind, origin, added_at, last_at, source_job_id, removed_at) VALUES
    ('att_1', 'uploaded', 'channel:ch_general', 1765065600000, 1765065600000, 'mjob_1', NULL);

INSERT INTO media_input (id, metadata, size, phase, hash, created_at, expires_at) VALUES
    ('min_1', '{"mime":"audio/wav"}', 16000, 'ready', 'sha256:wav1', 1765065600000, 1765152000000);

INSERT INTO media_input_pin (input_id, holder) VALUES
    ('min_1', 'mjob_1');

INSERT INTO media_job (id, kind, phase, data, created_at, updated_at) VALUES
    ('mjob_1', 'image_generate', 'completed', '{"prompt":"jiangnan farm"}', 1765065600000, 1765065605000);

-- 8. Memory & remote devices (2)
INSERT INTO memory (id, agent, kind, scope, title, body, repo, session, author, importance, replaced_by, created_at, updated_at, recalled, recalled_at) VALUES
    ('mem_1', 'arch', 'note', 'farm', 'SQLite WAL rule', 'Always split writePool(1) and readPool(N) for SQLite WAL', 'vibevalley', 'sess_1', 'agent', 9, NULL, 1765065600000, 1765065600000, 2, 1765065610000);

INSERT INTO remote_device (id, name, platform, token_hash, scope, created_at, last_seen_at, expires_at, revoked_at) VALUES
    ('dev_1', 'iPhone 16', 'ios', 'sha256:tokenhash_1', 'remote:default', 1765065600000, 1765065605000, NULL, NULL);

-- 9. Durable Agent tables (6)
INSERT INTO durable_conversation (id, owner_task_id, parent_id, fork_entry_seq, head_seq, next_seq, provider_affinity, metadata_json, created_at_ms, updated_at_ms) VALUES
    ('dconv_1', 'dtask_1', '', 0, 1, 2, 'anthropic', '{"role":"worker"}', 1765065600000, 1765065601000);

INSERT INTO durable_entry (conversation_id, seq, kind, payload_json, created_at_ms) VALUES
    ('dconv_1', 1, 'user_message', '{"text":"Verify 37 tables"}', 1765065600000);

INSERT INTO durable_document (scope_kind, scope_id, doc_kind, rev, state_json, updated_at_ms) VALUES
    ('conversation', 'dconv_1', 'agent.state', 1, '{"phase":"idle"}', 1765065601000);

INSERT INTO durable_submission (id, conversation_id, request_id, kind, status, payload_json, notify_task_id, result_json, created_at_ms, updated_at_ms) VALUES
    ('dsub_1', 'dconv_1', 'req_1', 'prompt', 'done', '{"text":"go"}', 'dtask_1', '{"ok":true}', 1765065600000, 1765065601000);

INSERT INTO durable_task (id, conversation_id, owner_task_id, dedup_key, kind, is_model_task, status, terminal_reason, restart_count, restart_limit, phase_name, checkpoint_json, wake_until_ms, wait_mode, wait_task_ids_json, wait_signal_name, memo_json, result_json, error_text, created_at_ms, updated_at_ms) VALUES
    ('dtask_1', 'dconv_1', '', 'dedup_1', 'agent_turn', 1, 'terminal', 'done', 0, 5, 'follow_up_check', '{}', 0, '', '[]', '', '{}', '{"ok":true}', '', 1765065600000, 1765065602000);

INSERT INTO durable_signal (id, insert_seq, task_id, signal_name, signal_key, payload_json, consumed, consumed_at_ms, created_at_ms) VALUES
    ('dsig_1', 1, 'dtask_1', 'steer', 'sk_1', '{"text":"continue"}', 1, 1765065601500, 1765065601000);
