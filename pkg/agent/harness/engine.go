package harness

import (
	"context"
	"encoding/json"
	"sync"

	"vibevalley.dev/vibevalley/pkg/agent/compaction"
	"vibevalley.dev/vibevalley/pkg/agent/core"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
	"vibevalley.dev/vibevalley/pkg/agent/resources"
)

// Harness is the Layer 4 agent runtime coordinator combining a durable Store,
// Scheduler, six-phase Engine, ExtensionRegistry, and Worker pool.
type Harness struct {
	store     *durable.Store
	scheduler *durable.Scheduler
	engine    *core.Engine
	regMu     sync.RWMutex
	registry  *ExtensionRegistry
	workers   *Workers
}

// OpenJSONL opens a JSONL-backed Harness at dir using provider for non-worker conversations.
func OpenJSONL(dir string, provider core.BrainProvider) (*Harness, error) {
	store, err := durable.OpenJSONLStore(dir, durable.DefaultJsonlOptions())
	if err != nil {
		return nil, err
	}
	return FromStore(store, provider), nil
}

// WorkersOnlyHarness creates a standalone worker Harness backed by store with no external orchestrator.
func WorkersOnlyHarness(store *durable.Store) *Harness {
	return FromStore(store, WorkersOnly{})
}

// FromStore constructs a Harness over an existing durable Store and BrainProvider.
func FromStore(store *durable.Store, provider core.BrainProvider) *Harness {
	workers := NewWorkers()
	composite := &harnessBrainProvider{
		store:    store,
		workers:  workers,
		external: provider,
	}
	scheduler := durable.NewScheduler(store, 0)
	engine := core.NewEngine(store, composite)
	engine.Register(scheduler)
	return &Harness{
		store:     store,
		scheduler: scheduler,
		engine:    engine,
		registry:  NewExtensionRegistry(),
		workers:   workers,
	}
}

// WithCompactor configures a custom Compactor on the harness engine and returns h.
func (h *Harness) WithCompactor(c *compaction.Compactor) *Harness {
	h.engine.SetCompactor(c)
	return h
}

// WithTelemetry attaches a durable TelemetrySink to the harness store and returns h.
func (h *Harness) WithTelemetry(sink durable.TelemetrySink) *Harness {
	h.store.SetTelemetry(sink)
	return h
}

// SetTelemetry attaches a durable TelemetrySink to the harness store.
func (h *Harness) SetTelemetry(sink durable.TelemetrySink) {
	h.store.SetTelemetry(sink)
}

// TaskGraph builds a task graph snapshot rooted at rootConversationID (or global if empty).
func (h *Harness) TaskGraph(ctx context.Context, rootConversationID string) (durable.TaskGraph, error) {
	return h.store.TaskGraph(ctx, rootConversationID)
}

// Recover reconciles interrupted active tasks and activates the scheduler.
func (h *Harness) Recover(ctx context.Context) error {
	return h.scheduler.Recover(ctx)
}

// RegisterExtension registers ext's phases, replaces any prior extension with the same name,
// and publishes the updated ExtensionRunner snapshot onto the engine.
func (h *Harness) RegisterExtension(ext core.Extension) {
	if ext == nil {
		return
	}
	h.regMu.Lock()
	ext.RegisterPhases(h.scheduler, h.engine)
	h.registry.Register(ext)
	runner := h.registry.Runner()
	h.regMu.Unlock()
	h.engine.SetExtensions(runner)
}

// UnregisterExtension removes the named extension and publishes the updated runner snapshot.
func (h *Harness) UnregisterExtension(name string) bool {
	h.regMu.Lock()
	removed := h.registry.Unregister(name)
	runner := h.registry.Runner()
	h.regMu.Unlock()
	if removed {
		h.engine.SetExtensions(runner)
	}
	return removed
}

// Commands returns all slash commands exposed by currently registered extensions.
func (h *Harness) Commands() []core.SlashCommand {
	h.regMu.RLock()
	cmds := h.registry.Commands()
	h.regMu.RUnlock()
	return cmds
}

