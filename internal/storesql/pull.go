package storesql

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/db"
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

func scanPullRows(rows *sql.Rows) ([]PullRecord, error) {
	defer rows.Close()
	var out []PullRecord
	for rows.Next() {
		var r pullRow
		if err := rows.Scan(
			&r.id, &r.platform, &r.repo, &r.number, &r.url, &r.branch, &r.base, &r.state,
			&r.issueID, &r.checkFingerprint, &r.checkRevision, &r.knownEvents, &r.createdAt, &r.updatedAt,
		); err != nil {
			return nil, wrapErr("pull.scan", err)
		}
		rec, err := r.toRecord()
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, wrapErr("pull.rows", rows.Err())
}

func (s *PullService) Upsert(ctx context.Context, input UpsertPullInput) (PullRecord, error) {
	emptyEvents, err := db.JSONVal([]KnownPullEvent{})
	if err != nil {
		return PullRecord{}, wrapErr("pull.upsert.encode", err)
	}
	setter := db.NewSetter().
		Set("id", db.TextVal(newUUIDv7())).
		Set("platform", db.TextVal(string(input.Platform))).
		Set("repo", db.TextVal(input.Repo)).
		Set("number", db.IntVal(input.Number)).
		Set("url", db.TextVal(input.URL)).
		Set("branch", db.TextVal(input.Branch)).
		Set("base", db.TextVal(input.Base)).
		Set("state", db.TextVal(string(input.State))).
		Set("issue_id", db.OptTextVal(input.IssueID)).
		Set("check_fingerprint", db.TextVal("")).
		Set("check_revision", db.IntVal(0)).
		Set("known_events", emptyEvents).
		Set("created_at", db.IntVal(input.At)).
		Set("updated_at", db.IntVal(input.At))

	spec := db.NewUpsertSpec().
		UpdateCols("platform", "url", "branch", "base", "state", "updated_at").
		SetRaw("issue_id", `COALESCE(EXCLUDED."issue_id", "pull"."issue_id")`)
	if input.State != protocol.PullRequestStateOpen {
		spec.SetVal("known_events", emptyEvents)
	}

	sqlStr, args, err := db.BuildUpsert(s.db.Backend(), tblPull, []string{"repo", "number"}, setter, spec, true)
	if err != nil {
		return PullRecord{}, wrapErr("pull.upsert.build", err)
	}
	rows, err := s.db.writer().QueryVal(ctx, sqlStr, args...)
	if err != nil {
		return PullRecord{}, wrapErr("pull.upsert", err)
	}
	recs, err := scanPullRows(rows)
	if err != nil {
		return PullRecord{}, err
	}
	if len(recs) == 0 {
		return PullRecord{}, errCustom("pull.upsert returned no row")
	}
	return recs[0], nil
}

func (s *PullService) SetState(ctx context.Context, id string, state protocol.PullRequestState, at int64) (PullRecord, error) {
	setter := db.NewSetter().
		Set("state", db.TextVal(string(state))).
		Set("updated_at", db.IntVal(at))
	if state != protocol.PullRequestStateOpen {
		emptyEvents, err := db.JSONVal([]KnownPullEvent{})
		setter.SetErr("known_events", emptyEvents, err)
	}
	sqlStr, args, err := db.BuildUpdate(s.db.Backend(), db.From(tblPull).WhereEq("id", db.TextVal(id)), setter, true)
	if err != nil {
		return PullRecord{}, wrapErr("pull.set_state.build", err)
	}
	rows, err := s.db.writer().QueryVal(ctx, sqlStr, args...)
	if err != nil {
		return PullRecord{}, wrapErr("pull.set_state", err)
	}
	recs, err := scanPullRows(rows)
	if err != nil {
		return PullRecord{}, err
	}
	if len(recs) == 0 {
		return PullRecord{}, errNotFound("pull " + id + " not found")
	}
	return recs[0], nil
}

func (s *PullService) ObserveChecks(ctx context.Context, id, fingerprint string, revision, at int64) (PullRecord, error) {
	setter := db.NewSetter().
		Set("check_fingerprint", db.TextVal(fingerprint)).
		Set("check_revision", db.IntVal(revision)).
		Set("updated_at", db.IntVal(at))
	sqlStr, args, err := db.BuildUpdate(s.db.Backend(), db.From(tblPull).WhereEq("id", db.TextVal(id)), setter, true)
	if err != nil {
		return PullRecord{}, wrapErr("pull.observe_checks.build", err)
	}
	rows, err := s.db.writer().QueryVal(ctx, sqlStr, args...)
	if err != nil {
		return PullRecord{}, wrapErr("pull.observe_checks", err)
	}
	recs, err := scanPullRows(rows)
	if err != nil {
		return PullRecord{}, err
	}
	if len(recs) == 0 {
		return PullRecord{}, errNotFound("pull " + id + " not found")
	}
	return recs[0], nil
}

func (s *PullService) Find(ctx context.Context, repo string, number int64) (*PullRecord, error) {
	rows, err := db.From(tblPull).
		WhereEq("repo", db.TextVal(repo)).
		WhereEq("number", db.IntVal(number)).
		Limit(1).
		QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("pull.find", err)
	}
	recs, err := scanPullRows(rows)
	if err != nil || len(recs) == 0 {
		return nil, err
	}
	return &recs[0], nil
}

