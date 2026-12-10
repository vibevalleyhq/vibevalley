//go:build team

package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
	postgresgen "vibevalley.dev/vibevalley/internal/store/postgres/generated"
)

func cronRowFromPostgres(r postgresgen.Cron) cronRow {
	return cronRow{
		id:        r.ID,
		name:      r.Name,
		body:      r.Body,
		channelID: r.ChannelID,
		agent:     r.Agent,
		repo:      r.Repo,
		issueID:   r.IssueID,
		spec:      r.Spec,
		tz:        r.Tz,
		enabled:   r.Enabled,
		createdAt: r.CreatedAt,
		lastRun:   r.LastRun,
		setBy:     r.SetBy,
		pending:   r.Pending,
		revision:  r.Revision,
	}
}

func pgCronGet(ctx context.Context, exec db.Executor, id string) (*cronRow, error) {
	r, err := postgresQ(exec).CronGet(ctx, id)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	row := cronRowFromPostgres(r)
	return &row, nil
}

func pgCronUpsert(ctx context.Context, exec db.Executor, c *protocol.Cron, issueID *string, spec string) error {
	return postgresQ(exec).CronUpsert(ctx, postgresgen.CronUpsertParams{
		ID:        c.Id,
		Name:      c.Name,
		Body:      c.Text,
		ChannelID: c.Channel,
		Agent:     nullString(c.Agent),
		Repo:      nullString(c.Repo),
		IssueID:   nullString(issueID),
		Spec:      spec,
		Tz:        c.Tz,
		Enabled:   c.Enabled,
		CreatedAt: c.Created,
		LastRun:   nullInt64(c.LastRun),
		SetBy:     string(c.By),
		Pending:   c.Pending,
	})
}

func pgCronInsert(ctx context.Context, exec db.Executor, c *protocol.Cron, issueID *string, spec string) error {
	return postgresQ(exec).CronInsert(ctx, postgresgen.CronInsertParams{
		ID:        c.Id,
		Name:      c.Name,
		Body:      c.Text,
		ChannelID: c.Channel,
		Agent:     nullString(c.Agent),
		Repo:      nullString(c.Repo),
		IssueID:   nullString(issueID),
		Spec:      spec,
		Tz:        c.Tz,
		Enabled:   c.Enabled,
		CreatedAt: c.Created,
		LastRun:   nullInt64(c.LastRun),
		SetBy:     string(c.By),
		Pending:   c.Pending,
	})
}

func pgCronUpdateCAS(ctx context.Context, exec db.Executor, c *protocol.Cron, issueID *string, spec string, expectedRevision int64) (int64, error) {
	return postgresQ(exec).CronUpdateCAS(ctx, postgresgen.CronUpdateCASParams{
		Name:      c.Name,
		Body:      c.Text,
		ChannelID: c.Channel,
		Agent:     nullString(c.Agent),
		Repo:      nullString(c.Repo),
		IssueID:   nullString(issueID),
		Spec:      spec,
		Tz:        c.Tz,
		Enabled:   c.Enabled,
		CreatedAt: c.Created,
		LastRun:   nullInt64(c.LastRun),
		SetBy:     string(c.By),
		Pending:   c.Pending,
		ID:        c.Id,
		Revision:  expectedRevision,
	})
}

func pgCronList(ctx context.Context, exec db.Executor) ([]cronRow, error) {
	rows, err := postgresQ(exec).CronList(ctx)
	if err != nil {
		return nil, wrapErr("cron.list", err)
	}
	raw := make([]cronRow, len(rows))
	for i, r := range rows {
		raw[i] = cronRowFromPostgres(r)
	}
	return raw, nil
}

func pgCronIssueOfCron(ctx context.Context, exec db.Executor, cronID string) (sql.NullString, error) {
	return postgresQ(exec).CronIssueOfCron(ctx, cronID)
}

func pgCronOfIssue(ctx context.Context, exec db.Executor, ns sql.NullString) (string, error) {
	return postgresQ(exec).CronOfIssue(ctx, ns)
}

func pgCronByIssueMap(ctx context.Context, exec db.Executor) (map[string]string, error) {
	rows, err := postgresQ(exec).CronByIssueMap(ctx)
	if err != nil {
		return nil, wrapErr("cron.by_issue_map", err)
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		if r.IssueID.Valid {
			out[r.IssueID.String] = r.ID
		}
	}
	return out, nil
}

func pgCronClearIssueOther(ctx context.Context, exec db.Executor, issueID *string, id string) error {
	return postgresQ(exec).CronClearIssueOther(ctx, postgresgen.CronClearIssueOtherParams{
		IssueID: nullString(issueID),
		ID:      id,
	})
}

func pgCronSetIssue(ctx context.Context, exec db.Executor, issueID *string, id string) error {
	return postgresQ(exec).CronSetIssue(ctx, postgresgen.CronSetIssueParams{
		IssueID: nullString(issueID),
		ID:      id,
	})
}

func pgCronDelete(ctx context.Context, exec db.Executor, id string) error {
	return postgresQ(exec).CronDelete(ctx, id)
}
