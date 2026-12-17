// Package runtimebridge wires VibeValley's pure-Go agent runtime stack
// (`kit/oar`, `kit/agent`, and `internal/agent`) together with `internal/storesql`
// and `internal/server/gateway` for M3 server orchestration.
package runtimebridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/internal/agent/machine"
	"vibevalley.dev/vibevalley/internal/agent/machine/pool"
	agentmem "vibevalley.dev/vibevalley/internal/agent/memory"
	agentprofile "vibevalley.dev/vibevalley/internal/agent/profile"
	"vibevalley.dev/vibevalley/internal/protocol"
	machineproto "vibevalley.dev/vibevalley/internal/protocol/machine"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/internal/store"
	agentcore "vibevalley.dev/vibevalley/pkg/agent/core"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
	"vibevalley.dev/vibevalley/pkg/agent/extensions/vivianplugin"
	"vibevalley.dev/vibevalley/pkg/agent/harness"
	agentruntime "vibevalley.dev/vibevalley/pkg/agent/runtime"
	"vibevalley.dev/vibevalley/pkg/agent/tools"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	kitnet "vibevalley.dev/vibevalley/pkg/net"
	"vibevalley.dev/vibevalley/pkg/oar"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

const (
	defaultServerVersion = "0.1.0"
	wsMaxFrameBytes      = 16 << 20
	wsChannelBuffer      = 64
)

// Options configures OpenBridge.
type Options struct {
	// Home is the server home directory used when Store is nil.
	Home string
	// Store optionally supplies an already-open store.Service. When non-nil,
	// Bridge shares its SQL pool and does not close Store on Bridge.Close.
	Store *store.Service
	// Clock supplies wall timestamps (defaults to kitcore.SystemClock).
	Clock kitcore.Clock
	// Tasks optionally supplies a parent TaskGroup. When nil, Bridge creates
	// and shuts down its own TaskGroup.
	Tasks *kitcore.TaskGroup
	// ServerVersion is reported in MachineHelloAck frames.
	ServerVersion string
	// FakeMode registers deterministic ScriptedRuntime drivers ("scripted", "fake")
	// for offline/integration testing.
	FakeMode bool
	// ScriptedScript optionally overrides the default Script used by ScriptedRuntime
	// when FakeMode is true (defaults to oar.EchoScript()).
	ScriptedScript *oar.Script
	// KeySource supplies an API key for the built-in Vivian (kit/agent/runtime) runtime.
	KeySource agentruntime.KeySource
	// ChatRouting optionally supplies live multi-provider routing and model discovery for Vivian.
	ChatRouting *agentruntime.ChatRouting
	// SearchResolver optionally overrides Vivian's web search settings resolver (settings > env).
	SearchResolver tools.SearchResolver
	// Locale controls localized preset/support text in ProbeRuntimes (default "zh").
	Locale string
	// AttachmentReader optionally serves MachineAttachmentFetch requests over Machine WS.
	AttachmentReader func(ctx context.Context, id string) (mime string, data []byte, apiErr *protocol.ApiError)
	// OnMachineChange optionally receives live machine upserts/removals for StateFeed mirroring.
	OnMachineChange func(m protocol.Machine, removed bool)
	// Gateway optionally binds the 2-tool progressive Vivian plugin + native tool
	// GatewayExtension onto the in-process Vivian Harness.
	Gateway *vivianplugin.GatewayExtension
	// MCPServerProvider optionally returns the VibeValley Streamable HTTP MCP server
	// spec (with 2-tool gateway headers and session/caller identity) injected into
	// external OAR agent sessions (Claude Code, Codex, Pi, Antigravity, etc.).
	MCPServerProvider func(sessionID, runtimeID string) *oarcore.McpServer
}

type registryProvider struct {
	reg *oar.Registry
}

func (p registryProvider) Get(id string) oarcore.Runtime { return p.reg.Get(id) }
func (p registryProvider) List() []oarcore.Runtime       { return p.reg.List() }

type bridgeMachineHost struct {
	clock      kitcore.Clock
	tasks      *kitcore.TaskGroup
	attachRead func(ctx context.Context, id string) (string, []byte, *protocol.ApiError)
	onChange   func(m protocol.Machine, removed bool)

	mu   sync.Mutex
	live map[string]protocol.Machine
}

