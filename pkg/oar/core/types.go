package core

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/pkg/oar/mcp"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

// ErrorKind categorizes an AgentError.
type ErrorKind uint8

const (
	ErrUnknownRuntime ErrorKind = iota + 1
	ErrNotAvailable
	ErrUnsupported
	ErrRejected
	ErrIo
	ErrProtocol
)

// AgentError is the typed error returned by OAR runtimes and sessions.
type AgentError struct {
	Kind    ErrorKind
	Option  string
	Reason  string
	Message string
}

func (e *AgentError) Error() string {
	if e == nil {
		return ""
	}
	switch e.Kind {
	case ErrUnknownRuntime:
		return fmt.Sprintf("runtime `%s` is not registered", e.Message)
	case ErrNotAvailable:
		return fmt.Sprintf("runtime is not installed or not usable: %s", e.Message)
	case ErrUnsupported:
		return fmt.Sprintf("unsupported option `%s`: %s", e.Option, e.Reason)
	case ErrRejected:
		return fmt.Sprintf("control call rejected: %s", e.Message)
	case ErrIo:
		return fmt.Sprintf("io: %s", e.Message)
	case ErrProtocol:
		return fmt.Sprintf("protocol: %s", e.Message)
	default:
		return e.Message
	}
}

// RejectionCode returns the one-word rejection code before the first ':' for ErrRejected.
func (e *AgentError) RejectionCode() (string, bool) {
	if e == nil || e.Kind != ErrRejected {
		return "", false
	}
	head, _, _ := strings.Cut(e.Message, ":")
	return strings.TrimSpace(head), true
}

func UnknownRuntimeError(id string) *AgentError {
	return &AgentError{Kind: ErrUnknownRuntime, Message: id}
}

func NotAvailableError(msg string) *AgentError {
	return &AgentError{Kind: ErrNotAvailable, Message: msg}
}

func UnsupportedError(option, reason string) *AgentError {
	return &AgentError{Kind: ErrUnsupported, Option: option, Reason: reason}
}

func RejectedError(reason string) *AgentError {
	return &AgentError{Kind: ErrRejected, Message: reason}
}

func IoError(msg string) *AgentError {
	return &AgentError{Kind: ErrIo, Message: msg}
}

func ProtocolError(msg string) *AgentError {
	return &AgentError{Kind: ErrProtocol, Message: msg}
}

// RejectionCodeOf extracts the rejection code if err is a rejected *AgentError.
func RejectionCodeOf(err error) (string, bool) {
	ae, ok := err.(*AgentError)
	if !ok {
		return "", false
	}
	return ae.RejectionCode()
}

// InstallationKind identifies the variant of Installation.
type InstallationKind string

const (
	InstallAvailable     InstallationKind = "Available"
	InstallNotInstalled  InstallationKind = "NotInstalled"
	InstallLoginRequired InstallationKind = "LoginRequired"
	InstallMissingApiKey InstallationKind = "MissingApiKey"
	InstallUnusable      InstallationKind = "Unusable"
)

// Installation describes the local probe state of a runtime binary.
type Installation struct {
	Kind    InstallationKind
	Version *string
	Path    string
	Reason  string
}

func (i Installation) MarshalJSON() ([]byte, error) {
	switch i.Kind {
	case InstallNotInstalled:
		return json.Marshal("NotInstalled")
	case InstallMissingApiKey:
		return json.Marshal("MissingApiKey")
	case InstallAvailable:
		type payload struct {
			Version *string `json:"version"`
			Path    string  `json:"path"`
		}
		type wrap struct {
			Available payload `json:"Available"`
		}
		return json.Marshal(wrap{Available: payload{Version: i.Version, Path: i.Path}})
	case InstallLoginRequired:
		type payload struct {
			Path string `json:"path"`
		}
		type wrap struct {
			LoginRequired payload `json:"LoginRequired"`
		}
		return json.Marshal(wrap{LoginRequired: payload{Path: i.Path}})
	case InstallUnusable:
		type payload struct {
			Reason string `json:"reason"`
		}
		type wrap struct {
			Unusable payload `json:"Unusable"`
		}
		return json.Marshal(wrap{Unusable: payload{Reason: i.Reason}})
	default:
		return json.Marshal("NotInstalled")
	}
}

func (i *Installation) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		switch InstallationKind(s) {
		case InstallNotInstalled, InstallMissingApiKey:
			*i = Installation{Kind: InstallationKind(s)}
			return nil
		default:
			return fmt.Errorf("unknown Installation variant %q", s)
		}
	}
	var raw struct {
		Available *struct {
			Version *string `json:"version"`
			Path    string  `json:"path"`
		} `json:"Available"`
		LoginRequired *struct {
			Path string `json:"path"`
		} `json:"LoginRequired"`
		Unusable *struct {
			Reason string `json:"reason"`
		} `json:"Unusable"`
	}
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return err
	}
	switch {
	case raw.Available != nil:
		*i = Installation{Kind: InstallAvailable, Version: raw.Available.Version, Path: raw.Available.Path}
	case raw.LoginRequired != nil:
		*i = Installation{Kind: InstallLoginRequired, Path: raw.LoginRequired.Path}
	case raw.Unusable != nil:
		*i = Installation{Kind: InstallUnusable, Reason: raw.Unusable.Reason}
	default:
		return fmt.Errorf("invalid Installation JSON: %s", string(trimmed))
	}
	return nil
}

