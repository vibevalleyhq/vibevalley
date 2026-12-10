-- name: CronList :many
SELECT id, name, body, channel_id, agent, repo, issue_id, spec, tz, enabled, created_at, last_run, set_by, pending, revision
FROM cron
ORDER BY id ASC;

-- name: CronGet :one
SELECT id, name, body, channel_id, agent, repo, issue_id, spec, tz, enabled, created_at, last_run, set_by, pending, revision
FROM cron
WHERE id = $1
LIMIT 1;

-- name: CronExists :one
SELECT 1
FROM cron
WHERE id = $1
LIMIT 1;

-- name: CronIssueOfCron :one
SELECT issue_id
FROM cron
WHERE id = $1
LIMIT 1;

-- name: CronOfIssue :one
SELECT id
FROM cron
WHERE issue_id = $1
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
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, 1)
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
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, 1);

-- name: CronUpdateCAS :one
UPDATE cron
SET name = $1,
    body = $2,
    channel_id = $3,
    agent = $4,
    repo = $5,
    issue_id = $6,
    spec = $7,
    tz = $8,
    enabled = $9,
    created_at = $10,
    last_run = $11,
    set_by = $12,
    pending = $13,
    revision = revision + 1
WHERE id = $14 AND revision = $15
RETURNING revision;

-- name: CronClearIssueOther :exec
UPDATE cron
SET issue_id = NULL
WHERE issue_id = $1 AND id <> $2;

-- name: CronSetIssue :exec
UPDATE cron
SET issue_id = $1
WHERE id = $2;

-- name: CronDelete :exec
DELETE FROM cron
WHERE id = $1;
