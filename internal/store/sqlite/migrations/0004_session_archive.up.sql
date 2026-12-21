-- Add archived_at timestamp to session for reversible conversation archiving.
ALTER TABLE session ADD COLUMN archived_at INTEGER;
