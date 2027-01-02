package agent

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"
	"vibevalley.dev/vibevalley/internal/agent/machine"
	"vibevalley.dev/vibevalley/internal/agent/pool"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/agent"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
	"vibevalley.dev/vibevalley/pkg/agent/plugin"
	"vibevalley.dev/vibevalley/pkg/agent/tools"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/oar"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
	oarmcp "vibevalley.dev/vibevalley/pkg/oar/mcp"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

// Options configures OpenBridge.
type Options struct {
	// Home is the server home directory used when Store is nil.
	Home string
	// Store optionally supplies an already-open store.Store. When non-nil,
	// Bridge shares its SQL pool and does not close Store on Bridge.Close.
	Store *store.Store
	// Clock supplies wall timestamps (defaults to kitcore.SystemClock).
	Clock kitcore.Clock
	// Tasks optionally supplies a parent TaskGroup. When nil, Bridge creates
	// and shuts down its own TaskGroup.
	Tasks *kitcore.TaskGroup
	// ServerVersion is reported in MachineHelloAck frames.
	ServerVersion string
	// FakeMode registers deterministic ScriptedRuntime drivers ("scripted", "fake")
	// for offline/integration testing.
	FakeMode bool
	// ScriptedScript optionally overrides the default Script used by ScriptedRuntime
	// when FakeMode is true (defaults to oar.EchoScript()).
	ScriptedScript *oar.Script
	// ChatRouting optionally supplies live multi-provider routing and model discovery for Vivian.
	ChatRouting *agent.ChatRouting
	// SearchResolver optionally overrides Vivian's web search settings resolver (settings > env).
	SearchResolver tools.SearchResolver
	// Locale controls localized preset/support text in ProbeAllRuntimes (default "zh").
	Locale string
	// AttachmentReader optionally serves MachineAttachmentFetch requests over Machine WS.
	AttachmentReader func(ctx context.Context, id string) (mime string, data []byte, apiErr *protocol.ApiError)
	// OnMachineChange optionally receives live machine upserts/removals for StateFeed mirroring.
	OnMachineChange func(m protocol.Machine, removed bool)
	// Gateway optionally binds the 2-tool progressive Vivian plugin + native tool
	// GatewayExtension onto the in-process Vivian Harness.
	Gateway *plugin.GatewayExtension
	// MCPServerProvider optionally returns the VibeValley Streamable HTTP MCP server
	// spec (with per-session bearer token) injected into external OAR agent sessions
	// (Claude Code, Codex, Pi, Antigravity, etc.).
	MCPServerProvider func(sessionID, runtimeID string) *oarcore.McpServer
	// MCPServerForBot optionally returns a VibeValley MCP server spec bound to an explicit botID
	// (used for specialist Crew child sessions).
	MCPServerForBot func(tokenKey, runtimeID, botID string) *oarcore.McpServer
	// OnSessionClosed is optionally invoked whenever a live session is evicted, closed, or ends.
	OnSessionClosed func(sessionID string)
	// OnSessionPrefixClosed is optionally invoked to revoke all child tokens matching a key prefix.
	OnSessionPrefixClosed func(prefix string)
}

