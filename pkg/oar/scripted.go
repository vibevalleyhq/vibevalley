package oar

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

// StepKind discriminates a scripted turn Step.
type StepKind uint8

const (
	StepEmit StepKind = iota + 1
	StepEmitFrom
	StepSleep
	StepPermission
)

// Step is one deterministic action inside a scripted turn.
type Step struct {
	Kind      StepKind
	AgentPath []string
	Event     EventKind
	Sleep     time.Duration
	RequestID string
	Tool      string
	Input     json.RawMessage
	Summary   string
	Denied    []Step
}

func StepText(text string) Step {
	return Step{Kind: StepEmit, Event: EventKind{Type: EventTextDelta, Text: text}}
}

func StepThinking(text string) Step {
	return Step{Kind: StepEmit, Event: EventKind{Type: EventThinkingDelta, Text: text}}
}

func StepSleepMs(ms uint64) Step {
	return Step{Kind: StepSleep, Sleep: time.Duration(ms) * time.Millisecond}
}

func StepFinish(reason StopReason) Step {
	return Step{Kind: StepEmit, Event: EventKind{Type: EventTurnFinished, Reason: reason}}
}

func StepEmitEvent(kind EventKind) Step {
	return Step{Kind: StepEmit, Event: kind}
}

func StepEmitFromPath(path []string, kind EventKind) Step {
	return Step{Kind: StepEmitFrom, AgentPath: path, Event: kind}
}

// TurnAsk describes the turn passed to a ComputedTurn callback.
type TurnAsk struct {
	Prompt             string
	Turn               int
	Cwd                string
	AppendSystemPrompt *string
	McpServers         []McpServer
}

// ComputedTurn dynamically produces steps for a scripted turn.
type ComputedTurn func(ask *TurnAsk) ([]Step, error)

// Script defines a sequence of turns (or a ComputedTurn generator) for ScriptedRuntime.
type Script struct {
	Turns    [][]Step
	Computed ComputedTurn
}

func NewScript() Script {
	return Script{}
}

func (s Script) Turn(steps []Step) Script {
	cp := make([][]Step, len(s.Turns)+1)
	copy(cp, s.Turns)
	cp[len(s.Turns)] = steps
	s.Turns = cp
	return s
}

func ComputedScript(fn ComputedTurn) Script {
	return Script{Computed: fn}
}

func EchoScript() Script {
	return NewScript().Turn([]Step{StepText("{prompt}")})
}

// DemoScript tours thinking, text, tool call, permission request, file change, subagent, usage, and a follow-up question.
func DemoScript() Script {
	writeInput := json.RawMessage(`{"file_path":"notes.txt","content":"hello"}`)
	taskInput := json.RawMessage(`{"description":"review the note"}`)
	inTok := uint64(1200)
	outTok := uint64(85)
	cost := 0.0042
	return NewScript().
		Turn([]Step{
			StepThinking("The user wants: {prompt}. "),
			StepSleepMs(150),
			StepThinking("I will write a file."),
			StepText("I'll create "),
			StepSleepMs(100),
			StepText("`notes.txt`.\n"),
			StepEmitEvent(EventKind{Type: EventToolCallStarted, ID: "tool-1", Name: "Write", Input: writeInput}),
			{
				Kind:      StepPermission,
				RequestID: "perm-1",
				Tool:      "Write",
				Input:     writeInput,
				Summary:   "Write notes.txt",
				Denied: []Step{
					StepEmitEvent(EventKind{Type: EventToolCallFinished, ID: "tool-1", OK: false, Output: "permission denied"}),
					StepText("I did not write the file."),
				},
			},
			StepSleepMs(150),
			StepEmitEvent(EventKind{Type: EventToolCallFinished, ID: "tool-1", OK: true, Output: "File created"}),
			StepEmitEvent(EventKind{Type: EventFileChanged, Path: "notes.txt", Change: FileCreated}),
			StepEmitEvent(EventKind{Type: EventToolCallStarted, ID: "task-1", Name: "Task", Input: taskInput}),
			StepEmitFromPath([]string{"task-1"}, EventKind{Type: EventTextDelta, Text: "The note looks fine."}),
			StepEmitEvent(EventKind{Type: EventToolCallFinished, ID: "task-1", OK: true, Output: "The note looks fine."}),
			StepText("Done."),
			StepEmitEvent(EventKind{
				Type:   EventTurnFinished,
				Reason: StopCompleted,
				Usage:  Usage{InputTokens: &inTok, OutputTokens: &outTok, CostUSD: &cost},
			}),
		}).
		Turn([]Step{
			StepText("Before I continue: "),
			StepEmitEvent(EventKind{Type: EventQuestion, Text: "Which file should I change next?"}),
		})
}

