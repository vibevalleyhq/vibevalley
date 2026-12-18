package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// RuntimeSpec is static single-source capability metadata for a built-in OAR runtime.
type RuntimeSpec struct {
	ID               string
	DisplayName      string
	Binary           string
	HasBinary        bool
	InProcess        bool
	ManualCompaction bool
	Capabilities     Capabilities
	RefusedOptions   []RefusableOption
}

var genericACPRefused = []RefusableOption{
	OptDisallowedTools,
	OptAllowedTools,
	OptAdditionalDirectories,
	OptOutputSchema,
	OptName,
	OptServiceTier,
	OptLaunchArgs,
	OptFork,
	OptEphemeral,
	OptUserConfiguration,
	OptEndTurnProcessesOnAbort,
}

var kimiCodebuddyRefused = []RefusableOption{
	OptSystemPrompt,
	OptAppendSystemPrompt,
	OptDisallowedTools,
	OptAllowedTools,
	OptAdditionalDirectories,
	OptOutputSchema,
	OptName,
	OptServiceTier,
	OptLaunchArgs,
	OptFork,
	OptEphemeral,
	OptUserConfiguration,
	OptEndTurnProcessesOnAbort,
}

// BuiltinRuntimeSpecs lists every built-in runtime's capabilities and refused options.
var BuiltinRuntimeSpecs = []RuntimeSpec{
	{
		ID:               "claude",
		DisplayName:      "Claude Code",
		Binary:           "claude",
		HasBinary:        true,
		InProcess:        false,
		ManualCompaction: true,
		Capabilities: Capabilities{
			Resume:             true,
			Steer:              true,
			Queue:              true,
			QueueDurable:       false,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          true,
			Attribution:        AttributionAttributed,
			Images:             true,
			FileChanges:        true,
			Usage:              true,
			ConfigOptions:      false,
		},
		RefusedOptions: []RefusableOption{OptName, OptLaunchArgs},
	},
	{
		ID:               "codex",
		DisplayName:      "Codex",
		Binary:           "codex",
		HasBinary:        true,
		InProcess:        false,
		ManualCompaction: true,
		Capabilities: Capabilities{
			Resume:             true,
			Steer:              true,
			Queue:              true,
			QueueDurable:       true,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          true,
			Attribution:        AttributionNested,
			Images:             true,
			FileChanges:        true,
			Usage:              true,
			ConfigOptions:      false,
		},
		RefusedOptions: []RefusableOption{
			OptAllowedTools,
			OptAdditionalDirectories,
			OptName,
			OptLaunchArgs,
			OptUserConfiguration,
		},
	},
	{
		ID:               "dsh",
		DisplayName:      "DeepSeek Harness",
		Binary:           "dsh",
		HasBinary:        true,
		InProcess:        false,
		ManualCompaction: false,
		Capabilities: Capabilities{
			Resume:             true,
			Steer:              false,
			Queue:              true,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          true,
			Attribution:        AttributionNested,
			Images:             true,
			Usage:              true,
			ConfigOptions:      true,
		},
		RefusedOptions: kimiCodebuddyRefused,
	},
	{
		ID:               "opencode",
		DisplayName:      "OpenCode (ACP)",
		Binary:           "opencode",
		HasBinary:        true,
		InProcess:        false,
		ManualCompaction: false,
		Capabilities: Capabilities{
			Resume:             true,
			Steer:              true,
			Queue:              true,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          true,
			Attribution:        AttributionNested,
			Images:             true,
			Usage:              true,
			ConfigOptions:      false,
		},
		RefusedOptions: []RefusableOption{
			OptDisallowedTools,
			OptAllowedTools,
			OptAdditionalDirectories,
			OptOutputSchema,
			OptName,
			OptServiceTier,
			OptLaunchArgs,
			OptEphemeral,
			OptUserConfiguration,
			OptEndTurnProcessesOnAbort,
		},
	},
	{
		ID:               "qwen",
		DisplayName:      "Qwen Code",
		Binary:           "qwen",
		HasBinary:        true,
		InProcess:        false,
		ManualCompaction: false,
		Capabilities: Capabilities{
			Resume:             true,
			Steer:              false,
			Queue:              true,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          true,
			Attribution:        AttributionAttributed,
			Images:             false,
			Usage:              true,
			ConfigOptions:      false,
		},
		RefusedOptions: []RefusableOption{
			OptEffort,
			OptName,
			OptServiceTier,
			OptOutputSchema,
			OptLaunchArgs,
			OptFork,
			OptEphemeral,
			OptUserConfiguration,
			OptEndTurnProcessesOnAbort,
		},
	},
	{
		ID:               "qoder",
		DisplayName:      "Qoder CLI",
		Binary:           "qoder",
		HasBinary:        true,
		InProcess:        false,
		ManualCompaction: true,
		Capabilities: Capabilities{
			Resume:             true,
			Steer:              false,
			Queue:              true,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          true,
			Attribution:        AttributionAttributed,
			Images:             true,
			Usage:              true,
			ConfigOptions:      false,
		},
		RefusedOptions: []RefusableOption{
			OptEffort,
			OptName,
			OptServiceTier,
			OptAdditionalDirectories,
			OptOutputSchema,
			OptLaunchArgs,
			OptFork,
			OptEphemeral,
			OptUserConfiguration,
			OptEndTurnProcessesOnAbort,
		},
	},
	{
		ID:               "codebuddy",
		DisplayName:      "CodeBuddy CLI",
		Binary:           "codebuddy",
		HasBinary:        true,
		InProcess:        false,
		ManualCompaction: false,
		Capabilities: Capabilities{
			Resume:             true,
			Steer:              false,
			Queue:              true,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          false,
			Attribution:        AttributionOpaque,
			Images:             true,
			Usage:              true,
			ConfigOptions:      false,
		},
		RefusedOptions: kimiCodebuddyRefused,
	},
	{
		ID:               "minimax-code",
		DisplayName:      "MiniMax Code",
		Binary:           "mcode",
		HasBinary:        true,
		InProcess:        false,
		ManualCompaction: false,
		Capabilities: Capabilities{
			Resume:             true,
			Steer:              false,
			Queue:              true,
			QueueDurable:       false,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          false,
			Attribution:        AttributionOpaque,
			Images:             true,
			Usage:              true,
			ConfigOptions:      true,
		},
		RefusedOptions: []RefusableOption{
			OptSystemPrompt,
			OptDisallowedTools,
			OptAllowedTools,
			OptAdditionalDirectories,
			OptOutputSchema,
			OptName,
			OptServiceTier,
			OptLaunchArgs,
			OptFork,
			OptEphemeral,
			OptUserConfiguration,
			OptEndTurnProcessesOnAbort,
		},
	},
	{
		ID:               "vivian",
		DisplayName:      "Vivian",
		Binary:           "",
		HasBinary:        false,
		InProcess:        true,
		ManualCompaction: true,
		Capabilities: Capabilities{
			Resume:             true,
			Steer:              true,
			Queue:              true,
			QueueDurable:       true,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          true,
			Attribution:        AttributionAttributed,
			Images:             true,
			FileChanges:        true,
			Usage:              true,
			ConfigOptions:      false,
		},
		RefusedOptions: nil,
	},
	{
		ID:               "grok",
		DisplayName:      "Grok CLI",
		Binary:           "grok",
		HasBinary:        true,
		InProcess:        false,
		ManualCompaction: false,
		Capabilities: Capabilities{
			Resume:             true,
			Steer:              true,
			Queue:              true,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          true,
			Attribution:        AttributionNested,
			Images:             true,
			Usage:              true,
			ConfigOptions:      false,
		},
		RefusedOptions: genericACPRefused,
	},
	{
		ID:               "kimi",
		DisplayName:      "Kimi CLI",
		Binary:           "kimi",
		HasBinary:        true,
		InProcess:        false,
		ManualCompaction: true,
		Capabilities: Capabilities{
			Resume:             true,
			Steer:              true,
			Queue:              true,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          true,
			Attribution:        AttributionAttributed,
			Images:             true,
			Usage:              true,
			ConfigOptions:      false,
		},
		RefusedOptions: []RefusableOption{
			OptSystemPrompt,
			OptDisallowedTools,
			OptAllowedTools,
			OptOutputSchema,
			OptName,
			OptServiceTier,
			OptFork,
			OptEphemeral,
			OptUserConfiguration,
			OptEndTurnProcessesOnAbort,
		},
	},
	{
		ID:               "antigravity",
		DisplayName:      "Antigravity CLI",
		Binary:           "agy",
		HasBinary:        true,
		InProcess:        false,
		ManualCompaction: false,
		Capabilities: Capabilities{
			Resume:             true,
			Steer:              true,
			Queue:              true,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          true,
			Attribution:        AttributionOpaque,
			Images:             true,
			FileChanges:        true,
			Usage:              true,
			ConfigOptions:      true,
		},
		RefusedOptions: []RefusableOption{
			OptSystemPrompt,
			OptDisallowedTools,
			OptAllowedTools,
			OptOutputSchema,
			OptName,
			OptServiceTier,
			OptLaunchArgs,
			OptFork,
			OptEphemeral,
			OptUserConfiguration,
			OptEndTurnProcessesOnAbort,
		},
	},
	{
		ID:               "pi",
		DisplayName:      "Pi",
		Binary:           "pi",
		HasBinary:        true,
		InProcess:        false,
		ManualCompaction: true,
		Capabilities: Capabilities{
			Resume:             true,
			Steer:              true,
			Queue:              true,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          false,
			Attribution:        AttributionNone,
			Images:             true,
			FileChanges:        true,
			Usage:              true,
			ConfigOptions:      true,
		},
		RefusedOptions: []RefusableOption{
			OptOutputSchema,
			OptServiceTier,
			OptFork,
			OptUserConfiguration,
		},
	},
}

