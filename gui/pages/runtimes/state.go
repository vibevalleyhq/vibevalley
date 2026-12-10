// Package runtimes implements the desktop AI Runtimes management page
// (discovery, default models, masked env vars with undo, and host MCP servers).
package runtimes

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/locales"
)

// Page owns UI state, async RPC tasks, and env/MCP editors for the `/runtimes` route.
type Page struct {
	mu                 sync.Mutex
	OnOpenDashboardTab func(tab string)
	loaded             bool
	loading            bool
	hasProbedModels    bool
	lastSessionsSeq    int64
	tasks              *kitcore.TaskGroup
	runtimes           []protocol.RuntimeInfo
	selectedID         string
	sidebarOpen        bool
	inspectorOpen      bool
	modelPickerOpen    bool
	modelPickerSig     *myui.Signal[bool]
	syncedSelectedID   string
	binPathInput       *myui.Signal[string]
	maxWorkingInput    *myui.Signal[string]
	EnvKeyInput        *myui.Signal[string]
	EnvValInput        *myui.Signal[string]
	MCPNameInput       *myui.Signal[string]
	MCPCmdInput        *myui.Signal[string]
	refreshCount       int
	envExpanded        map[string]bool
	envReveal          map[string]bool
}

// New constructs a Runtimes page with initialized editor signals.
func New() *Page {
	return &Page{
		sidebarOpen:     true,
		modelPickerSig:  myui.NewSignal(false),
		binPathInput:    myui.NewSignal(""),
		maxWorkingInput: myui.NewSignal(""),
		EnvKeyInput:     myui.NewSignal(""),
		EnvValInput:     myui.NewSignal(""),
		MCPNameInput:    myui.NewSignal(""),
		MCPCmdInput:     myui.NewSignal(""),
		envExpanded:     make(map[string]bool),
		envReveal:       make(map[string]bool),
	}
}

// Close shuts down background RPC tasks owned by the Runtimes page.
func (st *Page) Close() {
	if st == nil {
		return
	}
	st.mu.Lock()
	tg := st.tasks
	st.tasks = nil
	st.mu.Unlock()
	if tg != nil {
		_ = tg.Shutdown(time.Second)
	}
}

func (st *Page) SelectedID() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.selectedID
}

func (st *Page) InspectorOpen() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.inspectorOpen
}

func (st *Page) ModelPickerOpen() bool {
	if st.modelPickerSig == nil {
		return false
	}
	return st.modelPickerSig.Get()
}

func (st *Page) Runtimes() []protocol.RuntimeInfo {
	st.mu.Lock()
	defer st.mu.Unlock()
	return slices.Clone(st.runtimes)
}

func (st *Page) SeedRuntimes(list []protocol.RuntimeInfo, selectedID string) {
	st.mu.Lock()
	st.loaded = true
	st.runtimes = slices.Clone(list)
	st.selectedID = selectedID
	st.mu.Unlock()
}

func trackSignals(s *shell.Shell) {
	s.TrackRev()
	if s != nil {
		shell.TrackSeqSig(s.SessionsSeq)
		shell.TrackSeqSig(s.OpsSeq)
	}
}

func zhOr(zh bool, zhVal, enVal string) string {
	if zh {
		return zhVal
	}
	return enVal
}

func mcpHostForRuntime(id string) (protocol.McpHostId, bool) {
	switch id {
	case "claude":
		return protocol.McpHostIdClaude, true
	case "codex":
		return protocol.McpHostIdCodex, true
	case "antigravity":
		return protocol.McpHostIdAntigravity, true
	case "cursor":
		return protocol.McpHostIdCursor, true
	case "pi":
		return protocol.McpHostIdPi, true
	default:
		return "", false
	}
}

