package session

import (
	"context"

	"vibevalley.dev/vibevalley/internal/agent/storetypes"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
)

// SessionsSliceSubscription watches updates to the sessions slice.
type SessionsSliceSubscription interface {
	Changed(ctx context.Context) bool
	Close()
}

// SessionTx is the typed transactional port exposed to AtomicTxHook inside a RuntimeHost DB tx.
type SessionTx interface {
	GetIssue(ctx context.Context, id string) (*protocol.Issue, error)
	PutIssue(ctx context.Context, issue *protocol.Issue) error
}

// AtomicTxHook is an optional caller-supplied hook executed atomically inside a SessionEngine DB commit.
type AtomicTxHook func(ctx context.Context, tx SessionTx, at int64) (protocol.SliceMask, error)

// FinishTurnCommit bundles all state updates for atomically settling a session turn.
type FinishTurnCommit struct {
	SessionID     string
	At            int64
	Outcome       protocol.Outcome
	Summary       string
	Spent         *protocol.Spent
	RunID         *string
	NextRuns      int64
	NextPhase     protocol.Phase
	NextLastRun   protocol.LastRun
	OutboxPayload OutboxSessionReported
	TxHook        AtomicTxHook
}

// DurableSubmissionCheck checks whether a durable conversation has a recorded submission
// (implemented by the durable store host without coupling runtime directly to SQLite internals).
type DurableSubmissionCheck interface {
	HasSubmission(ctx context.Context, conversationID, requestID string) (bool, error)
	GradedOutput(ctx context.Context, conversationID, requestID string) (string, bool, error)
}

