-- name: ListProjects :many
SELECT id, path, name, position, last_opened_ms
FROM projects
ORDER BY position ASC, id ASC;

-- name: GetProject :one
SELECT id, path, name, position, last_opened_ms
FROM projects
WHERE id = ?;

-- name: GetProjectByPath :one
SELECT id, path, name, position, last_opened_ms
FROM projects
WHERE path = ?;

-- name: MaxProjectPosition :one
SELECT CAST(COALESCE(MAX(position), -1) AS INTEGER) AS max_pos
FROM projects;

-- name: InsertProject :execresult
INSERT INTO projects (path, name, position, last_opened_ms)
VALUES (?, ?, ?, ?);

-- name: DeleteLayoutsByProject :exec
DELETE FROM layouts
WHERE project_id = ?;

-- name: DeleteTerminalsByProject :exec
DELETE FROM terminals
WHERE project_id = ?;

-- name: DeleteProject :execrows
DELETE FROM projects
WHERE id = ?;

-- name: RenameProject :execrows
UPDATE projects
SET name = ?
WHERE id = ?;

-- name: RelocateProject :execrows
UPDATE projects
SET path = ?
WHERE id = ?;

-- name: ListProjectIDsOrdered :many
SELECT id
FROM projects
ORDER BY position ASC, id ASC;

-- name: UpdateProjectPosition :exec
UPDATE projects
SET position = ?
WHERE id = ?;

-- name: TouchProject :execrows
UPDATE projects
SET last_opened_ms = ?
WHERE id = ?;

-- name: ProjectExists :one
SELECT 1
FROM projects
WHERE id = ?;

-- name: GetLayout :one
SELECT json
FROM layouts
WHERE project_id = ?;

-- name: UpsertLayout :exec
INSERT INTO layouts (project_id, json)
VALUES (?, ?)
ON CONFLICT(project_id) DO UPDATE SET json = excluded.json;

-- name: ListTerminals :many
SELECT id, project_id, cwd, title, scrollback
FROM terminals
WHERE project_id = ?
ORDER BY ord ASC;

-- name: InsertTerminal :exec
INSERT INTO terminals (project_id, id, ord, cwd, title, scrollback)
VALUES (?, ?, ?, ?, ?, ?);

-- name: GetSetting :one
SELECT value
FROM settings
WHERE key = ?;

-- name: DeleteSetting :exec
DELETE FROM settings
WHERE key = ?;

-- name: UpsertSetting :exec
INSERT INTO settings (key, value)
VALUES (?, ?)
ON CONFLICT(key) DO UPDATE SET value = excluded.value;
