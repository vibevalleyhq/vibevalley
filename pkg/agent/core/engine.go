package core

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/codemode"
	"vibevalley.dev/vibevalley/pkg/agent/compaction"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

const (
	GenerationKind = "pi.generation"
	ToolKind       = "pi.tool"
	ToolRun        = "run"

	PhasePrepare       = "prepare"
	PhaseGenerate      = "generate"
	PhaseToolDispatch  = "tool_dispatch"
	PhaseToolJoin      = "tool_join"
	PhaseYieldCheck    = "yield_check"
	PhaseFollowUpCheck = "follow_up_check"

	AttachedSignal   = "runtime.attached"
	PermissionSignal = "permission.decision"
)

// BrainProvider resolves the model client/tool configuration for a conversation and receives live events.
type BrainProvider interface {
	// ResolveBrain returns (nil, nil) if the target runtime is temporarily detached and should sleep on AttachedSignal.
	ResolveBrain(ctx context.Context, conversation, provider string) (*Brain, error)
	Observe(conversation, taskID string, event AgentEvent)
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

type preDenied struct {
	Reason      string `json:"reason"`
	Overridable bool   `json:"overridable"`
}

type checkpoint struct {
	Prompt              string               `json:"prompt"`
	Submission          string               `json:"submission"`
	RequestID           string               `json:"requestId"`
	LastOutput          string               `json:"lastOutput"`
	Calls               []ai.ToolCall        `json:"calls"`
	Index               int                  `json:"index"`
	BatchCalls          []string             `json:"batchCalls"`
	Step                int                  `json:"step"`
	Usage               ai.Usage             `json:"usage"`
	Iteration           uint32               `json:"iteration"`
	Rubric              *Rubric              `json:"rubric,omitempty"`
	Parked              *string              `json:"parked,omitempty"`
	ParkSignal          *string              `json:"parkSignal,omitempty"`
	ParkUntilMS         *int64               `json:"parkUntilMs,omitempty"`
	Approved            *string              `json:"approved,omitempty"`
	PreDenied           map[string]preDenied `json:"preDenied,omitempty"`
	FollowUpSubmissions []string             `json:"followUpSubmissions,omitempty"`
	FinalResult         json.RawMessage      `json:"finalResult,omitempty"`
	NextPhase           *string              `json:"nextPhase,omitempty"`
}

type toolTaskCheckpoint struct {
	ParentTaskID string          `json:"parentTaskId"`
	Step         int             `json:"step"`
	Call         ai.ToolCall     `json:"call"`
	Args         json.RawMessage `json:"args"`
	Prompt       string          `json:"prompt"`
	SubmissionID string          `json:"submissionId"`
	RequestID    string          `json:"requestId"`
	Iteration    uint32          `json:"iteration"`
}

type toolOutputRecord struct {
	CallID      string `json:"callId"`
	ToolName    string `json:"toolName"`
	Text        string `json:"text"`
	IsError     bool   `json:"isError"`
	Overridable bool   `json:"overridable"`
}

type permissionDecisionPayload struct {
	ToolCallID string `json:"toolCallId"`
	Approved   bool   `json:"approved"`
	Reason     string `json:"reason"`
}

type standInStubTool struct {
	spec ai.ToolSpec
}

func (s standInStubTool) Spec() ai.ToolSpec { return s.spec }
func (s standInStubTool) IsMCP() bool       { return false }
func (s standInStubTool) ReplaySafe() bool  { return false }
func (s standInStubTool) Execute(_ context.Context, _ json.RawMessage, _ *ToolContext) ToolOutput {
	return ToolOutputError(fmt.Sprintf("extension tool `%s` is currently unavailable after restart; reattach its extension before calling it", s.spec.Name))
}

type genPhase uint8

const (
	gpPrepare genPhase = iota + 1
	gpGenerate
	gpToolDispatch
	gpToolJoin
	gpYieldCheck
	gpFollowUpCheck
)

// Engine drives durable six-phase agent turns, tool execution, codemode, and compaction.
type Engine struct {
	store    *durable.Store
	provider BrainProvider

	mu         sync.RWMutex
	compactor  *compaction.Compactor
	extensions *ExtensionRunner
	scheduler  *durable.Scheduler
}

// NewEngine creates an Engine backed by store and provider.
func NewEngine(store *durable.Store, provider BrainProvider) *Engine {
	return &Engine{
		store:      store,
		provider:   provider,
		extensions: NewExtensionRunner(nil),
	}
}

// WithCompactor attaches a custom Compactor and returns e.
func (e *Engine) WithCompactor(c *compaction.Compactor) *Engine {
	e.SetCompactor(c)
	return e
}

// WithExtensions attaches an ExtensionRunner and returns e.
func (e *Engine) WithExtensions(r *ExtensionRunner) *Engine {
	e.SetExtensions(r)
	return e
}

// SetCompactor sets the custom Compactor.
func (e *Engine) SetCompactor(c *compaction.Compactor) {
	e.mu.Lock()
	e.compactor = c
	e.mu.Unlock()
}

// SetExtensions replaces the active ExtensionRunner.
func (e *Engine) SetExtensions(r *ExtensionRunner) {
	if r == nil {
		r = NewExtensionRunner(nil)
	}
	e.mu.Lock()
	e.extensions = r
	e.mu.Unlock()
}

// Store returns the backing durable Store.
func (e *Engine) Store() *durable.Store {
	return e.store
}

// Scheduler returns the registered Scheduler, if any.
func (e *Engine) Scheduler() *durable.Scheduler {
	e.mu.RLock()
	s := e.scheduler
	e.mu.RUnlock()
	return s
}

// ExtensionsSnapshot returns a snapshot clone of the current ExtensionRunner.
func (e *Engine) ExtensionsSnapshot() *ExtensionRunner {
	e.mu.RLock()
	r := e.extensions.Clone()
	e.mu.RUnlock()
	return r
}

// Emit forwards an AgentEvent to the BrainProvider observer.
func (e *Engine) Emit(conversation, taskID string, event AgentEvent) {
	if e.provider != nil {
		e.provider.Observe(conversation, taskID, event)
	}
}

func (e *Engine) clearAttachedSignals(ctx context.Context, taskID string) error {
	var hasPending bool
	if err := e.store.Read(ctx, func(r *durable.Read) error {
		sigs, err := r.Signals(taskID, false)
		if err != nil {
			return err
		}
		for _, s := range sigs {
			if s.SignalName == AttachedSignal {
				hasPending = true
				break
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if !hasPending {
		return nil
	}
	return e.store.Write(ctx, func(tx *durable.Tx) error {
		for {
			sig, err := tx.ConsumeFirstSignal(taskID, AttachedSignal)
			if err != nil {
				return err
			}
			if sig == nil {
				return nil
			}
		}
	})
}

// Register binds all six generation phases, tool runner, codemode phases, and extension phases onto s.
func (e *Engine) Register(s *durable.Scheduler) {
	e.mu.Lock()
	e.scheduler = s
	e.mu.Unlock()

	codemode.RegisterWith(s, func(ctx context.Context, tc *durable.TaskContext, name string, args json.RawMessage) (durable.Transition, error) {
		return e.RunCodeModeTool(ctx, tc, name, args)
	})

	phases := []struct {
		name string
		kind genPhase
	}{
		{PhasePrepare, gpPrepare},
		{PhaseGenerate, gpGenerate},
		{PhaseToolDispatch, gpToolDispatch},
		{PhaseToolJoin, gpToolJoin},
		{PhaseYieldCheck, gpYieldCheck},
		{PhaseFollowUpCheck, gpFollowUpCheck},
	}

	for _, ph := range phases {
		phaseName := ph.name
		phaseKind := ph.kind
		s.Register(GenerationKind, phaseName, func(ctx context.Context, tc *durable.TaskContext) (durable.Transition, error) {
			var cp checkpoint
			if len(tc.Task.Checkpoint) > 0 {
				if err := json.Unmarshal(tc.Task.Checkpoint, &cp); err != nil {
					return durable.Transition{}, durable.WrapError(durable.ErrJSON, "decode generation checkpoint", err)
				}
			}
			// A journal transaction can commit before the scheduler records the phase transition.
			if cp.NextPhase != nil && *cp.NextPhase != "" {
				next := *cp.NextPhase
				cp.NextPhase = nil
				return nextPhaseTransition(&cp, next)
			}
			conv := tc.Task.ConversationID
			var provider string
			if err := e.store.Read(ctx, func(r *durable.Read) error {
				c, err := r.Conversation(conv)
				if err != nil {
					return err
				}
				provider = c.ProviderAffinity
				return nil
			}); err != nil {
				return durable.Transition{}, err
			}
			brain, err := e.provider.ResolveBrain(ctx, conv, provider)
			if err != nil {
				return durable.Transition{}, err
			}
			if brain == nil {
				return sleepTransition(phaseName, &cp, AttachedSignal, nil)
			}
			if strings.HasPrefix(conv, "worker:") {
				if err := e.clearAttachedSignals(ctx, tc.Task.ID); err != nil {
					return durable.Transition{}, err
				}
			}
			var tr durable.Transition
			switch phaseKind {
			case gpPrepare:
				tr, err = e.phasePrepare(ctx, tc, &cp)
			case gpGenerate:
				tr, err = e.phaseGenerate(ctx, tc, &cp)
			case gpToolDispatch:
				tr, err = e.phaseToolDispatch(ctx, tc, &cp)
			case gpToolJoin:
				tr, err = e.phaseToolJoin(ctx, tc, &cp)
			case gpYieldCheck:
				tr, err = e.phaseYieldCheck(ctx, tc, &cp)
			case gpFollowUpCheck:
				tr, err = e.phaseFollowUpCheck(ctx, tc, &cp)
			}
			if err != nil && !tc.IsCancelled() {
				e.settleFailed(ctx, tc, &cp, err)
				return durable.Fail(err.Error()), nil
			}
			return tr, err
		})
	}

	s.Register(ToolKind, ToolRun, func(ctx context.Context, tc *durable.TaskContext) (durable.Transition, error) {
		return e.phaseToolRun(ctx, tc)
	})

	e.ExtensionsSnapshot().RegisterPhases(s, e)
}

type promptSubmissionPayload struct {
	Text          string  `json:"text"`
	Source        string  `json:"source"`
	TrustedIntent *string `json:"trustedIntent"`
}

// Submit submits a new prompt (or steer / follow_up when busy) into the durable store.
func (e *Engine) Submit(ctx context.Context, req Request) (durable.Submission, durable.Task, bool, error) {
	return e.SubmitWith(ctx, req, nil)
}

// SubmitWith submits a prompt and invokes placed inside the same write transaction when newly placed.
func (e *Engine) SubmitWith(ctx context.Context, req Request, placed func(tx *durable.Tx, task *durable.Task) error) (durable.Submission, durable.Task, bool, error) {
	whenBusy := req.WhenBusy
	if whenBusy == "" {
		whenBusy = WhenBusyReject
	}

	var outSub durable.Submission
	var outTask durable.Task
	var dedup bool

	err := e.store.Write(ctx, func(tx *durable.Tx) error {
		var txErr error
		outSub, outTask, dedup, txErr = submitInTx(tx, req, whenBusy, placed)
		return txErr
	})
	if err != nil {
		return durable.Submission{}, durable.Task{}, false, err
	}

	if !dedup && outTask.Status != durable.TaskTerminal && outSub.Kind == KindPrompt {
		e.Emit(req.Conversation, outTask.ID, AgentEvent{Kind: EventAgentStart})
	}
	if s := e.Scheduler(); s != nil {
		s.Wake()
	}
	return outSub, outTask, dedup, nil
}

func submitInTx(tx *durable.Tx, req Request, whenBusy WhenBusy, placed func(tx *durable.Tx, task *durable.Task) error) (durable.Submission, durable.Task, bool, error) {
	if err := ensureConversationExists(tx, req); err != nil {
		return durable.Submission{}, durable.Task{}, false, err
	}
	existing, err := tx.SubmissionByRequest(req.Conversation, req.RequestID)
	if err != nil {
		return durable.Submission{}, durable.Task{}, false, err
	}
	if existing != nil {
		task, err := findGenerationTaskForSubmission(tx.Read, req.Conversation, existing)
		if err != nil {
			return durable.Submission{}, durable.Task{}, false, err
		}
		return *existing, task, true, nil
	}

	activeTask, err := findActiveGenerationTask(tx, req.Conversation)
	if err != nil {
		return durable.Submission{}, durable.Task{}, false, err
	}
	if activeTask != nil {
		sub, err := submitWhileBusy(tx, req, whenBusy)
		if err != nil {
			return durable.Submission{}, durable.Task{}, false, err
		}
		return sub, *activeTask, false, nil
	}

	return placeNewPromptSubmission(tx, req, placed)
}

func ensureConversationExists(tx *durable.Tx, req Request) error {
	if _, err := tx.Conversation(req.Conversation); err != nil {
		if !durable.IsKind(err, durable.ErrMissing) {
			return err
		}
		if _, err := tx.CreateOwnedConversation(req.Conversation, req.Provider, req.OwnerTask); err != nil {
			return err
		}
	}
	return nil
}

func findActiveGenerationTask(tx *durable.Tx, conv string) (*durable.Task, error) {
	tasks, err := tx.TasksByConversation(conv)
	if err != nil {
		return nil, err
	}
	for i := range tasks {
		if tasks[i].Kind == GenerationKind && tasks[i].Status != durable.TaskTerminal {
			t := tasks[i]
			return &t, nil
		}
	}
	return nil, nil
}

func submitWhileBusy(tx *durable.Tx, req Request, whenBusy WhenBusy) (durable.Submission, error) {
	switch whenBusy {
	case WhenBusySteer:
		sub, _, err := SubmitSteer(tx, req.Conversation, req.RequestID, req.Prompt)
		return sub, err
	case WhenBusyQueue:
		sub, _, err := SubmitFollowUp(tx, req.Conversation, req.RequestID, req.Prompt, req.NotifyTask)
		return sub, err
	default:
		return durable.Submission{}, durable.NewError(durable.ErrInvalid, "conversation already has an active generation")
	}
}

func placeNewPromptSubmission(tx *durable.Tx, req Request, placed func(tx *durable.Tx, task *durable.Task) error) (durable.Submission, durable.Task, bool, error) {
	payloadBytes, err := json.Marshal(promptSubmissionPayload{
		Text:          req.Prompt,
		Source:        req.Source,
		TrustedIntent: req.TrustedIntent,
	})
	if err != nil {
		return durable.Submission{}, durable.Task{}, false, durable.WrapError(durable.ErrJSON, "marshal prompt payload", err)
	}
	sub, _, err := SubmitPrompt(tx, req.Conversation, req.RequestID, payloadBytes, req.NotifyTask)
	if err != nil {
		return durable.Submission{}, durable.Task{}, false, err
	}
	sub, err = tx.SetSubmissionStatus(sub.ID, durable.SubmissionPlaced)
	if err != nil {
		return durable.Submission{}, durable.Task{}, false, err
	}

	cpBytes, err := json.Marshal(checkpoint{
		Prompt:     req.Prompt,
		Submission: sub.ID,
		RequestID:  req.RequestID,
		Rubric:     req.Rubric,
	})
	if err != nil {
		return durable.Submission{}, durable.Task{}, false, durable.WrapError(durable.ErrJSON, "marshal initial checkpoint", err)
	}

	t := durable.NewTask(GenerationKind, PhasePrepare)
	t.ID = "gen-" + sub.ID
	t.IsModelTask = true
	t.ConversationID = req.Conversation
	t.OwnerTaskID = req.OwnerTask
	t.Checkpoint = cpBytes

	if err := appendSystemPromptIfChanged(tx, req.Conversation, req.System); err != nil {
		return durable.Submission{}, durable.Task{}, false, err
	}
	if _, err := tx.AppendEntry(req.Conversation, "pi.user", sub.Payload); err != nil {
		return durable.Submission{}, durable.Task{}, false, err
	}
	task, _, err := tx.CreateTask(t)
	if err != nil {
		return durable.Submission{}, durable.Task{}, false, err
	}
	if placed != nil {
		if err := placed(tx, &task); err != nil {
			return durable.Submission{}, durable.Task{}, false, err
		}
	}
	return sub, task, false, nil
}

func appendSystemPromptIfChanged(tx *durable.Tx, conv, system string) error {
	if system == "" {
		return nil
	}
	entries, err := tx.Entries(conv, 1)
	if err != nil {
		return err
	}
	var priorSys *durable.Entry
	for _, entryCopy := range slices.Backward(entries) {
		if entryCopy.Kind == "pi.system" {
			priorSys = &entryCopy
			break
		}
	}
	if priorSys != nil {
		if priorText, _ := extractTextPayload(priorSys.Payload); priorText == system {
			return nil
		}
	}
	sysBytes, err := json.Marshal(textEntryPayload{
		Text:  system,
		Delta: priorSys != nil,
	})
	if err != nil {
		return durable.WrapError(durable.ErrJSON, "marshal system entry", err)
	}
	_, err = tx.AppendEntry(conv, "pi.system", sysBytes)
	return err
}

type errorSettlementPayload struct {
	Error string `json:"error"`
}

func (e *Engine) settleFailed(ctx context.Context, tc *durable.TaskContext, cp *checkpoint, runErr error) {
	payload, _ := json.Marshal(errorSettlementPayload{Error: runErr.Error()})
	conv := tc.Task.ConversationID
	_ = e.store.Write(ctx, func(tx *durable.Tx) error {
		if cp.Submission != "" {
			_, _ = tx.Settle(cp.Submission, durable.SubmissionUnanswered, payload)
		}
		for _, fid := range cp.FollowUpSubmissions {
			_, _ = tx.Settle(fid, durable.SubmissionUnanswered, payload)
		}
		if steers, err := TakePendingSteers(tx, conv); err == nil {
			for _, q := range steers {
				_, _ = tx.Settle(q.ID, durable.SubmissionUnanswered, payload)
			}
		}
		if followUps, err := TakePendingFollowUps(tx, conv); err == nil {
			for _, q := range followUps {
				_, _ = tx.Settle(q.ID, durable.SubmissionUnanswered, payload)
			}
		}
		return nil
	})

	outcome := TurnFailed
	if strings.Contains(runErr.Error(), "model step limit reached") {
		outcome = TurnTooLong
	}
	var code *oarcore.ErrorCode
	if durable.IsKind(runErr, durable.ErrMissingApiKey) {
		c := oarcore.ErrorCodeMissingApiKey
		code = &c
	}
	e.Emit(conv, tc.Task.ID, AgentEvent{
		Kind:    EventError,
		Message: runErr.Error(),
		Code:    code,
	})
	e.Emit(conv, tc.Task.ID, AgentEvent{
		Kind:    EventAgentEnd,
		Outcome: outcome,
		Usage:   cp.Usage,
		Text:    cp.LastOutput,
	})
}

func (e *Engine) resolveBrainRequired(ctx context.Context, conv, provider string) (*Brain, error) {
	brain, err := e.provider.ResolveBrain(ctx, conv, provider)
	if err != nil {
		return nil, err
	}
	if brain == nil {
		return nil, durable.NewError(durable.ErrInvalid, "worker runtime is detached")
	}
	return brain, nil
}

func (e *Engine) makeHookCtx(tc *durable.TaskContext, cp *checkpoint, brain *Brain, obs func(AgentEvent)) *DurableHookCtx {
	return &DurableHookCtx{
		Store:          e.store,
		Scheduler:      e.Scheduler(),
		TC:             tc,
		Brain:          brain,
		ConversationID: tc.Task.ConversationID,
		TaskID:         tc.Task.ID,
		Step:           cp.Step,
		Iteration:      cp.Iteration,
		Prompt:         cp.Prompt,
		LastOutput:     cp.LastOutput,
		SubmissionID:   cp.Submission,
		RequestID:      cp.RequestID,
		Cancel:         ai.CancelTokenFromContext(tc.Context()),
		Rubric:         cp.Rubric,
		Observer:       obs,
	}
}

func (e *Engine) effectiveCompactor(brain *Brain) *compaction.Compactor {
	e.mu.RLock()
	custom := e.compactor
	e.mu.RUnlock()
	if custom != nil {
		return custom
	}
	return compaction.WithLLM(e.store, brain.Client, brain.Model)
}
