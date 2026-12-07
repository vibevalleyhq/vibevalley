package session

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	oarcore "vibevalley.dev/vibevalley/kit/oar/core"
)

// WorkspaceRepoResolver is a narrow read-only repository lookup port for runtime.
type WorkspaceRepoResolver interface {
	Root() string
	OriginURL(ctx context.Context, name string) (string, bool)
	HouseRules(ctx context.Context) string
	InferNameForDir(ctx context.Context, dir string) (string, bool)
	Exists(ctx context.Context, name string) bool
}

// RuntimeErrorKind categorizes runtime errors.
type RuntimeErrorKind string

const (
	RuntimeErrDurable RuntimeErrorKind = "durable"
	RuntimeErrAgent   RuntimeErrorKind = "agent"
	RuntimeErrStore   RuntimeErrorKind = "store"
	RuntimeErrOther   RuntimeErrorKind = "other"
	RuntimeErrAPI     RuntimeErrorKind = "api"
)

// RuntimeError is returned by SessionEngine and Runtime operations.
type RuntimeError struct {
	Kind    RuntimeErrorKind
	Message string
	API     *protocol.ApiError
	Cause   error
}

func (e *RuntimeError) Error() string {
	if e == nil {
		return ""
	}
	if e.Kind == RuntimeErrAPI && e.API != nil {
		return e.API.Message
	}
	if e.Message != "" {
		return fmt.Sprintf("%s: %s", e.Kind, e.Message)
	}
	if e.Cause != nil {
		return fmt.Sprintf("%s: %v", e.Kind, e.Cause)
	}
	return string(e.Kind)
}

func (e *RuntimeError) Unwrap() error { return e.Cause }

func StoreError(err error) *RuntimeError {
	return &RuntimeError{Kind: RuntimeErrStore, Message: err.Error(), Cause: err}
}

func AgentRuntimeError(err error) *RuntimeError {
	return &RuntimeError{Kind: RuntimeErrAgent, Message: err.Error(), Cause: err}
}

func DurableRuntimeError(err error) *RuntimeError {
	return &RuntimeError{Kind: RuntimeErrDurable, Message: err.Error(), Cause: err}
}

func OtherRuntimeError(msg string) *RuntimeError {
	return &RuntimeError{Kind: RuntimeErrOther, Message: msg}
}

func APIRuntimeError(apiErr *protocol.ApiError) *RuntimeError {
	return &RuntimeError{Kind: RuntimeErrAPI, Message: apiErr.Message, API: apiErr}
}

// ToAPIError maps a RuntimeError to its wire protocol.ApiError.
func ToAPIError(err error) *protocol.ApiError {
	if err == nil {
		return nil
	}
	if re, ok := errors.AsType[*RuntimeError](err); ok {
		switch re.Kind {
		case RuntimeErrAPI:
			if re.API != nil {
				return re.API
			}
		case RuntimeErrAgent:
			if ae, ok := errors.AsType[*oarcore.AgentError](re.Cause); ok {
				switch ae.Kind {
				case oarcore.ErrUnknownRuntime, oarcore.ErrNotAvailable, oarcore.ErrUnsupported:
					return protocol.NewApiError(protocol.BizCodeRuntimeRefused, ae.Error())
				default:
					return protocol.NewApiError(protocol.BizCodeSessionRefused, ae.Error())
				}
			}
			return protocol.NewApiError(protocol.BizCodeSessionRefused, re.Message)
		case RuntimeErrStore:
			return protocol.NewApiError(protocol.BizCodeInternalError, re.Message)
		default:
			return protocol.NewApiError(protocol.BizCodeSessionRefused, re.Message)
		}
	}
	return protocol.NewApiError(protocol.BizCodeSessionRefused, err.Error())
}

// RuntimeConfig configures the execution runtime and concurrency limits.
type RuntimeConfig struct {
	SpaceLimit int
	PerRepo    int
	DataDir    string
	RecordsDir string
	Permission oarcore.PermissionMode
	Model      *string
	QuietAfter time.Duration
	ReposDir   string
	Repo       WorkspaceRepoResolver
}

// RuntimeConfigUnder builds default RuntimeConfig rooted under homeDir.
func RuntimeConfigUnder(homeDir string) RuntimeConfig {
	return RuntimeConfig{
		SpaceLimit: 6,
		PerRepo:    3,
		DataDir:    filepath.Join(homeDir, "issues"),
		RecordsDir: filepath.Join(homeDir, "records"),
		Permission: oarcore.PermissionBypass,
		QuietAfter: 240 * time.Second,
	}
}

// StepKind discriminates a session work-log step.
type StepKind string

const (
	StepRunStarted  StepKind = "runStarted"
	StepRunEnded    StepKind = "runEnded"
	StepAsked       StepKind = "asked"
	StepAgent       StepKind = "agent"
	StepToolStarted StepKind = "toolStarted"
	StepToolImages  StepKind = "toolImages"
)

// Step is one work-log entry recorded by SessionEngine into Trajectory.
type Step struct {
	Kind        StepKind
	Run         string
	Outcome     protocol.Outcome
	Text        string
	Attachments []string
	SendKey     *string
	AgentEvent  *oarcore.Event
	Call        string
	ToolName    string
	ToolAction  protocol.ToolAction
	Detail      string
	Input       *string
	From        []string
}

// Opened reports sessions found on server boot that callers must reconcile.
type Opened struct {
	Interrupted [][2]string
	Recoverable []string
	Drafts      []string
}

// LiveSessionSnapshot holds ephemeral live state for an active session.
type LiveSessionSnapshot struct {
	Phase   protocol.Phase
	Updated int64
}

// LiveSessionOverlay applies live in-memory phase/doing updates over persisted Session rows.
type LiveSessionOverlay struct {
	Phase protocol.Phase
}

// OutboxSessionReportedTopic is the outbox topic name for settled session turns.
const OutboxSessionReportedTopic = "session.reported"

// OutboxSessionReported is the durable outbox payload emitted when a session turn settles.
type OutboxSessionReported struct {
	SessionID string                `json:"sessionId"`
	RunID     *string               `json:"runId,omitempty"`
	Outcome   protocol.Outcome      `json:"outcome"`
	Summary   string                `json:"summary"`
	At        int64                 `json:"at"`
	Spent     *protocol.Spent       `json:"spent,omitempty"`
	Answer    *protocol.IssueAnswer `json:"answer,omitempty"`
}
