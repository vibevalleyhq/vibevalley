package resources

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/kit/agent/ai"
	kitcore "vibevalley.dev/vibevalley/kit/core"
)

const (
	mcpProtocolVersion   = "2025-06-18"
	mcpCallTimeout       = 120 * time.Second
	mcpMaxListPages      = 64
	mcpClientName        = "vibevalley"
	mcpClientVersion     = "1.0.0"
	mcpMaxHTTPBodyBytes  = 8 * 1024 * 1024
	mcpChildCloseTimeout = 250 * time.Millisecond
)

type jsonRPCRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      *int64 `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type jsonRPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *int64          `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

type mcpImplementation struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type mcpClientCapabilities struct{}

type mcpInitializeParams struct {
	ProtocolVersion string                `json:"protocolVersion"`
	Capabilities    mcpClientCapabilities `json:"capabilities"`
	ClientInfo      mcpImplementation     `json:"clientInfo"`
}

type mcpInitializeResult struct {
	ProtocolVersion string `json:"protocolVersion"`
}

type mcpListToolsParams struct {
	Cursor string `json:"cursor,omitempty"`
}

type mcpToolAnnotations struct {
	ReadOnlyHint *bool `json:"readOnlyHint,omitempty"`
}

type mcpRemoteTool struct {
	Name        string              `json:"name"`
	Description string              `json:"description,omitempty"`
	InputSchema json.RawMessage     `json:"inputSchema,omitempty"`
	Annotations *mcpToolAnnotations `json:"annotations,omitempty"`
}

type mcpListToolsResult struct {
	Tools      []mcpRemoteTool `json:"tools"`
	NextCursor string          `json:"nextCursor,omitempty"`
}

type mcpCallToolParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type mcpCallToolResult struct {
	Content           []json.RawMessage `json:"content"`
	StructuredContent json.RawMessage   `json:"structuredContent,omitempty"`
	IsError           *bool             `json:"isError,omitempty"`
}

type mcpCancelledParams struct {
	RequestID int64  `json:"requestId"`
	Reason    string `json:"reason,omitempty"`
}

type mcpTransport interface {
	request(ctx context.Context, id int64, method string, params any) (json.RawMessage, error)
	notify(ctx context.Context, method string, params any) error
	close() error
}

type mcpClient struct {
	transport mcpTransport
	nextID    atomic.Int64
}

func connectMcpClient(ctx context.Context, cfg McpServerConfig) (*mcpClient, error) {
	connCtx, cancel := context.WithTimeout(ctx, mcpCallTimeout)
	defer cancel()

	var tr mcpTransport
	var err error
	switch {
	case cfg.IsStdio():
		tr, err = startStdioTransport(cfg)
	case cfg.IsHTTP():
		tr, err = newHTTPTransport(cfg)
	default:
		return nil, &McpError{Kind: McpErrInvalidConfig, Message: "MCP server config must specify command or url"}
	}
	if err != nil {
		return nil, err
	}

	client := &mcpClient{transport: tr}
	if err := client.initialize(connCtx); err != nil {
		_ = client.Close()
		return nil, err
	}
	return client, nil
}

func (c *mcpClient) initialize(ctx context.Context) error {
	id := c.nextID.Add(1)
	raw, err := c.transport.request(ctx, id, "initialize", mcpInitializeParams{
		ProtocolVersion: mcpProtocolVersion,
		Capabilities:    mcpClientCapabilities{},
		ClientInfo: mcpImplementation{
			Name:    mcpClientName,
			Version: mcpClientVersion,
		},
	})
	if err != nil {
		var me *McpError
		if errors.As(err, &me) && (me.IsCancelled() || me.IsTimedOut()) {
			return me
		}
		return &McpError{Kind: McpErrInitialize, Message: "MCP initialize failed", Cause: err}
	}
	var initRes mcpInitializeResult
	if len(raw) > 0 {
		if uErr := json.Unmarshal(raw, &initRes); uErr != nil {
			return &McpError{Kind: McpErrInitialize, Message: "invalid MCP initialize response", Cause: uErr}
		}
	}
	if err := c.transport.notify(ctx, "notifications/initialized", nil); err != nil {
		return &McpError{Kind: McpErrInitialize, Message: "MCP notifications/initialized failed", Cause: err}
	}
	return nil
}

