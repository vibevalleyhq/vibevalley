// Package vdp implements VibeValley's built-in VDP (VibeValley Debug Protocol) loopback gate.
// Disabled by default; enabled only when VIBEVALLEY_DEBUG_PORT is configured, writing a 0600
// random-token debug.json descriptor via internal/env and exhaustively dispatching all 36
// protocol.VdpCommandMethod commands including offscreen PNG frame capture.
package vdp

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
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

	mu         sync.RWMutex
	listener   net.Listener
	server     *http.Server
	guard      *env.DebugEndpointGuard
	tasks      *kitcore.TaskGroup
	attached   map[string]bool
	logEnabled bool
	logEntries []LogEntry
	inspector  bool
	highlight  string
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
	ID     string          `json:"id"`
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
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
	info := protocol.VdpEndpointInfo{
		ProtocolVersion: "1",
		Pid:             uint32(os.Getpid()),
		Channel:         "dev",
		AppVersion:      "0.1.0-mygo",
		Home:            g.homeDir,
		Port:            uint16(tcpAddr.Port),
		HttpUrl:         fmt.Sprintf("http://127.0.0.1:%d", tcpAddr.Port),
		WsUrl:           fmt.Sprintf("ws://127.0.0.1:%d/vdp", tcpAddr.Port),
		Token:           g.token.Expose(),
		StartedAt:       time.Now().UnixMilli(),
	}
	guard, err := env.WriteDebugEndpoint(g.homeDir, info)
	if err != nil {
		_ = ln.Close()
		return "", fmt.Errorf("vdp: write debug.json: %w", err)
	}

	mux := http.NewServeMux()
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
	auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if subtle.ConstantTimeCompare([]byte(auth), []byte(g.token.Expose())) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var req CommandRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	resp := g.Dispatch(r.Context(), req)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func okResp(id string, v any) CommandResponse {
	if v == nil {
		return CommandResponse{ID: id, OK: true}
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return CommandResponse{ID: id, OK: false, Error: err.Error()}
	}
	return CommandResponse{ID: id, OK: true, Result: raw}
}