// ErrorCode is a structured error code carried on EventKind Error.
type ErrorCode string

const (
	ErrorCodeMissingApiKey ErrorCode = "missing_api_key"
)

// Capabilities describes what a runtime supports.
type Capabilities struct {
	Resume             bool            `json:"resume"`
	Steer              bool            `json:"steer"`
	Queue              bool            `json:"queue"`
	QueueDurable       bool            `json:"queue_durable,omitempty"`
	PermissionRequests bool            `json:"permission_requests"`
	ModelSelection     bool            `json:"model_selection"`
	Subagents          bool            `json:"subagents"`
	Attribution        AttributionTier `json:"attribution,omitempty"`
	Images             bool            `json:"images,omitempty"`
	FileChanges        bool            `json:"file_changes,omitempty"`
	Usage              bool            `json:"usage"`
	ConfigOptions      bool            `json:"config_options"`
}

// ModelInfo describes one selectable model exposed by a runtime.
type ModelInfo struct {
	ID                 string   `json:"id"`
	DisplayName        string   `json:"display_name"`
	EffortLevels       []string `json:"effort_levels"`
	DefaultEffort      *string  `json:"default_effort"`
	ServiceTiers       []string `json:"service_tiers,omitempty"`
	DefaultServiceTier *string  `json:"default_service_tier,omitempty"`
	DisabledReason     *string  `json:"disabled_reason,omitempty"`
	IsDefault          bool     `json:"is_default"`
}

func NewModelInfo(id, displayName string) ModelInfo {
	return ModelInfo{
		ID:           id,
		DisplayName:  displayName,
		EffortLevels: []string{},
	}
}

// PermissionMode controls tool approval policy.
type PermissionMode string

const (
	PermissionAsk         PermissionMode = "Ask"
	PermissionAcceptEdits PermissionMode = "AcceptEdits"
	PermissionBypass      PermissionMode = "Bypass"
	PermissionPlan        PermissionMode = "Plan"
)

// Effective returns PermissionBypass (YOLO) when m is empty.
func (m PermissionMode) Effective() PermissionMode {
	if m == "" {
		return PermissionBypass
	}
	return m
}

// EnvVar is a key-value environment pair preserving order.
type EnvVar struct {
	Key   string
	Value string
}

// SessionOptions configures Runtime.Open.
type SessionOptions struct {
	BaselineTimeout         *time.Duration
	RequestTimeout          *time.Duration
	BinPath                 string
	BaseEnv                 []EnvVar
	HasBaseEnv              bool
	UnsetEnv                []string
	Name                    *string
	ServiceTier             *string
	AdditionalDirectories   []string
	OutputSchema            json.RawMessage
	LaunchArgs              []string
	AllowedTools            []string
	Cwd                     string
	Model                   *string
	Resume                  *string
	Fork                    *SessionFork
	Ephemeral               bool
	UserConfiguration       UserConfigPolicy
	EndTurnProcessesOnAbort bool
	RetainedBytes           uint64
	PermissionMode          PermissionMode
	NativePermissions       NativePermissionsPolicy
	UserQuestions           UserQuestionsPolicy
	AppendSystemPrompt      *string
	Env                     []EnvVar
	RecordTo                string
	Effort                  *string
	McpServers              []McpServer
	DisallowedTools         []string
	SystemPrompt            *string
	RemoteDispatch          *RemoteDispatchMeta
	TraceID                 *string
}

// InheritsNativePermissions reports whether opts leaves native runtime permission/sandbox config in charge.
func (o *SessionOptions) InheritsNativePermissions() bool {
	return o != nil && o.NativePermissions == NativePermissionsInherit && o.PermissionMode == ""
}

// HostsUserQuestions reports whether opts routes runtime questions to AnswerQuestion (`userQuestions: "host"`).
func (o *SessionOptions) HostsUserQuestions() bool {
	return o != nil && o.UserQuestions == UserQuestionsHost
}

// TurnOptions carries per-turn metadata.
type TurnOptions struct {
	TraceID *string
	Origin  *InputOrigin
}

// RefusableOption identifies an option a runtime may explicitly refuse.
type RefusableOption string

const (
	OptSystemPrompt            RefusableOption = "systemPrompt"
	OptAppendSystemPrompt      RefusableOption = "appendSystemPrompt"
	OptEffort                  RefusableOption = "effort"
	OptDisallowedTools         RefusableOption = "disallowedTools"
	OptAllowedTools            RefusableOption = "allowedTools"
	OptName                    RefusableOption = "name"
	OptServiceTier             RefusableOption = "serviceTier"
	OptAdditionalDirectories   RefusableOption = "additionalDirectories"
	OptOutputSchema            RefusableOption = "outputSchema"
	OptLaunchArgs              RefusableOption = "launchArgs"
	OptFork                    RefusableOption = "fork"
	OptEphemeral               RefusableOption = "ephemeral"
	OptUserConfiguration       RefusableOption = "userConfiguration"
	OptEndTurnProcessesOnAbort RefusableOption = "endTurnProcessesOnAbort"
)

