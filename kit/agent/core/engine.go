package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/kit/agent/ai"
	"vibevalley.dev/vibevalley/kit/agent/codemode"
	"vibevalley.dev/vibevalley/kit/agent/compaction"
	"vibevalley.dev/vibevalley/kit/agent/durable"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	oarcore "vibevalley.dev/vibevalley/kit/oar/core"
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
		if _, err := tx.Conversation(req.Conversation); err != nil {
			if durable.IsKind(err, durable.ErrMissing) {
				if _, err := tx.CreateOwnedConversation(req.Conversation, req.Provider, req.OwnerTask); err != nil {
					return err
				}
			} else {
				return err
			}
		}

		existing, err := tx.SubmissionByRequest(req.Conversation, req.RequestID)
		if err != nil {
			return err
		}
		if existing != nil {
			task, err := findGenerationTaskForSubmission(tx.Read, req.Conversation, existing)
			if err != nil {
				return err
			}
			outSub = *existing
			outTask = task
			dedup = true
			return nil
		}

		tasks, err := tx.TasksByConversation(req.Conversation)
		if err != nil {
			return err
		}
		var activeTask *durable.Task
		for i := range tasks {
			if tasks[i].Kind == GenerationKind && tasks[i].Status != durable.TaskTerminal {
				t := tasks[i]
				activeTask = &t
				break
			}
		}
		if activeTask != nil {
			var sub durable.Submission
			switch whenBusy {
			case WhenBusyReject:
				return durable.NewError(durable.ErrInvalid, "conversation already has an active generation")
			case WhenBusySteer:
				sub, _, err = SubmitSteer(tx, req.Conversation, req.RequestID, req.Prompt)
				if err != nil {
					return err
				}
			case WhenBusyQueue:
				sub, _, err = SubmitFollowUp(tx, req.Conversation, req.RequestID, req.Prompt, req.NotifyTask)
				if err != nil {
					return err
				}
			default:
				return durable.NewError(durable.ErrInvalid, "conversation already has an active generation")
			}
			outSub = sub
			outTask = *activeTask
			dedup = false
			return nil
		}

		payloadBytes, err := json.Marshal(promptSubmissionPayload{
			Text:          req.Prompt,
			Source:        req.Source,
			TrustedIntent: req.TrustedIntent,
		})
		if err != nil {
			return durable.WrapError(durable.ErrJSON, "marshal prompt payload", err)
		}
		sub, _, err := SubmitPrompt(tx, req.Conversation, req.RequestID, payloadBytes, req.NotifyTask)
		if err != nil {
			return err
		}
		sub, err = tx.SetSubmissionStatus(sub.ID, durable.SubmissionPlaced)
		if err != nil {
			return err
		}

		cpBytes, err := json.Marshal(checkpoint{
			Prompt:     req.Prompt,
			Submission: sub.ID,
			RequestID:  req.RequestID,
			Rubric:     req.Rubric,
		})
		if err != nil {
			return durable.WrapError(durable.ErrJSON, "marshal initial checkpoint", err)
		}

		t := durable.NewTask(GenerationKind, PhasePrepare)
		t.ID = "gen-" + sub.ID
		t.IsModelTask = true
		t.ConversationID = req.Conversation
		t.OwnerTaskID = req.OwnerTask
		t.Checkpoint = cpBytes

		if req.System != "" {
			entries, err := tx.Entries(req.Conversation, 1)
			if err != nil {
				return err
			}
			var priorSys *durable.Entry
			for i := len(entries) - 1; i >= 0; i-- {
				if entries[i].Kind == "pi.system" {
					entryCopy := entries[i]
					priorSys = &entryCopy
					break
				}
			}
			needAppend := true
			if priorSys != nil {
				priorText, _ := extractTextPayload(priorSys.Payload)
				if priorText == req.System {
					needAppend = false
				}
			}
			if needAppend {
				sysBytes, err := json.Marshal(textEntryPayload{
					Text:  req.System,
					Delta: priorSys != nil,
				})
				if err != nil {
					return durable.WrapError(durable.ErrJSON, "marshal system entry", err)
				}
				if _, err := tx.AppendEntry(req.Conversation, "pi.system", sysBytes); err != nil {
					return err
				}
			}
		}

		if _, err := tx.AppendEntry(req.Conversation, "pi.user", sub.Payload); err != nil {
			return err
		}
		task, _, err := tx.CreateTask(t)
		if err != nil {
			return err
		}
		if placed != nil {
			if err := placed(tx, &task); err != nil {
				return err
			}
		}
		outSub = sub
		outTask = task
		dedup = false
		return nil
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

type compactionEventPayload struct {
	Level   string `json:"level"`
	Summary string `json:"summary"`
}

func (e *Engine) phasePrepare(ctx context.Context, tc *durable.TaskContext, cp *checkpoint) (durable.Transition, error) {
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

	brain, err := e.resolveBrainRequired(ctx, conv, provider)
	if err != nil {
		return durable.Transition{}, err
	}
	runner := e.ExtensionsSnapshot()
	obs := func(ev AgentEvent) { e.Emit(conv, tc.Task.ID, ev) }
	hctx := e.makeHookCtx(tc, cp, brain, obs)

	outcome, err := runner.RunBeforeTurn(ctx, hctx)
	if err != nil {
		return durable.Transition{}, err
	}
	switch outcome.Kind {
	case HookPark:
		return sleepTransition(PhasePrepare, cp, outcome.Signal, outcome.UntilMS)
	case HookDeny:
		return durable.Transition{}, durable.NewError(durable.ErrInvalid, outcome.Reason)
	}

	comp := e.effectiveCompactor(brain)
	var estTokens int
	var prevCompactionSeq *int64
	if err := e.store.Read(ctx, func(r *durable.Read) error {
		entries, err := r.VisibleEntries(conv)
		if err != nil {
			return err
		}
		estTokens = compaction.EstimateTokens(entries)
		for i := len(entries) - 1; i >= 0; i-- {
			if entries[i].Kind == "pi.compaction" {
				seq := entries[i].Seq
				prevCompactionSeq = &seq
				break
			}
		}
		return nil
	}); err != nil {
		return durable.Transition{}, err
	}

	if estTokens >= comp.SoftTokens {
		level := compaction.LevelSoft
		if estTokens >= comp.HardTokens {
			level = compaction.LevelHard
		}
		cctx := &CompactCtx{
			Store:           e.store,
			ConversationID:  conv,
			Level:           level,
			EstimatedTokens: estTokens,
		}
		cOut, err := runner.RunBeforeCompact(ctx, cctx)
		if err != nil {
			return durable.Transition{}, err
		}
		switch cOut.Kind {
		case HookContinue:
			if err := comp.BeforeRequest(ctx, conv); err != nil {
				return durable.Transition{}, err
			}
			var newEntry *durable.Entry
			if err := e.store.Read(ctx, func(r *durable.Read) error {
				entries, err := r.VisibleEntries(conv)
				if err != nil {
					return err
				}
				for i := len(entries) - 1; i >= 0; i-- {
					if entries[i].Kind == "pi.compaction" {
						if prevCompactionSeq == nil || entries[i].Seq != *prevCompactionSeq {
							copyE := entries[i]
							newEntry = &copyE
						}
						break
					}
				}
				return nil
			}); err != nil {
				return durable.Transition{}, err
			}
			if newEntry != nil {
				var p compactionEventPayload
				_ = json.Unmarshal(newEntry.Payload, &p)
				if p.Level == "" {
					p.Level = "soft"
				}
				e.Emit(conv, tc.Task.ID, AgentEvent{
					Kind:    EventCompacted,
					Level:   p.Level,
					Summary: p.Summary,
				})
			}
		case HookPark:
			return sleepTransition(PhasePrepare, cp, cOut.Signal, cOut.UntilMS)
		}
	}

	return nextPhaseTransition(cp, PhaseGenerate)
}

