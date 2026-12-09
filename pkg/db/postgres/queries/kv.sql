-- name: GetDomainKV :one
SELECT value_json
FROM domain_kv
WHERE namespace = $1 AND key = $2
LIMIT 1;

-- name: UpsertDomainKV :exec
INSERT INTO domain_kv (namespace, key, value_json, updated_at)
VALUES ($1, $2, $3, $4)
ON CONFLICT (namespace, key) DO UPDATE
SET value_json = EXCLUDED.value_json,
    updated_at = EXCLUDED.updated_at;

-- name: DeleteDomainKV :exec
DELETE FROM domain_kv
WHERE namespace = $1 AND key = $2;

-- name: ListDomainKVNamespace :many
SELECT key, value_json
FROM domain_kv
WHERE namespace = $1
ORDER BY key ASC;
