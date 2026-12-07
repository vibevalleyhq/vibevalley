package storesql

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/db"
)

// CronService provides dual-backend persistence for scheduled cron rows (`cron`).
type CronService struct {
	db    *Database
	locks *db.KeyLock[string]
}

func newCronService(d *Database) *CronService {
	return &CronService{
		db:    d,
		locks: db.NewKeyLock[string](),
	}
}

type cronRow struct {
	id        string
	name      string
	body      string
	channelID string
	agent     sql.NullString
	repo      sql.NullString
	issueID   sql.NullString
	spec      string
	tz        string
	enabled   sqlBool
	createdAt int64
	lastRun   sql.NullInt64
	setBy     string
	pending   sqlBool
	revision  int64
}

func (r cronRow) toProtocol() (protocol.Cron, error) {
	when, err := db.DecodeJSON[protocol.CronWhen](r.spec)
	if err != nil {
		return protocol.Cron{}, errCustom("corrupt cron.spec JSON: " + err.Error())
	}
	by, err := parseEnum("cron.set_by", r.setBy, protocol.ParseActorKind)
	if err != nil {
		return protocol.Cron{}, err
	}
	return protocol.Cron{
		Id:      r.id,
		Name:    r.name,
		Text:    r.body,
		Channel: r.channelID,
		Agent:   optStringPtr(r.agent),
		Repo:    optStringPtr(r.repo),
		When:    when,
		Tz:      r.tz,
		Enabled: bool(r.enabled),
		Created: r.createdAt,
		LastRun: optInt64Ptr(r.lastRun),
		By:      by,
		Pending: bool(r.pending),
	}, nil
}

