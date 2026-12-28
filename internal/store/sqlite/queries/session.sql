-- Session queries

-- name: SessionListActive :many
SELECT id, controller, role, name, profile, runtime, brief, cwd,
       policy, bindings, hired_at, runs, last_run, spent,
       tool_connections, machine, phase, departed,
       title, model, effort, agent_session, run,
       mode, owner_type, owner_id, user_questions, permission_mode, crew_state, archived_at,
       pending_action, pending_request_id
FROM session
WHERE departed = FALSE
ORDER BY hired_at ASC, id ASC;

-- name: SessionGetByDeparted :one
SELECT id, controller, role, name, profile, runtime, brief, cwd,
       policy, bindings, hired_at, runs, last_run, spent,
       tool_connections, machine, phase, departed,
       title, model, effort, agent_session, run,
       mode, owner_type, owner_id, user_questions, permission_mode, crew_state, archived_at,
       pending_action, pending_request_id
FROM session
WHERE departed = ? AND id = ?
LIMIT 1;

-- name: SessionGetManyByDeparted :many
SELECT id, controller, role, name, profile, runtime, brief, cwd,
       policy, bindings, hired_at, runs, last_run, spent,
       tool_connections, machine, phase, departed,
       title, model, effort, agent_session, run,
       mode, owner_type, owner_id, user_questions, permission_mode, crew_state, archived_at,
       pending_action, pending_request_id
FROM session
WHERE departed = sqlc.arg('departed')
  AND id IN (sqlc.slice('ids'));

-- name: SessionExists :one
SELECT 1
FROM session
WHERE id = ?
LIMIT 1;