func (e *Engine) phaseGenerate(ctx context.Context, tc *durable.TaskContext, cp *checkpoint) (durable.Transition, error) {
	conv := tc.Task.ConversationID
	tr, err := LoadTranscript(ctx, e.store, conv)
	if err != nil {
		return durable.Transition{}, err
	}
	brain, err := e.resolveBrainRequired(ctx, conv, tr.ProviderAffinity)
	if err != nil {
		return durable.Transition{}, err
	}
	maxSteps := brain.MaxSteps
	if maxSteps <= 0 {
		maxSteps = 200
	}
	if cp.Step >= maxSteps {
		return durable.Transition{}, durable.NewError(durable.ErrInvalid, "model step limit reached")
	}

	e.Emit(conv, tc.Task.ID, AgentEvent{Kind: EventTurnStart, Step: cp.Step + 1})

	runner := e.ExtensionsSnapshot()
	obs := func(ev AgentEvent) { e.Emit(conv, tc.Task.ID, ev) }
	hctx := e.makeHookCtx(tc, cp, brain, obs)

	agentMsgs, err := TransformContext(ctx, tr.AgentMessages(), runner, hctx)
	if err != nil {
		return durable.Transition{}, err
	}
	messages := ConvertToLLM(agentMsgs)
	tools, err := e.collectToolSpecs(ctx, conv, brain, runner)
	if err != nil {
		return durable.Transition{}, err
	}

	req := &ai.ChatRequest{
		Model:    brain.Model,
		Messages: messages,
		Tools:    tools,
		Effort:   brain.Effort,
	}

	callCtx := tc.Context()
	emittedAnyDelta := false
	resp, callErr := brain.Client.Complete(callCtx, req, func(delta ai.Delta) {
		emittedAnyDelta = true
		switch delta.Kind {
		case ai.DeltaText:
			e.Emit(conv, tc.Task.ID, AgentEvent{Kind: EventTextDelta, Delta: delta.Text})
		case ai.DeltaReasoning:
			e.Emit(conv, tc.Task.ID, AgentEvent{Kind: EventReasoningDelta, Delta: delta.Text})
		}
	})

	if callErr != nil && ai.IsKind(callErr, ai.ErrContextOverflow) && !emittedAnyDelta {
		comp := e.effectiveCompactor(brain)
		entry, cErr := comp.Compact(ctx, conv, compaction.LevelOverflow, nil)
		if cErr != nil {
			return durable.Transition{}, cErr
		}
		if entry != nil {
			var p compactionEventPayload
			_ = json.Unmarshal(entry.Payload, &p)
			e.Emit(conv, tc.Task.ID, AgentEvent{
				Kind:    EventCompacted,
				Level:   "overflow",
				Summary: p.Summary,
			})
		}
		tr2, err := LoadTranscript(ctx, e.store, conv)
		if err != nil {
			return durable.Transition{}, err
		}
		agentMsgs2, err := TransformContext(ctx, tr2.AgentMessages(), runner, hctx)
		if err != nil {
			return durable.Transition{}, err
		}
		req.Messages = ConvertToLLM(agentMsgs2)
		resp, callErr = brain.Client.Complete(callCtx, req, func(delta ai.Delta) {
			switch delta.Kind {
			case ai.DeltaText:
				e.Emit(conv, tc.Task.ID, AgentEvent{Kind: EventTextDelta, Delta: delta.Text})
			case ai.DeltaReasoning:
				e.Emit(conv, tc.Task.ID, AgentEvent{Kind: EventReasoningDelta, Delta: delta.Text})
			}
		})
	}

	if callErr != nil {
		if ai.IsKind(callErr, ai.ErrNoKey) {
			return durable.Transition{}, durable.NewError(durable.ErrMissingApiKey, "")
		}
		return durable.Transition{}, durable.NewError(durable.ErrInvalid, callErr.Error())
	}

	usageTotals := UsageTotalsFromUsage(brain.Model, resp.Usage)
	payload, err := ModelPayload(&resp.Message, tc.Task.ID)
	if err != nil {
		return durable.Transition{}, err
	}

	cp.Step++
	cp.Usage.Add(resp.Usage)
	cp.LastOutput = resp.Message.ContentText()
	cp.Calls = resp.Message.ToolCalls
	cp.Index = 0
	cp.BatchCalls = nil
	cp.Parked = nil
	cp.ParkSignal = nil
	cp.ParkUntilMS = nil
	cp.Approved = nil
	cp.PreDenied = nil

	next := PhaseToolDispatch
	if len(cp.Calls) == 0 {
		next = PhaseYieldCheck
	}

	if err := e.store.Write(ctx, func(tx *durable.Tx) error {
		task, err := runningTask(tc, tx)
		if err != nil {
			return err
		}
		if _, err := tx.AppendEntry(conv, "pi.assistant", payload); err != nil {
			return err
		}
		if err := usageTotals.Record(tx, conv); err != nil {
			return err
		}
		return checkpointTransition(&task, tx, cp, next)
	}); err != nil {
		return durable.Transition{}, err
	}

	e.Emit(conv, tc.Task.ID, AgentEvent{
		Kind:  EventTurnEnd,
		Step:  cp.Step,
		Usage: resp.Usage,
	})
	return nextPhaseTransition(cp, next)
}

func (e *Engine) collectToolSpecs(ctx context.Context, conv string, brain *Brain, runner *ExtensionRunner) ([]ai.ToolSpec, error) {
	var specs []ai.ToolSpec
	seen := make(map[string]struct{})
	for _, t := range brain.Tools {
		spec := t.Spec()
		if _, dup := seen[spec.Name]; !dup {
			seen[spec.Name] = struct{}{}
			specs = append(specs, spec)
		}
	}
	for _, t := range runner.Tools() {
		spec := t.Spec()
		if _, dup := seen[spec.Name]; !dup {
			seen[spec.Name] = struct{}{}
			specs = append(specs, spec)
		}
	}
	var standin StandInState
	if err := e.store.Read(ctx, func(r *durable.Read) error {
		var err error
		standin, err = ReadDoc(r, StandInDoc, ConversationScope, conv)
		return err
	}); err != nil {
		return nil, err
	}
	for _, spec := range standin.ToolSpecs {
		if _, dup := seen[spec.Name]; !dup {
			seen[spec.Name] = struct{}{}
			specs = append(specs, spec)
		}
	}
	return specs, nil
}

