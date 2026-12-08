package resources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/kit/agent/ai"
	"vibevalley.dev/vibevalley/kit/agent/core"
	"vibevalley.dev/vibevalley/kit/agent/prompts"
	kitcore "vibevalley.dev/vibevalley/kit/core"
)

// McpErrorKind classifies MCP configuration, connection, and invocation errors.
type McpErrorKind uint8

const (
	McpErrCancelled McpErrorKind = iota + 1
	McpErrTimedOut
	McpErrReadConfig
	McpErrInvalidConfig
	McpErrInvalidHeader
	McpErrSpawn
	McpErrInitialize
	McpErrService
)

// McpError is a structured error returned by MCP configuration and client operations.
type McpError struct {
	Kind    McpErrorKind
	Message string
	Cause   error
}

func (e *McpError) Error() string {
	if e == nil {
		return ""
	}
	switch e.Kind {
	case McpErrCancelled:
		if e.Message != "" {
			return e.Message
		}
		return "aborted by the user"
	case McpErrTimedOut:
		if e.Message != "" {
			return e.Message
		}
		return "timed out"
	default:
		if e.Message != "" && e.Cause != nil {
			return fmt.Sprintf("%s: %v", e.Message, e.Cause)
		}
		if e.Message != "" {
			return e.Message
		}
		if e.Cause != nil {
			return e.Cause.Error()
		}
		return "mcp error"
	}
}