func saveRuntimeMcpServer(s *shell.Shell, st *Page, runtimeID string, host protocol.McpHostId, name, cmdOrURL string) {
	req := protocol.McpServerSaveInput{
		Host:      host,
		Name:      name,
		Transport: protocol.McpServerTransportKindStdio,
		Args:      []string{},
		Env:       map[string]string{},
		Headers:   map[string]string{},
		Enabled:   true,
	}
	if strings.HasPrefix(cmdOrURL, "http://") || strings.HasPrefix(cmdOrURL, "https://") {
		req.Transport = protocol.McpServerTransportKindStreamableHttp
		req.Url = &cmdOrURL
	} else {
		fields := strings.Fields(cmdOrURL)
		if len(fields) > 0 {
			cmd := fields[0]
			req.Command = &cmd
			if len(fields) > 1 {
				req.Args = fields[1:]
			}
		}
	}
	if s.Bridge != nil {
		_, _ = s.Bridge.Call(context.Background(), protocol.EndpointRuntimeMcpServerSave.Op(), req)
	}
	st.mu.Lock()
	for i := range st.runtimes {
		if st.runtimes[i].Id == runtimeID {
			var list []protocol.InventoryEntry
			if st.runtimes[i].McpServers != nil {
				list = slices.Clone(*st.runtimes[i].McpServers)
			}
			replaced := false
			for j := range list {
				if list[j].Name == name {
					list[j].Description = cmdOrURL
					list[j].Enabled = true
					replaced = true
					break
				}
			}
			if !replaced {
				list = append(list, protocol.InventoryEntry{Name: name, Description: cmdOrURL, Enabled: true})
			}
			st.runtimes[i].McpServers = &list
			break
		}
	}
	st.mu.Unlock()
}

func toggleRuntimeMcpServer(s *shell.Shell, st *Page, runtimeID string, host protocol.McpHostId, name string, enabled bool) {
	if s.Bridge != nil {
		_, _ = s.Bridge.Call(context.Background(), protocol.EndpointRuntimeMcpServerToggle.Op(), protocol.McpServerToggleInput{
			Host:    host,
			Name:    name,
			Enabled: enabled,
		})
	}
	st.mu.Lock()
	for i := range st.runtimes {
		if st.runtimes[i].Id == runtimeID && st.runtimes[i].McpServers != nil {
			list := slices.Clone(*st.runtimes[i].McpServers)
			for j := range list {
				if list[j].Name == name {
					list[j].Enabled = enabled
				}
			}
			st.runtimes[i].McpServers = &list
			break
		}
	}
	st.mu.Unlock()
}

func removeRuntimeMcpServer(s *shell.Shell, st *Page, runtimeID string, host protocol.McpHostId, name string) {
	if s.Bridge != nil {
		_, _ = s.Bridge.Call(context.Background(), protocol.EndpointRuntimeMcpServerRemove.Op(), protocol.McpServerRemoveInput{
			Host: host,
			Name: name,
		})
	}
	st.mu.Lock()
	for i := range st.runtimes {
		if st.runtimes[i].Id == runtimeID && st.runtimes[i].McpServers != nil {
			src := *st.runtimes[i].McpServers
			out := make([]protocol.InventoryEntry, 0, len(src))
			for _, item := range src {
				if item.Name != name {
					out = append(out, item)
				}
			}
			st.runtimes[i].McpServers = &out
			break
		}
	}
	st.mu.Unlock()
}

func syncRuntimeEditorSignalsLocked(st *Page, rt protocol.RuntimeInfo) {
	st.syncedSelectedID = rt.Id
	st.binPathInput.Set(rt.Settings.BinPath)
	if rt.Settings.MaxWorking != nil && *rt.Settings.MaxWorking > 0 {
		st.maxWorkingInput.Set(strconv.FormatInt(*rt.Settings.MaxWorking, 10))
	} else {
		st.maxWorkingInput.Set("")
	}
	st.modelPickerOpen = false
	if st.modelPickerSig != nil {
		st.modelPickerSig.Set(false)
	}
}

func selectRuntimeItem(st *Page, rt protocol.RuntimeInfo) {
	st.mu.Lock()
	st.selectedID = rt.Id
	syncRuntimeEditorSignalsLocked(st, rt)
	st.mu.Unlock()
}

