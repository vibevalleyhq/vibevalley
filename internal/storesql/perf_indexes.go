package storesql

import "vibevalley.dev/vibevalley/kit/db"

const migPerfPartialIndexes = "m20261209_000001_perf_partial_indexes"

var perfPartialIndexesMigration = db.Migration{
	Version: migPerfPartialIndexes,
	SQLiteSQL: `
CREATE INDEX IF NOT EXISTS "issue_open_number"
    ON "issue" ("number" ASC) WHERE "closed_at" IS NULL;
CREATE INDEX IF NOT EXISTS "session_run_active_pgid"
    ON "session_run" ("id") WHERE "pgid" IS NOT NULL;
`,
	PostgresSQL: `
CREATE INDEX IF NOT EXISTS "issue_open_number"
    ON "issue" ("number" ASC) WHERE "closed_at" IS NULL;
CREATE INDEX IF NOT EXISTS "session_run_active_pgid"
    ON "session_run" ("id") WHERE "pgid" IS NOT NULL;
`,
}
