package oar

import (
	"context"
	"encoding/json"
	"github.com/BurntSushi/toml"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/oar/core"
	"vibevalley.dev/vibevalley/pkg/oar/mcp"
)

// SpawnRefusalCode categorizes why a Crew refused to spawn a subagent.
type SpawnRefusalCode string

const (
	RefusedUnknownRuntime SpawnRefusalCode = "unknown_runtime"
	RefusedNotInstalled   SpawnRefusalCode = "not_installed"
	RefusedDepthLimit     SpawnRefusalCode = "depth_limit"
	RefusedRunningLimit   SpawnRefusalCode = "running_limit"
	RefusedOpenFailed     SpawnRefusalCode = "open_failed"
	RefusedRejected       SpawnRefusalCode = "rejected"
	RefusedClosed         SpawnRefusalCode = "closed"
)

// SpawnRefusal explains why a Crew spawn request was rejected before starting work.
type SpawnRefusal struct {
	Code   SpawnRefusalCode `json:"code"`
	Reason string           `json:"reason"`
}

// SpawnResult holds either the spawned ManagedSubagent or a typed SpawnRefusal.
type SpawnResult struct {
	Agent   *ManagedSubagent
	Refused *SpawnRefusal
}

// CrewOptions configures a multi-runtime subagent Crew.
type CrewOptions struct {
	Runtimes       *Registry
	MaxRunning     int
	MaxDepth       int
	CurrentDepth   *int
	Cwd            string
	LogDir         string
	Env            []core.EnvVar
	PermissionMode core.PermissionMode
}

// SpawnOptions configures a single subagent session inside a Crew.
type SpawnOptions struct {
	Runtime        string
	Task           string
	Images         []string
	Name           string
	Cwd            string
	Model          *string
	Effort         *string
	ServiceTier    *string
	Resume         *string
	Fork           *core.SessionFork
	Ephemeral      bool
	Env                []core.EnvVar
	PermissionMode     *core.PermissionMode
	AppendSystemPrompt *string
	McpServers         []core.McpServer
}

// SendMode controls how Subagent.Send lands a message on a child session.
type SendMode string

const (
	SendFollowup SendMode = "followup"
	SendSteer    SendMode = "steer"
	SendQueue    SendMode = "queue"
)

// SendResult describes whether Subagent.Send was accepted and how it landed.
type SendResult struct {
	Accepted bool                    `json:"accepted"`
	Landed   core.DeliverDisposition `json:"landed,omitempty"`
	Code     string                  `json:"code,omitempty"`
	Reason   string                  `json:"reason,omitempty"`
}

// WaitOptions configures Crew.Wait.
type WaitOptions struct {
	IDs     []string
	Timeout time.Duration
}

// Crew coordinates child sessions across heterogeneous coding-agent runtimes,
// folding each child turn into a SubagentReport mailbox with depth and concurrency caps.
type Crew struct {
	registry   *Registry
	maxRunning int
	maxDepth   int
	curDepth   *int
	cwd        string
	logDir     string
	baseEnv    []core.EnvVar
	permMode   core.PermissionMode
	tasks      *kitcore.TaskGroup

	mu             sync.Mutex
	closed         bool
	starting       int
	order          []string
	agents         map[string]*ManagedSubagent
	reserved       map[string]int
	unread         []SubagentReport
	readers        map[uint64]chan struct{}
	nextReaderID   uint64
	reportHandlers map[uint64]func(SubagentReport)
	nextHandlerID  uint64
	changeHandlers map[uint64]func()
	nextChangeID   uint64
	unreadHandlers map[uint64]func()
	nextUnreadID   uint64
}

// SubagentState describes the live execution state of a ManagedSubagent.
type SubagentState string

const (
	SubagentStateRunning SubagentState = "running"
	SubagentStateIdle    SubagentState = "idle"
	SubagentStateClosed  SubagentState = "closed"
)

// TurnOutcomeKind discriminates how a subagent turn ended.
type TurnOutcomeKind string

const (
	OutcomeCompleted TurnOutcomeKind = "completed"
	OutcomeAborted   TurnOutcomeKind = "aborted"
	OutcomeFailed    TurnOutcomeKind = "failed"
)