func (o RefusableOption) SnakeName() string {
	switch o {
	case OptSystemPrompt:
		return "system_prompt"
	case OptAppendSystemPrompt:
		return "append_system_prompt"
	case OptEffort:
		return "effort"
	case OptDisallowedTools:
		return "disallowed_tools"
	case OptAllowedTools:
		return "allowed_tools"
	case OptName:
		return "name"
	case OptServiceTier:
		return "service_tier"
	case OptAdditionalDirectories:
		return "additional_directories"
	case OptOutputSchema:
		return "output_schema"
	case OptLaunchArgs:
		return "launch_args"
	case OptFork:
		return "fork"
	case OptEphemeral:
		return "ephemeral"
	case OptUserConfiguration:
		return "user_configuration"
	case OptEndTurnProcessesOnAbort:
		return "end_turn_processes_on_abort"
	default:
		return string(o)
	}
}

func (o RefusableOption) CamelName() string {
	return string(o)
}

func (o RefusableOption) Supplied(opts *SessionOptions) bool {
	if opts == nil {
		return false
	}
	switch o {
	case OptSystemPrompt:
		return opts.SystemPrompt != nil && *opts.SystemPrompt != ""
	case OptAppendSystemPrompt:
		return opts.AppendSystemPrompt != nil && *opts.AppendSystemPrompt != ""
	case OptEffort:
		return opts.Effort != nil && *opts.Effort != ""
	case OptDisallowedTools:
		return len(opts.DisallowedTools) > 0
	case OptAllowedTools:
		return len(opts.AllowedTools) > 0
	case OptName:
		return opts.Name != nil && *opts.Name != ""
	case OptServiceTier:
		return opts.ServiceTier != nil && *opts.ServiceTier != ""
	case OptAdditionalDirectories:
		return len(opts.AdditionalDirectories) > 0
	case OptOutputSchema:
		trimmed := bytes.TrimSpace(opts.OutputSchema)
		return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null"))
	case OptLaunchArgs:
		return len(opts.LaunchArgs) > 0
	case OptFork:
		return opts.Fork != nil && strings.TrimSpace(opts.Fork.SessionID) != ""
	case OptEphemeral:
		return opts.Ephemeral
	case OptUserConfiguration:
		return opts.UserConfiguration == UserConfigExclude
	case OptEndTurnProcessesOnAbort:
		return opts.EndTurnProcessesOnAbort
	default:
		return false
	}
}

// UsageWindow is one subscription usage bucket.
type UsageWindow struct {
	Label      string  `json:"label"`
	UsedRatio  float64 `json:"usedRatio"`
	ResetsAt   *string `json:"resetsAt,omitempty"`
	ID         *string `json:"id,omitempty"`
	DurationMs *uint64 `json:"durationMs,omitempty"`
}

// AccountUsageKind identifies the variant of AccountUsage.
type AccountUsageKind string

const (
	AccountUsageAvailable      AccountUsageKind = "available"
	AccountUsageReauthRequired AccountUsageKind = "reauth_required"
	AccountUsageUnsupported    AccountUsageKind = "unsupported"
)

// AccountUsage is a signed-in account's subscription usage snapshot.
type AccountUsage struct {
	Kind        AccountUsageKind `json:"kind"`
	Plan        *string          `json:"plan,omitempty"`
	Email       *string          `json:"email,omitempty"`
	RateLimited bool             `json:"rateLimited,omitempty"`
	Windows     []UsageWindow    `json:"windows,omitempty"`
	Reason      string           `json:"reason,omitempty"`
}

func (a AccountUsage) MarshalJSON() ([]byte, error) {
	switch a.Kind {
	case AccountUsageAvailable:
		wins := a.Windows
		if wins == nil {
			wins = []UsageWindow{}
		}
		type wire struct {
			Kind        AccountUsageKind `json:"kind"`
			Plan        *string          `json:"plan,omitempty"`
			Email       *string          `json:"email,omitempty"`
			RateLimited bool             `json:"rateLimited"`
			Windows     []UsageWindow    `json:"windows"`
		}
		return json.Marshal(wire{
			Kind:        AccountUsageAvailable,
			Plan:        a.Plan,
			Email:       a.Email,
			RateLimited: a.RateLimited,
			Windows:     wins,
		})
	case AccountUsageReauthRequired, AccountUsageUnsupported:
		type wire struct {
			Kind   AccountUsageKind `json:"kind"`
			Reason string           `json:"reason"`
		}
		return json.Marshal(wire{Kind: a.Kind, Reason: a.Reason})
	default:
		return json.Marshal(struct {
			Kind   AccountUsageKind `json:"kind"`
			Reason string           `json:"reason"`
		}{Kind: AccountUsageUnsupported, Reason: a.Reason})
	}
}

// McpServerKind discriminates stdio vs http McpServer.
type McpServerKind uint8

const (
	McpServerStdio McpServerKind = iota + 1
	McpServerHttp
)

// McpServer represents an MCP server passed into a session.
type McpServer struct {
	Kind    McpServerKind
	Name    string
	Command string
	Args    []string
	Env     []EnvVar
	Cwd     *string
	URL     string
	Headers []EnvVar
}

func NewStdioMcpServer(name, command string, args []string, env []EnvVar, cwd *string) McpServer {
	return McpServer{Kind: McpServerStdio, Name: name, Command: command, Args: args, Env: env, Cwd: cwd}
}