func (c *mcpClient) listTools(ctx context.Context) ([]mcpRemoteTool, error) {
	listCtx, cancel := context.WithTimeout(ctx, mcpCallTimeout)
	defer cancel()

	var all []mcpRemoteTool
	cursor := ""
	for page := 0; page < mcpMaxListPages; page++ {
		id := c.nextID.Add(1)
		var params any
		if cursor != "" {
			params = mcpListToolsParams{Cursor: cursor}
		} else {
			params = mcpListToolsParams{}
		}
		raw, err := c.transport.request(listCtx, id, "tools/list", params)
		if err != nil {
			return nil, err
		}
		var res mcpListToolsResult
		if err := json.Unmarshal(raw, &res); err != nil {
			return nil, &McpError{Kind: McpErrService, Message: "invalid tools/list response", Cause: err}
		}
		all = append(all, res.Tools...)
		if strings.TrimSpace(res.NextCursor) == "" {
			break
		}
		cursor = res.NextCursor
	}
	return all, nil
}

func (c *mcpClient) callTool(ctx context.Context, name string, arguments json.RawMessage) (mcpCallToolResult, error) {
	if ctx.Err() != nil {
		return mcpCallToolResult{}, &McpError{Kind: McpErrCancelled, Message: "aborted by the user", Cause: ctx.Err()}
	}
	callCtx, cancel := context.WithTimeout(ctx, mcpCallTimeout)
	defer cancel()

	id := c.nextID.Add(1)
	raw, err := c.transport.request(callCtx, id, "tools/call", mcpCallToolParams{
		Name:      name,
		Arguments: arguments,
	})
	if err != nil {
		return mcpCallToolResult{}, err
	}
	var res mcpCallToolResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return mcpCallToolResult{}, &McpError{Kind: McpErrService, Message: "invalid tools/call response", Cause: err}
	}
	return res, nil
}

func (c *mcpClient) Close() error {
	if c == nil || c.transport == nil {
		return nil
	}
	return c.transport.close()
}

// --- Stdio JSON-RPC 2.0 Transport ---

type rpcResultMsg struct {
	result json.RawMessage
	err    error
}

type stdioTransport struct {
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	stdout   io.ReadCloser
	writeMu  sync.Mutex
	mu       sync.Mutex
	pending  map[int64]chan rpcResultMsg
	closed   bool
	closeErr error
	tg       *kitcore.TaskGroup
	waitDone chan struct{}
}

func startStdioTransport(cfg McpServerConfig) (*stdioTransport, error) {
	cmd := exec.Command(cfg.Command, cfg.Args...)
	if strings.TrimSpace(cfg.Cwd) != "" {
		cmd.Dir = cfg.Cwd
	}
	if len(cfg.Env) > 0 {
		cmd.Env = mergeEnvMap(os.Environ(), cfg.Env)
	}
	cmd.Stderr = nil

	stdinPipe, err := cmd.StdinPipe()
	if err != nil {
		return nil, &McpError{Kind: McpErrSpawn, Message: "create MCP stdin pipe", Cause: err}
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdinPipe.Close()
		return nil, &McpError{Kind: McpErrSpawn, Message: "create MCP stdout pipe", Cause: err}
	}
	if err := cmd.Start(); err != nil {
		_ = stdinPipe.Close()
		_ = stdoutPipe.Close()
		return nil, &McpError{Kind: McpErrSpawn, Message: "spawn MCP stdio server", Cause: err}
	}

	tg := kitcore.NewTaskGroup(context.Background())
	t := &stdioTransport{
		cmd:      cmd,
		stdin:    stdinPipe,
		stdout:   stdoutPipe,
		pending:  make(map[int64]chan rpcResultMsg),
		tg:       tg,
		waitDone: make(chan struct{}),
	}

	tg.Go("mcp-stdio-reader", func(_ context.Context) {
		t.readLoop()
	})
	tg.Go("mcp-stdio-wait", func(_ context.Context) {
		defer close(t.waitDone)
		_ = cmd.Wait()
	})

	return t, nil
}

func (t *stdioTransport) readLoop() {
	reader := bufio.NewReader(t.stdout)
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) > 0 {
				var msg jsonRPCResponse
				if uErr := json.Unmarshal(trimmed, &msg); uErr == nil && msg.ID != nil {
					t.deliver(*msg.ID, msg)
				}
			}
		}
		if err != nil {
			t.failAllPending(&McpError{Kind: McpErrService, Message: "MCP stdio stream closed", Cause: err})
			return
		}
	}
}

func (t *stdioTransport) deliver(id int64, msg jsonRPCResponse) {
	t.mu.Lock()
	ch, ok := t.pending[id]
	if ok {
		delete(t.pending, id)
	}
	t.mu.Unlock()
	if !ok {
		return
	}
	if msg.Error != nil {
		ch <- rpcResultMsg{
			err: &McpError{
				Kind:    McpErrService,
				Message: fmt.Sprintf("MCP error %d: %s", msg.Error.Code, msg.Error.Message),
			},
		}
		return
	}
	ch <- rpcResultMsg{result: msg.Result}
}

