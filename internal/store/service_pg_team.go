//go:build team

package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"vibevalley.dev/vibevalley/kit/db"
)

func pgServiceFindIssueIDsBySessionPattern(ctx context.Context, exec db.Executor, pattern string) ([]string, error) {
	return postgresQ(exec).ServiceFindIssueIDsBySessionPattern(ctx, pattern)
}

func pgServiceListIssueRefiningByIDs(ctx context.Context, exec db.Executor, chunk []string) ([]sql.NullString, error) {
	return postgresQ(exec).ServiceListIssueRefiningByIDs(ctx, json.RawMessage(mustJSONStringSlice(chunk)))
}