func (s *PullService) Open(ctx context.Context) ([]PullRecord, error) {
	rows, err := db.From(tblPull).
		WhereEq("state", db.TextVal(string(protocol.PullRequestStateOpen))).
		OrderAsc("created_at").
		OrderAsc("id").
		QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("pull.open", err)
	}
	return scanPullRows(rows)
}

func (s *PullService) ForIssue(ctx context.Context, issueID string) (*protocol.PullRequest, error) {
	rows, err := db.From(tblPull).WhereEq("issue_id", db.TextVal(issueID)).QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("pull.for_issue", err)
	}
	recs, err := scanPullRows(rows)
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
	recs, err := queryChunked(issueIDs, func(chunk []string) ([]PullRecord, error) {
		rows, err := db.From(tblPull).WhereInStrings("issue_id", chunk).QueryRows(ctx, s.db.reader())
		if err != nil {
			return nil, wrapErr("pull.by_issue_map", err)
		}
		return scanPullRows(rows)
	})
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
	rows, err := db.From(tblPull).OrderAsc("created_at").OrderAsc("id").QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("pull.list", err)
	}
	return scanPullRows(rows)
}

func (s *PullService) KnownEvents(ctx context.Context, pullID string) ([]KnownPullEvent, error) {
	rows, err := db.From(tblPull).WhereEq("id", db.TextVal(pullID)).Limit(1).QueryRows(ctx, s.db.reader(), "known_events")
	if err != nil {
		return nil, wrapErr("pull.known_events", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, wrapErr("pull.known_events.rows", rows.Err())
	}
	var raw string
	if err := rows.Scan(&raw); err != nil {
		return nil, wrapErr("pull.known_events.scan", err)
	}
	events, err := db.DecodeJSON[[]KnownPullEvent](raw)
	if err != nil {
		return nil, errCustom("corrupt pull.known_events JSON: " + err.Error())
	}
	return events, nil
}

func (s *PullService) KeepEvent(ctx context.Context, pullID, key string, botRoundKey *string, botRound *int64) error {
	_, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
		rows, err := db.From(tblPull).WhereEq("id", db.TextVal(pullID)).Limit(1).QueryRows(ctx, tx, "known_events")
		if err != nil {
			return struct{}{}, wrapErr("pull.keep_event.select", err)
		}
		var raw string
		found := false
		if rows.Next() {
			found = true
			if err := rows.Scan(&raw); err != nil {
				rows.Close()
				return struct{}{}, wrapErr("pull.keep_event.scan", err)
			}
		}
		rows.Close()
		if !found {
			return struct{}{}, nil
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
		val, err := db.JSONVal(events)
		if err != nil {
			return struct{}{}, wrapErr("pull.keep_event.encode", err)
		}
		_, err = db.ExecUpdate(ctx, tx, db.From(tblPull).WhereEq("id", db.TextVal(pullID)), db.NewSetter().Set("known_events", val))
		return struct{}{}, wrapErr("pull.keep_event.update", err)
	})
	return err
}
