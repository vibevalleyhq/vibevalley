package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/kit/oar/mcp"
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
	Resume             bool `json:"resume"`
	Steer              bool `json:"steer"`
	Queue              bool `json:"queue"`
	PermissionRequests bool `json:"permission_requests"`
	ModelSelection     bool `json:"model_selection"`
	Subagents          bool `json:"subagents"`
	Usage              bool `json:"usage"`
	ConfigOptions      bool `json:"config_options"`
}

// ModelInfo describes one selectable model exposed by a runtime.
type ModelInfo struct {
	ID            string   `json:"id"`
	DisplayName   string   `json:"display_name"`
	EffortLevels  []string `json:"effort_levels"`
	DefaultEffort *string  `json:"default_effort"`
	IsDefault     bool     `json:"is_default"`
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

// Effective returns PermissionAsk when m is empty.
func (m PermissionMode) Effective() PermissionMode {
	if m == "" {
		return PermissionAsk
	}
	return m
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

// EnvVar is a key-value environment pair preserving order.
type EnvVar struct {
	Key   string
	Value string
}

// SessionOptions configures Runtime.Open.
type SessionOptions struct {
	BaselineTimeout       *time.Duration
	RequestTimeout        *time.Duration
	BinPath               string
	BaseEnv               []EnvVar
	HasBaseEnv            bool
	UnsetEnv              []string
	Name                  *string
	ServiceTier           *string
	AdditionalDirectories []string
	OutputSchema          json.RawMessage
	LaunchArgs            []string
	AllowedTools          []string
	Cwd                   string
	Model                 *string
	Resume                *string
	PermissionMode        PermissionMode
	AppendSystemPrompt    *string
	Env                   []EnvVar
	RecordTo              string
	Effort                *string
	McpServers            []McpServer
	DisallowedTools       []string
	SystemPrompt          *string
	RemoteDispatch        *RemoteDispatchMeta
	TraceID               *string
}

// TurnOptions carries per-turn metadata.
type TurnOptions struct {
	TraceID *string
}

// RefusableOption identifies an option a runtime may explicitly refuse.
type RefusableOption string

const (
	OptSystemPrompt          RefusableOption = "systemPrompt"
	OptAppendSystemPrompt    RefusableOption = "appendSystemPrompt"
	OptEffort                RefusableOption = "effort"
	OptDisallowedTools       RefusableOption = "disallowedTools"
	OptAllowedTools          RefusableOption = "allowedTools"
	OptName                  RefusableOption = "name"
	OptServiceTier           RefusableOption = "serviceTier"
	OptAdditionalDirectories RefusableOption = "additionalDirectories"
	OptOutputSchema          RefusableOption = "outputSchema"
	OptLaunchArgs            RefusableOption = "launchArgs"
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

// FileChangeKind describes how a file changed.
type FileChangeKind string

const (
	FileCreated  FileChangeKind = "Created"
	FileModified FileChangeKind = "Modified"
	FileDeleted  FileChangeKind = "Deleted"
)

// StopReason explains why a turn finished.
type StopReason string

const (
	StopCompleted StopReason = "Completed"
	StopAborted   StopReason = "Aborted"
	StopMaxTurns  StopReason = "MaxTurns"
	StopError     StopReason = "Error"
)

// Usage holds per-turn token and cost metrics.
type Usage struct {
	InputTokens         *uint64  `json:"input_tokens"`
	OutputTokens        *uint64  `json:"output_tokens"`
	CostUSD             *float64 `json:"cost_usd"`
	CacheReadTokens     *uint64  `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens    *uint64  `json:"cache_write_tokens,omitempty"`
	ReasoningTokens     *uint64  `json:"reasoning_tokens,omitempty"`
	ContextUsedTokens   *uint64  `json:"context_used_tokens,omitempty"`
	ContextWindowTokens *uint64  `json:"context_window_tokens,omitempty"`
}

// PermissionDecisionKind discriminates PermissionDecision variants.
type PermissionDecisionKind string

const (
	DecisionAllowOnce   PermissionDecisionKind = "AllowOnce"
	DecisionAllowAlways PermissionDecisionKind = "AllowAlways"
	DecisionDeny        PermissionDecisionKind = "Deny"
)

// PermissionDecision answers a PermissionRequested or PlanProposed event.
type PermissionDecision struct {
	Kind    PermissionDecisionKind
	Message *string
}

func AllowOnce() PermissionDecision   { return PermissionDecision{Kind: DecisionAllowOnce} }
func AllowAlways() PermissionDecision { return PermissionDecision{Kind: DecisionAllowAlways} }
func Deny(message *string) PermissionDecision {
	return PermissionDecision{Kind: DecisionDeny, Message: message}
}

func (d PermissionDecision) MarshalJSON() ([]byte, error) {
	switch d.Kind {
	case DecisionAllowOnce:
		return json.Marshal("AllowOnce")
	case DecisionAllowAlways:
		return json.Marshal("AllowAlways")
	case DecisionDeny:
		type payload struct {
			Message *string `json:"message"`
		}
		return json.Marshal(struct {
			Deny payload `json:"Deny"`
		}{Deny: payload{Message: d.Message}})
	default:
		return json.Marshal("AllowOnce")
	}
}

func (d *PermissionDecision) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		switch PermissionDecisionKind(s) {
		case DecisionAllowOnce, DecisionAllowAlways:
			*d = PermissionDecision{Kind: PermissionDecisionKind(s)}
			return nil
		default:
			return fmt.Errorf("unknown PermissionDecision %q", s)
		}
	}
	var raw struct {
		Deny *struct {
			Message *string `json:"message"`
		} `json:"Deny"`
	}
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return err
	}
	if raw.Deny != nil {
		*d = PermissionDecision{Kind: DecisionDeny, Message: raw.Deny.Message}
		return nil
	}
	return fmt.Errorf("invalid PermissionDecision JSON: %s", string(trimmed))
}

// InteractionOption is one choice presented in InteractionRequested.
type InteractionOption struct {
	ID          string  `json:"id"`
	Label       string  `json:"label"`
	Description *string `json:"description,omitempty"`
	Kind        *string `json:"kind,omitempty"`
	Warning     *string `json:"warning,omitempty"`
}

// InteractionDecisionKind discriminates InteractionDecision variants.
type InteractionDecisionKind string

const (
	InteractionSelect     InteractionDecisionKind = "select"
	InteractionSelectMany InteractionDecisionKind = "select_many"
	InteractionCustom     InteractionDecisionKind = "custom"
	InteractionCancel     InteractionDecisionKind = "cancel"
)

// InteractionDecision answers an InteractionRequested event.
type InteractionDecision struct {
	Kind      InteractionDecisionKind `json:"kind"`
	OptionID  string                  `json:"option_id,omitempty"`
	OptionIDs []string                `json:"option_ids,omitempty"`
	Text      string                  `json:"text,omitempty"`
}

func (d InteractionDecision) MarshalJSON() ([]byte, error) {
	switch d.Kind {
	case InteractionSelect:
		return json.Marshal(struct {
			Kind     InteractionDecisionKind `json:"kind"`
			OptionID string                  `json:"option_id"`
		}{Kind: InteractionSelect, OptionID: d.OptionID})
	case InteractionSelectMany:
		ids := d.OptionIDs
		if ids == nil {
			ids = []string{}
		}
		return json.Marshal(struct {
			Kind      InteractionDecisionKind `json:"kind"`
			OptionIDs []string                `json:"option_ids"`
		}{Kind: InteractionSelectMany, OptionIDs: ids})
	case InteractionCustom:
		return json.Marshal(struct {
			Kind InteractionDecisionKind `json:"kind"`
			Text string                  `json:"text"`
		}{Kind: InteractionCustom, Text: d.Text})
	case InteractionCancel:
		return json.Marshal(struct {
			Kind InteractionDecisionKind `json:"kind"`
		}{Kind: InteractionCancel})
	default:
		return json.Marshal(struct {
			Kind InteractionDecisionKind `json:"kind"`
		}{Kind: InteractionCancel})
	}
}

// ImageData is a base64-encoded image returned by a tool call.
type ImageData struct {
	MediaType string `json:"mediaType"`
	Data      string `json:"data"`
}

// SlashCommand describes one `/name` command supported by a runtime.
type SlashCommand struct {
	Name         string `json:"name"`
	Description  string `json:"description,omitempty"`
	ArgumentHint string `json:"argumentHint,omitempty"`
}

// SubagentStatus reports the lifecycle state of a child agent.
type SubagentStatus string

const (
	SubagentPendingInit SubagentStatus = "pendingInit"
	SubagentRunning     SubagentStatus = "running"
	SubagentInterrupted SubagentStatus = "interrupted"
	SubagentCompleted   SubagentStatus = "completed"
	SubagentErrored     SubagentStatus = "errored"
	SubagentShutdown    SubagentStatus = "shutdown"
	SubagentNotFound    SubagentStatus = "notFound"
)

// SubagentPlanStatus reports the status of one step in a subagent plan.
type SubagentPlanStatus string

const (
	SubagentPlanPending    SubagentPlanStatus = "pending"
	SubagentPlanInProgress SubagentPlanStatus = "inProgress"
	SubagentPlanCompleted  SubagentPlanStatus = "completed"
)

// SubagentPlanStep is one item in a subagent's plan.
type SubagentPlanStep struct {
	Step   string             `json:"step"`
	Status SubagentPlanStatus `json:"status"`
}

// SubagentSnapshot captures the resolved status of a child thread.
type SubagentSnapshot struct {
	ParentThreadID *string
	AgentName      *string
	Status         *SubagentStatus
	Message        *string
}

func SubagentSnapshotUnsupported() *AgentError {
	return UnsupportedError("read_subagent", "runtime cannot read a saved child thread")
}

// SwarmMemberState describes a native swarm member's state.
type SwarmMemberState string

const (
	SwarmWorking SwarmMemberState = "working"
	SwarmWaiting SwarmMemberState = "waiting"
	SwarmStopped SwarmMemberState = "stopped"
	SwarmKilled  SwarmMemberState = "killed"
)

type SwarmMember struct {
	Name           string           `json:"name"`
	ConversationID string           `json:"conversationId"`
	Role           string           `json:"role"`
	State          SwarmMemberState `json:"state"`
	WakeMode       *string          `json:"wakeMode,omitempty"`
	WaitSince      *uint64          `json:"waitSince,omitempty"`
	LastReadSeq    *uint64          `json:"lastReadSeq,omitempty"`
	Model          *string          `json:"model,omitempty"`
	WorkspaceMode  *string          `json:"workspaceMode,omitempty"`
	Workspace      *string          `json:"workspace,omitempty"`
	DiffAdded      *uint64          `json:"diffAdded,omitempty"`
	DiffRemoved    *uint64          `json:"diffRemoved,omitempty"`
	Task           *string          `json:"task,omitempty"`
}

type SwarmPlanThread struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Goal  *string  `json:"goal,omitempty"`
	Tasks []string `json:"tasks"`
}

type SwarmPlan struct {
	GoalTitle *string           `json:"goalTitle,omitempty"`
	GoalLine  *string           `json:"goalLine,omitempty"`
	Tasks     map[string]string `json:"tasks"`
	Threads   []SwarmPlanThread `json:"threads"`
}

type SwarmMessage struct {
	Seq   uint64  `json:"seq"`
	Agent string  `json:"agent"`
	Text  string  `json:"text"`
	Time  string  `json:"time"`
	Kind  *string `json:"kind,omitempty"`
}

type SwarmSnapshot struct {
	SwarmID       string         `json:"swarmId"`
	Title         *string        `json:"title,omitempty"`
	CreatedAt     *string        `json:"createdAt,omitempty"`
	Members       []SwarmMember  `json:"members"`
	WorkingCount  uint32         `json:"workingCount"`
	WaitingCount  uint32         `json:"waitingCount"`
	StoppedCount  uint32         `json:"stoppedCount"`
	KilledCount   uint32         `json:"killedCount"`
	Plan          *SwarmPlan     `json:"plan,omitempty"`
	Messages      []SwarmMessage `json:"messages"`
	TotalMessages uint64         `json:"totalMessages"`
}

type ChildToolCall struct {
	Name    string  `json:"name"`
	Summary *string `json:"summary,omitempty"`
}

type ChildTranscriptStep struct {
	StepIndex       uint64          `json:"stepIndex"`
	Source          string          `json:"source"`
	Kind            string          `json:"kind"`
	Status          *string         `json:"status,omitempty"`
	CreatedAt       *string         `json:"createdAt,omitempty"`
	Model           *string         `json:"model,omitempty"`
	InputTokens     *uint64         `json:"inputTokens,omitempty"`
	CacheReadTokens *uint64         `json:"cacheReadTokens,omitempty"`
	OutputTokens    *uint64         `json:"outputTokens,omitempty"`
	Thinking        *string         `json:"thinking,omitempty"`
	Content         *string         `json:"content,omitempty"`
	Error           *string         `json:"error,omitempty"`
	ToolCalls       []ChildToolCall `json:"toolCalls"`
}

// ToolAction classifies a tool call into a coarse category.
type ToolAction string

const (
	ToolActionRunCommand ToolAction = "RunCommand"
	ToolActionReadFile   ToolAction = "ReadFile"
	ToolActionEditFile   ToolAction = "EditFile"
	ToolActionSearch     ToolAction = "Search"
	ToolActionWeb        ToolAction = "Web"
	ToolActionMcp        ToolAction = "Mcp"
	ToolActionWait       ToolAction = "Wait"
	ToolActionOther      ToolAction = "Other"
)

// ClassifyToolAction mirrors Rust's `tool_action(name, input)`.
func ClassifyToolAction(name string, input json.RawMessage) ToolAction {
	if len(input) > 0 {
		var probe struct {
			Kind string `json:"kind"`
			Tool string `json:"tool"`
		}
		if json.Unmarshal(input, &probe) == nil {
			switch probe.Kind {
			case "execute":
				return ToolActionRunCommand
			case "read":
				return ToolActionReadFile
			case "edit", "write", "append", "delete", "move":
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
	switch name {
	case "Bash", "BashOutput", "shell", "exec_command", "local_shell", "commandExecution",
		"execute", "run_command", "command_status", "send_command_input":
		return ToolActionRunCommand
	case "Read", "NotebookRead", "read_file", "read", "view_file", "view_file_outline", "view_code_item":
		return ToolActionReadFile
	case "Edit", "Write", "MultiEdit", "NotebookEdit", "apply_patch", "fileChange", "edit",
		"edit_file", "write", "write_file", "create_file", "delete", "move", "write_to_file",
		"replace_file_content", "multi_replace_file_content":
		return ToolActionEditFile
	case "Grep", "Glob", "LS", "search", "grep_search", "find_by_name", "list_dir":
		return ToolActionSearch
	case "WebFetch", "WebSearch", "web_search", "webSearch", "fetch", "read_url_content", "search_web":
		return ToolActionWeb
	case "mcpToolCall":
		return ToolActionMcp
	}
	if strings.HasPrefix(name, "mcp__") || strings.HasPrefix(name, "mcp:") {
		return ToolActionMcp
	}
	return ToolActionOther
}

// EventType is the serde "type" tag of EventKind.
type EventType string

const (
	EventSessionStarted        EventType = "session_started"
	EventTurnStarted           EventType = "turn_started"
	EventTextDelta             EventType = "text_delta"
	EventThinkingDelta         EventType = "thinking_delta"
	EventToolCallStarted       EventType = "tool_call_started"
	EventToolCallFinished      EventType = "tool_call_finished"
	EventSubagentSpawned       EventType = "subagent_spawned"
	EventSubagentWait          EventType = "subagent_wait"
	EventSubagentMessage       EventType = "subagent_message"
	EventSubagentPlanUpdated   EventType = "subagent_plan_updated"
	EventSubagentStatusChanged EventType = "subagent_status_changed"
	EventFileChanged           EventType = "file_changed"
	EventPermissionRequested   EventType = "permission_requested"
	EventPermissionResolved    EventType = "permission_resolved"
	EventInteractionRequested  EventType = "interaction_requested"
	EventInteractionResolved   EventType = "interaction_resolved"
	EventQuestion              EventType = "question"
	EventPlanProposed          EventType = "plan_proposed"
	EventPermissionModeChanged EventType = "permission_mode_changed"
	EventCommandsAvailable     EventType = "commands_available"
	EventToolImages            EventType = "tool_images"
	EventHookNotice            EventType = "hook_notice"
	EventContextCompacted      EventType = "context_compacted"
	EventTurnFinished          EventType = "turn_finished"
	EventError                 EventType = "error"
	EventSessionEnded          EventType = "session_ended"
)

// Event is one fact emitted by a session with strictly increasing seq.
type Event struct {
	Seq       uint64    `json:"seq"`
	AgentPath []string  `json:"agent_path"`
	AtMs      uint64    `json:"at_ms"`
	Kind      EventKind `json:"kind"`
}

// EventKind is a tagged union matching Rust's `#[serde(tag = "type", rename_all = "snake_case")] EventKind`.
type EventKind struct {
	Type EventType `json:"type"`

	// SessionStarted
	SessionID string  `json:"session_id,omitempty"`
	Model     *string `json:"model,omitempty"`

	// TurnStarted
	Prompt string `json:"prompt,omitempty"`

	// TextDelta, ThinkingDelta, SubagentMessage, Question
	Text string `json:"text,omitempty"`

	// ToolCallStarted, ToolCallFinished, ToolImages
	ID     string          `json:"id,omitempty"`
	Name   string          `json:"name,omitempty"`
	Input  json.RawMessage `json:"input,omitempty"`
	OK     bool            `json:"ok,omitempty"`
	Output string          `json:"output,omitempty"`

	// Subagent*
	ParentThreadID string             `json:"parent_thread_id,omitempty"`
	ThreadID       string             `json:"thread_id,omitempty"`
	Task           *string            `json:"task,omitempty"`
	AgentName      *string            `json:"agent_name,omitempty"`
	CallID         string             `json:"call_id,omitempty"`
	Targets        []string           `json:"targets,omitempty"`
	Waiting        bool               `json:"waiting,omitempty"`
	TurnID         string             `json:"turn_id,omitempty"`
	TurnIDOpt      *string            `json:"-"` // used for SubagentStatusChanged nullable turn_id
	Steps          []SubagentPlanStep `json:"steps,omitempty"`
	Status         SubagentStatus     `json:"status,omitempty"`
	MessageOpt     *string            `json:"-"` // used for SubagentStatusChanged nullable message

	// FileChanged
	Path   string         `json:"path,omitempty"`
	Change FileChangeKind `json:"change,omitempty"`

	// PermissionRequested / PermissionResolved / PlanProposed / Interaction*
	RequestID           string               `json:"request_id,omitempty"`
	Tool                string               `json:"tool,omitempty"`
	Summary             string               `json:"summary,omitempty"`
	PermissionDecision  *PermissionDecision  `json:"-"`
	QuestionText        string               `json:"question,omitempty"`
	Options             []InteractionOption  `json:"options,omitempty"`
	AllowCustom         bool                 `json:"allow_custom,omitempty"`
	Header              *string              `json:"header,omitempty"`
	MultiSelect         bool                 `json:"multi_select,omitempty"`
	InteractionDecision *InteractionDecision `json:"-"`
	Plan                string               `json:"plan,omitempty"`

	// PermissionModeChanged
	Mode PermissionMode `json:"mode,omitempty"`

	// CommandsAvailable
	Commands []SlashCommand `json:"commands,omitempty"`

	// ToolImages
	Images []ImageData `json:"images,omitempty"`

	// HookNotice
	Hook    string `json:"hook,omitempty"`
	Blocked bool   `json:"blocked,omitempty"`

	// ContextCompacted
	Trigger      string  `json:"trigger,omitempty"`
	TokensBefore *uint64 `json:"tokens_before,omitempty"`
	TokensAfter  *uint64 `json:"tokens_after,omitempty"`

	// TurnFinished
	Reason StopReason `json:"reason,omitempty"`
	Usage  Usage      `json:"-"`

	// Error / HookNotice message
	Message string     `json:"message,omitempty"`
	Code    *ErrorCode `json:"code,omitempty"`
}

func (k EventKind) MarshalJSON() ([]byte, error) {
	switch k.Type {
	case EventSessionStarted:
		return json.Marshal(struct {
			Type      EventType `json:"type"`
			SessionID string    `json:"session_id"`
			Model     *string   `json:"model"`
		}{Type: k.Type, SessionID: k.SessionID, Model: k.Model})
	case EventTurnStarted:
		return json.Marshal(struct {
			Type   EventType `json:"type"`
			Prompt string    `json:"prompt"`
		}{Type: k.Type, Prompt: k.Prompt})
	case EventTextDelta, EventThinkingDelta, EventQuestion:
		return json.Marshal(struct {
			Type EventType `json:"type"`
			Text string    `json:"text"`
		}{Type: k.Type, Text: k.Text})
	case EventToolCallStarted:
		in := k.Input
		if len(bytes.TrimSpace(in)) == 0 {
			in = json.RawMessage("null")
		}
		return json.Marshal(struct {
			Type  EventType       `json:"type"`
			ID    string          `json:"id"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		}{Type: k.Type, ID: k.ID, Name: k.Name, Input: in})
	case EventToolCallFinished:
		return json.Marshal(struct {
			Type   EventType `json:"type"`
			ID     string    `json:"id"`
			OK     bool      `json:"ok"`
			Output string    `json:"output"`
		}{Type: k.Type, ID: k.ID, OK: k.OK, Output: k.Output})
	case EventSubagentSpawned:
		return json.Marshal(struct {
			Type           EventType `json:"type"`
			ParentThreadID string    `json:"parent_thread_id"`
			ThreadID       string    `json:"thread_id"`
			Task           *string   `json:"task"`
			AgentName      *string   `json:"agent_name"`
		}{Type: k.Type, ParentThreadID: k.ParentThreadID, ThreadID: k.ThreadID, Task: k.Task, AgentName: k.AgentName})
	case EventSubagentWait:
		targets := k.Targets
		if targets == nil {
			targets = []string{}
		}
		return json.Marshal(struct {
			Type     EventType `json:"type"`
			ThreadID string    `json:"thread_id"`
			CallID   string    `json:"call_id"`
			Targets  []string  `json:"targets"`
			Waiting  bool      `json:"waiting"`
		}{Type: k.Type, ThreadID: k.ThreadID, CallID: k.CallID, Targets: targets, Waiting: k.Waiting})
	case EventSubagentMessage:
		return json.Marshal(struct {
			Type     EventType `json:"type"`
			ThreadID string    `json:"thread_id"`
			TurnID   string    `json:"turn_id"`
			Text     string    `json:"text"`
		}{Type: k.Type, ThreadID: k.ThreadID, TurnID: k.TurnID, Text: k.Text})
	case EventSubagentPlanUpdated:
		steps := k.Steps
		if steps == nil {
			steps = []SubagentPlanStep{}
		}
		return json.Marshal(struct {
			Type     EventType          `json:"type"`
			ThreadID string             `json:"thread_id"`
			TurnID   string             `json:"turn_id"`
			Steps    []SubagentPlanStep `json:"steps"`
		}{Type: k.Type, ThreadID: k.ThreadID, TurnID: k.TurnID, Steps: steps})
	case EventSubagentStatusChanged:
		return json.Marshal(struct {
			Type     EventType      `json:"type"`
			ThreadID string         `json:"thread_id"`
			TurnID   *string        `json:"turn_id"`
			Status   SubagentStatus `json:"status"`
			Message  *string        `json:"message"`
		}{Type: k.Type, ThreadID: k.ThreadID, TurnID: k.TurnIDOpt, Status: k.Status, Message: k.MessageOpt})
	case EventFileChanged:
		return json.Marshal(struct {
			Type   EventType      `json:"type"`
			Path   string         `json:"path"`
			Change FileChangeKind `json:"change"`
		}{Type: k.Type, Path: k.Path, Change: k.Change})
	case EventPermissionRequested:
		in := k.Input
		if len(bytes.TrimSpace(in)) == 0 {
			in = json.RawMessage("null")
		}
		return json.Marshal(struct {
			Type      EventType       `json:"type"`
			RequestID string          `json:"request_id"`
			Tool      string          `json:"tool"`
			Input     json.RawMessage `json:"input"`
			Summary   string          `json:"summary"`
		}{Type: k.Type, RequestID: k.RequestID, Tool: k.Tool, Input: in, Summary: k.Summary})
	case EventPermissionResolved:
		dec := AllowOnce()
		if k.PermissionDecision != nil {
			dec = *k.PermissionDecision
		}
		return json.Marshal(struct {
			Type      EventType          `json:"type"`
			RequestID string             `json:"request_id"`
			Decision  PermissionDecision `json:"decision"`
		}{Type: k.Type, RequestID: k.RequestID, Decision: dec})
	case EventInteractionRequested:
		opts := k.Options
		if opts == nil {
			opts = []InteractionOption{}
		}
		return json.Marshal(struct {
			Type        EventType           `json:"type"`
			RequestID   string              `json:"request_id"`
			Question    string              `json:"question"`
			Options     []InteractionOption `json:"options"`
			AllowCustom bool                `json:"allow_custom"`
			Header      *string             `json:"header,omitempty"`
			MultiSelect bool                `json:"multi_select"`
		}{
			Type:        k.Type,
			RequestID:   k.RequestID,
			Question:    k.QuestionText,
			Options:     opts,
			AllowCustom: k.AllowCustom,
			Header:      k.Header,
			MultiSelect: k.MultiSelect,
		})
	case EventInteractionResolved:
		dec := InteractionDecision{Kind: InteractionCancel}
		if k.InteractionDecision != nil {
			dec = *k.InteractionDecision
		}
		return json.Marshal(struct {
			Type      EventType           `json:"type"`
			RequestID string              `json:"request_id"`
			Decision  InteractionDecision `json:"decision"`
		}{Type: k.Type, RequestID: k.RequestID, Decision: dec})
	case EventPlanProposed:
		return json.Marshal(struct {
			Type      EventType `json:"type"`
			RequestID string    `json:"request_id"`
			Plan      string    `json:"plan"`
		}{Type: k.Type, RequestID: k.RequestID, Plan: k.Plan})
	case EventPermissionModeChanged:
		return json.Marshal(struct {
			Type EventType      `json:"type"`
			Mode PermissionMode `json:"mode"`
		}{Type: k.Type, Mode: k.Mode})
	case EventCommandsAvailable:
		cmds := k.Commands
		if cmds == nil {
			cmds = []SlashCommand{}
		}
		return json.Marshal(struct {
			Type     EventType      `json:"type"`
			Commands []SlashCommand `json:"commands"`
		}{Type: k.Type, Commands: cmds})
	case EventToolImages:
		imgs := k.Images
		if imgs == nil {
			imgs = []ImageData{}
		}
		return json.Marshal(struct {
			Type   EventType   `json:"type"`
			ID     string      `json:"id"`
			Images []ImageData `json:"images"`
		}{Type: k.Type, ID: k.ID, Images: imgs})
	case EventHookNotice:
		return json.Marshal(struct {
			Type    EventType `json:"type"`
			Hook    string    `json:"hook"`
			Blocked bool      `json:"blocked"`
			Message string    `json:"message"`
		}{Type: k.Type, Hook: k.Hook, Blocked: k.Blocked, Message: k.Message})
	case EventContextCompacted:
		return json.Marshal(struct {
			Type         EventType `json:"type"`
			Trigger      string    `json:"trigger"`
			TokensBefore *uint64   `json:"tokens_before,omitempty"`
			TokensAfter  *uint64   `json:"tokens_after,omitempty"`
		}{Type: k.Type, Trigger: k.Trigger, TokensBefore: k.TokensBefore, TokensAfter: k.TokensAfter})
	case EventTurnFinished:
		return json.Marshal(struct {
			Type   EventType  `json:"type"`
			Reason StopReason `json:"reason"`
			Usage  Usage      `json:"usage"`
		}{Type: k.Type, Reason: k.Reason, Usage: k.Usage})
	case EventError:
		return json.Marshal(struct {
			Type    EventType  `json:"type"`
			Message string     `json:"message"`
			Code    *ErrorCode `json:"code,omitempty"`
		}{Type: k.Type, Message: k.Message, Code: k.Code})
	case EventSessionEnded:
		return json.Marshal(struct {
			Type EventType `json:"type"`
		}{Type: EventSessionEnded})
	default:
		return nil, fmt.Errorf("unknown EventKind type %q", k.Type)
	}
}

func (k *EventKind) UnmarshalJSON(data []byte) error {
	var header struct {
		Type EventType `json:"type"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return err
	}
	*k = EventKind{Type: header.Type}
	switch header.Type {
	case EventSessionStarted:
		var v struct {
			SessionID string  `json:"session_id"`
			Model     *string `json:"model"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		k.SessionID, k.Model = v.SessionID, v.Model
	case EventTurnStarted:
		var v struct {
			Prompt string `json:"prompt"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		k.Prompt = v.Prompt
	case EventTextDelta, EventThinkingDelta, EventQuestion:
		var v struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		k.Text = v.Text
	case EventToolCallStarted:
		var v struct {
			ID    string          `json:"id"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		k.ID, k.Name, k.Input = v.ID, v.Name, v.Input
	case EventToolCallFinished:
		var v struct {
			ID     string `json:"id"`
			OK     bool   `json:"ok"`
			Output string `json:"output"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		k.ID, k.OK, k.Output = v.ID, v.OK, v.Output
	case EventSubagentSpawned:
		var v struct {
			ParentThreadID string  `json:"parent_thread_id"`
			ThreadID       string  `json:"thread_id"`
			Task           *string `json:"task"`
			AgentName      *string `json:"agent_name"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		k.ParentThreadID, k.ThreadID, k.Task, k.AgentName = v.ParentThreadID, v.ThreadID, v.Task, v.AgentName
	case EventSubagentWait:
		var v struct {
			ThreadID string   `json:"thread_id"`
			CallID   string   `json:"call_id"`
			Targets  []string `json:"targets"`
			Waiting  bool     `json:"waiting"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		k.ThreadID, k.CallID, k.Targets, k.Waiting = v.ThreadID, v.CallID, v.Targets, v.Waiting
	case EventSubagentMessage:
		var v struct {
			ThreadID string `json:"thread_id"`
			TurnID   string `json:"turn_id"`
			Text     string `json:"text"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		k.ThreadID, k.TurnID, k.Text = v.ThreadID, v.TurnID, v.Text
	case EventSubagentPlanUpdated:
		var v struct {
			ThreadID string             `json:"thread_id"`
			TurnID   string             `json:"turn_id"`
			Steps    []SubagentPlanStep `json:"steps"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		k.ThreadID, k.TurnID, k.Steps = v.ThreadID, v.TurnID, v.Steps
	case EventSubagentStatusChanged:
		var v struct {
			ThreadID string         `json:"thread_id"`
			TurnID   *string        `json:"turn_id"`
			Status   SubagentStatus `json:"status"`
			Message  *string        `json:"message"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		k.ThreadID, k.TurnIDOpt, k.Status, k.MessageOpt = v.ThreadID, v.TurnID, v.Status, v.Message
	case EventFileChanged:
		var v struct {
			Path   string         `json:"path"`
			Change FileChangeKind `json:"change"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		k.Path, k.Change = v.Path, v.Change
	case EventPermissionRequested:
		var v struct {
			RequestID string          `json:"request_id"`
			Tool      string          `json:"tool"`
			Input     json.RawMessage `json:"input"`
			Summary   string          `json:"summary"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		k.RequestID, k.Tool, k.Input, k.Summary = v.RequestID, v.Tool, v.Input, v.Summary
	case EventPermissionResolved:
		var v struct {
			RequestID string             `json:"request_id"`
			Decision  PermissionDecision `json:"decision"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		k.RequestID = v.RequestID
		d := v.Decision
		k.PermissionDecision = &d
	case EventInteractionRequested:
		var v struct {
			RequestID   string              `json:"request_id"`
			Question    string              `json:"question"`
			Options     []InteractionOption `json:"options"`
			AllowCustom bool                `json:"allow_custom"`
			Header      *string             `json:"header"`
			MultiSelect bool                `json:"multi_select"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		k.RequestID, k.QuestionText, k.Options, k.AllowCustom, k.Header, k.MultiSelect =
			v.RequestID, v.Question, v.Options, v.AllowCustom, v.Header, v.MultiSelect
	case EventInteractionResolved:
		var v struct {
			RequestID string              `json:"request_id"`
			Decision  InteractionDecision `json:"decision"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		k.RequestID = v.RequestID
		d := v.Decision
		k.InteractionDecision = &d
	case EventPlanProposed:
		var v struct {
			RequestID string `json:"request_id"`
			Plan      string `json:"plan"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		k.RequestID, k.Plan = v.RequestID, v.Plan
	case EventPermissionModeChanged:
		var v struct {
			Mode PermissionMode `json:"mode"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		k.Mode = v.Mode
	case EventCommandsAvailable:
		var v struct {
			Commands []SlashCommand `json:"commands"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		k.Commands = v.Commands
	case EventToolImages:
		var v struct {
			ID     string      `json:"id"`
			Images []ImageData `json:"images"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		k.ID, k.Images = v.ID, v.Images
	case EventHookNotice:
		var v struct {
			Hook    string `json:"hook"`
			Blocked bool   `json:"blocked"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		k.Hook, k.Blocked, k.Message = v.Hook, v.Blocked, v.Message
	case EventContextCompacted:
		var v struct {
			Trigger      string  `json:"trigger"`
			TokensBefore *uint64 `json:"tokens_before"`
			TokensAfter  *uint64 `json:"tokens_after"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		k.Trigger, k.TokensBefore, k.TokensAfter = v.Trigger, v.TokensBefore, v.TokensAfter
	case EventTurnFinished:
		var v struct {
			Reason StopReason `json:"reason"`
			Usage  Usage      `json:"usage"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		k.Reason, k.Usage = v.Reason, v.Usage
	case EventError:
		var v struct {
			Message string     `json:"message"`
			Code    *ErrorCode `json:"code"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		k.Message, k.Code = v.Message, v.Code
	case EventSessionEnded:
		// no payload
	default:
		return fmt.Errorf("unknown EventKind type %q", header.Type)
	}
	return nil
}

// SessionStatus is the coarse state derived from an event stream.
type SessionStatus string

const (
	StatusIdle              SessionStatus = "Idle"
	StatusRunning           SessionStatus = "Running"
	StatusWaitingPermission SessionStatus = "WaitingPermission"
	StatusWaitingReply      SessionStatus = "WaitingReply"
	StatusEnded             SessionStatus = "Ended"
	StatusFailed            SessionStatus = "Failed"
)

// ControlAction names a session control command.
type ControlAction string

const (
	ActionPrompt   ControlAction = "prompt"
	ActionSteer    ControlAction = "steer"
	ActionQueue    ControlAction = "queue"
	ActionWithdraw ControlAction = "withdraw"
	ActionAbort    ControlAction = "abort"
	ActionCompact  ControlAction = "compact"
	ActionStopTask ControlAction = "stop_task"
)

// ControlStatus describes the disposition of a ControlAction.
type ControlStatus string

const (
	ControlAccepted    ControlStatus = "accepted"
	ControlRejected    ControlStatus = "rejected"
	ControlUnsupported ControlStatus = "unsupported"
	ControlNotRunning  ControlStatus = "not_running"
)

// ControlOutcome is returned by Session.Control / ControlWith.
type ControlOutcome struct {
	Action  ControlAction `json:"action"`
	Status  ControlStatus `json:"status"`
	Code    string        `json:"code,omitempty"`
	Reason  string        `json:"reason,omitempty"`
	SpanID  string        `json:"spanId,omitempty"`
	InputID string        `json:"inputId,omitempty"`
}

func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
