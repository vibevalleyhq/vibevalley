package durable

import (
	"context"
	"encoding/json"

	"vibevalley.dev/vibevalley/kit/db"
)

// WriteOutcome captures post-commit side-effect hints produced during a write transaction.
type WriteOutcome struct {
	Events       []DocumentEvent
	TasksChanged bool
}

// StorageRead defines read-only durable operations executed inside a read or write transaction.
type StorageRead interface {
	Document(ctx context.Context, scope, id, kind string) (*Document, error)
	DocumentsByKind(ctx context.Context, scope, kind string) ([]Document, error)
	DocumentsByScope(ctx context.Context, scope, id string) ([]Document, error)

	Conversation(ctx context.Context, id string) (*Conversation, error)
	Conversations(ctx context.Context) ([]Conversation, error)
	ConversationsByOwnerTask(ctx context.Context, ownerTaskID string) ([]Conversation, error)
	EntriesFrom(ctx context.Context, conv string, fromSeq int64) ([]Entry, error)
	EntriesWithin(ctx context.Context, conv string, firstSeq, lastSeq int64) ([]Entry, error)

	Submission(ctx context.Context, id string) (*Submission, error)
	SubmissionByRequest(ctx context.Context, conv, requestID string) (*Submission, error)
	Submissions(ctx context.Context, conv string) ([]Submission, error)

	Task(ctx context.Context, id string) (*Task, error)
	TaskByDedup(ctx context.Context, owner, key string) (*Task, error)
	TasksByConversation(ctx context.Context, conv string) ([]Task, error)
	Children(ctx context.Context, owner string) ([]Task, error)
	TasksByStatus(ctx context.Context, status TaskStatus) ([]Task, error)
	ActiveTasks(ctx context.Context) ([]Task, error)

	Signals(ctx context.Context, taskID string, includeConsumed bool) ([]Signal, error)
	SignalByKey(ctx context.Context, taskID, name, key string) (*Signal, error)

	QueryDocuments(ctx context.Context, spec QuerySpec) (CursorPage[Document], error)
	QueryConversations(ctx context.Context, spec QuerySpec) (CursorPage[Conversation], error)
	QueryEntries(ctx context.Context, spec QuerySpec) (CursorPage[Entry], error)
	QuerySubmissions(ctx context.Context, spec QuerySpec) (CursorPage[Submission], error)
	QueryTasks(ctx context.Context, spec QuerySpec) (CursorPage[Task], error)
	QuerySignals(ctx context.Context, spec QuerySpec) (CursorPage[Signal], error)
}

// StorageWrite defines atomic durable write operations executed inside a write transaction.
type StorageWrite interface {
	StorageRead

	PutDocument(ctx context.Context, scope, id, kind string, state json.RawMessage, nowMS int64) (int64, error)
	DeleteDocument(ctx context.Context, scope, id, kind string) error

	InsertConversation(ctx context.Context, conv Conversation) error
	AdvanceSequence(ctx context.Context, conv string, nowMS int64) (int64, bool, error)
	InsertEntry(ctx context.Context, entry Entry) error
	SetHead(ctx context.Context, conv string, headSeq int64) error
	ResetHead(ctx context.Context, conv string) error

	InsertSubmission(ctx context.Context, sub Submission) error
	SetSubmissionStatus(ctx context.Context, id string, status SubmissionStatus, nowMS int64) error
	SettleSubmission(ctx context.Context, id string, status SubmissionStatus, result json.RawMessage, nowMS int64) error

	InsertTask(ctx context.Context, task Task) error
	UpdateTask(ctx context.Context, task Task, nowMS int64) (bool, error)

	InsertSignal(ctx context.Context, signal Signal) (Signal, error)
	ConsumeFirstSignal(ctx context.Context, taskID, name string, nowMS int64) (*Signal, error)
}

// StorageBackend is the pluggable ACID durable storage contract implemented by
// MemoryStorage, JSONLStorage, SqlStorage, and external custom backends.
type StorageBackend interface {
	Kind() string
	IsReadOnly() bool
	NowMS() int64
	ReadTx(ctx context.Context, fn func(r StorageRead) error) error
	WriteTx(ctx context.Context, fn func(r StorageRead, w StorageWrite, dbTx *db.Tx, nowMS int64) (WriteOutcome, error)) error
	Stats() CommitStats
	SubscribeDocuments() (<-chan DocumentEvent, func(), error)
	SubscribeTasks() (<-chan struct{}, func(), error)
	PruneExpiredBatch(ctx context.Context, beforeMS int64, limit uint64) (PruneReport, error)
	Close(ctx context.Context) error
}
