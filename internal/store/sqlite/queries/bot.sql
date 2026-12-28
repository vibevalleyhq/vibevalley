-- Bot registry queries

-- name: BotList :many
SELECT id, name, avatar, runtime, model, effort, prompt, skills_json, enabled, updated_at
FROM bot
ORDER BY id ASC;

-- name: BotGet :one
SELECT id, name, avatar, runtime, model, effort, prompt, skills_json, enabled, updated_at
FROM bot
WHERE id = ?
LIMIT 1;

-- name: BotUpsert :exec
INSERT INTO bot (id, name, avatar, runtime, model, effort, prompt, skills_json, enabled, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET
    name = EXCLUDED.name,
    avatar = EXCLUDED.avatar,
    runtime = EXCLUDED.runtime,
    model = EXCLUDED.model,
    effort = EXCLUDED.effort,
    prompt = EXCLUDED.prompt,
    skills_json = EXCLUDED.skills_json,
    enabled = EXCLUDED.enabled,
    updated_at = EXCLUDED.updated_at;

-- name: BotDelete :execrows
DELETE FROM bot
WHERE id = ?;