func (e *Engine) resolveTool(ctx context.Context, conv string, brain *Brain, extTools []Tool, name string) (Tool, error) {
	for _, t := range brain.Tools {
		if t.Spec().Name == name {
			return t, nil
		}
	}
	for _, t := range extTools {
		if t.Spec().Name == name {
			return t, nil
		}
	}
	var standin StandInState
	if err := e.store.Read(ctx, func(r *durable.Read) error {
		var err error
		standin, err = ReadDoc(r, StandInDoc, ConversationScope, conv)
		return err
	}); err != nil {
		return nil, err
	}
	for _, spec := range standin.ToolSpecs {
		if spec.Name == name {
			return standInStubTool{spec: spec}, nil
		}
	}
	return nil, nil
}

func (e *Engine) phaseToolDispatch(ctx context.Context, tc *durable.TaskContext, cp *checkpoint) (durable.Transition, error) {
	conv := tc.Task.ConversationID
	tr, err := LoadTranscript(ctx, e.store, conv)
	if err != nil {
		return durable.Transition{}, err
	}
	brain, err := e.resolveBrainRequired(ctx, conv, tr.ProviderAffinity)
	if err != nil {
		return durable.Transition{}, err
	}
	runner := e.ExtensionsSnapshot()
	extTools := runner.Tools()
	obs := func(ev AgentEvent) { e.Emit(conv, tc.Task.ID, ev) }

	for cp.Index < len(cp.Calls) {
		call := cp.Calls[cp.Index]
		if tc.IsCancelled() {
			return durable.Transition{}, durable.NewError(durable.ErrInvalid, "generation cancelled")
		}

		if denied, ok := cp.PreDenied[call.ID]; ok {
			delete(cp.PreDenied, call.ID)
			if err := e.recordDeniedTool(ctx, tc, cp, &call, denied.Reason, denied.Overridable); err != nil {
				return durable.Transition{}, err
			}
			continue
		}

		if cp.Parked != nil {
			parkedID := *cp.Parked
			signalName := PermissionSignal
			if cp.ParkSignal != nil && *cp.ParkSignal != "" {
				signalName = *cp.ParkSignal
			}
			untilMS := cp.ParkUntilMS
			if tc.Signal != nil && tc.Signal.SignalName == PermissionSignal {
				var dec permissionDecisionPayload
				if err := json.Unmarshal(tc.Signal.Payload, &dec); err != nil {
					return durable.Transition{}, durable.WrapError(durable.ErrJSON, "decode permission decision", err)
				}
				if dec.ToolCallID != parkedID {
					return sleepTransition(PhaseToolDispatch, cp, signalName, untilMS)
				}
				cp.Parked = nil
				cp.ParkSignal = nil
				cp.ParkUntilMS = nil
				if dec.Approved {
					idCopy := parkedID
					cp.Approved = &idCopy
				} else {
					reason := dec.Reason
					if reason == "" {
						reason = "permission denied by user"
					}
					if err := e.recordDeniedTool(ctx, tc, cp, &call, reason, true); err != nil {
						return durable.Transition{}, err
					}
					continue
				}
			} else if tc.Signal != nil && tc.Signal.SignalName == signalName {
				cp.Parked = nil
				cp.ParkSignal = nil
				cp.ParkUntilMS = nil
			} else {
				return sleepTransition(PhaseToolDispatch, cp, signalName, untilMS)
			}
		}

		args, err := parseCallArgs(call.Arguments)
		if err != nil {
			if recErr := e.recordDeniedTool(ctx, tc, cp, &call, fmt.Sprintf("invalid arguments: %v", err), false); recErr != nil {
				return durable.Transition{}, recErr
			}
			continue
		}

		resolved, err := e.resolveTool(ctx, conv, brain, extTools, call.Name)
		if err != nil {
			return durable.Transition{}, err
		}
		isMCP := resolved != nil && resolved.IsMCP()

		if cp.Approved == nil || *cp.Approved != call.ID {
			hctx := e.makeHookCtx(tc, cp, brain, obs)
			tctx := &ToolCallHookCtx{
				Hook:       hctx,
				ToolCallID: call.ID,
				ToolName:   call.Name,
				Args:       args,
				IsMCP:      isMCP,
				Entries:    tr.Entries,
			}
			out, err := runner.RunBeforeTool(ctx, tctx)
			if err != nil {
				return durable.Transition{}, err
			}
			switch out.Kind {
			case HookPark:
				idCopy := call.ID
				sigCopy := out.Signal
				cp.Parked = &idCopy
				cp.ParkSignal = &sigCopy
				cp.ParkUntilMS = out.UntilMS
				cpBytes, err := json.Marshal(cp)
				if err != nil {
					return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal parked checkpoint", err)
				}
				if err := tc.Checkpoint(ctx, cpBytes); err != nil {
					return durable.Transition{}, err
				}
				return sleepTransition(PhaseToolDispatch, cp, out.Signal, out.UntilMS)
			case HookDeny:
				if err := e.recordDeniedTool(ctx, tc, cp, &call, out.Reason, out.Overridable); err != nil {
					return durable.Transition{}, err
				}
				continue
			}
		}
		cp.Approved = nil

		type batchItem struct {
			call ai.ToolCall
			args json.RawMessage
		}
		batch := []batchItem{{call: call, args: args}}
		firstSafe := resolved != nil && resolved.ReplaySafe()
		if firstSafe {
			for j := cp.Index + 1; j < len(cp.Calls); j++ {
				nextCall := cp.Calls[j]
				nextTool, err := e.resolveTool(ctx, conv, brain, extTools, nextCall.Name)
				if err != nil {
					return durable.Transition{}, err
				}
				if nextTool == nil || !nextTool.ReplaySafe() {
					break
				}
				nextArgs, err := parseCallArgs(nextCall.Arguments)
				if err != nil {
					break
				}
				nextHookCtx := e.makeHookCtx(tc, cp, brain, obs)
				nextToolCtx := &ToolCallHookCtx{
					Hook:       nextHookCtx,
					ToolCallID: nextCall.ID,
					ToolName:   nextCall.Name,
					Args:       nextArgs,
					IsMCP:      nextTool.IsMCP(),
					Entries:    tr.Entries,
				}
				out, err := runner.RunBeforeTool(ctx, nextToolCtx)
				if err != nil {
					return durable.Transition{}, err
				}
				if out.Kind == HookContinue {
					batch = append(batch, batchItem{call: nextCall, args: nextArgs})
				} else if out.Kind == HookPark {
					idCopy := nextCall.ID
					sigCopy := out.Signal
					cp.Parked = &idCopy
					cp.ParkSignal = &sigCopy
					cp.ParkUntilMS = out.UntilMS
					break
				} else if out.Kind == HookDeny {
					if cp.PreDenied == nil {
						cp.PreDenied = make(map[string]preDenied)
					}
					cp.PreDenied[nextCall.ID] = preDenied{Reason: out.Reason, Overridable: out.Overridable}
					break
				} else {
					break
				}
			}
		}

		childIDs := make([]string, 0, len(batch))
		for _, item := range batch {
			dedup := fmt.Sprintf("%s:s%d:c%s", tc.Task.ID, cp.Step, item.call.ID)
			child := durable.NewTask(ToolKind, ToolRun)
			child.DedupKey = dedup
			childCP, err := json.Marshal(toolTaskCheckpoint{
				ParentTaskID: tc.Task.ID,
				Step:         cp.Step,
				Call:         item.call,
				Args:         item.args,
				Prompt:       cp.Prompt,
				SubmissionID: cp.Submission,
				RequestID:    cp.RequestID,
				Iteration:    cp.Iteration,
			})
			if err != nil {
				return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal tool task checkpoint", err)
			}
			child.Checkpoint = childCP
			spawned, _, err := tc.SpawnChild(ctx, child)
			if err != nil {
				return durable.Transition{}, err
			}
			childIDs = append(childIDs, spawned.ID)
		}
		cp.BatchCalls = childIDs
		cpBytes, err := json.Marshal(cp)
		if err != nil {
			return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal wait checkpoint", err)
		}
		return durable.WaitChildren(PhaseToolJoin, cpBytes, durable.WaitModeAllSettled, childIDs), nil
	}

	cp.Calls = nil
	cp.Index = 0
	cp.BatchCalls = nil
	return nextPhaseTransition(cp, PhasePrepare)
}

