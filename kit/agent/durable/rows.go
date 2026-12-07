package durable

import (
	"encoding/json"
	"fmt"

	"vibevalley.dev/vibevalley/kit/db"
)

// DurableTable enumerates all 6 SQL tables owned by the durable runtime.
type DurableTable uint8

const (
	TableConversation DurableTable = iota
	TableDocument
	TableEntry
	TableSignal
	TableSubmission
	TableTask
)

// AllDurableTables returns the exhaustive list of all 6 durable SQL tables.
func AllDurableTables() []DurableTable {
	return []DurableTable{
		TableConversation,
		TableDocument,
		TableEntry,
		TableSignal,
		TableSubmission,
		TableTask,
	}
}

// TableName returns the verbatim SQL table name for t.
func (t DurableTable) TableName() string {
	switch t {
	case TableConversation:
		return "durable_conversation"
	case TableDocument:
		return "durable_document"
	case TableEntry:
		return "durable_entry"
	case TableSignal:
		return "durable_signal"
	case TableSubmission:
		return "durable_submission"
	case TableTask:
		return "durable_task"
	default:
		return ""
	}
}

// ExpectedDurableSchema returns the expected table + column descriptors for all 6 durable tables.
func ExpectedDurableSchema() []db.ExpectedTable {
	return []db.ExpectedTable{
		ConversationTableDef.Expected(),
		DocumentTableDef.Expected(),
		EntryTableDef.Expected(),
		SignalTableDef.Expected(),
		SubmissionTableDef.Expected(),
		TaskTableDef.Expected(),
	}
}

// SubmissionStatus represents the lifecycle status of a durable submission.
type SubmissionStatus string

const (
	SubmissionQueued     SubmissionStatus = "queued"
	SubmissionPlaced     SubmissionStatus = "placed"
	SubmissionDone       SubmissionStatus = "done"
	SubmissionUnanswered SubmissionStatus = "unanswered"
)

// ParseSubmissionStatus parses and validates a SubmissionStatus string.
func ParseSubmissionStatus(value string) (SubmissionStatus, error) {
	switch SubmissionStatus(value) {
	case SubmissionQueued, SubmissionPlaced, SubmissionDone, SubmissionUnanswered:
		return SubmissionStatus(value), nil
	default:
		return "", NewError(ErrInvalid, fmt.Sprintf("unrecognized SubmissionStatus %q", value))
	}
}

func (s SubmissionStatus) String() string { return string(s) }

// TaskStatus represents the lifecycle status of a durable task.
type TaskStatus string

const (
	TaskPending    TaskStatus = "pending"
	TaskRunning    TaskStatus = "running"
	TaskSleeping   TaskStatus = "sleeping"
	TaskWaiting    TaskStatus = "waiting"
	TaskCompleting TaskStatus = "completing"
	TaskTerminal   TaskStatus = "terminal"
)

// ParseTaskStatus parses and validates a TaskStatus string.
func ParseTaskStatus(value string) (TaskStatus, error) {
	switch TaskStatus(value) {
	case TaskPending, TaskRunning, TaskSleeping, TaskWaiting, TaskCompleting, TaskTerminal:
		return TaskStatus(value), nil
	default:
		return "", NewError(ErrInvalid, fmt.Sprintf("unrecognized TaskStatus %q", value))
	}
}

func (s TaskStatus) String() string { return string(s) }

// WaitMode controls how a waiting parent task settles when observing child tasks.
type WaitMode string

const (
	WaitModeAllSettled WaitMode = "allSettled"
	WaitModeAll        WaitMode = WaitModeAllSettled
	WaitModeFailFast   WaitMode = "failFast"
	WaitModeAny        WaitMode = "any"
)

// ParseWaitMode parses and validates a WaitMode string.
func ParseWaitMode(value string) (WaitMode, error) {
	switch WaitMode(value) {
	case WaitModeAllSettled, WaitModeFailFast, WaitModeAny:
		return WaitMode(value), nil
	default:
		return "", NewError(ErrInvalid, fmt.Sprintf("unrecognized WaitMode %q", value))
	}
}

func (m WaitMode) String() string { return string(m) }

// Conversation is a durable append-only conversation ledger with optional fork lineage.
type Conversation struct {
	ID               string          `json:"id"`
	OwnerTaskID      string          `json:"ownerTaskId"`
	ParentID         string          `json:"parentId"`
	ForkEntrySeq     int64           `json:"forkEntrySeq"`
	HeadSeq          int64           `json:"headSeq"`
	NextSeq          int64           `json:"nextSeq"`
	ProviderAffinity string          `json:"providerAffinity"`
	Metadata         json.RawMessage `json:"metadata"`
	CreatedAtMS      int64           `json:"createdAtMs"`
	UpdatedAtMS      int64           `json:"updatedAtMs"`
}

func (c Conversation) clone() Conversation {
	c.Metadata = cloneJSON(c.Metadata)
	return c
}

// Entry is a single immutable sequenced entry inside a Conversation.
type Entry struct {
	ConversationID string          `json:"conversationId"`
	Seq            int64           `json:"seq"`
	Kind           string          `json:"kind"`
	Payload        json.RawMessage `json:"payload"`
	CreatedAtMS    int64           `json:"createdAtMs"`
}

func (e Entry) clone() Entry {
	e.Payload = cloneJSON(e.Payload)
	return e
}

// Document is a versioned JSON state document keyed by (ScopeKind, ScopeID, DocKind).
type Document struct {
	ScopeKind   string          `json:"scopeKind"`
	ScopeID     string          `json:"scopeId"`
	DocKind     string          `json:"docKind"`
	Rev         int64           `json:"rev"`
	State       json.RawMessage `json:"state"`
	UpdatedAtMS int64           `json:"updatedAtMs"`
}

