-- Issue queries (PostgreSQL)

-- name: IssueListNoteSeqByIDs :many
SELECT id, seq
FROM note
WHERE id IN (SELECT jsonb_array_elements_text(sqlc.arg('ids_json')::jsonb));

-- name: IssueInsertBodyNote :exec
INSERT INTO note (
    id, title, note_type, parent_id, sort_order, in_tree, preview_json,
    by_id, by_name, version, seq, human_touched_paths, created_at, updated_at
) VALUES (
    $1, $2, $3, NULL, 0, FALSE, $4,
    'user:self', 'User', 0, 0, $5, $6, $7
);

-- name: IssueUpdateUntouchedBodyNote :exec
UPDATE note
SET title = $1, preview_json = $2
WHERE id = $3 AND seq = 0;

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
WHERE i.id = $1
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
WHERE i.number = $1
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
LIMIT $1;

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
WHERE i.parent IN (SELECT jsonb_array_elements_text(sqlc.arg('parents_json')::jsonb))
  AND i.closed_at IS NOT NULL;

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
WHERE i.id IN (SELECT jsonb_array_elements_text(sqlc.arg('ids_json')::jsonb));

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
WHERE i.parent IN (SELECT jsonb_array_elements_text(sqlc.arg('parents_json')::jsonb))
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
WHERE i.body_note_id = $1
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
WHERE i.acceptance_note_id = $1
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
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10,
    $11, $12, $13, $14, $15, $16,
    $17, $18, $19, $20, $21, $22,
    $23, $24, $25, $26, $27, $28,
    $29, $30, $31, $32, $33, $34, $35,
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
    number = $1,
    title = $2,
    repo = $3,
    machine_id = $4,
    priority = $5,
    status = $6,
    rank = $7,
    deliver = $8,
    parent = $9,
    created_at = $10,
    queued_at = $11,
    closed_at = $12,
    reviewed_at = $13,
    canceled = $14,
    delivered = $15,
    mandate = $16,
    constraints = $17,
    conflict = $18,
    last_run = $19,
    answer = $20,
    delivery_evidence = $21,
    blocked_by = $22,
    findings = $23,
    questions = $24,
    assignments = $25,
    attachments = $26,
    tags_json = $27,
    start_at = $28,
    due_at = $29,
    owner = $30,
    body_note_id = $31,
    refining = $32,
    acceptance_note_id = $33,
    acceptance = $34,
    revision = revision + 1
WHERE id = $35 AND revision = $36
RETURNING revision;

-- name: IssueExists :one
SELECT 1 FROM issue WHERE id = $1 LIMIT 1;

-- name: IssueResolveIDOrNumber :one
SELECT id
FROM issue
WHERE id = $1 OR number = $2
LIMIT 1;

-- name: IssueResolveID :one
SELECT id
FROM issue
WHERE id = $1
LIMIT 1;

-- name: IssueSetAcceptanceProgress :execrows
UPDATE issue
SET acceptance = $1
WHERE acceptance_note_id = $2;

-- name: IssueCountReferencingBodyNote :one
SELECT COUNT(*)
FROM issue
WHERE body_note_id = $1;

-- name: IssueDelete :exec
DELETE FROM issue
WHERE id = $1;

-- name: IssueGetAutoReview :one
SELECT auto_review
FROM issue
WHERE id = $1
LIMIT 1;

-- name: IssueSetAutoReview :exec
UPDATE issue
SET auto_review = $1
WHERE id = $2;

-- Issue comments

-- name: IssueListCommentsLimited :many
SELECT id, issue_id, author, body, mentions, attachments, send_key, created_at, updated_at
FROM issue_comment
WHERE issue_id = sqlc.arg('issue_id')::text
  AND (NOT sqlc.arg('has_before')::bool OR created_at < sqlc.arg('before_ts')::bigint)
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg('limit_n')::bigint;

-- name: IssueListCommentsAll :many
SELECT id, issue_id, author, body, mentions, attachments, send_key, created_at, updated_at
FROM issue_comment
WHERE issue_id = sqlc.arg('issue_id')::text
  AND (NOT sqlc.arg('has_before')::bool OR created_at < sqlc.arg('before_ts')::bigint)
ORDER BY created_at ASC, id ASC;

-- name: IssueGetComment :one
SELECT id, issue_id, author, body, mentions, attachments, send_key, created_at, updated_at
FROM issue_comment
WHERE id = $1 AND issue_id = $2
LIMIT 1;

-- name: IssueGetCommentBySendKey :one
SELECT id, issue_id, author, body, mentions, attachments, send_key, created_at, updated_at
FROM issue_comment
WHERE issue_id = $1 AND send_key = $2
LIMIT 1;

-- name: IssueInsertComment :exec
INSERT INTO issue_comment (
    id, issue_id, author, body, mentions, attachments, send_key, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, NULL
);

-- name: IssueDeleteComment :execrows
DELETE FROM issue_comment
WHERE id = $1 AND issue_id = $2;

-- name: IssueDeleteCommentsForIssue :execrows
DELETE FROM issue_comment
WHERE issue_id = $1;

-- name: IssueCountComments :one
SELECT COUNT(*)
FROM issue_comment
WHERE issue_id = $1;

-- Issue activities

-- name: IssueListActivities :many
SELECT id, issue_id, actor, payload, created_at
FROM issue_activity
WHERE issue_id = $1
ORDER BY created_at ASC, id ASC;

-- name: IssueInsertActivity :exec
INSERT INTO issue_activity (
    id, issue_id, kind, actor, payload, created_at
) VALUES (
    $1, $2, $3, $4, $5, $6
);

-- name: IssueDeleteActivitiesForIssue :execrows
DELETE FROM issue_activity
WHERE issue_id = $1;

-- Fast counts & sequence helpers (issue_fast.go)

-- name: IssueMaxNumber :one
SELECT COALESCE(MAX(number), 0)::bigint
FROM issue;

-- name: IssueMaxSeqCounterValue :one
SELECT COALESCE(MAX(last_number), 0)::bigint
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
