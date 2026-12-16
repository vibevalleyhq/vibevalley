-- 1. Upgrade legacy entity_link aliases ('talk' -> 'channel', 'repo' -> 'project'), deduplicating any colliding primary keys or primary slots first.
DELETE FROM entity_link
WHERE (source_kind IN ('talk', 'repo') OR target_kind IN ('talk', 'repo'))
  AND EXISTS (
      SELECT 1 FROM entity_link e2
      WHERE e2.rowid != entity_link.rowid
        AND (CASE e2.source_kind WHEN 'talk' THEN 'channel' WHEN 'repo' THEN 'project' ELSE e2.source_kind END)
          = (CASE entity_link.source_kind WHEN 'talk' THEN 'channel' WHEN 'repo' THEN 'project' ELSE entity_link.source_kind END)
        AND e2.source_id = entity_link.source_id
        AND e2.kind = entity_link.kind
        AND (
            entity_link.kind IN ('primary_thread', 'primary_project')
            OR (
                (CASE e2.target_kind WHEN 'talk' THEN 'channel' WHEN 'repo' THEN 'project' ELSE e2.target_kind END)
                  = (CASE entity_link.target_kind WHEN 'talk' THEN 'channel' WHEN 'repo' THEN 'project' ELSE entity_link.target_kind END)
                AND e2.target_id = entity_link.target_id
            )
        )
        AND (
            (e2.source_kind NOT IN ('talk', 'repo') AND e2.target_kind NOT IN ('talk', 'repo'))
            OR e2.rowid < entity_link.rowid
        )
  );
UPDATE entity_link
SET source_kind = CASE source_kind WHEN 'talk' THEN 'channel' WHEN 'repo' THEN 'project' ELSE source_kind END,
    target_kind = CASE target_kind WHEN 'talk' THEN 'channel' WHEN 'repo' THEN 'project' ELSE target_kind END
WHERE source_kind IN ('talk', 'repo') OR target_kind IN ('talk', 'repo');
