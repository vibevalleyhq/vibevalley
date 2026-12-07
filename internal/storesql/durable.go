package storesql

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/kit/db"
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

// ── Conversations ────────────────────────────────────────────────────────────

func (s *DurableStore) UpsertConversation(ctx context.Context, c DurableConversationRecord) error {
	spec := db.NewUpsertSpec().UpdateCols(
		"owner_task_id", "parent_id", "fork_entry_seq", "head_seq", "next_seq",
		"provider_affinity", "metadata_json", "updated_at_ms",
	)
	_, err := db.ExecUpsert(ctx, s.pool.Writer(), tblDurableConversation, []string{"id"},
		db.NewSetter().
			Set("id", db.TextVal(c.ID)).
			Set("owner_task_id", db.TextVal(c.OwnerTaskID)).
			Set("parent_id", db.TextVal(c.ParentID)).
			Set("fork_entry_seq", db.IntVal(c.ForkEntrySeq)).
			Set("head_seq", db.IntVal(c.HeadSeq)).
			Set("next_seq", db.IntVal(c.NextSeq)).
			Set("provider_affinity", db.TextVal(c.ProviderAffinity)).
			Set("metadata_json", db.TextVal(c.MetadataJSON)).
			Set("created_at_ms", db.IntVal(c.CreatedAtMs)).
			Set("updated_at_ms", db.IntVal(c.UpdatedAtMs)),
		spec,
	)
	return wrapErr("upsert durable_conversation", err)
}