// TurnOutcome summarizes the terminal disposition of one subagent turn.
type TurnOutcome struct {
	Kind    TurnOutcomeKind     `json:"kind"`
	Reason  string              `json:"reason,omitempty"`
	Failure *core.FailureDetail `json:"failure,omitempty"`
}

// SubagentReport captures one finished root turn of a child runtime session.
type SubagentReport struct {
	ID        string      `json:"id"`
	Name      string      `json:"name,omitempty"`
	Runtime   string      `json:"runtime"`
	SessionID string      `json:"sessionId"`
	Turn      int         `json:"turn"`
	Outcome   TurnOutcome `json:"outcome"`
	Text      string      `json:"text"`
	Usage     core.Usage  `json:"usage"`
	Log       string      `json:"log,omitempty"`
	EndedAt   uint64      `json:"endedAt"`
}

// SubagentInfo summarizes the current state of a spawned subagent.
type SubagentInfo struct {
	ID        string        `json:"id"`
	Name      string        `json:"name,omitempty"`
	Runtime   string        `json:"runtime"`
	SessionID string        `json:"sessionId"`
	State     SubagentState `json:"state"`
	Turns     int           `json:"turns"`
	Log       string        `json:"log,omitempty"`
}

// UnreadReportRef identifies an unconsumed SubagentReport waiting in a Crew mailbox.
type UnreadReportRef struct {
	ID   string `json:"id"`
	Turn int    `json:"turn"`
}

// ManagedSubagent wraps one child Session inside a Crew.
type ManagedSubagent struct {
	crew      *Crew
	id        string
	name      string
	runtimeID string
	logPath   string
	session   core.Session

	mu       sync.Mutex
	state    SubagentState
	turns    int
	disposed bool
	obs      subagentObserveState
}

// InventoryStatus categorizes the outcome of a native runtime inventory query.
type InventoryStatus string

const (
	InventoryOK          InventoryStatus = "ok"
	InventoryUnsupported InventoryStatus = "unsupported"
	InventoryUnavailable InventoryStatus = "unavailable"
)

// InventoryView describes the completeness of an InventoryOK catalog.
type InventoryView string

const (
	ViewFull       InventoryView = "full"
	ViewDiscovered InventoryView = "discovered"
	ViewRegistered InventoryView = "registered"
	ViewContext    InventoryView = "context"
	ViewMcpOnly    InventoryView = "mcp-only"
)

// InventoryOptions configures independent, zero-prompt native inventory discovery.
type InventoryOptions struct {
	Cwd       string
	HomeDir   string
	Binary    string
	ProbeLive bool
}

// InventoryResult wraps a discovered catalog of items with scope, timestamp, and partial-read evidence.
type InventoryResult[T any] struct {
	Kind       InventoryStatus `json:"kind"`
	Items      []T             `json:"items,omitempty"`
	Cwd        string          `json:"cwd,omitempty"`
	ObservedAt uint64          `json:"observedAt"`
	View       InventoryView   `json:"view,omitempty"`
	Partial    bool            `json:"partial,omitempty"`
	Reason     string          `json:"reason,omitempty"`
}

// SkillEntry describes one native SKILL.md discovered for a runtime.
type SkillEntry struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Path        string `json:"path"`
	Scope       string `json:"scope"` // "project" or "user"
}

// CommandEntry describes one native slash command or prompt template discovered for a runtime.
type CommandEntry struct {
	Name         string `json:"name"`
	Description  string `json:"description,omitempty"`
	ArgumentHint string `json:"argumentHint,omitempty"`
	Path         string `json:"path,omitempty"`
	Scope        string `json:"scope"` // "project" or "user"
}

// MCPInventoryEntry describes one configured MCP server visible to a runtime.
type MCPInventoryEntry struct {
	Name      string `json:"name"`
	Transport string `json:"transport"` // "stdio" or "http"
	Scope     string `json:"scope"`     // "project" or "user"
	Enabled   bool   `json:"enabled"`
}

