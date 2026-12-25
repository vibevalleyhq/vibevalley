package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
	"vibevalley.dev/vibevalley/pkg/agent/tools"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/oar"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

const (
	oarTaskKind  = "pi.oar.run"
	oarPhaseOpen = "open"
	oarPhaseRun  = "run"
	oarDepthEnv  = "VIBEVALLEY_OAR_DEPTH"
)

// OarPolicy controls runtime allowlists, concurrency, recursion depth, default mode, and allowed workdirs.
type oarPolicy struct {
	// AllowedRuntimes restricts selectable runtimes when non-nil (nil allows all registered runtimes).
	AllowedRuntimes       []string
	MaxConcurrent         int
	MaxDepth              uint32
	DefaultPermissionMode oarcore.PermissionMode
	AllowedWorkdirs       []string
}

// DefaultOarPolicy returns safe defaults: all runtimes, max 2 concurrent, max depth 1, Plan mode.
func defaultOarPolicy() oarPolicy {
	return oarPolicy{
		AllowedRuntimes:       nil,
		MaxConcurrent:         2,
		MaxDepth:              1,
		DefaultPermissionMode: oarcore.PermissionPlan,
		AllowedWorkdirs:       nil,
	}
}

// ActiveOarSession describes a live child OAR session tracked by OarExtension.
type activeOarSession struct {
	TaskID          string
	ConversationID  string
	RuntimeID       string
	VendorSessionID string
	Cwd             string
	CanonicalCwd    string
	PermissionMode  oarcore.PermissionMode
	Session         oarcore.Session
}

type activeOarRecord struct {
	store *durable.Store
	entry activeOarSession
}

type oarInner struct {
	registry *oar.Registry
	policy   oarPolicy

	mu     sync.Mutex
	active map[string]activeOarRecord
	tasks  *kitcore.TaskGroup
}

func (o *oarInner) pruneTerminalActive(ctx context.Context) {
	type probe struct {
		id    string
		store *durable.Store
	}
	o.mu.Lock()
	entries := make([]probe, 0, len(o.active))
	for id, rec := range o.active {
		entries = append(entries, probe{id: id, store: rec.store})
	}
	o.mu.Unlock()
	if len(entries) == 0 {
		return
	}

	var staleIDs []string
	for _, item := range entries {
		var isTerminal bool
		err := item.store.Read(ctx, func(r *durable.Read) error {
			task, err := r.Task(item.id)
			if err != nil {
				return err
			}
			isTerminal = task.Status == durable.TaskTerminal
			return nil
		})
		if err != nil {
			if durable.IsKind(err, durable.ErrClosed) || durable.IsKind(err, durable.ErrMissing) {
				isTerminal = true
			}
		}
		if isTerminal {
			staleIDs = append(staleIDs, item.id)
		}
	}
	if len(staleIDs) == 0 {
		return
	}

	removed := make([]activeOarSession, 0, len(staleIDs))
	o.mu.Lock()
	for _, id := range staleIDs {
		if rec, ok := o.active[id]; ok {
			delete(o.active, id)
			removed = append(removed, rec.entry)
		}
	}
	o.mu.Unlock()

	for _, entry := range removed {
		abortAndDispose(ctx, entry.Session, entry.TaskID, "reap_stale")
	}
}

// OarExtension wires external OAR coding runtimes into the durable Engine as tools and child tasks.
type oarExtension struct {
	BaseExtension
	inner *oarInner
}

// NewOarExtension constructs an OarExtension over registry and policy.
func newOarExtension(registry *oar.Registry, policy oarPolicy) *oarExtension {
	if registry == nil {
		registry = oar.NewRegistry()
	}
	if policy.DefaultPermissionMode == "" {
		policy.DefaultPermissionMode = oarcore.PermissionPlan
	}
	return &oarExtension{
		inner: &oarInner{
			registry: registry,
			policy:   policy,
			active:   make(map[string]activeOarRecord),
			tasks:    kitcore.NewTaskGroup(context.Background()),
		},
	}
}