func (d Document) clone() Document {
	d.State = cloneJSON(d.State)
	return d
}

// DocumentEvent is published on commit whenever a Document is put or deleted.
type DocumentEvent struct {
	Document Document `json:"document"`
	Retired  bool     `json:"retired"`
	Durable  bool     `json:"durable"`
}

// Submission is an idempotent request submitted to a conversation.
type Submission struct {
	ID             string           `json:"id"`
	ConversationID string           `json:"conversationId"`
	RequestID      string           `json:"requestId"`
	Kind           string           `json:"kind"`
	Status         SubmissionStatus `json:"status"`
	Payload        json.RawMessage  `json:"payload"`
	NotifyTaskID   string           `json:"notifyTaskId"`
	Result         json.RawMessage  `json:"result"`
	CreatedAtMS    int64            `json:"createdAtMs"`
	UpdatedAtMS    int64            `json:"updatedAtMs"`
}

func (s Submission) clone() Submission {
	s.Payload = cloneJSON(s.Payload)
	s.Result = cloneJSON(s.Result)
	return s
}

// Signal is a durable FIFO wakeup signal addressed to a task.
type Signal struct {
	ID           string          `json:"id"`
	TaskID       string          `json:"taskId"`
	SignalName   string          `json:"signalName"`
	SignalKey    string          `json:"signalKey"`
	Payload      json.RawMessage `json:"payload"`
	Consumed     bool            `json:"consumed"`
	ConsumedAtMS int64           `json:"consumedAtMs"`
	CreatedAtMS  int64           `json:"createdAtMs"`
}

func (s Signal) clone() Signal {
	s.Payload = cloneJSON(s.Payload)
	return s
}

// Task is a durable state-machine task executed by Scheduler.
type Task struct {
	ID             string          `json:"id"`
	ConversationID string          `json:"conversationId"`
	OwnerTaskID    string          `json:"ownerTaskId"`
	DedupKey       string          `json:"dedupKey"`
	Kind           string          `json:"kind"`
	IsModelTask    bool            `json:"isModelTask"`
	Status         TaskStatus      `json:"status"`
	TerminalReason string          `json:"terminalReason"`
	RestartCount   uint32          `json:"restartCount"`
	RestartLimit   uint32          `json:"restartLimit"`
	PhaseName      string          `json:"phaseName"`
	Checkpoint     json.RawMessage `json:"checkpoint"`
	WakeUntilMS    int64           `json:"wakeUntilMs"`
	WaitMode       *WaitMode       `json:"waitMode"`
	WaitTaskIDs    []string        `json:"waitTaskIds"`
	WaitSignalName string          `json:"waitSignalName"`
	Memo           json.RawMessage `json:"memo"`
	Result         json.RawMessage `json:"result"`
	ErrorText      string          `json:"errorText"`
	CreatedAtMS    int64           `json:"createdAtMs"`
	UpdatedAtMS    int64           `json:"updatedAtMs"`
}

// NewTask creates a new pending durable Task with default restart limit (5) and empty JSON fields.
func NewTask(kind, phase string) Task {
	return Task{
		ID:           NewID(),
		Kind:         kind,
		PhaseName:    phase,
		Status:       TaskPending,
		RestartLimit: 5,
		Checkpoint:   json.RawMessage("{}"),
		WaitTaskIDs:  []string{},
		Memo:         json.RawMessage("{}"),
		Result:       json.RawMessage("{}"),
	}
}

func (t Task) clone() Task {
	if t.WaitMode != nil {
		m := *t.WaitMode
		t.WaitMode = &m
	}
	if t.WaitTaskIDs != nil {
		cp := make([]string, len(t.WaitTaskIDs))
		copy(cp, t.WaitTaskIDs)
		t.WaitTaskIDs = cp
	} else {
		t.WaitTaskIDs = []string{}
	}
	t.Checkpoint = cloneJSON(t.Checkpoint)
	t.Memo = cloneJSON(t.Memo)
	t.Result = cloneJSON(t.Result)
	return t
}

// Compaction describes a conversation compaction operation.
type Compaction struct {
	Level      string
	BaseHead   int64
	From       int64
	Cut        int64
	Summary    string
	TokenCount int64
}

// CommitStats tracks write transaction counts for a StorageBackend.
type CommitStats struct {
	Requests     uint64 `json:"requests"`
	Batches      uint64 `json:"batches"`
	CommittedOps uint64 `json:"committedOps"`
	FailedOps    uint64 `json:"failedOps"`
}

// PruneReport records counts of expired rows removed by a single retention batch.
type PruneReport struct {
	Tasks         uint64 `json:"tasks"`
	Submissions   uint64 `json:"submissions"`
	Signals       uint64 `json:"signals"`
	Entries       uint64 `json:"entries"`
	Documents     uint64 `json:"documents"`
	Conversations uint64 `json:"conversations"`
}

// Total returns the total number of rows removed across all tables.
func (r PruneReport) Total() uint64 {
	return r.Tasks + r.Submissions + r.Signals + r.Entries + r.Documents + r.Conversations
}

// Add accumulates counts from other into r.
func (r *PruneReport) Add(other PruneReport) {
	r.Tasks += other.Tasks
	r.Submissions += other.Submissions
	r.Signals += other.Signals
	r.Entries += other.Entries
	r.Documents += other.Documents
	r.Conversations += other.Conversations
}
