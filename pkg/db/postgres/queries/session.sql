-- Session queries

-- name: SessionListActive :many
SELECT id, controller, role, name, profile, runtime, brief, cwd,
       policy, bindings, hired_at, runs, last_run, spent,
       tool_connections, machine, phase, departed,
       title, model, effort, permission_mode, agent_session, run,
       mode, owner_type, owner_id
FROM session
WHERE departed = FALSE
ORDER BY hired_at ASC, id ASC;

-- name: SessionGetByDeparted :one
SELECT id, controller, role, name, profile, runtime, brief, cwd,
       policy, bindings, hired_at, runs, last_run, spent,
       tool_connections, machine, phase, departed,
       title, model, effort, permission_mode, agent_session, run,
       mode, owner_type, owner_id
FROM session
WHERE departed = $1 AND id = $2
LIMIT 1;

-- name: SessionGetManyByDeparted :many
SELECT id, controller, role, name, profile, runtime, brief, cwd,
       policy, bindings, hired_at, runs, last_run, spent,
       tool_connections, machine, phase, departed,
       title, model, effort, permission_mode, agent_session, run,
       mode, owner_type, owner_id
FROM session
WHERE departed = sqlc.arg('departed')
  AND id IN (SELECT jsonb_array_elements_text(sqlc.arg('ids_json')::jsonb));

-- name: SessionExists :one
SELECT 1
FROM session
WHERE id = $1
LIMIT 1;

-- name: SessionUpsert :exec
INSERT INTO session (
    id, controller, role, name, profile, runtime, brief, cwd,
    policy, bindings, hired_at, runs, last_run, spent,
    tool_connections, machine, phase, departed,
    mode, owner_type, owner_id
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8,
    $9, $10, $11, $12, $13, $14,
    $15, $16, $17, $18,
    $19, $20, $21
)
ON CONFLICT (id) DO UPDATE
SET controller = EXCLUDED.controller,
    role = EXCLUDED.role,
    name = EXCLUDED.name,
    profile = EXCLUDED.profile,
    runtime = EXCLUDED.runtime,
    brief = EXCLUDED.brief,
    cwd = EXCLUDED.cwd,
    policy = EXCLUDED.policy,
    bindings = EXCLUDED.bindings,
    hired_at = EXCLUDED.hired_at,
    runs = EXCLUDED.runs,
    last_run = EXCLUDED.last_run,
    spent = EXCLUDED.spent,
    tool_connections = EXCLUDED.tool_connections,
    machine = EXCLUDED.machine,
    phase = EXCLUDED.phase,
    departed = EXCLUDED.departed,
    mode = COALESCE(EXCLUDED.mode, session.mode);

-- name: SessionUpsertWithOwner :exec
INSERT INTO session (
    id, controller, role, name, profile, runtime, brief, cwd,
    policy, bindings, hired_at, runs, last_run, spent,
    tool_connections, machine, phase, departed,
    mode, owner_type, owner_id
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8,
    $9, $10, $11, $12, $13, $14,
    $15, $16, $17, $18,
    $19, $20, $21
)
ON CONFLICT (id) DO UPDATE
SET controller = EXCLUDED.controller,
    role = EXCLUDED.role,
    name = EXCLUDED.name,
    profile = EXCLUDED.profile,
    runtime = EXCLUDED.runtime,
    brief = EXCLUDED.brief,
    cwd = EXCLUDED.cwd,
    policy = EXCLUDED.policy,
    bindings = EXCLUDED.bindings,
    hired_at = EXCLUDED.hired_at,
    runs = EXCLUDED.runs,
    last_run = EXCLUDED.last_run,
    spent = EXCLUDED.spent,
    tool_connections = EXCLUDED.tool_connections,
    machine = EXCLUDED.machine,
    phase = EXCLUDED.phase,
    departed = EXCLUDED.departed,
    mode = COALESCE(EXCLUDED.mode, session.mode),
    owner_type = EXCLUDED.owner_type,
    owner_id = EXCLUDED.owner_id;

