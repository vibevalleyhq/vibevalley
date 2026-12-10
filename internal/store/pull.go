package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

// KnownPullEvent records a deduplicated webhook/polling event key for an open pull request.
type KnownPullEvent struct {
	Key         string  `json:"key"`
	BotRoundKey *string `json:"bot_round_key,omitempty"`
	BotRound    *int64  `json:"bot_round,omitempty"`
}

// PullRecord is the persistence view of a tracked pull request (`pull`).
type PullRecord struct {
	ID               string
	Platform         protocol.PublishPlatform
	Repo             string
	Number           int64
	URL              string
	Branch           string
	Base             string
	State            protocol.PullRequestState
	IssueID          *string
	CheckFingerprint string
	CheckRevision    int64
	CreatedAt        int64
	UpdatedAt        int64
}

// UpsertPullInput specifies the fields to insert or update a pull request row.
type UpsertPullInput struct {
	Platform protocol.PublishPlatform
	Repo     string
	Number   int64
	URL      string
	Branch   string
	Base     string
	State    protocol.PullRequestState
	IssueID  *string
	At       int64
}

// PrefersPullForIssue implements the ranking rule choosing the primary pull request for an issue
// (Open > newest updated_at > highest number).
func PrefersPullForIssue(candidate, current PullRecord) bool {
	candOpen := candidate.State == protocol.PullRequestStateOpen
	currOpen := current.State == protocol.PullRequestStateOpen
	if candOpen != currOpen {
		return candOpen
	}
	if candidate.UpdatedAt != current.UpdatedAt {
		return candidate.UpdatedAt > current.UpdatedAt
	}
	return candidate.Number >= current.Number
}

// PullRecordToSummary projects a PullRecord onto its protocol PullRequest summary.
func PullRecordToSummary(row PullRecord) protocol.PullRequest {
	return protocol.PullRequest{
		Url:    row.URL,
		Number: row.Number,
		State:  row.State,
	}
}

// PullService provides dual-backend persistence for tracked pull requests (`pull`).
type PullService struct {
	db *Database
}

func newPullService(d *Database) *PullService {
	return &PullService{db: d}
}

type pullRow struct {
	id               string
	platform         string
	repo             string
	number           int64
	url              string
	branch           string
	base             string
	state            string
	issueID          sql.NullString
	checkFingerprint string
	checkRevision    int64
	knownEvents      string
	createdAt        int64
	updatedAt        int64
}