func ensureRuntimesLoaded(s *shell.Shell, st *Page, force bool) {
	var sessSeq int64
	if s != nil && s.Bridge != nil {
		sessSeq = s.Bridge.Sessions().Seq
	}
	st.mu.Lock()
	shouldRefreshForProbe := platform.IsAppRunning() && st.loaded && !st.hasProbedModels && sessSeq != st.lastSessionsSeq
	if (st.loaded && !force && !shouldRefreshForProbe) || st.loading {
		st.mu.Unlock()
		return
	}
	st.lastSessionsSeq = sessSeq
	if !platform.IsAppRunning() {
		st.mu.Unlock()
		fetchRuntimesSync(s, st, force)
		return
	}
	if len(st.runtimes) == 0 {
		st.runtimes = state.DefaultLocalRuntimes()
		if st.selectedID == "" && len(st.runtimes) > 0 {
			st.selectedID = st.runtimes[0].Id
		}
	}
	st.loading = true
	if st.tasks == nil {
		st.tasks = kitcore.NewTaskGroup(context.Background())
	}
	tg := st.tasks
	st.mu.Unlock()

	tg.Go("runtimes-load", func(_ context.Context) {
		defer func() {
			st.mu.Lock()
			st.loading = false
			st.mu.Unlock()
		}()
		fetchRuntimesSync(s, st, force)
		if s != nil {
			s.WakeFromBackground()
		}
	})
}

func fetchRuntimesSync(s *shell.Shell, st *Page, force bool) {
	var loaded []protocol.RuntimeInfo
	if s != nil && s.Bridge != nil {
		if reply, err := s.Bridge.Call(context.Background(), protocol.EndpointRuntimeList.Op(), nil); err == nil && len(reply.Payload) > 0 {
			_ = json.Unmarshal(reply.Payload, &loaded)
		}
	}
	if len(loaded) == 0 {
		loaded = state.DefaultLocalRuntimes()
	}

	st.mu.Lock()
	st.runtimes = loaded
	st.loaded = true
	st.hasProbedModels = state.RuntimesHaveLiveModels(loaded)
	if force {
		st.refreshCount++
	}
	var toSync *protocol.RuntimeInfo
	if len(loaded) > 0 {
		selID := st.selectedID
		if selID == "" {
			selID = loaded[0].Id
			st.selectedID = selID
		}
		for i := range loaded {
			if loaded[i].Id == selID {
				cp := loaded[i]
				toSync = &cp
				break
			}
		}
		if toSync == nil {
			cp := loaded[0]
			toSync = &cp
			st.selectedID = cp.Id
		}
	}
	st.mu.Unlock()

	if toSync != nil {
		rt := *toSync
		if platform.IsAppRunning() {
			if s != nil && s.Host != nil && s.Host.MainWindow() != nil {
				s.Host.Update(func() {
					st.mu.Lock()
					if st.syncedSelectedID != rt.Id {
						syncRuntimeEditorSignalsLocked(st, rt)
					}
					st.mu.Unlock()
				})
			}
		} else {
			st.mu.Lock()
			if st.syncedSelectedID != rt.Id {
				syncRuntimeEditorSignalsLocked(st, rt)
			}
			st.mu.Unlock()
		}
	}
}

func refreshSingleRuntime(s *shell.Shell, st *Page, id string) {
	if s.Bridge != nil {
		if reply, err := s.Bridge.Call(context.Background(), protocol.EndpointRuntimeRefresh.Op(), protocol.RuntimeRefreshInput{Id: id}); err == nil && len(reply.Payload) > 0 {
			var updated protocol.RuntimeInfo
			if json.Unmarshal(reply.Payload, &updated) == nil && updated.Id != "" {
				st.mu.Lock()
				for i := range st.runtimes {
					if st.runtimes[i].Id == updated.Id {
						st.runtimes[i] = updated
						break
					}
				}
				st.refreshCount++
				st.mu.Unlock()
				return
			}
		}
	}
	ensureRuntimesLoaded(s, st, true)
}

