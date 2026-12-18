-- 1. Upgrade non-orchestrator channel_agent_binding rows into standard channel_participant memberships.
INSERT INTO channel_participant (
    channel_id, participant_id, kind, name, agent_id, is_home,
    from_number, read_number, read_at, joined_at, left_at
)
SELECT
    '',
    'agent:' || TRIM(CASE WHEN cab.agent_id LIKE 'agent:%' THEN SUBSTR(cab.agent_id, 7) ELSE cab.agent_id END),
    'agent',
    COALESCE(
        NULLIF(TRIM(CAST((
            SELECT json_extract(kv.value_json, '$.name')
            FROM domain_kv kv
            WHERE kv.namespace = 'agent_profile'
              AND kv.key = TRIM(CASE WHEN cab.agent_id LIKE 'agent:%' THEN SUBSTR(cab.agent_id, 7) ELSE cab.agent_id END)
            LIMIT 1
        ) AS TEXT)), ''),
        TRIM(CASE WHEN cab.agent_id LIKE 'agent:%' THEN SUBSTR(cab.agent_id, 7) ELSE cab.agent_id END)
    ),
    TRIM(CASE WHEN cab.agent_id LIKE 'agent:%' THEN SUBSTR(cab.agent_id, 7) ELSE cab.agent_id END),
    FALSE, NULL, 0, NULL, COALESCE(cab.updated_at, 0), NULL
FROM channel_agent_binding cab
WHERE TRIM(CASE WHEN cab.agent_id LIKE 'agent:%' THEN SUBSTR(cab.agent_id, 7) ELSE cab.agent_id END) <> ''
  AND LOWER(TRIM(CASE WHEN cab.agent_id LIKE 'agent:%' THEN SUBSTR(cab.agent_id, 7) ELSE cab.agent_id END)) <> 'orchestrator'
ON CONFLICT (channel_id, participant_id) DO UPDATE SET left_at = NULL;

INSERT INTO channel_participant (
    channel_id, participant_id, kind, name, agent_id, is_home,
    from_number, read_number, read_at, joined_at, left_at
)
SELECT
    cab.channel_id,
    'agent:' || TRIM(CASE WHEN cab.agent_id LIKE 'agent:%' THEN SUBSTR(cab.agent_id, 7) ELSE cab.agent_id END),
    'agent',
    COALESCE(
        NULLIF(TRIM(CAST((
            SELECT json_extract(kv.value_json, '$.name')
            FROM domain_kv kv
            WHERE kv.namespace = 'agent_profile'
              AND kv.key = TRIM(CASE WHEN cab.agent_id LIKE 'agent:%' THEN SUBSTR(cab.agent_id, 7) ELSE cab.agent_id END)
            LIMIT 1
        ) AS TEXT)), ''),
        TRIM(CASE WHEN cab.agent_id LIKE 'agent:%' THEN SUBSTR(cab.agent_id, 7) ELSE cab.agent_id END)
    ),
    TRIM(CASE WHEN cab.agent_id LIKE 'agent:%' THEN SUBSTR(cab.agent_id, 7) ELSE cab.agent_id END),
    FALSE, 0, 0, NULL, COALESCE(cab.updated_at, 0), NULL
FROM channel_agent_binding cab
JOIN channel c ON c.id = cab.channel_id
WHERE TRIM(CASE WHEN cab.agent_id LIKE 'agent:%' THEN SUBSTR(cab.agent_id, 7) ELSE cab.agent_id END) <> ''
  AND LOWER(TRIM(CASE WHEN cab.agent_id LIKE 'agent:%' THEN SUBSTR(cab.agent_id, 7) ELSE cab.agent_id END)) <> 'orchestrator'
ON CONFLICT (channel_id, participant_id) DO UPDATE SET left_at = NULL;

-- 2. Backfill solo dm_<agent> direct channels so their peer and user:self memberships live in channel_participant.
INSERT INTO channel_participant (
    channel_id, participant_id, kind, name, agent_id, is_home,
    from_number, read_number, read_at, joined_at, left_at
)
SELECT
    c.id, 'user:self', 'user', 'You', NULL, FALSE,
    0, 0, NULL, c.created_at, NULL
FROM channel c
WHERE c."type" = 'direct'
  AND c.id LIKE 'dm_%'
  AND c.id NOT LIKE 'dm_u_%'
  AND TRIM(SUBSTR(c.id, 4)) <> ''
  AND LOWER(TRIM(SUBSTR(c.id, 4))) <> 'orchestrator'
ON CONFLICT (channel_id, participant_id) DO NOTHING;

INSERT INTO channel_participant (
    channel_id, participant_id, kind, name, agent_id, is_home,
    from_number, read_number, read_at, joined_at, left_at
)
SELECT
    '',
    'agent:' || TRIM(SUBSTR(c.id, 4)),
    'agent',
    COALESCE(
        NULLIF(TRIM(CAST((
            SELECT json_extract(kv.value_json, '$.name')
            FROM domain_kv kv
            WHERE kv.namespace = 'agent_profile' AND kv.key = TRIM(SUBSTR(c.id, 4))
            LIMIT 1
        ) AS TEXT)), ''),
        TRIM(SUBSTR(c.id, 4))
    ),
    TRIM(SUBSTR(c.id, 4)),
    FALSE, NULL, 0, NULL, c.created_at, NULL
FROM channel c
WHERE c."type" = 'direct'
  AND c.id LIKE 'dm_%'
  AND c.id NOT LIKE 'dm_u_%'
  AND TRIM(SUBSTR(c.id, 4)) <> ''
  AND LOWER(TRIM(SUBSTR(c.id, 4))) <> 'orchestrator'
