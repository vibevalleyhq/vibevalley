package agent

import (
	"context"
	"encoding/json"
	"vibevalley.dev/vibevalley/pkg/agent/tools"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
)

func outcomeContinueImpl() HookOutcome {
	return HookOutcome{Kind: HookContinue}
}

func outcomeParkImpl(signal string, untilMS *int64) HookOutcome {
	return HookOutcome{Kind: HookPark, Signal: signal, UntilMS: untilMS}
}

func outcomeDenyImpl(reason string, overridable bool) HookOutcome {
	return HookOutcome{Kind: HookDeny, Reason: reason, Overridable: overridable}
}

func outcomeRetryImpl(feedbackEntry json.RawMessage) HookOutcome {
	return HookOutcome{Kind: HookRetry, FeedbackEntry: feedbackEntry}
}

// ReviewRequest is passed to a ReviewProvider to assemble acceptance evidence.
type reviewRequest struct {
	Conversation string
	RequestID    string
	Prompt       string
	Candidate    string
	Rubric       *Rubric
}

// Explicit converts an explicit Rubric on ReviewRequest into an OutcomeReview.
func (r reviewRequest) Explicit() *outcomeReview {
	if r.Rubric == nil || len(r.Rubric.Markdown) == 0 {
		return nil
	}
	trimmed := trimSpace(r.Rubric.Markdown)
	if trimmed == "" {
		return nil
	}
	return &outcomeReview{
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
type outcomeReview struct {
	TaskPrompt        string
	Rubric            Rubric
	Deliverables      string
	EvidenceTruncated bool
}

// DeterministicCheckEvidence records one objective automated check result for the grader gate.
type deterministicCheckEvidence struct {
	Name    string `json:"name"`
	Passed  bool   `json:"passed"`
	Summary string `json:"summary"`
}

// DetailedOutcomeReview extends OutcomeReview with deterministic verification checks.
type detailedOutcomeReview struct {
	Review                       outcomeReview
	DeterministicChecks          []deterministicCheckEvidence
	RequireDeterministicEvidence bool
}

// Emit forwards an Event to the configured observer.
func (c *DurableHookCtx) Emit(event Event) {
	if c != nil && c.Observer != nil {
		c.Observer(event)
	}
}

func (BaseExtension) Tools() []tools.Tool                            { return nil }
func (BaseExtension) Sections() []PromptSection                      { return nil }
func (BaseExtension) Commands() []SlashCommand                       { return nil }
func (BaseExtension) RegisterPhases(_ *durable.Scheduler, _ *Engine) {}
func (BaseExtension) DispatchTool(_ context.Context, _ *ai.ToolCall, _ *durable.TaskContext, _ *Engine) (bool, durable.Transition, error) {
	return false, durable.Transition{}, nil
}
func (BaseExtension) OnBeforeTurn(_ context.Context, _ *DurableHookCtx) (HookOutcome, error) {
	return OutcomeContinue(), nil
}
func (BaseExtension) OnContext(_ context.Context, _ *DurableHookCtx, _ *[]Message) error {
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

// NewExtensionRunner creates an ExtensionRunner over extensions.
func newExtensionRunner(extensions []Extension) *ExtensionRunner {
	cp := make([]Extension, len(extensions))
	copy(cp, extensions)
	return &ExtensionRunner{extensions: cp}
}

// Clone returns a shallow copy of the runner slice.
func (r *ExtensionRunner) Clone() *ExtensionRunner {
	if r == nil {
		return &ExtensionRunner{}
	}
	return newExtensionRunner(r.extensions)
}

// Tools collects all tools from registered extensions.
func (r *ExtensionRunner) Tools() []tools.Tool {
	if r == nil {
		return nil
	}
	var out []tools.Tool
	for _, ext := range r.extensions {
		out = append(out, ext.Tools()...)
	}
	return out
}

// FindCommand looks up a registered slash command by name (case-insensitive, leading '/' optional).
func (r *ExtensionRunner) FindCommand(name string) (SlashCommand, bool) {
	if r == nil {
		return SlashCommand{}, false
	}
	want := trimSlashName(name)
	if want == "" {
		return SlashCommand{}, false
	}
	for _, ext := range r.extensions {
		for _, cmd := range ext.Commands() {
			if trimSlashName(cmd.Name) == want {
				return cmd, true
			}
		}
	}
	return SlashCommand{}, false
}

func trimSlashName(s string) string {
	s = trimSpace(s)
	for len(s) > 0 && s[0] == '/' {
		s = s[1:]
	}
	b := make([]byte, len(s))
	for i := range len(s) {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		b[i] = c
	}
	return string(b)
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

func (r *ExtensionRunner) RunContext(ctx context.Context, hctx *DurableHookCtx, messages *[]Message) error {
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