// Policy returns the configured OarPolicy.
func (o *oarExtension) Policy() oarPolicy {
	return o.inner.policy
}

// Registry returns the backing OAR runtime Registry.
func (o *oarExtension) Registry() *oar.Registry {
	return o.inner.registry
}

// ActiveSessions prunes terminal tasks and returns all currently live child OAR sessions.
func (o *oarExtension) ActiveSessions(ctx context.Context) []activeOarSession {
	o.inner.pruneTerminalActive(ctx)
	o.inner.mu.Lock()
	defer o.inner.mu.Unlock()
	out := make([]activeOarSession, 0, len(o.inner.active))
	for _, rec := range o.inner.active {
		out = append(out, rec.entry)
	}
	return out
}

// Close drains any in-flight abort cleanup goroutines owned by OarExtension.
func (o *oarExtension) Close(grace time.Duration) bool {
	return o.inner.tasks.Shutdown(grace)
}

func (*oarExtension) Name() string {
	return "oar"
}

// OarListArgs decodes arguments for `oar_list`.
type oarListArgs struct{}

// OarRuntimeSummary describes one allowed OAR runtime in `oar_list`.
type oarRuntimeSummary struct {
	ID           string               `json:"id"`
	DisplayName  string               `json:"displayName"`
	Installation oarcore.Installation `json:"installation"`
	Capabilities oarcore.Capabilities `json:"capabilities"`
}

// OarActiveSummary describes one active child OAR session in `oar_list`.
type oarActiveSummary struct {
	TaskID          string `json:"taskId"`
	ConversationID  string `json:"conversationId"`
	RuntimeID       string `json:"runtimeId"`
	VendorSessionID string `json:"vendorSessionId"`
	Cwd             string `json:"cwd"`
	PermissionMode  string `json:"permissionMode"`
}

// OarListDetails carries structured output for `oar_list`.
type oarListDetails struct {
	Runtimes       []oarRuntimeSummary `json:"runtimes"`
	ActiveSessions []oarActiveSummary  `json:"activeSessions"`
}

// OarList implements the `oar_list` typed tool.
type oarList struct {
	inner *oarInner
}

func (*oarList) Name() string {
	return "oar_list"
}

func (*oarList) Description() string {
	return "List registered OAR runtimes, their installation status, capabilities, and active child OAR sessions."
}

func (*oarList) Replay() tools.ReplayPolicy {
	return tools.ReplaySafe
}

func (l *oarList) ExecuteTyped(ctx context.Context, _ oarListArgs, _ *tools.ToolContext) (tools.TypedToolOutput[oarListDetails], error) {
	runtimes := make([]oarRuntimeSummary, 0)
	for _, rt := range l.inner.registry.List() {
		if !runtimeAllowed(l.inner.policy, rt.ID()) {
			continue
		}
		install := rt.Installation(ctx)
		runtimes = append(runtimes, oarRuntimeSummary{
			ID:           rt.ID(),
			DisplayName:  rt.DisplayName(),
			Installation: install,
			Capabilities: rt.Capabilities(),
		})
	}
	l.inner.pruneTerminalActive(ctx)
	l.inner.mu.Lock()
	activeSessions := make([]oarActiveSummary, 0, len(l.inner.active))
	for _, rec := range l.inner.active {
		s := rec.entry
		activeSessions = append(activeSessions, oarActiveSummary{
			TaskID:          s.TaskID,
			ConversationID:  s.ConversationID,
			RuntimeID:       s.RuntimeID,
			VendorSessionID: s.VendorSessionID,
			Cwd:             s.Cwd,
			PermissionMode:  oarPermissionModeStr(s.PermissionMode),
		})
	}
	l.inner.mu.Unlock()

	details := oarListDetails{
		Runtimes:       runtimes,
		ActiveSessions: activeSessions,
	}
	raw, err := json.Marshal(details)
	if err != nil {
		return tools.TypedToolOutput[oarListDetails]{}, tools.WrapToolError(tools.ToolErrJSON, "marshal oar_list details", err)
	}
	return tools.TypedOKWith(string(raw), details), nil
}

