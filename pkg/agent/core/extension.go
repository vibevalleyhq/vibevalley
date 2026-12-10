package core

import (
	"context"
	"encoding/json"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/compaction"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
)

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

func OutcomeContinue() HookOutcome {
	return HookOutcome{Kind: HookContinue}
}

func OutcomePark(signal string, untilMS *int64) HookOutcome {
	return HookOutcome{Kind: HookPark, Signal: signal, UntilMS: untilMS}
}

func OutcomeDeny(reason string, overridable bool) HookOutcome {
	return HookOutcome{Kind: HookDeny, Reason: reason, Overridable: overridable}
}

func OutcomeRetry(feedbackEntry json.RawMessage) HookOutcome {
	return HookOutcome{Kind: HookRetry, FeedbackEntry: feedbackEntry}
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

// ReviewRequest is passed to a ReviewProvider to assemble acceptance evidence.
type ReviewRequest struct {
	Conversation string
	RequestID    string
	Prompt       string
	Candidate    string
	Rubric       *Rubric
}

// Explicit converts an explicit Rubric on ReviewRequest into an OutcomeReview.
func (r ReviewRequest) Explicit() *OutcomeReview {
	if r.Rubric == nil || len(r.Rubric.Markdown) == 0 {
		return nil
	}
	trimmed := trimSpace(r.Rubric.Markdown)
	if trimmed == "" {
		return nil
	}
	return &OutcomeReview{
		TaskPrompt: r.Prompt,
		Rubric:     *r.Rubric,
	}
}

func trimSpace(s string) string {
	start := 0
	for start < len(s) && (s[start] == ' ' || s[start] == '\t' || s[start] == '\n' || s[start] == '\r') {
		start++
	}
	end := len(s)
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t' || s[end-1] == '\n' || s[end-1] == '\r') {
		end--
	}
	return s[start:end]
}

// OutcomeReview holds the prompt, rubric, and deliverables evaluated by a grader.
type OutcomeReview struct {
	TaskPrompt        string
	Rubric            Rubric
	Deliverables      string
	EvidenceTruncated bool
}

// DeterministicCheckEvidence records one objective automated check result for the grader gate.
type DeterministicCheckEvidence struct {
	Name    string `json:"name"`
	Passed  bool   `json:"passed"`
	Summary string `json:"summary"`
}

// DetailedOutcomeReview extends OutcomeReview with deterministic verification checks.
type DetailedOutcomeReview struct {
	Review                       OutcomeReview
	DeterministicChecks          []DeterministicCheckEvidence
	RequireDeterministicEvidence bool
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
	Observer       func(AgentEvent)
}

// Emit forwards an AgentEvent to the configured observer.
func (c *DurableHookCtx) Emit(event AgentEvent) {
	if c != nil && c.Observer != nil {
		c.Observer(event)
	}
}

// ToolCallHookCtx carries tool invocation details into before/after tool hooks.
type ToolCallHookCtx struct {
	Hook       *DurableHookCtx
	ToolCallID string
	ToolName   string
	Args       json.RawMessage
	IsMCP      bool
	Entries    []durable.Entry
	Output     *ToolOutput
}

// CompactCtx carries compaction trigger details into on_before_compact hooks.
type CompactCtx struct {
	Store           *durable.Store
	ConversationID  string
	Level           compaction.Level
	EstimatedTokens int
}

// RunEndCtx carries turn completion details into on_after_run hooks (such as GraderExtension).
type RunEndCtx struct {
	Hook                 *DurableHookCtx
	Usage                ai.Usage
	Verdict              *RubricVerdict
	MaxIterationsReached bool
}

// Extension plugs custom tools, prompt sections, durable phases, and lifecycle hooks into Engine.
type Extension interface {
	Name() string
	Tools() []Tool
	Sections() []PromptSection
	RegisterPhases(scheduler *durable.Scheduler, engine *Engine)
	DispatchTool(ctx context.Context, call *ai.ToolCall, tc *durable.TaskContext, engine *Engine) (bool, durable.Transition, error)
	OnBeforeTurn(ctx context.Context, hctx *DurableHookCtx) (HookOutcome, error)
	OnContext(ctx context.Context, hctx *DurableHookCtx, messages *[]AgentMessage) error
	OnBeforeTool(ctx context.Context, tctx *ToolCallHookCtx) (HookOutcome, error)
	OnAfterTool(ctx context.Context, tctx *ToolCallHookCtx) (HookOutcome, error)
	OnBeforeCompact(ctx context.Context, cctx *CompactCtx) (HookOutcome, error)
	OnAfterRun(ctx context.Context, rctx *RunEndCtx) (HookOutcome, error)
	OnTaskAborted(taskIDs []string)
}

// BaseExtension provides default no-op implementations for every optional Extension method.
type BaseExtension struct{}

func (BaseExtension) Tools() []Tool                                  { return nil }
func (BaseExtension) Sections() []PromptSection                      { return nil }
func (BaseExtension) RegisterPhases(_ *durable.Scheduler, _ *Engine) {}
func (BaseExtension) DispatchTool(_ context.Context, _ *ai.ToolCall, _ *durable.TaskContext, _ *Engine) (bool, durable.Transition, error) {
	return false, durable.Transition{}, nil
}
func (BaseExtension) OnBeforeTurn(_ context.Context, _ *DurableHookCtx) (HookOutcome, error) {
	return OutcomeContinue(), nil
}
func (BaseExtension) OnContext(_ context.Context, _ *DurableHookCtx, _ *[]AgentMessage) error {
	return nil
}
func (BaseExtension) OnBeforeTool(_ context.Context, _ *ToolCallHookCtx) (HookOutcome, error) {
	return OutcomeContinue(), nil
}
func (BaseExtension) OnAfterTool(_ context.Context, _ *ToolCallHookCtx) (HookOutcome, error) {
	return OutcomeContinue(), nil
}
func (BaseExtension) OnBeforeCompact(_ context.Context, _ *CompactCtx) (HookOutcome, error) {
	return OutcomeContinue(), nil
}
func (BaseExtension) OnAfterRun(_ context.Context, _ *RunEndCtx) (HookOutcome, error) {
	return OutcomeContinue(), nil
}
func (BaseExtension) OnTaskAborted(_ []string) {}

