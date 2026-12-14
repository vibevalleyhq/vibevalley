package extensions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/core"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/oar"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

const (
	OarTaskKind  = "pi.oar.run"
	OarPhaseOpen = "open"
	OarPhaseRun  = "run"
	oarDepthEnv  = "VIBEVALLEY_OAR_DEPTH"
)

// OarPolicy controls runtime allowlists, concurrency, recursion depth, default mode, and allowed workdirs.
type OarPolicy struct {
	// AllowedRuntimes restricts selectable runtimes when non-nil (nil allows all registered runtimes).
	AllowedRuntimes       []string
	MaxConcurrent         int
	MaxDepth              uint32
	DefaultPermissionMode oarcore.PermissionMode
	AllowedWorkdirs       []string
}

// DefaultOarPolicy returns safe defaults: all runtimes, max 2 concurrent, max depth 1, Plan mode.
func DefaultOarPolicy() OarPolicy {
	return OarPolicy{
		AllowedRuntimes:       nil,
		MaxConcurrent:         2,
		MaxDepth:              1,
		DefaultPermissionMode: oarcore.PermissionPlan,
		AllowedWorkdirs:       nil,
	}
}

// ActiveOarSession describes a live child OAR session tracked by OarExtension.
type ActiveOarSession struct {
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
	entry ActiveOarSession
}