// OarRunArgs decodes arguments for `oar_run`.
type oarRunArgs struct {
	Runtime        string  `json:"runtime"`
	Cwd            string  `json:"cwd"`
	Prompt         string  `json:"prompt"`
	Model          *string `json:"model,omitempty"`
	Effort         *string `json:"effort,omitempty"`
	PermissionMode *string `json:"permission_mode,omitempty"`
	Resume         *string `json:"resume,omitempty"`
	Label          *string `json:"label,omitempty"`
}

type oarRunArgsWire struct {
	Runtime             string  `json:"runtime"`
	Cwd                 string  `json:"cwd"`
	Prompt              string  `json:"prompt"`
	Model               *string `json:"model,omitempty"`
	Effort              *string `json:"effort,omitempty"`
	PermissionMode      *string `json:"permission_mode,omitempty"`
	PermissionModeCamel *string `json:"permissionMode,omitempty"`
	Resume              *string `json:"resume,omitempty"`
	Label               *string `json:"label,omitempty"`
}

// UnmarshalJSON accepts both `permission_mode` and `permissionMode`.
func (a *oarRunArgs) UnmarshalJSON(data []byte) error {
	var wire oarRunArgsWire
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	a.Runtime = wire.Runtime
	a.Cwd = wire.Cwd
	a.Prompt = wire.Prompt
	a.Model = wire.Model
	a.Effort = wire.Effort
	if wire.PermissionMode != nil {
		a.PermissionMode = wire.PermissionMode
	} else {
		a.PermissionMode = wire.PermissionModeCamel
	}
	a.Resume = wire.Resume
	a.Label = wire.Label
	return nil
}

// OarRunDetails carries structured metadata for `oar_run`.
type oarRunDetails struct {
	TaskID          string `json:"taskId"`
	VendorSessionID string `json:"vendorSessionId"`
}

// OarRun is the typed tool declaration for `oar_run`.
type oarRun struct{}

func (oarRun) Name() string {
	return "oar_run"
}

func (oarRun) Description() string {
	return "Delegate a coding task to an external OAR runtime (such as claude, codex, acp, or scripted) with durable session tracking and cascade cancellation."
}

func (oarRun) Replay() tools.ReplayPolicy {
	return tools.ReplayUnsafe
}

func (oarRun) ExecuteTyped(_ context.Context, _ oarRunArgs, _ *tools.ToolContext) (tools.TypedToolOutput[oarRunDetails], error) {
	return tools.TypedToolOutput[oarRunDetails]{}, tools.NewToolExecutionError("oar_run requires the durable engine dispatcher")
}

// OarSteerArgs decodes arguments for `oar_steer`.
type oarSteerArgs struct {
	Target  string `json:"target"`
	Message string `json:"message"`
}

// OarSteerDetails carries structured output for `oar_steer`.
type oarSteerDetails struct {
	TaskID          string `json:"taskId"`
	VendorSessionID string `json:"vendorSessionId"`
}

// OarSteer implements the `oar_steer` typed tool.
type oarSteer struct {
	inner *oarInner
}

func (*oarSteer) Name() string {
	return "oar_steer"
}

func (*oarSteer) Description() string {
	return "Send a steering message to a running child OAR session by task id or vendor session id."
}

func (*oarSteer) Replay() tools.ReplayPolicy {
	return tools.ReplayUnsafe
}