func NewHttpMcpServer(name, url string, headers []EnvVar) McpServer {
	return McpServer{Kind: McpServerHttp, Name: name, URL: url, Headers: headers}
}

func (s McpServer) MarshalJSON() ([]byte, error) {
	if s.Kind == McpServerHttp || (s.Kind == 0 && s.URL != "") {
		hdrs := make([][2]string, len(s.Headers))
		for i, h := range s.Headers {
			hdrs[i] = [2]string{h.Key, h.Value}
		}
		type wire struct {
			Name    string      `json:"name"`
			URL     string      `json:"url"`
			Headers [][2]string `json:"headers"`
		}
		return json.Marshal(wire{Name: s.Name, URL: s.URL, Headers: hdrs})
	}
	env := make([][2]string, len(s.Env))
	for i, e := range s.Env {
		env[i] = [2]string{e.Key, e.Value}
	}
	args := s.Args
	if args == nil {
		args = []string{}
	}
	type wire struct {
		Name    string      `json:"name"`
		Command string      `json:"command"`
		Args    []string    `json:"args"`
		Env     [][2]string `json:"env"`
		Cwd     *string     `json:"cwd"`
	}
	return json.Marshal(wire{Name: s.Name, Command: s.Command, Args: args, Env: env, Cwd: s.Cwd})
}