// Bridge integrates OAR runtimes, the built-in durable Vivian agent runtime,
// SQLite durable storage, remote MachineBus WebSockets, and Chinese GSE
// memory recall for M3 Server.
type Bridge struct {
	Registry        *oar.Registry
	Store           *store.Store
	DurableStore    *durable.Store
	Execution       *agent.SharedExecution
	Machines        *machine.Service
	MachineRegistry *pool.MachineRegistry

	vivian      *agent.VibeValleyRuntime
	chatRouting *agent.ChatRouting
	gateway     *plugin.GatewayExtension
	clock       kitcore.Clock
	tasks       *kitcore.TaskGroup
	ownsTasks   bool
	ownsStore   bool
	fakeMode    bool
	locale      string
	closeOnce   sync.Once

	mcpProvMu             sync.RWMutex
	mcpServerProvider     func(sessionID, runtimeID string) *oarcore.McpServer
	mcpServerForBot       func(tokenKey, runtimeID, botID string) *oarcore.McpServer
	onSessionClosed       func(sessionID string)
	onSessionPrefixClosed func(prefix string)

	liveMu                 sync.Mutex
	liveSessions           map[string]*managedLiveSession
	alwaysAllowedMu        sync.Mutex
	sessionAllowAlways     map[string]map[string]bool
	runtimeConvMu          sync.RWMutex
	runtimeConvToSessionID map[string]string
	crewMu           sync.Mutex
	sessionCrews     map[string]*oar.MCPHandler
	onCrewChange     func(sessionID string)
	onIdleCrewReport func(sessionID string, reports []sessionmodel.SubagentReport)
	homeDir          string
	loginMu          sync.Mutex
	loginFlows       map[string]*runtimeLoginFlow
	registryMu       sync.RWMutex
	probeMu          sync.RWMutex
	liveProbes       map[string]cachedRuntimeProbe
	modelsCache      map[string][]protocol.ModelEntry
	diskProbeCache   map[string]persistedRuntimeProbe
	credentialGen    atomic.Uint64

	egressMu            sync.Mutex
	egressCheckedAt     time.Time
	egressCountry       string
	egressWait          chan struct{}
	DetectEgressCountry func(ctx context.Context) string
}

// BotSessionSpec configures opening, reusing, or in-place rebinding a canonical
// Bot-bound session (`owner_type` = "channel" or "issue").
type BotSessionSpec struct {
	ExistingSessionID string
	Subject           protocol.SessionSubject
	Title             string
	RepoName          string
	Cwd               string
	MachineID         string
	Agent             protocol.Agent
	PermissionMode    protocol.SessionPermissionMode
}

// ChannelTurnCallbacks optionally observes live events during a channel turn.
type ChannelTurnCallbacks struct {
	OnPermissionRequest func(req protocol.SessionPermissionRequest)
}

// ScriptedRuntimePort implements RuntimePort for deterministic offline FakeMode and tests.
// When an optional backing *Bridge is supplied, non-turn infrastructure (Crew delegation,
// MachineService registry & bash execution, child transcripts) delegates to the bridge,
// while session turns, runtime probes, and lifecycle calls stay deterministic and offline.
type ScriptedRuntimePort struct {
	replyFn func(prompt string) string
	version string
	bridge  *Bridge
}

// LiveAttachment carries a local file or image attachment forwarded to a live OAR turn.
type LiveAttachment struct {
	Path     string
	MimeType string
}

// LiveSessionOpen carries resolved workspace options for opening a live OAR session.
type LiveSessionOpen struct {
	SessionID             string
	MachineID             string
	RuntimeID             string
	Cwd                   string
	Model                 *string
	Effort                *string
	PermissionMode        protocol.SessionPermissionMode
	UserQuestions         *bool
	BinPath               *string
	Env                   map[string]string
	Resume                *string
	AppendSystemPrompt    *string
	HandoffContext        func() string
	AdditionalDirectories []string
	McpServers            []protocol.MCPServer
	AllowedRules          []string
}

// LiveTurnRequest executes one user prompt turn on a persistent live OAR session.
type LiveTurnRequest struct {
	Open        LiveSessionOpen
	RunID       string
	Prompt      string
	Attachments []LiveAttachment
}

// LiveTurnSink receives incremental streaming events from a live OAR session turn.
type LiveTurnSink struct {
	OnResumeID           func(resumeID *string)
	OnSessionTitle       func(title string)
	OnThinkingDelta      func(delta string)
	OnTextDelta          func(delta string)
	OnToolCallStart      func(callID, name string, input json.RawMessage)
	OnToolCallEnd        func(callID, name string, ok bool, output string)
	OnPermissionRequest   func(req protocol.SessionPermissionRequest)
	OnPermissionResolved  func(requestID string, decision protocol.SessionPermissionDecision, message *string)
	OnInteractionRequest  func(req protocol.SessionInteractionRequest)
	OnInteractionResolved func(requestID string, accepted bool, choice *string)
	OnPlanProposed        func(requestID, plan string)
	OnContextCompacted   func(summary string)
	OnSubagentActivity   func(act sessionmodel.SubagentActivity)
	OnUsage              func(tokens protocol.EventTokens)
	OnError              func(message string)
	OnTurnFinished       func(outcome protocol.Outcome, reason string)
}