// DiscoverSkills discovers native SKILL.md entries visible to runtimeID in opts.Cwd and user home
// without launching an agent turn or sending a model prompt.
func DiscoverSkills(_ context.Context, runtimeID string, opts InventoryOptions) InventoryResult[SkillEntry] {
	now := core.NowMs()
	cwd, home, err := resolveInventoryDirs(opts)
	if err != nil {
		return InventoryResult[SkillEntry]{
			Kind:       InventoryUnavailable,
			ObservedAt: now,
			Reason:     err.Error(),
		}
	}
	dirs, supported := runtimeSkillDirs(runtimeID, cwd, home)
	if !supported {
		return InventoryResult[SkillEntry]{
			Kind:       InventoryUnsupported,
			ObservedAt: now,
			Reason:     "runtime does not expose a native skill directory catalog",
		}
	}

	var items []SkillEntry
	seenNames := map[string]bool{}
	partial := false

	for _, d := range dirs {
		entries, err := os.ReadDir(d.path)
		if err != nil {
			if !os.IsNotExist(err) {
				partial = true
			}
			continue
		}
		for _, entry := range entries {
			skillDir := filepath.Join(d.path, entry.Name())
			info, statErr := os.Stat(skillDir)
			if statErr != nil || !info.IsDir() {
				continue
			}
			skillFile := filepath.Join(skillDir, "SKILL.md")
			raw, readErr := os.ReadFile(skillFile)
			if readErr != nil {
				if !os.IsNotExist(readErr) {
					partial = true
				}
				continue
			}
			meta, ok := parseMarkdownFrontmatter(raw)
			if !ok {
				partial = true
			}
			name := strings.TrimSpace(meta.Name)
			if name == "" {
				name = entry.Name()
			}
			if seenNames[name] {
				continue // project-first precedence over user scope
			}
			seenNames[name] = true
			items = append(items, SkillEntry{
				Name:        name,
				Description: strings.TrimSpace(meta.Description),
				Path:        skillFile,
				Scope:       d.scope,
			})
		}
	}

	slices.SortFunc(items, func(a, b SkillEntry) int {
		return strings.Compare(a.Name, b.Name)
	})
	if items == nil {
		items = []SkillEntry{}
	}
	return InventoryResult[SkillEntry]{
		Kind:       InventoryOK,
		Items:      items,
		Cwd:        cwd,
		ObservedAt: now,
		View:       ViewDiscovered,
		Partial:    partial,
	}
}

// DiscoverCommands discovers native custom slash commands / prompt templates for runtimeID.
func DiscoverCommands(_ context.Context, runtimeID string, opts InventoryOptions) InventoryResult[CommandEntry] {
	now := core.NowMs()
	cwd, home, err := resolveInventoryDirs(opts)
	if err != nil {
		return InventoryResult[CommandEntry]{
			Kind:       InventoryUnavailable,
			ObservedAt: now,
			Reason:     err.Error(),
		}
	}
	dirs, supported := runtimeCommandDirs(runtimeID, cwd, home)
	if !supported {
		return InventoryResult[CommandEntry]{
			Kind:       InventoryUnsupported,
			ObservedAt: now,
			Reason:     "runtime does not expose independent command discovery",
		}
	}

	var items []CommandEntry
	seen := map[string]bool{}
	partial := false

	for _, d := range dirs {
		entries, err := os.ReadDir(d.path)
		if err != nil {
			if !os.IsNotExist(err) {
				partial = true
			}
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".md") {
				continue
			}
			full := filepath.Join(d.path, entry.Name())
			raw, readErr := os.ReadFile(full)
			if readErr != nil {
				partial = true
				continue
			}
			meta, ok := parseMarkdownFrontmatter(raw)
			if !ok {
				partial = true
			}
			cmdName := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
			if strings.TrimSpace(meta.Name) != "" {
				cmdName = strings.TrimSpace(meta.Name)
			}
			if seen[cmdName] {
				continue
			}
			seen[cmdName] = true
			items = append(items, CommandEntry{
				Name:         cmdName,
				Description:  strings.TrimSpace(meta.Description),
				ArgumentHint: strings.TrimSpace(meta.ArgumentHint),
				Path:         full,
				Scope:        d.scope,
			})
		}
	}

	slices.SortFunc(items, func(a, b CommandEntry) int {
		return strings.Compare(a.Name, b.Name)
	})
	if items == nil {
		items = []CommandEntry{}
	}
	return InventoryResult[CommandEntry]{
		Kind:       InventoryOK,
		Items:      items,
		Cwd:        cwd,
		ObservedAt: now,
		View:       ViewDiscovered,
		Partial:    partial,
	}
}

