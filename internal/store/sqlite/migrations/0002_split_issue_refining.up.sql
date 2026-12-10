ALTER TABLE issue ADD COLUMN refining TEXT;
UPDATE issue
SET refining = json_extract(auto_review, '$.refining'),
    auto_review = NULLIF(json_remove(auto_review, '$.refining'), '{}')
WHERE auto_review IS NOT NULL
  AND json_valid(auto_review)
  AND json_extract(auto_review, '$.refining') IS NOT NULL;