-- name: SessionSetOwner :exec
UPDATE session
SET owner_type = $1, owner_id = $2
WHERE id = $3;

-- name: SessionGetOwner :one
SELECT owner_type, owner_id
FROM session
WHERE id = $1
LIMIT 1;

-- name: SessionListIssueOwnedIDs :many
SELECT id, owner_id
FROM session
WHERE owner_type = 'issue' AND owner_id IS NOT NULL;

-- name: SessionIDsForIssueOwners :many
SELECT id
FROM session
WHERE owner_type = 'issue'
  AND owner_id IN (SELECT jsonb_array_elements_text(sqlc.arg('issue_ids_json')::jsonb));

-- name: SessionListByOwner :many
SELECT id, controller, role, name, profile, runtime, brief, cwd,
       policy, bindings, hired_at, runs, last_run, spent,
       tool_connections, machine, phase, departed,
       title, model, effort, permission_mode, agent_session, run,
       mode, owner_type, owner_id
FROM session
WHERE owner_type = $1 AND owner_id = $2 AND departed = FALSE
ORDER BY hired_at DESC;

-- name: SessionGetConfig :one
SELECT title, model, effort, permission_mode
FROM session
WHERE id = $1
LIMIT 1;

-- name: SessionListConfigs :many
SELECT id, title, model, effort, permission_mode
FROM session;

-- name: SessionPutConfig :exec
UPDATE session
SET title = $1, model = $2, effort = $3, permission_mode = $4
WHERE id = $5;

-- name: SessionListExtras :many
SELECT id, agent_session, run
FROM session
WHERE agent_session IS NOT NULL OR run IS NOT NULL;

-- name: SessionGetExtra :one
SELECT agent_session, run
FROM session
WHERE id = $1
LIMIT 1;

-- name: SessionPutExtra :exec
UPDATE session
SET agent_session = $1, run = $2
WHERE id = $3;

-- name: SessionRemoveExtra :exec
UPDATE session
SET agent_session = NULL, run = NULL
WHERE id = $1;

-- name: SessionClearRun :exec
UPDATE session
SET run = NULL
WHERE id = $1 AND run = $2;

-- name: SessionHasActiveRun :one
SELECT 1
FROM session
WHERE id = $1 AND run = $2 AND agent_session = $3
LIMIT 1;

-- name: SessionListActiveIDs :many
SELECT id
FROM session
WHERE departed = FALSE;

-- name: SessionListDepartedHiredAt :many
SELECT id, hired_at
FROM session
WHERE departed = TRUE;

-- name: SessionListAllDepartedHiredAt :many
SELECT id, departed, hired_at
FROM session;

-- Session run queries

-- name: SessionLatestSubagentsOne :one
SELECT subagent_summary
FROM session_run
WHERE session = $1
ORDER BY started_at DESC, LENGTH(id) DESC, id DESC
LIMIT 1;

-- name: SessionLatestSubagentsBatch :many
WITH ranked AS (
    SELECT session, subagent_summary,
           ROW_NUMBER() OVER (PARTITION BY session ORDER BY started_at DESC, LENGTH(id) DESC, id DESC) AS rn
    FROM session_run
    WHERE session IN (SELECT jsonb_array_elements_text(sqlc.arg('session_ids_json')::jsonb))
)
SELECT session, subagent_summary
FROM ranked
WHERE rn = 1 AND subagent_summary IS NOT NULL;

-- name: SessionPutSubagents :exec
UPDATE session_run
SET subagent_summary = $1
WHERE id = $2;

-- name: SessionGetRun :one
SELECT id, session, triggered_by, heard, started_at, ended_at,
       outcome, summary, spent, subagent_summary, needs_reconciliation, fix, pgid
FROM session_run
WHERE id = $1
LIMIT 1;