// RuntimeTakesManualCompaction reports whether id (exact, without "acp:") takes manual compaction.
func RuntimeTakesManualCompaction(id string) bool {
	for i := range BuiltinRuntimeSpecs {
		if BuiltinRuntimeSpecs[i].ID == id && BuiltinRuntimeSpecs[i].ManualCompaction {
			return true
		}
	}
	return false
}

// LookupRuntimeSpec returns the built-in spec for id (stripping an optional "acp:" prefix).
func LookupRuntimeSpec(id string) (*RuntimeSpec, bool) {
	bare := strings.TrimPrefix(id, "acp:")
	for i := range BuiltinRuntimeSpecs {
		if BuiltinRuntimeSpecs[i].ID == bare {
			return &BuiltinRuntimeSpecs[i], true
		}
	}
	return nil, false
}

// RuntimeRefusedOptions returns the options refused by runtime.
func RuntimeRefusedOptions(runtime string) []RefusableOption {
	if spec, ok := LookupRuntimeSpec(runtime); ok {
		return spec.RefusedOptions
	}
	if strings.HasPrefix(runtime, "acp:") {
		return genericACPRefused
	}
	return nil
}

// ValidateFor refuses any option not supported by runtime.
func (o *SessionOptions) ValidateFor(runtime string) error {
	if o.Resume != nil && *o.Resume != "" && o.Fork != nil && strings.TrimSpace(o.Fork.SessionID) != "" {
		return UnsupportedError("fork", "cannot supply both resume and fork")
	}
	for _, opt := range RuntimeRefusedOptions(runtime) {
		if opt.Supplied(o) {
			name := opt.SnakeName()
			return UnsupportedError(name, runtime+" does not support "+name)
		}
	}
	return nil
}