func (h *bridgeMachineHost) Now() int64                     { return h.clock.Now().UnixMilli() }
func (h *bridgeMachineHost) Tasks() *kitcore.TaskGroup      { return h.tasks }
func (h *bridgeMachineHost) MarkDirty(_ protocol.SliceMask) {}

func (h *bridgeMachineHost) UpsertLiveMachine(m protocol.Machine) bool {
	h.mu.Lock()
	h.live[m.Id] = m
	h.mu.Unlock()
	if h.onChange != nil {
		h.onChange(m, false)
	}
	return true
}

func (h *bridgeMachineHost) RemoveLiveMachine(id string) bool {
	h.mu.Lock()
	prev, ok := h.live[id]
	delete(h.live, id)
	h.mu.Unlock()
	if ok && h.onChange != nil {
		h.onChange(prev, true)
	}
	return ok
}

func (h *bridgeMachineHost) ReadAttachmentBytes(ctx context.Context, id string) (string, []byte, *protocol.ApiError) {
	if h.attachRead == nil {
		return "", nil, protocol.NewApiError(protocol.BizCodeNotFound, "attachment reader not configured")
	}
	return h.attachRead(ctx, id)
}

// Bridge integrates OAR runtimes, the built-in durable Vivian agent runtime,
// SQLite durable storage, remote MachineBus WebSockets, and Chinese GSE
// memory recall for M3 Server.
type Bridge struct {
	Registry        *oar.Registry
	Store           *store.Service
	DurableStore    *durable.Store
	Execution       *harness.SharedExecution
	Machines        *machine.Service
	MachineRegistry *pool.MachineRegistry

	vivian    *agentruntime.VibeValleyRuntime
	keySource agentruntime.KeySource
	gateway   *vivianplugin.GatewayExtension
	clock     kitcore.Clock
	tasks     *kitcore.TaskGroup
	ownsTasks bool
	ownsStore bool
	fakeMode  bool
	locale    string
	closeOnce sync.Once

	mcpProvMu         sync.RWMutex
	mcpServerProvider func(sessionID, runtimeID string) *oarcore.McpServer

	liveMu         sync.Mutex
	liveSessions   map[string]*managedLiveSession
	crewMu         sync.Mutex
	sessionCrews   map[string]*oar.OarMcpHandler
	onCrewChange     func(sessionID string)
	onIdleCrewReport func(sessionID string, reports []sessionmodel.SubagentReport)
	homeDir          string
	loginMu        sync.Mutex
	loginFlows     map[string]*runtimeLoginFlow
	registryMu     sync.RWMutex
	probeMu        sync.RWMutex
	modelsCache    map[string][]protocol.ModelEntry
	diskProbeCache map[string]persistedRuntimeProbe
	credentialGen  atomic.Uint64

	egressMu            sync.Mutex
	egressCheckedAt     time.Time
	egressCountry       string
	egressWait          chan struct{}
	DetectEgressCountry func(ctx context.Context) string
}