func (e *Engine) recordDeniedTool(ctx context.Context, tc *durable.TaskContext, cp *checkpoint, call *ai.ToolCall, reason string, overridable bool) error {
	conv := tc.Task.ConversationID
	cp.Index++
	okVal := false
	ovVal := overridable
	payload, err := json.Marshal(toolResultEntryWire{
		ToolCallID:        call.ID,
		ToolName:          call.Name,
		Ok:                &okVal,
		ClientOverridable: &ovVal,
		Error:             reason,
	})
	if err != nil {
		return durable.WrapError(durable.ErrJSON, "marshal denied tool result", err)
	}
	cpBytes, err := json.Marshal(cp)
	if err != nil {
		return durable.WrapError(durable.ErrJSON, "marshal checkpoint", err)
	}
	if err := e.store.Write(ctx, func(tx *durable.Tx) error {
		task, err := runningTask(tc, tx)
		if err != nil {
			return err
		}
		if _, err := tx.AppendEntry(conv, "pi.tool_result", payload); err != nil {
			return err
		}
		task.Checkpoint = cpBytes
		_, err = tx.UpdateTask(task)
		return err
	}); err != nil {
		return err
	}
	e.Emit(conv, tc.Task.ID, AgentEvent{
		Kind:   EventToolEnd,
		ID:     call.ID,
		Name:   call.Name,
		Output: ToolOutputError(reason),
	})
	return nil
}

