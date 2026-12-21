// Package runtimes implements the desktop AI Runtimes management page
// (discovery, default models, masked env vars with undo, and host MCP servers).
// All UI state lives on the MyGo main thread with zero mutexes.
package runtimes

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

// runtimeEditorDraft holds the editable command path and concurrency settings for a selected runtime.
type runtimeEditorDraft struct {
	RuntimeID  string
	BinPath    string
	MaxWorking string
}

func runtimeEditorDraftFrom(rt protocol.RuntimeInfo) runtimeEditorDraft {
	maxWork := ""
	if rt.Settings.MaxWorking != nil && *rt.Settings.MaxWorking > 0 {
		maxWork = strconv.FormatInt(*rt.Settings.MaxWorking, 10)
	}
	return runtimeEditorDraft{
		RuntimeID:  rt.Id,
		BinPath:    rt.Settings.BinPath,
		MaxWorking: maxWork,
	}
}

// Page owns UI state and env/MCP editors for the `/runtimes` route on the main UI thread.
type Page struct {
	HasConfiguredProvider func(*state.App) bool
	rev                   *myui.Signal[uint64]
	pendingSettings       map[string]bool
	failedSettings        map[string]protocol.RuntimeSettings
	refreshingRuntimes    map[string]bool
	loadStatus            state.AsyncStatus
	hasProbedModels       bool
	lastSessionsSeq       int64
	runtimes              []protocol.RuntimeInfo
	selectedID            string
	sidebarOpen           bool
	inspectorOpen         bool
	modelPickerSig        *myui.Signal[bool]
	editorDraft           *state.Draft[runtimeEditorDraft]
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
	oarLoginCancels       map[string]context.CancelFunc
	tasks                 *kitcore.TaskGroup
}

// New constructs a Runtimes page with initialized editor signals.
func New() *Page {
	editorDraft := state.NewDraft[runtimeEditorDraft](nil)
	return &Page{
		rev:                myui.NewSignal(uint64(0)),
		sidebarOpen:        true,
		pendingSettings:    make(map[string]bool),
		failedSettings:     make(map[string]protocol.RuntimeSettings),
		refreshingRuntimes: make(map[string]bool),
		modelPickerSig:     myui.NewSignal(false),
		editorDraft:        editorDraft,
		binPathInput:       editorDraft.Field(func(d *runtimeEditorDraft) *string { return &d.BinPath }),
		maxWorkingInput:    editorDraft.Field(func(d *runtimeEditorDraft) *string { return &d.MaxWorking }),
		EnvKeyInput:        myui.NewSignal(""),
		EnvValInput:        myui.NewSignal(""),
		MCPNameInput:       myui.NewSignal(""),
		MCPCmdInput:        myui.NewSignal(""),
		envExpanded:        make(map[string]bool),
		envReveal:          make(map[string]bool),
		oarInventory:       make(map[string]runtimeOarInventory),
		oarTabSigs:         make(map[string]*myui.Signal[string]),
		oarLifecycle:       make(map[string]runtimeOarLifecycle),
		oarAuthCodeSigs:    make(map[string]*myui.Signal[string]),
		oarLoginCancels:    make(map[string]context.CancelFunc),
		tasks:              kitcore.NewTaskGroup(context.Background()),
	}
}

// Close cancels any in-flight background tasks owned by the Runtimes page.
func (st *Page) Close() {
	if st == nil {
		return
	}
	for id, cancel := range st.oarLoginCancels {
		if cancel != nil {
			cancel()
		}
		delete(st.oarLoginCancels, id)
	}
	if st.tasks != nil {
		_ = st.tasks.Shutdown(time.Second)
	}
}

func (st *Page) ensureRev() *myui.Signal[uint64] {
	if st.rev == nil {
		st.rev = myui.NewSignal(uint64(0))
	}
	return st.rev
}

func (st *Page) bump(s *state.App) {
	s.BumpLocal(st.ensureRev())
}

