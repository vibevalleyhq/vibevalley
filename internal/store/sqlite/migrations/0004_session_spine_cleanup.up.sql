UPDATE session
SET owner_type = 'issue',
    owner_id = (
        SELECT source_id FROM entity_link
        WHERE kind = 'helper_session'
          AND source_kind = 'issue'
          AND target_kind = 'session'
          AND target_id = session.id
        LIMIT 1
    )
WHERE owner_type IS NULL
  AND EXISTS (
      SELECT 1 FROM entity_link
      WHERE kind = 'helper_session'
        AND source_kind = 'issue'
        AND target_kind = 'session'
        AND target_id = session.id
  );

DELETE FROM entity_link WHERE kind = 'helper_session';

ALTER TABLE session ADD COLUMN mode TEXT CHECK (mode IS NULL OR mode IN ('interactive', 'execute', 'draft', 'review', 'collaborate', 'daemon'));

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

ALTER TABLE session DROP COLUMN helper_mode;
ALTER TABLE session DROP COLUMN base;