func memoLookup(memo json.RawMessage, key string) (json.RawMessage, bool) {
	if len(memo) == 0 {
		return nil, false
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(memo, &obj); err != nil {
		return nil, false
	}
	val, ok := obj[key]
	return val, ok
}

func memoBool(memo json.RawMessage, key string) bool {
	val, ok := memoLookup(memo, key)
	if !ok {
		return false
	}
	var b bool
	return json.Unmarshal(val, &b) == nil && b
}

func (e *Engine) phaseToolRun(ctx context.Context, tc *durable.TaskContext) (durable.Transition, error) {
	var tCP toolTaskCheckpoint
	if err := json.Unmarshal(tc.Task.Checkpoint, &tCP); err != nil {
		return durable.Transition{}, durable.WrapError(durable.ErrJSON, "decode tool task checkpoint", err)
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
		return durable.WaitSignal(ToolRun, nil, AttachedSignal), nil
	}
	if strings.HasPrefix(conv, "worker:") {
		if err := e.clearAttachedSignals(ctx, tc.Task.ID); err != nil {
			return durable.Transition{}, err
		}
	}

	if saved, ok := memoLookup(tc.Task.Memo, "output"); ok {
		return durable.Complete(saved), nil
	}

	runner := e.ExtensionsSnapshot()
	if handled, tr, err := runner.DispatchTool(ctx, &tCP.Call, tc, e); handled {
		return tr, err
	}

	extTools := runner.Tools()
	resolved, err := e.resolveTool(ctx, conv, brain, extTools, tCP.Call.Name)
	if err != nil {
		return durable.Transition{}, err
	}
	replaySafe := resolved != nil && resolved.ReplaySafe()

	if memoBool(tc.Task.Memo, "started") && !replaySafe {
		msg := "interrupted: tool execution started before crash; inspect workspace before retrying"
		if status := GitStatusSummary(ctx, brain.Cwd); status != "" {
			msg += "\nworkspace git status:\n" + status
		}
		recBytes, err := json.Marshal(toolOutputRecord{
			CallID:      tCP.Call.ID,
			ToolName:    tCP.Call.Name,
			Text:        msg,
			IsError:     true,
			Overridable: false,
		})
		if err != nil {
			return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal interrupted tool record", err)
		}
		if _, err := tc.Memo(ctx, "output", func(context.Context) (json.RawMessage, error) {
			return recBytes, nil
		}); err != nil {
			return durable.Transition{}, err
		}
		return durable.Complete(recBytes), nil
	}

	if _, err := tc.Memo(ctx, "started", func(context.Context) (json.RawMessage, error) {
		return json.RawMessage("true"), nil
	}); err != nil {
		return durable.Transition{}, err
	}

	e.Emit(conv, tc.Task.ID, AgentEvent{
		Kind:      EventToolStart,
		ID:        tCP.Call.ID,
		Name:      tCP.Call.Name,
		Arguments: tCP.Call.Arguments,
	})

	tctx := &ToolContext{
		Cancel: ai.CancelTokenFromContext(tc.Context()),
		OnUpdate: func(upd ToolUpdate) {
			e.Emit(conv, tCP.ParentTaskID, AgentEvent{
				Kind: EventToolUpdate,
				ID:   tCP.Call.ID,
				Name: tCP.Call.Name,
				Text: upd.Text,
			})
		},
		ConversationID: conv,
		TaskID:         tc.Task.ID,
		Store:          e.store,
		Scheduler:      e.Scheduler(),
	}

	var out ToolOutput
	if resolved != nil {
		out = resolved.Execute(tc.Context(), tCP.Args, tctx)
	} else {
		out = ToolOutputError(fmt.Sprintf("unknown tool: %s", tCP.Call.Name))
	}

	recBytes, err := json.Marshal(toolOutputRecord{
		CallID:      tCP.Call.ID,
		ToolName:    tCP.Call.Name,
		Text:        out.Text,
		IsError:     out.IsError,
		Overridable: true,
	})
	if err != nil {
		return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal tool output record", err)
	}
	if _, err := tc.Memo(ctx, "output", func(context.Context) (json.RawMessage, error) {
		return recBytes, nil
	}); err != nil {
		return durable.Transition{}, err
	}
	return durable.Complete(recBytes), nil
}

func (e *Engine) phaseToolJoin(ctx context.Context, tc *durable.TaskContext, cp *checkpoint) (durable.Transition, error) {
	conv := tc.Task.ConversationID
	tr, err := LoadTranscript(ctx, e.store, conv)
	if err != nil {
		return durable.Transition{}, err
	}
	brain, err := e.resolveBrainRequired(ctx, conv, tr.ProviderAffinity)
	if err != nil {
		return durable.Transition{}, err
	}
	runner := e.ExtensionsSnapshot()
	extTools := runner.Tools()
	obs := func(ev AgentEvent) { e.Emit(conv, tc.Task.ID, ev) }

	type joinedRecord struct {
		call ai.ToolCall
		args json.RawMessage
		rec  toolOutputRecord
	}
	records := make([]joinedRecord, 0, len(cp.BatchCalls))

	for offset, childID := range cp.BatchCalls {
		idx := cp.Index + offset
		if idx >= len(cp.Calls) {
			return durable.Transition{}, durable.NewError(durable.ErrInvalid, "tool_join batch index out of bounds")
		}
		call := cp.Calls[idx]
		args, parseErr := parseCallArgs(call.Arguments)
		if parseErr != nil {
			args = json.RawMessage("null")
		}

		var child durable.Task
		foundChild := false
		for _, c := range tc.Children {
			if c.ID == childID {
				child = c
				foundChild = true
				break
			}
		}
		if !foundChild {
			if err := e.store.Read(ctx, func(r *durable.Read) error {
				var e error
				child, e = r.Task(childID)
				return e
			}); err != nil {
				return durable.Transition{}, err
			}
		}

		var rec toolOutputRecord
		if child.TerminalReason == "completed" {
			var parsed toolOutputRecord
			if err := json.Unmarshal(child.Result, &parsed); err == nil && parsed.CallID != "" {
				rec = parsed
			} else {
				var strVal string
				text := string(child.Result)
				if json.Unmarshal(child.Result, &strVal) == nil {
					text = strVal
				}
				rec = toolOutputRecord{
					CallID:      call.ID,
					ToolName:    call.Name,
					Text:        text,
					IsError:     false,
					Overridable: true,
				}
			}
		} else {
			errText := child.ErrorText
			if errText == "" {
				errText = fmt.Sprintf("tool task failed (%s)", child.TerminalReason)
			}
			rec = toolOutputRecord{
				CallID:      call.ID,
				ToolName:    call.Name,
				Text:        errText,
				IsError:     true,
				Overridable: false,
			}
		}

		out := ToolOutput{Text: rec.Text, IsError: rec.IsError}
		resolved, err := e.resolveTool(ctx, conv, brain, extTools, call.Name)
		if err != nil {
			return durable.Transition{}, err
		}
		isMCP := resolved != nil && resolved.IsMCP()
		hctx := e.makeHookCtx(tc, cp, brain, obs)
		afterCtx := &ToolCallHookCtx{
			Hook:       hctx,
			ToolCallID: call.ID,
			ToolName:   call.Name,
			Args:       args,
			IsMCP:      isMCP,
			Entries:    tr.Entries,
			Output:     &out,
		}
		if _, err := runner.RunAfterTool(ctx, afterCtx); err != nil {
			return durable.Transition{}, err
		}
		e.Emit(conv, tc.Task.ID, AgentEvent{
			Kind:   EventToolEnd,
			ID:     call.ID,
			Name:   call.Name,
			Output: out,
		})
		records = append(records, joinedRecord{call: call, args: args, rec: rec})
	}

	batchLen := len(cp.BatchCalls)
	var next string
	if err := e.store.Write(ctx, func(tx *durable.Tx) error {
		task, err := runningTask(tc, tx)
		if err != nil {
			return err
		}
		for _, item := range records {
			okVal := !item.rec.IsError
			wire := toolResultEntryWire{
				ToolCallID: item.rec.CallID,
				ToolName:   item.rec.ToolName,
				Ok:         &okVal,
			}
			if item.rec.IsError {
				ov := item.rec.Overridable
				wire.ClientOverridable = &ov
				wire.Error = item.rec.Text
			} else {
				encodedText, _ := json.Marshal(item.rec.Text)
				wire.Output = encodedText
			}
			payload, err := json.Marshal(wire)
			if err != nil {
				return durable.WrapError(durable.ErrJSON, "marshal tool result entry", err)
			}
			if _, err := tx.AppendEntry(conv, "pi.tool_result", payload); err != nil {
				return err
			}
			if !item.rec.IsError {
				if _, err := UpdateDoc(tx, FileOpsDoc, ConversationScope, conv, func(ops *compaction.FileOps) error {
					recordToolFileOp(ops, item.call.Name, item.args)
					return nil
				}); err != nil {
					return err
				}
			}
		}

		cp.Index += batchLen
		cp.BatchCalls = nil

		steers, err := TakePendingSteers(tx, conv)
		if err != nil {
			return err
		}
		if len(steers) > 0 {
			for j := cp.Index; j < len(cp.Calls); j++ {
				skipped := cp.Calls[j]
				okFalse := false
				skipBytes, _ := json.Marshal(toolResultEntryWire{
					ToolCallID: skipped.ID,
					ToolName:   skipped.Name,
					Ok:         &okFalse,
					Error:      "skipped due to user steering",
				})
				if _, err := tx.AppendEntry(conv, "pi.tool_result", skipBytes); err != nil {
					return err
				}
			}
			for _, steer := range steers {
				if _, err := tx.AppendEntry(conv, "pi.user", steer.Payload); err != nil {
					return err
				}
				if _, err := tx.Settle(steer.ID, durable.SubmissionDone, json.RawMessage(`{"steered":true}`)); err != nil {
					return err
				}
			}
			cp.Calls = nil
			cp.Index = 0
			cp.Parked = nil
			cp.ParkSignal = nil
			cp.ParkUntilMS = nil
			cp.Approved = nil
			cp.PreDenied = nil
			next = PhasePrepare
		} else if cp.Index < len(cp.Calls) {
			next = PhaseToolDispatch
		} else {
			cp.Calls = nil
			cp.Index = 0
			next = PhasePrepare
		}
		return checkpointTransition(&task, tx, cp, next)
	}); err != nil {
		return durable.Transition{}, err
	}

	return nextPhaseTransition(cp, next)
}

type generationResultPayload struct {
	Output               string         `json:"output"`
	Iterations           uint32         `json:"iterations"`
	Usage                ai.Usage       `json:"usage"`
	RubricVerdict        *RubricVerdict `json:"rubricVerdict,omitempty"`
	MaxIterationsReached *bool          `json:"maxIterationsReached,omitempty"`
}

func (e *Engine) phaseYieldCheck(ctx context.Context, tc *durable.TaskContext, cp *checkpoint) (durable.Transition, error) {
	conv := tc.Task.ConversationID
	if done, ok := memoLookup(tc.Task.Memo, "yielded"); ok {
		return durable.Complete(done), nil
	}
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
	brain, err := e.resolveBrainRequired(ctx, conv, provider)
	if err != nil {
		return durable.Transition{}, err
	}
	runner := e.ExtensionsSnapshot()
	obs := func(ev AgentEvent) { e.Emit(conv, tc.Task.ID, ev) }
	hctx := e.makeHookCtx(tc, cp, brain, obs)

	rctx := &RunEndCtx{
		Hook:  hctx,
		Usage: cp.Usage,
	}
	out, err := runner.RunAfterRun(ctx, rctx)
	if err != nil {
		return durable.Transition{}, err
	}
	switch out.Kind {
	case HookPark:
		return sleepTransition(PhaseYieldCheck, cp, out.Signal, out.UntilMS)
	case HookRetry:
		cp.Iteration++
		if err := e.store.Write(ctx, func(tx *durable.Tx) error {
			task, err := runningTask(tc, tx)
			if err != nil {
				return err
			}
			if _, err := tx.AppendEntry(conv, "pi.user", out.FeedbackEntry); err != nil {
				return err
			}
			return checkpointTransition(&task, tx, cp, PhasePrepare)
		}); err != nil {
			return durable.Transition{}, err
		}
		return nextPhaseTransition(cp, PhasePrepare)
	case HookDeny:
		return durable.Transition{}, durable.NewError(durable.ErrInvalid, out.Reason)
	}

	if rctx.Verdict != nil {
		cp.Iteration++
	}
	resObj := generationResultPayload{
		Output:     cp.LastOutput,
		Iterations: cp.Iteration,
		Usage:      cp.Usage,
	}
	if rctx.Verdict != nil {
		resObj.RubricVerdict = rctx.Verdict
		maxReached := rctx.MaxIterationsReached
		resObj.MaxIterationsReached = &maxReached
	}
	resBytes, err := json.Marshal(resObj)
	if err != nil {
		return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal generation result", err)
	}
	cp.FinalResult = resBytes

	if err := e.store.Write(ctx, func(tx *durable.Tx) error {
		task, err := runningTask(tc, tx)
		if err != nil {
			return err
		}
		return checkpointTransition(&task, tx, cp, PhaseFollowUpCheck)
	}); err != nil {
		return durable.Transition{}, err
	}
	return nextPhaseTransition(cp, PhaseFollowUpCheck)
}

func (e *Engine) phaseFollowUpCheck(ctx context.Context, tc *durable.TaskContext, cp *checkpoint) (durable.Transition, error) {
	conv := tc.Task.ConversationID
	if done, ok := memoLookup(tc.Task.Memo, "yielded"); ok {
		return durable.Complete(done), nil
	}
	result := cp.FinalResult
	if len(result) == 0 {
		result, _ = json.Marshal(generationResultPayload{
			Output:     cp.LastOutput,
			Iterations: cp.Iteration,
			Usage:      cp.Usage,
		})
	}

	var followUpNext bool
	if err := e.store.Write(ctx, func(tx *durable.Tx) error {
		task, err := runningTask(tc, tx)
		if err != nil {
			return err
		}
		followUps, err := TakePendingFollowUps(tx, conv)
		if err != nil {
			return err
		}
		if len(followUps) > 0 {
			for _, fu := range followUps {
				if _, err := tx.AppendEntry(conv, "pi.user", fu.Payload); err != nil {
					return err
				}
				cp.FollowUpSubmissions = append(cp.FollowUpSubmissions, fu.ID)
			}
			cp.FinalResult = nil
			followUpNext = true
			return checkpointTransition(&task, tx, cp, PhasePrepare)
		}
		if _, err := tx.Settle(cp.Submission, durable.SubmissionDone, result); err != nil {
			return err
		}
		for _, fid := range cp.FollowUpSubmissions {
			if _, err := tx.Settle(fid, durable.SubmissionDone, result); err != nil {
				return err
			}
		}
		memoObj := make(map[string]json.RawMessage)
		if len(task.Memo) > 0 {
			_ = json.Unmarshal(task.Memo, &memoObj)
		}
		memoObj["yielded"] = result
		encodedMemo, err := json.Marshal(memoObj)
		if err != nil {
			return durable.WrapError(durable.ErrJSON, "encode yielded memo", err)
		}
		task.Memo = encodedMemo
		_, err = tx.UpdateTask(task)
		return err
	}); err != nil {
		return durable.Transition{}, err
	}

	if followUpNext {
		return nextPhaseTransition(cp, PhasePrepare)
	}

	e.Emit(conv, tc.Task.ID, AgentEvent{
		Kind:    EventAgentEnd,
		Outcome: TurnCompleted,
		Usage:   cp.Usage,
		Text:    cp.LastOutput,
	})
	return durable.Complete(result), nil
}

type codemodeToolMemo struct {
	Value json.RawMessage `json:"value,omitempty"`
	Error *string         `json:"error,omitempty"`
}

// CheckDispatchedMemo returns a cached memoized Transition if a dispatched extension tool already finished.
func (e *Engine) CheckDispatchedMemo(tc *durable.TaskContext) (bool, durable.Transition, error) {
	if tc.Task.PhaseName == codemode.Run {
		if raw, ok := memoLookup(tc.Task.Memo, "toolOutput"); ok {
			var out codemodeToolMemo
			if err := json.Unmarshal(raw, &out); err == nil {
				if out.Error != nil {
					return true, durable.Transition{}, durable.NewError(durable.ErrInvalid, *out.Error)
				}
				val := out.Value
				if len(val) == 0 {
					val = json.RawMessage("null")
				}
				return true, durable.Complete(val), nil
			}
		}
		return false, durable.Transition{}, nil
	}
	if saved, ok := memoLookup(tc.Task.Memo, "output"); ok {
		return true, durable.Complete(saved), nil
	}
	return false, durable.Transition{}, nil
}

// CompleteDispatchedTool memoizes and returns the terminal Transition for an extension-dispatched tool.
func (e *Engine) CompleteDispatchedTool(ctx context.Context, tc *durable.TaskContext, call *ai.ToolCall, text string, isError bool) (durable.Transition, error) {
	if tc.Task.PhaseName == codemode.Run {
		var decoded json.RawMessage
		if json.Valid([]byte(text)) {
			decoded = json.RawMessage(text)
		} else {
			b, _ := json.Marshal(text)
			decoded = b
		}
		var cache codemodeToolMemo
		if isError {
			t := text
			cache.Error = &t
		} else {
			cache.Value = decoded
		}
		cacheBytes, err := json.Marshal(cache)
		if err != nil {
			return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal codemode tool memo", err)
		}
		if _, err := tc.Memo(ctx, "toolOutput", func(context.Context) (json.RawMessage, error) {
			return cacheBytes, nil
		}); err != nil {
			return durable.Transition{}, err
		}
		if isError {
			return durable.Transition{}, durable.NewError(durable.ErrInvalid, text)
		}
		return durable.Complete(decoded), nil
	}
	recBytes, err := json.Marshal(toolOutputRecord{
		CallID:      call.ID,
		ToolName:    call.Name,
		Text:        text,
		IsError:     isError,
		Overridable: false,
	})
	if err != nil {
		return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal dispatched tool output", err)
	}
	if _, err := tc.Memo(ctx, "output", func(context.Context) (json.RawMessage, error) {
		return recBytes, nil
	}); err != nil {
		return durable.Transition{}, err
	}
	return durable.Complete(recBytes), nil
}

type codemodeParkCheckpoint struct {
	ToolName    string          `json:"toolName"`
	Args        json.RawMessage `json:"args"`
	Parked      bool            `json:"parked,omitempty"`
	ParkSignal  string          `json:"parkSignal,omitempty"`
	ParkUntilMS *int64          `json:"parkUntilMs,omitempty"`
}

// RunCodeModeTool executes one JS-originated call(name, args) inside pi.codemode.tool
// through the shared governance, budget, extension dispatch, and Effect Sandwich pipeline.
func (e *Engine) RunCodeModeTool(ctx context.Context, tc *durable.TaskContext, name string, args json.RawMessage) (durable.Transition, error) {
	conv := tc.Task.ConversationID
	park := func(signal string, untilMS *int64) durable.Transition {
		return durable.Sleep(codemode.Run, nil, untilMS, signal)
	}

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
		return park(AttachedSignal, nil), nil
	}
	if strings.HasPrefix(conv, "worker:") {
		if err := e.clearAttachedSignals(ctx, tc.Task.ID); err != nil {
			return durable.Transition{}, err
		}
	}

	if ok, tr, err := e.CheckDispatchedMemo(tc); ok {
		return tr, err
	}

	syntheticCall := ai.ToolCall{
		ID:        tc.Task.ID,
		Name:      name,
		Arguments: string(args),
	}
	runner := e.ExtensionsSnapshot()
	extTools := runner.Tools()
	tool, err := e.resolveTool(ctx, conv, brain, extTools, name)
	if err != nil {
		return durable.Transition{}, err
	}

	var cp checkpoint
	obs := func(ev AgentEvent) { e.Emit(conv, tc.Task.ID, ev) }

	if !memoBool(tc.Task.Memo, "approved") && !memoBool(tc.Task.Memo, "toolStarted") {
		turnCtx := e.makeHookCtx(tc, &cp, brain, obs)
		out, err := runner.RunBeforeTurn(ctx, turnCtx)
		if err != nil {
			return durable.Transition{}, err
		}
		switch out.Kind {
		case HookPark:
			return park(out.Signal, out.UntilMS), nil
		case HookDeny:
			return durable.Transition{}, durable.NewError(durable.ErrInvalid, out.Reason)
		}

		var parkCP codemodeParkCheckpoint
		_ = json.Unmarshal(tc.Task.Checkpoint, &parkCP)
		if parkCP.Parked {
			parkSig := parkCP.ParkSignal
			if parkSig == "" {
				parkSig = PermissionSignal
			}
			if tc.Signal != nil && tc.Signal.SignalName == PermissionSignal {
				var dec permissionDecisionPayload
				if err := json.Unmarshal(tc.Signal.Payload, &dec); err != nil {
					return durable.Transition{}, durable.WrapError(durable.ErrJSON, "decode permission decision", err)
				}
				if dec.ToolCallID != tc.Task.ID {
					return park(parkSig, parkCP.ParkUntilMS), nil
				}
				if !dec.Approved {
					reason := dec.Reason
					if reason == "" {
						reason = "permission denied"
					}
					return durable.Transition{}, durable.NewError(durable.ErrInvalid, reason)
				}
				if _, err := tc.Memo(ctx, "approved", func(context.Context) (json.RawMessage, error) {
					return json.RawMessage("true"), nil
				}); err != nil {
					return durable.Transition{}, err
				}
			} else if tc.Signal != nil && tc.Signal.SignalName == parkSig {
				if _, err := tc.Memo(ctx, "approved", func(context.Context) (json.RawMessage, error) {
					return json.RawMessage("true"), nil
				}); err != nil {
					return durable.Transition{}, err
				}
			} else {
				return park(parkSig, parkCP.ParkUntilMS), nil
			}
		} else {
			tr, err := LoadTranscript(ctx, e.store, conv)
			if err != nil {
				return durable.Transition{}, err
			}
			hctx := e.makeHookCtx(tc, &cp, brain, obs)
			callCtx := &ToolCallHookCtx{
				Hook:       hctx,
				ToolCallID: tc.Task.ID,
				ToolName:   name,
				Args:       args,
				IsMCP:      tool != nil && tool.IsMCP(),
				Entries:    tr.Entries,
			}
			out, err := runner.RunBeforeTool(ctx, callCtx)
			if err != nil {
				return durable.Transition{}, err
			}
			switch out.Kind {
			case HookContinue:
				if _, err := tc.Memo(ctx, "approved", func(context.Context) (json.RawMessage, error) {
					return json.RawMessage("true"), nil
				}); err != nil {
					return durable.Transition{}, err
				}
			case HookDeny:
				return durable.Transition{}, durable.NewError(durable.ErrInvalid, out.Reason)
			case HookPark:
				parkCP.ToolName = name
				parkCP.Args = args
				parkCP.Parked = true
				parkCP.ParkSignal = out.Signal
				parkCP.ParkUntilMS = out.UntilMS
				parkBytes, err := json.Marshal(parkCP)
				if err != nil {
					return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal parked codemode tool", err)
				}
				if err := e.store.Write(ctx, func(tx *durable.Tx) error {
					t, err := runningTask(tc, tx)
					if err != nil {
						return err
					}
					t.Checkpoint = parkBytes
					_, err = tx.UpdateTask(t)
					return err
				}); err != nil {
					return durable.Transition{}, err
				}
				return park(out.Signal, out.UntilMS), nil
			}
		}
	}

	if handled, tr, err := runner.DispatchTool(ctx, &syntheticCall, tc, e); handled {
		return tr, err
	}

	if tool == nil {
		return durable.Transition{}, durable.NewError(durable.ErrInvalid, fmt.Sprintf("unknown tool: %s", name))
	}

	if memoBool(tc.Task.Memo, "toolStarted") && !tool.ReplaySafe() {
		msg := "tool execution interrupted; inspect workspace before retrying"
		if status := GitStatusSummary(ctx, brain.Cwd); status != "" {
			msg += "\nworkspace git status:\n" + status
		}
		return durable.Transition{}, durable.NewError(durable.ErrInvalid, msg)
	}

	if _, err := tc.Memo(ctx, "toolStarted", func(context.Context) (json.RawMessage, error) {
		return json.RawMessage("true"), nil
	}); err != nil {
		return durable.Transition{}, err
	}

	tctx := &ToolContext{
		Cancel: ai.CancelTokenFromContext(tc.Context()),
		OnUpdate: func(upd ToolUpdate) {
			e.Emit(conv, tc.Task.ID, AgentEvent{
				Kind: EventToolUpdate,
				ID:   tc.Task.ID,
				Name: name,
				Text: upd.Text,
			})
		},
		ConversationID: conv,
		TaskID:         tc.Task.ID,
		Store:          e.store,
		Scheduler:      e.Scheduler(),
	}
	out := tool.Execute(tc.Context(), args, tctx)
	return e.CompleteDispatchedTool(ctx, tc, &syntheticCall, out.Text, out.IsError)
}