// Prepare validates options for runtime and ensures Cwd is a valid directory.
func (o *SessionOptions) Prepare(runtime string) error {
	if err := o.ValidateFor(runtime); err != nil {
		return err
	}
	if o.Cwd == "" {
		wd, err := os.Getwd()
		if err != nil {
			return IoError(err.Error())
		}
		o.Cwd = wd
	}
	return CheckCwd(o.Cwd)
}

// RefuseByCapabilities enforces Resume and ModelSelection capabilities.
func RefuseByCapabilities(runtime string, caps Capabilities, opts *SessionOptions) error {
	if opts.Resume != nil && !caps.Resume {
		return UnsupportedError("resume", runtime+" cannot resume a session")
	}
	if opts.Fork != nil && strings.TrimSpace(opts.Fork.SessionID) != "" && !caps.Resume {
		return UnsupportedError("fork", runtime+" cannot fork a saved session")
	}
	if opts.Model != nil && !caps.ModelSelection {
		return UnsupportedError("model", runtime+" cannot select a model")
	}
	return nil
}

const (
	// HistoryLimit is how many events a session keeps in memory for EventsWithHistory.
	HistoryLimit = 10_000
	// RecordHistoryLimit is the cap on in-memory voyage records when no disk RecordTo file is attached.
	RecordHistoryLimit = 1_024
	// EventSubscriberCapacity is the bounded per-subscriber queue capacity for live Session.Events receivers.
	EventSubscriberCapacity = 4_096
	// RecordSubscriberCapacity is the bounded per-subscriber queue capacity for live Session.SubscribeRecords receivers.
	RecordSubscriberCapacity = 1_024
)

