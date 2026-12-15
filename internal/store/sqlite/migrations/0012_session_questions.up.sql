ALTER TABLE session RENAME COLUMN permission_mode TO prior_permission_mode;
ALTER TABLE session ADD COLUMN permission_mode TEXT CHECK (permission_mode IS NULL OR permission_mode IN ('ask', 'acceptEdits', 'bypass', 'readOnly', 'plan', 'inherit'));
UPDATE session SET permission_mode = prior_permission_mode WHERE prior_permission_mode IS NOT NULL;
ALTER TABLE session DROP COLUMN prior_permission_mode;
ALTER TABLE session ADD COLUMN user_questions BOOLEAN;