// DiscoverMCPServers discovers configured project- and user-scoped MCP servers for runtimeID.
func DiscoverMCPServers(_ context.Context, runtimeID string, opts InventoryOptions) InventoryResult[MCPInventoryEntry] {
	now := core.NowMs()
	cwd, home, err := resolveInventoryDirs(opts)
	if err != nil {
		return InventoryResult[MCPInventoryEntry]{
			Kind:       InventoryUnavailable,
			ObservedAt: now,
			Reason:     err.Error(),
		}
	}
	bare := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(runtimeID)), "acp:")

	var spec *hostSpec
	for i := range mcpHostSpecs {
		if mcpHostSpecs[i].runtimeID == bare || string(mcpHostSpecs[i].id) == bare {
			spec = &mcpHostSpecs[i]
			break
		}
	}
	if spec == nil {
		return InventoryResult[MCPInventoryEntry]{
			Kind:       InventoryUnsupported,
			ObservedAt: now,
			Reason:     "runtime does not expose static MCP configuration discovery",
		}
	}

	var items []MCPInventoryEntry
	seen := map[string]bool{}
	partial := false

	scanFile := func(path, scope string) {
		if path == "" {
			return
		}
		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			if !os.IsNotExist(readErr) {
				partial = true
			}
			return
		}
		if spec.format == hostFormatTOML {
			var doc struct {
				McpServers map[string]struct {
					Command string `toml:"command"`
					URL     string `toml:"url"`
					Enabled *bool  `toml:"enabled"`
				} `toml:"mcp_servers"`
			}
			if toml.Unmarshal(raw, &doc) != nil {
				partial = true
				return
			}
			for name, entry := range doc.McpServers {
				if seen[name] {
					continue
				}
				seen[name] = true
				transport := "stdio"
				if entry.URL != "" {
					transport = "http"
				}
				enabled := entry.Enabled == nil || *entry.Enabled
				items = append(items, MCPInventoryEntry{
					Name:      name,
					Transport: transport,
					Scope:     scope,
					Enabled:   enabled,
				})
			}
			return
		}

		var doc struct {
			McpServers      map[string]json.RawMessage `json:"mcpServers"`
			DisabledServers []string                   `json:"disabledMcpServers"`
		}
		if json.Unmarshal(raw, &doc) != nil {
			partial = true
			return
		}
		for name, entryRaw := range doc.McpServers {
			if seen[name] {
				continue
			}
			seen[name] = true
			var entry struct {
				Command  string `json:"command"`
				URL      string `json:"url"`
				HTTPURL  string `json:"httpUrl"`
				Disabled bool   `json:"disabled"`
				Enabled  *bool  `json:"enabled"`
			}
			if json.Unmarshal(entryRaw, &entry) != nil {
				partial = true
				continue
			}
			transport := "stdio"
			if entry.URL != "" || entry.HTTPURL != "" {
				transport = "http"
			}
			enabled := !entry.Disabled && !slices.Contains(doc.DisabledServers, name)
			if entry.Enabled != nil && !*entry.Enabled {
				enabled = false
			}
			items = append(items, MCPInventoryEntry{
				Name:      name,
				Transport: transport,
				Scope:     scope,
				Enabled:   enabled,
			})
		}
	}

	if cwd != "" && spec.projConfigRel != "" {
		scanFile(filepath.Join(cwd, filepath.FromSlash(spec.projConfigRel)), "project")
	}
	if home != "" && spec.userConfigRel != "" {
		scanFile(filepath.Join(home, filepath.FromSlash(spec.userConfigRel)), "user")
	}

	slices.SortFunc(items, func(a, b MCPInventoryEntry) int {
		return strings.Compare(a.Name, b.Name)
	})
	if items == nil {
		items = []MCPInventoryEntry{}
	}
	return InventoryResult[MCPInventoryEntry]{
		Kind:       InventoryOK,
		Items:      items,
		Cwd:        cwd,
		ObservedAt: now,
		View:       ViewDiscovered,
		Partial:    partial,
	}
}

// ToolEntry describes one tool discovered for a runtime without running a model turn.
type ToolEntry struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	McpServerID string          `json:"mcpServerId,omitempty"`
	Source      string          `json:"source,omitempty"`
	Enabled     *bool           `json:"enabled,omitempty"`
	Active      *bool           `json:"active,omitempty"`
	Loaded      *bool           `json:"loaded,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema,omitempty"`
}

