package oar

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"time"

	"vibevalley.dev/vibevalley/pkg/oar/core"
	"vibevalley.dev/vibevalley/pkg/oar/mcp"
)

// Type aliases re-exporting kit/oar/core directly in package oar with identical type identity.
type (
	ErrorKind               = core.ErrorKind
	AgentError              = core.AgentError
	InstallationKind        = core.InstallationKind
	Installation            = core.Installation
	ErrorCode               = core.ErrorCode
	Capabilities            = core.Capabilities
	ModelInfo               = core.ModelInfo
	PermissionMode          = core.PermissionMode
	RemoteDispatchMeta      = core.RemoteDispatchMeta
	EnvVar                  = core.EnvVar
	SessionOptions          = core.SessionOptions
	TurnOptions             = core.TurnOptions
	RefusableOption         = core.RefusableOption
	UsageWindow             = core.UsageWindow
	AccountUsageKind        = core.AccountUsageKind
	AccountUsage            = core.AccountUsage
	McpServerKind           = core.McpServerKind
	McpServer               = core.McpServer
	ContentBlockKind        = core.ContentBlockKind
	LineRange               = core.LineRange
	ContentBlock            = core.ContentBlock
	FileChangeKind          = core.FileChangeKind
	StopReason              = core.StopReason
	Usage                   = core.Usage
	PermissionDecisionKind  = core.PermissionDecisionKind
	PermissionDecision      = core.PermissionDecision
	InteractionOption       = core.InteractionOption
	InteractionDecisionKind = core.InteractionDecisionKind
	InteractionDecision     = core.InteractionDecision
	ImageData               = core.ImageData
	SlashCommand            = core.SlashCommand
	SubagentStatus          = core.SubagentStatus
	SubagentPlanStatus      = core.SubagentPlanStatus
	SubagentPlanStep        = core.SubagentPlanStep
	SubagentSnapshot        = core.SubagentSnapshot
	SwarmMemberState        = core.SwarmMemberState
	SwarmMember             = core.SwarmMember
	SwarmPlanThread         = core.SwarmPlanThread
	SwarmPlan               = core.SwarmPlan
	SwarmMessage            = core.SwarmMessage
	SwarmSnapshot           = core.SwarmSnapshot
	ChildToolCall           = core.ChildToolCall
	ChildTranscriptStep     = core.ChildTranscriptStep
	ToolAction              = core.ToolAction
	EventType               = core.EventType
	Event                   = core.Event
	EventKind               = core.EventKind
	SessionStatus           = core.SessionStatus
	ControlAction           = core.ControlAction
	ControlStatus           = core.ControlStatus
	ControlOutcome          = core.ControlOutcome
	RuntimeSpec             = core.RuntimeSpec
	TokenTotals             = core.TokenTotals
	Meter                   = core.Meter
	Frames                  = core.Frames
	VoyageHeader            = core.VoyageHeader
	VoyageKind              = core.VoyageKind
	VoyageRecord            = core.VoyageRecord
	VoyageWriter            = core.VoyageWriter
	VoyageReader            = core.VoyageReader
	RecordHeader            = core.RecordHeader
	RecordFile              = core.RecordFile
	Recorder                = core.Recorder
	OarObserver             = core.OarObserver
	StatusFold              = core.StatusFold
	CompactionState         = core.CompactionState
	SessionLifecycle        = core.SessionLifecycle
	ProcessExitInfo         = core.ProcessExitInfo
	RecordState             = core.RecordState
	BillingState            = core.BillingState
	TraceContext            = core.TraceContext
	CoreState               = core.CoreState
	SessionCore             = core.SessionCore
	FrameGuard              = core.FrameGuard
	Driver                  = core.Driver
	BaseDriver              = core.BaseDriver
	CoreSession             = core.CoreSession
	Session                 = core.Session
	Runtime                 = core.Runtime
	CommandOutput           = core.CommandOutput
	WireTraceEntry          = core.WireTraceEntry
	WireTraceSnapshot       = core.WireTraceSnapshot
	LineChild               = core.LineChild
	SpawnSpec               = core.SpawnSpec
	ChildProcess            = core.ChildProcess
	AbortWatchdog           = core.AbortWatchdog
	LoginCheck              = core.LoginCheck
	LoginStatus             = core.LoginStatus
)

