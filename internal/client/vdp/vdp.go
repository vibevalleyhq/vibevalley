// Package vdp implements VibeValley's slim loopback domain-state debug gate.
// Disabled by default; enabled only when VIBEVALLEY_DEBUG_PORT is configured, writing a 0600
// random-token debug.json descriptor via internal/env.
//
// Native UI inspection, input synthesis, menu actions, frame settling, and PNG capture are
// delegated to MyGo's official automation plugin (github.com/egoist/mygo/plugins/automation,
// configured via MYGO_AUTOMATION). This gate serves only the 11 VibeValley-specific domain,
// PTY, telemetry, and bridge-slice commands.
package vdp

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	vdpproto "vibevalley.dev/vibevalley/internal/protocol/vdp"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

const (
	defaultVDPWidth  float32 = 1440
	defaultVDPHeight float32 = 900
)

// Gate hosts the loopback VDP HTTP/JSON-RPC domain gate and debug.json discovery guard.
type Gate struct {
	sh      Target
	homeDir string
	token   kitcore.Secret[string]

	mu           sync.RWMutex
	listener     net.Listener
	server       *http.Server
	guard        *env.DebugEndpointGuard
	tasks        *kitcore.TaskGroup
	endpointInfo vdpproto.VdpEndpointInfo
}