func saveRuntimeSettings(s *shell.Shell, st *Page, id string, next protocol.RuntimeSettings) {
	if next.Env == nil {
		next.Env = map[string]string{}
	}
	var updated *protocol.RuntimeInfo
	if s.Bridge != nil {
		req := protocol.RuntimeSettingUpdateInput{
			Id:            id,
			Enabled:       next.Enabled,
			BinPath:       next.BinPath,
			DefaultModel:  next.DefaultModel,
			DefaultEffort: next.DefaultEffort,
			Env:           next.Env,
			DailyBudget:   next.DailyBudget,
			MaxWorking:    next.MaxWorking,
		}
		if reply, err := s.Bridge.Call(context.Background(), protocol.EndpointRuntimeSettingUpdate.Op(), req); err == nil && len(reply.Payload) > 0 {
			var got protocol.RuntimeInfo
			if json.Unmarshal(reply.Payload, &got) == nil && got.Id != "" {
				updated = &got
			}
		}
	}
	st.mu.Lock()
	for i := range st.runtimes {
		if st.runtimes[i].Id == id {
			if updated != nil {
				st.runtimes[i] = *updated
			} else {
				st.runtimes[i].Settings = next
			}
			break
		}
	}
	st.mu.Unlock()
}

func runtimeVersionString(rt protocol.RuntimeInfo) string {
	if rt.Installation.Status == protocol.InstallationStatusAvailable && rt.Installation.Available != nil && rt.Installation.Available.Version != nil {
		return strings.TrimSpace(*rt.Installation.Available.Version)
	}
	return ""
}

func runtimeStatusDotColor(rt protocol.RuntimeInfo, p design.Palette) style.Color {
	switch rt.Installation.Status {
	case protocol.InstallationStatusAvailable:
		if rt.Settings.Enabled {
			return p.Leaf
		}
		return p.Faint
	case protocol.InstallationStatusUnsupported:
		if rt.Installation.Unsupported != nil && rt.Installation.Unsupported.SignInCommand != nil {
			return p.Wheat
		}
		return p.Berry
	case protocol.InstallationStatusChecking:
		return p.Water
	default:
		return p.Berry
	}
}

func runtimeHeroBadge(s *shell.Shell, rt protocol.RuntimeInfo, p design.Palette) (bg, fg, dot style.Color, label string) {
	switch rt.Installation.Status {
	case protocol.InstallationStatusAvailable:
		if rt.Settings.Enabled {
			return p.OkSoft, p.OkInk, p.Leaf, locales.CommonReady()
		}
		return p.Hover, p.Muted, p.Faint, locales.CommonDisabled()
	case protocol.InstallationStatusUnsupported:
		return p.WarnSoft, p.WarnInk, p.Wheat, locales.RuntimesSignInRequired()
	case protocol.InstallationStatusChecking:
		return p.Hover, p.Muted, p.Water, locales.RuntimesChecking()
	default:
		return p.BadSoft, p.Berry, p.Berry, locales.RuntimesNotFound()
	}
}

func MaskEnvValue(val string) string {
	if val == "" {
		return "(empty)"
	}
	runes := []rune(val)
	if len(runes) <= 6 {
		return "••••"
	}
	if len(runes) <= 10 {
		return string(runes[:2]) + "••••" + string(runes[len(runes)-2:])
	}
	return string(runes[:3]) + "••••" + string(runes[len(runes)-4:])
}

func restoreRuntimeEnvVar(s *shell.Shell, st *Page, runtimeID, key, val string) {
	st.mu.Lock()
	var current *protocol.RuntimeSettings
	for i := range st.runtimes {
		if st.runtimes[i].Id == runtimeID {
			cp := st.runtimes[i].Settings
			current = &cp
			break
		}
	}
	st.mu.Unlock()
	if current == nil {
		return
	}
	nextEnv := map[string]string{}
	maps.Copy(nextEnv, current.Env)
	nextEnv[key] = val
	current.Env = nextEnv
	saveRuntimeSettings(s, st, runtimeID, *current)
	if s != nil {
		s.Bump()
	}
}