func (st *Page) ensureTasks() *kitcore.TaskGroup {
	if st.tasks == nil {
		st.tasks = kitcore.NewTaskGroup(context.Background())
	}
	return st.tasks
}

func (st *Page) SelectedID() string {
	return st.selectedID
}

func (st *Page) InspectorOpen() bool {
	return st.inspectorOpen
}

func (st *Page) ModelPickerOpen() bool {
	if st.modelPickerSig == nil {
		return false
	}
	return st.modelPickerSig.Get()
}

func (st *Page) Runtimes() []protocol.RuntimeInfo {
	return slices.Clone(st.runtimes)
}

func (st *Page) SeedRuntimes(list []protocol.RuntimeInfo, selectedID string) {
	st.loadStatus.Succeed("")
	st.runtimes = slices.Clone(list)
	st.selectedID = selectedID
	for _, rt := range list {
		if rt.Id == selectedID {
			syncRuntimeEditorSignals(st, rt)
			break
		}
	}
	sig := st.ensureRev()
	sig.Set(sig.Peek() + 1)
}

func (st *Page) isRuntimeRefreshing(id string) bool {
	key := strings.ToLower(strings.TrimSpace(id))
	if key == "" {
		return false
	}
	return st.refreshingRuntimes[key]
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

func saveRuntimeMcpServer(s *state.App, st *Page, runtimeID string, host protocol.McpHostId, name, cmdOrURL string) {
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
		s.CallOp(st.ensureTasks(), "runtimes-mcp-save-"+name, 10*time.Second, protocol.OpRuntimeMcpServerSave, req, func(_ protocol.McpServerListResult, err error) {
			if err != nil {
				s.NotifyError(locales.ChannelsError(), err)
			}
			st.bump(s)
		})
	}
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
}

func toggleRuntimeMcpServer(s *state.App, st *Page, runtimeID string, host protocol.McpHostId, name string, enabled bool) {
	if s != nil && s.Bridge != nil {
		s.CallOp(st.ensureTasks(), "runtimes-mcp-toggle-"+name, 10*time.Second, protocol.OpRuntimeMcpServerToggle, protocol.McpServerToggleInput{
			Host:    host,
			Name:    name,
			Enabled: enabled,
		}, func(_ protocol.McpServerListResult, err error) {
			if err != nil {
				s.NotifyError(locales.ChannelsError(), err)
			}
			st.bump(s)
		})
	}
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
}

func removeRuntimeMcpServer(s *state.App, st *Page, runtimeID string, host protocol.McpHostId, name string) {
	if s != nil && s.Bridge != nil {
		s.CallOp(st.ensureTasks(), "runtimes-mcp-remove-"+name, 10*time.Second, protocol.OpRuntimeMcpServerRemove, protocol.McpServerRemoveInput{
			Host: host,
			Name: name,
		}, func(_ protocol.McpServerListResult, err error) {
			if err != nil {
				s.NotifyError(locales.ChannelsError(), err)
			}
			st.bump(s)
		})
	}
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
}

func syncRuntimeEditorSignals(st *Page, rt protocol.RuntimeInfo) {
	if st.editorDraft != nil {
		st.editorDraft.Commit(runtimeEditorDraftFrom(rt))
	}
	if st.modelPickerSig != nil {
		st.modelPickerSig.Set(false)
	}
}

func selectRuntimeItem(st *Page, rt protocol.RuntimeInfo) {
	st.selectedID = rt.Id
	syncRuntimeEditorSignals(st, rt)
}

