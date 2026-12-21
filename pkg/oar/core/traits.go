package core

import (
	"context"
	"strings"
)

// Session is one conversation with a coding-agent runtime.
type Session interface {
	ID() string
	Control(ctx context.Context, action ControlAction, arg, inputID, spanID string) (ControlOutcome, error)
	ControlWith(ctx context.Context, action ControlAction, arg, inputID, spanID string, opts TurnOptions) (ControlOutcome, error)
	Usage() *TokenTotals
	Records() []VoyageRecord
	SubscribeRecords(after *uint64) <-chan VoyageRecord
	Wait(ctx context.Context) error
	ResumeID() *string
	ProcessGroupID() *uint32
	ReadSubagent(ctx context.Context, threadID string, turnID *string) (SubagentSnapshot, error)
	SwarmSnapshot() *SwarmSnapshot
	ReadChildTranscript(conversationID string, limit int) []ChildTranscriptStep
	SessionTitle() *string
	RuntimeID() string
	Status() SessionStatus
	Events() <-chan Event
	EventsWithHistory() <-chan Event
	Prompt(ctx context.Context, content []ContentBlock) error
	PromptWith(ctx context.Context, content []ContentBlock, opts TurnOptions) error
	Steer(ctx context.Context, content []ContentBlock) error
	Queue(ctx context.Context, content []ContentBlock) error
	QueueWith(ctx context.Context, content []ContentBlock, opts TurnOptions) error
	Abort(ctx context.Context) error
	RespondPermission(ctx context.Context, requestID string, decision PermissionDecision) error
	RespondInteraction(ctx context.Context, requestID string, decision InteractionDecision) error
	AnswerQuestion(ctx context.Context, requestID string, answer UserQuestionAnswer) error
	SetConfig(ctx context.Context, model *string, effort *string, permissionMode *PermissionMode) error
	Dispose(ctx context.Context)
	SignalDispose()
}

// Runtime is one agent backend (Claude Code, Codex, ACP, SDK, scripted, ...).
type Runtime interface {
	ID() string
	DisplayName() string
	Capabilities() Capabilities
	RefusedOptions() []RefusableOption
	Installation(ctx context.Context) Installation
	ProbesStartAgent() bool
	ListModels(ctx context.Context) ([]ModelInfo, error)
	Open(ctx context.Context, opts SessionOptions) (Session, error)
	AccountUsage(ctx context.Context) (AccountUsage, error)
}

// FindRuntime finds a runtime by exact ID or with/without an "acp:" prefix.
func FindRuntime(runtimes []Runtime, id string) Runtime {
	for _, r := range runtimes {
		if r.ID() == id {
			return r
		}
	}
	for _, r := range runtimes {
		if strings.TrimPrefix(r.ID(), "acp:") == id && strings.HasPrefix(r.ID(), "acp:") {
			return r
		}
		if strings.HasPrefix(id, "acp:") && strings.TrimPrefix(id, "acp:") == r.ID() {
			return r
		}
	}
	return nil
}