// ScriptedRuntime is an offline deterministic runtime with no binary or login.
type ScriptedRuntime struct {
	id           string
	displayName  string
	script       Script
	capabilities Capabilities
	models       []ModelInfo
	opened       atomic.Uint64
}

func NewScriptedRuntime(id string, script Script) *ScriptedRuntime {
	return &ScriptedRuntime{
		id:          id,
		displayName: "Scripted (testing)",
		script:      script,
		capabilities: Capabilities{
			Resume:             false,
			Steer:              true,
			Queue:              true,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          true,
			Usage:              true,
			ConfigOptions:      false,
		},
		models: []ModelInfo{
			NewModelInfo("scripted-small", "Scripted Small"),
			NewModelInfo("scripted-large", "Scripted Large"),
		},
	}
}

func DemoScriptedRuntime() *ScriptedRuntime {
	return NewScriptedRuntime("scripted", DemoScript())
}

func (r *ScriptedRuntime) WithCapabilities(caps Capabilities) *ScriptedRuntime {
	r.capabilities = caps
	return r
}

func (r *ScriptedRuntime) ID() string                        { return r.id }
func (r *ScriptedRuntime) DisplayName() string               { return r.displayName }
func (r *ScriptedRuntime) Capabilities() Capabilities        { return r.capabilities }
func (r *ScriptedRuntime) RefusedOptions() []RefusableOption { return RuntimeRefusedOptions(r.id) }
func (r *ScriptedRuntime) ProbesStartAgent() bool            { return false }

func (r *ScriptedRuntime) Installation(_ context.Context) Installation {
	ver := "0.1.0"
	return Installation{Kind: InstallAvailable, Version: &ver, Path: "(built in)"}
}

func (r *ScriptedRuntime) ListModels(_ context.Context) ([]ModelInfo, error) {
	out := make([]ModelInfo, len(r.models))
	copy(out, r.models)
	return out, nil
}

func (r *ScriptedRuntime) AccountUsage(_ context.Context) (AccountUsage, error) {
	return AccountUsage{Kind: AccountUsageUnsupported, Reason: "capability_unavailable"}, nil
}

func (r *ScriptedRuntime) Open(_ context.Context, opts SessionOptions) (Session, error) {
	if err := core.RefuseByCapabilities(r.id, r.capabilities, &opts); err != nil {
		return nil, err
	}
	if opts.Model != nil {
		found := false
		for _, m := range r.models {
			if m.ID == *opts.Model {
				found = true
				break
			}
		}
		if !found {
			return nil, UnsupportedError("model", fmt.Sprintf("%s has no model `%s`", r.id, *opts.Model))
		}
	}
	if err := CheckCwd(opts.Cwd); err != nil {
		return nil, err
	}
	var sessionID string
	if opts.Resume != nil {
		sessionID = *opts.Resume
	} else {
		sessionID = fmt.Sprintf("scripted-%d", r.opened.Add(1))
	}
	sc, err := core.OpenSessionCore(r.id, sessionID, &opts, opts.Model)
	if err != nil {
		return nil, err
	}
	sc.EmitRoot(EventKind{Type: EventSessionStarted, SessionID: sessionID, Model: opts.Model})
	sessCtx, sessCancel := context.WithCancel(context.Background())
	drv := &scriptedDriver{
		core:               sc,
		script:             r.script,
		cwd:                opts.Cwd,
		appendSystemPrompt: opts.AppendSystemPrompt,
		mcpServers:         append([]McpServer(nil), opts.McpServers...),
		sessionCtx:         sessCtx,
		sessionCancel:      sessCancel,
		answers:            make(chan PermissionDecision, 64),
	}
	return NewCoreSession(sc, drv, r.capabilities), nil
}

type scriptedFlow uint8

const (
	flowContinue scriptedFlow = iota
	flowEndTurn
	flowFinished
	flowAborted
)

type scriptedDriver struct {
	BaseDriver
	core               *SessionCore
	script             Script
	cwd                string
	appendSystemPrompt *string
	mcpServers         []McpServer
	turnIndex          atomic.Int64
	sessionCtx         context.Context
	sessionCancel      context.CancelFunc
	turnMu             sync.Mutex
	currentCancel      context.CancelFunc
	answers            chan PermissionDecision
	answerRunMu        sync.Mutex
}

