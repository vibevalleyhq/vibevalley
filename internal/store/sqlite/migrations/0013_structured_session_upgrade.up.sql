-- 1. Upgrade legacy permissionMode values inside session.policy JSON ('readOnly' -> 'plan', 'inherit' -> 'bypass').
UPDATE session
SET policy = json_set(policy, '$.permissionMode', 'plan')
WHERE json_valid(policy) AND json_extract(policy, '$.permissionMode') = 'readOnly';

UPDATE session
SET policy = json_set(policy, '$.permissionMode', 'bypass')
WHERE json_valid(policy) AND json_extract(policy, '$.permissionMode') = 'inherit';

-- 2. Upgrade session.permission_mode column values and tighten CHECK constraint strictly to the 4 canonical modes.
ALTER TABLE session RENAME COLUMN permission_mode TO prior_permission_mode;
ALTER TABLE session ADD COLUMN permission_mode TEXT CHECK (permission_mode IS NULL OR permission_mode IN ('ask', 'acceptEdits', 'bypass', 'plan'));
UPDATE session
SET permission_mode = CASE prior_permission_mode
    WHEN 'readOnly' THEN 'plan'
    WHEN 'inherit' THEN 'bypass'
    ELSE prior_permission_mode
END
WHERE prior_permission_mode IS NOT NULL;
ALTER TABLE session DROP COLUMN prior_permission_mode;

-- 3. Add persisted structured OAR Crew roster column to session.
ALTER TABLE session ADD COLUMN crew_state TEXT;

-- 4. Upgrade legacy flat interaction/request events into canonical structured questions array.
UPDATE session_event
SET payload = json_set(
    payload,
    '$.interaction',
    json_object(
        'requestId', COALESCE(json_extract(payload, '$.interaction.requestId'), ''),
        'questions', json_array(
            CASE
                WHEN json_extract(payload, '$.interaction.header') IS NOT NULL THEN json_object(
                    'id', 'q1',
                    'question', COALESCE(json_extract(payload, '$.interaction.question'), ''),
                    'header', json_extract(payload, '$.interaction.header'),
                    'options', COALESCE(json(json_extract(payload, '$.interaction.options')), json('[]')),
                    'multiSelect', CASE WHEN json_extract(payload, '$.interaction.multiSelect') THEN json('true') ELSE json('false') END,
                    'allowOther', CASE WHEN json_extract(payload, '$.interaction.allowCustom') THEN json('true') ELSE json('false') END,
                    'secret', CASE WHEN json_extract(payload, '$.interaction.secret') THEN json('true') ELSE json('false') END
                )
                ELSE json_object(
                    'id', 'q1',
                    'question', COALESCE(json_extract(payload, '$.interaction.question'), ''),
                    'options', COALESCE(json(json_extract(payload, '$.interaction.options')), json('[]')),
                    'multiSelect', CASE WHEN json_extract(payload, '$.interaction.multiSelect') THEN json('true') ELSE json('false') END,
                    'allowOther', CASE WHEN json_extract(payload, '$.interaction.allowCustom') THEN json('true') ELSE json('false') END,
                    'secret', CASE WHEN json_extract(payload, '$.interaction.secret') THEN json('true') ELSE json('false') END
                )
            END
        )
    )
)
WHERE event_type = 'interaction/request'
  AND json_valid(payload)
  AND json_type(payload, '$.interaction') = 'object'
  AND (json_type(payload, '$.interaction.questions') IS NULL OR json_array_length(payload, '$.interaction.questions') = 0);
