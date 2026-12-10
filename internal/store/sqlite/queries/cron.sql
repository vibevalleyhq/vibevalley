-- name: CronList :many
SELECT id, name, body, channel_id, agent, repo, issue_id, spec, tz, enabled, created_at, last_run, set_by, pending, revision
FROM cron
ORDER BY id ASC;

-- name: CronGet :one
SELECT id, name, body, channel_id, agent, repo, issue_id, spec, tz, enabled, created_at, last_run, set_by, pending, revision
FROM cron
WHERE id = ?
LIMIT 1;

-- name: CronExists :one
SELECT 1
FROM cron
WHERE id = ?
LIMIT 1;

-- name: CronIssueOfCron :one
SELECT issue_id
FROM cron
WHERE id = ?
LIMIT 1;

-- name: CronOfIssue :one
SELECT id
FROM cron
WHERE issue_id = ?
LIMIT 1;

-- name: CronByIssueMap :many
SELECT id, issue_id
FROM cron
WHERE issue_id IS NOT NULL;

-- name: CronUpsert :exec
INSERT INTO cron (
    id, name, body, channel_id, agent, repo, issue_id,
    spec, tz, enabled, created_at, last_run, set_by, pending, revision
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1)
ON CONFLICT (id) DO UPDATE SET
    name = EXCLUDED.name,
    body = EXCLUDED.body,
    channel_id = EXCLUDED.channel_id,
    agent = EXCLUDED.agent,
    repo = EXCLUDED.repo,
    issue_id = EXCLUDED.issue_id,
    spec = EXCLUDED.spec,
    tz = EXCLUDED.tz,
    enabled = EXCLUDED.enabled,
    last_run = EXCLUDED.last_run,
    set_by = EXCLUDED.set_by,
    pending = EXCLUDED.pending,
    revision = cron.revision + 1;

-- name: CronInsert :exec
INSERT INTO cron (
    id, name, body, channel_id, agent, repo, issue_id,
    spec, tz, enabled, created_at, last_run, set_by, pending, revision
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1);

-- name: CronUpdateCAS :one
UPDATE cron
SET name = ?,
    body = ?,
    channel_id = ?,
    agent = ?,
    repo = ?,
    issue_id = ?,
    spec = ?,
    tz = ?,
    enabled = ?,
    created_at = ?,
    last_run = ?,
    set_by = ?,
    pending = ?,
    revision = revision + 1
WHERE id = ? AND revision = ?
RETURNING revision;

-- name: CronClearIssueOther :exec
UPDATE cron
SET issue_id = NULL
WHERE issue_id = ? AND id <> ?;

-- name: CronSetIssue :exec
UPDATE cron
SET issue_id = ?
WHERE id = ?;

-- name: CronDelete :exec
DELETE FROM cron
WHERE id = ?;
