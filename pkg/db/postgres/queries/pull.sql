-- name: PullUpsert :one
INSERT INTO pull (
    id, platform, repo, number, url, branch, base, state,
    issue_id, check_fingerprint, check_revision, known_events, created_at, updated_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, '', 0, '[]', $10, $11)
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
SET state = sqlc.arg('state')::text,
    updated_at = sqlc.arg('updated_at')::bigint,
    known_events = CASE WHEN sqlc.arg('state')::text <> 'open' THEN '[]' ELSE known_events END
WHERE id = sqlc.arg('id')::text
RETURNING id, platform, repo, number, url, branch, base, state, issue_id, check_fingerprint, check_revision, known_events, created_at, updated_at;

-- name: PullObserveChecks :one
UPDATE pull
SET check_fingerprint = $1,
    check_revision = $2,
    updated_at = $3
WHERE id = $4
RETURNING id, platform, repo, number, url, branch, base, state, issue_id, check_fingerprint, check_revision, known_events, created_at, updated_at;

-- name: PullFind :one
SELECT id, platform, repo, number, url, branch, base, state, issue_id, check_fingerprint, check_revision, known_events, created_at, updated_at
FROM pull
WHERE repo = $1 AND number = $2
LIMIT 1;

-- name: PullListOpen :many
SELECT id, platform, repo, number, url, branch, base, state, issue_id, check_fingerprint, check_revision, known_events, created_at, updated_at
FROM pull
WHERE state = 'open'
ORDER BY created_at ASC, id ASC;

-- name: PullListByIssue :many
SELECT id, platform, repo, number, url, branch, base, state, issue_id, check_fingerprint, check_revision, known_events, created_at, updated_at
FROM pull
WHERE issue_id = $1;

-- name: PullListByIssueIDs :many
SELECT id, platform, repo, number, url, branch, base, state, issue_id, check_fingerprint, check_revision, known_events, created_at, updated_at
FROM pull
WHERE issue_id IN (SELECT jsonb_array_elements_text(sqlc.arg('issue_ids_json')::jsonb));

-- name: PullList :many
SELECT id, platform, repo, number, url, branch, base, state, issue_id, check_fingerprint, check_revision, known_events, created_at, updated_at
FROM pull
ORDER BY created_at ASC, id ASC;

-- name: PullGetKnownEvents :one
SELECT known_events
FROM pull
WHERE id = $1
LIMIT 1;

-- name: PullSetKnownEvents :exec
UPDATE pull
SET known_events = $1
WHERE id = $2;
