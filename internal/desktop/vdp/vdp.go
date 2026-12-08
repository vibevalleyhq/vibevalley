// Package vdp implements VibeValley's built-in VDP (VibeValley Debug Protocol) loopback gate.
// Disabled by default; enabled only when VIBEVALLEY_DEBUG_PORT is configured, writing a 0600
// random-token debug.json descriptor via internal/env and exhaustively dispatching all 36
// protocol.VdpCommandMethod commands including offscreen PNG frame capture.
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
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
)

// CaptureFunc returns an RGBA frame capture of the current desktop view (e.g. from ui.Tester or GPU readback).
type CaptureFunc func() (*image.RGBA, error)

// Gate hosts the loopback VDP HTTP/JSON-RPC server and debug.json discovery guard.
type Gate struct {
	sh      *shell.Shell
	homeDir string
	token   kitcore.Secret[string]
	capture CaptureFunc

	mu           sync.RWMutex
	listener     net.Listener
	server       *http.Server
	guard        *env.DebugEndpointGuard
	tasks        *kitcore.TaskGroup
	endpointInfo protocol.VdpEndpointInfo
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
	ErrObj    *protocol.VdpError `json:"vdpError,omitempty"`
}

// NewGate creates a VDP debug gate bound to sh and homeDir.
func NewGate(sh *shell.Shell, homeDir string, capture CaptureFunc) *Gate {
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
		if v := g.sh.UpdateSnapshot().CurrentVersion; v != "" {
			appVer = v
		}
	}
	info := protocol.VdpEndpointInfo{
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
		_ = json.NewEncoder(w).Encode(errResp("", protocol.VdpParseError("invalid VDP JSON request: "+err.Error())))
		return
	}
	resp := g.Dispatch(r.Context(), req)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func errResp(id string, vdpErr *protocol.VdpError) CommandResponse {
	if vdpErr == nil {
		vdpErr = protocol.VdpInternalError("unknown VDP error")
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
		return errResp(id, protocol.VdpInternalError("unknown VDP error"))
	}
	if vdpErr, ok := errors.AsType[*protocol.VdpError](err); ok {
		return errResp(id, vdpErr)
	}
	return errResp(id, protocol.NewVdpError(classifyVDPErrorCode(err.Error()), err.Error()))
}

func okResp(id string, v any) CommandResponse {
	if v == nil {
		return CommandResponse{ID: id, OK: true}
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return errResp(id, protocol.VdpInternalError(err.Error()))
	}
	return CommandResponse{ID: id, OK: true, Result: raw}
}