func scanCronRows(rows *sql.Rows) ([]cronRow, error) {
	defer rows.Close()
	var out []cronRow
	for rows.Next() {
		var r cronRow
		if err := rows.Scan(
			&r.id, &r.name, &r.body, &r.channelID, &r.agent, &r.repo, &r.issueID,
			&r.spec, &r.tz, &r.enabled, &r.createdAt, &r.lastRun, &r.setBy, &r.pending, &r.revision,
		); err != nil {
			return nil, wrapErr("cron.scan", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapErr("cron.rows", err)
	}
	return out, nil
}

func cronFieldsSetter(s *db.RowSetter, c *protocol.Cron, issueID *string) *db.RowSetter {
	specVal, err := db.JSONVal(c.When)
	return s.
		Set("name", db.TextVal(c.Name)).
		Set("body", db.TextVal(c.Text)).
		Set("channel_id", db.TextVal(c.Channel)).
		Set("agent", db.OptTextVal(c.Agent)).
		Set("repo", db.OptTextVal(c.Repo)).
		Set("issue_id", db.OptTextVal(issueID)).
		SetErr("spec", specVal, err).
		Set("tz", db.TextVal(c.Tz)).
		Set("enabled", db.BoolVal(c.Enabled)).
		Set("created_at", db.IntVal(c.Created)).
		Set("last_run", db.OptIntVal(c.LastRun)).
		Set("set_by", db.TextVal(string(c.By))).
		Set("pending", db.BoolVal(c.Pending))
}

func cronUpsertImpl(ctx context.Context, exec db.Executor, c *protocol.Cron, issueID *string) error {
	setter := cronFieldsSetter(db.NewSetter().Set("id", db.TextVal(c.Id)), c, issueID).
		Set("revision", db.IntVal(1))
	spec := db.NewUpsertSpec().
		UpdateCols(
			"name", "body", "channel_id", "agent", "repo", "issue_id",
			"spec", "tz", "enabled", "last_run", "set_by", "pending",
		).
		Increment("revision", 1)
	_, err := db.ExecUpsert(ctx, exec, tblCron, []string{"id"}, setter, spec)
	return wrapErr("cron.upsert", err)
}

func cronUpsertCheckedImpl(ctx context.Context, exec db.Executor, c *protocol.Cron, issueID *string, expectedRevision *int64) (int64, error) {
	if expectedRevision == nil {
		setter := cronFieldsSetter(db.NewSetter().Set("id", db.TextVal(c.Id)), c, issueID).
			Set("revision", db.IntVal(1))
		if _, err := db.ExecInsert(ctx, exec, tblCron, setter); err != nil {
			return 0, wrapErr("cron.insert_checked", err)
		}
		return 1, nil
	}
	setter := cronFieldsSetter(db.NewSetter(), c, issueID)
	return execCASUpdate(ctx, exec, "cron", tblCron, "id", "revision", c.Id, *expectedRevision, setter)
}

func (s *CronService) List(ctx context.Context) ([]protocol.Cron, error) {
	rows, err := db.From(tblCron).OrderAsc("id").QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("cron.list", err)
	}
	raw, err := scanCronRows(rows)
	if err != nil {
		return nil, err
	}
	out := make([]protocol.Cron, 0, len(raw))
	for _, r := range raw {
		c, err := r.toProtocol()
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func (s *CronService) GetWithRevision(ctx context.Context, id string) (*protocol.Cron, int64, error) {
	rows, err := db.From(tblCron).WhereEq("id", db.TextVal(id)).Limit(1).QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, 0, wrapErr("cron.get_with_revision", err)
	}
	raw, err := scanCronRows(rows)
	if err != nil || len(raw) == 0 {
		return nil, 0, err
	}
	c, err := raw[0].toProtocol()
	if err != nil {
		return nil, 0, err
	}
	return &c, raw[0].revision, nil
}

func (s *CronService) IssueOfCron(ctx context.Context, cronID string) (*string, error) {
	rows, err := db.From(tblCron).WhereEq("id", db.TextVal(cronID)).Limit(1).QueryRows(ctx, s.db.reader(), "issue_id")
	if err != nil {
		return nil, wrapErr("cron.issue_of_cron", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, wrapErr("cron.issue_of_cron.rows", rows.Err())
	}
	var ns sql.NullString
	if err := rows.Scan(&ns); err != nil {
		return nil, wrapErr("cron.issue_of_cron.scan", err)
	}
	return optStringPtr(ns), nil
}

func (s *CronService) CronOfIssue(ctx context.Context, issueID string) (*string, error) {
	rows, err := db.From(tblCron).WhereEq("issue_id", db.TextVal(issueID)).Limit(1).QueryRows(ctx, s.db.reader(), "id")
	if err != nil {
		return nil, wrapErr("cron.cron_of_issue", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, wrapErr("cron.cron_of_issue.rows", rows.Err())
	}
	var id string
	if err := rows.Scan(&id); err != nil {
		return nil, wrapErr("cron.cron_of_issue.scan", err)
	}
	return &id, nil
}

func (s *CronService) CronByIssueMap(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.reader().QueryVal(ctx, `SELECT "id", "issue_id" FROM "cron" WHERE "issue_id" IS NOT NULL`)
	if err != nil {
		return nil, wrapErr("cron.by_issue_map", err)
	}
	defer rows.Close()
	out := make(map[string]string)
	for rows.Next() {
		var cronID string
		var issueID sql.NullString
		if err := rows.Scan(&cronID, &issueID); err != nil {
			return nil, wrapErr("cron.by_issue_map.scan", err)
		}
		if issueID.Valid {
			out[issueID.String] = cronID
		}
	}
	return out, wrapErr("cron.by_issue_map.rows", rows.Err())
}

func (s *CronService) Upsert(ctx context.Context, c *protocol.Cron, issueID *string) error {
	return cronUpsertImpl(ctx, s.db.writer(), c, issueID)
}

func (s *CronService) UpsertInTx(ctx context.Context, tx *db.Tx, c *protocol.Cron, issueID *string) error {
	return cronUpsertImpl(ctx, tx, c, issueID)
}

func (s *CronService) UpsertChecked(ctx context.Context, c *protocol.Cron, issueID *string, expectedRevision *int64) (int64, error) {
	rev, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (int64, error) {
		return cronUpsertCheckedImpl(ctx, tx, c, issueID, expectedRevision)
	})
	return rev, err
}

// MutateCAS mutates a stored cron under a sharded per-cron lock with automatic CAS retry.
func (s *CronService) MutateCAS(ctx context.Context, id string, mutate func(*protocol.Cron)) (*protocol.Cron, error) {
	unlock := s.locks.Lock(id)
	defer unlock()
	res, _, err := db.RunTxRetry(ctx, s.db.Pool(), db.TxOptions{
		MaxAttempts: DefaultCASAttempts,
		IsRetryable: IsRevisionConflict,
	}, func(tx *db.Tx) (*protocol.Cron, error) {
		rows, err := db.From(tblCron).WhereEq("id", db.TextVal(id)).Limit(1).QueryRows(ctx, tx)
		if err != nil {
			return nil, wrapErr("cron.mutate_cas.select", err)
		}
		raw, err := scanCronRows(rows)
		if err != nil || len(raw) == 0 {
			return nil, err
		}
		r := raw[0]
		c, err := r.toProtocol()
		if err != nil {
			return nil, err
		}
		mutate(&c)
		rev := r.revision
		if _, err := cronUpsertCheckedImpl(ctx, tx, &c, optStringPtr(r.issueID), &rev); err != nil {
			return nil, err
		}
		return &c, nil
	})
	return res, err
}

func (s *CronService) SetIssue(ctx context.Context, id string, issueID *string) error {
	_, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
		if issueID != nil {
			_, err := db.ExecUpdate(
				ctx, tx,
				db.From(tblCron).WhereEq("issue_id", db.TextVal(*issueID)).WhereNe("id", db.TextVal(id)),
				db.NewSetter().Set("issue_id", db.NullVal()),
			)
			if err != nil {
				return struct{}{}, wrapErr("cron.set_issue.clear", err)
			}
		}
		return struct{}{}, updateColByID(ctx, tx, tblCron, "id", id, "issue_id", db.OptTextVal(issueID))
	})
	return err
}

func (s *CronService) Remove(ctx context.Context, id string) error {
	return deleteByID(ctx, s.db.writer(), tblCron, "id", id)
}