// Rejection codes carried at the front of RejectedError ("busy: a turn is running").
const (
	RejectionBusy           = "busy"
	RejectionNoActiveTurn   = "no_active_turn"
	RejectionDisposed       = "disposed"
	RejectionRuntimeExited  = "runtime_exited"
	RejectionUnknownRequest = "unknown_request"
	RejectionUnsupported    = "unsupported"
	RejectionRuntimeRefused = "runtime_refused"
)

// Rejected constructs a typed AgentError with RejectionKind and "<code>: <detail>".
func Rejected(code, detail string) *AgentError {
	return RejectedError(fmt.Sprintf("%s: %s", code, detail))
}

// OarObserver receives every event emitted by any SessionCore.
type OarObserver interface {
	OnEvent(sessionID string, event Event)
}

type observerHolder struct {
	obs OarObserver
}

var globalObserver atomic.Pointer[observerHolder]

// SetObserver installs or clears the process-wide OAR event observer.
func SetObserver(obs OarObserver) {
	if obs == nil {
		globalObserver.Store(nil)
		return
	}
	globalObserver.Store(&observerHolder{obs: obs})
}

// HasObserver reports whether a global OarObserver is currently installed.
func HasObserver() bool {
	h := globalObserver.Load()
	return h != nil && h.obs != nil
}

func notifyObserver(sessionID string, event Event) {
	if h := globalObserver.Load(); h != nil && h.obs != nil {
		h.obs.OnEvent(sessionID, event)
	}
}

type pendingReq struct {
	id   string
	path []string
}

// StatusFold derives SessionStatus from events, one at a time.
type StatusFold struct {
	turnActive          bool
	pendingPermissions  []pendingReq
	pendingInteractions []pendingReq
	question            bool
	failed              bool
	ended               bool
}

func NewStatusFold() *StatusFold {
	return &StatusFold{}
}

func (f *StatusFold) Apply(event *Event) SessionStatus {
	root := len(event.AgentPath) == 0
	switch event.Kind.Type {
	case EventTurnStarted:
		if root {
			f.turnActive = true
			f.question = false
			f.failed = false
			f.pendingPermissions = f.pendingPermissions[:0]
			f.pendingInteractions = f.pendingInteractions[:0]
		}
	case EventPermissionRequested, EventPlanProposed:
		f.pendingPermissions = append(f.pendingPermissions, pendingReq{
			id:   event.Kind.RequestID,
			path: append([]string(nil), event.AgentPath...),
		})
	case EventPermissionResolved:
		f.pendingPermissions = slices.DeleteFunc(f.pendingPermissions, func(r pendingReq) bool {
			return r.id == event.Kind.RequestID
		})
	case EventInteractionRequested:
		f.pendingInteractions = append(f.pendingInteractions, pendingReq{
			id:   event.Kind.RequestID,
			path: append([]string(nil), event.AgentPath...),
		})
	case EventInteractionResolved:
		f.pendingInteractions = slices.DeleteFunc(f.pendingInteractions, func(r pendingReq) bool {
			return r.id == event.Kind.RequestID
		})
	case EventQuestion:
		if root {
			f.question = true
		}
	case EventTurnFinished:
		if root {
			f.turnActive = false
			f.pendingPermissions = f.pendingPermissions[:0]
			f.pendingInteractions = f.pendingInteractions[:0]
			f.failed = event.Kind.Reason == StopError
		}
	case EventError:
		if root && !f.turnActive {
			f.failed = true
		}
	case EventSessionEnded:
		f.ended = true
	}
	return f.Status()
}

func (f *StatusFold) Status() SessionStatus {
	switch {
	case f.ended:
		if f.failed {
			return StatusFailed
		}
		return StatusEnded
	case len(f.pendingInteractions) > 0:
		return StatusWaitingReply
	case f.turnActive:
		if len(f.pendingPermissions) == 0 {
			return StatusRunning
		}
		return StatusWaitingPermission
	case f.failed:
		return StatusFailed
	case f.question:
		return StatusWaitingReply
	default:
		return StatusIdle
	}
}

func (f *StatusFold) TurnActive() bool {
	return f.turnActive
}