// RunCommand executes a registered extension slash command by name and persists any
// returned custom state entries into the durable store.
func (h *Harness) RunCommand(ctx context.Context, convID, name, args string, ui core.PluginUI) (core.CommandResult, bool, error) {
	h.regMu.RLock()
	runner := h.registry.Runner()
	h.regMu.RUnlock()
	cmd, ok := runner.FindCommand(name)
	if !ok || cmd.Run == nil {
		return core.CommandResult{}, false, nil
	}
	res, err := cmd.Run(ctx, args, &core.CommandContext{
		ConversationID: convID,
		Store:          h.store,
		UI:             ui,
	})
	if err != nil {
		return core.CommandResult{}, true, err
	}
	if convID != "" && len(res.Entries) > 0 && h.store != nil {
		_ = h.store.Write(ctx, func(tx *durable.Tx) error {
			for _, ent := range res.Entries {
				if ent.Kind == "" {
					continue
				}
				payload := ent.Payload
				if len(payload) == 0 {
					payload = json.RawMessage("{}")
				}
				if _, wErr := tx.AppendEntry(convID, "vivian.plugin:"+ent.Kind, payload); wErr != nil {
					return wErr
				}
			}
			return nil
		})
	}
	return res, true, nil
}

// ExtensionNames returns the ordered names of currently registered extensions.
func (h *Harness) ExtensionNames() []string {
	h.regMu.RLock()
	exts := h.registry.Extensions()
	h.regMu.RUnlock()
	names := make([]string, 0, len(exts))
	for _, e := range exts {
		names = append(names, e.Name())
	}
	return names
}

// AttachWorker binds brain and event observer on to worker conversation conv,
// and wakes any active tasks sleeping on AttachedSignal.
func (h *Harness) AttachWorker(ctx context.Context, conv string, brain *core.Brain, on Observer) error {
	if err := h.workers.Attach(conv, brain, on); err != nil {
		return err
	}
	var targets []string
	if err := h.store.Read(ctx, func(r *durable.Read) error {
		tasks, err := r.TasksByConversation(conv)
		if err != nil {
			return err
		}
		for _, t := range tasks {
			if t.Status != durable.TaskTerminal &&
				(t.Status == durable.TaskRunning ||
					(t.Status == durable.TaskSleeping && t.WaitSignalName == AttachedSignal)) {
				targets = append(targets, t.ID)
			}
		}
		return nil
	}); err != nil {
		return err
	}
	for _, taskID := range targets {
		_, _, _ = h.scheduler.SendSignal(ctx, taskID, AttachedSignal, "", json.RawMessage("true"))
	}
	return nil
}

type abortErrorPayload struct {
	Error string `json:"error"`
}

