//go:build !team

package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/kit/db"
)

func pgServiceFindIssueIDsBySessionPattern(_ context.Context, _ db.Executor, _ string) ([]string, error) {
	return nil, wrapErr("service.issue_for_session", db.ErrTeamNotEnabled)
}

func pgServiceListIssueRefiningByIDs(_ context.Context, _ db.Executor, _ []string) ([]sql.NullString, error) {
	return nil, wrapErr("service.sessions_for_issues.refining", db.ErrTeamNotEnabled)
}