func pullRowFromSQLite(r sqlitegen.Pull) pullRow {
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

func (r pullRow) toRecord() (PullRecord, error) {
	platform, err := parseEnum("pull.platform", r.platform, protocol.ParsePublishPlatform)
	if err != nil {
		return PullRecord{}, err
	}
	state, err := parseEnum("pull.state", r.state, protocol.ParsePullRequestState)
	if err != nil {
		return PullRecord{}, err
	}
	return PullRecord{
		ID:               r.id,
		Platform:         platform,
		Repo:             r.repo,
		Number:           r.number,
		URL:              r.url,
		Branch:           r.branch,
		Base:             r.base,
		State:            state,
		IssueID:          optStringPtr(r.issueID),
		CheckFingerprint: r.checkFingerprint,
		CheckRevision:    r.checkRevision,
		CreatedAt:        r.createdAt,
		UpdatedAt:        r.updatedAt,
	}, nil
}

func pullRowsToRecords(rows []pullRow) ([]PullRecord, error) {
	var out []PullRecord
	for _, r := range rows {
		rec, err := r.toRecord()
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, nil
}

func (s *PullService) Upsert(ctx context.Context, input UpsertPullInput) (PullRecord, error) {
	exec := s.db.writer()
	id := newUUIDv7()
	var (
		row pullRow
		err error
	)
	if isPostgres(exec) {
		row, err = pgPullUpsert(ctx, exec, id, input)
	} else {
		r, e := sqliteQ(exec).PullUpsert(ctx, sqlitegen.PullUpsertParams{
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
		err = e
		if err == nil {
			row = pullRowFromSQLite(r)
		}
	}
	if db.IsNotFound(err) {
		return PullRecord{}, errCustom("pull.upsert returned no row")
	}
	if err != nil {
		return PullRecord{}, wrapErr("pull.upsert", err)
	}
	return row.toRecord()
}

func (s *PullService) SetState(ctx context.Context, id string, state protocol.PullRequestState, at int64) (PullRecord, error) {
	exec := s.db.writer()
	var (
		row pullRow
		err error
	)
	if isPostgres(exec) {
		row, err = pgPullSetState(ctx, exec, state, at, id)
	} else {
		r, e := sqliteQ(exec).PullSetState(ctx, sqlitegen.PullSetStateParams{
			State:     string(state),
			UpdatedAt: at,
			ID:        id,
		})
		err = e
		if err == nil {
			row = pullRowFromSQLite(r)
		}
	}
	if db.IsNotFound(err) {
		return PullRecord{}, errNotFound("pull " + id + " not found")
	}
	if err != nil {
		return PullRecord{}, wrapErr("pull.set_state", err)
	}
	return row.toRecord()
}

func (s *PullService) ObserveChecks(ctx context.Context, id, fingerprint string, revision, at int64) (PullRecord, error) {
	exec := s.db.writer()
	var (
		row pullRow
		err error
	)
	if isPostgres(exec) {
		row, err = pgPullObserveChecks(ctx, exec, fingerprint, revision, at, id)
	} else {
		r, e := sqliteQ(exec).PullObserveChecks(ctx, sqlitegen.PullObserveChecksParams{
			CheckFingerprint: fingerprint,
			CheckRevision:    revision,
			UpdatedAt:        at,
			ID:               id,
		})
		err = e
		if err == nil {
			row = pullRowFromSQLite(r)
		}
	}
	if db.IsNotFound(err) {
		return PullRecord{}, errNotFound("pull " + id + " not found")
	}
	if err != nil {
		return PullRecord{}, wrapErr("pull.observe_checks", err)
	}
	return row.toRecord()
}

func (s *PullService) Find(ctx context.Context, repo string, number int64) (*PullRecord, error) {
	exec := s.db.reader()
	var (
		row pullRow
		err error
	)
	if isPostgres(exec) {
		row, err = pgPullFind(ctx, exec, repo, number)
	} else {
		r, e := sqliteQ(exec).PullFind(ctx, sqlitegen.PullFindParams{
			Repo:   repo,
			Number: number,
		})
		err = e
		if err == nil {
			row = pullRowFromSQLite(r)
		}
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("pull.find", err)
	}
	rec, err := row.toRecord()
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

func (s *PullService) Open(ctx context.Context) ([]PullRecord, error) {
	exec := s.db.reader()
	var raw []pullRow
	if isPostgres(exec) {
		var err error
		raw, err = pgPullListOpen(ctx, exec)
		if err != nil {
			return nil, err
		}
	} else {
		rows, err := sqliteQ(exec).PullListOpen(ctx)
		if err != nil {
			return nil, wrapErr("pull.open", err)
		}
		raw = make([]pullRow, len(rows))
		for i, r := range rows {
			raw[i] = pullRowFromSQLite(r)
		}
	}
	return pullRowsToRecords(raw)
}

func (s *PullService) ForIssue(ctx context.Context, issueID string) (*protocol.PullRequest, error) {
	exec := s.db.reader()
	ns := sql.NullString{String: issueID, Valid: true}
	var raw []pullRow
	if isPostgres(exec) {
		var err error
		raw, err = pgPullListByIssue(ctx, exec, ns)
		if err != nil {
			return nil, err
		}
	} else {
		rows, err := sqliteQ(exec).PullListByIssue(ctx, ns)
		if err != nil {
			return nil, wrapErr("pull.for_issue", err)
		}
		raw = make([]pullRow, len(rows))
		for i, r := range rows {
			raw[i] = pullRowFromSQLite(r)
		}
	}
	recs, err := pullRowsToRecords(raw)
	if err != nil || len(recs) == 0 {
		return nil, err
	}
	best := recs[0]
	for _, cand := range recs[1:] {
		if PrefersPullForIssue(cand, best) {
			best = cand
		}
	}
	summary := PullRecordToSummary(best)
	return &summary, nil
}

func (s *PullService) ByIssueMap(ctx context.Context, issueIDs []string) (map[string]protocol.PullRequest, error) {
	best := make(map[string]PullRecord)
	if len(issueIDs) == 0 {
		return make(map[string]protocol.PullRequest), nil
	}
	exec := s.db.reader()
	var (
		recs []PullRecord
		err  error
	)
	if isPostgres(exec) {
		recs, err = pgPullListByIssueIDs(ctx, exec, issueIDs)
	} else {
		recs, err = queryChunked(issueIDs, func(chunk []string) ([]PullRecord, error) {
			ns := make([]sql.NullString, len(chunk))
			for i, id := range chunk {
				ns[i] = sql.NullString{String: id, Valid: true}
			}
			rows, e := sqliteQ(exec).PullListByIssueIDs(ctx, ns)
			if e != nil {
				return nil, wrapErr("pull.by_issue_map", e)
			}
			raw := make([]pullRow, len(rows))
			for i, r := range rows {
				raw[i] = pullRowFromSQLite(r)
			}
			return pullRowsToRecords(raw)
		})
	}
	if err != nil {
		return nil, err
	}
	for _, r := range recs {
		if r.IssueID == nil {
			continue
		}
		iid := *r.IssueID
		if curr, ok := best[iid]; !ok || PrefersPullForIssue(r, curr) {
			best[iid] = r
		}
	}
	out := make(map[string]protocol.PullRequest, len(best))
	for iid, r := range best {
		out[iid] = PullRecordToSummary(r)
	}
	return out, nil
}

func (s *PullService) List(ctx context.Context) ([]PullRecord, error) {
	exec := s.db.reader()
	var raw []pullRow
	if isPostgres(exec) {
		var err error
		raw, err = pgPullList(ctx, exec)
		if err != nil {
			return nil, err
		}
	} else {
		rows, err := sqliteQ(exec).PullList(ctx)
		if err != nil {
			return nil, wrapErr("pull.list", err)
		}
		raw = make([]pullRow, len(rows))
		for i, r := range rows {
			raw[i] = pullRowFromSQLite(r)
		}
	}
	return pullRowsToRecords(raw)
}

func (s *PullService) KnownEvents(ctx context.Context, pullID string) ([]KnownPullEvent, error) {
	exec := s.db.reader()
	var (
		raw string
		err error
	)
	if isPostgres(exec) {
		raw, err = pgPullGetKnownEvents(ctx, exec, pullID)
	} else {
		raw, err = sqliteQ(exec).PullGetKnownEvents(ctx, pullID)
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("pull.known_events", err)
	}
	events, err := db.DecodeJSON[[]KnownPullEvent](raw)
	if err != nil {
		return nil, errCustom("corrupt pull.known_events JSON: " + err.Error())
	}
	return events, nil
}

func (s *PullService) KeepEvent(ctx context.Context, pullID, key string, botRoundKey *string, botRound *int64) error {
	_, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
		var (
			raw string
			err error
		)
		if isPostgres(tx) {
			raw, err = pgPullGetKnownEvents(ctx, tx, pullID)
		} else {
			raw, err = sqliteQ(tx).PullGetKnownEvents(ctx, pullID)
		}
		if db.IsNotFound(err) {
			return struct{}{}, nil
		}
		if err != nil {
			return struct{}{}, wrapErr("pull.keep_event.select", err)
		}
		events, err := db.DecodeJSON[[]KnownPullEvent](raw)
		if err != nil {
			return struct{}{}, errCustom("corrupt pull.known_events JSON: " + err.Error())
		}
		for _, e := range events {
			if e.Key == key {
				return struct{}{}, nil
			}
		}
		events = append(events, KnownPullEvent{
			Key:         key,
			BotRoundKey: botRoundKey,
			BotRound:    botRound,
		})
		encoded, err := db.EncodeJSON(events)
		if err != nil {
			return struct{}{}, wrapErr("pull.keep_event.encode", err)
		}
		if isPostgres(tx) {
			err = pgPullSetKnownEvents(ctx, tx, encoded, pullID)
		} else {
			err = sqliteQ(tx).PullSetKnownEvents(ctx, sqlitegen.PullSetKnownEventsParams{
				KnownEvents: encoded,
				ID:          pullID,
			})
		}
		return struct{}{}, wrapErr("pull.keep_event.update", err)
	})
	return err
}
