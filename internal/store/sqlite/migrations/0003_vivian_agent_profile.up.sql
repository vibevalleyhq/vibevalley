-- Forward data upgrade: replace legacy `vibevalley` runtime ID and `orchestrator` / `全能主助手`
-- agent profile records with the canonical `vivian` built-in teammate (equal `worker` role).

-- 1. Upgrade legacy `runtime = "vibevalley"` -> `"vivian"` in agent_profile KV rows.
UPDATE domain_kv
SET value_json = json_set(value_json, '$.runtime', 'vivian')
WHERE namespace = 'agent_profile'
  AND LOWER(TRIM(CAST(json_extract(value_json, '$.runtime') AS TEXT))) = 'vibevalley';

-- 2. Upgrade legacy `role = "orchestrator"` -> `"worker"` in agent_profile KV rows.
UPDATE domain_kv
SET value_json = json_set(value_json, '$.role', 'worker')
WHERE namespace = 'agent_profile'
  AND LOWER(TRIM(CAST(json_extract(value_json, '$.role') AS TEXT))) = 'orchestrator';

-- 3. Upgrade legacy default orchestrator display name/duty -> Vivian.
UPDATE domain_kv
SET value_json = json_set(
    value_json,
    '$.name', 'Vivian',
    '$.duty', 'VibeValley 内置自研编码队友，擅长理解目标、拆解任务并端到端实现'
)
WHERE namespace = 'agent_profile'
  AND TRIM(CAST(json_extract(value_json, '$.name') AS TEXT)) IN ('全能主助手', 'Executive Assistant', 'Orchestrator');

-- 4. Upgrade legacy `runtime = 'vibevalley'` -> `'vivian'` in persisted sessions.
UPDATE session
SET runtime = 'vivian'
WHERE LOWER(TRIM(runtime)) = 'vibevalley';

-- 5. Upgrade legacy display name in channel participants.
UPDATE channel_participant
SET name = 'Vivian'
WHERE TRIM(name) IN ('全能主助手', 'Executive Assistant', 'Orchestrator');