// CompactManual manually triggers durable context compaction for conv outside a running turn.
func (e *Engine) CompactManual(ctx context.Context, conv, fallbackModel string) (*string, error) {
	var provider string
	var busy bool
	if err := e.store.Read(ctx, func(r *durable.Read) error {
		c, err := r.Conversation(conv)
		if err != nil {
			return err
		}
		provider = c.ProviderAffinity
		tasks, err := r.TasksByConversation(conv)
		if err != nil {
			return err
		}
		for _, t := range tasks {
			if t.Kind == GenerationKind && t.Status != durable.TaskTerminal {
				busy = true
				break
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if busy {
		return nil, durable.NewError(durable.ErrInvalid, "turn in progress; wait for completion before compacting")
	}

	e.mu.RLock()
	comp := e.compactor
	e.mu.RUnlock()
	if comp == nil {
		hint := strings.TrimSpace(provider)
		if hint == "" {
			hint = fallbackModel
		}
		brain, err := e.provider.ResolveBrain(ctx, conv, hint)
		if err != nil {
			return nil, err
		}
		if brain != nil {
			comp = e.effectiveCompactor(brain)
		} else {
			comp = compaction.Deterministic(e.store)
		}
	}

	entry, err := comp.Compact(ctx, conv, compaction.LevelManual, nil)
	if err != nil || entry == nil {
		return nil, err
	}
	var p compactionEventPayload
	_ = json.Unmarshal(entry.Payload, &p)
	e.Emit(conv, "manual-compact", AgentEvent{
		Kind:    EventCompacted,
		Level:   compaction.LevelManual.Name(),
		Summary: p.Summary,
	})
	return &p.Summary, nil
}

// RunCodeModeScript runs a standalone deterministic CodeMode JavaScript task within conv and awaits its output.
func (e *Engine) RunCodeModeScript(ctx context.Context, conv, script string, seed *uint64, timeoutMS, maxSteps *int64) (string, codemode.CodeModeResult, error) {
	if strings.TrimSpace(script) == "" {
		return "", codemode.CodeModeResult{}, durable.NewError(durable.ErrInvalid, "script must not be empty")
	}
	scheduler := e.Scheduler()
	if scheduler == nil {
		return "", codemode.CodeModeResult{}, durable.NewError(durable.ErrClosed, "")
	}
	tMS := int64(10_000)
	if timeoutMS != nil {
		tMS = *timeoutMS
	}
	if tMS < 100 {
		tMS = 100
	}
	if tMS > 60_000 {
		tMS = 60_000
	}
	steps := int64(10_000)
	if maxSteps != nil {
		steps = *maxSteps
	}
	if steps < 1 {
		steps = 1
	}
	if steps > 100_000 {
		steps = 100_000
	}

	task := durable.NewTask(codemode.Kind, codemode.Exec)
	task.ConversationID = conv
	var effectiveSeed uint64
	if seed != nil {
		effectiveSeed = *seed
	} else {
		h := fnv.New64a()
		_, _ = h.Write([]byte(task.ID))
		effectiveSeed = h.Sum64()
		if effectiveSeed == 0 {
			effectiveSeed = 1
		}
	}
	spec := codemode.CodeModeSpec{
		Script:         script,
		Seed:           effectiveSeed,
		StartTimeMs:    e.store.NowMS(),
		MaxSteps:       steps,
		MaxVars:        256,
		MaxOutputBytes: 65_536,
		MaxMemoryBytes: 16 * 1024 * 1024,
		MaxStringBytes: 32_768,
		TimeoutMs:      tMS,
	}
	specBytes, err := json.Marshal(spec)
	if err != nil {
		return "", codemode.CodeModeResult{}, durable.WrapError(durable.ErrJSON, "marshal codemode spec", err)
	}
	task.Checkpoint = specBytes

	var spawned durable.Task
	if err := e.store.Write(ctx, func(tx *durable.Tx) error {
		if _, err := tx.Conversation(conv); err != nil {
			if durable.IsKind(err, durable.ErrMissing) {
				if _, err := tx.CreateConversation(conv, ""); err != nil {
					return err
				}
			} else {
				return err
			}
		}
		var err error
		spawned, _, err = tx.CreateTask(task)
		return err
	}); err != nil {
		return "", codemode.CodeModeResult{}, err
	}
	scheduler.Wake()

	done, err := scheduler.Wait(ctx, spawned.ID, time.Duration(tMS+5000)*time.Millisecond)
	if err != nil {
		return "", codemode.CodeModeResult{}, err
	}
	if done.TerminalReason == "completed" {
		var res codemode.CodeModeResult
		if err := json.Unmarshal(done.Result, &res); err != nil {
			return "", codemode.CodeModeResult{}, durable.WrapError(durable.ErrJSON, "decode codemode result", err)
		}
		return done.ID, res, nil
	}
	msg := done.ErrorText
	if msg == "" {
		msg = fmt.Sprintf("codemode task failed (%s)", done.TerminalReason)
	}
	return "", codemode.CodeModeResult{}, durable.NewError(durable.ErrInvalid, msg)
}

func findGenerationTaskForSubmission(r *durable.Read, conv string, sub *durable.Submission) (durable.Task, error) {
	directID := "gen-" + sub.ID
	if t, err := r.Task(directID); err == nil {
		return t, nil
	}
	tasks, err := r.TasksByConversation(conv)
	if err != nil {
		return durable.Task{}, err
	}
	var best *durable.Task
	for i := range tasks {
		if tasks[i].Kind != GenerationKind {
			continue
		}
		if best == nil || tasks[i].CreatedAtMS > best.CreatedAtMS {
			t := tasks[i]
			best = &t
		}
	}
	if best == nil {
		return durable.Task{}, durable.NewError(durable.ErrMissing, directID)
	}
	return *best, nil
}

func parseCallArgs(raw string) (json.RawMessage, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return json.RawMessage("{}"), nil
	}
	if !json.Valid([]byte(trimmed)) {
		return nil, errors.New("malformed JSON arguments")
	}
	return json.RawMessage(trimmed), nil
}

type pathArgWire struct {
	Path string `json:"path"`
}

func recordToolFileOp(ops *compaction.FileOps, toolName string, args json.RawMessage) {
	var p pathArgWire
	if err := json.Unmarshal(args, &p); err != nil {
		return
	}
	path := strings.TrimSpace(p.Path)
	if path == "" {
		return
	}
	switch toolName {
	case "read", "grep", "find":
		ops.AddRead(path)
	case "write", "edit":
		ops.AddModified(path)
	}
}

// GitStatusSummary returns up to 20 lines of `git status --short` for cwd (empty if not a git repo or clean).
func GitStatusSummary(ctx context.Context, cwd string) string {
	if strings.TrimSpace(cwd) == "" {
		return ""
	}
	repo := kitcore.NewGitRepo(cwd)
	if _, err := repo.TopLevel(ctx); err != nil {
		return ""
	}
	raw, err := repo.StatusShort(ctx)
	if err != nil {
		return ""
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) <= 20 {
		return strings.Join(lines, "\n")
	}
	return fmt.Sprintf("%s\n... (%d more entries)", strings.Join(lines[:20], "\n"), len(lines)-20)
}

func runningTask(tc *durable.TaskContext, tx *durable.Tx) (durable.Task, error) {
	task, err := tx.Task(tc.Task.ID)
	if err != nil {
		return durable.Task{}, err
	}
	if task.Status != durable.TaskRunning || tc.IsCancelled() {
		return durable.Task{}, durable.NewError(durable.ErrInvalid, "phase no longer owns generation")
	}
	return task, nil
}

func checkpointTransition(task *durable.Task, tx *durable.Tx, cp *checkpoint, next string) error {
	saved := *cp
	nextCopy := next
	saved.NextPhase = &nextCopy
	encoded, err := json.Marshal(saved)
	if err != nil {
		return durable.WrapError(durable.ErrJSON, "marshal checkpoint transition", err)
	}
	task.Checkpoint = encoded
	task.RestartCount = 0
	_, err = tx.UpdateTask(*task)
	return err
}

func nextPhaseTransition(cp *checkpoint, phase string) (durable.Transition, error) {
	encoded, err := json.Marshal(cp)
	if err != nil {
		return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal next phase checkpoint", err)
	}
	return durable.NextPhase(phase, encoded), nil
}

func sleepTransition(phase string, cp *checkpoint, signal string, untilMS *int64) (durable.Transition, error) {
	encoded, err := json.Marshal(cp)
	if err != nil {
		return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal sleep checkpoint", err)
	}
	return durable.Sleep(phase, encoded, untilMS, signal), nil
}
