// Package runtimes implements the desktop AI Runtimes management page
// (discovery, default models, masked env vars with undo, and host MCP servers).
package runtimes

import (
	"context"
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
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// Page owns UI state and env/MCP editors for the `/runtimes` route.
type Page struct {
	mu                    sync.Mutex
	OnOpenDashboardTab    func(tab string)
	OnStartChat           func(*shell.Shell, string)
	HasConfiguredProvider func(*shell.Shell) bool
	pendingSettings       map[string]bool
	failedSettings        map[string]protocol.RuntimeSettings
	loadStatus            state.AsyncStatus
	hasProbedModels       bool
	lastSessionsSeq       int64
	lastCatalogRev        uint64
	runtimes              []protocol.RuntimeInfo
	selectedID            string
	sidebarOpen           bool
	inspectorOpen         bool
	modelPickerOpen       bool
	modelPickerSig        *myui.Signal[bool]
	syncedSelectedID      string
	binPathInput          *myui.Signal[string]
	maxWorkingInput       *myui.Signal[string]
	EnvKeyInput           *myui.Signal[string]
	EnvValInput           *myui.Signal[string]
	MCPNameInput          *myui.Signal[string]
	MCPCmdInput           *myui.Signal[string]
	refreshCount          int
	envExpanded           map[string]bool
	envReveal             map[string]bool
	oarInventory          map[string]runtimeOarInventory
	oarTabSigs            map[string]*myui.Signal[string]
	oarLifecycle          map[string]runtimeOarLifecycle
	oarAuthCodeSigs       map[string]*myui.Signal[string]
}

// New constructs a Runtimes page with initialized editor signals.
func New() *Page {
	return &Page{
		sidebarOpen:     true,
		pendingSettings: make(map[string]bool),
		failedSettings:  make(map[string]protocol.RuntimeSettings),
		modelPickerSig:  myui.NewSignal(false),
		binPathInput:    myui.NewSignal(""),
		maxWorkingInput: myui.NewSignal(""),
		EnvKeyInput:     myui.NewSignal(""),
		EnvValInput:     myui.NewSignal(""),
		MCPNameInput:    myui.NewSignal(""),
		MCPCmdInput:     myui.NewSignal(""),
		envExpanded:     make(map[string]bool),
		envReveal:       make(map[string]bool),
		oarInventory:    make(map[string]runtimeOarInventory),
		oarTabSigs:      make(map[string]*myui.Signal[string]),
		oarLifecycle:    make(map[string]runtimeOarLifecycle),
		oarAuthCodeSigs: make(map[string]*myui.Signal[string]),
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
	st.loadStatus.Succeed("")
	st.runtimes = slices.Clone(list)
	st.selectedID = selectedID
	st.mu.Unlock()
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
	if s != nil && s.Bridge != nil {
		s.RunRPCAsync("runtime-mcp-save-"+name, 10*time.Second, protocol.EndpointRuntimeMcpServerSave.Op(), req, func(_ bridge.CallReply, err error) {
			if err != nil {
				s.NotifyError(locales.ChannelsError(), err)
			}
			s.Bump()
		})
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
	if s != nil && s.Bridge != nil {
		s.RunRPCAsync("runtime-mcp-toggle-"+name, 10*time.Second, protocol.EndpointRuntimeMcpServerToggle.Op(), protocol.McpServerToggleInput{
			Host:    host,
			Name:    name,
			Enabled: enabled,
		}, func(_ bridge.CallReply, err error) {
			if err != nil {
				s.NotifyError(locales.ChannelsError(), err)
			}
			s.Bump()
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
	if s != nil && s.Bridge != nil {
		s.RunRPCAsync("runtime-mcp-remove-"+name, 10*time.Second, protocol.EndpointRuntimeMcpServerRemove.Op(), protocol.McpServerRemoveInput{
			Host: host,
			Name: name,
		}, func(_ bridge.CallReply, err error) {
			if err != nil {
				s.NotifyError(locales.ChannelsError(), err)
			}
			s.Bump()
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
	shouldRefreshForProbe := platform.IsAppRunning() && st.loadStatus.Loaded && !st.hasProbedModels && sessSeq != st.lastSessionsSeq
	if (st.loadStatus.Loaded && !force && !shouldRefreshForProbe) || !st.loadStatus.BeginLoad() {
		st.mu.Unlock()
		return
	}
	st.lastSessionsSeq = sessSeq
	st.mu.Unlock()

	work := func(ctx context.Context) {
		fetchRuntimesSync(ctx, s, st, force)
	}
	if s != nil {
		s.RunAsync("runtimes-load", work)
	} else {
		work(context.Background())
	}
}

func fetchRuntimesSync(parentCtx context.Context, s *shell.Shell, st *Page, force bool) {
	ctx, cancel := context.WithTimeout(parentCtx, 30*time.Second)
	defer cancel()

	var loaded []protocol.RuntimeInfo
	if s != nil && s.Store != nil && s.Store.Catalog != nil {
		if force {
			loaded, _ = s.Store.Catalog.RefreshRuntimes(ctx)
		} else {
			loaded, _ = s.Store.Catalog.LoadRuntimes(ctx)
		}
	} else {
		loaded, _ = shell.CallRPC[[]protocol.RuntimeInfo](ctx, s, protocol.EndpointRuntimeList, nil)
	}

	st.mu.Lock()
	st.runtimes = loaded
	st.loadStatus.Succeed("")
	st.hasProbedModels = state.RuntimesHaveLiveModels(loaded)
	if force {
		clear(st.failedSettings)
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
		syncEditor := func() {
			st.mu.Lock()
			if st.syncedSelectedID != rt.Id {
				syncRuntimeEditorSignalsLocked(st, rt)
			}
			st.mu.Unlock()
		}
		if s != nil {
			s.UpdateOnMain(syncEditor)
		} else {
			syncEditor()
		}
	}
}

func syncRuntimesFromCatalog(s *shell.Shell, st *Page) {
	if s == nil || s.Store == nil || s.Store.Catalog == nil {
		return
	}
	var rev uint64
	if r := s.Store.Catalog.RuntimesRev(); r != nil {
		rev = r.Get()
	}
	if rev == 0 {
		return
	}
	st.mu.Lock()
	if st.lastCatalogRev == rev {
		st.mu.Unlock()
		return
	}
	st.lastCatalogRev = rev
	st.mu.Unlock()

	if cached, ok := s.Store.Catalog.Runtimes(); ok && len(cached) > 0 {
		st.mu.Lock()
		if len(st.runtimes) == 0 || len(cached) >= len(st.runtimes) {
			st.runtimes = cached
		} else {
			for _, item := range cached {
				replaced := false
				for i := range st.runtimes {
					if strings.EqualFold(st.runtimes[i].Id, item.Id) {
						st.runtimes[i] = item
						replaced = true
						break
					}
				}
				if !replaced {
					st.runtimes = append(st.runtimes, item)
				}
			}
		}
		st.hasProbedModels = state.RuntimesHaveLiveModels(st.runtimes)
		st.mu.Unlock()
	}
}

func refreshSingleRuntime(s *shell.Shell, st *Page, id string) {
	rtID := strings.TrimSpace(id)
	if rtID == "" {
		return
	}
	if s == nil || s.Bridge == nil {
		ensureRuntimesLoaded(s, st, true)
		return
	}
	s.RunAsync("runtime-refresh-"+rtID, func(parentCtx context.Context) {
		ctx, cancel := context.WithTimeout(parentCtx, 35*time.Second)
		defer cancel()

		var updated protocol.RuntimeInfo
		var err error
		if s.Store != nil && s.Store.Catalog != nil {
			updated, err = s.Store.Catalog.RefreshRuntime(ctx, rtID)
		} else {
			updated, err = shell.CallRPC[protocol.RuntimeInfo](ctx, s, protocol.EndpointRuntimeRefresh, protocol.RuntimeRefreshInput{Id: rtID})
		}
		if err == nil && updated.Id != "" {
			st.mu.Lock()
			replaced := false
			for i := range st.runtimes {
				if strings.EqualFold(st.runtimes[i].Id, updated.Id) {
					st.runtimes[i] = updated
					replaced = true
					break
				}
			}
			if !replaced {
				st.runtimes = append(st.runtimes, updated)
			}
			st.refreshCount++
			delete(st.failedSettings, rtID)
			st.mu.Unlock()
			s.UpdateOnMain(func() { s.Bump() })
			return
		}
		ensureRuntimesLoaded(s, st, true)
	})
}

func saveRuntimeSettings(s *shell.Shell, st *Page, id string, next protocol.RuntimeSettings) {
	if next.Env == nil {
		next.Env = map[string]string{}
	}
	st.mu.Lock()
	if st.pendingSettings[id] {
		st.mu.Unlock()
		return
	}
	if s == nil || s.Bridge == nil {
		st.failedSettings[id] = next
		st.mu.Unlock()
		return
	}
	st.pendingSettings[id] = true
	delete(st.failedSettings, id)
	st.mu.Unlock()
	shell.CallRPCAsync(s, "save-runtime-"+id, 10*time.Second, protocol.EndpointRuntimeSettingUpdate, protocol.RuntimeSettingUpdateInput{
		Id:            id,
		Enabled:       next.Enabled,
		BinPath:       next.BinPath,
		DefaultModel:  next.DefaultModel,
		DefaultEffort: next.DefaultEffort,
		Env:           next.Env,
		DailyBudget:   next.DailyBudget,
		MaxWorking:    next.MaxWorking,
	}, func(got protocol.RuntimeInfo, err error) {
		st.mu.Lock()
		delete(st.pendingSettings, id)
		confirmed := err == nil && got.Id == id && got.Settings.Enabled == next.Enabled
		if !confirmed {
			st.failedSettings[id] = next
		} else {
			for i, rt := range st.runtimes {
				if rt.Id == id {
					st.runtimes[i] = got
					break
				}
			}
		}
		st.mu.Unlock()
		if confirmed && s.Store != nil && s.Store.Catalog != nil {
			s.Store.Catalog.UpsertRuntime(got)
		}
		s.Bump()
	})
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
