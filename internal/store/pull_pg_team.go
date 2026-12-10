//go:build team

package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
	postgresgen "vibevalley.dev/vibevalley/internal/store/postgres/generated"
)

func pullRowFromPostgres(r postgresgen.Pull) pullRow {
	return pullRow{
		id:               r.ID,
		platform:         r.Platform,
		repo:             r.Repo,
		number:           r.Number,
		url:              r.Url,
		branch:           r.Branch,
		base:             r.Base,
		state:            r.State,
		issueID:          r.IssueID,
		checkFingerprint: r.CheckFingerprint,
		checkRevision:    r.CheckRevision,
		knownEvents:      r.KnownEvents,
		createdAt:        r.CreatedAt,
		updatedAt:        r.UpdatedAt,
	}
}

func pgPullUpsert(ctx context.Context, exec db.Executor, id string, input UpsertPullInput) (pullRow, error) {
	r, err := postgresQ(exec).PullUpsert(ctx, postgresgen.PullUpsertParams{
		ID:        id,
		Platform:  string(input.Platform),
		Repo:      input.Repo,
		Number:    input.Number,
		Url:       input.URL,
		Branch:    input.Branch,
		Base:      input.Base,
		State:     string(input.State),
		IssueID:   nullString(input.IssueID),
		CreatedAt: input.At,
		UpdatedAt: input.At,
	})
	if err != nil {
		return pullRow{}, err
	}
	return pullRowFromPostgres(r), nil
}

func pgPullSetState(ctx context.Context, exec db.Executor, state protocol.PullRequestState, at int64, id string) (pullRow, error) {
	r, err := postgresQ(exec).PullSetState(ctx, postgresgen.PullSetStateParams{
		State:     string(state),
		UpdatedAt: at,
		ID:        id,
	})
	if err != nil {
		return pullRow{}, err
	}
	return pullRowFromPostgres(r), nil
}

func pgPullObserveChecks(ctx context.Context, exec db.Executor, fingerprint string, revision, at int64, id string) (pullRow, error) {
	r, err := postgresQ(exec).PullObserveChecks(ctx, postgresgen.PullObserveChecksParams{
		CheckFingerprint: fingerprint,
		CheckRevision:    revision,
		UpdatedAt:        at,
		ID:               id,
	})
	if err != nil {
		return pullRow{}, err
	}
	return pullRowFromPostgres(r), nil
}

func pgPullFind(ctx context.Context, exec db.Executor, repo string, number int64) (pullRow, error) {
	r, err := postgresQ(exec).PullFind(ctx, postgresgen.PullFindParams{
		Repo:   repo,
		Number: number,
	})
	if err != nil {
		return pullRow{}, err
	}
	return pullRowFromPostgres(r), nil
}

func pgPullListOpen(ctx context.Context, exec db.Executor) ([]pullRow, error) {
	rows, err := postgresQ(exec).PullListOpen(ctx)
	if err != nil {
		return nil, wrapErr("pull.open", err)
	}
	raw := make([]pullRow, len(rows))
	for i, r := range rows {
		raw[i] = pullRowFromPostgres(r)
	}
	return raw, nil
}

func pgPullListByIssue(ctx context.Context, exec db.Executor, ns sql.NullString) ([]pullRow, error) {
	rows, err := postgresQ(exec).PullListByIssue(ctx, ns)
	if err != nil {
		return nil, wrapErr("pull.for_issue", err)
	}
	raw := make([]pullRow, len(rows))
	for i, r := range rows {
		raw[i] = pullRowFromPostgres(r)
	}
	return raw, nil
}

func pgPullListByIssueIDs(ctx context.Context, exec db.Executor, issueIDs []string) ([]PullRecord, error) {
	rows, err := postgresQ(exec).PullListByIssueIDs(ctx, json.RawMessage(mustJSONStringSlice(issueIDs)))
	if err != nil {
		return nil, wrapErr("pull.by_issue_map", err)
	}
	raw := make([]pullRow, len(rows))
	for i, r := range rows {
		raw[i] = pullRowFromPostgres(r)
	}
	return pullRowsToRecords(raw)
}

func pgPullList(ctx context.Context, exec db.Executor) ([]pullRow, error) {
	rows, err := postgresQ(exec).PullList(ctx)
	if err != nil {
		return nil, wrapErr("pull.list", err)
	}
	raw := make([]pullRow, len(rows))
	for i, r := range rows {
		raw[i] = pullRowFromPostgres(r)
	}
	return raw, nil
}

func pgPullGetKnownEvents(ctx context.Context, exec db.Executor, pullID string) (string, error) {
	return postgresQ(exec).PullGetKnownEvents(ctx, pullID)
}

func pgPullSetKnownEvents(ctx context.Context, exec db.Executor, encoded, pullID string) error {
	return postgresQ(exec).PullSetKnownEvents(ctx, postgresgen.PullSetKnownEventsParams{
		KnownEvents: encoded,
		ID:          pullID,
	})
}
