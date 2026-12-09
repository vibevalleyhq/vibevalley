-- name: MemoryGet :one
SELECT id, agent, kind, scope, title, body, repo, session, author, importance, replaced_by, created_at, updated_at, recalled, recalled_at
FROM memory
WHERE id = $1
LIMIT 1;

-- name: MemoryListActiveByAgent :many
SELECT id, agent, kind, scope, title, body, repo, session, author, importance, replaced_by, created_at, updated_at, recalled, recalled_at
FROM memory
WHERE agent = $1 AND replaced_by IS NULL
ORDER BY created_at DESC, id DESC;

-- name: MemoryListAllByAgent :many
SELECT id, agent, kind, scope, title, body, repo, session, author, importance, replaced_by, created_at, updated_at, recalled, recalled_at
FROM memory
WHERE agent = $1
ORDER BY created_at DESC, id DESC;

-- name: MemoryListAllActive :many
SELECT id, agent, kind, scope, title, body, repo, session, author, importance, replaced_by, created_at, updated_at, recalled, recalled_at
FROM memory
WHERE replaced_by IS NULL
ORDER BY created_at DESC, id DESC;

-- name: MemoryListFarmProfiles :many
SELECT id, agent, kind, scope, title, body, repo, session, author, importance, replaced_by, created_at, updated_at, recalled, recalled_at
FROM memory
WHERE kind = 'profile' AND scope = 'farm' AND replaced_by IS NULL
ORDER BY importance DESC, updated_at DESC, id DESC;

-- name: MemoryListActiveScope :many
SELECT id, agent, kind, scope, title, body, repo, session, author, importance, replaced_by, created_at, updated_at, recalled, recalled_at
FROM memory
WHERE kind = sqlc.arg('kind')::text
  AND scope = sqlc.arg('scope')::text
  AND replaced_by IS NULL
  AND (sqlc.arg('scope')::text = 'farm' OR agent = sqlc.arg('agent')::text)
  AND (
      (NOT sqlc.arg('has_repo')::bool AND repo IS NULL)
      OR (sqlc.arg('has_repo')::bool AND repo = sqlc.arg('repo')::text)
  )
ORDER BY created_at DESC, id DESC;

-- name: MemoryInsert :exec
INSERT INTO memory (
    id, agent, kind, scope, title, body, repo, session,
    author, importance, replaced_by, created_at, updated_at, recalled, recalled_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NULL, $11, $12, 0, NULL);

-- name: MemoryMarkReplacedBy :execrows
UPDATE memory
SET replaced_by = sqlc.arg('replaced_by')::text,
    updated_at = sqlc.arg('updated_at')::bigint
WHERE id IN (SELECT jsonb_array_elements_text(sqlc.arg('ids_json')::jsonb));

-- name: MemoryDeleteNonUserNotes :exec
DELETE FROM memory
WHERE agent = $1 AND kind = 'note' AND author <> 'user';

-- name: MemoryRecordRecalled :execrows
UPDATE memory
SET recalled = recalled + 1,
    recalled_at = sqlc.arg('recalled_at')::bigint
WHERE id IN (SELECT jsonb_array_elements_text(sqlc.arg('ids_json')::jsonb));

-- name: MemorySearchLike :many
SELECT memory.id, memory.agent, memory.kind, memory.scope, memory.title, memory.body, memory.repo, memory.session, memory.author, memory.importance, memory.replaced_by, memory.created_at, memory.updated_at, memory.recalled, memory.recalled_at
FROM memory
WHERE memory.agent = $1
  AND memory.replaced_by IS NULL
  AND LOWER(COALESCE(memory.title, '') || ' ' || memory.body) LIKE $2 ESCAPE '\'
ORDER BY memory.created_at DESC, memory.id DESC
LIMIT $3;

-- name: MemoryDelete :execrows
DELETE FROM memory
WHERE agent = $1 AND id = $2;

-- name: MemoryDeleteMany :execrows
DELETE FROM memory
WHERE agent = sqlc.arg('agent')::text
  AND id IN (SELECT jsonb_array_elements_text(sqlc.arg('ids_json')::jsonb));

-- name: MemoryUpsertIssue :exec
INSERT INTO memory (
    id, agent, kind, scope, title, body, repo, session,
    author, importance, replaced_by, created_at, updated_at, recalled, recalled_at
)
VALUES ($1, $2, 'issue', $3, $4, $5, $6, $7, $8, $9, NULL, $10, $11, 0, NULL)
ON CONFLICT (agent, session) WHERE kind = 'issue' DO UPDATE SET
    scope = EXCLUDED.scope,
    title = EXCLUDED.title,
    body = EXCLUDED.body,
    repo = EXCLUDED.repo,
    importance = EXCLUDED.importance,
    replaced_by = EXCLUDED.replaced_by,
    created_at = EXCLUDED.created_at,
    updated_at = EXCLUDED.updated_at;