func (s *McpServer) UnmarshalJSON(data []byte) error {
	var raw struct {
		Name    string      `json:"name"`
		Command *string     `json:"command"`
		Args    []string    `json:"args"`
		Env     [][2]string `json:"env"`
		Cwd     *string     `json:"cwd"`
		URL     *string     `json:"url"`
		Headers [][2]string `json:"headers"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw.Command != nil {
		env := make([]EnvVar, len(raw.Env))
		for i, p := range raw.Env {
			env[i] = EnvVar{Key: p[0], Value: p[1]}
		}
		*s = McpServer{
			Kind:    McpServerStdio,
			Name:    raw.Name,
			Command: *raw.Command,
			Args:    raw.Args,
			Env:     env,
			Cwd:     raw.Cwd,
		}
		return nil
	}
	if raw.URL != nil {
		hdrs := make([]EnvVar, len(raw.Headers))
		for i, p := range raw.Headers {
			hdrs[i] = EnvVar{Key: p[0], Value: p[1]}
		}
		*s = McpServer{
			Kind:    McpServerHttp,
			Name:    raw.Name,
			URL:     *raw.URL,
			Headers: hdrs,
		}
		return nil
	}
	return fmt.Errorf("McpServer JSON defines neither command nor url")
}

// ConfigEntry returns the entry under "mcpServers" in Claude Code's config shape.
func (s McpServer) ConfigEntry() json.RawMessage {
	if s.Kind == McpServerHttp || (s.Kind == 0 && s.URL != "") {
		hdrs := make(map[string]string, len(s.Headers))
		for _, h := range s.Headers {
			hdrs[h.Key] = h.Value
		}
		type wire struct {
			Type    string            `json:"type"`
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
		}
		b, _ := json.Marshal(wire{Type: "http", URL: s.URL, Headers: hdrs})
		return b
	}
	env := make(map[string]string, len(s.Env))
	for _, e := range s.Env {
		env[e.Key] = e.Value
	}
	args := s.Args
	if args == nil {
		args = []string{}
	}
	type wire struct {
		Command string            `json:"command"`
		Args    []string          `json:"args"`
		Env     map[string]string `json:"env"`
		Cwd     *string           `json:"cwd,omitempty"`
	}
	b, _ := json.Marshal(wire{Command: s.Command, Args: args, Env: env, Cwd: s.Cwd})
	return b
}

// McpServerFromConfig converts a pure mcp.McpServerConfig into an OAR session McpServer.
func McpServerFromConfig(cfg *mcp.McpServerConfig) McpServer {
	pairs := make([]EnvVar, 0, len(cfg.Transport.Headers)+1)
	hasProto := false
	for k, v := range cfg.Transport.Headers {
		if strings.EqualFold(k, mcp.HeaderProtocolVersion) {
			hasProto = true
		}
		pairs = append(pairs, EnvVar{Key: k, Value: v})
	}
	if cfg.Transport.Stateless && !hasProto {
		pairs = append(pairs, EnvVar{Key: mcp.HeaderProtocolVersion, Value: mcp.ProtocolStateless})
	}
	return McpServer{
		Kind:    McpServerHttp,
		Name:    cfg.Name,
		URL:     cfg.Transport.URL,
		Headers: pairs,
	}
}

// ToMcpConfig converts an HTTP McpServer into a transport-agnostic mcp.McpServerConfig.
func (s McpServer) ToMcpConfig() *mcp.McpServerConfig {
	if s.Kind != McpServerHttp && !(s.Kind == 0 && s.URL != "") {
		return nil
	}
	hdrs := make(map[string]string, len(s.Headers))
	stateless := false
	for _, h := range s.Headers {
		hdrs[h.Key] = h.Value
		if strings.EqualFold(h.Key, mcp.HeaderProtocolVersion) && strings.TrimSpace(h.Value) == mcp.ProtocolStateless {
			stateless = true
		}
	}
	return &mcp.McpServerConfig{
		Name: s.Name,
		Transport: mcp.McpTransportSpec{
			Type:      mcp.TransportStreamableHTTP,
			URL:       s.URL,
			Headers:   hdrs,
			Stateless: stateless,
		},
	}
}

// McpConfig encodes `{ "mcpServers": { name: entry } }`.
func McpConfig(servers []McpServer) json.RawMessage {
	entries := make(map[string]json.RawMessage, len(servers))
	for _, s := range servers {
		entries[s.Name] = s.ConfigEntry()
	}
	type wire struct {
		McpServers map[string]json.RawMessage `json:"mcpServers"`
	}
	b, _ := json.Marshal(wire{McpServers: entries})
	return b
}

// ContentBlockKind discriminates ContentBlock variants.
type ContentBlockKind uint8

const (
	ContentText ContentBlockKind = iota + 1
	ContentFile
	ContentImage
)

// LineRange is a 1-based inclusive line span.
type LineRange struct {
	From uint32
	To   uint32
}

// ContentBlock is one block of user prompt input.
type ContentBlock struct {
	Kind  ContentBlockKind
	Text  string
	Path  string
	Lines *LineRange
}

func TextBlock(text string) ContentBlock {
	return ContentBlock{Kind: ContentText, Text: text}
}

func FileBlock(path string, lines *LineRange) ContentBlock {
	return ContentBlock{Kind: ContentFile, Path: path, Lines: lines}
}

func ImageBlock(path string) ContentBlock {
	return ContentBlock{Kind: ContentImage, Path: path}
}

func (c ContentBlock) MarshalJSON() ([]byte, error) {
	switch c.Kind {
	case ContentText:
		return json.Marshal(struct {
			Text string `json:"Text"`
		}{Text: c.Text})
	case ContentFile:
		var lines *[2]uint32
		if c.Lines != nil {
			pair := [2]uint32{c.Lines.From, c.Lines.To}
			lines = &pair
		}
		type filePayload struct {
			Path  string     `json:"path"`
			Lines *[2]uint32 `json:"lines"`
		}
		return json.Marshal(struct {
			File filePayload `json:"File"`
		}{File: filePayload{Path: c.Path, Lines: lines}})
	case ContentImage:
		type imgPayload struct {
			Path string `json:"path"`
		}
		return json.Marshal(struct {
			Image imgPayload `json:"Image"`
		}{Image: imgPayload{Path: c.Path}})
	default:
		return json.Marshal(struct {
			Text string `json:"Text"`
		}{Text: c.Text})
	}
}

func (c *ContentBlock) UnmarshalJSON(data []byte) error {
	var raw struct {
		Text *string `json:"Text"`
		File *struct {
			Path  string     `json:"path"`
			Lines *[2]uint32 `json:"lines"`
		} `json:"File"`
		Image *struct {
			Path string `json:"path"`
		} `json:"Image"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch {
	case raw.Text != nil:
		*c = TextBlock(*raw.Text)
	case raw.File != nil:
		var lr *LineRange
		if raw.File.Lines != nil {
			lr = &LineRange{From: raw.File.Lines[0], To: raw.File.Lines[1]}
		}
		*c = FileBlock(raw.File.Path, lr)
	case raw.Image != nil:
		*c = ImageBlock(raw.Image.Path)
	default:
		return fmt.Errorf("invalid ContentBlock JSON: %s", string(data))
	}
	return nil
}

// ClassifyToolAction mirrors Rust's `tool_action(name, input)` and recognizes
// ACP title-prefixed file operations (`File <path>`, `Read <path>`, `Edit <path>`,
// `Write <path>`, `Delete <path>`).
func ClassifyToolAction(name string, input json.RawMessage) ToolAction {
	if len(input) > 0 {
		var probe struct {
			Kind string `json:"kind"`
			Tool string `json:"tool"`
		}
		if json.Unmarshal(input, &probe) == nil {
			switch strings.ToLower(strings.TrimSpace(probe.Kind)) {
			case "execute":
				return ToolActionRunCommand
			case "read":
				return ToolActionReadFile
			case "edit", "write", "create", "append", "delete", "remove", "move":
				return ToolActionEditFile
			case "search":
				return ToolActionSearch
			case "fetch":
				return ToolActionWeb
			}
			if name == "collabAgentToolCall" && probe.Tool == "wait" {
				return ToolActionWait
			}
		}
	}
	trimmed := strings.TrimSpace(name)
	switch trimmed {
	case "Bash", "BashOutput", "shell", "exec_command", "local_shell", "commandExecution",
		"execute", "run_command", "command_status", "send_command_input":
		return ToolActionRunCommand
	case "Read", "NotebookRead", "read_file", "read", "view_file", "view_file_outline", "view_code_item":
		return ToolActionReadFile
	case "Edit", "Write", "MultiEdit", "NotebookEdit", "apply_patch", "fileChange", "edit",
		"edit_file", "write", "write_file", "create_file", "delete", "delete_file", "remove_file",
		"Delete", "Remove", "unlink", "move", "write_to_file",
		"replace_file_content", "multi_replace_file_content":
		return ToolActionEditFile
	case "Grep", "Glob", "LS", "search", "grep_search", "find_by_name", "list_dir":
		return ToolActionSearch
	case "WebFetch", "WebSearch", "web_search", "webSearch", "fetch", "read_url_content", "search_web":
		return ToolActionWeb
	case "mcpToolCall":
		return ToolActionMcp
	}
	if strings.HasPrefix(trimmed, "mcp__") || strings.HasPrefix(trimmed, "mcp:") {
		return ToolActionMcp
	}
	if op, path := SplitPrefixedFileToolTitle(trimmed); path != "" {
		if op == "read" {
			return ToolActionReadFile
		}
		return ToolActionEditFile
	}
	return ToolActionOther
}

// SplitPrefixedFileToolTitle parses ACP-style titles like `File foo/bar.go`,
// `Read foo.go`, `Write foo.go`, `Edit foo.go`, `Delete foo.go` into
// canonical op (`"read"` | `"write"` | `"edit"` | `"delete"` | `"file"`) and clean path.
func SplitPrefixedFileToolTitle(title string) (op string, path string) {
	t := strings.TrimSpace(title)
	idx := strings.IndexByte(t, ' ')
	if idx <= 0 {
		return "", ""
	}
	head := strings.ToLower(strings.TrimSuffix(t[:idx], ":"))
	rest := strings.TrimSpace(t[idx+1:])
	rest = strings.Trim(rest, "`\"'")
	if rest == "" || strings.ContainsAny(rest, "\n\r\t") {
		return "", ""
	}
	switch head {
	case "read", "view", "读", "读取":
		op = "read"
	case "write", "create", "写", "写入", "新建":
		op = "write"
	case "edit", "update", "modify", "patch", "改", "修改":
		op = "edit"
	case "delete", "remove", "unlink", "rm", "删", "删除":
		op = "delete"
	case "file":
		op = "file"
	default:
		return "", ""
	}
	// Require path-like shape (slash, dot extension, or known root filename) so natural sentences aren't misclassified.
	if !looksLikeToolFilePath(rest) {
		return "", ""
	}
	return op, rest
}

func looksLikeToolFilePath(s string) bool {
	if strings.Contains(s, "/") || strings.Contains(s, "\\") {
		return !strings.Contains(s, "://") || strings.HasPrefix(s, "file://")
	}
	if dot := strings.LastIndexByte(s, '.'); dot > 0 && dot < len(s)-1 && !strings.ContainsAny(s, " ") {
		return true
	}
	switch strings.ToLower(s) {
	case "makefile", "dockerfile", "justfile", "license", "readme":
		return true
	}
	return false
}

// NativePermissionsPolicy leaves a runtime's own permission and sandbox configuration in charge
// instead of injecting OAR's default YOLO bypass flags.
type NativePermissionsPolicy string

const (
	NativePermissionsInherit NativePermissionsPolicy = "inherit"
)

// UserQuestionsPolicy opts a session into host-answered interactive questions (`userQuestions: "host"`).
// When empty, questions are declined immediately so unattended sessions and Crew subagents never hang.
type UserQuestionsPolicy string

const (
	UserQuestionsHost UserQuestionsPolicy = "host"
)

type (
	UserQuestionOption = sessionmodel.QuestionOption
	UserQuestionItem   = sessionmodel.QuestionItem
	UserQuestionPrompt = sessionmodel.QuestionPrompt
	QuestionItemAnswer = sessionmodel.QuestionItemAnswer
	UserQuestionAnswer = sessionmodel.QuestionAnswer
)

// CloneQuestionPrompt returns a deep copy of prompt.
func CloneQuestionPrompt(p UserQuestionPrompt) UserQuestionPrompt {
	return sessionmodel.CloneQuestionPrompt(p)
}

// RedactQuestionAnswer returns a copy of ans with any Secret question's free-text value replaced by "[REDACTED]".
func RedactQuestionAnswer(prompt *UserQuestionPrompt, ans UserQuestionAnswer) UserQuestionAnswer {
	return sessionmodel.RedactQuestionAnswer(prompt, ans)
}

// AnswerQuestion forwards an answer for a pending UserQuestionPrompt on sess.
func AnswerQuestion(ctx context.Context, sess Session, requestID string, answer UserQuestionAnswer) error {
	if sess == nil {
		return Rejected(RejectionDisposed, "session is nil")
	}
	ins, ok := InspectSession(sess)
	if !ok {
		return UnsupportedError("answer_question", "session does not support interactive questions")
	}
	return ins.AnswerQuestion(ctx, requestID, answer)
}

// NewQuestionRequestedEvent builds an EventInteractionRequested carrying both the full multi-question
// UserQuestionPrompt and first-question convenience fields for single-question consumers.
func NewQuestionRequestedEvent(prompt UserQuestionPrompt) EventKind {
	cp := CloneQuestionPrompt(prompt)
	ev := EventKind{
		Type:           EventInteractionRequested,
		RequestID:      cp.RequestID,
		QuestionPrompt: &cp,
	}
	if len(cp.Questions) > 0 {
		q0 := cp.Questions[0]
		ev.QuestionText = q0.Question
		ev.Header = q0.Header
		ev.MultiSelect = q0.MultiSelect
		ev.AllowCustom = q0.AllowOther || len(q0.Options) == 0
		opts := make([]InteractionOption, 0, len(q0.Options))
		for _, o := range q0.Options {
			opts = append(opts, InteractionOption{
				ID:          o.ID,
				Label:       o.Label,
				Description: o.Description,
				Warning:     o.Warning,
			})
		}
		ev.Options = opts
	}
	return ev
}

// FormatQuestionItemValues validates selected option IDs against q.Options and returns resolved option labels + custom text.
func FormatQuestionItemValues(q UserQuestionItem, ans QuestionItemAnswer) ([]string, error) {
	var vals []string
	for _, sel := range ans.Selected {
		if len(q.Options) == 0 {
			vals = append(vals, sel)
			continue
		}
		idx := slices.IndexFunc(q.Options, func(o UserQuestionOption) bool {
			return o.ID == sel || o.Label == sel
		})
		if idx < 0 {
			return nil, Rejected(RejectionUnsupported, fmt.Sprintf("question %q has no option %q", q.ID, sel))
		}
		vals = append(vals, q.Options[idx].Label)
	}
	if ans.Text != "" {
		if len(q.Options) > 0 && !q.AllowOther {
			return nil, Rejected(RejectionUnsupported, fmt.Sprintf("question %q does not accept custom free-text replies", q.ID))
		}
		vals = append(vals, ans.Text)
	}
	return vals, nil
}

// FormatQuestionItemText formats one QuestionItemAnswer into a single string (comma-joining multi-select choices).
func FormatQuestionItemText(q UserQuestionItem, ans QuestionItemAnswer) (string, error) {
	vals, err := FormatQuestionItemValues(q, ans)
	if err != nil {
		return "", err
	}
	return strings.Join(vals, ", "), nil
}

// InteractionDecisionToQuestionAnswer converts a single-question InteractionDecision into a UserQuestionAnswer.
func InteractionDecisionToQuestionAnswer(dec InteractionDecision) UserQuestionAnswer {
	switch dec.Kind {
	case InteractionSelect:
		return UserQuestionAnswer{
			Answers: map[string]QuestionItemAnswer{"": {Selected: []string{dec.OptionID}}},
		}
	case InteractionSelectMany:
		return UserQuestionAnswer{
			Answers: map[string]QuestionItemAnswer{"": {Selected: slices.Clone(dec.OptionIDs)}},
		}
	case InteractionCustom:
		return UserQuestionAnswer{
			Answers: map[string]QuestionItemAnswer{"": {Text: dec.Text}},
		}
	default:
		return UserQuestionAnswer{Declined: true}
	}
}

// QuestionAnswerToInteractionDecision projects a UserQuestionAnswer into a single-question InteractionDecision.
func QuestionAnswerToInteractionDecision(prompt *UserQuestionPrompt, ans UserQuestionAnswer) InteractionDecision {
	if ans.Declined || len(ans.Answers) == 0 {
		return InteractionDecision{Kind: InteractionCancel}
	}
	var item QuestionItemAnswer
	found := false
	if prompt != nil && len(prompt.Questions) > 0 {
		if v, ok := ans.Answers[prompt.Questions[0].ID]; ok {
			item, found = v, true
		}
	}
	if !found {
		for _, k := range slices.Sorted(maps.Keys(ans.Answers)) {
			item = ans.Answers[k]
			break
		}
	}
	switch {
	case len(item.Selected) > 1:
		return InteractionDecision{Kind: InteractionSelectMany, OptionIDs: slices.Clone(item.Selected)}
	case len(item.Selected) == 1 && item.Text == "":
		return InteractionDecision{Kind: InteractionSelect, OptionID: item.Selected[0]}
	case item.Text != "":
		return InteractionDecision{Kind: InteractionCustom, Text: item.Text}
	default:
		return InteractionDecision{Kind: InteractionCancel}
	}
}

// RemoteDispatchMeta carries structured metadata for remote machine dispatch.
type RemoteDispatchMeta struct {
	SessionID       *string
	RepoRef         *string
	Branch          *string
	BaseRef         *string
	McpSessionToken *string
}

func (m RemoteDispatchMeta) String() string {
	tok := "<nil>"
	if m.McpSessionToken != nil {
		tok = "[REDACTED]"
	}
	return fmt.Sprintf("RemoteDispatchMeta{SessionID:%v RepoRef:%v Branch:%v BaseRef:%v McpSessionToken:%s}",
		m.SessionID, m.RepoRef, m.Branch, m.BaseRef, tok)
}

func (m RemoteDispatchMeta) LogValue() slog.Value {
	tok := ""
	if m.McpSessionToken != nil {
		tok = "[REDACTED]"
	}
	return slog.GroupValue(
		slog.String("session_id", derefStr(m.SessionID)),
		slog.String("repo_ref", derefStr(m.RepoRef)),
		slog.String("branch", derefStr(m.Branch)),
		slog.String("base_ref", derefStr(m.BaseRef)),
		slog.String("mcp_session_token", tok),
	)
}

type partialInputKey struct {
	path  string
	index uint64
}

type partialInputState struct {
	id      string
	content strings.Builder
}

// Frames extracts supplemental voyage events from raw wire frames.
type Frames struct {
	partialInputs map[partialInputKey]*partialInputState
}

func (f *Frames) Extras(kind string, path []string, raw json.RawMessage) []json.RawMessage {
	obj := decodeJSONObj(raw)
	if obj == nil {
		return nil
	}
	var events []json.RawMessage
	switch kind {
	case "system/init":
		if model, ok := getStringField(obj, "model"); ok {
			events = append(events, mustJSON(struct {
				Kind  string `json:"kind"`
				Model string `json:"model"`
			}{Kind: "model", Model: model}))
		}
	case "assistant":
		if msg := decodeJSONObj(obj["message"]); msg != nil {
			if model, ok := getStringField(msg, "model"); ok {
				events = append(events, mustJSON(struct {
					Kind  string `json:"kind"`
					Model string `json:"model"`
				}{Kind: "model", Model: model}))
			}
		}
	case "system/task_started":
		taskType := obj["task_type"]
		if s, ok := getStringField(obj, "task_type"); ok && s == "local_agent" {
			taskType = json.RawMessage(`"agent"`)
		}
		events = append(events, mustJSON(struct {
			Kind     string          `json:"kind"`
			TaskID   json.RawMessage `json:"taskId"`
			TaskKind json.RawMessage `json:"taskKind"`
			Label    json.RawMessage `json:"label"`
		}{
			Kind:     "task_started",
			TaskID:   rawOrNull(obj["task_id"]),
			TaskKind: rawOrNull(taskType),
			Label:    rawOrNull(obj["description"]),
		}))
	case "system/task_progress":
		events = append(events, mustJSON(struct {
			Kind    string          `json:"kind"`
			TaskID  json.RawMessage `json:"taskId"`
			Status  string          `json:"status"`
			Summary json.RawMessage `json:"summary"`
		}{
			Kind:    "task_updated",
			TaskID:  rawOrNull(obj["task_id"]),
			Status:  "running",
			Summary: rawOrNull(obj["description"]),
		}))
	case "system/task_notification":
		status := obj["status"]
		if s, ok := getStringField(obj, "status"); ok && s == "killed" {
			status = json.RawMessage(`"stopped"`)
		}
		events = append(events, mustJSON(struct {
			Kind    string          `json:"kind"`
			TaskID  json.RawMessage `json:"taskId"`
			Status  json.RawMessage `json:"status"`
			Summary json.RawMessage `json:"summary"`
		}{
			Kind:    "task_ended",
			TaskID:  rawOrNull(obj["task_id"]),
			Status:  rawOrNull(status),
			Summary: rawOrNull(obj["summary"]),
		}))
	case "session/update/tool_call_update":
		if u := decodeJSONObj(obj["update"]); u != nil {
			if input, ok := u["rawInput"]; ok && !isJSONNull(input) {
				events = append(events, mustJSON(struct {
					Kind   string          `json:"kind"`
					CallID json.RawMessage `json:"callId"`
					Input  string          `json:"input"`
				}{
					Kind:   "tool_call_input",
					CallID: rawOrNull(u["toolCallId"]),
					Input:  compactJSON(input),
				}))
			}
		}
	case "stream_event":
		ev := decodeJSONObj(obj["event"])
		if ev == nil {
			return nil
		}
		idx, _ := getUint64Field(ev, "index")
		key := partialInputKey{path: strings.Join(path, "\x00"), index: idx}
		evType, _ := getStringField(ev, "type")
		switch evType {
		case "content_block_start":
			block := decodeJSONObj(ev["content_block"])
			if bt, _ := getStringField(block, "type"); bt == "tool_use" {
				if id, ok := getStringField(block, "id"); ok {
					if f.partialInputs == nil {
						f.partialInputs = make(map[partialInputKey]*partialInputState)
					}
					f.partialInputs[key] = &partialInputState{id: id}
					events = append(events, mustJSON(struct {
						Kind   string          `json:"kind"`
						CallID string          `json:"callId"`
						Tool   json.RawMessage `json:"tool"`
					}{
						Kind:   "tool_call_started",
						CallID: id,
						Tool:   rawOrNull(block["name"]),
					}))
				}
			}
		case "content_block_delta":
			if st, ok := f.partialInputs[key]; ok {
				if delta := decodeJSONObj(ev["delta"]); delta != nil {
					if chunk, ok := getStringField(delta, "partial_json"); ok && chunk != "" {
						st.content.WriteString(chunk)
						events = append(events, mustJSON(struct {
							Kind   string `json:"kind"`
							CallID string `json:"callId"`
							Delta  string `json:"delta"`
						}{
							Kind:   "tool_call_input_delta",
							CallID: st.id,
							Delta:  chunk,
						}))
					}
				}
			}
		case "content_block_stop":
			if st, ok := f.partialInputs[key]; ok {
				delete(f.partialInputs, key)
				if st.content.Len() > 0 {
					events = append(events, mustJSON(struct {
						Kind   string `json:"kind"`
						CallID string `json:"callId"`
						Input  string `json:"input"`
					}{
						Kind:   "tool_call_input",
						CallID: st.id,
						Input:  st.content.String(),
					}))
				}
			}
		}
	}
	return events
}

// ClassifyFailure maps an error/failure reason string into a coarse failure class.
func ClassifyFailure(reason string) string {
	return string(ParseFailure(reason).Class)
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func rawOrNull(r json.RawMessage) json.RawMessage {
	if len(bytes.TrimSpace(r)) == 0 {
		return json.RawMessage("null")
	}
	return r
}

func isJSONNull(r json.RawMessage) bool {
	t := bytes.TrimSpace(r)
	return len(t) == 0 || bytes.Equal(t, []byte("null"))
}

func compactJSON(r json.RawMessage) string {
	var buf bytes.Buffer
	if err := json.Compact(&buf, r); err != nil {
		return string(r)
	}
	return buf.String()
}