func (f *StatusFold) PendingPermissions() []string {
	out := make([]string, len(f.pendingPermissions))
	for i, r := range f.pendingPermissions {
		out[i] = r.id
	}
	return out
}

func (f *StatusFold) PendingInteractions() []string {
	out := make([]string, len(f.pendingInteractions))
	for i, r := range f.pendingInteractions {
		out[i] = r.id
	}
	return out
}

func (f *StatusFold) permissionPath(requestID string) ([]string, bool) {
	for _, r := range f.pendingPermissions {
		if r.id == requestID {
			return append([]string(nil), r.path...), true
		}
	}
	return nil, false
}

func (f *StatusFold) interactionPath(requestID string) ([]string, bool) {
	for _, r := range f.pendingInteractions {
		if r.id == requestID {
			return append([]string(nil), r.path...), true
		}
	}
	return nil, false
}

// DeriveStatus folds an entire event sequence into a SessionStatus.
func DeriveStatus(events []Event) SessionStatus {
	var fold StatusFold
	for i := range events {
		fold.Apply(&events[i])
	}
	return fold.Status()
}

// CompactionState is an explicit state machine eliminating illegal compaction combinations.
type CompactionState uint8

const (
	CompactionIdle CompactionState = iota
	CompactionAuto
	CompactionManual
)

func (c CompactionState) IsActive() bool { return c != CompactionIdle }
func (c CompactionState) IsManual() bool { return c == CompactionManual }

// SessionLifecycle holds orthogonal termination, disposal, and exit/error state.
type SessionLifecycle struct {
	Ended       bool
	Disposed    bool
	Unresumable bool
	LastError   *string
	ProcessExit *ProcessExitInfo
	ExitError   *string
}

type ProcessExitInfo struct {
	Code   int
	Signal string
}

func (l *SessionLifecycle) Rejection() *AgentError {
	if l.Disposed {
		return Rejected(RejectionDisposed, "the session was disposed")
	}
	if l.Ended {
		return Rejected(RejectionRuntimeExited, "the runtime process has exited")
	}
	return nil
}

func (l *SessionLifecycle) MarkDisposed() bool {
	if l.Disposed {
		return false
	}
	l.Disposed = true
	return true
}

// ringBuffer keeps at most cap items in FIFO order plus total pushed count.
type ringBuffer[T any] struct {
	cap   int
	items []T
	total uint64
}

func newRingBuffer[T any](cap int) ringBuffer[T] {
	return ringBuffer[T]{cap: cap}
}

func (r *ringBuffer[T]) push(item T) {
	r.total++
	if r.cap <= 0 {
		return
	}
	if len(r.items) >= r.cap {
		copy(r.items, r.items[1:])
		r.items[len(r.items)-1] = item
		return
	}
	r.items = append(r.items, item)
}

func (r *ringBuffer[T]) snapshot() []T {
	out := make([]T, len(r.items))
	copy(out, r.items)
	return out
}

// RecordState holds orthogonal voyage record persistence, live fan-out, and frame buffers.
type RecordState struct {
	Recorder          *Recorder
	RecordPath        string
	RecordBase        uint64
	NextRecordSeq     uint64
	RetainedBytes     uint64
	RecordHub         ringBuffer[VoyageRecord]
	Frames            map[uint64]*VoyageRecord
	RecordSubscribers []chan VoyageRecord
}

func newRecordState(recorder *Recorder) RecordState {
	var path string
	var base uint64
	if recorder != nil {
		path = recorder.Path()
		base = recorder.Base()
	}
	return RecordState{
		Recorder:   recorder,
		RecordPath: path,
		RecordBase: base,
		RecordHub:  newRingBuffer[VoyageRecord](RecordHistoryLimit),
		Frames:     map[uint64]*VoyageRecord{},
	}
}

// BillingState holds orthogonal token and context-window accounting for root and children.
type BillingState struct {
	Meter         Meter
	ChildMeters   map[string]*Meter
	LastUsage     *TokenTotals
	PreviousTurn  *TokenTotals
	RootUsageSeen bool
}

func newBillingState() BillingState {
	zero := TokenTotals{}
	return BillingState{
		ChildMeters:  map[string]*Meter{},
		PreviousTurn: &zero,
	}
}

// TraceContext holds orthogonal request/span/trace correlation identifiers.
type TraceContext struct {
	InputID        string
	SpanID         string
	SessionTraceID *string
	TraceID        *string
}

