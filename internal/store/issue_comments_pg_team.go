//go:build team

package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
	postgresgen "vibevalley.dev/vibevalley/internal/store/postgres/generated"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func pgIssueListCommentsLimited(ctx context.Context, exec db.Executor, issueID string, hasBefore bool, beforeTs, limitN int64) ([]protocol.IssueComment, error) {
	rows, err := postgresQ(exec).IssueListCommentsLimited(ctx, postgresgen.IssueListCommentsLimitedParams{
		IssueID:   issueID,
		HasBefore: hasBefore,
		BeforeTs:  beforeTs,
		LimitN:    limitN,
	})
	if err != nil {
		return nil, wrapErr("issue.list_comments", err)
	}
	return decodeIssueCommentRows(rows, func(r postgresgen.IssueComment) sqlitegen.IssueComment { return sqlitegen.IssueComment(r) })
}

func pgIssueListCommentsAll(ctx context.Context, exec db.Executor, issueID string, hasBefore bool, beforeTs int64) ([]protocol.IssueComment, error) {
	rows, err := postgresQ(exec).IssueListCommentsAll(ctx, postgresgen.IssueListCommentsAllParams{
		IssueID:   issueID,
		HasBefore: hasBefore,
		BeforeTs:  beforeTs,
	})
	if err != nil {
		return nil, wrapErr("issue.list_comments", err)
	}
	return decodeIssueCommentRows(rows, func(r postgresgen.IssueComment) sqlitegen.IssueComment { return sqlitegen.IssueComment(r) })
}

func pgIssueGetComment(ctx context.Context, exec db.Executor, commentID, issueID string) (sqlitegen.IssueComment, error) {
	r, err := postgresQ(exec).IssueGetComment(ctx, postgresgen.IssueGetCommentParams{
		ID:      commentID,
		IssueID: issueID,
	})
	return sqlitegen.IssueComment(r), err
}

func pgIssueGetCommentBySendKey(ctx context.Context, exec db.Executor, issueID string, sendKey sql.NullString) (sqlitegen.IssueComment, error) {
	r, err := postgresQ(exec).IssueGetCommentBySendKey(ctx, postgresgen.IssueGetCommentBySendKeyParams{
		IssueID: issueID,
		SendKey: sendKey,
	})
	return sqlitegen.IssueComment(r), err
}

func pgIssueInsertComment(ctx context.Context, exec db.Executor, p sqlitegen.IssueInsertCommentParams) error {
	return postgresQ(exec).IssueInsertComment(ctx, postgresgen.IssueInsertCommentParams(p))
}

func pgIssueDeleteComment(ctx context.Context, exec db.Executor, commentID, issueID string) (int64, error) {
	return postgresQ(exec).IssueDeleteComment(ctx, postgresgen.IssueDeleteCommentParams{
		ID:      commentID,
		IssueID: issueID,
	})
}

func pgIssueDeleteCommentsForIssue(ctx context.Context, exec db.Executor, issueID string) (int64, error) {
	return postgresQ(exec).IssueDeleteCommentsForIssue(ctx, issueID)
}

func pgIssueCountComments(ctx context.Context, exec db.Executor, issueID string) (int64, error) {
	return postgresQ(exec).IssueCountComments(ctx, issueID)
}

func pgIssueListActivities(ctx context.Context, exec db.Executor, issueID string) ([]sqlitegen.IssueListActivitiesRow, error) {
	pgRows, err := postgresQ(exec).IssueListActivities(ctx, issueID)
	if err != nil {
		return nil, wrapErr("issue.list_activities", err)
	}
	rows := make([]sqlitegen.IssueListActivitiesRow, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.IssueListActivitiesRow(r)
	}
	return rows, nil
}

func pgIssueInsertActivity(ctx context.Context, exec db.Executor, p sqlitegen.IssueInsertActivityParams) error {
	return postgresQ(exec).IssueInsertActivity(ctx, postgresgen.IssueInsertActivityParams(p))
}

func pgIssueDeleteActivitiesForIssue(ctx context.Context, exec db.Executor, issueID string) (int64, error) {
	return postgresQ(exec).IssueDeleteActivitiesForIssue(ctx, issueID)
}
