package oar

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"uuid"

	"github.com/coder/websocket"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/oar/core"
)

const (
	kimiRuntimeID      = "kimi"
	kapBootTimeout     = 30 * time.Second
	kapHTTPTimeout     = 30 * time.Second
	kapSubscribeBudget = 15 * time.Second
)

var (
	kapOriginRE = regexp.MustCompile(`^http://127\.0\.0\.1:\d+$`)
	kapWSURLRE  = regexp.MustCompile(`^ws://127\.0\.0\.1:\d+/api/v1/ws$`)
)

// RequiredKapCapabilities lists the `/api/v1/meta` capability keys required to run Kimi over KAP.
var RequiredKapCapabilities = []string{
	"websocket",
	"tasks",
}

var kimiKapManagedFlags = []string{
	"--json", "--host", "--port", "--open", "--no-open", "--socket",
	"--remote-control", "--rc", "--dangerous-bypass-auth",
	"--allow-remote-shutdown", "--debug-endpoints", "--managed-by",
}

// KapBootInfo holds the ephemeral local origin, WebSocket URL, and bearer token printed by `kimi web --json`.
type KapBootInfo struct {
	Origin          string `json:"origin"`
	WSURL           string `json:"ws_url"`
	Token           string `json:"token"`
	ProtocolVersion string `json:"kimi_agent_protocol_version"`
}

// ParseKimiKapBootLine parses one JSON stdout line from `kimi web --json --host 127.0.0.1 --port 0`.
func ParseKimiKapBootLine(line string) (KapBootInfo, bool) {
	var info KapBootInfo
	if json.Unmarshal([]byte(strings.TrimSpace(line)), &info) != nil {
		return KapBootInfo{}, false
	}
	if info.Token == "" || info.ProtocolVersion == "" {
		return KapBootInfo{}, false
	}
	if !kapOriginRE.MatchString(info.Origin) || !kapWSURLRE.MatchString(info.WSURL) {
		return KapBootInfo{}, false
	}
	return info, true
}

// HasRequiredKapCapabilities verifies that `/api/v1/meta` data advertises all RequiredKapCapabilities.
func HasRequiredKapCapabilities(metaData json.RawMessage) bool {
	var parsed struct {
		Capabilities map[string]bool `json:"capabilities"`
	}
	if json.Unmarshal(metaData, &parsed) != nil || parsed.Capabilities == nil {
		return false
	}
	for _, key := range RequiredKapCapabilities {
		if !parsed.Capabilities[key] {
			return false
		}
	}
	return true
}

// IsKimiKapCandidate reports whether version is Kimi `>= 2.7.3` or `>= 2.7.2-botiverse.1`.
func IsKimiKapCandidate(version string) bool {
	v := strings.TrimSpace(version)
	if v == "" {
		return false
	}
	for tok := range strings.FieldsSeq(v) {
		tok = strings.Trim(tok, ",;()[]")
		tok = strings.TrimLeft(tok, "vV")
		base, pre, hasPre := strings.Cut(tok, "-")
		if plus := strings.IndexByte(base, '+'); plus >= 0 {
			base = base[:plus]
		}
		parts := strings.Split(base, ".")
		if len(parts) != 3 {
			continue
		}
		maj, e1 := strconv.Atoi(parts[0])
		minV, e2 := strconv.Atoi(parts[1])
		pat, e3 := strconv.Atoi(parts[2])
		if e1 != nil || e2 != nil || e3 != nil {
			continue
		}
		if maj != 2 {
			return maj > 2
		}
		if minV != 7 {
			return minV > 7
		}
		if pat > 3 {
			return true
		}
		if pat == 3 && !hasPre {
			return true
		}
		if pat >= 2 && hasPre && strings.HasPrefix(pre, "botiverse.") {
			return true
		}
	}
	return false
}

func checkKimiKapLaunchArgs(args []string) error {
	for _, raw := range args {
		flag, _, _ := strings.Cut(strings.TrimSpace(raw), "=")
		if slices.Contains(kimiKapManagedFlags, flag) {
			return core.UnsupportedError("launch_args", fmt.Sprintf("Kimi manages %s itself when opening a KAP session", flag))
		}
	}
	return nil
}

// KimiRuntime drives Kimi CLI over KAP WebSocket (`>= 2.7.3` / `2.7.2-botiverse.1+`).
type KimiRuntime struct{}

// NewKimiRuntime constructs a KimiRuntime.
func NewKimiRuntime() *KimiRuntime {
	return &KimiRuntime{}
}

