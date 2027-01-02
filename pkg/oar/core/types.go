package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/pkg/oar/mcp"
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
	AllowedRules            []string
	OnAllowRule             func(ruleKey string)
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
	Kind      McpServerKind
	Name      string
	Command   string
	Args      []string
	Env       []EnvVar
	Cwd       *string
	URL       string
	Headers   []EnvVar
	Stateless bool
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
			Name      string      `json:"name"`
			URL       string      `json:"url"`
			Headers   [][2]string `json:"headers"`
			Stateless bool        `json:"stateless,omitempty"`
		}
		return json.Marshal(wire{Name: s.Name, URL: s.URL, Headers: hdrs, Stateless: s.Stateless})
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
		Name      string      `json:"name"`
		Command   *string     `json:"command"`
		Args      []string    `json:"args"`
		Env       [][2]string `json:"env"`
		Cwd       *string     `json:"cwd"`
		URL       *string     `json:"url"`
		Headers   [][2]string `json:"headers"`
		Stateless bool        `json:"stateless"`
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
			Kind:      McpServerHttp,
			Name:      raw.Name,
			URL:       *raw.URL,
			Headers:   hdrs,
			Stateless: raw.Stateless,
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
			if strings.EqualFold(h.Key, mcp.HeaderProtocolVersion) {
				continue
			}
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
// It stores stateless mode on McpServer.Stateless rather than injecting a static
// MCP-Protocol-Version header, which would collide with standard MCP initialize handshakes.
func McpServerFromConfig(cfg *mcp.McpServerConfig) McpServer {
	pairs := make([]EnvVar, 0, len(cfg.Transport.Headers))
	stateless := cfg.Transport.Stateless
	for k, v := range cfg.Transport.Headers {
		if strings.EqualFold(k, mcp.HeaderProtocolVersion) {
			if strings.TrimSpace(v) == mcp.ProtocolStateless {
				stateless = true
			}
			continue
		}
		pairs = append(pairs, EnvVar{Key: k, Value: v})
	}
	return McpServer{
		Kind:      McpServerHttp,
		Name:      cfg.Name,
		URL:       cfg.Transport.URL,
		Headers:   pairs,
		Stateless: stateless,
	}
}

// ToMcpConfig converts an HTTP McpServer into a transport-agnostic mcp.McpServerConfig.
func (s McpServer) ToMcpConfig() *mcp.McpServerConfig {
	if s.Kind != McpServerHttp && !(s.Kind == 0 && s.URL != "") {
		return nil
	}
	hdrs := make(map[string]string, len(s.Headers))
	stateless := s.Stateless
	for _, h := range s.Headers {
		if strings.EqualFold(h.Key, mcp.HeaderProtocolVersion) {
			if strings.TrimSpace(h.Value) == mcp.ProtocolStateless {
				stateless = true
			}
			continue
		}
		hdrs[h.Key] = h.Value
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