// OpenBridge constructs and wires a live runtime Bridge backed by store.Service.
func OpenBridge(ctx context.Context, opts Options) (*Bridge, error) {
	clock := opts.Clock
	if clock == nil {
		clock = kitcore.SystemClock{}
	}
	tasks := opts.Tasks
	ownsTasks := false
	if tasks == nil {
		tasks = kitcore.NewTaskGroup(context.Background())
		ownsTasks = true
	}
	serverVersion := strings.TrimSpace(opts.ServerVersion)
	if serverVersion == "" {
		serverVersion = defaultServerVersion
	}
	locale := strings.TrimSpace(opts.Locale)
	if locale == "" {
		locale = "zh"
	}

	storeSvc := opts.Store
	ownsStore := false
	if storeSvc == nil {
		if strings.TrimSpace(opts.Home) == "" {
			if ownsTasks {
				_ = tasks.Shutdown(time.Second)
			}
			return nil, errors.New("runtimebridge: either Options.Store or Options.Home is required")
		}
		opened, err := store.OpenService(ctx, opts.Home)
		if err != nil {
			if ownsTasks {
				_ = tasks.Shutdown(time.Second)
			}
			return nil, fmt.Errorf("runtimebridge: open storesql: %w", err)
		}
		storeSvc = opened
		ownsStore = true
	}

	cleanupOnErr := func() {
		if ownsStore && storeSvc != nil {
			_ = storeSvc.Close()
		}
		if ownsTasks {
			_ = tasks.Shutdown(time.Second)
		}
	}

	// Share the real 6 durable_* tables in server.db via store.Service.Pool().
	durStore, err := durable.OpenPoolStoreWithClock(ctx, storeSvc.Pool(), func() int64 {
		return clock.Now().UnixMilli()
	})
	if err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("runtimebridge: init durable store: %w", err)
	}
	var extraExts []agentcore.Extension
	if opts.Gateway != nil {
		extraExts = append(extraExts, opts.Gateway)
	}
	exec, err := agentruntime.NewSharedExecution(ctx, durStore, extraExts...)
	if err != nil {
		_ = durStore.Close(ctx)
		cleanupOnErr()
		return nil, fmt.Errorf("runtimebridge: init vivian harness: %w", err)
	}

	// Ensure standard user tool directories (~/.local/bin, /opt/homebrew/bin, etc.) are on PATH.
	EnsureUserToolPath()

	// Build OAR Registry: external runtimes + built-in Vivian + optional scripted fake runtimes.
	reg := oar.DefaultRuntimes()
	keySrc := opts.KeySource
	if keySrc == nil {
		keySrc = func() string { return "" }
	}
	vivian := agentruntime.NewVibeValleyRuntime(keySrc, opts.Home).WithExecution(exec)
	if opts.ChatRouting != nil {
		vivian.WithChatRouting(opts.ChatRouting)
	}
	if opts.SearchResolver != nil {
		vivian.WithSearch(opts.SearchResolver)
	}
	if opts.Gateway != nil {
		vivian.WithGateway(opts.Gateway)
	}
	reg.Register(vivian)

	if opts.FakeMode {
		script := oar.EchoScript()
		if opts.ScriptedScript != nil {
			script = *opts.ScriptedScript
		}
		reg.Register(oar.NewScriptedRuntime("scripted", script))
		reg.Register(oar.NewScriptedRuntime("fake", script))
	}

	host := &bridgeMachineHost{
		clock:      clock,
		tasks:      tasks,
		attachRead: opts.AttachmentReader,
		onChange:   opts.OnMachineChange,
		live:       make(map[string]protocol.Machine),
	}
	machines := machine.Open(host, registryProvider{reg: reg}, serverVersion)

	bridge := &Bridge{
		Registry:          reg,
		Store:             storeSvc,
		DurableStore:      durStore,
		Execution:         exec,
		Machines:          machines,
		MachineRegistry:   machines.Registry(),
		vivian:            vivian,
		keySource:         keySrc,
		gateway:           opts.Gateway,
		mcpServerProvider: opts.MCPServerProvider,
		clock:             clock,
		tasks:             tasks,
		ownsTasks:         ownsTasks,
		ownsStore:         ownsStore,
		fakeMode:          opts.FakeMode,
		locale:            locale,
		homeDir:           strings.TrimSpace(opts.Home),
		liveSessions:      make(map[string]*managedLiveSession),
		sessionCrews:      make(map[string]*oar.OarMcpHandler),
		modelsCache:       make(map[string][]protocol.ModelEntry),
		diskProbeCache:    make(map[string]persistedRuntimeProbe),
	}
	bridge.loadPersistedProbeCache(ctx)
	return bridge, nil
}

// MachineList returns local + connected remote machines sorted with "local" first.
func (b *Bridge) MachineList() []protocol.MachineInfo {
	if b.Machines == nil {
		return nil
	}
	return b.Machines.List()
}

