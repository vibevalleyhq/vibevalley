package store

import (
	"context"
	"fmt"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// MaxNumber returns COALESCE(MAX(number), 0) from the issue table in O(1) via the UNIQUE(number) index.
func (s *IssueService) MaxNumber(ctx context.Context) (int64, error) {
	exec := s.db.reader()
	var (
		maxN int64
		err  error
	)
	if isPostgres(exec) {
		maxN, err = pgIssueMaxNumber(ctx, exec)
	} else {
		maxN, err = sqliteQ(exec).IssueMaxNumber(ctx)
	}
	if err != nil {
		return 0, wrapErr("issue.max_number", err)
	}
	return maxN, nil
}

// ListOpen returns all non-closed issues (closed_at IS NULL) ordered by number ASC,
// leveraging the issue_open_number partial index without loading historical closed issues.
func (s *IssueService) ListOpen(ctx context.Context) ([]protocol.Issue, error) {
	exec := s.db.reader()
	raw, err := listOpenIssuesRawImpl(ctx, exec, "issue.list_open")
	if err != nil {
		return nil, err
	}
	out := make([]protocol.Issue, len(raw))
	for i := range raw {
		out[i] = raw[i].issue
	}
	if err := hydrateIssueLinks(ctx, exec, out); err != nil {
		return nil, err
	}
	return out, nil
}

// TableCount returns SELECT COUNT(*) for an allowlisted table name without decoding row structs.
func (d *Database) TableCount(ctx context.Context, table string) (uint32, error) {
	exec := d.reader()
	var (
		n   int64
		err error
	)
	if isPostgres(exec) {
		n, err = pgDatabaseTableCount(ctx, exec, table)
	} else {
		q := sqliteQ(exec)
		switch table {
		case "issue":
			n, err = q.IssueCountTableIssue(ctx)
		case "session":
			n, err = q.IssueCountTableSession(ctx)
		case "channel":
			n, err = q.IssueCountTableChannel(ctx)
		case "note":
			n, err = q.IssueCountTableNote(ctx)
		case "media_job":
			n, err = q.IssueCountTableMediaJob(ctx)
		default:
			return 0, fmt.Errorf("storesql: unsupported count table %q", table)
		}
	}
	if err != nil {
		return 0, wrapErr("db.table_count", err)
	}
	if n < 0 {
		n = 0
	}
	return uint32(n), nil
}

// MaxSeqValue returns the current persisted maximum value in seq_counter for seeding atomic slice seqs.
func (d *Database) MaxSeqValue(ctx context.Context) int64 {
	exec := d.reader()
	var (
		n   int64
		err error
	)
	if isPostgres(exec) {
		n, err = pgIssueMaxSeqCounterValue(ctx, exec)
	} else {
		n, err = sqliteQ(exec).IssueMaxSeqCounterValue(ctx)
	}
	if err != nil {
		return 0
	}
	return n
}