type oarInner struct {
	registry *oar.Registry
	policy   OarPolicy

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

	removed := make([]ActiveOarSession, 0, len(staleIDs))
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
type OarExtension struct {
	core.BaseExtension
	inner *oarInner
}

// NewOarExtension constructs an OarExtension over registry and policy.
func NewOarExtension(registry *oar.Registry, policy OarPolicy) *OarExtension {
	if registry == nil {
		registry = oar.NewRegistry()
	}
	if policy.DefaultPermissionMode == "" {
		policy.DefaultPermissionMode = oarcore.PermissionPlan
	}
	return &OarExtension{
		inner: &oarInner{
			registry: registry,
			policy:   policy,
			active:   make(map[string]activeOarRecord),
			tasks:    kitcore.NewTaskGroup(context.Background()),
		},
	}
}

// Policy returns the configured OarPolicy.
func (o *OarExtension) Policy() OarPolicy {
	return o.inner.policy
}

// Registry returns the backing OAR runtime Registry.
func (o *OarExtension) Registry() *oar.Registry {
	return o.inner.registry
}

// ActiveSessions prunes terminal tasks and returns all currently live child OAR sessions.
func (o *OarExtension) ActiveSessions(ctx context.Context) []ActiveOarSession {
	o.inner.pruneTerminalActive(ctx)
	o.inner.mu.Lock()
	defer o.inner.mu.Unlock()
	out := make([]ActiveOarSession, 0, len(o.inner.active))
	for _, rec := range o.inner.active {
		out = append(out, rec.entry)
	}
	return out
}

// Close drains any in-flight abort cleanup goroutines owned by OarExtension.
func (o *OarExtension) Close(grace time.Duration) bool {
	return o.inner.tasks.Shutdown(grace)
}

func (*OarExtension) Name() string {
	return "oar"
}

// OarListArgs decodes arguments for `oar_list`.
type OarListArgs struct{}

// OarRuntimeSummary describes one allowed OAR runtime in `oar_list`.
type OarRuntimeSummary struct {
	ID           string               `json:"id"`
	DisplayName  string               `json:"displayName"`
	Installation oarcore.Installation `json:"installation"`
	Capabilities oarcore.Capabilities `json:"capabilities"`
}

// OarActiveSummary describes one active child OAR session in `oar_list`.
type OarActiveSummary struct {
	TaskID          string `json:"taskId"`
	ConversationID  string `json:"conversationId"`
	RuntimeID       string `json:"runtimeId"`
	VendorSessionID string `json:"vendorSessionId"`
	Cwd             string `json:"cwd"`
	PermissionMode  string `json:"permissionMode"`
}

// OarListDetails carries structured output for `oar_list`.
type OarListDetails struct {
	Runtimes       []OarRuntimeSummary `json:"runtimes"`
	ActiveSessions []OarActiveSummary  `json:"activeSessions"`
}

// OarList implements the `oar_list` typed tool.
type OarList struct {
	inner *oarInner
}

func (*OarList) Name() string {
	return "oar_list"
}

func (*OarList) Description() string {
	return "List registered OAR runtimes, their installation status, capabilities, and active child OAR sessions."
}

func (*OarList) Replay() core.ReplayPolicy {
	return core.ReplaySafe
}

func (l *OarList) ExecuteTyped(ctx context.Context, _ OarListArgs, _ *core.ToolContext) (core.TypedToolOutput[OarListDetails], error) {
	runtimes := make([]OarRuntimeSummary, 0)
	for _, rt := range l.inner.registry.List() {
		if !runtimeAllowed(l.inner.policy, rt.ID()) {
			continue
		}
		install := rt.Installation(ctx)
		runtimes = append(runtimes, OarRuntimeSummary{
			ID:           rt.ID(),
			DisplayName:  rt.DisplayName(),
			Installation: install,
			Capabilities: rt.Capabilities(),
		})
	}
	l.inner.pruneTerminalActive(ctx)
	l.inner.mu.Lock()
	activeSessions := make([]OarActiveSummary, 0, len(l.inner.active))
	for _, rec := range l.inner.active {
		s := rec.entry
		activeSessions = append(activeSessions, OarActiveSummary{
			TaskID:          s.TaskID,
			ConversationID:  s.ConversationID,
			RuntimeID:       s.RuntimeID,
			VendorSessionID: s.VendorSessionID,
			Cwd:             s.Cwd,
			PermissionMode:  permissionModeStr(s.PermissionMode),
		})
	}
	l.inner.mu.Unlock()

	details := OarListDetails{
		Runtimes:       runtimes,
		ActiveSessions: activeSessions,
	}
	raw, err := json.Marshal(details)
	if err != nil {
		return core.TypedToolOutput[OarListDetails]{}, core.WrapToolError(core.ToolErrJSON, "marshal oar_list details", err)
	}
	return core.TypedOKWith(string(raw), details), nil
}

// OarRunArgs decodes arguments for `oar_run`.
type OarRunArgs struct {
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
func (a *OarRunArgs) UnmarshalJSON(data []byte) error {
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
type OarRunDetails struct {
	TaskID          string `json:"taskId"`
	VendorSessionID string `json:"vendorSessionId"`
}

// OarRun is the typed tool declaration for `oar_run`.
type OarRun struct{}

func (OarRun) Name() string {
	return "oar_run"
}

func (OarRun) Description() string {
	return "Delegate a coding task to an external OAR runtime (such as claude, codex, acp, or scripted) with durable session tracking and cascade cancellation."
}

func (OarRun) Replay() core.ReplayPolicy {
	return core.ReplayUnsafe
}

func (OarRun) ExecuteTyped(_ context.Context, _ OarRunArgs, _ *core.ToolContext) (core.TypedToolOutput[OarRunDetails], error) {
	return core.TypedToolOutput[OarRunDetails]{}, core.NewToolExecutionError("oar_run requires the durable engine dispatcher")
}

// OarSteerArgs decodes arguments for `oar_steer`.
type OarSteerArgs struct {
	Target  string `json:"target"`
	Message string `json:"message"`
}

// OarSteerDetails carries structured output for `oar_steer`.
type OarSteerDetails struct {
	TaskID          string `json:"taskId"`
	VendorSessionID string `json:"vendorSessionId"`
}

// OarSteer implements the `oar_steer` typed tool.
type OarSteer struct {
	inner *oarInner
}

func (*OarSteer) Name() string {
	return "oar_steer"
}

func (*OarSteer) Description() string {
	return "Send a steering message to a running child OAR session by task id or vendor session id."
}

func (*OarSteer) Replay() core.ReplayPolicy {
	return core.ReplayUnsafe
}

func (s *OarSteer) ExecuteTyped(ctx context.Context, args OarSteerArgs, _ *core.ToolContext) (core.TypedToolOutput[OarSteerDetails], error) {
	active, ok := findActiveSession(s.inner, args.Target)
	if !ok {
		return core.TypedToolOutput[OarSteerDetails]{}, core.NewToolNotFoundError(fmt.Sprintf("no active OAR session matching `%s`", args.Target))
	}
	if err := active.Session.Steer(ctx, []oarcore.ContentBlock{oarcore.TextBlock(args.Message)}); err != nil {
		return core.TypedToolOutput[OarSteerDetails]{}, core.WrapToolError(core.ToolErrOAR, "oar steer", err)
	}
	details := OarSteerDetails{
		TaskID:          active.TaskID,
		VendorSessionID: active.VendorSessionID,
	}
	raw, err := json.Marshal(details)
	if err != nil {
		return core.TypedToolOutput[OarSteerDetails]{}, core.WrapToolError(core.ToolErrJSON, "marshal oar_steer details", err)
	}
	return core.TypedOKWith(string(raw), details), nil
}

// OarStopArgs decodes arguments for `oar_stop`.
type OarStopArgs struct {
	Target string `json:"target"`
}

// OarStopDetails carries structured output for `oar_stop`.
type OarStopDetails struct {
	TaskID          string `json:"taskId"`
	VendorSessionID string `json:"vendorSessionId"`
	Stopped         bool   `json:"stopped"`
}

// OarStop implements the `oar_stop` typed tool.
type OarStop struct {
	inner *oarInner
}

func (*OarStop) Name() string {
	return "oar_stop"
}

func (*OarStop) Description() string {
	return "Abort and dispose a running child OAR session and cancel its durable task."
}

func (*OarStop) Replay() core.ReplayPolicy {
	return core.ReplayUnsafe
}

func (s *OarStop) ExecuteTyped(ctx context.Context, args OarStopArgs, tctx *core.ToolContext) (core.TypedToolOutput[OarStopDetails], error) {
	removed, ok := removeActiveSession(s.inner, args.Target)
	if !ok {
		return core.TypedToolOutput[OarStopDetails]{}, core.NewToolNotFoundError(fmt.Sprintf("no active OAR session matching `%s`", args.Target))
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
	details := OarStopDetails{
		TaskID:          removed.TaskID,
		VendorSessionID: removed.VendorSessionID,
		Stopped:         true,
	}
	raw, err := json.Marshal(details)
	if err != nil {
		return core.TypedToolOutput[OarStopDetails]{}, core.WrapToolError(core.ToolErrJSON, "marshal oar_stop details", err)
	}
	return core.TypedOKWith(string(raw), details), nil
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

func (o *OarExtension) Tools() []core.Tool {
	return []core.Tool{
		core.AdaptTypedTool(&OarList{inner: o.inner}),
		core.AdaptTypedTool(OarRun{}),
		core.AdaptTypedTool(&OarSteer{inner: o.inner}),
		core.AdaptTypedTool(&OarStop{inner: o.inner}),
	}
}

func (o *OarExtension) RegisterPhases(scheduler *durable.Scheduler, engine *core.Engine) {
	scheduler.Register(OarTaskKind, OarPhaseOpen, func(ctx context.Context, tc *durable.TaskContext) (durable.Transition, error) {
		return o.phaseOpen(ctx, tc, engine)
	})
	scheduler.Register(OarTaskKind, OarPhaseRun, func(ctx context.Context, tc *durable.TaskContext) (durable.Transition, error) {
		return o.phaseRun(ctx, tc, engine)
	})
}

func (o *OarExtension) OnTaskAborted(taskIDs []string) {
	var removed []ActiveOarSession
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

func (o *OarExtension) DispatchTool(ctx context.Context, call *ai.ToolCall, tc *durable.TaskContext, engine *core.Engine) (bool, durable.Transition, error) {
	if call.Name != "oar_run" {
		return false, durable.Transition{}, nil
	}
	tr, err := o.dispatchOarRun(ctx, call, tc, engine)
	return true, tr, err
}

func (o *OarExtension) dispatchOarRun(ctx context.Context, call *ai.ToolCall, tc *durable.TaskContext, engine *core.Engine) (durable.Transition, error) {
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
			if children[i].DedupKey == dedup && children[i].Kind == OarTaskKind {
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

	var args OarRunArgs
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

	child := durable.NewTask(OarTaskKind, OarPhaseOpen)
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

func (o *OarExtension) validateAndBuildCheckpoint(
	ctx context.Context,
	args *OarRunArgs,
	call *ai.ToolCall,
	tc *durable.TaskContext,
	engine *core.Engine,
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

func (o *OarExtension) phaseOpen(ctx context.Context, tc *durable.TaskContext, engine *core.Engine) (durable.Transition, error) {
	var cp oarRunCheckpoint
	if err := json.Unmarshal(tc.Task.Checkpoint, &cp); err != nil {
		return durable.Transition{}, durable.WrapError(durable.ErrJSON, "decode oar checkpoint", err)
	}

	var existing *core.OarSessionState
	if err := engine.Store().Read(ctx, func(r *durable.Read) error {
		var err error
		existing, err = core.ReadDocOpt(r, core.OarSessionDoc, core.TaskScope, tc.Task.ID)
		return err
	}); err != nil {
		return durable.Transition{}, err
	}
	if existing != nil && existing.VendorSessionID != "" {
		return durable.NextPhase(OarPhaseRun, nil), nil
	}

	o.inner.pruneTerminalActive(ctx)
	o.inner.mu.Lock()
	if len(o.inner.active) >= o.inner.policy.MaxConcurrent {
		maxC := o.inner.policy.MaxConcurrent
		o.inner.mu.Unlock()
		return durable.Transition{}, durable.NewError(durable.ErrInvalid, fmt.Sprintf("max concurrent OAR sessions (%d) reached", maxC))
	}
	if cp.PermissionMode != oarcore.PermissionPlan {
		for _, rec := range o.inner.active {
			if rec.entry.CanonicalCwd == cp.CanonicalCwd && rec.entry.PermissionMode != oarcore.PermissionPlan {
				o.inner.mu.Unlock()
				return durable.Transition{}, durable.NewError(durable.ErrInvalid, fmt.Sprintf("concurrent mutating OAR session already active on `%s`", cp.CanonicalCwd))
			}
		}
	}
	o.inner.mu.Unlock()

	runtime, err := o.inner.registry.Require(cp.Runtime)
	if err != nil {
		return durable.Transition{}, durable.NewError(durable.ErrInvalid, err.Error())
	}
	session, err := runtime.Open(ctx, sessionOptions(&cp, cp.Resume))
	if err != nil {
		return durable.Transition{}, durable.NewError(durable.ErrInvalid, err.Error())
	}

	if tc.IsCancelled() {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		abortAndDispose(cleanupCtx, session, tc.Task.ID, "phase_open_cancelled")
		cancel()
		return durable.Fail("aborted"), nil
	}

	vendorSessionID := resolveSessionID(session)
	state := core.OarSessionState{
		RuntimeID:       cp.Runtime,
		VendorSessionID: vendorSessionID,
		Cwd:             cp.Cwd,
		PermissionMode:  permissionModeStr(cp.PermissionMode),
		Status:          "opened",
	}
	if err := persistOarDoc(ctx, engine, tc.Task.ID, &state); err != nil {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		abortAndDispose(cleanupCtx, session, tc.Task.ID, "phase_open_persist_failed")
		cancel()
		return durable.Transition{}, err
	}

	if tc.IsCancelled() {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		abortAndDispose(cleanupCtx, session, tc.Task.ID, "phase_open_post_persist_cancelled")
		cancel()
		return durable.Fail("aborted"), nil
	}

	o.inner.mu.Lock()
	o.inner.active[tc.Task.ID] = activeOarRecord{
		store: engine.Store(),
		entry: ActiveOarSession{
			TaskID:          tc.Task.ID,
			ConversationID:  cp.ParentConvID,
			RuntimeID:       cp.Runtime,
			VendorSessionID: vendorSessionID,
			Cwd:             cp.Cwd,
			CanonicalCwd:    cp.CanonicalCwd,
			PermissionMode:  cp.PermissionMode,
			Session:         session,
		},
	}
	o.inner.mu.Unlock()

	childConvLabel := "oar:" + vendorSessionID
	label := cp.Runtime
	if cp.Label != nil && *cp.Label != "" {
		label = *cp.Label
	}
	engine.Emit(cp.ParentConvID, cp.ParentToolTaskID, core.AgentEvent{
		Kind:                 core.EventSubagentSpawned,
		ParentConversationID: cp.ParentConvID,
		ChildConversationID:  childConvLabel,
		TaskID:               tc.Task.ID,
		Label:                label,
		Brief:                cp.Prompt,
	})
	engine.Emit(cp.ParentConvID, cp.ParentToolTaskID, core.AgentEvent{
		Kind:                core.EventSubagentStatusChanged,
		ChildConversationID: childConvLabel,
		TaskID:              tc.Task.ID,
		Status:              "running",
		Message:             "",
	})

	return durable.NextPhase(OarPhaseRun, nil), nil
}

type oarInterruptedResult struct {
	Interrupted     bool    `json:"interrupted"`
	RuntimeID       string  `json:"runtimeId"`
	VendorSessionID string  `json:"vendorSessionId"`
	Cwd             string  `json:"cwd"`
	GitStatus       *string `json:"gitStatus"`
}

type oarCompletedResult struct {
	Interrupted     bool               `json:"interrupted"`
	RuntimeID       string             `json:"runtimeId"`
	VendorSessionID string             `json:"vendorSessionId"`
	StopReason      oarcore.StopReason `json:"stopReason"`
	Output          string             `json:"output"`
	Usage           oarcore.Usage      `json:"usage"`
	Error           *string            `json:"error"`
}

func (o *OarExtension) completeInterruptedRun(
	ctx context.Context,
	tc *durable.TaskContext,
	engine *core.Engine,
	cp *oarRunCheckpoint,
	doc *core.OarSessionState,
	childConvLabel string,
) (durable.Transition, error) {
	o.inner.mu.Lock()
	removed, hadActive := o.inner.active[tc.Task.ID]
	delete(o.inner.active, tc.Task.ID)
	o.inner.mu.Unlock()
	if hadActive {
		removed.entry.Session.Dispose(ctx)
	}

	gitSummary := core.GitStatusSummary(ctx, doc.Cwd)
	var gitStatusPtr *string
	if gitSummary != "" {
		gitStatusPtr = &gitSummary
	}
	doc.Status = "interrupted"
	if err := persistOarDoc(ctx, engine, tc.Task.ID, doc); err != nil {
		return durable.Transition{}, err
	}
	engine.Emit(cp.ParentConvID, cp.ParentToolTaskID, core.AgentEvent{
		Kind:                core.EventSubagentStatusChanged,
		ChildConversationID: childConvLabel,
		TaskID:              tc.Task.ID,
		Status:              "interrupted",
		Message:             gitSummary,
	})
	resultBytes, err := json.Marshal(oarInterruptedResult{
		Interrupted:     true,
		RuntimeID:       doc.RuntimeID,
		VendorSessionID: doc.VendorSessionID,
		Cwd:             doc.Cwd,
		GitStatus:       gitStatusPtr,
	})
	if err != nil {
		return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal interrupted oar result", err)
	}
	if _, err := tc.Memo(ctx, "turnResult", func(context.Context) (json.RawMessage, error) {
		return resultBytes, nil
	}); err != nil {
		return durable.Transition{}, err
	}
	return durable.Complete(resultBytes), nil
}

func (o *OarExtension) acquireOrReopenSession(
	ctx context.Context,
	tc *durable.TaskContext,
	engine *core.Engine,
	cp *oarRunCheckpoint,
	doc *core.OarSessionState,
) (oarcore.Session, error) {
	o.inner.mu.Lock()
	if rec, ok := o.inner.active[tc.Task.ID]; ok {
		sess := rec.entry.Session
		o.inner.mu.Unlock()
		return sess, nil
	}
	o.inner.mu.Unlock()

	runtime, err := o.inner.registry.Require(cp.Runtime)
	if err != nil {
		return nil, durable.NewError(durable.ErrInvalid, err.Error())
	}
	resume := cp.Resume
	if runtime.Capabilities().Resume && doc.VendorSessionID != "" {
		vid := doc.VendorSessionID
		resume = &vid
	}
	reopened, err := runtime.Open(ctx, sessionOptions(cp, resume))
	if err != nil {
		return nil, durable.NewError(durable.ErrInvalid, err.Error())
	}
	newVID := resolveSessionID(reopened)
	if newVID != "" && doc.VendorSessionID != newVID {
		doc.VendorSessionID = newVID
		if err := persistOarDoc(ctx, engine, tc.Task.ID, doc); err != nil {
			reopened.Dispose(ctx)
			return nil, err
		}
	}
	o.inner.mu.Lock()
	o.inner.active[tc.Task.ID] = activeOarRecord{
		store: engine.Store(),
		entry: ActiveOarSession{
			TaskID:          tc.Task.ID,
			ConversationID:  cp.ParentConvID,
			RuntimeID:       cp.Runtime,
			VendorSessionID: doc.VendorSessionID,
			Cwd:             cp.Cwd,
			CanonicalCwd:    cp.CanonicalCwd,
			PermissionMode:  cp.PermissionMode,
			Session:         reopened,
		},
	}
	o.inner.mu.Unlock()
	return reopened, nil
}

func (o *OarExtension) abortActiveRun(
	ctx context.Context,
	tc *durable.TaskContext,
	engine *core.Engine,
	cp *oarRunCheckpoint,
	session oarcore.Session,
	doc *core.OarSessionState,
	childConvLabel string,
) durable.Transition {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	abortAndDispose(cleanupCtx, session, tc.Task.ID, "phase_run_cancelled")
	doc.Status = "aborted"
	persistOarDocBestEffort(cleanupCtx, engine, tc.Task.ID, doc, "aborted")
	engine.Emit(cp.ParentConvID, cp.ParentToolTaskID, core.AgentEvent{
		Kind:                core.EventSubagentStatusChanged,
		ChildConversationID: childConvLabel,
		TaskID:              tc.Task.ID,
		Status:              "aborted",
		Message:             "",
	})
	return durable.Fail("aborted")
}

func (o *OarExtension) failSessionRun(
	ctx context.Context,
	tc *durable.TaskContext,
	engine *core.Engine,
	session oarcore.Session,
	doc *core.OarSessionState,
	errMsg string,
	phase string,
) (durable.Transition, error) {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	session.Dispose(cleanupCtx)
	doc.Status = "errored"
	persistOarDocBestEffort(cleanupCtx, engine, tc.Task.ID, doc, phase)
	return durable.Transition{}, durable.NewError(durable.ErrInvalid, errMsg)
}

func (o *OarExtension) finishTurnRun(
	ctx context.Context,
	tc *durable.TaskContext,
	engine *core.Engine,
	cp *oarRunCheckpoint,
	session oarcore.Session,
	doc *core.OarSessionState,
	childConvLabel string,
	reason oarcore.StopReason,
	usage oarcore.Usage,
	output string,
	lastError *string,
) (durable.Transition, error) {
	session.Dispose(ctx)
	status := "errored"
	switch reason {
	case oarcore.StopCompleted:
		status = "completed"
	case oarcore.StopAborted:
		status = "aborted"
	case oarcore.StopMaxTurns, oarcore.StopError:
		status = "errored"
	}
	doc.Status = status

	var inTok, outTok int64
	if usage.InputTokens != nil {
		inTok = int64(*usage.InputTokens)
	}
	if usage.OutputTokens != nil {
		outTok = int64(*usage.OutputTokens)
	}
	var costMicros *int64
	if usage.CostUSD != nil {
		c := int64(math.Round(*usage.CostUSD * 1_000_000.0))
		costMicros = &c
	}
	totals := core.UsageTotals{
		InputTokens:  inTok,
		OutputTokens: outTok,
		CostMicros:   costMicros,
	}

	docWrite := *doc
	if err := engine.Store().Write(ctx, func(tx *durable.Tx) error {
		if err := totals.RecordTask(tx, tc.Task.ID); err != nil {
			return err
		}
		_, err := core.WriteDoc(tx, core.OarSessionDoc, core.TaskScope, tc.Task.ID, &docWrite)
		return err
	}); err != nil {
		return durable.Transition{}, err
	}

	resultBytes, err := json.Marshal(oarCompletedResult{
		Interrupted:     false,
		RuntimeID:       doc.RuntimeID,
		VendorSessionID: doc.VendorSessionID,
		StopReason:      reason,
		Output:          output,
		Usage:           usage,
		Error:           lastError,
	})
	if err != nil {
		return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal completed oar result", err)
	}
	if _, err := tc.Memo(ctx, "turnResult", func(context.Context) (json.RawMessage, error) {
		return resultBytes, nil
	}); err != nil {
		return durable.Transition{}, err
	}
	engine.Emit(cp.ParentConvID, cp.ParentToolTaskID, core.AgentEvent{
		Kind:                core.EventSubagentStatusChanged,
		ChildConversationID: childConvLabel,
		TaskID:              tc.Task.ID,
		Status:              status,
		Message:             output,
	})
	return durable.Complete(resultBytes), nil
}

func (o *OarExtension) phaseRun(ctx context.Context, tc *durable.TaskContext, engine *core.Engine) (durable.Transition, error) {
	if saved, ok := lookupMemoKey(tc.Task.Memo, "turnResult"); ok {
		o.inner.mu.Lock()
		delete(o.inner.active, tc.Task.ID)
		o.inner.mu.Unlock()
		return durable.Complete(saved), nil
	}

	var cp oarRunCheckpoint
	if err := json.Unmarshal(tc.Task.Checkpoint, &cp); err != nil {
		return durable.Transition{}, durable.WrapError(durable.ErrJSON, "decode oar run checkpoint", err)
	}

	var doc core.OarSessionState
	if err := engine.Store().Read(ctx, func(r *durable.Read) error {
		var err error
		doc, err = core.ReadDoc(r, core.OarSessionDoc, core.TaskScope, tc.Task.ID)
		return err
	}); err != nil {
		return durable.Transition{}, err
	}
	if doc.RuntimeID == "" {
		doc.RuntimeID = cp.Runtime
		doc.Cwd = cp.Cwd
		doc.PermissionMode = permissionModeStr(cp.PermissionMode)
	}
	childConvLabel := "oar:" + doc.VendorSessionID

	if lookupMemoBool(tc.Task.Memo, "turnStarted") {
		return o.completeInterruptedRun(ctx, tc, engine, &cp, &doc, childConvLabel)
	}
	if tc.IsCancelled() {
		o.inner.mu.Lock()
		delete(o.inner.active, tc.Task.ID)
		o.inner.mu.Unlock()
		return durable.Fail("aborted"), nil
	}

	session, err := o.acquireOrReopenSession(ctx, tc, engine, &cp, &doc)
	if err != nil {
		return durable.Transition{}, err
	}
	defer func() {
		o.inner.mu.Lock()
		delete(o.inner.active, tc.Task.ID)
		o.inner.mu.Unlock()
	}()

	events := session.Events()
	if _, err := tc.Memo(ctx, "turnStarted", func(context.Context) (json.RawMessage, error) {
		return json.RawMessage("true"), nil
	}); err != nil {
		return durable.Transition{}, err
	}

	if err := session.Prompt(tc.Context(), []oarcore.ContentBlock{oarcore.TextBlock(cp.Prompt)}); err != nil {
		return o.failSessionRun(ctx, tc, engine, session, &doc, fmt.Sprintf("OAR prompt failed: %v", err), "prompt_failed")
	}

	var output strings.Builder
	var lastError *string
	cancelDone := tc.Context().Done()

	for {
		if tc.IsCancelled() {
			return o.abortActiveRun(ctx, tc, engine, &cp, session, &doc, childConvLabel), nil
		}

		select {
		case <-cancelDone:
			return o.abortActiveRun(ctx, tc, engine, &cp, session, &doc, childConvLabel), nil
		case ev, ok := <-events:
			if !ok {
				errMsg := "OAR event stream closed unexpectedly"
				if lastError != nil {
					errMsg = *lastError
				}
				return o.failSessionRun(ctx, tc, engine, session, &doc, errMsg, "stream_closed")
			}

			switch ev.Kind.Type {
			case oarcore.EventTextDelta:
				output.WriteString(ev.Kind.Text)
				engine.Emit(cp.ParentConvID, cp.ParentToolTaskID, core.AgentEvent{
					Kind: core.EventToolUpdate,
					ID:   cp.CallID,
					Name: "oar_run",
					Text: ev.Kind.Text,
				})

			case oarcore.EventToolCallStarted:
				engine.Emit(cp.ParentConvID, cp.ParentToolTaskID, core.AgentEvent{
					Kind:                core.EventSubagentStatusChanged,
					ChildConversationID: childConvLabel,
					TaskID:              tc.Task.ID,
					Status:              "running",
					Message:             "calling " + ev.Kind.Name,
				})

			case oarcore.EventPermissionRequested:
				decision := decideHeadlessPermission(cp.PermissionMode, ev.Kind.Tool, ev.Kind.Input)
				if err := session.RespondPermission(tc.Context(), ev.Kind.RequestID, decision); err != nil {
					slog.Warn("agent.oar failed to respond to permission request",
						slog.String("task_id", tc.Task.ID),
						slog.String("request_id", ev.Kind.RequestID),
						slog.String("error", err.Error()),
					)
				}

			case oarcore.EventPlanProposed:
				decision := decideHeadlessPermission(cp.PermissionMode, "ExitPlanMode", json.RawMessage("null"))
				if err := session.RespondPermission(tc.Context(), ev.Kind.RequestID, decision); err != nil {
					slog.Warn("agent.oar failed to respond to plan proposal",
						slog.String("task_id", tc.Task.ID),
						slog.String("request_id", ev.Kind.RequestID),
						slog.String("error", err.Error()),
					)
				}

			case oarcore.EventError:
				msg := ev.Kind.Message
				lastError = &msg

			case oarcore.EventTurnFinished:
				return o.finishTurnRun(
					ctx,
					tc,
					engine,
					&cp,
					session,
					&doc,
					childConvLabel,
					ev.Kind.Reason,
					ev.Kind.Usage,
					output.String(),
					lastError,
				)

			case oarcore.EventSessionEnded:
				errMsg := "OAR session ended before TurnFinished"
				if lastError != nil {
					errMsg = *lastError
				}
				return o.failSessionRun(ctx, tc, engine, session, &doc, errMsg, "session_ended")
			}
		}
	}
}

func abortAndDispose(ctx context.Context, session oarcore.Session, taskID, reason string) {
	if err := session.Abort(ctx); err != nil {
		slog.Debug("agent.oar session abort returned error before dispose",
			slog.String("task_id", taskID),
			slog.String("reason", reason),
			slog.String("error", err.Error()),
		)
	}
	session.Dispose(ctx)
}

func persistOarDoc(ctx context.Context, engine *core.Engine, taskID string, doc *core.OarSessionState) error {
	docWrite := *doc
	return engine.Store().Write(ctx, func(tx *durable.Tx) error {
		_, err := core.WriteDoc(tx, core.OarSessionDoc, core.TaskScope, taskID, &docWrite)
		return err
	})
}

func persistOarDocBestEffort(ctx context.Context, engine *core.Engine, taskID string, doc *core.OarSessionState, phase string) {
	if err := persistOarDoc(ctx, engine, taskID, doc); err != nil {
		slog.Warn("agent.oar failed to persist session state",
			slog.String("task_id", taskID),
			slog.String("phase", phase),
			slog.String("error", err.Error()),
		)
	}
}

func findActiveSession(inner *oarInner, target string) (ActiveOarSession, bool) {
	inner.mu.Lock()
	defer inner.mu.Unlock()
	if rec, ok := inner.active[target]; ok {
		return rec.entry, true
	}
	for _, rec := range inner.active {
		if rec.entry.VendorSessionID == target {
			return rec.entry, true
		}
	}
	return ActiveOarSession{}, false
}

func removeActiveSession(inner *oarInner, target string) (ActiveOarSession, bool) {
	inner.mu.Lock()
	defer inner.mu.Unlock()
	if rec, ok := inner.active[target]; ok {
		delete(inner.active, target)
		return rec.entry, true
	}
	for id, rec := range inner.active {
		if rec.entry.VendorSessionID == target {
			delete(inner.active, id)
			return rec.entry, true
		}
	}
	return ActiveOarSession{}, false
}

func resolveSessionID(session oarcore.Session) string {
	if direct := session.ID(); direct != "" {
		return direct
	}
	history := session.EventsWithHistory()
	for {
		select {
		case ev, ok := <-history:
			if !ok {
				return ""
			}
			if ev.Kind.Type == oarcore.EventSessionStarted && ev.Kind.SessionID != "" {
				return ev.Kind.SessionID
			}
		default:
			return ""
		}
	}
}

func sessionOptions(cp *oarRunCheckpoint, resume *string) oarcore.SessionOptions {
	return oarcore.SessionOptions{
		Cwd:            cp.Cwd,
		Model:          cp.Model,
		Effort:         cp.Effort,
		PermissionMode: cp.PermissionMode,
		Resume:         resume,
		Env: []oarcore.EnvVar{
			{Key: oarDepthEnv, Value: strconv.FormatUint(uint64(cp.Depth+1), 10)},
		},
	}
}

func runtimeAllowed(policy OarPolicy, runtimeID string) bool {
	if policy.AllowedRuntimes == nil {
		return true
	}
	return slices.Contains(policy.AllowedRuntimes, runtimeID)
}

func parsePermissionMode(raw string) (oarcore.PermissionMode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "plan":
		return oarcore.PermissionPlan, nil
	case "ask":
		return oarcore.PermissionAsk, nil
	case "accept_edits", "acceptedits":
		return oarcore.PermissionAcceptEdits, nil
	case "bypass":
		return oarcore.PermissionBypass, nil
	default:
		return "", fmt.Errorf("invalid permission_mode `%s`: expected plan, ask, accept_edits, or bypass", strings.ToLower(strings.TrimSpace(raw)))
	}
}

func permissionModeStr(mode oarcore.PermissionMode) string {
	switch mode {
	case oarcore.PermissionPlan:
		return "plan"
	case oarcore.PermissionAsk:
		return "ask"
	case oarcore.PermissionAcceptEdits:
		return "accept_edits"
	case oarcore.PermissionBypass:
		return "bypass"
	default:
		return "plan"
	}
}

//go:fix inline
func strPtr(s string) *string { return new(s) }

func decideHeadlessPermission(mode oarcore.PermissionMode, tool string, input json.RawMessage) oarcore.PermissionDecision {
	action := oarcore.ClassifyToolAction(tool, input)
	switch mode {
	case oarcore.PermissionBypass:
		return oarcore.AllowAlways()
	case oarcore.PermissionPlan:
		switch action {
		case oarcore.ToolActionReadFile, oarcore.ToolActionSearch, oarcore.ToolActionWait:
			return oarcore.AllowOnce()
		default:
			return oarcore.Deny(new("denied non-readonly tool in Plan mode"))
		}
	case oarcore.PermissionAcceptEdits:
		switch action {
		case oarcore.ToolActionReadFile, oarcore.ToolActionSearch, oarcore.ToolActionEditFile, oarcore.ToolActionWait:
			return oarcore.AllowOnce()
		default:
			return oarcore.Deny(new("denied non-edit command in AcceptEdits mode"))
		}
	case oarcore.PermissionAsk:
		switch action {
		case oarcore.ToolActionReadFile, oarcore.ToolActionSearch, oarcore.ToolActionWait:
			return oarcore.AllowOnce()
		default:
			return oarcore.Deny(new("permission confirmation unavailable in headless oar_run"))
		}
	default:
		return oarcore.Deny(new("permission confirmation unavailable in headless oar_run"))
	}
}

func computeOarDepth(ctx context.Context, store *durable.Store, startTaskID string) (uint32, error) {
	var envDepth uint32
	if raw := os.Getenv(oarDepthEnv); raw != "" {
		if parsed, err := strconv.ParseUint(raw, 10, 32); err == nil {
			envDepth = uint32(parsed)
		}
	}

	var sqlDepth uint32
	if err := store.Read(ctx, func(r *durable.Read) error {
		seen := make(map[string]struct{})
		cur := startTaskID
		for range 32 {
			if cur == "" {
				break
			}
			if _, dup := seen[cur]; dup {
				break
			}
			seen[cur] = struct{}{}

			task, err := r.Task(cur)
			if err != nil {
				break
			}
			if task.Kind == OarTaskKind {
				if sqlDepth < math.MaxUint32 {
					sqlDepth++
				}
			}
			if task.OwnerTaskID != "" {
				cur = task.OwnerTaskID
				continue
			}
			conv, err := r.Conversation(task.ConversationID)
			if err == nil && conv.OwnerTaskID != "" {
				cur = conv.OwnerTaskID
				continue
			}
			break
		}
		return nil
	}); err != nil {
		return 0, err
	}

	if envDepth > sqlDepth {
		return envDepth, nil
	}
	return sqlDepth, nil
}

func lookupMemoKey(memo json.RawMessage, key string) (json.RawMessage, bool) {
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

func lookupMemoBool(memo json.RawMessage, key string) bool {
	raw, ok := lookupMemoKey(memo, key)
	if !ok {
		return false
	}
	var b bool
	return json.Unmarshal(raw, &b) == nil && b
}