// LoginAccount summarizes non-secret account metadata reported by a runtime's auth status.
type LoginAccount struct {
	Credential string `json:"credential,omitempty"` // "account" or "api_key"
	Metering   string `json:"metering,omitempty"`   // "plan" or "usage"
	Email      string `json:"email,omitempty"`
	AccountID  string `json:"accountId,omitempty"`
	Plan       string `json:"plan,omitempty"`
	Method     string `json:"method,omitempty"`
	ExpiresAt  string `json:"expiresAt,omitempty"`
}

// LoginEvent is emitted during a headless native login flow (`auth_url`, `device_code`, or `info`).
type LoginEvent struct {
	Kind            string `json:"kind"` // "auth_url", "device_code", or "info"
	URL             string `json:"url,omitempty"`
	VerificationURI string `json:"verificationUri,omitempty"`
	UserCode        string `json:"userCode,omitempty"`
	Message         string `json:"message,omitempty"`
}

// LoginInteraction bridges headless runtime login challenges and paste-code prompts to the host UI.
type LoginInteraction struct {
	OnEvent          func(LoginEvent) error
	PromptManualCode func(ctx context.Context) (string, error)
}

// LoginOptions configures LoginRuntime.
type LoginOptions struct {
	Env         []core.EnvVar
	OpenBrowser *bool
	Timeout     time.Duration
	Region      string // optional "cn" | "global" for MiniMax Code
}

// LoginResult reports how a LoginRuntime flow settled.
type LoginResult struct {
	Kind    string        `json:"kind"` // "logged_in", "failed", "cancelled", or "unsupported"
	Account *LoginAccount `json:"account,omitempty"`
	Reason  string        `json:"reason,omitempty"`
	Detail  string        `json:"detail,omitempty"`
}

// LogoutOptions configures LogoutRuntime.
type LogoutOptions struct {
	Env     []core.EnvVar
	Timeout time.Duration
}