// ExecMachine runs a timeout-bounded bash command on the local host or a connected remote machine.
func (b *Bridge) ExecMachine(ctx context.Context, machineID string, req protocol.MachineExecInput) (protocol.MachineExecResult, *protocol.ApiError) {
	if b.Machines == nil {
		return protocol.MachineExecResult{}, protocol.NewApiError(protocol.BizCodeInternalError, "machine service is not initialized")
	}
	id := strings.TrimSpace(machineID)
	if id == "" {
		id = protocol.LocalMachineId
	}
	var cwd string
	if req.Cwd != nil {
		cwd = strings.TrimSpace(*req.Cwd)
	}
	var timeout time.Duration
	if req.TimeoutMs != nil && *req.TimeoutMs > 0 {
		timeout = time.Duration(*req.TimeoutMs) * time.Millisecond
	}
	res, err := b.Machines.Exec(ctx, id, pool.ExecRequest{
		Command: req.Command,
		Cwd:     cwd,
		Timeout: timeout,
	})
	if err != nil {
		return protocol.MachineExecResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return protocol.MachineExecResult{
		MachineId:  id,
		Command:    strings.TrimSpace(req.Command),
		Cwd:        res.Cwd,
		Stdout:     res.Stdout,
		Stderr:     res.Stderr,
		ExitCode:   res.ExitCode,
		DurationMs: res.DurationMs,
		TimedOut:   res.TimedOut,
		Truncated:  res.Truncated,
	}, nil
}

// Gateway returns the in-process 2-tool progressive GatewayExtension attached to Vivian, if any.
func (b *Bridge) Gateway() *vivianplugin.GatewayExtension { return b.gateway }

// Vivian returns the built-in in-process Vivian OAR runtime.
func (b *Bridge) Vivian() *agentruntime.VibeValleyRuntime { return b.vivian }

// SetMCPServerProvider replaces the dynamic VibeValley MCP server factory used when
// opening external OAR agent sessions (Claude Code, Codex, Pi, Antigravity, etc.).
func (b *Bridge) SetMCPServerProvider(fn func(sessionID, runtimeID string) *oarcore.McpServer) {
	b.mcpProvMu.Lock()
	b.mcpServerProvider = fn
	b.mcpProvMu.Unlock()
}

func (b *Bridge) mcpServerForSession(sessionID, runtimeID string) *oarcore.McpServer {
	b.mcpProvMu.RLock()
	fn := b.mcpServerProvider
	b.mcpProvMu.RUnlock()
	if fn == nil {
		return nil
	}
	return fn(sessionID, runtimeID)
}

// ProbeRuntimes performs real binary/installation checks across every runtime
// registered in Bridge.Registry and returns wire RuntimeInfo entries.
func (b *Bridge) ProbeRuntimes(ctx context.Context) []protocol.RuntimeInfo {
	rts := b.Registry.List()
	now := b.clock.Now().UnixMilli()
	out := make([]protocol.RuntimeInfo, 0, len(rts))
	for _, rt := range rts {
		wireID := strings.TrimPrefix(rt.ID(), "acp:")
		inst := convertRuntimeInstallation(rt.Installation(ctx), wireID)
		info := protocol.RuntimeInfo{
			Id:           wireID,
			Preset:       agentprofile.PresetOf(wireID, b.locale),
			Support:      agentprofile.SupportOf(wireID, b.locale),
			Installation: inst,
			CheckedAt:    now,
		}
		out = append(out, info)
	}
	return out
}

func convertRuntimeInstallation(inst oarcore.Installation, runtimeID string) protocol.Installation {
	switch inst.Kind {
	case oarcore.InstallAvailable:
		via := protocol.ViaExecutable
		if spec, ok := oarcore.LookupRuntimeSpec(runtimeID); ok && spec.InProcess {
			via = protocol.ViaBundled
		}
		return protocol.NewInstallationAvailable(protocol.InstallationAvailable{
			Via:     via,
			Command: inst.Path,
			Version: inst.Version,
		})
	case oarcore.InstallNotInstalled:
		return protocol.NewInstallationNotFound()
	case oarcore.InstallMissingApiKey:
		fix := protocol.MissingDeepseekKey
		return protocol.NewInstallationUnsupported(protocol.InstallationUnsupported{
			Reason: "API key not configured",
			Fix:    &fix,
		})
	case oarcore.InstallLoginRequired:
		return protocol.NewInstallationUnsupported(protocol.InstallationUnsupported{
			Reason: "local sign-in required",
		})
	default:
		reason := inst.Reason
		if reason == "" {
			reason = "runtime unusable"
		}
		return protocol.NewInstallationUnsupported(protocol.InstallationUnsupported{
			Reason: reason,
		})
	}
}

type durableTurnAuditPayload struct {
	SessionID string `json:"sessionId"`
	RuntimeID string `json:"runtimeId"`
	Prompt    string `json:"prompt"`
	Reply     string `json:"reply"`
	Stop      string `json:"stop"`
}

// RunDurableSessionTurn executes a single session turn via Bridge.Registry
// (using OAR Session streaming) and records the turn in the shared durable tables.
func (b *Bridge) RunDurableSessionTurn(ctx context.Context, sessionID, runtimeID, cwd, prompt string) (string, error) {
	rtID := strings.TrimSpace(runtimeID)
	if rtID == "" && b.fakeMode {
		rtID = "scripted"
	}
	rt, err := b.Registry.Require(rtID)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(sessionID) == "" {
		sessionID = durable.NewPrefixedID("sess")
	}

	opts := oarcore.SessionOptions{
		Cwd:            cwd,
		PermissionMode: oarcore.PermissionBypass,
	}
	sess, err := rt.Open(ctx, opts)
	if err != nil {
		return "", fmt.Errorf("runtimebridge: open session (%s): %w", rtID, err)
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		sess.Dispose(closeCtx)
	}()

	rx := sess.Events()
	if err := sess.Prompt(ctx, []oarcore.ContentBlock{oarcore.TextBlock(prompt)}); err != nil {
		return "", fmt.Errorf("runtimebridge: start turn (%s): %w", rtID, err)
	}

	var buf strings.Builder
	var stopReason oarcore.StopReason
	var turnErr error

	for {
		select {
		case <-ctx.Done():
			_ = sess.Abort(context.Background())
			return "", ctx.Err()
		case ev, ok := <-rx:
			if !ok {
				goto done
			}
			switch ev.Kind.Type {
			case oarcore.EventTextDelta:
				buf.WriteString(ev.Kind.Text)
			case oarcore.EventError:
				if turnErr == nil {
					turnErr = errors.New(ev.Kind.Message)
				}
			case oarcore.EventTurnFinished:
				stopReason = ev.Kind.Reason
				if stopReason == oarcore.StopError && turnErr == nil {
					turnErr = errors.New("runtime turn finished with error")
				}
				goto done
			case oarcore.EventSessionEnded:
				goto done
			}
		}
	}

done:
	reply := buf.String()
	if b.DurableStore != nil {
		convID := "bridge:" + sessionID
		rawPayload, mErr := json.Marshal(durableTurnAuditPayload{
			SessionID: sessionID,
			RuntimeID: rtID,
			Prompt:    prompt,
			Reply:     reply,
			Stop:      string(stopReason),
		})
		if mErr == nil {
			if wErr := b.DurableStore.Write(ctx, func(tx *durable.Tx) error {
				if _, cErr := tx.CreateConversation(convID, rtID); cErr != nil {
					// Conversation may already exist from a prior turn.
					if !durable.IsKind(cErr, durable.ErrInvalid) && !durable.IsKind(cErr, durable.ErrCommit) && !durable.IsKind(cErr, durable.ErrSQL) {
						return cErr
					}
				}
				_, aErr := tx.AppendEntry(convID, "session_turn", rawPayload)
				return aErr
			}); wErr != nil {
				slog.Warn("runtimebridge: failed to persist durable turn audit",
					slog.String("session_id", sessionID),
					slog.String("error", wErr.Error()),
				)
			}
		}
	}

	if turnErr != nil {
		return reply, turnErr
	}
	return reply, nil
}

// RecallMemories ranks memories against query using internal/agent/memory's
// Chinese GSE tokenizer and Jaccard likeness scoring rules.
func (b *Bridge) RecallMemories(memories []protocol.Memory, query string, limit int) []protocol.Memory {
	if len(memories) == 0 {
		return []protocol.Memory{}
	}
	if limit <= 0 {
		limit = agentmem.SearchLimit
	}
	byID := make(map[string]protocol.Memory, len(memories))
	rows := make([]agentmem.MemoryRow, 0, len(memories))
	for _, m := range memories {
		byID[m.Id] = m
		rows = append(rows, protocolMemoryToRow(m))
	}

	scored := agentmem.Search(rows, "", query, nil, limit, nil)
	out := make([]protocol.Memory, 0, len(scored))
	for _, hit := range scored {
		if orig, ok := byID[hit.Memory.ID]; ok {
			out = append(out, orig)
		}
	}
	return out
}

func protocolMemoryToRow(m protocol.Memory) agentmem.MemoryRow {
	var imp *int64
	if m.Importance != nil {
		v := int64(*m.Importance)
		imp = &v
	}
	return agentmem.MemoryRow{
		ID:         m.Id,
		Agent:      m.Agent,
		Kind:       agentmem.MemoryKind(m.Kind),
		Text:       m.Text,
		Author:     agentmem.ActorKind(m.Author),
		Repo:       m.Repo,
		Session:    m.Session,
		At:         m.At,
		Recalled:   m.Recalled,
		RecalledAt: m.RecalledAt,
		Fading:     m.Fading,
		Source:     m.Source,
		Scope:      m.Scope,
		Title:      m.Title,
		Importance: imp,
		ReplacedBy: m.ReplacedBy,
	}
}

func extractBearerToken(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	return ""
}

// MachineWSHandler returns an http.Handler for `/api/v1/machine/ws` that
// authenticates paired remote device tokens, strictly enforces
// gateway.RemoteScopeMachine, upgrades to WebSocket via kit/net.AcceptWS, and
// bridges bidirectional MachineWireFrame messages into Bridge.Machines.
func (b *Bridge) MachineWSHandler(auth gateway.RemoteAuth) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth == nil {
			http.Error(w, "remote machine authentication unavailable", http.StatusServiceUnavailable)
			return
		}
		if strings.TrimSpace(r.URL.Query().Get("token")) != "" {
			http.Error(w, "query string tokens are not permitted; use Authorization: Bearer", http.StatusUnauthorized)
			return
		}
		token := extractBearerToken(r)
		if token == "" {
			http.Error(w, "missing bearer token", http.StatusUnauthorized)
			return
		}
		ident, ok := auth.AuthenticateDevice(r.Context(), token)
		if !ok {
			http.Error(w, "invalid device token", http.StatusUnauthorized)
			return
		}
		scope, valid := gateway.ParseRemoteScope(ident.Scope)
		if !valid || scope != gateway.RemoteScopeMachine {
			http.Error(w, "machine scope required", http.StatusForbidden)
			return
		}

		ws, err := kitnet.AcceptWS(w, r, &kitnet.WSAcceptOptions{
			ReadLimit: wsMaxFrameBytes,
		})
		if err != nil {
			return
		}
		defer func() {
			_ = ws.CloseNormal("machine link closed")
		}()

		connCtx, cancel := context.WithCancel(r.Context())
		defer cancel()

		incoming := make(chan machineproto.MachineWireFrame, wsChannelBuffer)
		outgoing := make(chan machineproto.MachineWireFrame, wsChannelBuffer)
		b.Machines.AcceptConnection(incoming, outgoing)

		writeDone := make(chan struct{})
		b.tasks.Go("runtimebridge.machine_ws.writer", func(taskCtx context.Context) {
			defer close(writeDone)
			for {
				select {
				case <-connCtx.Done():
					return
				case <-taskCtx.Done():
					cancel()
					return
				case frame, ok := <-outgoing:
					if !ok {
						return
					}
					if err := ws.WriteJSON(connCtx, frame); err != nil {
						cancel()
						return
					}
				}
			}
		})

		for {
			var frame machineproto.MachineWireFrame
			if err := ws.ReadJSON(connCtx, &frame); err != nil {
				break
			}
			select {
			case incoming <- frame:
			case <-connCtx.Done():
				break
			}
		}

		close(incoming)
		cancel()
		<-writeDone
	})
}

// Close shuts down the machine service, execution harness, built-in runtime,
// durable storage, and any owned TaskGroup or store.Service.
func (b *Bridge) Close(ctx context.Context) error {
	var firstErr error
	b.closeOnce.Do(func() {
		b.closeAllLiveSessions(ctx)
		if b.Machines != nil {
			b.Machines.Close()
		}
		if b.vivian != nil {
			b.vivian.Close(ctx)
		}
		if b.Execution != nil && b.Execution.Harness != nil {
			b.Execution.Harness.Close(ctx)
		}
		if b.DurableStore != nil {
			if err := b.DurableStore.Close(ctx); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		if b.ownsTasks && b.tasks != nil {
			b.tasks.Shutdown(3 * time.Second)
		}
		if b.ownsStore && b.Store != nil {
			if err := b.Store.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	})
	return firstErr
}
