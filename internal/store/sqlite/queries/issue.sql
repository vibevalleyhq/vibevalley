-- Issue queries (SQLite)

-- name: IssueListNoteSeqByIDs :many
SELECT id, seq
FROM note
WHERE id IN (sqlc.slice('ids'));

-- name: IssueInsertBodyNote :exec
INSERT INTO note (
    id, title, note_type, parent_id, sort_order, in_tree, preview_json,
    by_id, by_name, version, seq, human_touched_paths, created_at, updated_at
) VALUES (
    ?, ?, ?, NULL, 0, FALSE, ?,
    'user:self', 'User', 0, 0, ?, ?, ?
);

-- name: IssueUpdateUntouchedBodyNote :exec
UPDATE note
SET title = ?, preview_json = ?
WHERE id = ? AND seq = 0;

-- name: IssueGetByID :one
SELECT
    i.id, i.number, i.title, i.repo, i.machine_id, i.priority, i.status, i.rank, i.deliver, i.parent,
    i.created_at, i.queued_at, i.closed_at, i.reviewed_at, i.canceled, i.delivered,
    i.mandate, i.constraints, i.conflict, i.last_run, i.answer, i.delivery_evidence,
    i.blocked_by, i.findings, i.questions, i.assignments, i.attachments, i.tags_json,
    i.start_at, i.due_at, i.owner, i.body_note_id, i.auto_review, i.refining,
    i.acceptance_note_id, i.acceptance, i.revision,
    n.preview_json AS note_preview
FROM issue AS i
LEFT JOIN note AS n ON n.id = i.body_note_id
WHERE i.id = ?
LIMIT 1;

-- name: IssueGetByNumber :one
SELECT
    i.id, i.number, i.title, i.repo, i.machine_id, i.priority, i.status, i.rank, i.deliver, i.parent,
    i.created_at, i.queued_at, i.closed_at, i.reviewed_at, i.canceled, i.delivered,
    i.mandate, i.constraints, i.conflict, i.last_run, i.answer, i.delivery_evidence,
    i.blocked_by, i.findings, i.questions, i.assignments, i.attachments, i.tags_json,
    i.start_at, i.due_at, i.owner, i.body_note_id, i.auto_review, i.refining,
    i.acceptance_note_id, i.acceptance, i.revision,
    n.preview_json AS note_preview
FROM issue AS i
LEFT JOIN note AS n ON n.id = i.body_note_id
WHERE i.number = ?
LIMIT 1;

-- name: IssueListAll :many
SELECT
    i.id, i.number, i.title, i.repo, i.machine_id, i.priority, i.status, i.rank, i.deliver, i.parent,
    i.created_at, i.queued_at, i.closed_at, i.reviewed_at, i.canceled, i.delivered,
    i.mandate, i.constraints, i.conflict, i.last_run, i.answer, i.delivery_evidence,
    i.blocked_by, i.findings, i.questions, i.assignments, i.attachments, i.tags_json,
    i.start_at, i.due_at, i.owner, i.body_note_id, i.auto_review, i.refining,
    i.acceptance_note_id, i.acceptance, i.revision,
    n.preview_json AS note_preview
FROM issue AS i
LEFT JOIN note AS n ON n.id = i.body_note_id
ORDER BY i.number ASC;

-- name: IssueListOpen :many
SELECT
    i.id, i.number, i.title, i.repo, i.machine_id, i.priority, i.status, i.rank, i.deliver, i.parent,
    i.created_at, i.queued_at, i.closed_at, i.reviewed_at, i.canceled, i.delivered,
    i.mandate, i.constraints, i.conflict, i.last_run, i.answer, i.delivery_evidence,
    i.blocked_by, i.findings, i.questions, i.assignments, i.attachments, i.tags_json,
    i.start_at, i.due_at, i.owner, i.body_note_id, i.auto_review, i.refining,
    i.acceptance_note_id, i.acceptance, i.revision,
    n.preview_json AS note_preview
FROM issue AS i
LEFT JOIN note AS n ON n.id = i.body_note_id
WHERE i.closed_at IS NULL
ORDER BY i.number ASC;

-- name: IssueListFiltered :many
SELECT
    i.id, i.number, i.title, i.repo, i.machine_id, i.priority, i.status, i.rank, i.deliver, i.parent,
    i.created_at, i.queued_at, i.closed_at, i.reviewed_at, i.canceled, i.delivered,
    i.mandate, i.constraints, i.conflict, i.last_run, i.answer, i.delivery_evidence,
    i.blocked_by, i.findings, i.questions, i.assignments, i.attachments, i.tags_json,
    i.start_at, i.due_at, i.owner, i.body_note_id, i.auto_review, i.refining,
    i.acceptance_note_id, i.acceptance, i.revision,
    n.preview_json AS note_preview