// CommandRequest is the JSON-RPC wire request accepted by POST /vdp.
type CommandRequest struct {
	ID     string          `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

// CommandResponse is the JSON-RPC wire response returned by POST /vdp.
type CommandResponse struct {
	ID        string             `json:"id"`
	OK        bool               `json:"ok"`
	Result    json.RawMessage    `json:"result,omitempty"`
	Error     string             `json:"error,omitempty"`
	ErrorCode int32              `json:"errorCode,omitempty"`
	ErrObj    *vdpproto.VdpError `json:"vdpError,omitempty"`
}

// NewGate creates a slim VDP domain debug gate bound to target and homeDir.
func NewGate(sh Target, homeDir string) *Gate {
	if homeDir == "" {
		homeDir = env.Home()
	}
	var rawTok [24]byte
	_, _ = rand.Read(rawTok[:])
	return &Gate{
		sh:      sh,
		homeDir: homeDir,
		token:   kitcore.NewSecret(hex.EncodeToString(rawTok[:])),
	}
}

// Start binds 127.0.0.1:<port> (0 chooses an ephemeral port), writes 0600 debug.json
// (advertising MYGO_AUTOMATION when set), and begins serving VDP domain commands.
func (g *Gate) Start(ctx context.Context, port int) (addr string, err error) {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return "", fmt.Errorf("vdp: listen: %w", err)
	}
	tcpAddr := ln.Addr().(*net.TCPAddr)
	appVer := "0.0.0"
	if g.sh != nil {
		if v := g.sh.VDPAppVersion(); v != "" {
			appVer = v
		}
	}
	info := vdpproto.VdpEndpointInfo{
		ProtocolVersion:  vdpproto.VdpProtocolVersion,
		Pid:              uint32(os.Getpid()),
		Channel:          env.CurrentChannel().AsStr(),
		AppVersion:       appVer,
		Home:             g.homeDir,
		Port:             uint16(tcpAddr.Port),
		HttpUrl:          fmt.Sprintf("http://127.0.0.1:%d", tcpAddr.Port),
		AutomationSocket: strings.TrimSpace(os.Getenv("MYGO_AUTOMATION")),
		Token:            g.token.Expose(),
		StartedAt:        time.Now().UnixMilli(),
	}
	guard, err := env.WriteDebugEndpoint(g.homeDir, info)
	if err != nil {
		_ = ln.Close()
		return "", fmt.Errorf("vdp: write debug.json: %w", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /json/version", g.handleVersion)
	mux.HandleFunc("POST /vdp", g.handleHTTP)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	tg := kitcore.NewTaskGroup(ctx)
	tg.Go("vdp-http-server", func(_ context.Context) {
		_ = srv.Serve(ln)
	})

	g.mu.Lock()
	g.listener = ln
	g.server = srv
	g.guard = guard
	g.tasks = tg
	g.endpointInfo = info
	g.mu.Unlock()
	return ln.Addr().String(), nil
}

// Token exposes the bearer token for authorized local test clients.
func (g *Gate) Token() string {
	return g.token.Expose()
}

// Close shuts down the VDP server and removes debug.json cleanly.
func (g *Gate) Close(ctx context.Context) error {
	g.mu.Lock()
	srv := g.server
	guard := g.guard
	tg := g.tasks
	g.server = nil
	g.guard = nil
	g.tasks = nil
	g.mu.Unlock()

	var firstErr error
	if srv != nil {
		if err := srv.Shutdown(ctx); err != nil {
			firstErr = err
		}
	}
	if tg != nil {
		_ = tg.Shutdown(2 * time.Second)
	}
	if guard != nil {
		guard.Close()
	}
	return firstErr
}

func (g *Gate) isAuthorized(r *http.Request) bool {
	expected := []byte(g.token.Expose())
	if len(expected) == 0 {
		return false
	}
	if auth := r.Header.Get("Authorization"); auth != "" {
		if tok, ok := strings.CutPrefix(auth, "Bearer "); ok {
			if subtle.ConstantTimeCompare([]byte(strings.TrimSpace(tok)), expected) == 1 {
				return true
			}
		}
	}
	if qTok := strings.TrimSpace(r.URL.Query().Get("token")); qTok != "" {
		if subtle.ConstantTimeCompare([]byte(qTok), expected) == 1 {
			return true
		}
	}
	return false
}

func writeUnauthorizedJSON(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	_ = json.NewEncoder(w).Encode(struct {
		Error *vdpproto.VdpError `json:"error"`
	}{
		Error: vdpproto.VdpUnauthorized("unauthorized: valid VDP bearer or query token required"),
	})
}

func (g *Gate) handleVersion(w http.ResponseWriter, r *http.Request) {
	if !g.isAuthorized(r) {
		writeUnauthorizedJSON(w)
		return
	}
	g.mu.RLock()
	ver := g.endpointInfo.VersionInfo()
	g.mu.RUnlock()

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(ver)
}

func (g *Gate) handleHTTP(w http.ResponseWriter, r *http.Request) {
	if !g.isAuthorized(r) {
		writeUnauthorizedJSON(w)
		return
	}
	var req CommandRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&req); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(errResp("", vdpproto.VdpParseError("invalid VDP JSON request: "+err.Error())))
		return
	}
	resp := g.Dispatch(r.Context(), req)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func classifyVDPErrorCode(msg string) int32 {
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "unknown vdp method") || strings.Contains(low, "not supported"):
		return vdpproto.VdpErrMethodNotFound
	case strings.Contains(low, "timed out"):
		return vdpproto.VdpErrTimeout
	case strings.Contains(low, "invalid ") || strings.Contains(low, "unknown server.slice"):
		return vdpproto.VdpErrInvalidParams
	default:
		return vdpproto.VdpErrUnavailable
	}
}

func errResp(id string, vdpErr *vdpproto.VdpError) CommandResponse {
	if vdpErr == nil {
		vdpErr = vdpproto.VdpInternalError("unknown VDP error")
	}
	return CommandResponse{
		ID:        id,
		OK:        false,
		Error:     vdpErr.Message,
		ErrorCode: vdpErr.Code,
		ErrObj:    vdpErr,
	}
}

func errFromError(id string, err error) CommandResponse {
	if err == nil {
		return errResp(id, vdpproto.VdpInternalError("unknown VDP error"))
	}
	if vdpErr, ok := errors.AsType[*vdpproto.VdpError](err); ok {
		return errResp(id, vdpErr)
	}
	return errResp(id, vdpproto.NewVdpError(classifyVDPErrorCode(err.Error()), err.Error()))
}

func okResp(id string, v any) CommandResponse {
	if v == nil {
		return CommandResponse{ID: id, OK: true}
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return errResp(id, vdpproto.VdpInternalError(err.Error()))
	}
	return CommandResponse{ID: id, OK: true, Result: raw}
}

func (g *Gate) currentRoute() string {
	if g.sh == nil {
		return ""
	}
	return g.sh.VDPShellState().Route
}

// Dispatch exhaustively handles all 11 converged vdpproto.VdpCommandMethod domain commands.
func (g *Gate) Dispatch(ctx context.Context, req CommandRequest) CommandResponse {
	method := vdpproto.VdpCommandMethod(req.Method)
	switch method {
	case vdpproto.VdpCommandShellGetState:
		var status bridge.ConnectionStatus
		if g.sh != nil && g.sh.VDPBridge() != nil {
			status, _ = g.sh.VDPBridge().Status()
		}
		var snap ShellStateSnapshot
		if g.sh != nil {
			snap = g.sh.VDPShellState()
		}
		type hostedViewState struct {
			Ready  bool     `json:"ready"`
			Errors []string `json:"errors"`
		}
		type startupFailureState struct {
			Kind    string `json:"kind"`
			Summary string `json:"summary"`
		}
		type projectState struct {
			Tabs []any `json:"tabs"`
		}
		return okResp(req.ID, struct {
			Loaded         bool                 `json:"loaded"`
			LoadError      *string              `json:"load_error"`
			StartupFailure *startupFailureState `json:"startup_failure"`
			Route          string               `json:"route"`
			ThemeDark      bool                 `json:"theme_dark"`
			Workbench      hostedViewState      `json:"workbench"`
			Sidebar        hostedViewState      `json:"sidebar"`
			Projects       []projectState       `json:"projects"`
			SubRoute       string               `json:"subRoute"`
			Theme          string               `json:"theme"`
			SidebarOpen    bool                 `json:"sidebarOpen"`
			SplitPaneOpen  bool                 `json:"splitPaneOpen"`
			Opening        bool                 `json:"opening"`
			ConnStatus     string               `json:"connStatus"`
			LayerCount     int                  `json:"layerCount"`
		}{
			Loaded:         true,
			LoadError:      nil,
			StartupFailure: nil,
			Route:          snap.Route,
			ThemeDark:      snap.Theme == "dark",
			Workbench:      hostedViewState{Ready: true, Errors: []string{}},
			Sidebar:        hostedViewState{Ready: true, Errors: []string{}},
			Projects:       []projectState{},
			SubRoute:       snap.SubRoute,
			Theme:          snap.Theme,
			SidebarOpen:    snap.SidebarOpen,
			SplitPaneOpen:  snap.SplitPaneOpen,
			Opening:        snap.Opening,
			ConnStatus:     string(status),
			LayerCount:     snap.LayerCount,
		})

	case vdpproto.VdpCommandShellNavigate:
		var p vdpproto.VdpShellNavigateParams
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &p)
		}
		if p.Route != "" && g.sh != nil {
			_ = g.sh.RunOnUI(ctx, func() {
				g.sh.Navigate(p.Route)
			})
		}
		return okResp(req.ID, struct {
			Route string `json:"route"`
		}{Route: g.currentRoute()})

	case vdpproto.VdpCommandShellSetTheme:
		var p vdpproto.VdpShellSetThemeParams
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &p)
		}
		if p.Dark != nil && g.sh != nil {
			_ = g.sh.RunOnUI(ctx, func() {
				if *p.Dark {
					g.sh.SetTheme("dark")
				} else {
					g.sh.SetTheme("light")
				}
			})
		}
		theme := "light"
		if g.sh != nil {
			theme = g.sh.VDPShellState().Theme
		}
		return okResp(req.ID, struct {
			Theme string `json:"theme"`
		}{Theme: theme})

	case vdpproto.VdpCommandShellGetTerminalGrid:
		return g.handleShellGetTerminalGrid(req)

	case vdpproto.VdpCommandShellSendTerminalInput:
		return g.handleShellSendTerminalInput(req)

	case vdpproto.VdpCommandShellGetUpdateState:
		if g.sh == nil {
			return okResp(req.ID, nil)
		}
		return okResp(req.ID, g.sh.VDPUpdateStateJSON())

	case vdpproto.VdpCommandShellSetDioramaClock:
		var p vdpproto.VdpShellSetDioramaClockParams
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &p)
		}
		if g.sh != nil {
			_ = g.sh.RunOnUI(ctx, func() {
				if p.Seconds != nil {
					v := int64(*p.Seconds * 1000)
					g.sh.VDPSetDioramaClock(&v)
				} else {
					g.sh.VDPSetDioramaClock(nil)
				}
			})
		}
		return okResp(req.ID, nil)

	case vdpproto.VdpCommandShellQuit:
		if g.sh != nil {
			g.sh.VDPQuit()
		}
		return okResp(req.ID, nil)

	case vdpproto.VdpCommandPageGetMetrics:
		if g.sh != nil {
			return okResp(req.ID, g.sh.VDPMetricsJSON(defaultVDPWidth, defaultVDPHeight))
		}
		return okResp(req.ID, struct {
			Width  float32 `json:"width"`
			Height float32 `json:"height"`
		}{Width: defaultVDPWidth, Height: defaultVDPHeight})

	case vdpproto.VdpCommandServerSlice:
		var p vdpproto.VdpServerSliceParams
		if len(req.Params) > 0 {
			if err := json.Unmarshal(req.Params, &p); err != nil {
				return errResp(req.ID, vdpproto.VdpInvalidParams(fmt.Sprintf("invalid Server.slice params: %v", err)))
			}
		}
		if g.sh == nil || g.sh.VDPBridge() == nil {
			return errResp(req.ID, vdpproto.VdpInternalError("bridge unavailable"))
		}
		br := g.sh.VDPBridge()
		switch protocol.SliceKind(p.Name) {
		case protocol.SliceKindBoard:
			return okResp(req.ID, br.Board())
		case protocol.SliceKindSessions:
			return okResp(req.ID, br.Sessions())
		case protocol.SliceKindCollab:
			return okResp(req.ID, br.Collab())
		case protocol.SliceKindInbox:
			return okResp(req.ID, br.Inbox())
		case protocol.SliceKindOps:
			return okResp(req.ID, br.Ops())
		case protocol.SliceKindFarm:
			return okResp(req.ID, br.Farm())
		default:
			return errResp(req.ID, vdpproto.VdpInvalidParams(
				fmt.Sprintf("unknown Server.slice name %q; valid slices: board, sessions, collab, inbox, ops, farm", p.Name),
			))
		}

	case vdpproto.VdpCommandServerInvoke:
		var p vdpproto.VdpServerInvokeParams
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &p)
		}
		if p.Method == "" {
			return okResp(req.ID, nil)
		}
		var body json.RawMessage
		if p.Params != nil {
			body = *p.Params
		}
		if g.sh == nil || g.sh.VDPBridge() == nil {
			return errResp(req.ID, vdpproto.VdpInternalError("bridge unavailable"))
		}
		reply, err := g.sh.VDPBridge().CallRaw(ctx, p.Method, body)
		if err != nil {
			return errFromError(req.ID, err)
		}
		return okResp(req.ID, reply)

	default:
		return errResp(req.ID, vdpproto.VdpMethodNotFound(req.Method))
	}
}

func (g *Gate) handleShellGetTerminalGrid(req CommandRequest) CommandResponse {
	var p vdpproto.VdpShellGetTerminalGridParams
	if len(req.Params) > 0 {
		_ = json.Unmarshal(req.Params, &p)
	}
	termID := ""
	if p.TerminalId != nil {
		termID = *p.TerminalId
	}
	if g.sh != nil {
		if snap, ok := g.sh.VDPTerminalGridJSON(termID); ok {
			return okResp(req.ID, snap)
		}
	}
	return okResp(req.ID, struct {
		Cols int      `json:"cols"`
		Rows int      `json:"rows"`
		Text []string `json:"text"`
	}{Cols: 80, Rows: 24, Text: []string{}})
}

func (g *Gate) handleShellSendTerminalInput(req CommandRequest) CommandResponse {
	var p struct {
		Text  string `json:"text"`
		Enter *bool  `json:"enter,omitempty"`
	}
	if len(req.Params) > 0 {
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return errResp(req.ID, vdpproto.VdpInvalidParams(fmt.Sprintf("invalid Shell.sendTerminalInput params: %v", err)))
		}
	}
	enter := true
	if p.Enter != nil {
		enter = *p.Enter
	}
	if g.sh != nil && (p.Text != "" || len(req.Params) > 0) {
		handled, err := g.sh.SendTerminalInput(p.Text, enter)
		if err != nil {
			return errFromError(req.ID, err)
		}
		return okResp(req.ID, struct {
			Sent bool `json:"sent"`
		}{Sent: handled})
	}
	return okResp(req.ID, struct {
		Sent bool `json:"sent"`
	}{Sent: false})
}
