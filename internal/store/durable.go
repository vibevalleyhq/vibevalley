package store

import (
	"context"
	"database/sql"
	"errors"
	"math"

	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

// Domain value types for the 6 durable agent tables (`durable_conversation`,
// `durable_entry`, `durable_document`, `durable_submission`, `durable_task`, `durable_signal`).

type DurableConversationRecord struct {
	ID               string
	OwnerTaskID      string
	ParentID         string
	ForkEntrySeq     int64
	HeadSeq          int64
	NextSeq          int64
	ProviderAffinity string
	MetadataJSON     string
	CreatedAtMs      int64
	UpdatedAtMs      int64
}

type DurableEntryRecord struct {
	ConversationID string
	Seq            int64
	Kind           string
	PayloadJSON    string
	CreatedAtMs    int64
}

type DurableDocumentRecord struct {
	ScopeKind   string
	ScopeID     string
	DocKind     string
	Rev         int64
	StateJSON   string
	UpdatedAtMs int64
}

type DurableSubmissionRecord struct {
	ID             string
	ConversationID string
	RequestID      string
	Kind           string
	Status         string
	PayloadJSON    string
	NotifyTaskID   string
	ResultJSON     string
	CreatedAtMs    int64
	UpdatedAtMs    int64
}

type DurableTaskRecord struct {
	ID              string
	ConversationID  string
	OwnerTaskID     string
	DedupKey        string
	Kind            string
	IsModelTask     bool
	Status          string
	TerminalReason  string
	RestartCount    int32
	RestartLimit    int32
	PhaseName       string
	CheckpointJSON  string
	WakeUntilMs     int64
	WaitMode        string
	WaitTaskIDsJSON string
	WaitSignalName  string
	MemoJSON        string
	ResultJSON      string
	ErrorText       string
	CreatedAtMs     int64
	UpdatedAtMs     int64
}

type DurableSignalRecord struct {
	ID           string
	InsertSeq    int64
	TaskID       string
	SignalName   string
	SignalKey    string
	PayloadJSON  string
	Consumed     bool
	ConsumedAtMs int64
	CreatedAtMs  int64
}

// DurableStore provides pure dual-backend persistence over all 6 durable agent tables.
type DurableStore struct {
	pool *db.SqlPool
}

// NewDurableStore constructs a DurableStore over pool.
func NewDurableStore(pool *db.SqlPool) *DurableStore {
	return &DurableStore{pool: pool}
}

func clampInt32(n int) int32 {
	if n > math.MaxInt32 {
		return math.MaxInt32
	}
	if n < math.MinInt32 {
		return math.MinInt32
	}
	return int32(n)
}

// ── Conversations ────────────────────────────────────────────────────────────

func (s *DurableStore) UpsertConversation(ctx context.Context, c DurableConversationRecord) error {
	p := sqlitegen.DurableUpsertConversationParams{
		ID: c.ID, OwnerTaskID: c.OwnerTaskID, ParentID: c.ParentID,
		ForkEntrySeq: c.ForkEntrySeq, HeadSeq: c.HeadSeq, NextSeq: c.NextSeq,
		ProviderAffinity: c.ProviderAffinity, MetadataJson: c.MetadataJSON,
		CreatedAtMs: c.CreatedAtMs, UpdatedAtMs: c.UpdatedAtMs,
	}
	exec := s.pool.Writer()
	var err error
	if isPostgres(exec) {
		err = pgDurableUpsertConversation(ctx, exec, p)
	} else {
		err = sqliteQ(exec).DurableUpsertConversation(ctx, p)
	}
	return wrapErr("upsert durable_conversation", err)
}

func (s *DurableStore) GetConversation(ctx context.Context, id string) (*DurableConversationRecord, error) {
	exec := s.pool.Reader()
	var (
		r   sqlitegen.DurableConversation
		err error
	)
	if isPostgres(exec) {
		r, err = pgDurableGetConversation(ctx, exec, id)
	} else {
		r, err = sqliteQ(exec).DurableGetConversation(ctx, id)
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("get durable_conversation", err)
	}
	return &DurableConversationRecord{
		ID: r.ID, OwnerTaskID: r.OwnerTaskID, ParentID: r.ParentID,
		ForkEntrySeq: r.ForkEntrySeq, HeadSeq: r.HeadSeq, NextSeq: r.NextSeq,
		ProviderAffinity: r.ProviderAffinity, MetadataJSON: r.MetadataJson,
		CreatedAtMs: r.CreatedAtMs, UpdatedAtMs: r.UpdatedAtMs,
	}, nil
}

// ── Entries ──────────────────────────────────────────────────────────────────

func (s *DurableStore) AppendEntry(ctx context.Context, e DurableEntryRecord) error {
	p := sqlitegen.DurableInsertEntryParams{
		ConversationID: e.ConversationID, Seq: e.Seq, Kind: e.Kind,
		PayloadJson: e.PayloadJSON, CreatedAtMs: e.CreatedAtMs,
	}
	exec := s.pool.Writer()
	var err error
	if isPostgres(exec) {
		err = pgDurableInsertEntry(ctx, exec, p)
	} else {
		err = sqliteQ(exec).DurableInsertEntry(ctx, p)
	}
	return wrapErr("append durable_entry", err)
}

func (s *DurableStore) ListEntries(ctx context.Context, conversationID string, afterSeq int64, limit int) ([]DurableEntryRecord, error) {
	exec := s.pool.Reader()
	var (
		rows []sqlitegen.DurableEntry
		err  error
	)
	if isPostgres(exec) {
		rows, err = pgDurableListEntries(ctx, exec, conversationID, afterSeq, limit)
	} else if limit > 0 {
		rows, err = sqliteQ(exec).DurableListEntriesAfterLimit(ctx, sqlitegen.DurableListEntriesAfterLimitParams{
			ConversationID: conversationID, Seq: afterSeq, Limit: int64(limit),
		})
	} else {
		rows, err = sqliteQ(exec).DurableListEntriesAfter(ctx, sqlitegen.DurableListEntriesAfterParams{
			ConversationID: conversationID, Seq: afterSeq,
		})
	}
	if err != nil {
		return nil, wrapErr("list durable_entry", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]DurableEntryRecord, len(rows))
	for i, r := range rows {
		out[i] = DurableEntryRecord{
			ConversationID: r.ConversationID, Seq: r.Seq, Kind: r.Kind,
			PayloadJSON: r.PayloadJson, CreatedAtMs: r.CreatedAtMs,
		}
	}
	return out, nil
}

// ── Documents (CAS) ──────────────────────────────────────────────────────────

func (s *DurableStore) GetDocument(ctx context.Context, scopeKind, scopeID, docKind string) (*DurableDocumentRecord, error) {
	p := sqlitegen.DurableGetDocumentParams{ScopeKind: scopeKind, ScopeID: scopeID, DocKind: docKind}
	exec := s.pool.Reader()
	var (
		r   sqlitegen.DurableDocument
		err error
	)
	if isPostgres(exec) {
		r, err = pgDurableGetDocument(ctx, exec, p)
	} else {
		r, err = sqliteQ(exec).DurableGetDocument(ctx, p)
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("get durable_document", err)
	}
	return &DurableDocumentRecord{
		ScopeKind: r.ScopeKind, ScopeID: r.ScopeID, DocKind: r.DocKind,
		Rev: r.Rev, StateJSON: r.StateJson, UpdatedAtMs: r.UpdatedAtMs,
	}, nil
}

func (s *DurableStore) PutDocumentCAS(ctx context.Context, d DurableDocumentRecord, expectedRev int64) (int64, error) {
	exec := s.pool.Writer()
	if expectedRev == 0 {
		p := sqlitegen.DurableInsertDocumentParams{
			ScopeKind: d.ScopeKind, ScopeID: d.ScopeID, DocKind: d.DocKind,
			StateJson: d.StateJSON, UpdatedAtMs: d.UpdatedAtMs,
		}
		var err error
		if isPostgres(exec) {
			err = pgDurableInsertDocument(ctx, exec, p)
		} else {
			err = sqliteQ(exec).DurableInsertDocument(ctx, p)
		}
		if err != nil {
			return 0, wrapErr("insert durable_document", err)
		}
		return 1, nil
	}

	p := sqlitegen.DurableUpdateDocumentCASParams{
		StateJson: d.StateJSON, UpdatedAtMs: d.UpdatedAtMs,
		ScopeKind: d.ScopeKind, ScopeID: d.ScopeID, DocKind: d.DocKind, Rev: expectedRev,
	}
	var (
		nextRev int64
		err     error
	)
	if isPostgres(exec) {
		nextRev, err = pgDurableUpdateDocumentCAS(ctx, exec, p)
	} else {
		nextRev, err = sqliteQ(exec).DurableUpdateDocumentCAS(ctx, p)
	}
	if errors.Is(err, sql.ErrNoRows) {
		ep := sqlitegen.DurableDocumentExistsParams{ScopeKind: d.ScopeKind, ScopeID: d.ScopeID, DocKind: d.DocKind}
		var existsErr error
		if isPostgres(exec) {
			existsErr = pgDurableDocumentExists(ctx, exec, ep)
		} else {
			_, existsErr = sqliteQ(exec).DurableDocumentExists(ctx, ep)
		}
		if existsErr != nil && !errors.Is(existsErr, sql.ErrNoRows) {
			return 0, wrapErr("cas update durable_document", existsErr)
		}
		return 0, wrapErr("cas update durable_document", &db.RevisionConflictError{
			Table:    "durable_document",
			ID:       d.ScopeKind + ":" + d.ScopeID + ":" + d.DocKind,
			Expected: expectedRev,
		})
	}
	if err != nil {
		return 0, wrapErr("cas update durable_document", err)
	}
	return nextRev, nil
}

// ── Submissions ──────────────────────────────────────────────────────────────

func (s *DurableStore) UpsertSubmission(ctx context.Context, sub DurableSubmissionRecord) error {
	p := sqlitegen.DurableUpsertSubmissionParams{
		ID: sub.ID, ConversationID: sub.ConversationID, RequestID: sub.RequestID,
		Kind: sub.Kind, Status: sub.Status, PayloadJson: sub.PayloadJSON,
		NotifyTaskID: sub.NotifyTaskID, ResultJson: sub.ResultJSON,
		CreatedAtMs: sub.CreatedAtMs, UpdatedAtMs: sub.UpdatedAtMs,
	}
	exec := s.pool.Writer()
	var err error
	if isPostgres(exec) {
		err = pgDurableUpsertSubmission(ctx, exec, p)
	} else {
		err = sqliteQ(exec).DurableUpsertSubmission(ctx, p)
	}
	return wrapErr("upsert durable_submission", err)
}

func (s *DurableStore) GetSubmissionByRequest(ctx context.Context, conversationID, requestID string) (*DurableSubmissionRecord, error) {
	p := sqlitegen.DurableGetSubmissionByRequestParams{ConversationID: conversationID, RequestID: requestID}
	exec := s.pool.Reader()
	var (
		r   sqlitegen.DurableSubmission
		err error
	)
	if isPostgres(exec) {
		r, err = pgDurableGetSubmissionByRequest(ctx, exec, p)
	} else {
		r, err = sqliteQ(exec).DurableGetSubmissionByRequest(ctx, p)
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("get durable_submission", err)
	}
	return &DurableSubmissionRecord{
		ID: r.ID, ConversationID: r.ConversationID, RequestID: r.RequestID,
		Kind: r.Kind, Status: r.Status, PayloadJSON: r.PayloadJson,
		NotifyTaskID: r.NotifyTaskID, ResultJSON: r.ResultJson,
		CreatedAtMs: r.CreatedAtMs, UpdatedAtMs: r.UpdatedAtMs,
	}, nil
}

// ── Tasks ────────────────────────────────────────────────────────────────────

func (s *DurableStore) UpsertTask(ctx context.Context, t DurableTaskRecord) error {
	exec := s.pool.Writer()
	var err error
	if isPostgres(exec) {
		err = pgDurableUpsertTask(ctx, exec, t)
	} else {
		err = sqliteQ(exec).DurableUpsertTask(ctx, sqlitegen.DurableUpsertTaskParams{
			ID: t.ID, ConversationID: t.ConversationID, OwnerTaskID: t.OwnerTaskID, DedupKey: t.DedupKey,
			Kind: t.Kind, IsModelTask: t.IsModelTask, Status: t.Status, TerminalReason: t.TerminalReason,
			RestartCount: int64(t.RestartCount), RestartLimit: int64(t.RestartLimit), PhaseName: t.PhaseName,
			CheckpointJson: t.CheckpointJSON, WakeUntilMs: t.WakeUntilMs, WaitMode: t.WaitMode,
			WaitTaskIdsJson: t.WaitTaskIDsJSON, WaitSignalName: t.WaitSignalName, MemoJson: t.MemoJSON,
			ResultJson: t.ResultJSON, ErrorText: t.ErrorText, CreatedAtMs: t.CreatedAtMs, UpdatedAtMs: t.UpdatedAtMs,
		})
	}
	return wrapErr("upsert durable_task", err)
}

func durableTaskFromSQLite(r sqlitegen.DurableTask) DurableTaskRecord {
	return DurableTaskRecord{
		ID: r.ID, ConversationID: r.ConversationID, OwnerTaskID: r.OwnerTaskID, DedupKey: r.DedupKey,
		Kind: r.Kind, IsModelTask: r.IsModelTask, Status: r.Status, TerminalReason: r.TerminalReason,
		RestartCount: int32(r.RestartCount), RestartLimit: int32(r.RestartLimit), PhaseName: r.PhaseName,
		CheckpointJSON: r.CheckpointJson, WakeUntilMs: r.WakeUntilMs, WaitMode: r.WaitMode,
		WaitTaskIDsJSON: r.WaitTaskIdsJson, WaitSignalName: r.WaitSignalName, MemoJSON: r.MemoJson,
		ResultJSON: r.ResultJson, ErrorText: r.ErrorText, CreatedAtMs: r.CreatedAtMs, UpdatedAtMs: r.UpdatedAtMs,
	}
}

func (s *DurableStore) GetTask(ctx context.Context, id string) (*DurableTaskRecord, error) {
	exec := s.pool.Reader()
	var (
		t   DurableTaskRecord
		err error
	)
	if isPostgres(exec) {
		t, err = pgDurableGetTask(ctx, exec, id)
	} else {
		r, e := sqliteQ(exec).DurableGetTask(ctx, id)
		err = e
		if err == nil {
			t = durableTaskFromSQLite(r)
		}
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("get durable_task", err)
	}
	return &t, nil
}

func (s *DurableStore) ListTasksByStatus(ctx context.Context, status string) ([]DurableTaskRecord, error) {
	exec := s.pool.Reader()
	if isPostgres(exec) {
		return pgDurableListTasksByStatus(ctx, exec, status)
	}
	rows, err := sqliteQ(exec).DurableListTasksByStatus(ctx, status)
	if err != nil {
		return nil, wrapErr("list durable_task", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]DurableTaskRecord, len(rows))
	for i, r := range rows {
		out[i] = durableTaskFromSQLite(r)
	}
	return out, nil
}

// ── Signals ──────────────────────────────────────────────────────────────────

func (s *DurableStore) InsertSignal(ctx context.Context, sig DurableSignalRecord) error {
	p := sqlitegen.DurableInsertSignalExplicitParams{
		ID: sig.ID, InsertSeq: sig.InsertSeq, TaskID: sig.TaskID,
		SignalName: sig.SignalName, SignalKey: sig.SignalKey, PayloadJson: sig.PayloadJSON,
		Consumed: sig.Consumed, ConsumedAtMs: sig.ConsumedAtMs, CreatedAtMs: sig.CreatedAtMs,
	}
	exec := s.pool.Writer()
	var err error
	if isPostgres(exec) {
		err = pgDurableInsertSignal(ctx, exec, p)
	} else {
		err = sqliteQ(exec).DurableInsertSignalExplicit(ctx, p)
	}
	return wrapErr("insert durable_signal", err)
}

func (s *DurableStore) ListPendingSignals(ctx context.Context, taskID, signalName string) ([]DurableSignalRecord, error) {
	p := sqlitegen.DurableListPendingSignalsParams{TaskID: taskID, SignalName: signalName}
	exec := s.pool.Reader()
	var (
		rows []sqlitegen.DurableSignal
		err  error
	)
	if isPostgres(exec) {
		rows, err = pgDurableListPendingSignals(ctx, exec, p)
	} else {
		rows, err = sqliteQ(exec).DurableListPendingSignals(ctx, p)
	}
	if err != nil {
		return nil, wrapErr("list durable_signal", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]DurableSignalRecord, len(rows))
	for i, r := range rows {
		out[i] = DurableSignalRecord{
			ID: r.ID, InsertSeq: r.InsertSeq, TaskID: r.TaskID, SignalName: r.SignalName,
			SignalKey: r.SignalKey, PayloadJSON: r.PayloadJson, Consumed: r.Consumed,
			ConsumedAtMs: r.ConsumedAtMs, CreatedAtMs: r.CreatedAtMs,
		}
	}
	return out, nil
}

func (s *DurableStore) ConsumeSignal(ctx context.Context, id string, consumedAtMs int64) (bool, error) {
	p := sqlitegen.DurableConsumeSignalParams{ConsumedAtMs: consumedAtMs, ID: id}
	exec := s.pool.Writer()
	var (
		aff int64
		err error
	)
	if isPostgres(exec) {
		aff, err = pgDurableConsumeSignal(ctx, exec, p)
	} else {
		aff, err = sqliteQ(exec).DurableConsumeSignal(ctx, p)
	}
	if err != nil {
		return false, wrapErr("consume durable_signal", err)
	}
	return aff > 0, nil
}