func (s *oarSteer) ExecuteTyped(ctx context.Context, args oarSteerArgs, _ *tools.ToolContext) (tools.TypedToolOutput[oarSteerDetails], error) {
	active, ok := findActiveSession(s.inner, args.Target)
	if !ok {
		return tools.TypedToolOutput[oarSteerDetails]{}, tools.NewToolNotFoundError(fmt.Sprintf("no active OAR session matching `%s`", args.Target))
	}
	if err := active.Session.Steer(ctx, []oarcore.ContentBlock{oarcore.TextBlock(args.Message)}); err != nil {
		return tools.TypedToolOutput[oarSteerDetails]{}, tools.WrapToolError(tools.ToolErrOAR, "oar steer", err)
	}
	details := oarSteerDetails{
		TaskID:          active.TaskID,
		VendorSessionID: active.VendorSessionID,
	}
	raw, err := json.Marshal(details)
	if err != nil {
		return tools.TypedToolOutput[oarSteerDetails]{}, tools.WrapToolError(tools.ToolErrJSON, "marshal oar_steer details", err)
	}
	return tools.TypedOKWith(string(raw), details), nil
}

// OarStopArgs decodes arguments for `oar_stop`.
type oarStopArgs struct {
	Target string `json:"target"`
}

// OarStopDetails carries structured output for `oar_stop`.
type oarStopDetails struct {
	TaskID          string `json:"taskId"`
	VendorSessionID string `json:"vendorSessionId"`
	Stopped         bool   `json:"stopped"`
}

// OarStop implements the `oar_stop` typed tool.
type oarStop struct {
	inner *oarInner
}

func (*oarStop) Name() string {
	return "oar_stop"
}

func (*oarStop) Description() string {
	return "Abort and dispose a running child OAR session and cancel its durable task."
}

func (*oarStop) Replay() tools.ReplayPolicy {
	return tools.ReplayUnsafe
}

func (s *oarStop) ExecuteTyped(ctx context.Context, args oarStopArgs, tctx *tools.ToolContext) (tools.TypedToolOutput[oarStopDetails], error) {
	removed, ok := removeActiveSession(s.inner, args.Target)
	if !ok {
		return tools.TypedToolOutput[oarStopDetails]{}, tools.NewToolNotFoundError(fmt.Sprintf("no active OAR session matching `%s`", args.Target))
	}
	abortAndDispose(ctx, removed.Session, removed.TaskID, "oar_stop")
	if tctx != nil && tctx.Scheduler != nil {
		if err := tctx.Scheduler.Abort(ctx, removed.TaskID); err != nil {
			slog.Warn("agent.oar failed to abort durable scheduler task",
				slog.String("task_id", removed.TaskID),
				slog.String("error", err.Error()),
			)
		}
	}
	details := oarStopDetails{
		TaskID:          removed.TaskID,
		VendorSessionID: removed.VendorSessionID,
		Stopped:         true,
	}
	raw, err := json.Marshal(details)
	if err != nil {
		return tools.TypedToolOutput[oarStopDetails]{}, tools.WrapToolError(tools.ToolErrJSON, "marshal oar_stop details", err)
	}
	return tools.TypedOKWith(string(raw), details), nil
}

type oarRunCheckpoint struct {
	ParentToolTaskID string                 `json:"parentToolTaskId"`
	ParentConvID     string                 `json:"parentConvId"`
	CallID           string                 `json:"callId"`
	Runtime          string                 `json:"runtime"`
	Cwd              string                 `json:"cwd"`
	CanonicalCwd     string                 `json:"canonicalCwd"`
	Prompt           string                 `json:"prompt"`
	Model            *string                `json:"model,omitempty"`
	Effort           *string                `json:"effort,omitempty"`
	PermissionMode   oarcore.PermissionMode `json:"permissionMode"`
	Resume           *string                `json:"resume,omitempty"`
	Label            *string                `json:"label,omitempty"`
	Depth            uint32                 `json:"depth"`
}

func (o *oarExtension) Tools() []tools.Tool {
	return []tools.Tool{
		tools.AdaptTypedTool(&oarList{inner: o.inner}),
		tools.AdaptTypedTool(oarRun{}),
		tools.AdaptTypedTool(&oarSteer{inner: o.inner}),
		tools.AdaptTypedTool(&oarStop{inner: o.inner}),
	}
}