func (t *stdioTransport) failAllPending(err error) {
	t.mu.Lock()
	pending := t.pending
	t.pending = make(map[int64]chan rpcResultMsg)
	t.closeErr = err
	t.mu.Unlock()

	for _, ch := range pending {
		ch <- rpcResultMsg{err: err}
	}
}

func (t *stdioTransport) writeMessage(msg jsonRPCRequest) error {
	payload, err := json.Marshal(msg)
	if err != nil {
		return &McpError{Kind: McpErrService, Message: "encode JSON-RPC message", Cause: err}
	}
	payload = append(payload, '\n')

	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	if _, err := t.stdin.Write(payload); err != nil {
		return &McpError{Kind: McpErrService, Message: "write MCP stdio message", Cause: err}
	}
	return nil
}

func (t *stdioTransport) request(ctx context.Context, id int64, method string, params any) (json.RawMessage, error) {
	if ctx.Err() != nil {
		return nil, contextToMcpError(ctx.Err())
	}

	ch := make(chan rpcResultMsg, 1)
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil, &McpError{Kind: McpErrService, Message: "MCP stdio client is closed"}
	}
	t.pending[id] = ch
	t.mu.Unlock()

	reqID := id
	if err := t.writeMessage(jsonRPCRequest{
		JSONRPC: "2.0",
		ID:      &reqID,
		Method:  method,
		Params:  params,
	}); err != nil {
		t.mu.Lock()
		delete(t.pending, id)
		t.mu.Unlock()
		return nil, err
	}

	select {
	case outcome := <-ch:
		return outcome.result, outcome.err
	case <-ctx.Done():
		t.mu.Lock()
		delete(t.pending, id)
		t.mu.Unlock()
		// Best-effort JSON-RPC cancellation notification so the peer stays healthy for subsequent calls.
		_ = t.writeMessage(jsonRPCRequest{
			JSONRPC: "2.0",
			Method:  "notifications/cancelled",
			Params: mcpCancelledParams{
				RequestID: id,
				Reason:    "cancelled",
			},
		})
		return nil, contextToMcpError(ctx.Err())
	}
}

func (t *stdioTransport) notify(_ context.Context, method string, params any) error {
	return t.writeMessage(jsonRPCRequest{
		JSONRPC: "2.0",
		Method:  method,
		Params:  params,
	})
}

func (t *stdioTransport) close() error {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil
	}
	t.closed = true
	t.mu.Unlock()

	t.writeMu.Lock()
	_ = t.stdin.Close()
	t.writeMu.Unlock()
	_ = t.stdout.Close()

	// Give the child process a brief grace window to exit on stdin EOF before killing.
	timer := time.NewTimer(mcpChildCloseTimeout)
	select {
	case <-t.waitDone:
		timer.Stop()
	case <-timer.C:
		if t.cmd.Process != nil {
			_ = t.cmd.Process.Kill()
		}
		<-t.waitDone
	}

	t.failAllPending(&McpError{Kind: McpErrService, Message: "MCP stdio client closed"})
	t.tg.Shutdown(time.Second)
	return nil
}

// --- Streamable HTTP JSON-RPC 2.0 Transport ---

type httpTransport struct {
	endpoint  string
	headers   map[string]string
	client    *http.Client
	mu        sync.RWMutex
	sessionID string
}

func newHTTPTransport(cfg McpServerConfig) (*httpTransport, error) {
	headers := make(map[string]string, len(cfg.Headers))
	for k, v := range cfg.Headers {
		if !isValidHeaderName(k) {
			return nil, &McpError{Kind: McpErrInvalidHeader, Message: fmt.Sprintf("invalid MCP header name: %s", k)}
		}
		if !isValidHeaderValue(v) {
			return nil, &McpError{Kind: McpErrInvalidHeader, Message: fmt.Sprintf("invalid MCP header value for %s", k)}
		}
		headers[k] = v
	}
	return &httpTransport{
		endpoint: strings.TrimSpace(cfg.URL),
		headers:  headers,
		client:   &http.Client{Timeout: mcpCallTimeout},
	}, nil
}

func (h *httpTransport) getSessionID() string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.sessionID
}

func (h *httpTransport) setSessionID(id string) {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return
	}
	h.mu.Lock()
	h.sessionID = trimmed
	h.mu.Unlock()
}

func (h *httpTransport) doPost(ctx context.Context, msg jsonRPCRequest) (*http.Response, error) {
	payload, err := json.Marshal(msg)
	if err != nil {
		return nil, &McpError{Kind: McpErrService, Message: "encode JSON-RPC request", Cause: err}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, &McpError{Kind: McpErrService, Message: "build MCP HTTP request", Cause: err}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range h.headers {
		req.Header.Set(k, v)
	}
	if sid := h.getSessionID(); sid != "" {
		req.Header.Set("Mcp-Session-Id", sid)
	}

	resp, err := h.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, contextToMcpError(ctx.Err())
		}
		return nil, &McpError{Kind: McpErrService, Message: "MCP HTTP request failed", Cause: err}
	}
	if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" {
		h.setSessionID(sid)
	}
	return resp, nil
}