// RuntimePort is the single unified runtime boundary used by agent.Service for both
// live OAR runtimes (*Bridge) and deterministic offline fakes (*ScriptedRuntimePort).
type RuntimePort interface {
	IsFake() bool
	NormalizeRuntimeID(id string) string
	CachedRuntimeInfo(id string, settings protocol.RuntimeSettings) (protocol.RuntimeInfo, bool)
	SetCachedProbe(id string, info protocol.RuntimeInfo)
	InvalidateRuntimeProbe(id string)
	BumpCredentialGen() uint64
	ProbeRuntime(ctx context.Context, id string, settings protocol.RuntimeSettings, includeModels bool) (protocol.RuntimeInfo, bool)
	ProbeAllRuntimes(ctx context.Context, settings map[string]protocol.RuntimeSettings) map[string]protocol.RuntimeInfo
	OpenSession(ctx context.Context, req LiveSessionOpen) error
	HasActiveTurn(sessionID string) bool
	SendTurn(ctx context.Context, req LiveTurnRequest, sink LiveTurnSink) error
	SteerSession(ctx context.Context, sessionID, text string) (bool, error)
	StopSession(ctx context.Context, sessionID string) error
	CloseSession(ctx context.Context, sessionID string) error
	RespondPermission(ctx context.Context, sessionID, requestID string, decision protocol.SessionPermissionDecision, message *string) error
	RespondInteraction(ctx context.Context, sessionID, requestID string, cancelled bool, answers map[string]protocol.SessionQuestionItemAnswer) error
	EvictIdleSession(sessionID string)
	SetConfig(ctx context.Context, sessionID string, model, effort *string, mode *protocol.SessionPermissionMode, userQuestions *bool) error
	CompactSession(ctx context.Context, sessionID string) (string, error)
	ReadChildTranscript(sessionID, conversationID string, limit int) []protocol.SessionChildStep
	InstallRuntime(ctx context.Context, id string, settings protocol.RuntimeSettings) protocol.RuntimeInstallResult
	UpgradeRuntime(ctx context.Context, id string, settings protocol.RuntimeSettings) protocol.RuntimeUpgradeResult
	AuthLoginRuntime(ctx context.Context, req protocol.RuntimeAuthLoginInput, settings protocol.RuntimeSettings, onSettled func(normID string, loggedIn bool)) protocol.RuntimeAuthLoginResult
	AuthLogoutRuntime(ctx context.Context, id string, settings protocol.RuntimeSettings) protocol.RuntimeAuthLogoutResult
	SetCrewHooks(onCrewChange func(sessionID string), onIdleReport func(sessionID string, reports []sessionmodel.SubagentReport))
	CrewMcpToolDefs() []oarmcp.ToolDef
	CallCrewMcpTool(ctx context.Context, sessionID, fallbackCwd, toolName string, args json.RawMessage) (oarmcp.ToolCallResult, *oarmcp.RpcError)
	CrewSpawnResolved(ctx context.Context, sessionID, fallbackCwd string, opts oar.SpawnOptions, botID string, waitForFirst bool) (oarmcp.ToolCallResult, *oarmcp.RpcError)
	CrewSnapshot(sessionID string) *protocol.SessionCrewSnapshot
	CrewSend(ctx context.Context, sessionID, memberID, message string, mode *sessionmodel.CrewDeliveryMode) (protocol.SessionCrewSendResult, error)
	CrewStop(ctx context.Context, sessionID, memberID string, closeMember bool) (protocol.SessionCrewStopResult, error)
	ProtocolMachines() []protocol.Machine
	ExecMachine(ctx context.Context, machineID string, req protocol.MachineExecInput) (protocol.MachineExecResult, *protocol.ApiError)
}