func (t *TraceContext) SetTurn(inputID, spanID string, traceID *string) {
	t.InputID = inputID
	t.SpanID = spanID
	t.TraceID = traceID
}

func (t *TraceContext) ClearTurn() {
	t.SpanID = ""
	t.TraceID = nil
}

func (t *TraceContext) EffectiveTraceID(explicit *string) *string {
	if id := NormalizeTraceID(explicit); id != nil {
		return id
	}
	if t.TraceID != nil {
		v := *t.TraceID
		return &v
	}
	if t.SessionTraceID != nil {
		v := *t.SessionTraceID
		return &v
	}
	return nil
}

// FrameGuard scopes a raw wire frame so native events emitted during its processing
// are coalesced into the same VoyageRecord and flushed on Close.
type FrameGuard struct {
	core  *SessionCore
	token uint64
}

func (g *FrameGuard) Emit(agentPath []string, kind EventKind) {
	if g != nil && g.core != nil {
		g.core.emitWithToken(g.token, agentPath, kind)
	}
}

func (g *FrameGuard) EmitRoot(kind EventKind) { g.Emit(nil, kind) }

func (g *FrameGuard) Close() {
	if g != nil && g.core != nil {
		g.core.mu.Lock()
		g.core.flushFrameLocked(g.token)
		g.core.mu.Unlock()
	}
}

// JSONRPCError represents a JSON-RPC 2.0 error object.
type JSONRPCError struct {
	Code    int64           `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *JSONRPCError) Error() string {
	return e.Format("rpc")
}

// Format renders a JSON-RPC error with a caller-supplied context prefix.
func (e *JSONRPCError) Format(contextStr string) string {
	if e == nil {
		return contextStr
	}
	if !isJSONNullOrEmpty(e.Data) {
		return fmt.Sprintf("%s: %s (%d): %s", contextStr, e.Message, e.Code, string(bytes.TrimSpace(e.Data)))
	}
	return fmt.Sprintf("%s: %s (%d)", contextStr, e.Message, e.Code)
}

// JSONRPCEnvelope is a decoded inbound JSON-RPC 2.0 message frame (request,
// notification, or response).
type JSONRPCEnvelope struct {
	JSONRPC string          `json:"jsonrpc,omitempty"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   json.RawMessage `json:"error,omitempty"`
}

// DecodeJSONRPCEnvelope decodes a raw JSON object into a JSONRPCEnvelope.
func DecodeJSONRPCEnvelope(raw []byte) (JSONRPCEnvelope, error) {
	var env JSONRPCEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return JSONRPCEnvelope{}, err
	}
	return env, nil
}

// HasID reports whether the envelope carries a non-null JSON-RPC id.
func (e JSONRPCEnvelope) HasID() bool {
	return !isJSONNullOrEmpty(e.ID)
}

// HasError reports whether the envelope carries a non-null JSON-RPC error field.
func (e JSONRPCEnvelope) HasError() bool {
	return !isJSONNullOrEmpty(e.Error)
}

// IsRequest reports whether the envelope is a server-to-client request (has method and id).
func (e JSONRPCEnvelope) IsRequest() bool {
	return e.Method != "" && e.HasID()
}

// IsNotification reports whether the envelope is a notification (has method, no id).
func (e JSONRPCEnvelope) IsNotification() bool {
	return e.Method != "" && !e.HasID()
}

// IsResponse reports whether the envelope is a response (no method, has id).
func (e JSONRPCEnvelope) IsResponse() bool {
	return e.Method == "" && e.HasID()
}

// ParamsOrNull returns Params if present or JSON "null" otherwise.
func (e JSONRPCEnvelope) ParamsOrNull() json.RawMessage {
	if len(e.Params) == 0 {
		return json.RawMessage("null")
	}
	return e.Params
}

// ResultOrNull returns Result if present or JSON "null" otherwise.
func (e JSONRPCEnvelope) ResultOrNull() json.RawMessage {
	if len(e.Result) == 0 {
		return json.RawMessage("null")
	}
	return e.Result
}

