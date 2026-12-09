// Package vdp implements VibeValley's built-in VDP (VibeValley Debug Protocol) loopback gate.
// Disabled by default; enabled only when VIBEVALLEY_DEBUG_PORT is configured, writing a 0600
// random-token debug.json descriptor via internal/env and exhaustively dispatching all 36
// vdpproto.VdpCommandMethod commands including offscreen PNG frame capture.
package vdp

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/egoist/mygo"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	vdpproto "vibevalley.dev/vibevalley/internal/protocol/vdp"
	kitcore "vibevalley.dev/vibevalley/kit/core"
)

// CaptureFunc returns an RGBA frame capture of the current desktop view (e.g. from ui.Tester or GPU readback).
type CaptureFunc func() (*image.RGBA, error)

// Gate hosts the loopback VDP HTTP/JSON-RPC server and debug.json discovery guard.
type Gate struct {
	sh      Target
	homeDir string
	token   kitcore.Secret[string]
	capture CaptureFunc

	mu           sync.RWMutex
	listener     net.Listener
	server       *http.Server
	guard        *env.DebugEndpointGuard
	tasks        *kitcore.TaskGroup
	endpointInfo vdpproto.VdpEndpointInfo
	attached     map[string]bool
	logEnabled   bool
	logEntries   []LogEntry
	window       *mygo.Window
	width        float32
	height       float32

	driverMu      sync.Mutex
	tester        *myui.Tester
	lazyTester    *myui.Tester
	rootProvider  func() *myui.Tester
	focusedTarget string
}