func (o *oarExtension) RegisterPhases(scheduler *durable.Scheduler, engine *Engine) {
	scheduler.Register(oarTaskKind, oarPhaseOpen, func(ctx context.Context, tc *durable.TaskContext) (durable.Transition, error) {
		return o.phaseOpen(ctx, tc, engine)
	})
	scheduler.Register(oarTaskKind, oarPhaseRun, func(ctx context.Context, tc *durable.TaskContext) (durable.Transition, error) {
		return o.phaseRun(ctx, tc, engine)
	})
}

func (o *oarExtension) OnTaskAborted(taskIDs []string) {
	var removed []activeOarSession
	o.inner.mu.Lock()
	for _, id := range taskIDs {
		if rec, ok := o.inner.active[id]; ok {
			delete(o.inner.active, id)
			removed = append(removed, rec.entry)
		}
	}
	o.inner.mu.Unlock()
	if len(removed) == 0 {
		return
	}
	for _, entry := range removed {
		entry.Session.SignalDispose()
	}
	o.inner.tasks.Go("agent.oar.abort_cleanup", func(cleanupCtx context.Context) {
		for _, entry := range removed {
			abortAndDispose(cleanupCtx, entry.Session, entry.TaskID, "abort_cleanup")
		}
	})
}

func (o *oarExtension) DispatchTool(ctx context.Context, call *ai.ToolCall, tc *durable.TaskContext, engine *Engine) (bool, durable.Transition, error) {
	if call.Name != "oar_run" {
		return false, durable.Transition{}, nil
	}
	tr, err := o.dispatchOarRun(ctx, call, tc, engine)
	return true, tr, err
}

func (o *oarExtension) dispatchOarRun(ctx context.Context, call *ai.ToolCall, tc *durable.TaskContext, engine *Engine) (durable.Transition, error) {
	if handled, tr, err := engine.CheckDispatchedMemo(tc); handled {
		return tr, err
	}

	dedup := "oar:" + tc.Task.ID
	var existingChild *durable.Task
	if err := engine.Store().Read(ctx, func(r *durable.Read) error {
		children, err := r.Children(tc.Task.ID)
		if err != nil {
			return err
		}
		for i := range children {
			if children[i].DedupKey == dedup && children[i].Kind == oarTaskKind {
				ch := children[i]
				existingChild = &ch
				break
			}
		}
		return nil
	}); err != nil {
		return durable.Transition{}, err
	}

	if existingChild != nil {
		if existingChild.Status != durable.TaskTerminal {
			return durable.WaitChildren(tc.Task.PhaseName, nil, durable.WaitModeAllSettled, []string{existingChild.ID}), nil
		}
		if existingChild.TerminalReason == "completed" {
			return engine.CompleteDispatchedTool(ctx, tc, call, string(existingChild.Result), false)
		}
		errMsg := existingChild.ErrorText
		if errMsg == "" {
			errMsg = fmt.Sprintf("oar_run failed (%s)", existingChild.TerminalReason)
		}
		return engine.CompleteDispatchedTool(ctx, tc, call, errMsg, true)
	}

	var args oarRunArgs
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
		return engine.CompleteDispatchedTool(ctx, tc, call, fmt.Sprintf("invalid arguments for `oar_run`: %v", err), true)
	}

	cp, valErr := o.validateAndBuildCheckpoint(ctx, &args, call, tc, engine)
	if valErr != nil {
		return engine.CompleteDispatchedTool(ctx, tc, call, valErr.Error(), true)
	}

	cpBytes, err := json.Marshal(cp)
	if err != nil {
		return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal oar checkpoint", err)
	}

	child := durable.NewTask(oarTaskKind, oarPhaseOpen)
	child.DedupKey = dedup
	child.Checkpoint = cpBytes
	spawned, _, err := tc.SpawnChild(ctx, child)
	if err != nil {
		return durable.Transition{}, err
	}

	return durable.WaitChildren(tc.Task.PhaseName, nil, durable.WaitModeAllSettled, []string{spawned.ID}), nil
}