-- name: SessionListRunsForSessions :many
SELECT id, session, triggered_by, heard, started_at, ended_at,
       outcome, summary, spent, subagent_summary, needs_reconciliation, fix, pgid
FROM session_run
WHERE session IN (SELECT jsonb_array_elements_text(sqlc.arg('session_ids_json')::jsonb));

-- name: SessionUpsertRun :exec
INSERT INTO session_run (
    id, session, triggered_by, heard, started_at, ended_at,
    outcome, summary, spent, needs_reconciliation, fix
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
ON CONFLICT (id) DO UPDATE
SET session = EXCLUDED.session,
    triggered_by = EXCLUDED.triggered_by,
    heard = EXCLUDED.heard,
    started_at = EXCLUDED.started_at,
    ended_at = EXCLUDED.ended_at,
    outcome = EXCLUDED.outcome,
    summary = EXCLUDED.summary,
    spent = EXCLUDED.spent,
    needs_reconciliation = EXCLUDED.needs_reconciliation,
    fix = EXCLUDED.fix,
    pgid = CASE WHEN EXCLUDED.ended_at IS NOT NULL THEN NULL ELSE session_run.pgid END;

-- name: SessionSetRunPgid :exec
UPDATE session_run
SET pgid = $1
WHERE id = $2;

-- name: SessionListActiveRunPgids :many
SELECT id, pgid
FROM session_run
WHERE pgid IS NOT NULL;

-- name: SessionListRunTimestampsForSessions :many
SELECT session, ended_at, started_at
FROM session_run
WHERE session IN (SELECT jsonb_array_elements_text(sqlc.arg('session_ids_json')::jsonb));

-- Session event queries

-- name: SessionUpsertEvent :exec
INSERT INTO session_event (session_id, seq, run_id, event_type, payload)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (session_id, seq) DO UPDATE
SET run_id = COALESCE(EXCLUDED.run_id, session_event.run_id),
    event_type = EXCLUDED.event_type,
    payload = EXCLUDED.payload;

-- name: SessionDeleteEvents :exec
DELETE FROM session_event
WHERE session_id = $1;

-- name: SessionMaxEventSeq :one
SELECT COALESCE(MAX(seq), -1)::BIGINT AS max_seq
FROM session_event
WHERE session_id = $1;

-- name: SessionListEventsTail :many
SELECT payload
FROM session_event
WHERE session_id = $1
ORDER BY seq DESC
LIMIT $2;

-- name: SessionListEventsTailByRun :many
SELECT payload
FROM session_event
WHERE session_id = $1 AND run_id = $2
ORDER BY seq DESC
LIMIT $3;

-- name: SessionListEventsBefore :many
SELECT payload
FROM session_event
WHERE session_id = $1 AND seq < $2
ORDER BY seq DESC
LIMIT $3;

-- name: SessionListEventsBeforeByRun :many
SELECT payload
FROM session_event
WHERE session_id = $1 AND run_id = $2 AND seq < $3
ORDER BY seq DESC
LIMIT $4;

-- name: SessionListEventsAfter :many
SELECT payload
FROM session_event
WHERE session_id = $1 AND seq > $2
ORDER BY seq ASC
LIMIT $3;

-- name: SessionListEventsAfterByRun :many
SELECT payload
FROM session_event
WHERE session_id = $1 AND run_id = $2 AND seq > $3
ORDER BY seq ASC
LIMIT $4;

-- name: SessionListRecentRunSpans :many
SELECT run_id, MIN(seq)::BIGINT AS min_seq, MAX(seq)::BIGINT AS max_seq
FROM session_event
WHERE session_id = $1 AND run_id IS NOT NULL AND run_id != ''
GROUP BY run_id
ORDER BY MAX(seq) DESC
LIMIT $2;

-- name: SessionListRecentRunSpansBefore :many
SELECT run_id, MIN(seq)::BIGINT AS min_seq, MAX(seq)::BIGINT AS max_seq
FROM session_event
WHERE session_id = $1 AND seq < $2 AND run_id IS NOT NULL AND run_id != ''
GROUP BY run_id
ORDER BY MAX(seq) DESC
LIMIT $3;

-- name: SessionListEventsFromSeqDesc :many
SELECT payload
FROM session_event
WHERE session_id = $1 AND seq >= $2
ORDER BY seq DESC
LIMIT $3;

-- name: SessionListEventsRangeDesc :many
SELECT payload
FROM session_event
WHERE session_id = $1 AND seq >= $2 AND seq < $3
ORDER BY seq DESC
LIMIT $4;

-- name: SessionHasOlderEvent :one
SELECT 1
FROM session_event
WHERE session_id = $1 AND seq < $2
LIMIT 1;

-- name: SessionListTelemetryEvents :many
SELECT payload
FROM session_event
WHERE session_id = $1
  AND event_type IN ('llm/usage', 'llm/retry', 'run/error')
ORDER BY seq ASC;

-- name: SessionListTelemetryEventsForSessions :many
SELECT session_id, payload
FROM session_event
WHERE session_id IN (SELECT jsonb_array_elements_text(sqlc.arg('session_ids_json')::jsonb))
  AND event_type IN ('llm/usage', 'llm/retry', 'run/error')
ORDER BY session_id ASC, seq ASC;

-- name: SessionListEventKeysForSessions :many
SELECT session_id, seq
FROM session_event
WHERE session_id IN (SELECT jsonb_array_elements_text(sqlc.arg('session_ids_json')::jsonb))
ORDER BY session_id ASC, seq ASC
LIMIT sqlc.arg('limit');

-- name: SessionDeleteEventsBySeqs :execrows
DELETE FROM session_event
WHERE session_id = sqlc.arg('session_id')
  AND seq IN (SELECT (v)::bigint FROM jsonb_array_elements_text(sqlc.arg('seqs_json')::jsonb) AS v);

-- name: SessionListExcessEventKeys :many
SELECT se.session_id, se.seq
FROM session_event se
WHERE (
    SELECT COUNT(*)
    FROM session_event se2
    WHERE se2.session_id = se.session_id AND se2.seq > se.seq
) >= sqlc.arg('keep_per_session')::bigint
LIMIT sqlc.arg('batch_limit')::bigint;

-- Session inbox (mailbox) queries

-- name: SessionInsertMailboxDoNothing :exec
INSERT INTO session_inbox (
    recipient_kind, recipient_id, idempotency_key, source, channel_id,
    source_message_id, reason, wakes, held_by, payload, status, result,
    created_at, updated_at, locked_until
) VALUES (
    'session', $1, $2, $3, NULL,
    $4, NULL, $5, NULL, $6, 'pending', NULL,
    $7, $8, NULL
)
ON CONFLICT (idempotency_key) DO NOTHING;

-- name: SessionGetMailboxByIdempotencyKey :one
SELECT id, recipient_kind, recipient_id, idempotency_key, source, channel_id, source_message_id,
       reason, wakes, held_by, payload, status, result, created_at, updated_at, locked_until
FROM session_inbox
WHERE idempotency_key = $1
LIMIT 1;

-- name: SessionWithdrawMailbox :execrows
UPDATE session_inbox
SET status = 'withdrawn', updated_at = $1, locked_until = NULL
WHERE idempotency_key = $2 AND status = 'pending';

-- name: SessionWithdrawMailboxByMessage :execrows
UPDATE session_inbox
SET status = 'withdrawn', updated_at = $1, locked_until = NULL
WHERE source_message_id = $2 AND source <> 'channel' AND status = 'pending';

-- name: SessionClaimMailboxByKey :execrows
UPDATE session_inbox
SET status = 'claimed', updated_at = sqlc.arg('at'), locked_until = sqlc.arg('locked_until')
WHERE idempotency_key = sqlc.arg('idempotency_key')
  AND (status = 'pending' OR (status = 'claimed' AND (locked_until IS NULL OR locked_until <= sqlc.arg('at'))));

-- name: SessionClaimNextMailbox :one
UPDATE session_inbox
SET status = 'claimed', updated_at = sqlc.arg('at'), locked_until = sqlc.arg('locked_until')
WHERE id IN (
    SELECT si.id
    FROM session_inbox si
    WHERE si.recipient_kind = 'session'
      AND si.recipient_id = sqlc.arg('recipient_id')
      AND si.source <> 'channel'
      AND (si.status = 'pending' OR (si.status = 'claimed' AND (si.locked_until IS NULL OR si.locked_until <= sqlc.arg('at'))))
    ORDER BY si.id ASC
    LIMIT 1
)
  AND (status = 'pending' OR (status = 'claimed' AND (locked_until IS NULL OR locked_until <= sqlc.arg('at'))))
RETURNING id, recipient_kind, recipient_id, idempotency_key, source, channel_id, source_message_id,
          reason, wakes, held_by, payload, status, result, created_at, updated_at, locked_until;

-- name: SessionSettleMailbox :exec
UPDATE session_inbox
SET status = $1, result = $2, updated_at = $3, locked_until = NULL
WHERE id = $4;

-- name: SessionListMailbox :many
SELECT id, recipient_kind, recipient_id, idempotency_key, source, channel_id, source_message_id,
       reason, wakes, held_by, payload, status, result, created_at, updated_at, locked_until
FROM session_inbox
WHERE recipient_kind = 'session' AND recipient_id = $1 AND source <> 'channel'
ORDER BY id ASC;

-- name: SessionDrainPassiveContext :many
UPDATE session_inbox
SET status = 'done', updated_at = $1
WHERE recipient_kind = 'session'
  AND recipient_id = $2
  AND source = 'passive_context'
  AND status = 'pending'
RETURNING id, recipient_kind, recipient_id, idempotency_key, source, channel_id, source_message_id,
          reason, wakes, held_by, payload, status, result, created_at, updated_at, locked_until;

-- name: SessionHasPendingIssueComments :one
SELECT 1
FROM session_inbox
WHERE recipient_kind = 'session'
  AND recipient_id = $1
  AND source = 'issue_comment'
  AND status = 'pending'
LIMIT 1;

-- name: SessionClaimPendingIssueComments :many
UPDATE session_inbox
SET status = 'claimed', updated_at = sqlc.arg('at'), locked_until = sqlc.arg('locked_until')
WHERE recipient_kind = 'session'
  AND recipient_id = sqlc.arg('recipient_id')
  AND source = 'issue_comment'
  AND (status = 'pending' OR (status = 'claimed' AND (locked_until IS NULL OR locked_until <= sqlc.arg('at'))))
RETURNING id, recipient_kind, recipient_id, idempotency_key, source, channel_id, source_message_id,
          reason, wakes, held_by, payload, status, result, created_at, updated_at, locked_until;

-- name: SessionRequeueClaimedMailboxes :exec
UPDATE session_inbox
SET status = 'pending', updated_at = sqlc.arg('at'), locked_until = NULL
WHERE id IN (SELECT (v)::bigint FROM jsonb_array_elements_text(sqlc.arg('ids_json')::jsonb) AS v)
  AND status = 'claimed';

-- name: SessionRecoverClaimedMailboxes :execrows
UPDATE session_inbox
SET status = 'pending', updated_at = $1, locked_until = NULL
WHERE status = 'claimed';

-- name: SessionListPrunableSettledInboxIDs :many
SELECT id
FROM session_inbox
WHERE status NOT IN ('pending', 'claimed')
  AND updated_at < $1
ORDER BY updated_at ASC, id ASC
LIMIT $2;

-- name: SessionDeleteInboxByIDs :execrows
DELETE FROM session_inbox
WHERE id IN (SELECT (v)::bigint FROM jsonb_array_elements_text(sqlc.arg('ids_json')::jsonb) AS v);