// LogEntry records one VDP console/diagnostic entry.
type LogEntry struct {
	TimestampMS int64  `json:"timestampMs"`
	Level       string `json:"level"`
	Message     string `json:"message"`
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

// NewGate creates a VDP debug gate bound to target and homeDir.
func NewGate(sh Target, homeDir string, capture CaptureFunc) *Gate {
	if homeDir == "" {
		homeDir = env.Home()
	}
	var rawTok [24]byte
	_, _ = rand.Read(rawTok[:])
	return &Gate{
		sh:       sh,
		homeDir:  homeDir,
		token:    kitcore.NewSecret(hex.EncodeToString(rawTok[:])),
		capture:  capture,
		attached: make(map[string]bool),
	}
}

// Start binds 127.0.0.1:<port> (0 chooses an ephemeral port), writes 0600 debug.json,
// and begins serving VDP commands on a managed kit/core.TaskGroup.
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
		ProtocolVersion: "1",
		Pid:             uint32(os.Getpid()),
		Channel:         env.CurrentChannel().AsStr(),
		AppVersion:      appVer,
		Home:            g.homeDir,
		Port:            uint16(tcpAddr.Port),
		HttpUrl:         fmt.Sprintf("http://127.0.0.1:%d", tcpAddr.Port),
		WsUrl:           fmt.Sprintf("ws://127.0.0.1:%d/devtools", tcpAddr.Port),
		Token:           g.token.Expose(),
		StartedAt:       time.Now().UnixMilli(),
	}
	guard, err := env.WriteDebugEndpoint(g.homeDir, info)
	if err != nil {
		_ = ln.Close()
		return "", fmt.Errorf("vdp: write debug.json: %w", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /devtools", g.handleWS)
	mux.HandleFunc("GET /vdp", g.handleWS)
	mux.HandleFunc("GET /json/version", g.handleVersion)
	mux.HandleFunc("GET /json/list", g.handleTargetListHTTP)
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

// AppendLog adds a diagnostic entry when log capture is enabled.
func (g *Gate) AppendLog(tsMS int64, level, msg string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.logEnabled {
		return
	}
	g.logEntries = append(g.logEntries, LogEntry{
		TimestampMS: tsMS,
		Level:       level,
		Message:     msg,
	})
	if len(g.logEntries) > 500 {
		g.logEntries = g.logEntries[len(g.logEntries)-500:]
	}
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

// Dispatch exhaustively handles all 36 vdpproto.VdpCommandMethod commands.
func (g *Gate) Dispatch(ctx context.Context, req CommandRequest) CommandResponse {
	method := vdpproto.VdpCommandMethod(req.Method)
	switch method {
	case vdpproto.VdpCommandTargetList:
		return okResp(req.ID, g.listTargets())

	case vdpproto.VdpCommandTargetAttach:
		var p vdpproto.VdpTargetAttachParams
		_ = json.Unmarshal(req.Params, &p)
		targetID := p.TargetId
		if targetID == "" {
			targetID = "main"
		}
		g.mu.Lock()
		g.attached[targetID] = true
		g.mu.Unlock()
		return okResp(req.ID, struct {
			Attached string `json:"attached"`
		}{Attached: targetID})

	case vdpproto.VdpCommandTargetDetach:
		var p vdpproto.VdpTargetDetachParams
		_ = json.Unmarshal(req.Params, &p)
		g.mu.Lock()
		delete(g.attached, p.SessionId)
		g.mu.Unlock()
		return okResp(req.ID, nil)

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

	case vdpproto.VdpCommandShellOpenPane:
		var p struct {
			Kind   string          `json:"kind"`
			Params json.RawMessage `json:"params,omitempty"`
		}
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &p)
		}
		var hookErr error
		if g.sh != nil {
			_ = g.sh.RunOnUI(ctx, func() {
				hookErr = g.sh.VDPOpenPane(p.Kind, p.Params)
			})
		}
		if hookErr != nil {
			return errFromError(req.ID, hookErr)
		}
		return okResp(req.ID, struct {
			Opened bool   `json:"opened"`
			Kind   string `json:"kind,omitempty"`
			Route  string `json:"route"`
		}{Opened: true, Kind: p.Kind, Route: g.currentRoute()})

	case vdpproto.VdpCommandShellClosePane:
		var p vdpproto.VdpShellClosePaneParams
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &p)
		}
		var kind, titleContains string
		if p.Kind != nil {
			kind = *p.Kind
		}
		if p.TitleContains != nil {
			titleContains = *p.TitleContains
		}
		var hookErr error
		if g.sh != nil {
			_ = g.sh.RunOnUI(ctx, func() {
				hookErr = g.sh.VDPClosePane(kind, p.TabId, titleContains)
			})
		}
		if hookErr != nil {
			return errFromError(req.ID, hookErr)
		}
		return okResp(req.ID, struct {
			Closed bool `json:"closed"`
		}{Closed: true})

	case vdpproto.VdpCommandShellResize:
		return g.handleShellResize(ctx, req)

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

	case vdpproto.VdpCommandShellRunCommand:
		var p vdpproto.VdpShellRunCommandParams
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &p)
		}
		if p.Command != "" && g.sh != nil {
			handled, err := g.sh.RunVDPCommand(p.Command)
			if err != nil {
				return errFromError(req.ID, err)
			}
			return okResp(req.ID, struct {
				Handled bool `json:"handled"`
			}{Handled: handled})
		}
		return okResp(req.ID, nil)

	case vdpproto.VdpCommandShellDispatchAction:
		var p vdpproto.VdpShellDispatchActionParams
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &p)
		}
		if len(p.Action) > 0 && g.sh != nil {
			handled, err := g.sh.VDPDispatchAction(p.Action)
			if err != nil {
				return errFromError(req.ID, err)
			}
			if handled {
				return okResp(req.ID, struct {
					Handled bool `json:"handled"`
				}{Handled: true})
			}
		}
		return okResp(req.ID, nil)

	case vdpproto.VdpCommandShellSave:
		if g.sh != nil {
			handled, err := g.sh.TriggerVDPSave()
			if err != nil {
				return errFromError(req.ID, err)
			}
			return okResp(req.ID, struct {
				Saved bool `json:"saved"`
			}{Saved: handled})
		}
		return okResp(req.ID, nil)

	case vdpproto.VdpCommandShellQuit:
		if g.sh != nil {
			g.sh.VDPQuit()
		}
		return okResp(req.ID, nil)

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

	case vdpproto.VdpCommandPageCaptureScreenshot:
		pngBytes, imgW, imgH, err := g.capturePNG(ctx)
		if err != nil {
			return errFromError(req.ID, err)
		}
		b64 := base64.StdEncoding.EncodeToString(pngBytes)
		return okResp(req.ID, struct {
			Mime   string `json:"mime"`
			Data   string `json:"data"`
			Width  uint32 `json:"width"`
			Height uint32 `json:"height"`
			Bytes  int    `json:"bytes"`
			Format string `json:"format"`
			Base64 string `json:"base64"`
		}{
			Mime:   "image/png",
			Data:   b64,
			Width:  imgW,
			Height: imgH,
			Bytes:  len(pngBytes),
			Format: "png",
			Base64: b64,
		})

	case vdpproto.VdpCommandPageDraw:
		if g.sh != nil {
			_ = g.sh.RunOnUI(ctx, func() {
				g.sh.Bump()
			})
		}
		return okResp(req.ID, nil)

	case vdpproto.VdpCommandPageGetMetrics:
		w, h := g.viewportSize()
		if g.sh != nil {
			return okResp(req.ID, g.sh.VDPMetricsJSON(w, h))
		}
		return okResp(req.ID, struct {
			Width  float32 `json:"width"`
			Height float32 `json:"height"`
		}{Width: w, Height: h})

	case vdpproto.VdpCommandInputDispatchKey:
		return g.handleInputDispatchKey(ctx, req)

	case vdpproto.VdpCommandInputTypeText:
		return g.handleInputTypeText(ctx, req)

	case vdpproto.VdpCommandInputDispatchMouse:
		return g.handleInputDispatchMouse(ctx, req)

	case vdpproto.VdpCommandUiGetTree:
		return g.handleUIGetTree(ctx, req)

	case vdpproto.VdpCommandUiDumpLayout:
		return g.handleUIDumpLayout(ctx, req)

	case vdpproto.VdpCommandUiQuery:
		return g.handleUIQuery(ctx, req)

	case vdpproto.VdpCommandUiPress:
		return g.handleUIPress(ctx, req)

	case vdpproto.VdpCommandUiWaitFor:
		return g.handleUIWaitFor(ctx, req)

	case vdpproto.VdpCommandUiInspectAt:
		return g.handleUIInspectAt(ctx, req)

	case vdpproto.VdpCommandUiHighlight, vdpproto.VdpCommandUiSetInspectorMode:
		return errResp(req.ID, vdpproto.NewVdpError(
			vdpproto.VdpErrMethodNotFound,
			fmt.Sprintf("%s: not supported in headless/MyGo VDP", req.Method),
		))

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
		reply, err := g.sh.VDPBridge().Call(ctx, p.Method, body)
		if err != nil {
			return errFromError(req.ID, err)
		}
		return okResp(req.ID, reply)

	case vdpproto.VdpCommandLogEnable:
		g.mu.Lock()
		g.logEnabled = true
		g.mu.Unlock()
		return okResp(req.ID, nil)

	case vdpproto.VdpCommandLogDisable:
		g.mu.Lock()
		g.logEnabled = false
		g.mu.Unlock()
		return okResp(req.ID, nil)

	case vdpproto.VdpCommandLogGetEntries:
		g.mu.RLock()
		entries := make([]LogEntry, len(g.logEntries))
		copy(entries, g.logEntries)
		g.mu.RUnlock()
		return okResp(req.ID, entries)

	default:
		return errResp(req.ID, vdpproto.VdpMethodNotFound(req.Method))
	}
}

func (g *Gate) capturePNG(ctx context.Context) ([]byte, uint32, uint32, error) {
	var (
		img *image.RGBA
		err error
	)
	if g.capture != nil {
		img, err = g.capture()
	} else {
		err = g.withDriver(ctx, func(t *myui.Tester) error {
			img = t.Image()
			return nil
		})
	}
	if err != nil {
		return nil, 0, 0, err
	}
	if img == nil {
		return nil, 0, 0, errors.New("vdp: capture returned nil frame")
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, 0, 0, err
	}
	b := img.Bounds()
	return buf.Bytes(), uint32(max(0, b.Dx())), uint32(max(0, b.Dy())), nil
}