func (s *DurableStore) GetConversation(ctx context.Context, id string) (*DurableConversationRecord, error) {
	rows, err := db.From(tblDurableConversation).WhereEq("id", db.TextVal(id)).Limit(1).QueryRows(ctx, s.pool.Reader())
	if err != nil {
		return nil, wrapErr("get durable_conversation", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, wrapErr("get durable_conversation", rows.Err())
	}
	var c DurableConversationRecord
	if err := rows.Scan(
		&c.ID, &c.OwnerTaskID, &c.ParentID, &c.ForkEntrySeq, &c.HeadSeq,
		&c.NextSeq, &c.ProviderAffinity, &c.MetadataJSON, &c.CreatedAtMs, &c.UpdatedAtMs,
	); err != nil {
		return nil, wrapErr("scan durable_conversation", err)
	}
	return &c, nil
}

// ── Entries ──────────────────────────────────────────────────────────────────

func (s *DurableStore) AppendEntry(ctx context.Context, e DurableEntryRecord) error {
	_, err := db.ExecInsert(ctx, s.pool.Writer(), tblDurableEntry,
		db.NewSetter().
			Set("conversation_id", db.TextVal(e.ConversationID)).
			Set("seq", db.IntVal(e.Seq)).
			Set("kind", db.TextVal(e.Kind)).
			Set("payload_json", db.TextVal(e.PayloadJSON)).
			Set("created_at_ms", db.IntVal(e.CreatedAtMs)),
	)
	return wrapErr("append durable_entry", err)
}

func (s *DurableStore) ListEntries(ctx context.Context, conversationID string, afterSeq int64, limit int) ([]DurableEntryRecord, error) {
	q := db.From(tblDurableEntry).
		WhereEq("conversation_id", db.TextVal(conversationID)).
		WhereGt("seq", db.IntVal(afterSeq)).
		OrderAsc("seq")
	if limit > 0 {
		q.Limit(limit)
	}
	rows, err := q.QueryRows(ctx, s.pool.Reader())
	if err != nil {
		return nil, wrapErr("list durable_entry", err)
	}
	defer rows.Close()
	var out []DurableEntryRecord
	for rows.Next() {
		var r DurableEntryRecord
		if err := rows.Scan(&r.ConversationID, &r.Seq, &r.Kind, &r.PayloadJSON, &r.CreatedAtMs); err != nil {
			return nil, wrapErr("scan durable_entry", err)
		}
		out = append(out, r)
	}
	return out, wrapErr("iter durable_entry", rows.Err())
}

// ── Documents (CAS) ──────────────────────────────────────────────────────────

func (s *DurableStore) GetDocument(ctx context.Context, scopeKind, scopeID, docKind string) (*DurableDocumentRecord, error) {
	rows, err := db.From(tblDurableDocument).
		WhereEq("scope_kind", db.TextVal(scopeKind)).
		WhereEq("scope_id", db.TextVal(scopeID)).
		WhereEq("doc_kind", db.TextVal(docKind)).
		Limit(1).
		QueryRows(ctx, s.pool.Reader())
	if err != nil {
		return nil, wrapErr("get durable_document", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, wrapErr("get durable_document", rows.Err())
	}
	var d DurableDocumentRecord
	if err := rows.Scan(&d.ScopeKind, &d.ScopeID, &d.DocKind, &d.Rev, &d.StateJSON, &d.UpdatedAtMs); err != nil {
		return nil, wrapErr("scan durable_document", err)
	}
	return &d, nil
}

func (s *DurableStore) PutDocumentCAS(ctx context.Context, d DurableDocumentRecord, expectedRev int64) (int64, error) {
	if expectedRev == 0 {
		_, err := db.ExecInsert(ctx, s.pool.Writer(), tblDurableDocument,
			db.NewSetter().
				Set("scope_kind", db.TextVal(d.ScopeKind)).
				Set("scope_id", db.TextVal(d.ScopeID)).
				Set("doc_kind", db.TextVal(d.DocKind)).
				Set("rev", db.IntVal(1)).
				Set("state_json", db.TextVal(d.StateJSON)).
				Set("updated_at_ms", db.IntVal(d.UpdatedAtMs)),
		)
		if err != nil {
			return 0, wrapErr("insert durable_document", err)
		}
		return 1, nil
	}
	nextRev, err := db.ExecUpdateCAS(
		ctx, s.pool.Writer(),
		db.From(tblDurableDocument).
			WhereEq("scope_kind", db.TextVal(d.ScopeKind)).
			WhereEq("scope_id", db.TextVal(d.ScopeID)).
			WhereEq("doc_kind", db.TextVal(d.DocKind)),
		"rev", expectedRev, d.ScopeKind+":"+d.ScopeID+":"+d.DocKind,
		db.NewSetter().
			Set("state_json", db.TextVal(d.StateJSON)).
			Set("updated_at_ms", db.IntVal(d.UpdatedAtMs)),
	)
	if err != nil {
		return 0, wrapErr("cas update durable_document", err)
	}
	return nextRev, nil
}

// ── Submissions ──────────────────────────────────────────────────────────────

func (s *DurableStore) UpsertSubmission(ctx context.Context, sub DurableSubmissionRecord) error {
	spec := db.NewUpsertSpec().UpdateCols("status", "payload_json", "notify_task_id", "result_json", "updated_at_ms")
	_, err := db.ExecUpsert(ctx, s.pool.Writer(), tblDurableSubmission, []string{"id"},
		db.NewSetter().
			Set("id", db.TextVal(sub.ID)).
			Set("conversation_id", db.TextVal(sub.ConversationID)).
			Set("request_id", db.TextVal(sub.RequestID)).
			Set("kind", db.TextVal(sub.Kind)).
			Set("status", db.TextVal(sub.Status)).
			Set("payload_json", db.TextVal(sub.PayloadJSON)).
			Set("notify_task_id", db.TextVal(sub.NotifyTaskID)).
			Set("result_json", db.TextVal(sub.ResultJSON)).
			Set("created_at_ms", db.IntVal(sub.CreatedAtMs)).
			Set("updated_at_ms", db.IntVal(sub.UpdatedAtMs)),
		spec,
	)
	return wrapErr("upsert durable_submission", err)
}

func (s *DurableStore) GetSubmissionByRequest(ctx context.Context, conversationID, requestID string) (*DurableSubmissionRecord, error) {
	rows, err := db.From(tblDurableSubmission).
		WhereEq("conversation_id", db.TextVal(conversationID)).
		WhereEq("request_id", db.TextVal(requestID)).
		Limit(1).
		QueryRows(ctx, s.pool.Reader())
	if err != nil {
		return nil, wrapErr("get durable_submission", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, wrapErr("get durable_submission", rows.Err())
	}
	var r DurableSubmissionRecord
	if err := rows.Scan(
		&r.ID, &r.ConversationID, &r.RequestID, &r.Kind, &r.Status,
		&r.PayloadJSON, &r.NotifyTaskID, &r.ResultJSON, &r.CreatedAtMs, &r.UpdatedAtMs,
	); err != nil {
		return nil, wrapErr("scan durable_submission", err)
	}
	return &r, nil
}

// ── Tasks ────────────────────────────────────────────────────────────────────

func (s *DurableStore) UpsertTask(ctx context.Context, t DurableTaskRecord) error {
	spec := db.NewUpsertSpec().UpdateCols(
		"conversation_id", "owner_task_id", "dedup_key", "kind", "is_model_task",
		"status", "terminal_reason", "restart_count", "restart_limit", "phase_name",
		"checkpoint_json", "wake_until_ms", "wait_mode", "wait_task_ids_json",
		"wait_signal_name", "memo_json", "result_json", "error_text", "updated_at_ms",
	)
	_, err := db.ExecUpsert(ctx, s.pool.Writer(), tblDurableTask, []string{"id"},
		db.NewSetter().
			Set("id", db.TextVal(t.ID)).
			Set("conversation_id", db.TextVal(t.ConversationID)).
			Set("owner_task_id", db.TextVal(t.OwnerTaskID)).
			Set("dedup_key", db.TextVal(t.DedupKey)).
			Set("kind", db.TextVal(t.Kind)).
			Set("is_model_task", db.BoolVal(t.IsModelTask)).
			Set("status", db.TextVal(t.Status)).
			Set("terminal_reason", db.TextVal(t.TerminalReason)).
			Set("restart_count", db.IntVal(int64(t.RestartCount))).
			Set("restart_limit", db.IntVal(int64(t.RestartLimit))).
			Set("phase_name", db.TextVal(t.PhaseName)).
			Set("checkpoint_json", db.TextVal(t.CheckpointJSON)).
			Set("wake_until_ms", db.IntVal(t.WakeUntilMs)).
			Set("wait_mode", db.TextVal(t.WaitMode)).
			Set("wait_task_ids_json", db.TextVal(t.WaitTaskIDsJSON)).
			Set("wait_signal_name", db.TextVal(t.WaitSignalName)).
			Set("memo_json", db.TextVal(t.MemoJSON)).
			Set("result_json", db.TextVal(t.ResultJSON)).
			Set("error_text", db.TextVal(t.ErrorText)).
			Set("created_at_ms", db.IntVal(t.CreatedAtMs)).
			Set("updated_at_ms", db.IntVal(t.UpdatedAtMs)),
		spec,
	)
	return wrapErr("upsert durable_task", err)
}

func scanDurableTask(rows *sql.Rows) (DurableTaskRecord, error) {
	var t DurableTaskRecord
	var restartCount, restartLimit int64
	if err := rows.Scan(
		&t.ID, &t.ConversationID, &t.OwnerTaskID, &t.DedupKey, &t.Kind,
		&t.IsModelTask, &t.Status, &t.TerminalReason, &restartCount, &restartLimit,
		&t.PhaseName, &t.CheckpointJSON, &t.WakeUntilMs, &t.WaitMode,
		&t.WaitTaskIDsJSON, &t.WaitSignalName, &t.MemoJSON, &t.ResultJSON,
		&t.ErrorText, &t.CreatedAtMs, &t.UpdatedAtMs,
	); err != nil {
		return t, err
	}
	t.RestartCount = int32(restartCount)
	t.RestartLimit = int32(restartLimit)
	return t, nil
}

func (s *DurableStore) GetTask(ctx context.Context, id string) (*DurableTaskRecord, error) {
	rows, err := db.From(tblDurableTask).WhereEq("id", db.TextVal(id)).Limit(1).QueryRows(ctx, s.pool.Reader())
	if err != nil {
		return nil, wrapErr("get durable_task", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, wrapErr("get durable_task", rows.Err())
	}
	t, err := scanDurableTask(rows)
	if err != nil {
		return nil, wrapErr("scan durable_task", err)
	}
	return &t, nil
}

func (s *DurableStore) ListTasksByStatus(ctx context.Context, status string) ([]DurableTaskRecord, error) {
	rows, err := db.From(tblDurableTask).WhereEq("status", db.TextVal(status)).OrderAsc("created_at_ms").OrderAsc("id").QueryRows(ctx, s.pool.Reader())
	if err != nil {
		return nil, wrapErr("list durable_task", err)
	}
	defer rows.Close()
	var out []DurableTaskRecord
	for rows.Next() {
		t, err := scanDurableTask(rows)
		if err != nil {
			return nil, wrapErr("scan durable_task", err)
		}
		out = append(out, t)
	}
	return out, wrapErr("iter durable_task", rows.Err())
}

// ── Signals ──────────────────────────────────────────────────────────────────

func (s *DurableStore) InsertSignal(ctx context.Context, sig DurableSignalRecord) error {
	_, err := db.ExecInsert(ctx, s.pool.Writer(), tblDurableSignal,
		db.NewSetter().
			Set("id", db.TextVal(sig.ID)).
			Set("insert_seq", db.IntVal(sig.InsertSeq)).
			Set("task_id", db.TextVal(sig.TaskID)).
			Set("signal_name", db.TextVal(sig.SignalName)).
			Set("signal_key", db.TextVal(sig.SignalKey)).
			Set("payload_json", db.TextVal(sig.PayloadJSON)).
			Set("consumed", db.BoolVal(sig.Consumed)).
			Set("consumed_at_ms", db.IntVal(sig.ConsumedAtMs)).
			Set("created_at_ms", db.IntVal(sig.CreatedAtMs)),
	)
	return wrapErr("insert durable_signal", err)
}

func (s *DurableStore) ListPendingSignals(ctx context.Context, taskID, signalName string) ([]DurableSignalRecord, error) {
	rows, err := db.From(tblDurableSignal).
		WhereEq("task_id", db.TextVal(taskID)).
		WhereEq("signal_name", db.TextVal(signalName)).
		WhereEq("consumed", db.BoolVal(false)).
		OrderAsc("insert_seq").
		QueryRows(ctx, s.pool.Reader())
	if err != nil {
		return nil, wrapErr("list durable_signal", err)
	}
	defer rows.Close()
	var out []DurableSignalRecord
	for rows.Next() {
		var r DurableSignalRecord
		if err := rows.Scan(
			&r.ID, &r.InsertSeq, &r.TaskID, &r.SignalName, &r.SignalKey,
			&r.PayloadJSON, &r.Consumed, &r.ConsumedAtMs, &r.CreatedAtMs,
		); err != nil {
			return nil, wrapErr("scan durable_signal", err)
		}
		out = append(out, r)
	}
	return out, wrapErr("iter durable_signal", rows.Err())
}

func (s *DurableStore) ConsumeSignal(ctx context.Context, id string, consumedAtMs int64) (bool, error) {
	aff, err := db.ExecUpdate(ctx, s.pool.Writer(),
		db.From(tblDurableSignal).WhereEq("id", db.TextVal(id)).WhereEq("consumed", db.BoolVal(false)),
		db.NewSetter().Set("consumed", db.BoolVal(true)).Set("consumed_at_ms", db.IntVal(consumedAtMs)),
	)
	if err != nil {
		return false, wrapErr("consume durable_signal", err)
	}
	return aff > 0, nil
}