func (e *McpError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// IsCancelled reports whether this error represents cancellation.
func (e *McpError) IsCancelled() bool {
	return e != nil && (e.Kind == McpErrCancelled || errors.Is(e.Cause, context.Canceled))
}

// IsTimedOut reports whether this error represents a timeout.
func (e *McpError) IsTimedOut() bool {
	return e != nil && (e.Kind == McpErrTimedOut || errors.Is(e.Cause, context.DeadlineExceeded))
}

// ErrorClass classifies the MCP error for upstream fault reporting.
func (e *McpError) ErrorClass() kitcore.ErrorClass {
	if e == nil {
		return kitcore.ErrorInternal
	}
	switch e.Kind {
	case McpErrCancelled, McpErrTimedOut, McpErrInitialize, McpErrService:
		return kitcore.ErrorUnavailable
	case McpErrInvalidConfig, McpErrInvalidHeader:
		return kitcore.ErrorInvalidInput
	case McpErrReadConfig, McpErrSpawn:
		if errors.Is(e.Cause, os.ErrNotExist) {
			return kitcore.ErrorNotFound
		}
		if errors.Is(e.Cause, os.ErrPermission) {
			return kitcore.ErrorForbidden
		}
		return kitcore.ErrorInternal
	default:
		return kitcore.ErrorInternal
	}
}

// McpConfig mirrors `mcp.json` as written by VibeValley and Claude Code.
type McpConfig struct {
	Servers map[string]McpServerConfig `json:"mcpServers"`
}

// McpServerConfig describes either a Stdio subprocess MCP server (Command != "")
// or a Streamable HTTP MCP server (URL != "").
type McpServerConfig struct {
	// Stdio transport fields.
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	Cwd     string            `json:"cwd,omitempty"`

	// Streamable HTTP transport fields.
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

// IsStdio reports whether the server uses stdio transport.
func (c McpServerConfig) IsStdio() bool {
	return strings.TrimSpace(c.Command) != ""
}

// IsHTTP reports whether the server uses streamable HTTP transport.
func (c McpServerConfig) IsHTTP() bool {
	return strings.TrimSpace(c.URL) != ""
}

type rawMcpServerConfig struct {
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
	Cwd     string            `json:"cwd"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
}

// UnmarshalJSON decodes either stdio (`command`) or streamable HTTP (`url`) MCP server configuration.
func (c *McpServerConfig) UnmarshalJSON(data []byte) error {
	var raw rawMcpServerConfig
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	hasCmd := strings.TrimSpace(raw.Command) != ""
	hasURL := strings.TrimSpace(raw.URL) != ""
	if !hasCmd && !hasURL {
		return fmt.Errorf("MCP server config must specify either 'command' or 'url'")
	}
	if hasCmd && hasURL {
		return fmt.Errorf("MCP server config cannot specify both 'command' and 'url'")
	}
	*c = McpServerConfig{
		Command: raw.Command,
		Args:    raw.Args,
		Env:     raw.Env,
		Cwd:     raw.Cwd,
		URL:     raw.URL,
		Headers: raw.Headers,
	}
	return nil
}

// ReadMcpConfig reads and parses an `mcp.json` file from disk.
func ReadMcpConfig(path string) (McpConfig, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return McpConfig{}, &McpError{
			Kind:    McpErrReadConfig,
			Message: path,
			Cause:   err,
		}
	}
	var cfg McpConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		msg := prompts.Render(prompts.Get().Mcp.InvalidConfig,
			prompts.Var{Key: "path", Value: path},
			prompts.Var{Key: "err", Value: err.Error()},
		)
		return McpConfig{}, &McpError{
			Kind:    McpErrInvalidConfig,
			Message: msg,
			Cause:   err,
		}
	}
	return cfg, nil
}

// ToolName builds a model-safe tool name `server__tool`, replacing disallowed characters
// with `_` and capping the length at 64 characters.
func ToolName(server, tool string) string {
	combined := server + "__" + tool
	var b strings.Builder
	count := 0
	for _, r := range combined {
		if count >= 64 {
			break
		}
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
		count++
	}
	return b.String()
}

type mcpResourceContent struct {
	Text string `json:"text,omitempty"`
	URI  string `json:"uri,omitempty"`
}

type mcpContentBlock struct {
	Type     string              `json:"type"`
	Text     string              `json:"text,omitempty"`
	Resource *mcpResourceContent `json:"resource,omitempty"`
}

// ContentText flattens MCP tool result content blocks into plain text.
func ContentText(blocks []json.RawMessage) string {
	parts := make([]string, 0, len(blocks))
	placeholder := prompts.Get().Mcp.ResourcePlaceholder
	for _, raw := range blocks {
		var blk mcpContentBlock
		if err := json.Unmarshal(raw, &blk); err != nil {
			parts = append(parts, "")
			continue
		}
		switch blk.Type {
		case "text":
			parts = append(parts, blk.Text)
		case "image":
			parts = append(parts, "[image]")
		case "audio":
			parts = append(parts, "[audio]")
		case "resource_link":
			parts = append(parts, "[resource_link]")
		case "resource":
			if blk.Resource != nil && blk.Resource.Text != "" {
				parts = append(parts, blk.Resource.Text)
			} else if blk.Resource != nil && blk.Resource.URI != "" {
				parts = append(parts, "["+blk.Resource.URI+"]")
			} else {
				parts = append(parts, placeholder)
			}
		default:
			parts = append(parts, "")
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

// McpFailure records a server that failed to connect or list tools.
type McpFailure struct {
	Server  string
	Message string
}

// McpHub owns connected MCP clients and exposes their discovered tools.
type McpHub struct {
	tools    []*mcpTool
	clients  []*mcpClient
	Failures []McpFailure
	closeMu  sync.Mutex
	closed   bool
}

type mcpConnectOutcome struct {
	name   string
	client *mcpClient
	tools  []*mcpTool
	err    error
}

// ConnectMcpHub connects to all configured MCP servers concurrently.
// Unreachable servers are recorded in Failures rather than aborting the hub.
func ConnectMcpHub(ctx context.Context, cfg McpConfig) *McpHub {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(cfg.Servers) == 0 {
		return &McpHub{}
	}

	names := make([]string, 0, len(cfg.Servers))
	for name := range cfg.Servers {
		names = append(names, name)
	}
	slices.Sort(names)

	outcomes := make([]mcpConnectOutcome, len(names))
	tg := kitcore.NewTaskGroup(ctx)
	var wg sync.WaitGroup

	for i, name := range names {
		idx := i
		serverName := name
		serverCfg := cfg.Servers[name]
		wg.Add(1)
		started := tg.Go("mcp-connect-"+serverName, func(taskCtx context.Context) {
			defer wg.Done()
			client, err := connectMcpClient(taskCtx, serverCfg)
			if err != nil {
				outcomes[idx] = mcpConnectOutcome{name: serverName, err: err}
				return
			}
			remoteTools, listErr := client.listTools(taskCtx)
			if listErr != nil {
				_ = client.Close()
				outcomes[idx] = mcpConnectOutcome{name: serverName, err: listErr}
				return
			}
			tools := make([]*mcpTool, 0, len(remoteTools))
			for _, rt := range remoteTools {
				if rt.Name == "" {
					continue
				}
				params := rt.InputSchema
				if len(strings.TrimSpace(string(params))) == 0 {
					params = json.RawMessage(`{"type":"object"}`)
				}
				readOnly := rt.Annotations != nil && rt.Annotations.ReadOnlyHint != nil && *rt.Annotations.ReadOnlyHint
				tools = append(tools, &mcpTool{
					spec: ai.ToolSpec{
						Name:        ToolName(serverName, rt.Name),
						Description: fmt.Sprintf("（%s）%s", serverName, rt.Description),
						Parameters:  params,
					},
					server:   serverName,
					remote:   rt.Name,
					readOnly: readOnly,
					client:   client,
				})
			}
			outcomes[idx] = mcpConnectOutcome{
				name:   serverName,
				client: client,
				tools:  tools,
			}
		})
		if !started {
			wg.Done()
			outcomes[idx] = mcpConnectOutcome{
				name: serverName,
				err:  &McpError{Kind: McpErrCancelled, Message: "aborted by the user"},
			}
		}
	}

	wg.Wait()
	tg.Shutdown(time.Second)

	hub := &McpHub{}
	for _, out := range outcomes {
		if out.err != nil {
			msg := prompts.Render(prompts.Get().Mcp.ConnectFailed,
				prompts.Var{Key: "name", Value: out.name},
				prompts.Var{Key: "why", Value: out.err.Error()},
			)
			hub.Failures = append(hub.Failures, McpFailure{
				Server:  out.name,
				Message: msg,
			})
			continue
		}
		hub.clients = append(hub.clients, out.client)
		hub.tools = append(hub.tools, out.tools...)
	}
	return hub
}

// Tools returns the discovered MCP tools as core.Tool implementations.
func (h *McpHub) Tools() []core.Tool {
	if h == nil || len(h.tools) == 0 {
		return nil
	}
	out := make([]core.Tool, len(h.tools))
	for i, t := range h.tools {
		out[i] = t
	}
	return out
}

// Close shuts down every connected MCP client and reaps stdio child processes.
func (h *McpHub) Close() error {
	if h == nil {
		return nil
	}
	h.closeMu.Lock()
	if h.closed {
		h.closeMu.Unlock()
		return nil
	}
	h.closed = true
	clients := h.clients
	h.clients = nil
	h.closeMu.Unlock()

	var errs []error
	for _, c := range clients {
		if err := c.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

type mcpTool struct {
	spec     ai.ToolSpec
	server   string
	remote   string
	readOnly bool
	client   *mcpClient
}

func (m *mcpTool) Spec() ai.ToolSpec {
	return ai.ToolSpec{
		Name:        m.spec.Name,
		Description: m.spec.Description,
		Parameters:  slices.Clone(m.spec.Parameters),
	}
}

func (m *mcpTool) IsMCP() bool {
	return true
}

func (m *mcpTool) ReplaySafe() bool {
	return m.readOnly
}

func (m *mcpTool) Execute(ctx context.Context, args json.RawMessage, tctx *core.ToolContext) core.ToolOutput {
	runCtx, stopCancel := mergeToolContext(ctx, tctx)
	defer stopCancel()

	if runCtx.Err() != nil {
		return core.ToolOutputError("aborted by the user")
	}

	rawArgs := normalizeMcpArguments(args)
	res, err := m.client.callTool(runCtx, m.remote, rawArgs)
	if err != nil {
		msg := prompts.Render(prompts.Get().Mcp.CallFailed,
			prompts.Var{Key: "server", Value: m.server},
			prompts.Var{Key: "remote", Value: m.remote},
			prompts.Var{Key: "err", Value: err.Error()},
		)
		return core.ToolOutputError(msg)
	}

	text := ContentText(res.Content)
	if text == "" {
		sc := strings.TrimSpace(string(res.StructuredContent))
		if sc != "" && sc != "null" {
			text = sc
		} else {
			text = prompts.Get().Mcp.EmptyContent
		}
	}
	if res.IsError != nil && *res.IsError {
		return core.ToolOutputError(text)
	}
	return core.ToolOutputOK(text)
}

func normalizeMcpArguments(args json.RawMessage) json.RawMessage {
	trimmed := strings.TrimSpace(string(args))
	if trimmed == "" || !strings.HasPrefix(trimmed, "{") {
		return json.RawMessage("{}")
	}
	return json.RawMessage(trimmed)
}

func mergeToolContext(ctx context.Context, tctx *core.ToolContext) (context.Context, context.CancelFunc) {
	base := ctx
	if base == nil {
		base = context.Background()
	}
	if tctx == nil || tctx.Cancel.Context() == nil || tctx.Cancel.Context().Done() == nil {
		return context.WithCancel(base)
	}
	out, cancel := context.WithCancel(base)
	if tctx.IsCancelled() {
		cancel()
		return out, cancel
	}
	stop := context.AfterFunc(tctx.Cancel.Context(), cancel)
	return out, func() {
		stop()
		cancel()
	}
}