FROM issue AS i
LEFT JOIN note AS n ON n.id = i.body_note_id
WHERE (sqlc.arg('include_closed') <> 0 OR (i.closed_at IS NULL AND i.status NOT IN ('done', 'canceled')))
  AND (sqlc.arg('has_status') = 0 OR i.status = sqlc.arg('status'))
  AND (sqlc.arg('has_repo') = 0 OR i.repo = sqlc.arg('repo'))
  AND (sqlc.arg('has_tag') = 0 OR INSTR(i.tags_json, sqlc.arg('tag_token')) > 0)
  AND (sqlc.arg('has_text') = 0 OR (
      INSTR(LOWER(i.title), sqlc.arg('text_lower')) > 0
      OR INSTR(LOWER(
          CASE json_extract(n.preview_json, '$._tag')
              WHEN 'doc' THEN COALESCE(NULLIF(json_extract(n.preview_json, '$.excerpt'), ''), json_extract(n.preview_json, '$.heading'), '')
              WHEN 'media' THEN COALESCE(json_extract(n.preview_json, '$.caption'), '')
              ELSE ''
          END
      ), sqlc.arg('text_lower')) > 0
  ))
ORDER BY i.created_at DESC, i.id DESC
LIMIT sqlc.arg('limit_n');

-- name: IssueListClosedTopLevel :many
SELECT
    i.id, i.number, i.title, i.repo, i.machine_id, i.priority, i.status, i.rank, i.deliver, i.parent,
    i.created_at, i.queued_at, i.closed_at, i.reviewed_at, i.canceled, i.delivered,
    i.mandate, i.constraints, i.conflict, i.last_run, i.answer, i.delivery_evidence,
    i.blocked_by, i.findings, i.questions, i.assignments, i.attachments, i.tags_json,
    i.start_at, i.due_at, i.owner, i.body_note_id, i.auto_review, i.refining,
    i.acceptance_note_id, i.acceptance, i.revision,
    n.preview_json AS note_preview
FROM issue AS i
LEFT JOIN note AS n ON n.id = i.body_note_id
WHERE i.parent IS NULL AND i.closed_at IS NOT NULL
ORDER BY i.closed_at DESC, i.number DESC
LIMIT ?;

-- name: IssueListClosedByParents :many
SELECT
    i.id, i.number, i.title, i.repo, i.machine_id, i.priority, i.status, i.rank, i.deliver, i.parent,
    i.created_at, i.queued_at, i.closed_at, i.reviewed_at, i.canceled, i.delivered,
    i.mandate, i.constraints, i.conflict, i.last_run, i.answer, i.delivery_evidence,
    i.blocked_by, i.findings, i.questions, i.assignments, i.attachments, i.tags_json,
    i.start_at, i.due_at, i.owner, i.body_note_id, i.auto_review, i.refining,
    i.acceptance_note_id, i.acceptance, i.revision,
    n.preview_json AS note_preview
FROM issue AS i
LEFT JOIN note AS n ON n.id = i.body_note_id
WHERE i.parent IN (sqlc.slice('parents')) AND i.closed_at IS NOT NULL;

-- name: IssueListByIDs :many
SELECT
    i.id, i.number, i.title, i.repo, i.machine_id, i.priority, i.status, i.rank, i.deliver, i.parent,
    i.created_at, i.queued_at, i.closed_at, i.reviewed_at, i.canceled, i.delivered,
    i.mandate, i.constraints, i.conflict, i.last_run, i.answer, i.delivery_evidence,
    i.blocked_by, i.findings, i.questions, i.assignments, i.attachments, i.tags_json,
    i.start_at, i.due_at, i.owner, i.body_note_id, i.auto_review, i.refining,
    i.acceptance_note_id, i.acceptance, i.revision,
    n.preview_json AS note_preview
FROM issue AS i
LEFT JOIN note AS n ON n.id = i.body_note_id
WHERE i.id IN (sqlc.slice('ids'));

-- name: IssueListByParents :many
SELECT
    i.id, i.number, i.title, i.repo, i.machine_id, i.priority, i.status, i.rank, i.deliver, i.parent,
    i.created_at, i.queued_at, i.closed_at, i.reviewed_at, i.canceled, i.delivered,
    i.mandate, i.constraints, i.conflict, i.last_run, i.answer, i.delivery_evidence,
    i.blocked_by, i.findings, i.questions, i.assignments, i.attachments, i.tags_json,
    i.start_at, i.due_at, i.owner, i.body_note_id, i.auto_review, i.refining,
    i.acceptance_note_id, i.acceptance, i.revision,
    n.preview_json AS note_preview
FROM issue AS i
LEFT JOIN note AS n ON n.id = i.body_note_id
WHERE i.parent IN (sqlc.slice('parents'))
ORDER BY i.number ASC;