// Deps declares the explicit, immutable dependencies of the Agent service.
type Deps struct {
	SessionRepo        *store.SessionRepo
	BotRepo            *store.BotRepo
	InboxRepo          *store.InboxRepo
	MemoryRepo         *store.MemoryRepo
	KVRepo             *store.KVRepo
	StorageRepo        *store.StorageRepo
	ReadAttachment     func(ctx context.Context, id string) ([]byte, bool, error)
	DefaultMCPPort     uint16
	MCPAuthHeader      func(home string) string
	InteractivePrompt  string
	Clock              kitcore.Clock
	Home               string
	Version            string
	Tasks              *kitcore.TaskGroup
	BumpDomain         func(...protocol.DomainStampKind)
	MarkDirty          func(protocol.SliceMask)
	NotifySessionEvent func(sessionID string)
	Runtime            RuntimePort
	MCPURL             func() string
	ActorKindOf        func(context.Context) protocol.ActorKind
}

// Service owns agent profiles, templates, skills, runtimes, host MCP config,
// SQL-backed memories, SQL-backed sessions/events, approvals, and evals.
type Service struct {
	mu                sync.Mutex
	sessionRepo       *store.SessionRepo
	botRepo           *store.BotRepo
	inboxRepo         *store.InboxRepo
	memoryRepo        *store.MemoryRepo
	kvRepo            *store.KVRepo
	storageRepo       *store.StorageRepo
	readAttachment    func(ctx context.Context, id string) ([]byte, bool, error)
	defaultMCPPortVal uint16
	mcpAuthHeader     func(home string) string
	interactivePrompt string
	clock             kitcore.Clock
	home              string
	version           string
	tasks             *kitcore.TaskGroup
	bumpDomainFn      func(...protocol.DomainStampKind)
	markDirtyFn       func(protocol.SliceMask)
	notifySessionEvFn func(sessionID string)
	runtime           RuntimePort
	mcpURL            func() string
	actorKindOf       func(context.Context) protocol.ActorKind
	startedAt         int64

	runtimeSettings map[string]protocol.RuntimeSettings
	probedAll       bool
	probingAll      bool
	liveStreams     liveStreamRegistry
	resolveMu       sync.Mutex
}

// OpenBridge constructs and wires a live runtime Bridge backed by store.Store.
func OpenBridge(ctx context.Context, opts Options) (*Bridge, error) {
	return openBridgeImpl(ctx, opts)
}

// NewFakeRuntimePort constructs a deterministic offline RuntimePort backed by replyFn.
// bridge is optional; when non-nil, machine registry/exec and Crew delegation delegate to it.
func NewFakeRuntimePort(replyFn func(prompt string) string, version string, bridge *Bridge) *ScriptedRuntimePort {
	return newFakeRuntimePortImpl(replyFn, version, bridge)
}

// NormalizeRuntimeAlias canonicalizes CLI aliases such as "agy" and "acp:antigravity"
// to VibeValley's wire runtime ID ("antigravity").
func NormalizeRuntimeAlias(id string) string {
	return normalizeRuntimeAliasImpl(id)
}

// EnsureUserToolPath augments the process PATH with standard user/Homebrew CLI tool
// directories (~/.local/bin, /opt/homebrew/bin, /usr/local/bin, ~/.bun/bin, ~/.cargo/bin)
// when present on disk, so unpackaged GUI launches and oar.DefaultRuntimes() reliably
// locate `/Users/<user>/.local/bin/agy`, `claude`, `codex`, `opencode`, etc.
func EnsureUserToolPath() {
	ensureUserToolPathImpl()
}

// FormatMachineExecOutput formats a MachineExecResult into readable terminal output.
func FormatMachineExecOutput(res protocol.MachineExecResult) string {
	return formatMachineExecOutputImpl(res)
}

// StripMarkdownCodeForMentions blanks fenced code blocks (``` / ~~~) and inline
// backtick spans so tokens like `@codex` in code are not parsed as bot mentions.
func StripMarkdownCodeForMentions(text string) string {
	return stripMarkdownCodeForMentions(text)
}

// Open initializes Agent Service, loads embedded presets/templates/skills, and reconciles SQL sessions.
func Open(ctx context.Context, deps Deps) *Service {
	return openImpl(ctx, deps)
}