// RuntimeHost decouples internal/agent/runtime from server Context, Service, and Storage.
type RuntimeHost interface {
	// Context & task primitives
	Now() int64
	Tasks() *kitcore.TaskGroup
	MarkDirty(mask protocol.SliceMask)

	// Live state & subscriptions
	LiveSession(id string) *LiveSessionSnapshot
	LiveSessionPhase(id string) *protocol.Phase
	LiveSessionOverlay(id string) *LiveSessionOverlay
	LiveCoreSessionOverlays() map[string]LiveSessionOverlay
	LiveSetSession(id string, snap LiveSessionSnapshot)
	LiveRemoveSession(id string)
	LiveUpdateSession(id string, fn func(*LiveSessionSnapshot))
	LivePublishSessionEvent(at int64, id string, event protocol.SessionEvent)
	SubscribeSessionsSlice() SessionsSliceSubscription

	// Storage & attachments
	KeepToolImage(ctx context.Context, data []byte, filename, mediaType string) (string, bool, error)
	AttachmentFile(ctx context.Context, id string) (path string, mediaType string, ok bool, apiErr *protocol.ApiError)

	// Sequences, durable store & issue lookup
	NextSeq(ctx context.Context, name string, minValue int64) (int64, error)
	DurableChecker(ctx context.Context) (DurableSubmissionCheck, error)
	OutboxEnqueueSessionRemember(ctx context.Context, agent, text string, repo *string) error
	OutboxWake()
	IssueIDForSession(ctx context.Context, sessionID string) (*string, error)

	// Session reads & simple writes
	SessionGet(ctx context.Context, id string) (*protocol.Session, error)
	SessionPast(ctx context.Context, id string) (*protocol.Session, error)
	SessionAll(ctx context.Context) ([]protocol.Session, error)
	SessionTelemetryForSession(ctx context.Context, id string) (*protocol.SessionTelemetry, error)
	SessionTelemetryBySession(ctx context.Context) (map[string]protocol.SessionTelemetry, error)
	SessionExtras(ctx context.Context) (map[string]storetypes.SessionExtra, error)
	SessionPutExtra(ctx context.Context, id string, extra *storetypes.SessionExtra) error
	SessionRemoveExtra(ctx context.Context, id string) error
	SessionConfig(ctx context.Context, id string) (*storetypes.SessionConfig, error)
	SessionPutConfig(ctx context.Context, id string, cfg *storetypes.SessionConfig) error
	SessionConfigs(ctx context.Context) (map[string]storetypes.SessionConfig, error)
	SessionRun(ctx context.Context, runID string) (*protocol.Run, error)
	SessionRunSetPGID(ctx context.Context, runID string, pgid *uint32) error
	SessionRunActivePGIDs(ctx context.Context) ([]ActivePGID, error)

	// Session events (Trajectory)
	SessionListEventsTail(ctx context.Context, id, runID string, limit int64) ([]protocol.SessionEvent, error)
	SessionListEventsAfter(ctx context.Context, id, runID string, afterSeq, limit int64) ([]protocol.SessionEvent, error)
	SessionListEventsBefore(ctx context.Context, id, runID string, beforeSeq, limit int64) ([]protocol.SessionEvent, error)
	SessionListEventsRecentRuns(ctx context.Context, id string, beforeSeq *int64, recentRuns, maxEvents int64) ([]protocol.SessionEvent, bool, error)
	SessionMaxEventSeq(ctx context.Context, id string) (*int64, error)
	SessionUpsertEventsBatch(ctx context.Context, writes []SessionEventWrite) error
	SessionDeleteEvents(ctx context.Context, id string) error

	// Session mailbox
	SessionEnqueueMailbox(ctx context.Context, sessionID, idempotencyKey string, source storetypes.MailboxSource, sourceMessageID *string, payloadJSON string, now int64) (storetypes.MailboxEntry, error)
	SessionWithdrawMailbox(ctx context.Context, idempotencyKey string, now int64) (bool, error)
	SessionWithdrawMailboxByMessage(ctx context.Context, messageID string, now int64) (uint64, error)
	SessionClaimNextMailbox(ctx context.Context, sessionID string, now int64) (*storetypes.MailboxEntry, error)
	SessionClaimMailboxByKey(ctx context.Context, idempotencyKey string, now int64) (bool, error)
	SessionSettleMailbox(ctx context.Context, id int64, ok bool, result *string, now int64) error
	SessionListMailbox(ctx context.Context, sessionID string) ([]storetypes.MailboxEntry, error)
	SessionDrainPassiveContext(ctx context.Context, sessionID string, now int64) ([]storetypes.MailboxEntry, error)
	SessionHasPendingIssueComments(ctx context.Context, sessionID string) (bool, error)
	SessionClaimPendingIssueComments(ctx context.Context, sessionID string, now int64) ([]storetypes.MailboxEntry, error)
	SessionRequeueClaimedMailboxes(ctx context.Context, ids []int64, now int64) error

	// Atomic transactions
	ReopenInterruptSession(ctx context.Context, sess protocol.Session, drafting bool, at int64, summary string) (*string, error)
	TxGoLive(ctx context.Context, sess protocol.Session, extra storetypes.SessionExtra, at int64, hook AtomicTxHook) (protocol.SliceMask, error)
	TxLiveTurn(ctx context.Context, sess protocol.Session, at int64, hook AtomicTxHook) (protocol.SliceMask, error)
	TxPutSession(ctx context.Context, sess protocol.Session, dirty protocol.SliceMask) (protocol.SliceMask, error)
	TxDismissSession(ctx context.Context, sess protocol.Session, dirty protocol.SliceMask) (protocol.SliceMask, error)
	TxPersistPhaseChange(ctx context.Context, id string, phase protocol.Phase, brief *string, spent *protocol.Spent, dirty protocol.SliceMask) (*protocol.Session, protocol.SliceMask, error)
	TxObserveSubagents(ctx context.Context, sessionID, runID, root string, summary protocol.SessionSubagents) (bool, error)
	TxReconcileSubagents(ctx context.Context, summary protocol.SessionSubagents) error
	TxAppendRunHeard(ctx context.Context, runID string, messageIDs []string) error
	TxBeginRun(ctx context.Context, sessionID string, run protocol.Run, extra storetypes.SessionExtra) (storetypes.SessionExtra, error)
	TxEndRun(ctx context.Context, sessionID, runID string, at int64, outcome protocol.Outcome, summary string, spent *protocol.Spent, extra storetypes.SessionExtra) (storetypes.SessionExtra, error)
	TxFinishTurn(ctx context.Context, commit FinishTurnCommit) (*protocol.Session, error)
}

// ActivePGID pairs a run ID with its persisted OS process group ID.
type ActivePGID struct {
	RunID string
	PGID  uint32
}

// SessionEventWrite pairs a session ID with a SessionEvent for batched DB upserts.
type SessionEventWrite struct {
	SessionID string
	Event     protocol.SessionEvent
}
