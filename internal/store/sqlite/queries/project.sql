-- Project queries (SQLite)

-- name: ProjectList :many
SELECT id, name, description, repositories_json, default_repository, archived, created_at, updated_at
FROM project
ORDER BY created_at ASC, name ASC, id ASC;

-- name: ProjectGet :one
SELECT id, name, description, repositories_json, default_repository, archived, created_at, updated_at
FROM project
WHERE id = ?
LIMIT 1;

-- name: ProjectUpsert :exec
INSERT INTO project (
    id, name, description, repositories_json, default_repository, archived, created_at, updated_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?
)
ON CONFLICT (id) DO UPDATE SET
    name = EXCLUDED.name,
    description = EXCLUDED.description,
    repositories_json = EXCLUDED.repositories_json,
    default_repository = EXCLUDED.default_repository,
    archived = EXCLUDED.archived,
    updated_at = EXCLUDED.updated_at;

-- name: ProjectDelete :execrows
DELETE FROM project
WHERE id = ?;
