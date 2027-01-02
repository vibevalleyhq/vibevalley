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
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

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
var requiredKapCapabilities = []string{
	"websocket",
	"tasks",
	"session_ephemeral_mcp",
	"session_append_system_prompt",
	"steer_parent_correlation",
}

var kimiKapManagedFlags = []string{
	"--json", "--host", "--port", "--open", "--no-open", "--socket",
	"--remote-control", "--rc", "--dangerous-bypass-auth",
	"--allow-remote-shutdown", "--debug-endpoints", "--managed-by",
}

// KapBootInfo holds the ephemeral local origin, WebSocket URL, and bearer token printed by `kimi web --json`.
type kapBootInfo struct {
	Origin          string `json:"origin"`
	WSURL           string `json:"ws_url"`
	Token           string `json:"token"`
	ProtocolVersion string `json:"kimi_agent_protocol_version"`
}

// ParseKimiKapBootLine parses one JSON stdout line from `kimi web --json --host 127.0.0.1 --port 0`.
func parseKimiKapBootLine(line string) (kapBootInfo, bool) {
	var info kapBootInfo
	if json.Unmarshal([]byte(strings.TrimSpace(line)), &info) != nil {
		return kapBootInfo{}, false
	}
	if info.Token == "" || info.ProtocolVersion == "" {
		return kapBootInfo{}, false
	}
	if !kapOriginRE.MatchString(info.Origin) || !kapWSURLRE.MatchString(info.WSURL) {
		return kapBootInfo{}, false
	}
	return info, true
}

// HasRequiredKapCapabilities verifies that `/api/v1/meta` data advertises all RequiredKapCapabilities.
func hasRequiredKapCapabilities(metaData json.RawMessage) bool {
	var parsed struct {
		Capabilities map[string]bool `json:"capabilities"`
	}
	if json.Unmarshal(metaData, &parsed) != nil || parsed.Capabilities == nil {
		return false
	}
	for _, key := range requiredKapCapabilities {
		if !parsed.Capabilities[key] {
			return false
		}
	}
	return true
}

// IsKimiKapCandidate reports whether version is Kimi `>= 2.7.3` or `>= 2.7.2-botiverse.1`.
func isKimiKapCandidate(version string) bool {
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
type kimiRuntime struct{}

// NewKimiRuntime constructs a KimiRuntime.
func newKimiRuntime() *kimiRuntime {
	return &kimiRuntime{}
}

func (r *kimiRuntime) ID() string             { return kimiRuntimeID }
func (r *kimiRuntime) DisplayName() string    { return "Kimi CLI" }
func (r *kimiRuntime) ProbesStartAgent() bool { return true }
func (r *kimiRuntime) Capabilities() core.Capabilities {
	spec, _ := core.LookupRuntimeSpec(kimiRuntimeID)
	return spec.Capabilities
}
func (r *kimiRuntime) RefusedOptions() []core.RefusableOption {
	return core.RuntimeRefusedOptions(kimiRuntimeID)
}
func (r *kimiRuntime) Installation(ctx context.Context) core.Installation {
	path, ok := core.FindBinary(kimiRuntimeID)
	if !ok {
		return core.Installation{Kind: core.InstallNotInstalled}
	}
	ver := probeKimiVersion(ctx, path)
	var verPtr *string
	if ver != "" {
		verPtr = &ver
	}
	if !isKimiKapCandidate(ver) {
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
func (r *kimiRuntime) ListModels(ctx context.Context) ([]core.ModelInfo, error) {
	opts := core.SessionOptions{}
	path, err := opts.ResolveBinary(kimiRuntimeID)
	if err != nil {
		return nil, err
	}
	if !isKimiKapCandidate(probeKimiVersion(ctx, path)) {
		return nil, core.NotAvailableError("requires kimi >= 2.7.3 (KAP WebSocket)")
	}
	return listKimiKapModels(ctx, path)
}
func (r *kimiRuntime) AccountUsage(_ context.Context) (core.AccountUsage, error) {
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

func (r *kimiRuntime) Open(ctx context.Context, opts core.SessionOptions) (core.Session, error) {
	if err := opts.Prepare(kimiRuntimeID); err != nil {
		return nil, err
	}
	binary, err := opts.ResolveBinary(kimiRuntimeID)
	if err != nil {
		return nil, err
	}
	version := probeKimiVersion(ctx, binary)
	if !isKimiKapCandidate(version) {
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
				if strings.EqualFold(h.Key, "MCP-Protocol-Version") {
					continue
				}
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
				return fmt.Sprintf("unsupported image format for %s", full)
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
