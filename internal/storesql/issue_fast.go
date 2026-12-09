package storesql

import (
	"context"
	"fmt"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/db"
)

// MaxNumber returns COALESCE(MAX(number), 0) from the issue table in O(1) via the UNIQUE(number) index.
func (s *IssueService) MaxNumber(ctx context.Context) (int64, error) {
	rq := db.NewRawQuery(s.db.reader().Backend()).SQL(`SELECT COALESCE(MAX("number"), 0) FROM "issue"`)
	rows, err := rq.QueryRows(ctx, s.db.reader())
	if err != nil {
		return 0, wrapErr("issue.max_number", err)
	}
	defer rows.Close()
	var maxN int64
	if rows.Next() {
		if err := rows.Scan(&maxN); err != nil {
			return 0, wrapErr("issue.max_number.scan", err)
		}
	}
	return maxN, rows.Err()
}

// ListOpen returns all non-closed issues (closed_at IS NULL) ordered by number ASC,
// leveraging the issue_open_number partial index without loading historical closed issues.
func (s *IssueService) ListOpen(ctx context.Context) ([]protocol.Issue, error) {
	exec := s.db.reader()
	rq := db.NewRawQuery(exec.Backend()).
		SQL(issueWithNoteSelectFrom()).
		SQL(` WHERE i."closed_at" IS NULL ORDER BY i."number" ASC`)
	rows, err := rq.QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("issue.list_open", err)
	}
	raw, err := scanIssuesWithNote(rows)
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
	switch table {
	case "issue", "session", "channel", "agent", "repo", "note", "media_job":
	default:
		return 0, fmt.Errorf("storesql: unsupported count table %q", table)
	}
	rq := db.NewRawQuery(d.reader().Backend()).SQL(fmt.Sprintf(`SELECT COUNT(*) FROM "%s"`, table))
	rows, err := rq.QueryRows(ctx, d.reader())
	if err != nil {
		return 0, wrapErr("db.table_count", err)
	}
	defer rows.Close()
	var n int64
	if rows.Next() {
		if err := rows.Scan(&n); err != nil {
			return 0, wrapErr("db.table_count.scan", err)
		}
	}
	if n < 0 {
		n = 0
	}
	return uint32(n), rows.Err()
}

// MaxSeqValue returns the current persisted maximum value in seq_counter for seeding atomic slice seqs.
func (d *Database) MaxSeqValue(ctx context.Context) int64 {
	rq := db.NewRawQuery(d.reader().Backend()).SQL(`SELECT COALESCE(MAX("value"), 0) FROM "seq_counter"`)
	rows, err := rq.QueryRows(ctx, d.reader())
	if err != nil {
		return 0
	}
	defer rows.Close()
	var n int64
	if rows.Next() {
		_ = rows.Scan(&n)
	}
	return n
}