func (r *KimiRuntime) ID() string             { return kimiRuntimeID }
func (r *KimiRuntime) DisplayName() string    { return "Kimi CLI" }
func (r *KimiRuntime) ProbesStartAgent() bool { return true }
func (r *KimiRuntime) Capabilities() core.Capabilities {
	spec, _ := core.LookupRuntimeSpec(kimiRuntimeID)
	return spec.Capabilities
}
func (r *KimiRuntime) RefusedOptions() []core.RefusableOption {
	return core.RuntimeRefusedOptions(kimiRuntimeID)
}
func (r *KimiRuntime) Installation(ctx context.Context) core.Installation {
	path, ok := core.FindBinary(kimiRuntimeID)
	if !ok {
		return core.Installation{Kind: core.InstallNotInstalled}
	}
	ver := probeKimiVersion(ctx, path)
	var verPtr *string
	if ver != "" {
		verPtr = &ver
	}
	if !IsKimiKapCandidate(ver) {
		return core.Installation{
			Kind:    core.InstallUnusable,
			Version: verPtr,
			Path:    path,
			Reason:  "requires kimi >= 2.7.3 (KAP WebSocket)",
		}
	}
	return core.Installation{
		Kind:    core.InstallAvailable,
		Version: verPtr,
		Path:    path,
	}
}
func (r *KimiRuntime) ListModels(ctx context.Context) ([]core.ModelInfo, error) {
	opts := core.SessionOptions{}
	path, err := opts.ResolveBinary(kimiRuntimeID)
	if err != nil {
		return nil, err
	}
	if !IsKimiKapCandidate(probeKimiVersion(ctx, path)) {
		return nil, core.NotAvailableError("requires kimi >= 2.7.3 (KAP WebSocket)")
	}
	return listKimiKapModels(ctx, path)
}
func (r *KimiRuntime) AccountUsage(_ context.Context) (core.AccountUsage, error) {
	return core.AccountUsage{
		Kind:   core.AccountUsageUnsupported,
		Reason: "not_supported",
	}, nil
}