-- name: IssueFindByBodyNoteID :one
SELECT
    i.id, i.number, i.title, i.repo, i.machine_id, i.priority, i.status, i.rank, i.deliver, i.parent,
    i.created_at, i.queued_at, i.closed_at, i.reviewed_at, i.canceled, i.delivered,
    i.mandate, i.constraints, i.conflict, i.last_run, i.answer, i.delivery_evidence,
    i.blocked_by, i.findings, i.questions, i.assignments, i.attachments, i.tags_json,
    i.start_at, i.due_at, i.owner, i.body_note_id, i.auto_review, i.refining,
    i.acceptance_note_id, i.acceptance, i.revision,
    n.preview_json AS note_preview
FROM issue AS i
LEFT JOIN note AS n ON n.id = i.body_note_id
WHERE i.body_note_id = ?
LIMIT 1;

-- name: IssueFindByAcceptanceNoteID :one
SELECT
    i.id, i.number, i.title, i.repo, i.machine_id, i.priority, i.status, i.rank, i.deliver, i.parent,
    i.created_at, i.queued_at, i.closed_at, i.reviewed_at, i.canceled, i.delivered,
    i.mandate, i.constraints, i.conflict, i.last_run, i.answer, i.delivery_evidence,
    i.blocked_by, i.findings, i.questions, i.assignments, i.attachments, i.tags_json,
    i.start_at, i.due_at, i.owner, i.body_note_id, i.auto_review, i.refining,
    i.acceptance_note_id, i.acceptance, i.revision,
    n.preview_json AS note_preview
FROM issue AS i
LEFT JOIN note AS n ON n.id = i.body_note_id
WHERE i.acceptance_note_id = ?
LIMIT 1;

-- name: IssueUpsert :exec
INSERT INTO issue (
    id, number, title, repo, machine_id, priority, status, rank, deliver, parent,
    created_at, queued_at, closed_at, reviewed_at, canceled, delivered,
    mandate, constraints, conflict, last_run, answer, delivery_evidence,
    blocked_by, findings, questions, assignments, attachments, tags_json,
    start_at, due_at, owner, body_note_id, refining, acceptance_note_id, acceptance,
    revision
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?, ?, ?,
    1
)
ON CONFLICT (id) DO UPDATE SET
    number = EXCLUDED.number,
    title = EXCLUDED.title,
    repo = EXCLUDED.repo,
    machine_id = EXCLUDED.machine_id,
    priority = EXCLUDED.priority,
    status = EXCLUDED.status,
    rank = EXCLUDED.rank,
    deliver = EXCLUDED.deliver,
    parent = EXCLUDED.parent,
    created_at = EXCLUDED.created_at,
    queued_at = EXCLUDED.queued_at,
    closed_at = EXCLUDED.closed_at,
    reviewed_at = EXCLUDED.reviewed_at,
    canceled = EXCLUDED.canceled,
    delivered = EXCLUDED.delivered,
    mandate = EXCLUDED.mandate,
    constraints = EXCLUDED.constraints,
    conflict = EXCLUDED.conflict,
    last_run = EXCLUDED.last_run,
    answer = EXCLUDED.answer,
    delivery_evidence = EXCLUDED.delivery_evidence,
    blocked_by = EXCLUDED.blocked_by,
    findings = EXCLUDED.findings,
    questions = EXCLUDED.questions,
    assignments = EXCLUDED.assignments,
    attachments = EXCLUDED.attachments,
    tags_json = EXCLUDED.tags_json,
    start_at = EXCLUDED.start_at,
    due_at = EXCLUDED.due_at,
    owner = EXCLUDED.owner,
    body_note_id = EXCLUDED.body_note_id,
    refining = EXCLUDED.refining,
    acceptance_note_id = EXCLUDED.acceptance_note_id,
    acceptance = EXCLUDED.acceptance,
    revision = issue.revision + 1;

-- name: IssueUpdateChecked :one
UPDATE issue
SET
    number = ?,
    title = ?,
    repo = ?,
    machine_id = ?,
    priority = ?,
    status = ?,
    rank = ?,
    deliver = ?,
    parent = ?,
    created_at = ?,
    queued_at = ?,
    closed_at = ?,
    reviewed_at = ?,
    canceled = ?,
    delivered = ?,
    mandate = ?,
    constraints = ?,
    conflict = ?,
    last_run = ?,
    answer = ?,
    delivery_evidence = ?,
    blocked_by = ?,
    findings = ?,
    questions = ?,
    assignments = ?,
    attachments = ?,
    tags_json = ?,
    start_at = ?,
    due_at = ?,
    owner = ?,
    body_note_id = ?,
    refining = ?,
    acceptance_note_id = ?,
    acceptance = ?,
    revision = revision + 1
