package store

import (
	"context"
	"database/sql"
	"errors"
	"math"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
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
	err = sqliteQ(exec).DurableUpsertConversation(ctx, p)
	return wrapErr("upsert durable_conversation", err)
}

func (s *DurableStore) GetConversation(ctx context.Context, id string) (*DurableConversationRecord, error) {
	exec := s.pool.Reader()
	var (
		r   sqlitegen.DurableConversation
		err error
	)
	r, err = sqliteQ(exec).DurableGetConversation(ctx, id)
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
	err = sqliteQ(exec).DurableInsertEntry(ctx, p)
	return wrapErr("append durable_entry", err)
}

func (s *DurableStore) ListEntries(ctx context.Context, conversationID string, afterSeq int64, limit int) ([]DurableEntryRecord, error) {
	exec := s.pool.Reader()
	var (
		rows []sqlitegen.DurableEntry
		err  error
	)
	if limit > 0 {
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
	r, err = sqliteQ(exec).DurableGetDocument(ctx, p)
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
		err = sqliteQ(exec).DurableInsertDocument(ctx, p)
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
	nextRev, err = sqliteQ(exec).DurableUpdateDocumentCAS(ctx, p)
	if errors.Is(err, sql.ErrNoRows) {
		ep := sqlitegen.DurableDocumentExistsParams{ScopeKind: d.ScopeKind, ScopeID: d.ScopeID, DocKind: d.DocKind}
		var existsErr error
		_, existsErr = sqliteQ(exec).DurableDocumentExists(ctx, ep)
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
	err = sqliteQ(exec).DurableUpsertSubmission(ctx, p)
	return wrapErr("upsert durable_submission", err)
}

func (s *DurableStore) GetSubmissionByRequest(ctx context.Context, conversationID, requestID string) (*DurableSubmissionRecord, error) {
	p := sqlitegen.DurableGetSubmissionByRequestParams{ConversationID: conversationID, RequestID: requestID}
	exec := s.pool.Reader()
	var (
		r   sqlitegen.DurableSubmission
		err error
	)
	r, err = sqliteQ(exec).DurableGetSubmissionByRequest(ctx, p)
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
	err = sqliteQ(exec).DurableUpsertTask(ctx, sqlitegen.DurableUpsertTaskParams{
		ID: t.ID, ConversationID: t.ConversationID, OwnerTaskID: t.OwnerTaskID, DedupKey: t.DedupKey,
		Kind: t.Kind, IsModelTask: t.IsModelTask, Status: t.Status, TerminalReason: t.TerminalReason,
		RestartCount: int64(t.RestartCount), RestartLimit: int64(t.RestartLimit), PhaseName: t.PhaseName,
		CheckpointJson: t.CheckpointJSON, WakeUntilMs: t.WakeUntilMs, WaitMode: t.WaitMode,
		WaitTaskIdsJson: t.WaitTaskIDsJSON, WaitSignalName: t.WaitSignalName, MemoJson: t.MemoJSON,
		ResultJson: t.ResultJSON, ErrorText: t.ErrorText, CreatedAtMs: t.CreatedAtMs, UpdatedAtMs: t.UpdatedAtMs,
	})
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
	r, e := sqliteQ(exec).DurableGetTask(ctx, id)
	err = e
	if err == nil {
		t = durableTaskFromSQLite(r)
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
	err = sqliteQ(exec).DurableInsertSignalExplicit(ctx, p)
	return wrapErr("insert durable_signal", err)
}

func (s *DurableStore) ListPendingSignals(ctx context.Context, taskID, signalName string) ([]DurableSignalRecord, error) {
	p := sqlitegen.DurableListPendingSignalsParams{TaskID: taskID, SignalName: signalName}
	exec := s.pool.Reader()
	var (
		rows []sqlitegen.DurableSignal
		err  error
	)
	rows, err = sqliteQ(exec).DurableListPendingSignals(ctx, p)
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
	aff, err = sqliteQ(exec).DurableConsumeSignal(ctx, p)
	if err != nil {
		return false, wrapErr("consume durable_signal", err)
	}
	return aff > 0, nil
}

// KVService provides namespaced JSON key-value persistence backed by the domain_kv table.
type KVService struct {
	db *Database
}

func newKVService(d *Database) *KVService {
	return &KVService{db: d}
}

// Get returns the stored valueJSON for (namespace, key) and whether a row existed.
func (s *KVService) Get(ctx context.Context, namespace, key string) (string, bool, error) {
	exec := s.db.reader()
	var (
		val string
		err error
	)
	val, err = sqliteQ(exec).GetDomainKV(ctx, sqlitegen.GetDomainKVParams{
		Namespace: namespace,
		Key:       key,
	})
	if db.IsNotFound(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, wrapErr("kv.get", err)
	}
	return val, true, nil
}

// Put upserts (namespace, key) with valueJSON and updatedAt.
func (s *KVService) Put(ctx context.Context, namespace, key, valueJSON string, updatedAt int64) error {
	exec := s.db.writer()
	var err error
	err = sqliteQ(exec).UpsertDomainKV(ctx, sqlitegen.UpsertDomainKVParams{
		Namespace: namespace,
		Key:       key,
		ValueJson: valueJSON,
		UpdatedAt: updatedAt,
	})
	return wrapErr("kv.put", err)
}

// Delete removes (namespace, key) if present.
func (s *KVService) Delete(ctx context.Context, namespace, key string) error {
	exec := s.db.writer()
	var err error
	err = sqliteQ(exec).DeleteDomainKV(ctx, sqlitegen.DeleteDomainKVParams{
		Namespace: namespace,
		Key:       key,
	})
	return wrapErr("kv.delete", err)
}

// ListNamespace returns all key -> valueJSON entries in namespace.
func (s *KVService) ListNamespace(ctx context.Context, namespace string) (map[string]string, error) {
	exec := s.db.reader()
	out := make(map[string]string)
	rows, err := sqliteQ(exec).ListDomainKVNamespace(ctx, namespace)
	if err != nil {
		return nil, wrapErr("kv.list_namespace", err)
	}
	for _, r := range rows {
		out[r.Key] = r.ValueJson
	}
	return out, nil
}

// DefaultOutboxLeaseMs is the default crash-recovery lease duration for claimed outbox_item rows (5 minutes).
const DefaultOutboxLeaseMs int64 = 5 * 60 * 1000

// OutboxItem aliases kit/db.OutboxItem for callers using store.
type OutboxItem = db.OutboxItem

// Outbox status constants matching kit/db.
const (
	OutboxStatusPending    = db.OutboxStatusPending
	OutboxStatusProcessing = db.OutboxStatusProcessing
	OutboxStatusDone       = db.OutboxStatusDone
	OutboxStatusFailed     = db.OutboxStatusFailed
)

// OutboxService provides dual-backend persistence for transactional outbox rows (`outbox_item`).
type OutboxService struct {
	db *Database
}

func newOutboxService(d *Database) *OutboxService {
	return &OutboxService{db: d}
}

func (s *OutboxService) Enqueue(ctx context.Context, topic, payloadJSON string, nowMs int64) (int64, error) {
	id, err := s.db.outbox.EnqueueAt(ctx, topic, payloadJSON, nowMs, nowMs)
	return id, wrapErr("outbox.enqueue", err)
}

func (s *OutboxService) EnqueueAt(ctx context.Context, topic, payloadJSON string, createdAt, availableAt int64) (int64, error) {
	id, err := s.db.outbox.EnqueueAt(ctx, topic, payloadJSON, createdAt, availableAt)
	return id, wrapErr("outbox.enqueue_at", err)
}

func (s *OutboxService) EnqueueInTx(ctx context.Context, tx *db.Tx, topic, payloadJSON string, nowMs int64) (int64, error) {
	id, err := s.db.outbox.EnqueueInTx(ctx, tx, topic, payloadJSON, nowMs, nowMs)
	return id, wrapErr("outbox.enqueue_in_tx", err)
}

func (s *OutboxService) RecoverProcessing(ctx context.Context, nowMs int64) (int64, error) {
	n, err := s.db.outbox.RecoverProcessing(ctx, nowMs)
	return n, wrapErr("outbox.recover_processing", err)
}

func (s *OutboxService) RecoverProcessingByTopic(ctx context.Context, topic string, nowMs int64) (int64, error) {
	n, err := s.db.outbox.RecoverProcessingByTopic(ctx, topic, nowMs)
	return n, wrapErr("outbox.recover_processing_by_topic", err)
}

func (s *OutboxService) ReclaimExpiredLeases(ctx context.Context, nowMs int64) (int64, error) {
	n, err := s.db.outbox.ReclaimExpiredLeases(ctx, nowMs)
	return n, wrapErr("outbox.reclaim_expired_leases", err)
}

func (s *OutboxService) ClaimPending(ctx context.Context, nowMs int64, limit int) ([]OutboxItem, error) {
	lease := DefaultOutboxLeaseMs
	items, err := s.db.outbox.ClaimWithLease(ctx, nowMs, limit, &lease)
	return items, wrapErr("outbox.claim_pending", err)
}

func (s *OutboxService) ClaimPendingByTopic(ctx context.Context, topic string, nowMs int64, limit int) ([]OutboxItem, error) {
	lease := DefaultOutboxLeaseMs
	items, err := s.db.outbox.ClaimWithLeaseByTopic(ctx, topic, nowMs, limit, &lease)
	return items, wrapErr("outbox.claim_pending_by_topic", err)
}

func (s *OutboxService) NextPendingAt(ctx context.Context) (*int64, error) {
	v, err := s.db.outbox.NextPendingAt(ctx)
	return v, wrapErr("outbox.next_pending_at", err)
}

func (s *OutboxService) Complete(ctx context.Context, id int64) error {
	return wrapErr("outbox.complete", s.db.outbox.Complete(ctx, id))
}

func (s *OutboxService) Reschedule(ctx context.Context, id, availableAt int64, errMsg string) error {
	return wrapErr("outbox.reschedule", s.db.outbox.Reschedule(ctx, id, availableAt, errMsg))
}

func (s *OutboxService) Fail(ctx context.Context, id int64, errMsg string) error {
	return wrapErr("outbox.fail", s.db.outbox.Fail(ctx, id, errMsg))
}

func (s *OutboxService) ListFailed(ctx context.Context, limit int) ([]OutboxItem, error) {
	items, err := s.db.outbox.ListFailed(ctx, limit)
	return items, wrapErr("outbox.list_failed", err)
}

func (s *OutboxService) CountFailed(ctx context.Context) (int64, error) {
	n, err := s.db.outbox.CountFailed(ctx)
	return n, wrapErr("outbox.count_failed", err)
}

func (s *OutboxService) ReplayFailed(ctx context.Context, id, nowMs int64) (bool, error) {
	ok, err := s.db.outbox.ReplayFailed(ctx, id, nowMs)
	return ok, wrapErr("outbox.replay_failed", err)
}

func (s *OutboxService) ReplayAllFailed(ctx context.Context, nowMs int64) (int64, error) {
	n, err := s.db.outbox.ReplayAllFailed(ctx, nowMs)
	return n, wrapErr("outbox.replay_all_failed", err)
}

func (s *OutboxService) PruneDoneBatch(ctx context.Context, beforeMs int64, limit int) (int64, error) {
	n, err := s.db.outbox.PruneDoneBatch(ctx, beforeMs, limit)
	return n, wrapErr("outbox.prune_done_batch", err)
}

func (s *OutboxService) List(ctx context.Context) ([]OutboxItem, error) {
	items, err := s.db.outbox.ListAll(ctx)
	return items, wrapErr("outbox.list", err)
}

// RemoteService provides dual-backend persistence for paired remote device tokens (`remote_device`).
type RemoteService struct {
	db *Database
}

func newRemoteService(d *Database) *RemoteService {
	return &RemoteService{db: d}
}

type remoteDeviceRow struct {
	id         string
	name       string
	platform   string
	tokenHash  string
	scope      string
	createdAt  int64
	lastSeenAt sql.NullInt64
	expiresAt  sql.NullInt64
	revokedAt  sql.NullInt64
}

func remoteRowFromSQLite(r sqlitegen.RemoteDevice) remoteDeviceRow {
	return remoteDeviceRow{
		id:         r.ID,
		name:       r.Name,
		platform:   r.Platform,
		tokenHash:  r.TokenHash,
		scope:      r.Scope,
		createdAt:  r.CreatedAt,
		lastSeenAt: r.LastSeenAt,
		expiresAt:  r.ExpiresAt,
		revokedAt:  r.RevokedAt,
	}
}

func (r remoteDeviceRow) toSummary() (protocol.RemoteDeviceSummary, error) {
	platform, err := parseEnum("remote_device.platform", r.platform, protocol.ParseRemotePlatform)
	if err != nil {
		return protocol.RemoteDeviceSummary{}, err
	}
	return protocol.RemoteDeviceSummary{
		Id:         r.id,
		Name:       r.name,
		Platform:   platform,
		Scope:      r.scope,
		CreatedAt:  r.createdAt,
		LastSeenAt: optInt64Ptr(r.lastSeenAt),
		ExpiresAt:  optInt64Ptr(r.expiresAt),
		RevokedAt:  optInt64Ptr(r.revokedAt),
	}, nil
}

func (s *RemoteService) InsertDevice(ctx context.Context, device protocol.RemoteDeviceSummary, tokenHash string) error {
	exec := s.db.writer()
	var err error
	err = sqliteQ(exec).RemoteInsertDevice(ctx, sqlitegen.RemoteInsertDeviceParams{
		ID:         device.Id,
		Name:       device.Name,
		Platform:   string(device.Platform),
		TokenHash:  tokenHash,
		Scope:      device.Scope,
		CreatedAt:  device.CreatedAt,
		LastSeenAt: nullInt64(device.LastSeenAt),
		ExpiresAt:  nullInt64(device.ExpiresAt),
		RevokedAt:  nullInt64(device.RevokedAt),
	})
	return wrapErr("remote.insert_device", err)
}

func (s *RemoteService) FindDeviceByTokenHash(ctx context.Context, tokenHash string) (*protocol.RemoteDeviceSummary, error) {
	exec := s.db.reader()
	var (
		row remoteDeviceRow
		err error
	)
	r, e := sqliteQ(exec).RemoteFindDeviceByTokenHash(ctx, tokenHash)
	err = e
	if err == nil {
		row = remoteRowFromSQLite(r)
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("remote.find_by_token_hash", err)
	}
	summary, err := row.toSummary()
	if err != nil {
		return nil, err
	}
	return &summary, nil
}

func (s *RemoteService) FindDeviceByID(ctx context.Context, id string) (*protocol.RemoteDeviceSummary, error) {
	return findRemoteDeviceByID(ctx, s.db.reader(), id)
}

func findRemoteDeviceByID(ctx context.Context, exec db.Executor, id string) (*protocol.RemoteDeviceSummary, error) {
	var (
		row remoteDeviceRow
		err error
	)
	r, e := sqliteQ(exec).RemoteFindDeviceByID(ctx, id)
	err = e
	if err == nil {
		row = remoteRowFromSQLite(r)
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("remote.find_by_id", err)
	}
	summary, err := row.toSummary()
	if err != nil {
		return nil, err
	}
	return &summary, nil
}

func (s *RemoteService) ListDevices(ctx context.Context) ([]protocol.RemoteDeviceSummary, error) {
	exec := s.db.reader()
	var raw []remoteDeviceRow
	rows, err := sqliteQ(exec).RemoteListDevices(ctx)
	if err != nil {
		return nil, wrapErr("remote.list_devices", err)
	}
	raw = make([]remoteDeviceRow, len(rows))
	for i, r := range rows {
		raw[i] = remoteRowFromSQLite(r)
	}
	var out []protocol.RemoteDeviceSummary
	for _, r := range raw {
		summary, err := r.toSummary()
		if err != nil {
			return nil, err
		}
		out = append(out, summary)
	}
	return out, nil
}

func (s *RemoteService) TouchDeviceLastSeen(ctx context.Context, id string, at int64) error {
	exec := s.db.writer()
	ts := sql.NullInt64{Int64: at, Valid: true}
	var err error
	err = sqliteQ(exec).RemoteTouchDeviceLastSeen(ctx, sqlitegen.RemoteTouchDeviceLastSeenParams{
		LastSeenAt: ts,
		ID:         id,
	})
	return wrapErr("remote.touch_last_seen", err)
}

func (s *RemoteService) RotateDeviceToken(ctx context.Context, id, newTokenHash string, newExpiresAt, at int64) (*protocol.RemoteDeviceSummary, error) {
	res, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (*protocol.RemoteDeviceSummary, error) {
		device, err := findRemoteDeviceByID(ctx, tx, id)
		if err != nil || device == nil || device.RevokedAt != nil {
			return nil, err
		}
		exp := sql.NullInt64{Int64: newExpiresAt, Valid: true}
		seen := sql.NullInt64{Int64: at, Valid: true}
		err = sqliteQ(tx).RemoteRotateDeviceToken(ctx, sqlitegen.RemoteRotateDeviceTokenParams{
			TokenHash:  newTokenHash,
			ExpiresAt:  exp,
			LastSeenAt: seen,
			ID:         id,
		})
		if err != nil {
			return nil, wrapErr("remote.rotate_token", err)
		}
		return findRemoteDeviceByID(ctx, tx, id)
	})
	return res, err
}

func (s *RemoteService) RevokeDevice(ctx context.Context, id string, at int64) (bool, error) {
	res, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (bool, error) {
		device, err := findRemoteDeviceByID(ctx, tx, id)
		if err != nil || device == nil {
			return false, err
		}
		if device.RevokedAt == nil {
			revoked := sql.NullInt64{Int64: at, Valid: true}
			err = sqliteQ(tx).RemoteRevokeDevice(ctx, sqlitegen.RemoteRevokeDeviceParams{
				RevokedAt: revoked,
				ID:        id,
			})
			if err != nil {
				return false, wrapErr("remote.revoke_device", err)
			}
		}
		return true, nil
	})
	return res, err
}