func probeKimiVersion(ctx context.Context, binary string) string {
	pCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(pCtx, binary, "--version").CombinedOutput()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func (r *KimiRuntime) Open(ctx context.Context, opts core.SessionOptions) (core.Session, error) {
	if err := opts.Prepare(kimiRuntimeID); err != nil {
		return nil, err
	}
	binary, err := opts.ResolveBinary(kimiRuntimeID)
	if err != nil {
		return nil, err
	}
	version := probeKimiVersion(ctx, binary)
	if !IsKimiKapCandidate(version) {
		return nil, core.NotAvailableError("requires kimi >= 2.7.3 (KAP WebSocket)")
	}
	return openKimiKapSession(ctx, binary, opts)
}

type kapAPIError struct {
	Code       int
	Msg        string
	HTTPStatus int
}

func (e *kapAPIError) Error() string {
	return fmt.Sprintf("kimi kap (%d): %s", e.Code, e.Msg)
}

func kapHTTPRequest(ctx context.Context, origin, token, method, apiPath string, body any) (json.RawMessage, error) {
	var bodyReader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, core.ProtocolError(err.Error())
		}
		bodyReader = bytes.NewReader(b)
	}
	reqCtx, cancel := context.WithTimeout(ctx, kapHTTPTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, method, origin+"/api/v1"+apiPath, bodyReader)
	if err != nil {
		return nil, core.IoError(err.Error())
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, core.IoError("Kimi KAP request failed: " + err.Error())
	}
	defer func() { _ = resp.Body.Close() }()

	rawBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, core.IoError("Kimi KAP response read failed")
	}
	var env struct {
		Code *int            `json:"code"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	if json.Unmarshal(rawBytes, &env) != nil {
		return nil, core.ProtocolError(fmt.Sprintf("Kimi KAP HTTP %d returned non-JSON body", resp.StatusCode))
	}
	msg := strings.TrimSpace(env.Msg)
	if msg == "" {
		msg = fmt.Sprintf("Kimi KAP request failed (HTTP %d)", resp.StatusCode)
	}
	if env.Code != nil && *env.Code != 0 {
		return nil, &kapAPIError{Code: *env.Code, Msg: msg, HTTPStatus: resp.StatusCode}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || env.Code == nil {
		code := resp.StatusCode
		if env.Code != nil {
			code = *env.Code
		}
		return nil, &kapAPIError{Code: code, Msg: msg, HTTPStatus: resp.StatusCode}
	}
	if len(bytes.TrimSpace(env.Data)) == 0 {
		return json.RawMessage("{}"), nil
	}
	return env.Data, nil
}

type kapSocket struct {
	conn    *websocket.Conn
	tasks   *kitcore.TaskGroup
	writeMu sync.Mutex

	mu      sync.Mutex
	pending map[string]chan json.RawMessage
	closed  atomic.Bool
}

func connectKapSocket(ctx context.Context, wsURL, token string, onFrame func(rawLine string, frame map[string]json.RawMessage), onClose func()) (*kapSocket, error) {
	dialCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	conn, _, err := websocket.Dial(dialCtx, wsURL, &websocket.DialOptions{
		Subprotocols: []string{"kimi-code.bearer." + token},
	})
	if err != nil {
		return nil, core.IoError("Kimi KAP WebSocket dial failed: " + err.Error())
	}
	conn.SetReadLimit(16 << 20)

	s := &kapSocket{
		conn:    conn,
		tasks:   kitcore.NewTaskGroup(context.Background()),
		pending: make(map[string]chan json.RawMessage),
	}
	s.tasks.Go("oar.kimi_kap_ws_reader", func(rCtx context.Context) {
		defer func() {
			s.closed.Store(true)
			s.mu.Lock()
			for k, ch := range s.pending {
				close(ch)
				delete(s.pending, k)
			}
			s.mu.Unlock()
			onClose()
		}()
		for {
			_, data, readErr := conn.Read(rCtx)
			if readErr != nil {
				return
			}
			var frame map[string]json.RawMessage
			if json.Unmarshal(data, &frame) != nil {
				continue
			}
			frameType, _ := kapStr(frame["type"])
			if frameType == "ping" {
				_ = s.sendRaw(rCtx, struct {
					Type string `json:"type"`
				}{Type: "pong"})
				continue
			}
			if frameType == "response" {
				if reqID, ok := kapStr(frame["request_id"]); ok && reqID != "" {
					s.mu.Lock()
					ch := s.pending[reqID]
					delete(s.pending, reqID)
					s.mu.Unlock()
					if ch != nil {
						ch <- data
						continue
					}
				}
			}
			onFrame(string(data), frame)
		}
	})
	return s, nil
}

func (s *kapSocket) sendRaw(ctx context.Context, payload any) error {
	if s.closed.Load() {
		return core.IoError("Kimi KAP WebSocket is closed")
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	wCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return s.conn.Write(wCtx, websocket.MessageText, b)
}

func (s *kapSocket) command(ctx context.Context, payload map[string]json.RawMessage) (json.RawMessage, error) {
	if s.closed.Load() {
		return nil, core.IoError("Kimi KAP WebSocket is not open")
	}
	reqID := uuid.New().String()
	reqBytes, _ := json.Marshal(reqID)
	msg := make(map[string]json.RawMessage, len(payload)+1)
	maps.Copy(msg, payload)
	msg["request_id"] = reqBytes

	ch := make(chan json.RawMessage, 1)
	s.mu.Lock()
	s.pending[reqID] = ch
	s.mu.Unlock()

	if err := s.sendRaw(ctx, msg); err != nil {
		s.mu.Lock()
		delete(s.pending, reqID)
		s.mu.Unlock()
		return nil, err
	}

	cCtx, cancel := context.WithTimeout(ctx, kapSubscribeBudget)
	defer cancel()
	select {
	case raw, ok := <-ch:
		if !ok {
			return nil, core.IoError("Kimi KAP WebSocket closed")
		}
		var resp struct {
			Code *int   `json:"code"`
			Msg  string `json:"msg"`
		}
		_ = json.Unmarshal(raw, &resp)
		if resp.Code != nil && *resp.Code != 0 {
			errMsg := resp.Msg
			if errMsg == "" {
				errMsg = fmt.Sprintf("KAP WS error %d", *resp.Code)
			}
			return nil, &kapAPIError{Code: *resp.Code, Msg: errMsg, HTTPStatus: 200}
		}
		return raw, nil
	case <-cCtx.Done():
		s.mu.Lock()
		delete(s.pending, reqID)
		s.mu.Unlock()
		return nil, core.IoError("Kimi KAP WebSocket command timed out")
	}
}

func (s *kapSocket) close() {
	if s == nil {
		return
	}
	s.closed.Store(true)
	_ = s.conn.Close(websocket.StatusNormalClosure, "")
	_ = s.tasks.Shutdown(500 * time.Millisecond)
}

func toKapMcpServers(servers []core.McpServer) map[string]json.RawMessage {
	if len(servers) == 0 {
		return nil
	}
	out := make(map[string]json.RawMessage, len(servers))
	for _, srv := range servers {
		if srv.Kind == core.McpServerHttp || (srv.Kind == 0 && srv.URL != "") {
			hdrs := make(map[string]string, len(srv.Headers))
			for _, h := range srv.Headers {
				hdrs[h.Key] = h.Value
			}
			b, _ := json.Marshal(struct {
				Transport string            `json:"transport"`
				URL       string            `json:"url"`
				Headers   map[string]string `json:"headers,omitempty"`
			}{Transport: "http", URL: srv.URL, Headers: hdrs})
			out[srv.Name] = b
		} else {
			env := make(map[string]string, len(srv.Env))
			for _, e := range srv.Env {
				env[e.Key] = e.Value
			}
			b, _ := json.Marshal(struct {
				Transport string            `json:"transport"`
				Command   string            `json:"command"`
				Args      []string          `json:"args,omitempty"`
				Env       map[string]string `json:"env,omitempty"`
			}{Transport: "stdio", Command: srv.Command, Args: srv.Args, Env: env})
			out[srv.Name] = b
		}
	}
	return out
}

func buildKapContent(cwd string, content []core.ContentBlock) ([]json.RawMessage, error) {
	var images []json.RawMessage
	var texts []string
	for _, blk := range content {
		switch blk.Kind {
		case core.ContentText:
			if blk.Text != "" {
				texts = append(texts, blk.Text)
			}
		case core.ContentFile:
			t, err := core.FileAsText(cwd, blk.Path, blk.Lines)
			if err != nil {
				return nil, err
			}
			texts = append(texts, t)
		case core.ContentImage:
			mime, data, err := core.ReadImageBytes(cwd, blk.Path, func(full string) string {
				return "unsupported image format for " + full
			})
			if err != nil {
				return nil, err
			}
			b, _ := json.Marshal(struct {
				Type   string `json:"type"`
				Source struct {
					Kind      string `json:"kind"`
					MediaType string `json:"media_type"`
					Data      string `json:"data"`
				} `json:"source"`
			}{
				Type: "image",
				Source: struct {
					Kind      string `json:"kind"`
					MediaType string `json:"media_type"`
					Data      string `json:"data"`
				}{
					Kind:      "base64",
					MediaType: mime,
					Data:      base64.StdEncoding.EncodeToString(data),
				},
			})
			images = append(images, b)
		}
	}
	joined := strings.Join(texts, "\n")
	out := append([]json.RawMessage(nil), images...)
	if joined != "" || len(images) == 0 {
		b, _ := json.Marshal(struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}{Type: "text", Text: joined})
		out = append(out, b)
	}
	return out, nil
}

func bootKimiKapProcess(ctx context.Context, binary string, opts core.SessionOptions) (KapBootInfo, *core.ChildProcess, *core.LineChild, error) {
	args := append([]string{"web", "--json", "--host", "127.0.0.1", "--port", "0"}, opts.LaunchArgs...)
	type bootOutcome struct {
		info KapBootInfo
		err  error
	}
	bootCh := make(chan bootOutcome, 1)
	var bootOnce sync.Once
	proc := core.NewChildProcess()

	child, err := core.SpawnLineChild(core.SpawnSpec{
		Label:   "kimi-kap",
		Binary:  binary,
		Args:    args,
		Cwd:     opts.Cwd,
		Env:     opts.Env,
		Options: &opts,
	}, func(line string) {
		if info, ok := ParseKimiKapBootLine(line); ok {
			bootOnce.Do(func() {
				bootCh <- bootOutcome{info: info}
			})
		}
	}, func(code *int, stderr string) {
		bootOnce.Do(func() {
			bootCh <- bootOutcome{err: core.ProtocolError(core.FormatExitMessage("kimi web", code, stderr))}
		})
	})
	if err != nil {
		return KapBootInfo{}, nil, nil, err
	}
	proc.Attach(child)

	bTimer := time.NewTimer(kapBootTimeout)
	defer bTimer.Stop()
	select {
	case out := <-bootCh:
		if out.err != nil {
			child.Kill(context.Background())
			return KapBootInfo{}, nil, nil, out.err
		}
		return out.info, proc, child, nil
	case <-bTimer.C:
		child.Kill(context.Background())
		return KapBootInfo{}, nil, nil, core.ProtocolError("Kimi KAP server did not become ready in time")
	case <-ctx.Done():
		child.Kill(context.Background())
		return KapBootInfo{}, nil, nil, core.IoError(ctx.Err().Error())
	}
}

func listKimiKapModels(ctx context.Context, binary string) ([]core.ModelInfo, error) {
	boot, _, child, err := bootKimiKapProcess(ctx, binary, core.SessionOptions{Cwd: os.TempDir()})
	if err != nil {
		return nil, err
	}
	defer func() {
		_, _ = kapHTTPRequest(context.Background(), boot.Origin, boot.Token, http.MethodPost, "/shutdown", struct{}{})
		child.Kill(context.Background())
	}()

	data, err := kapHTTPRequest(ctx, boot.Origin, boot.Token, http.MethodGet, "/models", nil)
	if err != nil {
		return nil, err
	}
	return parseKimiKapModels(data)
}

type kapModelItem struct {
	ID                    string   `json:"id"`
	Model                 string   `json:"model"`
	Name                  string   `json:"name"`
	DisplayName           string   `json:"display_name"`
	IsDefault             bool     `json:"is_default"`
	SupportEfforts        []string `json:"support_efforts"`
	DefaultEffort         string   `json:"default_effort"`
	ThinkingEfforts       []string `json:"thinking_efforts"`
	DefaultThinkingEffort string   `json:"default_thinking_effort"`
}

func parseKimiKapModels(data json.RawMessage) ([]core.ModelInfo, error) {
	var payload struct {
		Items  []kapModelItem `json:"items"`
		Models []kapModelItem `json:"models"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, core.ProtocolError("Kimi KAP /models returned invalid JSON: " + err.Error())
	}
	rawItems := payload.Items
	if len(rawItems) == 0 {
		rawItems = payload.Models
	}
	out := make([]core.ModelInfo, 0, len(rawItems))
	for _, m := range rawItems {
		id := strings.TrimSpace(m.Model)
		if id == "" {
			id = strings.TrimSpace(m.ID)
		}
		if id == "" {
			continue
		}
		name := strings.TrimSpace(m.DisplayName)
		if name == "" {
			name = strings.TrimSpace(m.Name)
		}
		if name == "" {
			name = id
		}
		info := core.NewModelInfo(id, name)
		info.IsDefault = m.IsDefault
		efforts := m.SupportEfforts
		if len(efforts) == 0 {
			efforts = m.ThinkingEfforts
		}
		if len(efforts) > 0 {
			info.EffortLevels = append([]string(nil), efforts...)
		}
		def := strings.TrimSpace(m.DefaultEffort)
		if def == "" {
			def = strings.TrimSpace(m.DefaultThinkingEffort)
		}
		if def != "" {
			info.DefaultEffort = &def
		}
		out = append(out, info)
	}
	return out, nil
}

