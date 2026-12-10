package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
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
	enabled   bool
	createdAt int64
	lastRun   sql.NullInt64
	setBy     string
	pending   bool
	revision  int64
}

func cronRowFromSQLite(r sqlitegen.Cron) cronRow {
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
		Enabled: r.enabled,
		Created: r.createdAt,
		LastRun: optInt64Ptr(r.lastRun),
		By:      by,
		Pending: r.pending,
	}, nil
}

func cronGetImpl(ctx context.Context, exec db.Executor, id string) (*cronRow, error) {
	if isPostgres(exec) {
		return pgCronGet(ctx, exec, id)
	}
	r, err := sqliteQ(exec).CronGet(ctx, id)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	row := cronRowFromSQLite(r)
	return &row, nil
}

func cronUpsertImpl(ctx context.Context, exec db.Executor, c *protocol.Cron, issueID *string) error {
	spec, err := db.EncodeJSON(c.When)
	if err != nil {
		return wrapErr("cron.upsert", err)
	}
	if isPostgres(exec) {
		err = pgCronUpsert(ctx, exec, c, issueID, spec)
	} else {
		err = sqliteQ(exec).CronUpsert(ctx, sqlitegen.CronUpsertParams{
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
	return wrapErr("cron.upsert", err)
}

func cronUpsertCheckedImpl(ctx context.Context, exec db.Executor, c *protocol.Cron, issueID *string, expectedRevision *int64) (int64, error) {
	spec, err := db.EncodeJSON(c.When)
	if expectedRevision == nil {
		if err != nil {
			return 0, wrapErr("cron.insert_checked", err)
		}
		if isPostgres(exec) {
			err = pgCronInsert(ctx, exec, c, issueID, spec)
		} else {
			err = sqliteQ(exec).CronInsert(ctx, sqlitegen.CronInsertParams{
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
		if err != nil {
			return 0, wrapErr("cron.insert_checked", err)
		}
		return 1, nil
	}
	if err != nil {
		return 0, wrapErr("cron cas update", err)
	}
	var nextRev int64
	if isPostgres(exec) {
		nextRev, err = pgCronUpdateCAS(ctx, exec, c, issueID, spec, *expectedRevision)
	} else {
		nextRev, err = sqliteQ(exec).CronUpdateCAS(ctx, sqlitegen.CronUpdateCASParams{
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
			Revision:  *expectedRevision,
		})
	}
	if db.IsNotFound(err) {
		var actual *int64
		if existing, getErr := cronGetImpl(ctx, exec, c.Id); getErr == nil && existing != nil {
			v := existing.revision
			actual = &v
		}
		return 0, wrapErr("cron cas update", &db.RevisionConflictError{
			Table:    "cron",
			ID:       c.Id,
			Expected: *expectedRevision,
			Actual:   actual,
		})
	}
	if err != nil {
		return 0, wrapErr("cron cas update", err)
	}
	return nextRev, nil
}

func (s *CronService) List(ctx context.Context) ([]protocol.Cron, error) {
	exec := s.db.reader()
	var raw []cronRow
	if isPostgres(exec) {
		var err error
		raw, err = pgCronList(ctx, exec)
		if err != nil {
			return nil, err
		}
	} else {
		rows, err := sqliteQ(exec).CronList(ctx)
		if err != nil {
			return nil, wrapErr("cron.list", err)
		}
		raw = make([]cronRow, len(rows))
		for i, r := range rows {
			raw[i] = cronRowFromSQLite(r)
		}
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
	r, err := cronGetImpl(ctx, s.db.reader(), id)
	if err != nil {
		return nil, 0, wrapErr("cron.get_with_revision", err)
	}
	if r == nil {
		return nil, 0, nil
	}
	c, err := r.toProtocol()
	if err != nil {
		return nil, 0, err
	}
	return &c, r.revision, nil
}

func (s *CronService) IssueOfCron(ctx context.Context, cronID string) (*string, error) {
	exec := s.db.reader()
	var (
		ns  sql.NullString
		err error
	)
	if isPostgres(exec) {
		ns, err = pgCronIssueOfCron(ctx, exec, cronID)
	} else {
		ns, err = sqliteQ(exec).CronIssueOfCron(ctx, cronID)
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("cron.issue_of_cron", err)
	}
	return optStringPtr(ns), nil
}

func (s *CronService) CronOfIssue(ctx context.Context, issueID string) (*string, error) {
	exec := s.db.reader()
	ns := sql.NullString{String: issueID, Valid: true}
	var (
		id  string
		err error
	)
	if isPostgres(exec) {
		id, err = pgCronOfIssue(ctx, exec, ns)
	} else {
		id, err = sqliteQ(exec).CronOfIssue(ctx, ns)
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("cron.cron_of_issue", err)
	}
	return &id, nil
}

func (s *CronService) CronByIssueMap(ctx context.Context) (map[string]string, error) {
	exec := s.db.reader()
	out := make(map[string]string)
	if isPostgres(exec) {
		return pgCronByIssueMap(ctx, exec)
	}
	rows, err := sqliteQ(exec).CronByIssueMap(ctx)
	if err != nil {
		return nil, wrapErr("cron.by_issue_map", err)
	}
	for _, r := range rows {
		if r.IssueID.Valid {
			out[r.IssueID.String] = r.ID
		}
	}
	return out, nil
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
		r, err := cronGetImpl(ctx, tx, id)
		if err != nil {
			return nil, wrapErr("cron.mutate_cas.select", err)
		}
		if r == nil {
			return nil, nil
		}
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
			var err error
			if isPostgres(tx) {
				err = pgCronClearIssueOther(ctx, tx, issueID, id)
			} else {
				err = sqliteQ(tx).CronClearIssueOther(ctx, sqlitegen.CronClearIssueOtherParams{
					IssueID: nullString(issueID),
					ID:      id,
				})
			}
			if err != nil {
				return struct{}{}, wrapErr("cron.set_issue.clear", err)
			}
		}
		var err error
		if isPostgres(tx) {
			err = pgCronSetIssue(ctx, tx, issueID, id)
		} else {
			err = sqliteQ(tx).CronSetIssue(ctx, sqlitegen.CronSetIssueParams{
				IssueID: nullString(issueID),
				ID:      id,
			})
		}
		return struct{}{}, wrapErr("update cron.issue_id", err)
	})
	return err
}

func (s *CronService) Remove(ctx context.Context, id string) error {
	exec := s.db.writer()
	var err error
	if isPostgres(exec) {
		err = pgCronDelete(ctx, exec, id)
	} else {
		err = sqliteQ(exec).CronDelete(ctx, id)
	}
	return wrapErr("delete cron", err)
}