ON CONFLICT (channel_id, participant_id) DO NOTHING;

INSERT INTO channel_participant (
    channel_id, participant_id, kind, name, agent_id, is_home,
    from_number, read_number, read_at, joined_at, left_at
)
SELECT
    c.id,
    'agent:' || TRIM(SUBSTR(c.id, 4)),
    'agent',
    COALESCE(
        NULLIF(TRIM(CAST((
            SELECT json_extract(kv.value_json, '$.name')
            FROM domain_kv kv
            WHERE kv.namespace = 'agent_profile' AND kv.key = TRIM(SUBSTR(c.id, 4))
            LIMIT 1
        ) AS TEXT)), ''),
        TRIM(SUBSTR(c.id, 4))
    ),
    TRIM(SUBSTR(c.id, 4)),
    FALSE, 0, 0, NULL, c.created_at, NULL
FROM channel c
WHERE c."type" = 'direct'
  AND c.id LIKE 'dm_%'
  AND c.id NOT LIKE 'dm_u_%'
  AND TRIM(SUBSTR(c.id, 4)) <> ''
  AND LOWER(TRIM(SUBSTR(c.id, 4))) <> 'orchestrator'
ON CONFLICT (channel_id, participant_id) DO UPDATE SET left_at = NULL;

-- 3. Remove phantom orchestrator direct channels and participant rows.
DELETE FROM channel_mention
WHERE message_id IN (
    SELECT m.id
    FROM channel_message m
    JOIN channel c ON c.id = m.channel_id
    WHERE c."type" = 'direct'
      AND (
          LOWER(c.id) = 'dm_orchestrator'
          OR LOWER(c.id) LIKE '%__a_orchestrator'
          OR c.id IN (
              SELECT cp.channel_id
              FROM channel_participant cp
              WHERE LOWER(cp.participant_id) IN ('orchestrator', 'agent:orchestrator')
                 OR LOWER(COALESCE(cp.agent_id, '')) = 'orchestrator'
          )
      )
);

DELETE FROM channel_message
WHERE channel_id IN (
    SELECT c.id
    FROM channel c
    WHERE c."type" = 'direct'
      AND (
          LOWER(c.id) = 'dm_orchestrator'
          OR LOWER(c.id) LIKE '%__a_orchestrator'
          OR c.id IN (
              SELECT cp.channel_id
              FROM channel_participant cp
              WHERE LOWER(cp.participant_id) IN ('orchestrator', 'agent:orchestrator')
                 OR LOWER(COALESCE(cp.agent_id, '')) = 'orchestrator'
          )
      )
);

DELETE FROM channel
WHERE "type" = 'direct'
  AND (
      LOWER(id) = 'dm_orchestrator'
      OR LOWER(id) LIKE '%__a_orchestrator'
      OR id IN (
          SELECT cp.channel_id
          FROM channel_participant cp
          WHERE LOWER(cp.participant_id) IN ('orchestrator', 'agent:orchestrator')
             OR LOWER(COALESCE(cp.agent_id, '')) = 'orchestrator'
      )
  );

DELETE FROM channel_participant
WHERE LOWER(participant_id) IN ('orchestrator', 'agent:orchestrator')
   OR LOWER(COALESCE(agent_id, '')) = 'orchestrator'
   OR (channel_id <> '' AND channel_id NOT IN (SELECT id FROM channel));

-- 4. Seed enabled agent profiles into the default channel (#general) when not already recorded.
INSERT INTO channel_participant (
    channel_id, participant_id, kind, name, agent_id, is_home,
    from_number, read_number, read_at, joined_at, left_at
)
SELECT
    '',
    'agent:' || TRIM(kv.key),
    'agent',
    COALESCE(NULLIF(TRIM(CAST(json_extract(kv.value_json, '$.name') AS TEXT)), ''), TRIM(kv.key)),
    TRIM(kv.key),
    FALSE, NULL, 0, NULL, COALESCE(kv.updated_at, 0), NULL
FROM domain_kv kv
WHERE kv.namespace = 'agent_profile'
  AND json_extract(kv.value_json, '$.enabled') = 1
  AND TRIM(kv.key) <> ''
  AND LOWER(TRIM(kv.key)) <> 'orchestrator'
ON CONFLICT (channel_id, participant_id) DO NOTHING;

INSERT INTO channel_participant (
    channel_id, participant_id, kind, name, agent_id, is_home,
    from_number, read_number, read_at, joined_at, left_at
)
SELECT
    c.id,
    'agent:' || TRIM(kv.key),
    'agent',
    COALESCE(NULLIF(TRIM(CAST(json_extract(kv.value_json, '$.name') AS TEXT)), ''), TRIM(kv.key)),
    TRIM(kv.key),
    FALSE, 0, 0, NULL, COALESCE(kv.updated_at, c.created_at, 0), NULL
FROM channel c
CROSS JOIN domain_kv kv
WHERE c.is_default = TRUE
  AND kv.namespace = 'agent_profile'
  AND json_extract(kv.value_json, '$.enabled') = 1
  AND TRIM(kv.key) <> ''
  AND LOWER(TRIM(kv.key)) <> 'orchestrator'
ON CONFLICT (channel_id, participant_id) DO NOTHING;

-- 5. Drop the single-slot resident agent binding sidecar table.
DROP TABLE IF EXISTS channel_agent_binding;