// LogoutResult reports how a LogoutRuntime flow settled.
type LogoutResult struct {
	Kind   string `json:"kind"` // "logged_out", "failed", or "unsupported"
	Reason string `json:"reason,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// InstallUnsupportedReason explains why OAR cannot execute a vendor installer on this machine.
type InstallUnsupportedReason string

const (
	InstallUnsupportedPlatform      InstallUnsupportedReason = "platform"
	InstallUnsupportedPrivileges    InstallUnsupportedReason = "requires_privileges"
	InstallUnsupportedRequiresGUI   InstallUnsupportedReason = "requires_gui"
	InstallUnsupportedMissingTool   InstallUnsupportedReason = "missing_tool"
	InstallUnsupportedConfiguration InstallUnsupportedReason = "configuration"
	InstallUnsupportedBundled       InstallUnsupportedReason = "bundled"
)

// InstallFailureReason categorizes a failed InstallRuntime attempt.
type InstallFailureReason string

const (
	InstallFailedDownload      InstallFailureReason = "download_failed"
	InstallFailedNonScript     InstallFailureReason = "non_script_response"
	InstallFailedTimedOut      InstallFailureReason = "timed_out"
	InstallFailedInstaller     InstallFailureReason = "installer_failed"
	InstallFailedNotFoundAfter InstallFailureReason = "not_found_after_install"
	InstallFailedUnusableAfter InstallFailureReason = "unusable_after_install"
)

// InstallStep describes one non-interactive command in an InstallPlan.
type InstallStep struct {
	Command []string `json:"command"`
	Display string   `json:"display"`
}

// InstallPlan previews what InstallRuntime would execute without mutating the machine.
type InstallPlan struct {
	Kind       string                   `json:"kind"` // "plan" or "unsupported"
	Steps      []InstallStep            `json:"steps,omitempty"`
	Source     string                   `json:"source,omitempty"`
	Network    bool                     `json:"network,omitempty"`
	Privileges bool                     `json:"privileges,omitempty"`
	Reason     InstallUnsupportedReason `json:"reason,omitempty"`
	Detail     string                   `json:"detail,omitempty"`
}

// InstallOptions configures PlanRuntimeInstall and InstallRuntime.
type InstallOptions struct {
	Timeout time.Duration
	// LookPath overrides exec.LookPath in unit tests.
	LookPath func(string) (string, error)
}

// InstallResult reports the outcome of InstallRuntime, judged by post-install Installation probing.
type InstallResult struct {
	Kind         string                   `json:"kind"` // "installed", "already_installed", "failed", or "unsupported"
	Installation *core.Installation       `json:"installation,omitempty"`
	Output       string                   `json:"output,omitempty"`
	ExitCode     *int                     `json:"exitCode,omitempty"`
	FailReason   InstallFailureReason     `json:"failReason,omitempty"`
	Reason       InstallUnsupportedReason `json:"reason,omitempty"`
	Detail       string                   `json:"detail,omitempty"`
}

// UpgradeOptions bounds an UpgradeRuntime call.
type UpgradeOptions struct {
	Timeout time.Duration
}

// UpgradeResult reports the outcome of UpgradeRuntime, judged by before/after executable versions.
type UpgradeResult struct {
	Kind     string `json:"kind"` // "upgraded", "current", "unchanged", "failed", or "unsupported"
	From     string `json:"from,omitempty"`
	To       string `json:"to,omitempty"`
	Version  string `json:"version,omitempty"`
	Output   string `json:"output,omitempty"`
	ExitCode *int   `json:"exitCode,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

// MCPHostID identifies a coding agent host OAR can probe and configure.
type MCPHostID string

const (
	McpHostAntigravity MCPHostID = "antigravity"
	McpHostClaude      MCPHostID = "claude"
	McpHostCodex       MCPHostID = "codex"
	McpHostCursor      MCPHostID = "cursor"
	McpHostPi          MCPHostID = "pi"
)

// AllMcpHostIds lists all supported MCP host identifiers in canonical order.
var AllMcpHostIds = []MCPHostID{
	McpHostAntigravity,
	McpHostClaude,
	McpHostCodex,
	McpHostCursor,
	McpHostPi,
}

// HostMCPTransportKind discriminates Stdio vs StreamableHttp host MCP transports.
type HostMCPTransportKind string

const (
	HostTransportStdio          HostMCPTransportKind = "stdio"
	HostTransportStreamableHTTP HostMCPTransportKind = "streamableHttp"
)

// HostMCPTransport represents a transport parsed from or written to a host agent config.
type HostMCPTransport struct {
	Type      HostMCPTransportKind `json:"type"`
	Command   string               `json:"command,omitempty"`
	Args      []string             `json:"args,omitempty"`
	Env       map[string]string    `json:"env,omitempty"`
	URL       string               `json:"url,omitempty"`
	Headers   map[string]string    `json:"headers,omitempty"`
	Stateless bool                 `json:"stateless,omitempty"`
}

// HostMCPConfig is a named host MCP entry (supports both stdio and HTTP).
type HostMCPConfig struct {
	Name      string           `json:"name"`
	Transport HostMCPTransport `json:"transport"`
}

// MCPInstallStateKind discriminates MCPInstallState variants.
type MCPInstallStateKind string

const (
	McpStateNotInstalled MCPInstallStateKind = "notInstalled"
	McpStateInstalled    MCPInstallStateKind = "installed"
	McpStateOutdated     MCPInstallStateKind = "outdated"
	McpStateUnsupported  MCPInstallStateKind = "unsupported"
)

// MCPInstallState reports whether a desired MCP server entry is installed, drifted, or unsupported.
type MCPInstallState struct {
	Kind      MCPInstallStateKind `json:"kind"`
	Transport *HostMCPTransport   `json:"transport,omitempty"`
	Current   *HostMCPTransport   `json:"current,omitempty"`
	Reason    string              `json:"reason,omitempty"`
}

// MCPHostReport summarizes probe state for one coding agent host.
type MCPHostReport struct {
	ID            MCPHostID       `json:"id"`
	Label         string          `json:"label"`
	Installed     bool            `json:"installed"`
	ConfigPath    *string         `json:"configPath"`
	State         MCPInstallState `json:"state"`
	SupportsStdio bool            `json:"supportsStdio"`
	SupportsHTTP  bool            `json:"supportsHttp"`
}

// HostMCPServer is one MCP server entry read from a host's config file.
type HostMCPServer struct {
	Host       MCPHostID        `json:"host"`
	Name       string           `json:"name"`
	Transport  HostMCPTransport `json:"transport"`
	Enabled    bool             `json:"enabled"`
	ConfigPath string           `json:"configPath"`
}

// MCPInstallErrorKind categorizes MCP host installation failures.
type MCPInstallErrorKind uint8

const (
	McpErrNoHomeDir MCPInstallErrorKind = iota + 1
	McpErrUnsupportedTransport
	McpErrInvalidServerName
	McpErrServerNotFound
	McpErrInvalidConfig
	McpErrIo
)

// MCPInstallError is returned by MCP host management functions.
type MCPInstallError struct {
	Kind    MCPInstallErrorKind
	Host    MCPHostID
	Name    string
	Path    string
	Reason  string
	Message string
}

// MCPOptions configures an MCPHandler (`oar mcp` subagent delegation server).
type MCPOptions struct {
	Crew            CrewOptions
	AllowedRuntimes []string
}

// MCPHandler exposes a multi-runtime Crew over MCP (`runtimes`, `run`, `spawn`, `send`, `wait`, `list`, `interrupt`, `close`).
type MCPHandler struct {
	mcp.BaseMcpHandler
	crew     *Crew
	registry *Registry
}

// Registry holds registered coding-agent Runtime implementations.
type Registry struct {
	runtimes []core.Runtime
}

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
	Event     core.EventKind
	Sleep     time.Duration
	RequestID string
	Tool      string
	Input     json.RawMessage
	Summary   string
	Denied    []Step
}