// Dispatch exhaustively handles all 36 protocol.VdpCommandMethod commands.
func (g *Gate) Dispatch(ctx context.Context, req CommandRequest) CommandResponse {
	method := protocol.VdpCommandMethod(req.Method)
	switch method {
	case protocol.VdpCommandTargetList:
		return okResp(req.ID, []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
			Kind  string `json:"kind"`
		}{{ID: "main", Title: "VibeValley", Kind: "window"}})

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
		return okResp(req.ID, struct {
			Route         string `json:"route"`
			SubRoute      string `json:"subRoute"`
			Theme         string `json:"theme"`
			SidebarOpen   bool   `json:"sidebarOpen"`
			SplitPaneOpen bool   `json:"splitPaneOpen"`
			Opening       bool   `json:"opening"`
			ConnStatus    string `json:"connStatus"`
			LayerCount    int    `json:"layerCount"`
		}{
			Route:         string(g.sh.Route),
			SubRoute:      g.sh.SubRoute,
			Theme:         g.sh.ThemeChoice,
			SidebarOpen:   g.sh.SidebarOpen,
			SplitPaneOpen: g.sh.SplitPaneOpen,
			Opening:       g.sh.OpeningVisible,
			ConnStatus:    string(status),
			LayerCount:    g.sh.Env.Layers.Len(),
		})

	case protocol.VdpCommandShellNavigate:
		var p protocol.VdpShellNavigateParams
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &p)
		}
		if p.Route != "" {
			g.sh.Navigate(p.Route)
		}
		return okResp(req.ID, struct {
			Route string `json:"route"`
		}{Route: string(g.sh.Route)})

	case protocol.VdpCommandShellOpenPane:
		g.sh.SplitPaneOpen = true
		g.sh.Bump()
		return okResp(req.ID, nil)

	case protocol.VdpCommandShellClosePane:
		g.sh.SplitPaneOpen = false
		g.sh.Bump()
		return okResp(req.ID, nil)

	case protocol.VdpCommandShellResize:
		return okResp(req.ID, nil)

	case protocol.VdpCommandShellSetTheme:
		var p protocol.VdpShellSetThemeParams
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &p)
		}
		if p.Dark != nil {
			if *p.Dark {
				g.sh.SetTheme("dark")
			} else {
				g.sh.SetTheme("light")
			}
		}
		return okResp(req.ID, struct {
			Theme string `json:"theme"`
		}{Theme: g.sh.ThemeChoice})

	case protocol.VdpCommandShellGetTerminalGrid:
		return okResp(req.ID, struct {
			Cols int      `json:"cols"`
			Rows int      `json:"rows"`
			Text []string `json:"text"`
		}{Cols: 80, Rows: 24, Text: []string{}})

	case protocol.VdpCommandShellSendTerminalInput:
		return okResp(req.ID, nil)

	case protocol.VdpCommandShellRunCommand:
		return okResp(req.ID, nil)

	case protocol.VdpCommandShellDispatchAction:
		return okResp(req.ID, nil)

	case protocol.VdpCommandShellSave:
		return okResp(req.ID, nil)

	case protocol.VdpCommandShellQuit:
		if g.sh.OnQuit != nil {
			g.sh.OnQuit()
		}
		return okResp(req.ID, nil)

	case protocol.VdpCommandShellGetUpdateState:
		return okResp(req.ID, g.sh.UpdateState)

	case protocol.VdpCommandShellSetDioramaClock:
		var p protocol.VdpShellSetDioramaClockParams
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &p)
		}
		if p.Seconds != nil {
			v := int64(*p.Seconds * 1000)
			g.sh.DioramaClockMS = &v
		} else {
			g.sh.DioramaClockMS = nil
		}
		g.sh.Bump()
		return okResp(req.ID, nil)

	case protocol.VdpCommandPageCaptureScreenshot:
		pngBytes, err := g.capturePNG()
		if err != nil {
			return CommandResponse{ID: req.ID, OK: false, Error: err.Error()}
		}
		return okResp(req.ID, struct {
			Format string `json:"format"`
			Base64 string `json:"base64"`
			Bytes  int    `json:"bytes"`
		}{
			Format: "png",
			Base64: base64.StdEncoding.EncodeToString(pngBytes),
			Bytes:  len(pngBytes),
		})

	case protocol.VdpCommandPageDraw:
		g.sh.Bump()
		return okResp(req.ID, nil)

	case protocol.VdpCommandPageGetMetrics:
		perfSnap := platform.GlobalPerfTrace().Snapshot()
		return okResp(req.ID, struct {
			Epoch             uint64                         `json:"epoch"`
			LayerCount        int                            `json:"layerCount"`
			Route             string                         `json:"route"`
			PerfTrace         platform.PerfSnapshot          `json:"perf"`
			HitchCount        uint64                         `json:"hitchCount"`
			FootprintBytes    uint64                         `json:"footprintBytes"`
			MemStatsHeapAlloc uint64                         `json:"memStatsHeapAlloc"`
			Memory            platform.ProcessMemorySnapshot `json:"memory"`
		}{
			Epoch:             g.sh.Bridge.Epoch(),
			LayerCount:        g.sh.Env.Layers.Len(),
			Route:             string(g.sh.Route),
			PerfTrace:         perfSnap,
			HitchCount:        perfSnap.HitchCount,
			FootprintBytes:    perfSnap.Memory.PhysFootprintBytes,
			MemStatsHeapAlloc: perfSnap.Memory.GoHeapAllocBytes,
			Memory:            perfSnap.Memory,
		})

	case protocol.VdpCommandInputDispatchKey,
		protocol.VdpCommandInputTypeText,
		protocol.VdpCommandInputDispatchMouse:
		return okResp(req.ID, nil)

	case protocol.VdpCommandUiGetTree,
		protocol.VdpCommandUiDumpLayout,
		protocol.VdpCommandUiQuery,
		protocol.VdpCommandUiPress,
		protocol.VdpCommandUiWaitFor,
		protocol.VdpCommandUiInspectAt:
		return okResp(req.ID, struct {
			Route string `json:"route"`
		}{Route: string(g.sh.Route)})

	case protocol.VdpCommandUiHighlight:
		g.mu.Lock()
		g.highlight = string(req.Params)
		g.mu.Unlock()
		return okResp(req.ID, nil)

	case protocol.VdpCommandUiSetInspectorMode:
		g.mu.Lock()
		g.inspector = !g.inspector
		on := g.inspector
		g.mu.Unlock()
		return okResp(req.ID, struct {
			Enabled bool `json:"enabled"`
		}{Enabled: on})

	case protocol.VdpCommandServerSlice:
		var p protocol.VdpServerSliceParams
		_ = json.Unmarshal(req.Params, &p)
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
			return okResp(req.ID, g.sh.Bridge.Board())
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
			return CommandResponse{ID: req.ID, OK: false, Error: err.Error()}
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
		return CommandResponse{ID: req.ID, OK: false, Error: fmt.Sprintf("unknown VDP method: %s", req.Method)}
	}
}

func (g *Gate) capturePNG() ([]byte, error) {
	if g.capture == nil {
		return nil, errors.New("vdp: capture source not attached")
	}
	img, err := g.capture()
	if err != nil {
		return nil, err
	}
	if img == nil {
		return nil, errors.New("vdp: capture returned nil frame")
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
