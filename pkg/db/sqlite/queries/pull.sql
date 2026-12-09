-- name: PullUpsert :one
INSERT INTO pull (
    id, platform, repo, number, url, branch, base, state,
    issue_id, check_fingerprint, check_revision, known_events, created_at, updated_at
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, '', 0, '[]', ?, ?)
ON CONFLICT (repo, number) DO UPDATE SET
    platform = EXCLUDED.platform,
    url = EXCLUDED.url,
    branch = EXCLUDED.branch,
    base = EXCLUDED.base,
    state = EXCLUDED.state,
    updated_at = EXCLUDED.updated_at,
    issue_id = COALESCE(EXCLUDED.issue_id, pull.issue_id),
    known_events = CASE WHEN EXCLUDED.state <> 'open' THEN EXCLUDED.known_events ELSE pull.known_events END
RETURNING id, platform, repo, number, url, branch, base, state, issue_id, check_fingerprint, check_revision, known_events, created_at, updated_at;

-- name: PullSetState :one
UPDATE pull
SET state = sqlc.arg('state'),
    updated_at = sqlc.arg('updated_at'),
    known_events = CASE WHEN sqlc.arg('state') <> 'open' THEN '[]' ELSE known_events END
WHERE id = sqlc.arg('id')
RETURNING id, platform, repo, number, url, branch, base, state, issue_id, check_fingerprint, check_revision, known_events, created_at, updated_at;

-- name: PullObserveChecks :one
UPDATE pull
SET check_fingerprint = ?,
    check_revision = ?,
    updated_at = ?
WHERE id = ?
RETURNING id, platform, repo, number, url, branch, base, state, issue_id, check_fingerprint, check_revision, known_events, created_at, updated_at;

-- name: PullFind :one
SELECT id, platform, repo, number, url, branch, base, state, issue_id, check_fingerprint, check_revision, known_events, created_at, updated_at
FROM pull
WHERE repo = ? AND number = ?
LIMIT 1;

-- name: PullListOpen :many
SELECT id, platform, repo, number, url, branch, base, state, issue_id, check_fingerprint, check_revision, known_events, created_at, updated_at
FROM pull
WHERE state = 'open'
ORDER BY created_at ASC, id ASC;

-- name: PullListByIssue :many
SELECT id, platform, repo, number, url, branch, base, state, issue_id, check_fingerprint, check_revision, known_events, created_at, updated_at
FROM pull
WHERE issue_id = ?;

-- name: PullListByIssueIDs :many
SELECT id, platform, repo, number, url, branch, base, state, issue_id, check_fingerprint, check_revision, known_events, created_at, updated_at
FROM pull
WHERE issue_id IN (sqlc.slice('issue_ids'));

-- name: PullList :many
SELECT id, platform, repo, number, url, branch, base, state, issue_id, check_fingerprint, check_revision, known_events, created_at, updated_at
FROM pull
ORDER BY created_at ASC, id ASC;

-- name: PullGetKnownEvents :one
SELECT known_events
FROM pull
WHERE id = ?
LIMIT 1;

-- name: PullSetKnownEvents :exec
UPDATE pull
SET known_events = ?
WHERE id = ?;