func runScriptedSteps(ctx context.Context, sc *SessionCore, answers <-chan PermissionDecision, steps []Step, prompt string) scriptedFlow {
	if ctx.Err() != nil {
		return flowAborted
	}
	for _, step := range steps {
		if ctx.Err() != nil {
			return flowAborted
		}
		switch step.Kind {
		case StepEmit, StepEmitFrom:
			var path []string
			if step.Kind == StepEmitFrom {
				path = append([]string(nil), step.AgentPath...)
			}
			ev := step.Event
			if ev.Type == EventTextDelta || ev.Type == EventThinkingDelta {
				ev.Text = strings.ReplaceAll(ev.Text, "{prompt}", prompt)
			}
			finished := len(path) == 0 && ev.Type == EventTurnFinished
			sc.Emit(path, ev)
			if finished {
				return flowFinished
			}
		case StepSleep:
			timer := time.NewTimer(step.Sleep)
			select {
			case <-ctx.Done():
				timer.Stop()
				return flowAborted
			case <-timer.C:
			}
		case StepPermission:
			sc.EmitRoot(EventKind{
				Type:      EventPermissionRequested,
				RequestID: step.RequestID,
				Tool:      step.Tool,
				Input:     step.Input,
				Summary:   step.Summary,
			})
			var decision PermissionDecision
			select {
			case <-ctx.Done():
				return flowAborted
			case d, ok := <-answers:
				if !ok {
					return flowAborted
				}
				decision = d
			}
			if decision.Kind == DecisionDeny {
				flow := runScriptedSteps(ctx, sc, answers, step.Denied, prompt)
				if flow == flowContinue {
					return flowEndTurn
				}
				return flow
			}
		}
	}
	return flowContinue
}

func (d *scriptedDriver) StartTurn(_ context.Context, content []ContentBlock) error {
	idx := int(d.turnIndex.Add(1) - 1)
	var steps []Step
	if len(d.script.Turns) > 0 {
		if idx < len(d.script.Turns) {
			steps = d.script.Turns[idx]
		} else {
			steps = d.script.Turns[len(d.script.Turns)-1]
		}
	}
	// Drain any stale answers.
	for {
		select {
		case <-d.answers:
		default:
			goto drained
		}
	}
drained:
	turnCtx, turnCancel := context.WithCancel(d.sessionCtx)
	d.turnMu.Lock()
	d.currentCancel = turnCancel
	d.turnMu.Unlock()

	prompt := RenderText(content)
	d.core.Spawn(func() {
		defer turnCancel()
		if d.script.Computed != nil {
			ask := &TurnAsk{
				Prompt:             prompt,
				Turn:               idx,
				Cwd:                d.cwd,
				AppendSystemPrompt: d.appendSystemPrompt,
				McpServers:         d.mcpServers,
			}
			computedSteps, err := d.script.Computed(ask)
			if err != nil {
				d.core.EmitRoot(EventKind{Type: EventError, Message: err.Error()})
				d.core.EmitRoot(EventKind{Type: EventTurnFinished, Reason: StopError})
				return
			}
			steps = computedSteps
		}
		d.answerRunMu.Lock()
		flow := runScriptedSteps(turnCtx, d.core, d.answers, steps, prompt)
		d.answerRunMu.Unlock()
		switch flow {
		case flowFinished:
			return
		case flowAborted:
			d.core.EmitRoot(EventKind{Type: EventTurnFinished, Reason: StopAborted})
		default:
			d.core.EmitRoot(EventKind{Type: EventTurnFinished, Reason: StopCompleted})
		}
	})
	return nil
}

func (d *scriptedDriver) Steer(_ context.Context, _ []ContentBlock) error { return nil }

func (d *scriptedDriver) Abort(_ context.Context) error {
	d.turnMu.Lock()
	cancel := d.currentCancel
	d.turnMu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

func (d *scriptedDriver) RespondPermission(ctx context.Context, _ string, decision PermissionDecision) error {
	select {
	case d.answers <- decision:
		return nil
	case <-ctx.Done():
		return IoError(ctx.Err().Error())
	}
}

func (d *scriptedDriver) Dispose(_ context.Context) { d.SignalDispose() }

func (d *scriptedDriver) SignalDispose() {
	d.sessionCancel()
	d.turnMu.Lock()
	cancel := d.currentCancel
	d.turnMu.Unlock()
	if cancel != nil {
		cancel()
	}
}