func openKimiKapSession(ctx context.Context, binary string, opts core.SessionOptions) (core.Session, error) {
	if opts.Resume != nil && len(opts.AdditionalDirectories) > 0 {
		return nil, core.UnsupportedError("additional_directories", "kimi applies additionalDirectories only when creating a session")
	}
	if err := checkKimiKapLaunchArgs(opts.LaunchArgs); err != nil {
		return nil, err
	}

	boot, proc, child, err := bootKimiKapProcess(ctx, binary, opts)
	if err != nil {
		return nil, err
	}

	cleanupOnFail := func(ws *kapSocket, wsID string) {
		if ws != nil {
			ws.close()
		}
		if wsID != "" {
			_, _ = kapHTTPRequest(context.Background(), boot.Origin, boot.Token, http.MethodDelete, "/workspaces/"+url.PathEscape(wsID), nil)
		}
		_, _ = kapHTTPRequest(context.Background(), boot.Origin, boot.Token, http.MethodPost, "/shutdown", struct{}{})
		child.Kill(context.Background())
	}

	metaData, err := kapHTTPRequest(ctx, boot.Origin, boot.Token, http.MethodGet, "/meta", nil)
	if err != nil {
		cleanupOnFail(nil, "")
		return nil, err
	}
	if !HasRequiredKapCapabilities(metaData) {
		cleanupOnFail(nil, "")
		return nil, core.NotAvailableError("requires kimi >= 2.7.3 with full KAP WebSocket capabilities")
	}
	authData, err := kapHTTPRequest(ctx, boot.Origin, boot.Token, http.MethodGet, "/auth", nil)
	if err != nil {
		cleanupOnFail(nil, "")
		return nil, err
	}
	var authState struct {
		Authenticated *bool  `json:"authenticated"`
		ModelsReady   *bool  `json:"models_ready"`
		Status        string `json:"status"`
	}
	_ = json.Unmarshal(authData, &authState)
	if (authState.Authenticated != nil && !*authState.Authenticated) ||
		(authState.ModelsReady != nil && !*authState.ModelsReady) ||
		authState.Status == "unauthenticated" {
		cleanupOnFail(nil, "")
		return nil, core.NotAvailableError("Kimi is not authenticated; run `kimi login` first")
	}

	var workspaceID string
	if len(opts.AdditionalDirectories) > 0 {
		wsData, wsErr := kapHTTPRequest(ctx, boot.Origin, boot.Token, http.MethodPost, "/workspaces", struct {
			Root           string   `json:"root"`
			AdditionalDirs []string `json:"additional_dirs"`
		}{Root: opts.Cwd, AdditionalDirs: opts.AdditionalDirectories})
		if wsErr != nil {
			cleanupOnFail(nil, "")
			return nil, wsErr
		}
		var wsResp struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(wsData, &wsResp)
		workspaceID = wsResp.ID
	}

	permMode := "yolo"
	if opts.InheritsNativePermissions() {
		permMode = "default"
	} else {
		switch opts.PermissionMode.Effective() {
		case core.PermissionPlan:
			permMode = "plan"
		case core.PermissionAsk, core.PermissionAcceptEdits:
			permMode = "default"
		}
	}
	agentCfg := struct {
		PermissionMode string  `json:"permission_mode"`
		Model          *string `json:"model,omitempty"`
		Thinking       *string `json:"thinking,omitempty"`
	}{
		PermissionMode: permMode,
		Model:          opts.Model,
		Thinking:       opts.Effort,
	}
	mcpMap := toKapMcpServers(opts.McpServers)

	var sessionID string
	if opts.Resume == nil {
		createBody := struct {
			Cwd                string                     `json:"cwd,omitempty"`
			WorkspaceID        string                     `json:"workspace_id,omitempty"`
			AgentConfig        any                        `json:"agent_config"`
			McpServers         map[string]json.RawMessage `json:"mcp_servers,omitempty"`
			AppendSystemPrompt *string                    `json:"append_system_prompt,omitempty"`
		}{
			AgentConfig:        agentCfg,
			McpServers:         mcpMap,
			AppendSystemPrompt: opts.AppendSystemPrompt,
		}
		if workspaceID != "" {
			createBody.WorkspaceID = workspaceID
		} else {
			createBody.Cwd = opts.Cwd
		}
		sessData, sErr := kapHTTPRequest(ctx, boot.Origin, boot.Token, http.MethodPost, "/sessions", createBody)
		if sErr != nil {
			cleanupOnFail(nil, workspaceID)
			return nil, sErr
		}
		var created struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(sessData, &created)
		sessionID = created.ID
	} else {
		resumeID := strings.TrimSpace(*opts.Resume)
		existingData, gErr := kapHTTPRequest(ctx, boot.Origin, boot.Token, http.MethodGet, "/sessions/"+url.PathEscape(resumeID), nil)
		if gErr != nil {
			cleanupOnFail(nil, workspaceID)
			return nil, core.RejectedError("session_not_found: " + gErr.Error())
		}
		var existing struct {
			Cwd string `json:"cwd"`
		}
		_ = json.Unmarshal(existingData, &existing)
		if existing.Cwd != "" && existing.Cwd != opts.Cwd {
			cleanupOnFail(nil, workspaceID)
			return nil, core.UnsupportedError("cwd", fmt.Sprintf("session %s belongs to cwd %s, got %s", resumeID, existing.Cwd, opts.Cwd))
		}
		resumeBody := struct {
			AgentConfig        any                        `json:"agent_config"`
			McpServers         map[string]json.RawMessage `json:"mcp_servers,omitempty"`
			AppendSystemPrompt *string                    `json:"append_system_prompt,omitempty"`
		}{
			AgentConfig:        agentCfg,
			McpServers:         mcpMap,
			AppendSystemPrompt: opts.AppendSystemPrompt,
		}
		_, rErr := kapHTTPRequest(ctx, boot.Origin, boot.Token, http.MethodPost, "/sessions/"+url.PathEscape(resumeID)+":resume", resumeBody)
		if rErr != nil {
			cleanupOnFail(nil, workspaceID)
			return nil, rErr
		}
		sessionID = resumeID
	}
	if sessionID == "" {
		cleanupOnFail(nil, workspaceID)
		return nil, core.ProtocolError("Kimi KAP returned no session id")
	}

	sc, err := core.OpenSessionCore(kimiRuntimeID, sessionID, &opts, opts.Model)
	if err != nil {
		cleanupOnFail(nil, workspaceID)
		return nil, err
	}

	drv := &kapDriver{
		core:               sc,
		proc:               proc,
		origin:             boot.Origin,
		token:              boot.Token,
		sessionID:          sessionID,
		workspaceID:        workspaceID,
		cwd:                opts.Cwd,
		permissionMode:     opts.PermissionMode.Effective(),
		inheritPermissions: opts.InheritsNativePermissions(),
		hostQuestions:      opts.HostsUserQuestions(),
		projector:          NewKapProjector(),
		interactions:       make(map[string]kapPendingInteraction),
	}

	agentReady := make(chan *string, 1)
	turnsReady := make(chan error, 1)
	var sawAgent, sawTurns atomic.Bool

	ws, err := connectKapSocket(ctx, boot.WSURL, boot.Token, func(rawLine string, frame map[string]json.RawMessage) {
		frameType, _ := kapStr(frame["type"])
		agentID, hasAgent := kapStr(frame["agent_id"])
		isMain := !hasAgent || agentID == "" || agentID == "main"
		if isMain && frameType == "agent" && sawAgent.CompareAndSwap(false, true) {
			var mPtr *string
			if m, okM := kapStr(frame["model"]); okM && m != "" {
				mPtr = &m
			}
			agentReady <- mPtr
		}
		if isMain && (frameType == "turns" || frameType == "turns.failed") && sawTurns.CompareAndSwap(false, true) {
			if frameType == "turns.failed" {
				msg, _ := kapStr(frame["msg"])
				if msg == "" {
					msg = "failed to load initial Kimi KAP turns"
				}
				turnsReady <- core.ProtocolError(msg)
			} else {
				turnsReady <- nil
			}
		}
		drv.onFrame(rawLine, frame)
	}, func() {
		if !drv.disposing.Load() {
			msg := "Kimi KAP WebSocket closed unexpectedly"
			sc.Finish(&msg)
			child.SignalKill()
		}
	})
	if err != nil {
		cleanupOnFail(nil, workspaceID)
		return nil, err
	}
	drv.socket = ws

	subPayload := map[string]json.RawMessage{
		"type":       mustMarshalRaw("subscribe"),
		"session_id": mustMarshalRaw(sessionID),
		"agent_ids":  mustMarshalRaw([]string{"main"}),
	}
	if _, err := ws.command(ctx, subPayload); err != nil {
		cleanupOnFail(ws, workspaceID)
		return nil, err
	}

	subTimer := time.NewTimer(kapSubscribeBudget)
	defer subTimer.Stop()
	var confirmedModel *string
	select {
	case confirmedModel = <-agentReady:
	case <-subTimer.C:
		cleanupOnFail(ws, workspaceID)
		return nil, core.ProtocolError("timed out waiting for initial Kimi KAP agent snapshot")
	case <-ctx.Done():
		cleanupOnFail(ws, workspaceID)
		return nil, core.IoError(ctx.Err().Error())
	}
	select {
	case tErr := <-turnsReady:
		if tErr != nil {
			cleanupOnFail(ws, workspaceID)
			return nil, tErr
		}
	case <-subTimer.C:
		cleanupOnFail(ws, workspaceID)
		return nil, core.ProtocolError("timed out waiting for initial Kimi KAP turns boundary")
	case <-ctx.Done():
		cleanupOnFail(ws, workspaceID)
		return nil, core.IoError(ctx.Err().Error())
	}

	if confirmedModel == nil {
		confirmedModel = opts.Model
	}
	sc.EmitRoot(core.EventKind{
		Type:      core.EventSessionStarted,
		SessionID: sessionID,
		Model:     confirmedModel,
	})
	drv.opened.Store(true)

	kapCaps := core.Capabilities{
		Resume:             true,
		Steer:              true,
		Queue:              true,
		QueueDurable:       false,
		PermissionRequests: true,
		ModelSelection:     true,
		Subagents:          true,
		Attribution:        core.AttributionAttributed,
		Images:             true,
		Usage:              true,
	}
	cs := core.NewCoreSession(sc, drv, kapCaps)
	cs.ApplySessionOptions(&opts)
	return cs, nil
}