// Constants re-exported from kit/oar/core.
const (
	ErrUnknownRuntime = core.ErrUnknownRuntime
	ErrNotAvailable   = core.ErrNotAvailable
	ErrUnsupported    = core.ErrUnsupported
	ErrRejected       = core.ErrRejected
	ErrIo             = core.ErrIo
	ErrProtocol       = core.ErrProtocol

	InstallAvailable     = core.InstallAvailable
	InstallNotInstalled  = core.InstallNotInstalled
	InstallLoginRequired = core.InstallLoginRequired
	InstallMissingApiKey = core.InstallMissingApiKey
	InstallUnusable      = core.InstallUnusable

	ErrorCodeMissingApiKey = core.ErrorCodeMissingApiKey

	PermissionAsk         = core.PermissionAsk
	PermissionAcceptEdits = core.PermissionAcceptEdits
	PermissionBypass      = core.PermissionBypass
	PermissionPlan        = core.PermissionPlan

	OptSystemPrompt          = core.OptSystemPrompt
	OptAppendSystemPrompt    = core.OptAppendSystemPrompt
	OptEffort                = core.OptEffort
	OptDisallowedTools       = core.OptDisallowedTools
	OptAllowedTools          = core.OptAllowedTools
	OptName                  = core.OptName
	OptServiceTier           = core.OptServiceTier
	OptAdditionalDirectories = core.OptAdditionalDirectories
	OptOutputSchema          = core.OptOutputSchema
	OptLaunchArgs            = core.OptLaunchArgs

	AccountUsageAvailable      = core.AccountUsageAvailable
	AccountUsageReauthRequired = core.AccountUsageReauthRequired
	AccountUsageUnsupported    = core.AccountUsageUnsupported

	McpServerStdio = core.McpServerStdio
	McpServerHttp  = core.McpServerHttp

	ContentText  = core.ContentText
	ContentFile  = core.ContentFile
	ContentImage = core.ContentImage

	FileCreated  = core.FileCreated
	FileModified = core.FileModified
	FileDeleted  = core.FileDeleted

	StopCompleted = core.StopCompleted
	StopAborted   = core.StopAborted
	StopMaxTurns  = core.StopMaxTurns
	StopError     = core.StopError

	DecisionAllowOnce   = core.DecisionAllowOnce
	DecisionAllowAlways = core.DecisionAllowAlways
	DecisionDeny        = core.DecisionDeny

	InteractionSelect     = core.InteractionSelect
	InteractionSelectMany = core.InteractionSelectMany
	InteractionCustom     = core.InteractionCustom
	InteractionCancel     = core.InteractionCancel

	SubagentPendingInit = core.SubagentPendingInit
	SubagentRunning     = core.SubagentRunning
	SubagentInterrupted = core.SubagentInterrupted
	SubagentCompleted   = core.SubagentCompleted
	SubagentErrored     = core.SubagentErrored
	SubagentShutdown    = core.SubagentShutdown
	SubagentNotFound    = core.SubagentNotFound

	SubagentPlanPending    = core.SubagentPlanPending
	SubagentPlanInProgress = core.SubagentPlanInProgress
	SubagentPlanCompleted  = core.SubagentPlanCompleted

	SwarmWorking = core.SwarmWorking
	SwarmWaiting = core.SwarmWaiting
	SwarmStopped = core.SwarmStopped
	SwarmKilled  = core.SwarmKilled

	ToolActionRunCommand = core.ToolActionRunCommand
	ToolActionReadFile   = core.ToolActionReadFile
	ToolActionEditFile   = core.ToolActionEditFile
	ToolActionSearch     = core.ToolActionSearch
	ToolActionWeb        = core.ToolActionWeb
	ToolActionMcp        = core.ToolActionMcp
	ToolActionWait       = core.ToolActionWait
	ToolActionOther      = core.ToolActionOther

	EventSessionStarted        = core.EventSessionStarted
	EventTurnStarted           = core.EventTurnStarted
	EventTextDelta             = core.EventTextDelta
	EventThinkingDelta         = core.EventThinkingDelta
	EventToolCallStarted       = core.EventToolCallStarted
	EventToolCallFinished      = core.EventToolCallFinished
	EventSubagentSpawned       = core.EventSubagentSpawned
	EventSubagentWait          = core.EventSubagentWait
	EventSubagentMessage       = core.EventSubagentMessage
	EventSubagentPlanUpdated   = core.EventSubagentPlanUpdated
	EventSubagentStatusChanged = core.EventSubagentStatusChanged
	EventFileChanged           = core.EventFileChanged
	EventPermissionRequested   = core.EventPermissionRequested
	EventPermissionResolved    = core.EventPermissionResolved
	EventInteractionRequested  = core.EventInteractionRequested
	EventInteractionResolved   = core.EventInteractionResolved
	EventQuestion              = core.EventQuestion
	EventPlanProposed          = core.EventPlanProposed
	EventPermissionModeChanged = core.EventPermissionModeChanged
	EventCommandsAvailable     = core.EventCommandsAvailable
	EventToolImages            = core.EventToolImages
	EventHookNotice            = core.EventHookNotice
	EventContextCompacted      = core.EventContextCompacted
	EventTurnFinished          = core.EventTurnFinished
	EventError                 = core.EventError
	EventSessionEnded          = core.EventSessionEnded

	StatusIdle              = core.StatusIdle
	StatusRunning           = core.StatusRunning
	StatusWaitingPermission = core.StatusWaitingPermission
	StatusWaitingReply      = core.StatusWaitingReply
	StatusEnded             = core.StatusEnded
	StatusFailed            = core.StatusFailed

	ActionPrompt   = core.ActionPrompt
	ActionSteer    = core.ActionSteer
	ActionQueue    = core.ActionQueue
	ActionWithdraw = core.ActionWithdraw
	ActionAbort    = core.ActionAbort
	ActionCompact  = core.ActionCompact
	ActionStopTask = core.ActionStopTask

	ControlAccepted    = core.ControlAccepted
	ControlRejected    = core.ControlRejected
	ControlUnsupported = core.ControlUnsupported
	ControlNotRunning  = core.ControlNotRunning

	HistoryLimit             = core.HistoryLimit
	RecordHistoryLimit       = core.RecordHistoryLimit
	EventSubscriberCapacity  = core.EventSubscriberCapacity
	RecordSubscriberCapacity = core.RecordSubscriberCapacity

	RejectionBusy           = core.RejectionBusy
	RejectionNoActiveTurn   = core.RejectionNoActiveTurn
	RejectionDisposed       = core.RejectionDisposed
	RejectionRuntimeExited  = core.RejectionRuntimeExited
	RejectionUnknownRequest = core.RejectionUnknownRequest
	RejectionUnsupported    = core.RejectionUnsupported
	RejectionRuntimeRefused = core.RejectionRuntimeRefused

	CompactionIdle   = core.CompactionIdle
	CompactionAuto   = core.CompactionAuto
	CompactionManual = core.CompactionManual

	VoyageFormat  = core.VoyageFormat
	VoyageFrame   = core.VoyageFrame
	VoyageControl = core.VoyageControl
	VoyageMarker  = core.VoyageMarker

	LoginSignedIn  = core.LoginSignedIn
	LoginSignedOut = core.LoginSignedOut
	LoginUnknown   = core.LoginUnknown
)