func ensureRuntimesLoaded(s *state.App, st *Page, force bool) {
	var sessSeq int64
	if s != nil && s.Store != nil && s.Store.Sessions != nil {
		sessSeq = s.Store.Sessions.Peek().Seq
	}
	shouldRefreshForProbe := s != nil && s.IsLiveUI() && st.loadStatus.Loaded && !st.hasProbedModels && sessSeq != st.lastSessionsSeq
	if (st.loadStatus.Loaded && !force && !shouldRefreshForProbe) || !st.loadStatus.BeginLoad() {
		return
	}
	st.lastSessionsSeq = sessSeq

	applyLoaded := func(loaded []protocol.RuntimeInfo) {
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
		if toSync != nil && (st.editorDraft == nil || st.editorDraft.Base().RuntimeID != toSync.Id) {
			syncRuntimeEditorSignals(st, *toSync)
		}
		if s != nil && s.IsLiveUI() {
			st.bump(s)
		}
	}

	if s == nil || s.Bridge == nil {
		applyLoaded(nil)
		return
	}
	s.CallOp(st.ensureTasks(), "runtimes-load", 30*time.Second, protocol.OpRuntimeList, protocol.NoInput{}, func(loaded []protocol.RuntimeInfo, _ error) {
		applyLoaded(loaded)
	})
}

func refreshSingleRuntime(s *state.App, st *Page, id string) {
	rtID := strings.TrimSpace(id)
	if rtID == "" {
		return
	}
	if s == nil || s.Bridge == nil {
		ensureRuntimesLoaded(s, st, true)
		return
	}
	key := strings.ToLower(rtID)
	if st.refreshingRuntimes[key] {
		return
	}
	st.refreshingRuntimes[key] = true
	s.CallOp(st.ensureTasks(), "runtimes-refresh-"+rtID, 35*time.Second, protocol.OpRuntimeRefresh, protocol.RuntimeRefreshInput{Id: rtID}, func(updated protocol.RuntimeInfo, err error) {
		delete(st.refreshingRuntimes, key)
		if err == nil && updated.Id != "" {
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
			st.hasProbedModels = state.RuntimesHaveLiveModels(st.runtimes)
			st.refreshCount++
			delete(st.failedSettings, rtID)
			if st.selectedID == updated.Id && st.editorDraft != nil {
				st.editorDraft.Sync(runtimeEditorDraftFrom(updated))
			}
			st.bump(s)
			return
		}
		ensureRuntimesLoaded(s, st, true)
		st.bump(s)
	})
}

func saveRuntimeSettings(s *state.App, st *Page, id string, next protocol.RuntimeSettings) {
	if next.Env == nil {
		next.Env = map[string]string{}
	}
	if st.pendingSettings[id] {
		return
	}
	if s == nil || s.Bridge == nil {
		st.failedSettings[id] = next
		return
	}
	st.pendingSettings[id] = true
	delete(st.failedSettings, id)
	s.CallOp(st.ensureTasks(), "runtimes-save-"+id, 10*time.Second, protocol.OpRuntimeSettingUpdate, protocol.RuntimeSettingUpdateInput{
		Id:            id,
		Enabled:       next.Enabled,
		BinPath:       next.BinPath,
		DefaultModel:  next.DefaultModel,
		DefaultEffort: next.DefaultEffort,
		Env:           next.Env,
		DailyBudget:   next.DailyBudget,
		MaxWorking:    next.MaxWorking,
	}, func(got protocol.RuntimeInfo, err error) {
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
			if st.selectedID == got.Id && st.editorDraft != nil {
				st.editorDraft.Commit(runtimeEditorDraftFrom(got))
			}
		}
		st.bump(s)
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
		return p.Wheat
	case protocol.InstallationStatusChecking:
		return p.Water
	default:
		return p.Faint
	}
}

func runtimeHeroBadge(s *state.App, rt protocol.RuntimeInfo, p design.Palette) (bg, fg, dot style.Color, label string) {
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
		return p.Hover, p.Muted, p.Faint, locales.RuntimesNotFound()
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

func restoreRuntimeEnvVar(s *state.App, st *Page, runtimeID, key, val string) {
	var current *protocol.RuntimeSettings
	for i := range st.runtimes {
		if st.runtimes[i].Id == runtimeID {
			cp := st.runtimes[i].Settings
			current = &cp
			break
		}
	}
	if current == nil {
		return
	}
	nextEnv := map[string]string{}
	maps.Copy(nextEnv, current.Env)
	nextEnv[key] = val
	current.Env = nextEnv
	saveRuntimeSettings(s, st, runtimeID, *current)
	st.bump(s)
}