// TurnAsk describes the turn passed to a ComputedTurn callback.
type TurnAsk struct {
	Prompt             string
	Turn               int
	Cwd                string
	AppendSystemPrompt *string
	McpServers         []core.McpServer
}

// ComputedTurn dynamically produces steps for a scripted turn.
type ComputedTurn func(ask *TurnAsk) ([]Step, error)

// Script defines a sequence of turns (or a ComputedTurn generator) for ScriptedRuntime.
type Script struct {
	Turns    [][]Step
	Computed ComputedTurn
}

// ScriptedRuntime is an offline deterministic runtime with no binary or login.
type ScriptedRuntime struct {
	id           string
	displayName  string
	script       Script
	capabilities core.Capabilities
	models       []core.ModelInfo
	opened       atomic.Uint64
}

// DiscoverTools queries the 4th native inventory (tools) for runtimeID without sending any model prompt.
// For Pi (when executable is available), it queries `pi --mode rpc --no-session` (`ViewRegistered`).
// For MCP-configured runtimes, it queries configured local stdio MCP servers via `tools/list` (`ViewMcpOnly`).
func DiscoverTools(ctx context.Context, runtimeID string, opts InventoryOptions) InventoryResult[ToolEntry] {
	return discoverToolsImpl(ctx, runtimeID, opts)
}

// LoginRuntime drives a runtime's native headless login process without a pseudo-terminal,
// streaming `auth_url` and `device_code` events to interaction.OnEvent and never logging secrets.
func LoginRuntime(ctx context.Context, rt core.Runtime, interaction LoginInteraction, opts LoginOptions) LoginResult {
	return loginRuntimeImpl(ctx, rt, interaction, opts)
}

// LogoutRuntime invokes the runtime's native logout command (never deleting credential files directly)
// and verifies logged-out state with ReadAuthStatus.
func LogoutRuntime(ctx context.Context, rt core.Runtime, opts LogoutOptions) LogoutResult {
	return logoutRuntimeImpl(ctx, rt, opts)
}

// PlanRuntimeInstall computes the non-interactive official install plan for runtimeID without changing machine state.
func PlanRuntimeInstall(runtimeID string, opts InstallOptions) InstallPlan {
	return planRuntimeInstallImpl(runtimeID, opts)
}

// InstallRuntime runs the official vendor installer for rt when rt.Installation(ctx) is not yet available,
// downloading script installers to a private temp file and verifying a leading `#!` shebang before execution.
func InstallRuntime(ctx context.Context, rt core.Runtime, opts InstallOptions) InstallResult {
	return installRuntimeImpl(ctx, rt, opts)
}

// UpgradeRuntime runs rt's official non-interactive updater and judges the outcome strictly by
// comparing rt.Installation(ctx).Version before and after the updater runs.
func UpgradeRuntime(ctx context.Context, rt core.Runtime, opts UpgradeOptions) UpgradeResult {
	return upgradeRuntimeImpl(ctx, rt, opts)
}