func (h *httpTransport) request(ctx context.Context, id int64, method string, params any) (json.RawMessage, error) {
	reqID := id
	resp, err := h.doPost(ctx, jsonRPCRequest{
		JSONRPC: "2.0",
		ID:      &reqID,
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, &McpError{
			Kind:    McpErrService,
			Message: fmt.Sprintf("MCP HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body))),
		}
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "text/event-stream") {
		return parseMcpSSEResponse(ctx, resp.Body, id)
	}

	body, readErr := io.ReadAll(io.LimitReader(resp.Body, mcpMaxHTTPBodyBytes))
	if readErr != nil {
		if ctx.Err() != nil {
			return nil, contextToMcpError(ctx.Err())
		}
		return nil, &McpError{Kind: McpErrService, Message: "read MCP HTTP response", Cause: readErr}
	}
	var rpcResp jsonRPCResponse
	if err := json.Unmarshal(body, &rpcResp); err != nil {
		return nil, &McpError{Kind: McpErrService, Message: "decode MCP HTTP JSON-RPC response", Cause: err}
	}
	if rpcResp.Error != nil {
		return nil, &McpError{
			Kind:    McpErrService,
			Message: fmt.Sprintf("MCP error %d: %s", rpcResp.Error.Code, rpcResp.Error.Message),
		}
	}
	return rpcResp.Result, nil
}

func parseMcpSSEResponse(ctx context.Context, r io.Reader, expectedID int64) (json.RawMessage, error) {
	var (
		found  bool
		result json.RawMessage
		rpcErr *jsonRPCError
	)

	err := ai.DriveSSEEvents(ctx, r, func(ev ai.SseEvent) (bool, error) {
		data := strings.TrimSpace(ev.Data)
		if data == "" {
			return false, nil
		}
		var msg jsonRPCResponse
		if uErr := json.Unmarshal([]byte(data), &msg); uErr != nil {
			return false, nil
		}
		if msg.ID != nil && *msg.ID == expectedID {
			found = true
			result = msg.Result
			rpcErr = msg.Error
			return true, nil
		}
		// Fallback for servers that omit ID or return a single unnamed message event.
		if msg.ID == nil && (len(msg.Result) > 0 || msg.Error != nil) {
			found = true
			result = msg.Result
			rpcErr = msg.Error
			return true, nil
		}
		return false, nil
	})
	if err != nil {
		if ctx.Err() != nil {
			return nil, contextToMcpError(ctx.Err())
		}
		return nil, &McpError{Kind: McpErrService, Message: "read MCP SSE stream", Cause: err}
	}
	if !found {
		return nil, &McpError{Kind: McpErrService, Message: "MCP SSE stream ended without JSON-RPC response"}
	}
	if rpcErr != nil {
		return nil, &McpError{
			Kind:    McpErrService,
			Message: fmt.Sprintf("MCP error %d: %s", rpcErr.Code, rpcErr.Message),
		}
	}
	return result, nil
}

func (h *httpTransport) notify(ctx context.Context, method string, params any) error {
	resp, err := h.doPost(ctx, jsonRPCRequest{
		JSONRPC: "2.0",
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &McpError{
			Kind:    McpErrService,
			Message: fmt.Sprintf("MCP notification %s failed with HTTP %d", method, resp.StatusCode),
		}
	}
	return nil
}

func (h *httpTransport) close() error {
	if h.client != nil {
		h.client.CloseIdleConnections()
	}
	return nil
}

func contextToMcpError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return &McpError{Kind: McpErrTimedOut, Message: "timed out", Cause: err}
	}
	return &McpError{Kind: McpErrCancelled, Message: "aborted by the user", Cause: err}
}

func mergeEnvMap(base []string, overrides map[string]string) []string {
	out := make([]string, 0, len(base)+len(overrides))
	for _, kv := range base {
		k, _, ok := strings.Cut(kv, "=")
		if ok {
			if _, replaced := overrides[k]; replaced {
				continue
			}
		}
		out = append(out, kv)
	}
	keys := make([]string, 0, len(overrides))
	for k := range overrides {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		out = append(out, k+"="+overrides[k])
	}
	return out
}

func isValidHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		isToken := (c >= 'a' && c <= 'z') ||
			(c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') ||
			strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0
		if !isToken {
			return false
		}
	}
	return true
}

func isValidHeaderValue(val string) bool {
	for i := 0; i < len(val); i++ {
		c := val[i]
		if c == '\r' || c == '\n' || c == 0 {
			return false
		}
	}
	return true
}
