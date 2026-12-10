ALTER TABLE issue ADD COLUMN IF NOT EXISTS refining TEXT;
UPDATE issue
SET refining = (auto_review::jsonb -> 'refining')::text,
    auto_review = NULLIF((auto_review::jsonb - 'refining')::text, '{}')
WHERE auto_review IS NOT NULL
  AND auto_review::jsonb ? 'refining';