func ListHostMCPServers(host MCPHostID) ([]HostMCPServer, error) {
	return listHostMcpServersImpl(host)
}

func HostMCPConfigPath(host MCPHostID) (string, bool) {
	return hostMcpConfigPathImpl(host)
}

func UpsertHostMCPEntry(host MCPHostID, previousName *string, cfg *HostMCPConfig, enabled bool) (HostMCPServer, error) {
	return upsertHostMcpEntryImpl(host, previousName, cfg, enabled)
}

func SetHostMCPServerEnabled(host MCPHostID, serverName string, enabled bool) (HostMCPServer, error) {
	return setHostMcpServerEnabledImpl(host, serverName, enabled)
}

func RemoveHostMCPServer(host MCPHostID, serverName string) error {
	return removeHostMcpServerImpl(host, serverName)
}

// RenderMCPSnippet renders a copyable configuration snippet in host's native format.
func RenderMCPSnippet(host MCPHostID, cfg *mcp.McpServerConfig) string {
	return renderMcpSnippetImpl(host, cfg)
}

// ResolveProjectRepoRoot resolves an optional repo name or path against reposDir.
func ResolveProjectRepoRoot(reposDir *string, requested *string) (*string, error) {
	return resolveProjectRepoRootImpl(reposDir, requested)
}

func ProjectMCPStatus(repoRoot *string, host MCPHostID, desired *mcp.McpServerConfig) MCPHostReport {
	return projectMcpStatusImpl(repoRoot, host, desired)
}

func InstallProjectMCPHost(repoRoot string, host MCPHostID, cfg *mcp.McpServerConfig, gitExclude bool) (MCPHostReport, error) {
	return installProjectMcpHostImpl(repoRoot, host, cfg, gitExclude)
}

func UninstallProjectMCPHost(repoRoot string, host MCPHostID, serverName string) (MCPHostReport, error) {
	return uninstallProjectMcpHostImpl(repoRoot, host, serverName)
}

func DetectLegacyGlobalMCPHosts(serverName string) []MCPHostID {
	return detectLegacyGlobalMcpHostsImpl(serverName)
}

func CleanupLegacyGlobalMCPHost(host MCPHostID, serverName string) error {
	return cleanupLegacyGlobalMcpHostImpl(host, serverName)
}

// NewMCPHandler creates an MCPHandler backed by an isolated Crew.
func NewMCPHandler(opts MCPOptions) *MCPHandler {
	return newOarMcpHandlerImpl(opts)
}

// ServeMCPStdio serves an MCPHandler over newline-delimited JSON-RPC on in/out.
// Concurrent requests run in parallel so long `run`/`wait` calls do not block `send`/`interrupt`/`list`,
// `notifications/cancelled` cancels matching in-flight requests without losing unread reports,
// and EOF or ctx cancellation cleanly closes every spawned subagent.
func ServeMCPStdio(ctx context.Context, in io.Reader, out io.Writer, handler *MCPHandler) error {
	return serveOarMcpStdioImpl(ctx, in, out, handler)
}

func NewRegistry() *Registry {
	return newRegistryImpl()
}

// DefaultRuntimes returns a Registry populated with every built-in runtime:
// antigravity (#1), pi (#2), claude, codex, remaining acp:* runtimes, qwen, qoder, and scripted.
func DefaultRuntimes() *Registry {
	return defaultRuntimesImpl()
}

func StepText(text string) Step {
	return stepTextImpl(text)
}

func StepThinking(text string) Step {
	return stepThinkingImpl(text)
}

func StepSleepMs(ms uint64) Step {
	return stepSleepMsImpl(ms)
}

func StepFinish(reason core.StopReason) Step {
	return stepFinishImpl(reason)
}

func StepEmitEvent(kind core.EventKind) Step {
	return stepEmitEventImpl(kind)
}

func NewScript() Script {
	return newScriptImpl()
}

func ComputedScript(fn ComputedTurn) Script {
	return computedScriptImpl(fn)
}

func EchoScript() Script {
	return echoScriptImpl()
}

func NewScriptedRuntime(id string, script Script) *ScriptedRuntime {
	return newScriptedRuntimeImpl(id, script)
}

func DemoScriptedRuntime() *ScriptedRuntime {
	return demoScriptedRuntimeImpl()
}
