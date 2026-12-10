-- name: MemoryGet :one
SELECT id, agent, kind, scope, title, body, repo, session, author, importance, replaced_by, created_at, updated_at, recalled, recalled_at
FROM memory
WHERE id = ?
LIMIT 1;

-- name: MemoryListActiveByAgent :many
SELECT id, agent, kind, scope, title, body, repo, session, author, importance, replaced_by, created_at, updated_at, recalled, recalled_at
FROM memory
WHERE agent = ? AND replaced_by IS NULL
ORDER BY created_at DESC, id DESC;

-- name: MemoryListAllByAgent :many
SELECT id, agent, kind, scope, title, body, repo, session, author, importance, replaced_by, created_at, updated_at, recalled, recalled_at
FROM memory
WHERE agent = ?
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
WHERE kind = sqlc.arg('kind')
  AND scope = sqlc.arg('scope')
  AND replaced_by IS NULL
  AND (sqlc.arg('scope') = 'farm' OR agent = sqlc.arg('agent'))
  AND (
      (sqlc.arg('has_repo') = 0 AND repo IS NULL)
      OR (sqlc.arg('has_repo') <> 0 AND repo = sqlc.arg('repo'))
  )
ORDER BY created_at DESC, id DESC;

-- name: MemoryInsert :exec
INSERT INTO memory (
    id, agent, kind, scope, title, body, repo, session,
    author, importance, replaced_by, created_at, updated_at, recalled, recalled_at
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, ?, ?, 0, NULL);

-- name: MemoryMarkReplacedBy :execrows
UPDATE memory
SET replaced_by = sqlc.arg('replaced_by'),
    updated_at = sqlc.arg('updated_at')
WHERE id IN (sqlc.slice('ids'));

-- name: MemoryDeleteNonUserNotes :exec
DELETE FROM memory
WHERE agent = ? AND kind = 'note' AND author <> 'user';

-- name: MemoryRecordRecalled :execrows
UPDATE memory
SET recalled = recalled + 1,
    recalled_at = sqlc.arg('recalled_at')
WHERE id IN (sqlc.slice('ids'));

-- name: MemorySearchFTS :many
SELECT memory.id, memory.agent, memory.kind, memory.scope, memory.title, memory.body, memory.repo, memory.session, memory.author, memory.importance, memory.replaced_by, memory.created_at, memory.updated_at, memory.recalled, memory.recalled_at
FROM memory
INNER JOIN memory_fts ON memory_fts.rowid = memory.rowid
WHERE memory.agent = ?
  AND memory.replaced_by IS NULL
  AND memory_fts MATCH ?
ORDER BY memory.created_at DESC, memory.id DESC
LIMIT ?;

-- name: MemorySearchLike :many
SELECT memory.id, memory.agent, memory.kind, memory.scope, memory.title, memory.body, memory.repo, memory.session, memory.author, memory.importance, memory.replaced_by, memory.created_at, memory.updated_at, memory.recalled, memory.recalled_at
FROM memory
WHERE memory.agent = ?
  AND memory.replaced_by IS NULL
  AND INSTR(LOWER(COALESCE(memory.title, '') || ' ' || memory.body), ?) > 0
ORDER BY memory.created_at DESC, memory.id DESC
LIMIT ?;

-- name: MemoryDelete :execrows
DELETE FROM memory
WHERE agent = ? AND id = ?;

-- name: MemoryDeleteMany :execrows
DELETE FROM memory
WHERE agent = sqlc.arg('agent')
  AND id IN (sqlc.slice('ids'));

-- name: MemoryUpsertIssue :exec
INSERT INTO memory (
    id, agent, kind, scope, title, body, repo, session,
    author, importance, replaced_by, created_at, updated_at, recalled, recalled_at
)
VALUES (?, ?, 'issue', ?, ?, ?, ?, ?, ?, ?, NULL, ?, ?, 0, NULL)
ON CONFLICT (agent, session) WHERE kind = 'issue' DO UPDATE SET
    scope = EXCLUDED.scope,
    title = EXCLUDED.title,
    body = EXCLUDED.body,
    repo = EXCLUDED.repo,
    importance = EXCLUDED.importance,
    replaced_by = EXCLUDED.replaced_by,
    created_at = EXCLUDED.created_at,
    updated_at = EXCLUDED.updated_at;