// Dispatch exhaustively handles all 36 protocol.VdpCommandMethod commands.
func (g *Gate) Dispatch(ctx context.Context, req CommandRequest) CommandResponse {
	method := protocol.VdpCommandMethod(req.Method)
	switch method {
	case protocol.VdpCommandTargetList:
		return okResp(req.ID, g.listTargets())

	case protocol.VdpCommandTargetAttach:
		var p protocol.VdpTargetAttachParams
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

	case protocol.VdpCommandTargetDetach:
		var p protocol.VdpTargetDetachParams
		_ = json.Unmarshal(req.Params, &p)
		g.mu.Lock()
		delete(g.attached, p.SessionId)
		g.mu.Unlock()
		return okResp(req.ID, nil)

	case protocol.VdpCommandShellGetState:
		status, _ := g.sh.Bridge.Status()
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
			Route:          string(g.sh.Route),
			ThemeDark:      g.sh.ThemeChoice == "dark",
			Workbench:      hostedViewState{Ready: true, Errors: []string{}},
			Sidebar:        hostedViewState{Ready: true, Errors: []string{}},
			Projects:       []projectState{},
			SubRoute:       g.sh.SubRoute,
			Theme:          g.sh.ThemeChoice,
			SidebarOpen:    g.sh.SidebarOpen,
			SplitPaneOpen:  g.sh.SplitPaneOpen,
			Opening:        g.sh.OpeningVisible,
			ConnStatus:     string(status),
			LayerCount:     g.sh.Env.Layers.Len(),
		})

	case protocol.VdpCommandShellNavigate:
		var p protocol.VdpShellNavigateParams
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &p)
		}
		if p.Route != "" {
			_ = g.sh.RunOnUI(ctx, func() {
				g.sh.Navigate(p.Route)
			})
		}
		return okResp(req.ID, struct {
			Route string `json:"route"`
		}{Route: string(g.sh.Route)})

	case protocol.VdpCommandShellOpenPane:
		var p struct {
			Kind   string          `json:"kind"`
			Params json.RawMessage `json:"params,omitempty"`
		}
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &p)
		}
		var hookErr error
		handled := false
		_ = g.sh.RunOnUI(ctx, func() {
			if p.Kind != "" {
				handled, hookErr = g.sh.OpenVDPPane(p.Kind, p.Params)
			}
			if !handled && hookErr == nil {
				switch strings.ToLower(strings.TrimSpace(p.Kind)) {
				case "terminal", "diff", "file", "files", "git", "trajectory", "chat", "changes", "branches", "commits":
					if g.sh.Route != shell.RouteProjects {
						g.sh.Navigate(string(shell.RouteProjects))
					}
					g.sh.SplitPaneOpen = true
					g.sh.Bump()
				default:
					g.sh.SplitPaneOpen = true
					g.sh.Bump()
				}
			}
		})
		if hookErr != nil {
			return errFromError(req.ID, hookErr)
		}
		return okResp(req.ID, struct {
			Opened bool   `json:"opened"`
			Kind   string `json:"kind,omitempty"`
			Route  string `json:"route"`
		}{Opened: true, Kind: p.Kind, Route: string(g.sh.Route)})

	case protocol.VdpCommandShellClosePane:
		var p protocol.VdpShellClosePaneParams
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
		handled := false
		_ = g.sh.RunOnUI(ctx, func() {
			handled, hookErr = g.sh.CloseVDPPane(kind, p.TabId, titleContains)
			if !handled && hookErr == nil {
				g.sh.SplitPaneOpen = false
				g.sh.Bump()
			}
		})
		if hookErr != nil {
			return errFromError(req.ID, hookErr)
		}
		return okResp(req.ID, struct {
			Closed bool `json:"closed"`
		}{Closed: true})

	case protocol.VdpCommandShellResize:
		return g.handleShellResize(ctx, req)

	case protocol.VdpCommandShellSetTheme:
		var p protocol.VdpShellSetThemeParams
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &p)
		}
		if p.Dark != nil {
			_ = g.sh.RunOnUI(ctx, func() {
				if *p.Dark {
					g.sh.SetTheme("dark")
				} else {
					g.sh.SetTheme("light")
				}
			})
		}
		return okResp(req.ID, struct {
			Theme string `json:"theme"`
		}{Theme: g.sh.ThemeChoice})

	case protocol.VdpCommandShellGetTerminalGrid:
		return g.handleShellGetTerminalGrid(req)

	case protocol.VdpCommandShellSendTerminalInput:
		return g.handleShellSendTerminalInput(req)

	case protocol.VdpCommandShellRunCommand:
		var p protocol.VdpShellRunCommandParams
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

	case protocol.VdpCommandShellDispatchAction:
		var p protocol.VdpShellDispatchActionParams
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &p)
		}
		if p.Action.Type != "" && g.sh != nil {
			handled, err := g.sh.DispatchVDPAction(p.Action)
			if err != nil {
				return errFromError(req.ID, err)
			}
			return okResp(req.ID, struct {
				Handled bool `json:"handled"`
			}{Handled: handled})
		}
		return okResp(req.ID, nil)

	case protocol.VdpCommandShellSave:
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

	case protocol.VdpCommandShellQuit:
		if g.sh.OnQuit != nil {
			g.sh.OnQuit()
		}
		return okResp(req.ID, nil)

	case protocol.VdpCommandShellGetUpdateState:
		return okResp(req.ID, g.sh.UpdateSnapshot().ToProtocol())

	case protocol.VdpCommandShellSetDioramaClock:
		var p protocol.VdpShellSetDioramaClockParams
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &p)
		}
		_ = g.sh.RunOnUI(ctx, func() {
			if p.Seconds != nil {
				v := int64(*p.Seconds * 1000)
				g.sh.DioramaClockMS = &v
			} else {
				g.sh.DioramaClockMS = nil
			}
			g.sh.Bump()
		})
		return okResp(req.ID, nil)

	case protocol.VdpCommandPageCaptureScreenshot:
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

	case protocol.VdpCommandPageDraw:
		_ = g.sh.RunOnUI(ctx, func() {
			g.sh.Bump()
		})
		return okResp(req.ID, nil)

	case protocol.VdpCommandPageGetMetrics:
		perfSnap := platform.GlobalPerfTrace().Snapshot()
		w, h := g.viewportSize()
		var lastFrame *float64
		if perfSnap.P50FrameMS > 0 {
			v := perfSnap.P50FrameMS
			lastFrame = &v
		}
		return okResp(req.ID, struct {
			Width             float32                        `json:"width"`
			Height            float32                        `json:"height"`
			ScaleFactor       float32                        `json:"scaleFactor"`
			ThemeDark         bool                           `json:"themeDark"`
			LastFrameMs       *float64                       `json:"lastFrameMs,omitempty"`
			Epoch             uint64                         `json:"epoch"`
			LayerCount        int                            `json:"layerCount"`
			Route             string                         `json:"route"`
			PerfTrace         platform.PerfSnapshot          `json:"perf"`
			HitchCount        uint64                         `json:"hitchCount"`
			FootprintBytes    uint64                         `json:"footprintBytes"`
			MemStatsHeapAlloc uint64                         `json:"memStatsHeapAlloc"`
			Memory            platform.ProcessMemorySnapshot `json:"memory"`
		}{
			Width:             w,
			Height:            h,
			ScaleFactor:       1.0,
			ThemeDark:         g.sh.ThemeChoice == "dark",
			LastFrameMs:       lastFrame,
			Epoch:             g.sh.Bridge.Epoch(),
			LayerCount:        g.sh.Env.Layers.Len(),
			Route:             string(g.sh.Route),
			PerfTrace:         perfSnap,
			HitchCount:        perfSnap.HitchCount,
			FootprintBytes:    perfSnap.Memory.PhysFootprintBytes,
			MemStatsHeapAlloc: perfSnap.Memory.GoHeapAllocBytes,
			Memory:            perfSnap.Memory,
		})

	case protocol.VdpCommandInputDispatchKey:
		return g.handleInputDispatchKey(ctx, req)

	case protocol.VdpCommandInputTypeText:
		return g.handleInputTypeText(ctx, req)

	case protocol.VdpCommandInputDispatchMouse:
		return g.handleInputDispatchMouse(ctx, req)

	case protocol.VdpCommandUiGetTree:
		return g.handleUIGetTree(ctx, req)

	case protocol.VdpCommandUiDumpLayout:
		return g.handleUIDumpLayout(ctx, req)

	case protocol.VdpCommandUiQuery:
		return g.handleUIQuery(ctx, req)

	case protocol.VdpCommandUiPress:
		return g.handleUIPress(ctx, req)

	case protocol.VdpCommandUiWaitFor:
		return g.handleUIWaitFor(ctx, req)

	case protocol.VdpCommandUiInspectAt:
		return g.handleUIInspectAt(ctx, req)

	case protocol.VdpCommandUiHighlight, protocol.VdpCommandUiSetInspectorMode:
		return errResp(req.ID, protocol.NewVdpError(
			protocol.VdpErrMethodNotFound,
			fmt.Sprintf("%s: not supported in headless/MyGo VDP", req.Method),
		))

	case protocol.VdpCommandServerSlice:
		var p protocol.VdpServerSliceParams
		if len(req.Params) > 0 {
			if err := json.Unmarshal(req.Params, &p); err != nil {
				return errResp(req.ID, protocol.VdpInvalidParams(fmt.Sprintf("invalid Server.slice params: %v", err)))
			}
		}
		switch protocol.SliceKind(p.Name) {
		case protocol.SliceKindBoard:
			return okResp(req.ID, g.sh.Bridge.Board())
		case protocol.SliceKindSessions:
			return okResp(req.ID, g.sh.Bridge.Sessions())
		case protocol.SliceKindCollab:
			return okResp(req.ID, g.sh.Bridge.Collab())
		case protocol.SliceKindInbox:
			return okResp(req.ID, g.sh.Bridge.Inbox())
		case protocol.SliceKindOps:
			return okResp(req.ID, g.sh.Bridge.Ops())
		case protocol.SliceKindFarm:
			return okResp(req.ID, g.sh.Bridge.Farm())
		default:
			return errResp(req.ID, protocol.VdpInvalidParams(
				fmt.Sprintf("unknown Server.slice name %q; valid slices: board, sessions, collab, inbox, ops, farm", p.Name),
			))
		}

	case protocol.VdpCommandServerInvoke:
		var p protocol.VdpServerInvokeParams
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
		reply, err := g.sh.Bridge.Call(ctx, p.Method, body)
		if err != nil {
			return errFromError(req.ID, err)
		}
		return okResp(req.ID, reply)

	case protocol.VdpCommandLogEnable:
		g.mu.Lock()
		g.logEnabled = true
		g.mu.Unlock()
		return okResp(req.ID, nil)

	case protocol.VdpCommandLogDisable:
		g.mu.Lock()
		g.logEnabled = false
		g.mu.Unlock()
		return okResp(req.ID, nil)

	case protocol.VdpCommandLogGetEntries:
		g.mu.RLock()
		entries := make([]LogEntry, len(g.logEntries))
		copy(entries, g.logEntries)
		g.mu.RUnlock()
		return okResp(req.ID, entries)

	default:
		return errResp(req.ID, protocol.VdpMethodNotFound(req.Method))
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