// ExtensionRunner orchestrates an ordered list of Extensions.
type ExtensionRunner struct {
	extensions []Extension
}

// NewExtensionRunner creates an ExtensionRunner over extensions.
func NewExtensionRunner(extensions []Extension) *ExtensionRunner {
	cp := make([]Extension, len(extensions))
	copy(cp, extensions)
	return &ExtensionRunner{extensions: cp}
}

// Clone returns a shallow copy of the runner slice.
func (r *ExtensionRunner) Clone() *ExtensionRunner {
	if r == nil {
		return &ExtensionRunner{}
	}
	return NewExtensionRunner(r.extensions)
}

// Push appends ext to the runner.
func (r *ExtensionRunner) Push(ext Extension) {
	r.extensions = append(r.extensions, ext)
}

// Extensions returns the registered extensions.
func (r *ExtensionRunner) Extensions() []Extension {
	if r == nil {
		return nil
	}
	return r.extensions
}

// Tools collects all tools from registered extensions.
func (r *ExtensionRunner) Tools() []Tool {
	if r == nil {
		return nil
	}
	var out []Tool
	for _, ext := range r.extensions {
		out = append(out, ext.Tools()...)
	}
	return out
}

// Sections collects all prompt sections from registered extensions.
func (r *ExtensionRunner) Sections() []PromptSection {
	if r == nil {
		return nil
	}
	var out []PromptSection
	for _, ext := range r.extensions {
		out = append(out, ext.Sections()...)
	}
	return out
}

// RegisterPhases registers all extension durable phases.
func (r *ExtensionRunner) RegisterPhases(scheduler *durable.Scheduler, engine *Engine) {
	if r == nil {
		return
	}
	for _, ext := range r.extensions {
		ext.RegisterPhases(scheduler, engine)
	}
}

// NotifyTaskAborted notifies all extensions that durable taskIDs were aborted.
func (r *ExtensionRunner) NotifyTaskAborted(taskIDs []string) {
	if r == nil || len(taskIDs) == 0 {
		return
	}
	for _, ext := range r.extensions {
		ext.OnTaskAborted(taskIDs)
	}
}

// DispatchTool returns the first extension that handles call, if any.
func (r *ExtensionRunner) DispatchTool(ctx context.Context, call *ai.ToolCall, tc *durable.TaskContext, engine *Engine) (bool, durable.Transition, error) {
	if r == nil {
		return false, durable.Transition{}, nil
	}
	for _, ext := range r.extensions {
		handled, tr, err := ext.DispatchTool(ctx, call, tc, engine)
		if handled {
			return true, tr, err
		}
	}
	return false, durable.Transition{}, nil
}

func (r *ExtensionRunner) RunBeforeTurn(ctx context.Context, hctx *DurableHookCtx) (HookOutcome, error) {
	if r == nil {
		return OutcomeContinue(), nil
	}
	for _, ext := range r.extensions {
		outcome, err := ext.OnBeforeTurn(ctx, hctx)
		if err != nil || outcome.Kind != HookContinue {
			return outcome, err
		}
	}
	return OutcomeContinue(), nil
}

func (r *ExtensionRunner) RunContext(ctx context.Context, hctx *DurableHookCtx, messages *[]AgentMessage) error {
	if r == nil {
		return nil
	}
	for _, ext := range r.extensions {
		if err := ext.OnContext(ctx, hctx, messages); err != nil {
			return err
		}
	}
	return nil
}

func (r *ExtensionRunner) RunBeforeTool(ctx context.Context, tctx *ToolCallHookCtx) (HookOutcome, error) {
	if r == nil {
		return OutcomeContinue(), nil
	}
	for _, ext := range r.extensions {
		outcome, err := ext.OnBeforeTool(ctx, tctx)
		if err != nil || outcome.Kind != HookContinue {
			return outcome, err
		}
	}
	return OutcomeContinue(), nil
}

func (r *ExtensionRunner) RunAfterTool(ctx context.Context, tctx *ToolCallHookCtx) (HookOutcome, error) {
	if r == nil {
		return OutcomeContinue(), nil
	}
	for _, ext := range r.extensions {
		outcome, err := ext.OnAfterTool(ctx, tctx)
		if err != nil || outcome.Kind != HookContinue {
			return outcome, err
		}
	}
	return OutcomeContinue(), nil
}

func (r *ExtensionRunner) RunBeforeCompact(ctx context.Context, cctx *CompactCtx) (HookOutcome, error) {
	if r == nil {
		return OutcomeContinue(), nil
	}
	for _, ext := range r.extensions {
		outcome, err := ext.OnBeforeCompact(ctx, cctx)
		if err != nil || outcome.Kind != HookContinue {
			return outcome, err
		}
	}
	return OutcomeContinue(), nil
}

func (r *ExtensionRunner) RunAfterRun(ctx context.Context, rctx *RunEndCtx) (HookOutcome, error) {
	if r == nil {
		return OutcomeContinue(), nil
	}
	for _, ext := range r.extensions {
		outcome, err := ext.OnAfterRun(ctx, rctx)
		if err != nil || outcome.Kind != HookContinue {
			return outcome, err
		}
	}
	return OutcomeContinue(), nil
}