-- name: SessionUpsert :exec
INSERT INTO session (
    id, controller, role, name, profile, runtime, brief, cwd,
    policy, bindings, hired_at, runs, last_run, spent,
    tool_connections, machine, phase, departed,
    mode, owner_type, owner_id, archived_at, pending_action, pending_request_id
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?,
    ?, ?, ?, ?, ?, ?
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
    archived_at = EXCLUDED.archived_at,
    pending_action = EXCLUDED.pending_action,
    pending_request_id = EXCLUDED.pending_request_id;

-- name: SessionUpsertWithOwner :exec
INSERT INTO session (
    id, controller, role, name, profile, runtime, brief, cwd,
    policy, bindings, hired_at, runs, last_run, spent,
    tool_connections, machine, phase, departed,
    mode, owner_type, owner_id, archived_at, pending_action, pending_request_id
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?,
    ?, ?, ?, ?, ?, ?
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
    owner_id = EXCLUDED.owner_id,
    archived_at = EXCLUDED.archived_at,
    pending_action = EXCLUDED.pending_action,
    pending_request_id = EXCLUDED.pending_request_id;

-- name: SessionSetArchived :exec
UPDATE session
SET archived_at = ?
WHERE id = ?;

-- name: SessionSetPendingAction :exec
UPDATE session
SET pending_action = ?, pending_request_id = ?
WHERE id = ?;

-- name: SessionSetOwner :exec
UPDATE session
SET owner_type = ?, owner_id = ?
WHERE id = ?;

-- name: SessionGetOwner :one
SELECT owner_type, owner_id
FROM session
WHERE id = ?
LIMIT 1;

-- name: SessionIDsForIssueOwners :many
SELECT id
FROM session
WHERE owner_type = 'issue'
  AND owner_id IN (sqlc.slice('issue_ids'));

-- name: SessionListByOwner :many
SELECT id, controller, role, name, profile, runtime, brief, cwd,
       policy, bindings, hired_at, runs, last_run, spent,
       tool_connections, machine, phase, departed,
       title, model, effort, agent_session, run,
       mode, owner_type, owner_id, user_questions, permission_mode, crew_state, archived_at,
       pending_action, pending_request_id
FROM session
WHERE owner_type = ? AND owner_id = ? AND departed = FALSE
ORDER BY hired_at DESC;

-- name: SessionGetCrewState :one
SELECT crew_state
FROM session
WHERE id = ?
LIMIT 1;

-- name: SessionPutCrewState :exec
UPDATE session
SET crew_state = ?
WHERE id = ?;

-- name: SessionGetConfig :one
SELECT title, model, effort, permission_mode, user_questions
FROM session
WHERE id = ?
LIMIT 1;

-- name: SessionListConfigs :many
SELECT id, title, model, effort, permission_mode, user_questions
FROM session;

-- name: SessionPutConfig :exec
UPDATE session
SET title = ?, model = ?, effort = ?, permission_mode = ?, user_questions = ?
WHERE id = ?;

-- name: SessionGetExtra :one
SELECT agent_session, run
FROM session
WHERE id = ?
LIMIT 1;

-- name: SessionPutExtra :exec
UPDATE session
SET agent_session = ?, run = ?
WHERE id = ?;

-- name: SessionRemoveExtra :exec
UPDATE session
SET agent_session = NULL, run = NULL
WHERE id = ?;

-- name: SessionListDepartedHiredAt :many
SELECT id, hired_at
FROM session
WHERE departed = TRUE;

-- Session event queries

-- name: SessionHasSendKey :one
SELECT EXISTS (
    SELECT 1 FROM session_event
    WHERE session_id = sqlc.arg(session_id)
      AND event_type = 'user/message'
      AND json_extract(payload, '$.sendKey') = CAST(sqlc.arg(send_key) AS TEXT)
);

-- name: SessionUpsertEvent :exec
INSERT INTO session_event (session_id, seq, run_id, event_type, payload)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT (session_id, seq) DO UPDATE
SET run_id = COALESCE(EXCLUDED.run_id, session_event.run_id),
    event_type = EXCLUDED.event_type,
    payload = EXCLUDED.payload;

-- name: SessionMaxEventSeq :one
SELECT CAST(COALESCE(MAX(seq), -1) AS INTEGER) AS max_seq
FROM session_event
WHERE session_id = ?;

-- name: SessionListEventsTail :many
SELECT payload
FROM session_event
WHERE session_id = ?
ORDER BY seq DESC
LIMIT ?;

-- name: SessionListEventsTailByRun :many
SELECT payload
FROM session_event
WHERE session_id = ? AND run_id = ?
ORDER BY seq DESC
LIMIT ?;

-- name: SessionListEventsBefore :many
SELECT payload
FROM session_event
WHERE session_id = ? AND seq < ?
ORDER BY seq DESC
LIMIT ?;

-- name: SessionListEventsBeforeByRun :many
SELECT payload
FROM session_event
WHERE session_id = ? AND run_id = ? AND seq < ?
ORDER BY seq DESC
LIMIT ?;

-- name: SessionListEventsAfter :many
SELECT payload
FROM session_event
WHERE session_id = ? AND seq > ?
ORDER BY seq ASC
LIMIT ?;

-- name: SessionListEventsAfterByRun :many
SELECT payload
FROM session_event
WHERE session_id = ? AND run_id = ? AND seq > ?
ORDER BY seq ASC
LIMIT ?;

-- name: SessionListRecentRunSpans :many
SELECT run_id, CAST(MIN(seq) AS INTEGER) AS min_seq, CAST(MAX(seq) AS INTEGER) AS max_seq
FROM session_event
WHERE session_id = ? AND run_id IS NOT NULL AND run_id != ''
GROUP BY run_id
ORDER BY MAX(seq) DESC
LIMIT ?;

-- name: SessionListRecentRunSpansBefore :many
SELECT run_id, CAST(MIN(seq) AS INTEGER) AS min_seq, CAST(MAX(seq) AS INTEGER) AS max_seq
FROM session_event
WHERE session_id = ? AND seq < ? AND run_id IS NOT NULL AND run_id != ''
GROUP BY run_id
ORDER BY MAX(seq) DESC
LIMIT ?;

-- name: SessionListEventsFromSeqDesc :many
SELECT payload
FROM session_event
WHERE session_id = ? AND seq >= ?
ORDER BY seq DESC
LIMIT ?;

-- name: SessionListEventsRangeDesc :many
SELECT payload
FROM session_event
WHERE session_id = ? AND seq >= ? AND seq < ?
ORDER BY seq DESC
LIMIT ?;

-- name: SessionHasOlderEvent :one
SELECT 1
FROM session_event
WHERE session_id = ? AND seq < ?
LIMIT 1;

-- name: SessionListEventKeysForSessions :many
SELECT session_id, seq
FROM session_event
WHERE session_id IN (sqlc.slice('session_ids'))
ORDER BY session_id ASC, seq ASC
LIMIT sqlc.arg('limit');

-- name: SessionDeleteEventsBySeqs :execrows
DELETE FROM session_event
WHERE session_id = sqlc.arg('session_id')
  AND seq IN (sqlc.slice('seqs'));

-- name: SessionListExcessEventKeys :many
SELECT se.session_id, se.seq
FROM session_event se
WHERE (
    SELECT COUNT(*)
    FROM session_event se2
    WHERE se2.session_id = se.session_id AND se2.seq > se.seq
) >= CAST(sqlc.arg('keep_per_session') AS INTEGER)
LIMIT CAST(sqlc.arg('batch_limit') AS INTEGER);