type kapDriver struct {
	core.BaseDriver

	core               *core.SessionCore
	proc               *core.ChildProcess
	socket             *kapSocket
	origin             string
	token              string
	sessionID          string
	workspaceID        string
	cwd                string
	permissionMode     core.PermissionMode
	inheritPermissions bool
	hostQuestions      bool

	projMu       sync.Mutex
	projector    *KapProjector
	interMu      sync.Mutex
	interactions map[string]kapPendingInteraction

	opened    atomic.Bool
	disposing atomic.Bool
}

func (d *kapDriver) ProcessGroupID() *uint32 {
	return d.proc.PID()
}

func (d *kapDriver) CheckContent(content []core.ContentBlock) error {
	_, err := buildKapContent(d.cwd, content)
	return err
}

func (d *kapDriver) StartTurn(ctx context.Context, content []core.ContentBlock) error {
	parts, err := buildKapContent(d.cwd, content)
	if err != nil {
		return err
	}
	promptID := d.core.InputID()
	if promptID == "" {
		promptID = uuid.New().String()
	}
	_, err = kapHTTPRequest(ctx, d.origin, d.token, http.MethodPost,
		"/sessions/"+url.PathEscape(d.sessionID)+"/prompts",
		struct {
			PromptID string            `json:"prompt_id"`
			Content  []json.RawMessage `json:"content"`
		}{PromptID: promptID, Content: parts},
	)
	return err
}