// DecodeError decodes e.Error into a *JSONRPCError, returning nil when no error
// is present. If e.Error is not a standard error object, its raw JSON is
// preserved in Message.
func (e JSONRPCEnvelope) DecodeError() *JSONRPCError {
	if !e.HasError() {
		return nil
	}
	var rpcErr JSONRPCError
	if json.Unmarshal(e.Error, &rpcErr) == nil && (rpcErr.Message != "" || rpcErr.Code != 0 || !isJSONNullOrEmpty(rpcErr.Data)) {
		return &rpcErr
	}
	if msg, ok := StrOf(e.Error, "message"); ok {
		return &JSONRPCError{Message: msg}
	}
	return &JSONRPCError{Message: string(bytes.TrimSpace(e.Error))}
}

// JSONRPCRequest is an outbound JSON-RPC 2.0 request frame.
type JSONRPCRequest struct {
	JSONRPC string `json:"jsonrpc,omitempty"`
	ID      uint64 `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

// JSONRPCNotification is an outbound JSON-RPC 2.0 notification frame.
type JSONRPCNotification struct {
	JSONRPC string `json:"jsonrpc,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

// JSONRPCResponse is an outbound JSON-RPC 2.0 response frame.
type JSONRPCResponse struct {
	JSONRPC string          `json:"jsonrpc,omitempty"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *JSONRPCError   `json:"error,omitempty"`
}

// CanonicalJSONRPCIDKey normalizes a raw JSON-RPC id (string or numeric) into a
// collision-free map key ("s:<string>" or "n:<number>"). Returns "" for null/empty.
func CanonicalJSONRPCIDKey(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var s string
	if json.Unmarshal(trimmed, &s) == nil {
		return "s:" + s
	}
	return "n:" + string(trimmed)
}

// NumericJSONRPCIDKey formats a uint64 request id using the same canonical key
// scheme as CanonicalJSONRPCIDKey.
func NumericJSONRPCIDKey(id uint64) string {
	return "n:" + strconv.FormatUint(id, 10)
}

func isJSONNullOrEmpty(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

// PendingRPCCalls correlates outbound numbered RPC requests with their response
// channels or asynchronous callbacks.
type PendingRPCCalls[K comparable, V any] struct {
	nextID    atomic.Uint64
	mu        sync.Mutex
	waiters   map[K]chan V
	callbacks map[K]func(V)
}

func NewPendingRPCCalls[K comparable, V any]() *PendingRPCCalls[K, V] {
	return &PendingRPCCalls[K, V]{
		waiters:   make(map[K]chan V),
		callbacks: make(map[K]func(V)),
	}
}

func (p *PendingRPCCalls[K, V]) NextSeq() uint64 {
	return p.nextID.Add(1)
}

// Register creates a buffered response channel and returns it plus a cleanup function.
func (p *PendingRPCCalls[K, V]) Register(key K) (<-chan V, func()) {
	ch := make(chan V, 1)
	p.mu.Lock()
	p.waiters[key] = ch
	p.mu.Unlock()
	cleanup := func() {
		p.mu.Lock()
		if cur, ok := p.waiters[key]; ok && cur == ch {
			delete(p.waiters, key)
		}
		p.mu.Unlock()
	}
	return ch, cleanup
}

// RegisterCallback registers an asynchronous completion callback for key and
// returns a cleanup function that removes it if not yet resolved.
func (p *PendingRPCCalls[K, V]) RegisterCallback(key K, fn func(V)) func() {
	p.mu.Lock()
	p.callbacks[key] = fn
	p.mu.Unlock()
	return func() {
		p.mu.Lock()
		delete(p.callbacks, key)
		p.mu.Unlock()
	}
}

// Resolve delivers value to the registered callback or waiter channel for key.
func (p *PendingRPCCalls[K, V]) Resolve(key K, value V) bool {
	p.mu.Lock()
	if cb, ok := p.callbacks[key]; ok {
		delete(p.callbacks, key)
		p.mu.Unlock()
		if cb != nil {
			cb(value)
		}
		return true
	}
	ch, ok := p.waiters[key]
	if ok {
		delete(p.waiters, key)
	}
	p.mu.Unlock()
	if !ok {
		return false
	}
	select {
	case ch <- value:
	default:
	}
	return true
}

// ResolveAllWith resolves all pending waiter channels with values built by
// makeValue and clears any registered async callbacks.
func (p *PendingRPCCalls[K, V]) ResolveAllWith(makeValue func(K) V) int {
	p.mu.Lock()
	all := p.waiters
	p.waiters = make(map[K]chan V)
	clear(p.callbacks)
	p.mu.Unlock()
	for k, ch := range all {
		select {
		case ch <- makeValue(k):
		default:
		}
	}
	return len(all)
}