// Rejection groups all rejection code constants for parity with Rust `rejection::*`.
var Rejection = struct {
	Busy           string
	NoActiveTurn   string
	Disposed       string
	RuntimeExited  string
	UnknownRequest string
	Unsupported    string
	RuntimeRefused string
}{
	Busy:           core.RejectionBusy,
	NoActiveTurn:   core.RejectionNoActiveTurn,
	Disposed:       core.RejectionDisposed,
	RuntimeExited:  core.RejectionRuntimeExited,
	UnknownRequest: core.RejectionUnknownRequest,
	Unsupported:    core.RejectionUnsupported,
	RuntimeRefused: core.RejectionRuntimeRefused,
}

// BuiltinRuntimeSpecs exposes all built-in runtime specifications.
var BuiltinRuntimeSpecs = core.BuiltinRuntimeSpecs

// Constructors and helper functions re-exported from kit/oar/core.
func UnknownRuntimeError(id string) *AgentError { return core.UnknownRuntimeError(id) }
func NotAvailableError(msg string) *AgentError  { return core.NotAvailableError(msg) }
func UnsupportedError(option, reason string) *AgentError {
	return core.UnsupportedError(option, reason)
}
func RejectedError(reason string) *AgentError       { return core.RejectedError(reason) }
func IoError(msg string) *AgentError                { return core.IoError(msg) }
func ProtocolError(msg string) *AgentError          { return core.ProtocolError(msg) }
func RejectionCodeOf(err error) (string, bool)      { return core.RejectionCodeOf(err) }
func Rejected(code, detail string) *AgentError      { return core.Rejected(code, detail) }
func NewModelInfo(id, displayName string) ModelInfo { return core.NewModelInfo(id, displayName) }
func NewStdioMcpServer(name, command string, args []string, env []EnvVar, cwd *string) McpServer {
	return core.NewStdioMcpServer(name, command, args, env, cwd)
}
func NewHttpMcpServer(name, url string, headers []EnvVar) McpServer {
	return core.NewHttpMcpServer(name, url, headers)
}
func McpServerFromConfig(cfg *mcp.McpServerConfig) McpServer { return core.McpServerFromConfig(cfg) }
func McpConfig(servers []McpServer) json.RawMessage          { return core.McpConfig(servers) }
func TextBlock(text string) ContentBlock                     { return core.TextBlock(text) }
func FileBlock(path string, lines *LineRange) ContentBlock   { return core.FileBlock(path, lines) }
func ImageBlock(path string) ContentBlock                    { return core.ImageBlock(path) }
func AllowOnce() PermissionDecision                          { return core.AllowOnce() }
func AllowAlways() PermissionDecision                        { return core.AllowAlways() }
func Deny(message *string) PermissionDecision                { return core.Deny(message) }
func ClassifyToolAction(name string, input json.RawMessage) ToolAction {
	return core.ClassifyToolAction(name, input)
}
func RuntimeTakesManualCompaction(id string) bool      { return core.RuntimeTakesManualCompaction(id) }
func LookupRuntimeSpec(id string) (*RuntimeSpec, bool) { return core.LookupRuntimeSpec(id) }
func RuntimeRefusedOptions(runtime string) []RefusableOption {
	return core.RuntimeRefusedOptions(runtime)
}
func FindRuntime(runtimes []Runtime, id string) Runtime { return core.FindRuntime(runtimes, id) }
func SetObserver(obs OarObserver)                       { core.SetObserver(obs) }
func HasObserver() bool                                 { return core.HasObserver() }
func NewStatusFold() *StatusFold                        { return core.NewStatusFold() }
func DeriveStatus(events []Event) SessionStatus         { return core.DeriveStatus(events) }
func NewSessionCore(runtimeID, sessionID string, recorder *Recorder) *SessionCore {
	return core.NewSessionCore(runtimeID, sessionID, recorder)
}
func NewCoreSession(sc *SessionCore, driver Driver, caps Capabilities) *CoreSession {
	return core.NewCoreSession(sc, driver, caps)
}
func RenderText(content []ContentBlock) string  { return core.RenderText(content) }
func CheckCwd(cwd string) error                 { return core.CheckCwd(cwd) }
func SetBinary(command, path string)            { core.SetBinary(command, path) }
func FindBinary(name string) (string, bool)     { return core.FindBinary(name) }
func RequireBinary(name string) (string, error) { return core.RequireBinary(name) }
func SpawnInProcessGroup(cmd *exec.Cmd) error   { return core.SpawnInProcessGroup(cmd) }
func ReapProcessGroup(ctx context.Context, cmd *exec.Cmd, waitDone <-chan *os.ProcessState, pid int, grace time.Duration) *os.ProcessState {
	return core.ReapProcessGroup(ctx, cmd, waitDone, pid, grace)
}
func ReapOrphanProcessGroup(ctx context.Context, pgid uint32, grace time.Duration) bool {
	return core.ReapOrphanProcessGroup(ctx, pgid, grace)
}
func RunOutputWithTimeout(ctx context.Context, cmd *exec.Cmd, timeout time.Duration, maxBytes int) (*CommandOutput, error) {
	return core.RunOutputWithTimeout(ctx, cmd, timeout, maxBytes)
}
func RecentWireTraces() []WireTraceSnapshot { return core.RecentWireTraces() }
func NowMs() uint64                         { return core.NowMs() }
func NewVoyageHeader(runtime, id string, createdAt uint64) VoyageHeader {
	return core.NewVoyageHeader(runtime, id, createdAt)
}
func NewVoyageRecord(kind VoyageKind, sessionID string, at uint64) VoyageRecord {
	return core.NewVoyageRecord(kind, sessionID, at)
}
func VoyageRecordFromEvent(sessionID string, event *Event) VoyageRecord {
	return core.VoyageRecordFromEvent(sessionID, event)
}
func OpenRecordFile(path string) (*RecordFile, error) { return core.OpenRecordFile(path) }
func StartRecorder(file *RecordFile, runtime, sessionID, cwd string, model *string) *Recorder {
	return core.StartRecorder(file, runtime, sessionID, cwd, model)
}
func ReadRecordWithHeader(path string) (*RecordHeader, []Event, error) {
	return core.ReadRecordWithHeader(path)
}
func ReadRecord(path string) ([]Event, error) { return core.ReadRecord(path) }
func NormalizeTraceID(traceID *string) *string {
	return core.NormalizeTraceID(traceID)
}
func NewVoyageWriter(out io.Writer, header VoyageHeader) (*VoyageWriter, error) {
	return core.NewVoyageWriter(out, header)
}
func NewVoyageReader(r io.Reader) (*VoyageReader, error) {
	return core.NewVoyageReader(r)
}
func ParseTokenTotals(raw json.RawMessage) (TokenTotals, bool) {
	return core.ParseTokenTotals(raw)
}
func ParseAntigravityTokenTotals(raw json.RawMessage) (TokenTotals, bool) {
	return core.ParseAntigravityTokenTotals(raw)
}
func ClassifyFailure(reason string) string {
	return core.ClassifyFailure(reason)
}