func (d *kapDriver) Steer(ctx context.Context, content []core.ContentBlock) error {
	parts, err := buildKapContent(d.cwd, content)
	if err != nil {
		return err
	}
	promptID := uuid.New().String()
	_, err = kapHTTPRequest(ctx, d.origin, d.token, http.MethodPost,
		"/sessions/"+url.PathEscape(d.sessionID)+"/steer",
		struct {
			PromptID string            `json:"prompt_id"`
			Content  []json.RawMessage `json:"content"`
		}{PromptID: promptID, Content: parts},
	)
	return err
}

func (d *kapDriver) Abort(ctx context.Context) error {
	d.projMu.Lock()
	d.projector.AbortRequested = true
	d.projMu.Unlock()
	data, err := kapHTTPRequest(ctx, d.origin, d.token, http.MethodPost,
		"/sessions/"+url.PathEscape(d.sessionID)+":cancel", struct{}{})
	if err != nil {
		return err
	}
	var res struct {
		Cancelled *bool `json:"cancelled"`
	}
	_ = json.Unmarshal(data, &res)
	if res.Cancelled != nil && !*res.Cancelled {
		return core.Rejected(core.RejectionNoActiveTurn, "Kimi reported no active turn to cancel")
	}
	return nil
}

func (d *kapDriver) Compact(ctx context.Context) error {
	_, err := kapHTTPRequest(ctx, d.origin, d.token, http.MethodPost,
		"/sessions/"+url.PathEscape(d.sessionID)+":compact", struct{}{})
	return err
}

