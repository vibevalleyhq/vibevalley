UPDATE session s
SET owner_type = 'issue',
    owner_id = sub.source_id
FROM (
    SELECT DISTINCT ON (target_id) target_id, source_id
    FROM entity_link
    WHERE kind = 'helper_session'
      AND source_kind = 'issue'
      AND target_kind = 'session'
    ORDER BY target_id, created_at ASC
) sub
WHERE s.id = sub.target_id
  AND s.owner_type IS NULL;

DELETE FROM entity_link WHERE kind = 'helper_session';

ALTER TABLE session ADD COLUMN IF NOT EXISTS mode TEXT CHECK (mode IS NULL OR mode IN ('interactive', 'execute', 'draft', 'review', 'collaborate', 'daemon'));

UPDATE session
SET mode = CASE helper_mode
    WHEN 'drafting' THEN 'draft'
    WHEN 'review' THEN 'review'
    WHEN 'collaborator' THEN 'collaborate'
    ELSE CASE controller
        WHEN 'daemon' THEN 'daemon'
        WHEN 'issueBoard' THEN 'execute'
        WHEN 'user' THEN 'interactive'
        WHEN 'channel' THEN 'interactive'
        ELSE NULL
    END
END
WHERE mode IS NULL;

ALTER TABLE session DROP COLUMN IF EXISTS helper_mode;
ALTER TABLE session DROP COLUMN IF EXISTS base;