// AbortConversation aborts all non-terminal generation tasks for conv, notifies extensions
// about the aborted task subtree, and settles queued/placed submissions as unanswered.
func (h *Harness) AbortConversation(ctx context.Context, conv string) ([]string, error) {
	var taskIDs []string
	var treeIDs []string
	if err := h.store.Read(ctx, func(r *durable.Read) error {
		tasks, err := r.TasksByConversation(conv)
		if err != nil {
			return err
		}
		for _, t := range tasks {
			if t.Kind == core.GenerationKind && t.Status != durable.TaskTerminal {
				taskIDs = append(taskIDs, t.ID)
			}
		}
		seen := make(map[string]struct{}, len(taskIDs))
		stack := make([]string, len(taskIDs))
		copy(stack, taskIDs)
		for len(stack) > 0 {
			next := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if _, ok := seen[next]; ok {
				continue
			}
			seen[next] = struct{}{}
			treeIDs = append(treeIDs, next)
			children, err := r.Children(next)
			if err != nil {
				return err
			}
			for _, child := range children {
				stack = append(stack, child.ID)
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}

	for _, id := range taskIDs {
		if err := h.scheduler.Abort(ctx, id); err != nil {
			return nil, err
		}
	}
	h.engine.ExtensionsSnapshot().NotifyTaskAborted(treeIDs)

	rawErr, _ := json.Marshal(abortErrorPayload{Error: "aborted"})
	if err := h.store.Write(ctx, func(tx *durable.Tx) error {
		subs, err := tx.Submissions(conv)
		if err != nil {
			return err
		}
		for _, sub := range subs {
			if sub.Status == durable.SubmissionQueued || sub.Status == durable.SubmissionPlaced {
				if _, err := tx.Settle(sub.ID, durable.SubmissionUnanswered, rawErr); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return taskIDs, nil
}

// Submit submits a prompt request into the harness, assembling extension prompt
// sections and persisting stand-in state atomically.
func (h *Harness) Submit(ctx context.Context, req core.Request) (durable.Submission, durable.Task, bool, error) {
	return h.SubmitWith(ctx, req, nil)
}

// SubmitWith submits a prompt request and runs placed inside the same transaction
// after saving stand-in extension metadata.
func (h *Harness) SubmitWith(
	ctx context.Context,
	req core.Request,
	placed func(tx *durable.Tx, task *durable.Task) error,
) (durable.Submission, durable.Task, bool, error) {
	h.regMu.RLock()
	sections := h.registry.Sections()
	toolSpecs := h.registry.ToolSpecs()
	h.regMu.RUnlock()

	assembled := req.System
	if len(sections) > 0 {
		assembled = resources.AssembleSystemPrompt(req.System, sections)
	}
	effective := req
	effective.System = assembled
	conv := req.Conversation

	return h.engine.SubmitWith(ctx, effective, func(tx *durable.Tx, task *durable.Task) error {
		if len(sections) > 0 || len(toolSpecs) > 0 {
			if err := SaveStandIn(tx, conv, sections, toolSpecs); err != nil {
				return err
			}
		}
		if placed != nil {
			return placed(tx, task)
		}
		return nil
	})
}

// ReconcileSections returns prompt sections persisted for conv that are missing
// from the currently registered extensions.
func (h *Harness) ReconcileSections(ctx context.Context, conv string) ([]core.PromptSection, error) {
	h.regMu.RLock()
	activeSections := h.registry.Sections()
	h.regMu.RUnlock()

	var recovery StandInRecovery
	if err := h.store.Read(ctx, func(r *durable.Read) error {
		var err error
		recovery, err = ReconcileStandIn(r, conv, activeSections, nil)
		return err
	}); err != nil {
		return nil, err
	}
	return recovery.MissingSections, nil
}

// Engine returns the underlying durable Engine.
func (h *Harness) Engine() *core.Engine { return h.engine }

// Scheduler returns the underlying durable Scheduler.
func (h *Harness) Scheduler() *durable.Scheduler { return h.scheduler }

// Store returns the underlying durable Store.
func (h *Harness) Store() *durable.Store { return h.store }

// Workers returns the worker pool.
func (h *Harness) Workers() *Workers { return h.workers }

// Entries returns all visible conversation entries for conv.
func (h *Harness) Entries(ctx context.Context, conv string) ([]durable.Entry, error) {
	var out []durable.Entry
	err := h.store.Read(ctx, func(r *durable.Read) error {
		var err error
		out, err = r.VisibleEntries(conv)
		return err
	})
	return out, err
}

// Close shuts down the harness scheduler and waits for active workers to stop.
func (h *Harness) Close(ctx context.Context) {
	h.scheduler.Close(ctx)
}

// SharedExecution bundles a Harness and its Scheduler for shared cross-component access.
type SharedExecution struct {
	Harness   *Harness
	Scheduler *durable.Scheduler
}

// NewSharedExecution wraps h in a SharedExecution handle.
func NewSharedExecution(h *Harness) *SharedExecution {
	return &SharedExecution{
		Harness:   h,
		Scheduler: h.Scheduler(),
	}
}

func (s *SharedExecution) Store() *durable.Store { return s.Harness.Store() }
func (s *SharedExecution) Workers() *Workers     { return s.Harness.Workers() }

func (s *SharedExecution) Entries(ctx context.Context, conv string) ([]durable.Entry, error) {
	return s.Harness.Entries(ctx, conv)
}

func (s *SharedExecution) Recover(ctx context.Context) error {
	return s.Harness.Recover(ctx)
}

// GenerationKind returns the durable task kind used for agent generation turns.
func GenerationKind() string {
	return core.GenerationKind
}