func (d *kapDriver) StopTask(ctx context.Context, id string) error {
	d.projMu.Lock()
	agentID := d.projector.TaskAgent(id)
	d.projMu.Unlock()
	_, err := d.socket.command(ctx, map[string]json.RawMessage{
		"type":       mustMarshalRaw("task.stop"),
		"session_id": mustMarshalRaw(d.sessionID),
		"agent_id":   mustMarshalRaw(agentID),
		"task_id":    mustMarshalRaw(id),
	})
	if err != nil {
		return core.Rejected(core.RejectionRuntimeRefused, err.Error())
	}
	return nil
}

func (d *kapDriver) RespondPermission(ctx context.Context, requestID string, decision core.PermissionDecision) error {
	d.interMu.Lock()
	_, ok := d.interactions[requestID]
	delete(d.interactions, requestID)
	d.interMu.Unlock()
	if !ok {
		return core.Rejected(core.RejectionUnknownRequest, "interaction is no longer pending")
	}
	decStr := "denied"
	if decision.Kind == core.DecisionAllowOnce || decision.Kind == core.DecisionAllowAlways {
		decStr = "approved"
	}
	_, err := kapHTTPRequest(ctx, d.origin, d.token, http.MethodPost,
		"/sessions/"+url.PathEscape(d.sessionID)+"/interactions/"+url.PathEscape(requestID),
		struct {
			Kind     string `json:"kind"`
			Decision string `json:"decision"`
		}{Kind: "approval", Decision: decStr},
	)
	return err
}

