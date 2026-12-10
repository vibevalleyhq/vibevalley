//go:build !team

package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func pgIssueListCommentsLimited(_ context.Context, _ db.Executor, _ string, _ bool, _, _ int64) ([]protocol.IssueComment, error) {
	return nil, wrapErr("issue.list_comments", db.ErrTeamNotEnabled)
}

func pgIssueListCommentsAll(_ context.Context, _ db.Executor, _ string, _ bool, _ int64) ([]protocol.IssueComment, error) {
	return nil, wrapErr("issue.list_comments", db.ErrTeamNotEnabled)
}

func pgIssueGetComment(_ context.Context, _ db.Executor, _, _ string) (sqlitegen.IssueComment, error) {
	return sqlitegen.IssueComment{}, wrapErr("issue.get_comment", db.ErrTeamNotEnabled)
}

func pgIssueGetCommentBySendKey(_ context.Context, _ db.Executor, _ string, _ sql.NullString) (sqlitegen.IssueComment, error) {
	return sqlitegen.IssueComment{}, wrapErr("issue.create_comment.dedup", db.ErrTeamNotEnabled)
}

func pgIssueInsertComment(_ context.Context, _ db.Executor, _ sqlitegen.IssueInsertCommentParams) error {
	return wrapErr("issue.create_comment.insert", db.ErrTeamNotEnabled)
}

func pgIssueDeleteComment(_ context.Context, _ db.Executor, _, _ string) (int64, error) {
	return 0, wrapErr("issue.delete_comment", db.ErrTeamNotEnabled)
}

func pgIssueDeleteCommentsForIssue(_ context.Context, _ db.Executor, _ string) (int64, error) {
	return 0, wrapErr("issue.delete_comments_for_issue", db.ErrTeamNotEnabled)
}

func pgIssueCountComments(_ context.Context, _ db.Executor, _ string) (int64, error) {
	return 0, wrapErr("issue.count_comments", db.ErrTeamNotEnabled)
}

func pgIssueListActivities(_ context.Context, _ db.Executor, _ string) ([]sqlitegen.IssueListActivitiesRow, error) {
	return nil, wrapErr("issue.list_activities", db.ErrTeamNotEnabled)
}

func pgIssueInsertActivity(_ context.Context, _ db.Executor, _ sqlitegen.IssueInsertActivityParams) error {
	return wrapErr("issue.append_activities", db.ErrTeamNotEnabled)
}

func pgIssueDeleteActivitiesForIssue(_ context.Context, _ db.Executor, _ string) (int64, error) {
	return 0, wrapErr("issue.delete_activities_for_issue", db.ErrTeamNotEnabled)
}