WHERE id = ? AND revision = ?
RETURNING revision;

-- name: IssueResolveIDOrNumber :one
SELECT id
FROM issue
WHERE id = ? OR number = ?
LIMIT 1;

-- name: IssueResolveID :one
SELECT id
FROM issue
WHERE id = ?
LIMIT 1;

-- name: IssueSetAcceptanceProgress :execrows
UPDATE issue
SET acceptance = ?
WHERE acceptance_note_id = ?;

-- name: IssueCountReferencingBodyNote :one
SELECT COUNT(*)
FROM issue
WHERE body_note_id = ?;

-- name: IssueDelete :exec
DELETE FROM issue
WHERE id = ?;

-- name: IssueGetAutoReview :one
SELECT auto_review
FROM issue
WHERE id = ?
LIMIT 1;

-- name: IssueSetAutoReview :exec
UPDATE issue
SET auto_review = ?
WHERE id = ?;

-- Issue comments

-- name: IssueListCommentsLimited :many
SELECT id, issue_id, author, body, mentions, attachments, send_key, created_at, updated_at
FROM issue_comment
WHERE issue_id = sqlc.arg('issue_id')
  AND (sqlc.arg('has_before') = 0 OR created_at < sqlc.arg('before_ts'))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg('limit_n');

-- name: IssueListCommentsAll :many
SELECT id, issue_id, author, body, mentions, attachments, send_key, created_at, updated_at
FROM issue_comment
WHERE issue_id = sqlc.arg('issue_id')
  AND (sqlc.arg('has_before') = 0 OR created_at < sqlc.arg('before_ts'))
ORDER BY created_at ASC, id ASC;

-- name: IssueGetComment :one
SELECT id, issue_id, author, body, mentions, attachments, send_key, created_at, updated_at
FROM issue_comment
WHERE id = ? AND issue_id = ?
LIMIT 1;

-- name: IssueGetCommentBySendKey :one
SELECT id, issue_id, author, body, mentions, attachments, send_key, created_at, updated_at
FROM issue_comment
WHERE issue_id = ? AND send_key = ?
LIMIT 1;

-- name: IssueInsertComment :exec
INSERT INTO issue_comment (
    id, issue_id, author, body, mentions, attachments, send_key, created_at, updated_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, NULL
);

-- name: IssueDeleteComment :execrows
DELETE FROM issue_comment
WHERE id = ? AND issue_id = ?;

-- name: IssueDeleteCommentsForIssue :execrows
DELETE FROM issue_comment
WHERE issue_id = ?;

-- name: IssueCountComments :one
SELECT COUNT(*)
FROM issue_comment
WHERE issue_id = ?;

-- Issue activities

-- name: IssueListActivities :many
SELECT id, issue_id, actor, payload, created_at
FROM issue_activity
WHERE issue_id = ?
ORDER BY created_at ASC, id ASC;

-- name: IssueInsertActivity :exec
INSERT INTO issue_activity (
    id, issue_id, kind, actor, payload, created_at
) VALUES (
    ?, ?, ?, ?, ?, ?
);

-- name: IssueDeleteActivitiesForIssue :execrows
DELETE FROM issue_activity
WHERE issue_id = ?;

-- Fast counts & sequence helpers (issue_fast.go)

-- name: IssueMaxNumber :one
SELECT CAST(COALESCE(MAX(number), 0) AS INTEGER)
FROM issue;

-- name: IssueMaxSeqCounterValue :one
SELECT CAST(COALESCE(MAX(last_number), 0) AS INTEGER)
FROM seq_counter;

-- name: IssueCountTableIssue :one
SELECT COUNT(*) FROM issue;

-- name: IssueCountTableSession :one
SELECT COUNT(*) FROM session;

-- name: IssueCountTableChannel :one
SELECT COUNT(*) FROM channel;

-- name: IssueCountTableNote :one
SELECT COUNT(*) FROM note;

-- name: IssueCountTableMediaJob :one
SELECT COUNT(*) FROM media_job;

-- name: IssueCountByEffectiveStatus :many
SELECT
    CAST(CASE
        WHEN delivered IS NOT NULL THEN 'done'
        WHEN canceled IS NOT NULL OR closed_at IS NOT NULL THEN 'canceled'
        ELSE status
    END AS TEXT) AS effective_status,
    COUNT(*) AS cnt
FROM issue
GROUP BY effective_status;

-- name: IssueRepairDriftedStatus :execrows
UPDATE issue
SET status = CASE
    WHEN delivered IS NOT NULL THEN 'done'
    ELSE 'canceled'
END
WHERE (delivered IS NOT NULL AND status != 'done')
   OR (delivered IS NULL AND (canceled IS NOT NULL OR closed_at IS NOT NULL) AND status != 'canceled');