func (d *kapDriver) AnswerQuestion(ctx context.Context, requestID string, answer core.UserQuestionAnswer) (*core.UserQuestionPrompt, error) {
	d.interMu.Lock()
	entry, ok := d.interactions[requestID]
	if !ok {
		d.interMu.Unlock()
		return nil, core.Rejected(core.RejectionUnknownRequest, "interaction is no longer pending")
	}
	promptCopy := core.CloneQuestionPrompt(entry.prompt)
	var payload any
	if answer.Declined {
		delete(d.interactions, requestID)
		d.interMu.Unlock()
		payload = struct {
			Kind      string `json:"kind"`
			Dismissed bool   `json:"dismissed"`
		}{Kind: "question", Dismissed: true}
	} else {
		var ansStr string
		if len(entry.prompt.Questions) > 0 {
			q0 := entry.prompt.Questions[0]
			if itemAns, hasAns := entry.prompt.LookupItemAnswer(q0)(answer); hasAns {
				formatted, fErr := core.FormatQuestionItemText(q0, itemAns)
				if fErr != nil {
					d.interMu.Unlock()
					return nil, fErr
				}
				ansStr = formatted
			}
		}
		delete(d.interactions, requestID)
		d.interMu.Unlock()
		payload = struct {
			Kind   string `json:"kind"`
			Answer string `json:"answer"`
		}{Kind: "question", Answer: ansStr}
	}
	_, err := kapHTTPRequest(ctx, d.origin, d.token, http.MethodPost,
		"/sessions/"+url.PathEscape(d.sessionID)+"/interactions/"+url.PathEscape(requestID),
		payload,
	)
	if err != nil {
		return nil, err
	}
	return &promptCopy, nil
}

func (d *kapDriver) Dispose(ctx context.Context) {
	if !d.disposing.CompareAndSwap(false, true) {
		return
	}
	if d.socket != nil {
		d.socket.close()
	}
	if d.workspaceID != "" {
		_, _ = kapHTTPRequest(ctx, d.origin, d.token, http.MethodDelete, "/workspaces/"+url.PathEscape(d.workspaceID), nil)
	}
	_, _ = kapHTTPRequest(ctx, d.origin, d.token, http.MethodPost, "/shutdown", struct{}{})
	d.proc.Dispose(ctx, d.core)
}

func (d *kapDriver) SignalDispose() {
	d.disposing.Store(true)
	if d.socket != nil {
		d.socket.close()
	}
	d.proc.SignalDispose(d.core)
}

func (d *kapDriver) onFrame(rawLine string, frame map[string]json.RawMessage) {
	d.projMu.Lock()
	res := d.projector.FeedWithPolicy(frame, d.permissionMode, d.inheritPermissions, d.hostQuestions)
	d.projMu.Unlock()

	if len(res.SubscribeAgents) > 0 && d.socket != nil && !d.socket.closed.Load() {
		agents := append([]string(nil), res.SubscribeAgents...)
		d.core.Spawn(func() {
			_, _ = d.socket.command(context.Background(), map[string]json.RawMessage{
				"type":       mustMarshalRaw("subscribe"),
				"session_id": mustMarshalRaw(d.sessionID),
				"agent_ids":  mustMarshalRaw(agents),
			})
		})
	}
	if res.ContextWindow != nil {
		d.core.UpdateContextWindow(res.ContextWindow[0], res.ContextWindow[1])
	}
	if res.AutoApproveID != "" {
		interID := res.AutoApproveID
		d.core.Spawn(func() {
			_, _ = kapHTTPRequest(context.Background(), d.origin, d.token, http.MethodPost,
				"/sessions/"+url.PathEscape(d.sessionID)+"/interactions/"+url.PathEscape(interID),
				struct {
					Kind     string `json:"kind"`
					Decision string `json:"decision"`
				}{Kind: "approval", Decision: "approved"},
			)
		})
	}
	if res.AutoDenyID != "" {
		interID := res.AutoDenyID
		d.core.Spawn(func() {
			_, _ = kapHTTPRequest(context.Background(), d.origin, d.token, http.MethodPost,
				"/sessions/"+url.PathEscape(d.sessionID)+"/interactions/"+url.PathEscape(interID),
				struct {
					Kind     string `json:"kind"`
					Decision string `json:"decision"`
				}{Kind: "approval", Decision: "denied"},
			)
		})
	}
	if res.AutoDismissQuestionID != "" {
		interID := res.AutoDismissQuestionID
		d.core.Spawn(func() {
			_, _ = kapHTTPRequest(context.Background(), d.origin, d.token, http.MethodPost,
				"/sessions/"+url.PathEscape(d.sessionID)+"/interactions/"+url.PathEscape(interID),
				struct {
					Kind      string `json:"kind"`
					Dismissed bool   `json:"dismissed"`
				}{Kind: "question", Dismissed: true},
			)
		})
	}
	if res.PendingInteractionID != "" {
		d.interMu.Lock()
		d.interactions[res.PendingInteractionID] = res.PendingInteraction
		d.interMu.Unlock()
	}
	if !d.opened.Load() && len(res.Events) == 0 {
		return
	}
	guard := d.core.RecordRaw("kap/"+res.FrameType, res.AgentPath, rawLine, mustMarshalRaw(frame))
	for _, ev := range res.Events {
		guard.Emit(res.AgentPath, ev)
	}
	guard.Close()
}
