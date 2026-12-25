package agent

import (
	"context"
	"encoding/json"
	"sync"
	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
	"vibevalley.dev/vibevalley/pkg/agent/tools"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/oar"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

// Level classifies why context compaction was triggered.
type Level uint8

const (
	LevelManual Level = iota + 1
	LevelSoft
	LevelHard
	LevelOverflow
)

// Compactor coordinates soft background, hard foreground, overflow, and manual compaction.
type Compactor struct {
	store      *durable.Store
	summarizer intSummarizer

	mu       sync.Mutex
	active   map[string]struct{}
	idleCond *sync.Cond
	tasks    *kitcore.TaskGroup

	SoftTokens int
	HardTokens int
	KeepRecent int
}

const (
	GenerationKind = "pi.generation"
	intToolKind    = "pi.tool"
	toolRun        = "run"

	PhasePrepare          = "prepare"
	intPhaseGenerate      = "generate"
	intPhaseToolDispatch  = "tool_dispatch"
	intPhaseToolJoin      = "tool_join"
	intPhaseYieldCheck    = "yield_check"
	intPhaseFollowUpCheck = "follow_up_check"

	attachedSignal   = "runtime.attached"
	permissionSignal = "permission.decision"
)

// BrainProvider resolves the model client/tool configuration for a conversation and receives live events.
type BrainProvider interface {
	// ResolveBrain returns (nil, nil) if the target runtime is temporarily detached and should sleep on AttachedSignal.
	ResolveBrain(ctx context.Context, conversation, provider string) (*Brain, error)
	Observe(conversation, taskID string, event Event)
}

// Request describes a prompt submission into the durable Engine.
type Request struct {
	Conversation  string
	Provider      string
	RequestID     string
	Prompt        string
	Source        string
	System        string
	TrustedIntent *string
	Rubric        *Rubric
	NotifyTask    string
	OwnerTask     string
	WhenBusy      WhenBusy
}

// Engine drives durable six-phase agent turns, tool execution, codemode, and compaction.
type Engine struct {
	store    *durable.Store
	provider BrainProvider

	mu         sync.RWMutex
	compactor  *Compactor
	extensions *ExtensionRunner
	scheduler  *durable.Scheduler
}

// TurnOutcome classifies how a generation turn terminated.
type TurnOutcome string

const (
	TurnCompleted TurnOutcome = "completed"
	TurnFailed    TurnOutcome = "failed"
	TurnTooLong   TurnOutcome = "too_long"
)

// Message wraps an ai.Message with transcript sequence and entry metadata.
type Message struct {
	Seq            *int64     `json:"seq,omitempty"`
	Kind           string     `json:"kind"`
	Message        ai.Message `json:"message"`
	IsDeltaSystem  bool       `json:"is_delta_system,omitempty"`
	GenerationTask *string    `json:"generation_task,omitempty"`
}

// EventKind discriminates live events emitted by the durable agent Engine.
type EventKind uint8

const (
	EventAgentStart EventKind = iota + 1
	EventTurnStart
	EventTextDelta
	EventReasoningDelta
	EventToolStart
	EventToolUpdate
	EventToolEnd
	EventPermissionRequested
	EventSubagentSpawned
	EventSubagentStatusChanged
	EventCompacted
	EventTurnEnd
	EventAgentEnd
	EventError
)

// Event is a live observable event emitted during agent turn execution.
type Event struct {
	Kind EventKind

	// TurnStart / TurnEnd
	Step  int
	Usage ai.Usage

	// TextDelta / ReasoningDelta
	Delta string

	// ToolStart / ToolUpdate / ToolEnd
	ID        string
	Name      string
	Arguments string
	Text      string
	Output    tools.ToolOutput

	// PermissionRequested
	TaskID     string
	ToolCallID string
	ToolName   string
	Reason     string

	// SubagentSpawned / SubagentStatusChanged
	ParentConversationID string
	ChildConversationID  string
	Label                string
	Brief                string
	Status               string
	Message              string

	// Compacted
	Level   string
	Summary string

	// AgentEnd
	Outcome TurnOutcome

	// Error
	Code *oarcore.ErrorCode
}

// Brain holds the model client, system prompt, tools, and workspace settings for a conversation.
type Brain struct {
	Client   ai.ModelClient
	Model    string
	System   string
	Tools    []tools.Tool
	MaxSteps int
	Effort   *string
	Cwd      string
}

// HookOutcomeKind discriminates the control action returned by an extension hook.
type HookOutcomeKind uint8

const (
	HookContinue HookOutcomeKind = iota
	HookPark
	HookDeny
	HookRetry
)

// HookOutcome is returned by extension lifecycle hooks to continue, park, deny, or retry.
type HookOutcome struct {
	Kind          HookOutcomeKind
	Signal        string
	UntilMS       *int64
	Reason        string
	Overridable   bool
	FeedbackEntry json.RawMessage
}

// Rubric defines acceptance criteria and iteration limit for outcome grading.
type Rubric struct {
	Markdown      string `json:"markdown"`
	MaxIterations uint32 `json:"maxIterations"`
}

// RubricVerdict is the structured JSON verdict produced by the outcome grader.
type RubricVerdict struct {
	Satisfied  bool     `json:"satisfied"`
	Summary    string   `json:"summary"`
	UnmetItems []string `json:"unmetItems"`
	Iteration  uint32   `json:"iteration"`
}

// DurableHookCtx carries durable store, task, brain, and event emission access into extension hooks.
type DurableHookCtx struct {
	Store          *durable.Store
	Scheduler      *durable.Scheduler
	TC             *durable.TaskContext
	Brain          *Brain
	ConversationID string
	TaskID         string
	Step           int
	Iteration      uint32
	Prompt         string
	LastOutput     string
	SubmissionID   string
	RequestID      string
	Cancel         ai.CancelToken
	Rubric         *Rubric
	Observer       func(Event)
}

// ToolCallHookCtx carries tool invocation details into before/after tool hooks.
type ToolCallHookCtx struct {
	Hook       *DurableHookCtx
	ToolCallID string
	ToolName   string
	Args       json.RawMessage
	IsMCP      bool
	Entries    []durable.Entry
	Output     *tools.ToolOutput
}

// CompactCtx carries compaction trigger details into on_before_compact hooks.
type CompactCtx struct {
	Store           *durable.Store
	ConversationID  string
	Level           Level
	EstimatedTokens int
}

// RunEndCtx carries turn completion details into on_after_run hooks (such as GraderExtension).
type RunEndCtx struct {
	Hook                 *DurableHookCtx
	Usage                ai.Usage
	Verdict              *RubricVerdict
	MaxIterationsReached bool
}

// CommandContext carries runtime context when a slash command is invoked.
type CommandContext struct {
	ConversationID string
	Store          *durable.Store
	UI             PluginUI
}

// CommandEntry is a custom plugin state entry appended to the durable conversation log.
type CommandEntry struct {
	Kind    string          `json:"kind"`
	Payload json.RawMessage `json:"payload"`
}

// CommandResult is the declarative outcome returned by a SlashCommand.
type CommandResult struct {
	Text            string         `json:"text,omitempty"`
	SendUserMessage string         `json:"sendUserMessage,omitempty"`
	Steer           string         `json:"steer,omitempty"`
	FollowUp        string         `json:"followUp,omitempty"`
	Entries         []CommandEntry `json:"entries,omitempty"`
}

// SlashCommand is an extension-registered `/command` invocable from chat or CLI.
type SlashCommand struct {
	Name        string
	Description string
	Usage       string
	Run         func(ctx context.Context, args string, cctx *CommandContext) (CommandResult, error)
}

// PluginUI defines declarative, host-safe UI interactions callable by extensions/plugins.
type PluginUI interface {
	Notify(level, message string)
	Confirm(ctx context.Context, title, message string) (bool, error)
	SetStatus(key, text string)
}

// Extension plugs custom tools, prompt sections, slash commands, durable phases, and lifecycle hooks into Engine.
type Extension interface {
	Name() string
	Tools() []tools.Tool
	Sections() []PromptSection
	Commands() []SlashCommand
	RegisterPhases(scheduler *durable.Scheduler, engine *Engine)
	DispatchTool(ctx context.Context, call *ai.ToolCall, tc *durable.TaskContext, engine *Engine) (bool, durable.Transition, error)
	OnBeforeTurn(ctx context.Context, hctx *DurableHookCtx) (HookOutcome, error)
	OnContext(ctx context.Context, hctx *DurableHookCtx, messages *[]Message) error
	OnBeforeTool(ctx context.Context, tctx *ToolCallHookCtx) (HookOutcome, error)
	OnAfterTool(ctx context.Context, tctx *ToolCallHookCtx) (HookOutcome, error)
	OnBeforeCompact(ctx context.Context, cctx *CompactCtx) (HookOutcome, error)
	OnAfterRun(ctx context.Context, rctx *RunEndCtx) (HookOutcome, error)
	OnTaskAborted(taskIDs []string)
}

// BaseExtension provides default no-op implementations for every optional Extension method.
type BaseExtension struct{}

// ExtensionRunner orchestrates an ordered list of Extensions.
type ExtensionRunner struct {
	extensions []Extension
}

// Harness is the Layer 4 agent runtime coordinator combining a durable Store,
// Scheduler, six-phase Engine, ExtensionRegistry, and Worker pool.
type Harness struct {
	store     *durable.Store
	scheduler *durable.Scheduler
	engine    *Engine
	regMu     sync.RWMutex
	registry  *extensionRegistry
	workers   *Workers
}

// SharedExecution bundles a Harness and its Scheduler for shared cross-component access.
type SharedExecution struct {
	Harness   *Harness
	Scheduler *durable.Scheduler
}

// StandInRecovery reports prompt sections and tool stubs that were persisted
// before a restart but are missing from the currently registered extensions.
type StandInRecovery struct {
	MissingSections []PromptSection
	StubTools       []tools.Tool
}

// Observer receives live AgentEvents emitted for an attached worker conversation.
type Observer func(Event)

// Workers tracks active in-process worker brains and event observers keyed by conversation ID.
type Workers struct {
	mu      sync.RWMutex
	workers map[string]attachedWorker
}

// WorkersOnly is a BrainProvider for standalone worker runtimes with no external orchestrator.
type WorkersOnly struct{}

// WhenBusy controls how a submission behaves when a conversation already has an active generation task.
type WhenBusy string

const (
	WhenBusySteer  WhenBusy = "steer"
	WhenBusyQueue  WhenBusy = "queue"
	WhenBusyReject WhenBusy = "reject"
)

// PromptSection is a keyed system prompt block contributed by an extension or resource.
type PromptSection struct {
	Key     string `json:"key"`
	Content string `json:"content"`
}

// ID is the canonical OAR runtime identifier for VibeValley's built-in agent runtime.
const ID = "vivian"

// ChatRouting supplies live multi-provider routing, available models, and default model
// resolution from VibeValley's ProviderService into Vivian.
type ChatRouting struct {
	Resolve      func(model string) ai.RoutedPlan
	ListModels   func() []oarcore.ModelInfo
	DefaultModel func() string
	HasReadyKey  func() bool
	DeepSeekBase func() string
}

// VibeValleyRuntime implements oar.Runtime for the built-in durable `vivian` agent.
type VibeValleyRuntime struct {
	client  ai.ModelClient
	routing *ChatRouting
	search  tools.SearchResolver

	execMu    sync.Mutex
	execution *SharedExecution
	gateway   Extension
}

// NewAgentMessage creates an Message of the given kind.
func NewAgentMessage(kind string, msg ai.Message) Message {
	return newAgentMessageImpl(kind, msg)
}

// NewBrain constructs a Brain with default max_steps = 200.
func NewBrain(client ai.ModelClient, model, system string) *Brain {
	return newBrainImpl(client, model, system)
}

func OutcomeContinue() HookOutcome {
	return outcomeContinueImpl()
}

func OutcomePark(signal string, untilMS *int64) HookOutcome {
	return outcomeParkImpl(signal, untilMS)
}

func OutcomeDeny(reason string, overridable bool) HookOutcome {
	return outcomeDenyImpl(reason, overridable)
}

func OutcomeRetry(feedbackEntry json.RawMessage) HookOutcome {
	return outcomeRetryImpl(feedbackEntry)
}

// WorkersOnlyHarness creates a standalone worker Harness backed by store with no external orchestrator.
func WorkersOnlyHarness(store *durable.Store) *Harness {
	return workersOnlyHarnessImpl(store)
}

// FromStore constructs a Harness over an existing durable Store and BrainProvider.
func FromStore(store *durable.Store, provider BrainProvider) *Harness {
	return fromStoreImpl(store, provider)
}

// ReconcileStandIn computes missing sections and placeholder tools compared to the
// last saved stand-in state for conv.
func ReconcileStandIn(r *durable.Read, conv string, activeSections []PromptSection, activeTools []ai.ToolSpec) (StandInRecovery, error) {
	return reconcileStandInImpl(r, conv, activeSections, activeTools)
}

// WorkerConversation builds the canonical worker conversation ID for session.
func WorkerConversation(session string) string {
	return workerConversationImpl(session)
}

// NewPromptSection creates a PromptSection.
func NewPromptSection(key, content string) PromptSection {
	return newPromptSectionImpl(key, content)
}

// DefaultRegistry returns an OAR Registry containing every external runtime plus `vivian`.
func DefaultRegistry() *oar.Registry {
	return defaultRegistryImpl()
}

// NewVibeValleyRuntime constructs a `vivian` OAR runtime backed by an explicit
// SharedExecution harness and live ChatRouting. Open fails fast if exec is nil.
func NewVibeValleyRuntime(exec *SharedExecution, routing *ChatRouting) *VibeValleyRuntime {
	return newVibeValleyRuntimeImpl(exec, routing)
}

// NewSharedExecution builds Vivian's durable worker harness over store, registers
// its standard built-in extensions (plus any extra extensions), and calls Recover
// so the durable scheduler is active before the first turn is submitted.
func NewSharedExecution(ctx context.Context, store *durable.Store, extra ...Extension) (*SharedExecution, error) {
	return newSharedExecutionImpl(ctx, store, extra...)
}
