CREATE INDEX IF NOT EXISTS "issue_open_number"
    ON "issue" ("number" ASC) WHERE "closed_at" IS NULL;
CREATE INDEX IF NOT EXISTS "session_run_active_pgid"
    ON "session_run" ("id") WHERE "pgid" IS NOT NULL;