func canonicalizePath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	return filepath.Clean(resolved), nil
}

func isWithinDir(target, allowed string) bool {
	rel, err := filepath.Rel(allowed, target)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (o *oarExtension) validateAndBuildCheckpoint(
	ctx context.Context,
	args *oarRunArgs,
	call *ai.ToolCall,
	tc *durable.TaskContext,
	engine *Engine,
) (*oarRunCheckpoint, error) {
	if !runtimeAllowed(o.inner.policy, args.Runtime) {
		return nil, fmt.Errorf("runtime `%s` is not allowed by OAR policy", args.Runtime)
	}
	if _, err := o.inner.registry.Require(args.Runtime); err != nil {
		return nil, err
	}

	permMode := o.inner.policy.DefaultPermissionMode
	if args.PermissionMode != nil {
		parsed, err := parsePermissionMode(*args.PermissionMode)
		if err != nil {
			return nil, err
		}
		permMode = parsed
	}

	rawCwd := strings.TrimSpace(args.Cwd)
	if rawCwd == "" {
		return nil, errors.New("cwd must not be empty")
	}
	canonicalCwd, err := canonicalizePath(rawCwd)
	if err != nil {
		return nil, fmt.Errorf("invalid cwd `%s`: %w", args.Cwd, err)
	}
	info, err := os.Stat(canonicalCwd)
	if err != nil {
		return nil, fmt.Errorf("invalid cwd `%s`: %w", args.Cwd, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("cwd `%s` is not a directory", canonicalCwd)
	}

	if len(o.inner.policy.AllowedWorkdirs) > 0 {
		matched := false
		for _, allowed := range o.inner.policy.AllowedWorkdirs {
			canonAllowed, err := canonicalizePath(allowed)
			if err != nil {
				canonAllowed = filepath.Clean(allowed)
			}
			if isWithinDir(canonicalCwd, canonAllowed) {
				matched = true
				break
			}
		}
		if !matched {
			return nil, fmt.Errorf("cwd `%s` is outside allowed_workdirs", canonicalCwd)
		}
	}

	depth, err := computeOarDepth(ctx, engine.Store(), tc.Task.ID)
	if err != nil {
		return nil, err
	}
	if depth >= o.inner.policy.MaxDepth {
		return nil, fmt.Errorf("OAR recursion depth %d reached max_depth %d", depth, o.inner.policy.MaxDepth)
	}

	o.inner.pruneTerminalActive(ctx)
	o.inner.mu.Lock()
	if len(o.inner.active) >= o.inner.policy.MaxConcurrent {
		maxC := o.inner.policy.MaxConcurrent
		o.inner.mu.Unlock()
		return nil, fmt.Errorf("max concurrent OAR sessions (%d) reached", maxC)
	}
	if permMode != oarcore.PermissionPlan {
		for _, rec := range o.inner.active {
			if rec.entry.CanonicalCwd == canonicalCwd && rec.entry.PermissionMode != oarcore.PermissionPlan {
				o.inner.mu.Unlock()
				return nil, fmt.Errorf("concurrent mutating OAR session already active on `%s`", canonicalCwd)
			}
		}
	}
	o.inner.mu.Unlock()

	return &oarRunCheckpoint{
		ParentToolTaskID: tc.Task.ID,
		ParentConvID:     tc.Task.ConversationID,
		CallID:           call.ID,
		Runtime:          args.Runtime,
		Cwd:              rawCwd,
		CanonicalCwd:     canonicalCwd,
		Prompt:           args.Prompt,
		Model:            args.Model,
		Effort:           args.Effort,
		PermissionMode:   permMode,
		Resume:           args.Resume,
		Label:            args.Label,
		Depth:            depth,
	}, nil
}
