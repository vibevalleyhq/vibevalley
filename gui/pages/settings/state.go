// Package settings implements the desktop Settings page (general, appearance,
// 13 AI providers, remote pairing, updates, connectors/outbox, GitHub, and MCP).
package settings

import (
	"context"
	"sync"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

type settingsExtraState struct {
	bots                map[protocol.ConnectorID]botInputs
	connectorVerifyCode *myui.Signal[string]
	connectorChannelID  *myui.Signal[string]
	connectorNotice     string
	mcpNotice           string
	tasks               *kitcore.TaskGroup
	busyConnector       map[string]bool
	qrCacheText         string
	qrCacheBmp          *myui.Bitmap

	mcpAsync           state.AsyncStatus
	mcpList            *protocol.McpListResult
	mcpSelectedHost    protocol.McpHostId
	mcpRepoPath        *myui.Signal[string]
	mcpServers         map[protocol.McpHostId][]protocol.McpServerEntry
	mcpConfigPath      map[protocol.McpHostId]string
	mcpSnippetHost     protocol.McpHostId
	mcpFormOpen        bool
	mcpServerName      *myui.Signal[string]
	mcpServerTransport protocol.McpServerTransportKind
	mcpServerCommand   *myui.Signal[string]
	mcpServerArgs      *myui.Signal[string]
	mcpServerURL       *myui.Signal[string]

	startupLanding        string
	islandEnabled         *myui.Signal[bool]
	islandTriggerMode     string
	islandCompactStyle    string
	islandHidePaths       *myui.Signal[bool]
	islandSynced          bool
	islandAgents          []IslandAgent
	islandAgentsLoaded    bool
	islandAgentsLoading   bool
	islandAgentPolicies   map[string]IslandAgentPolicy
	agentPolicyVisibility map[string]string
	agentPolicyBadge      map[string]*myui.Signal[bool]

	// Unsaved switch dialog state.
	unsavedOpen        *myui.Signal[bool]
	unsavedTarget      string
	unsavedTargetLabel string

	// Appearance (device-local preferences).
	motionChoice string // "on" | "off" | "system"

	monoFont             string
	terminalFontSize     int
	installedFonts       []string
	installedFontsLoaded bool
	fontPickerOpen       *myui.Signal[bool]
	fontQuery            *myui.Signal[string]
	previewFont          *myui.Signal[string]
	appearanceErr        string

	// Shared SettingsStatus (setting.get).
	settingsLoaded  bool
	settingsLoading bool
	settingsStatus  *protocol.SettingsStatus

	// Profile drafts & state.
	profileDisplayName      *myui.Signal[string]
	profileTagline          *myui.Signal[string]
	profileAvatarPreset     string
	profileAvatarAttachID   string
	profileAvatarPNG        []byte
	profileSavedDisplayName string
	profileSavedTagline     string
	profileSavedPreset      string
	profileSavedAttachID    string
	profileBusy             bool
	profileUploading        bool
	profileErr              string
	profileNotice           string

	// Voice drafts & state.
	voicePersona          *myui.Signal[string]
	voiceGreeting         *myui.Signal[string]
	voiceActionModel      *myui.Signal[string]
	voiceSavedPersona     string
	voiceSavedGreeting    string
	voiceSavedActionModel string
	voiceBusy             bool
	voiceErr              string
	voiceNotice           string
	voiceCallBusy         bool
	voiceMoss             MossVerifyState
	voiceCatalog          []string
	voiceCatalogLoaded    bool
	voiceCatalogLoading   bool

	// Memory drafts & state (fields/flags live in strFields/boolFlags).
	memorySaved  map[protocol.MemorySourceKind]*protocol.MemorySource
	memoryBusy   bool
	memoryErr    string
	memoryNotice string

	// GitHub state.
	ghLoaded        bool
	ghLoading       bool
	ghRefreshing    bool
	ghStatus        *protocol.GitHubStatus
	ghTokenDraft    *myui.Signal[string]
	ghTokenRemoving *myui.Signal[bool]
	ghBusy          bool
	ghErr           string
	ghNotice        string

	// Full ProviderStatus & Models Policy state.
	providerStatus             *protocol.ProviderStatus
	providerRevision           int64
	providers                  []protocol.Provider
	providerBindings           map[protocol.ProviderScene]protocol.ProviderBinding
	providerPolicies           []protocol.ProviderScenePolicy
	providerWebSearchOn        *myui.Signal[bool]
	providerSearchEngine       protocol.WebSearchEngine
	providerSearchKeyDraft     *myui.Signal[string]
	providerSearchKeyRemoving  bool
	providerSearchBaseURLDraft *myui.Signal[string]
	providerAddOpen            *myui.Signal[bool]
	providerRemovingKeys       map[string]bool
	providerModelsEdited       map[string]bool
	providerVerifyingID        string
	providerChoosing           bool
	providerFocusID            string
	providerReturnPicker       string
	providerReturnID           string
	providerFailedID           string
	modelsUndoScene            protocol.ProviderScene
	modelsUndoBinding          protocol.ProviderBinding
	providerDirtySig           *myui.Signal[bool]
	modelsDirtySig             *myui.Signal[bool]
	providerBusy               bool
	providerErr                string
	providerNotice             string
	modelsBusy                 bool
	modelsErr            string
	modelsNotice         string

	// Skills catalog state.
	skillsLoaded     bool
	skillsLoading    bool
	skills           []SkillItem
	skillsAgents     []protocol.Agent
	skillsFilter     string
	skillsSearch     *myui.Signal[string]
	skillsSelectedID string
	skillsCreating   bool
	skillsBusy       bool
	skillsErr        string
	skillsNotice     string
	skillsDisabled   map[string]bool

	// Data & About CLI shim state.
	cliState   CommandLineState
	cliChecked bool

	// Accordion & 2-level tree UI state (owned by Page, never allocated during render).
	profileAvatarOpen  *myui.Signal[bool]
	expandedProviderID *myui.Signal[string]
	expandedMemoryKind *myui.Signal[string]
	modelsAdvancedOpen *myui.Signal[bool]
	collapsedDomains   map[string]bool
	autosaveMsg        string

	// Stable signal pools keyed by field/flag name (owned by Page).
	strFields map[string]*myui.Signal[string]
	boolFlags map[string]*myui.Signal[bool]
}

type connectorPendingOverride struct {
	pending     int64
	atCollabSeq int64
}

type connectorOutboxUIState struct {
	loaded           bool
	loading          bool
	saving           bool
	cfg              protocol.ConnectorOutboxSettings
	pendingOverrides map[string]connectorPendingOverride
}

type setupUXState struct {
	settingsSearch         *myui.Signal[string]
	searchIdx              *myui.Signal[int]
	highlightSection       string
	highlightTitle         string
	providerLoaded         bool
	providerLoading        bool
	providerChatReady      bool
	updateNotesHighlighted bool
}

// Page owns all desktop Settings UI state, sub-panel caches, and async RPC tasks.
type Page struct {
	mu               sync.RWMutex
	Tab              string // one of the 13 settings section IDs
	RemoteURLInput   *myui.Signal[string]
	RemoteTokenInput *myui.Signal[string]
	remote           remoteAccess

	extraMu  sync.Mutex
	extra    *settingsExtraState
	outboxMu sync.Mutex
	outbox   *connectorOutboxUIState
	uxMu     sync.Mutex
	ux       *setupUXState
}

var settingsLogoOnce sync.Once

// New constructs a Settings page initialized with defaults.
func New() *Page {
	settingsLogoOnce.Do(func() {
		design.SetProviderLogoResolver(assets.ProviderIconPNG)
		design.SetEngineLogoResolver(assets.EngineLogoPNG)
	})
	return &Page{
		Tab:              "general",
		RemoteURLInput:   myui.NewSignal("http://127.0.0.1:4193"),
		RemoteTokenInput: myui.NewSignal(""),
		extra: &settingsExtraState{
			bots: map[protocol.ConnectorID]botInputs{
				protocol.ConnectorIDFeishu: newBotInputs(),
				protocol.ConnectorIDQq:     newBotInputs(),
			},
			connectorVerifyCode: myui.NewSignal(""),
			connectorChannelID:  myui.NewSignal("general"),

			busyConnector:      make(map[string]bool),
			mcpSelectedHost:    protocol.McpHostIdClaude,
			mcpRepoPath:        myui.NewSignal(""),
			mcpServers:         make(map[protocol.McpHostId][]protocol.McpServerEntry),
			mcpConfigPath:      make(map[protocol.McpHostId]string),
			mcpServerName:      myui.NewSignal(""),
			mcpServerTransport: protocol.McpServerTransportKindStdio,
			mcpServerCommand:   myui.NewSignal(""),
			mcpServerArgs:      myui.NewSignal(""),
			mcpServerURL:       myui.NewSignal(""),
			startupLanding:     "workbench",
			islandEnabled:      myui.NewSignal(true),
			islandTriggerMode:  "active",
			islandCompactStyle: "full",
			islandHidePaths:    myui.NewSignal(false),
			islandAgents:       defaultIslandAgents(),
			islandAgentPolicies: map[string]IslandAgentPolicy{
				"O-01": {Visibility: "normal", RingTone: "auto", ShowRuntimeBadge: true},
				"W-01": {Visibility: "normal", RingTone: "auto", ShowRuntimeBadge: true},
				"W-02": {Visibility: "normal", RingTone: "auto", ShowRuntimeBadge: true},
			},
			agentPolicyVisibility: map[string]string{
				"O-01": "standard",
				"W-01": "standard",
				"W-02": "standard",
			},
			agentPolicyBadge: map[string]*myui.Signal[bool]{
				"O-01": myui.NewSignal(true),
				"W-01": myui.NewSignal(true),
				"W-02": myui.NewSignal(true),
			},
			unsavedOpen:  myui.NewSignal(false),
			motionChoice: "system",

			terminalFontSize:           13,
			fontPickerOpen:             myui.NewSignal(false),
			fontQuery:                  myui.NewSignal(""),
			previewFont:                myui.NewSignal(""),
			profileDisplayName:         myui.NewSignal(""),
			profileTagline:             myui.NewSignal(""),
			profileAvatarPreset:        "user",
			profileSavedPreset:         "user",
			voicePersona:               myui.NewSignal(""),
			voiceGreeting:              myui.NewSignal(""),
			voiceActionModel:           myui.NewSignal(""),
			memorySaved:                make(map[protocol.MemorySourceKind]*protocol.MemorySource),
			ghTokenDraft:               myui.NewSignal(""),
			ghTokenRemoving:            myui.NewSignal(false),
			providerRevision:           1,
			providerBindings:           make(map[protocol.ProviderScene]protocol.ProviderBinding),
			providerWebSearchOn:        myui.NewSignal(false),
			providerSearchEngine:       protocol.WebSearchEngineAuto,
			providerSearchKeyDraft:     myui.NewSignal(""),
			providerSearchBaseURLDraft: myui.NewSignal(""),
			providerAddOpen:            myui.NewSignal(false),
			providerRemovingKeys:       make(map[string]bool),
			providerDirtySig:           myui.NewSignal(false),
			modelsDirtySig:             myui.NewSignal(false),
			skillsFilter:               string(SkillSourceInstalled),
			skillsSearch:               myui.NewSignal(""),
			skillsDisabled:             make(map[string]bool),
			profileAvatarOpen:          myui.NewSignal(false),
			expandedProviderID:         myui.NewSignal(""),
			expandedMemoryKind:         myui.NewSignal(""),
			modelsAdvancedOpen:         myui.NewSignal(false),
			collapsedDomains:           make(map[string]bool),
			strFields:          initStrFields(),
			boolFlags:          initBoolFlags(),
		},
		outbox: &connectorOutboxUIState{
			cfg: protocol.ConnectorOutboxSettings{
				AutoDropExcess: false,
				MaxPending:     50,
				MaxAgeHours:    24,
			},
			pendingOverrides: make(map[string]connectorPendingOverride),
		},
		ux: &setupUXState{
			settingsSearch: myui.NewSignal(""),
			searchIdx:      myui.NewSignal(0),
		},
	}
}

// Close shuts down background RPC tasks owned by the Settings page.
func (pg *Page) Close() {
	if pg == nil {
		return
	}
	pg.extraMu.Lock()
	tg := pg.extra.tasks
	pg.extra.tasks = nil
	pg.extraMu.Unlock()
	if tg != nil {
		_ = tg.Shutdown(time.Second)
	}
}

func (ex *settingsExtraState) ensureTasksLocked() *kitcore.TaskGroup {
	if ex.tasks == nil {
		ex.tasks = kitcore.NewTaskGroup(context.Background())
	}
	return ex.tasks
}

func (pg *Page) ensureTasks() *kitcore.TaskGroup {
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return pg.extra.ensureTasksLocked()
}

func (pg *Page) isConnectorBusy(id string) bool {
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return pg.extra.busyConnector[id]
}

func trackSignals(s *shell.Shell) {
	s.TrackSlices(protocol.SliceMaskOps)
	if s != nil && s.ConnSig != nil {
		_ = s.ConnSig.Get()
	}
}

func isZhLocale(s *shell.Shell) bool { return s == nil || s.Locale != protocol.LocaleEn }

func (pg *Page) cachedQRBitmap(text string) *myui.Bitmap {
	if text == "" {
		return nil
	}
	pg.extraMu.Lock()
	if pg.extra.qrCacheText == text && pg.extra.qrCacheBmp != nil {
		bmp := pg.extra.qrCacheBmp
		pg.extraMu.Unlock()
		return bmp
	}
	pg.extraMu.Unlock()

	bmp, err := design.EncodeQRBitmap(text, 2, 6)
	if err != nil {
		return nil
	}
	pg.extraMu.Lock()
	pg.extra.qrCacheText = text
	pg.extra.qrCacheBmp = bmp
	pg.extraMu.Unlock()
	return bmp
}

func (pg *Page) setMcpNotice(s *shell.Shell, err error, okMsg string) {
	ex := pg.extra
	pg.extraMu.Lock()
	if err != nil {
		ex.mcpNotice = "操作失败: " + err.Error()
	} else {
		ex.mcpNotice = okMsg
	}
	pg.extraMu.Unlock()
	if s != nil {
		s.Bump()
	}
}

func defaultIslandAgents() []IslandAgent {
	return []IslandAgent{
		{ID: "O-01", Name: "全能主助手", Code: "O-01", Role: "orchestrator"},
		{ID: "W-01", Name: "Claude Code", Code: "W-01", Role: "backend"},
		{ID: "W-02", Name: "Codex", Code: "W-02", Role: "fullstack"},
	}
}

func initStrFields() map[string]*myui.Signal[string] {
	m := make(map[string]*myui.Signal[string], 48)
	for _, k := range protocol.AllMemorySourceKinds {
		m[MemorySourceKey(k, "url")] = myui.NewSignal("")
		m[MemorySourceKey(k, "user")] = myui.NewSignal("")
		m[MemorySourceKey(k, "key")] = myui.NewSignal("")
	}
	for _, s := range protocol.AllProviderScenes {
		m[string(s)+":bind"] = myui.NewSignal("")
		m[string(s)+":fallback"] = myui.NewSignal("")
	}
	for _, f := range []string{"skill:name", "skill:desc", "skill:body"} {
		m[f] = myui.NewSignal("")
	}
	return m
}

func initBoolFlags() map[string]*myui.Signal[bool] {
	m := make(map[string]*myui.Signal[bool], 36)
	for _, k := range protocol.AllMemorySourceKinds {
		m[MemorySourceKey(k, "enabled")] = myui.NewSignal(false)
		m[MemorySourceKey(k, "read")] = myui.NewSignal(true)
		m[MemorySourceKey(k, "write")] = myui.NewSignal(true)
		m[MemorySourceKey(k, "everything")] = myui.NewSignal(false)
		m[MemorySourceKey(k, "open")] = myui.NewSignal(false)
		m[MemorySourceKey(k, "removeKey")] = myui.NewSignal(false)
	}
	for _, s := range protocol.AllProviderScenes {
		m[string(s)+":bind"] = myui.NewSignal(false)
		m[string(s)+":fallback"] = myui.NewSignal(false)
	}
	return m
}

func (pg *Page) fieldSig(key string) *myui.Signal[string] {
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	if pg.extra.strFields == nil {
		pg.extra.strFields = make(map[string]*myui.Signal[string])
	}
	sig, ok := pg.extra.strFields[key]
	if !ok {
		sig = myui.NewSignal("")
		pg.extra.strFields[key] = sig
	}
	return sig
}

func (pg *Page) flagSig(key string) *myui.Signal[bool] {
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	if pg.extra.boolFlags == nil {
		pg.extra.boolFlags = make(map[string]*myui.Signal[bool])
	}
	sig, ok := pg.extra.boolFlags[key]
	if !ok {
		sig = myui.NewSignal(false)
		pg.extra.boolFlags[key] = sig
	}
	return sig
}

func flushWrites(writes []func()) {
	for _, fn := range writes {
		if fn != nil {
			fn()
		}
	}
}

func (pg *Page) ensureProviderDraftSignalsLocked(item protocol.Provider) []func() {
	if pg.extra.strFields == nil {
		pg.extra.strFields = make(map[string]*myui.Signal[string])
	}
	if pg.extra.boolFlags == nil {
		pg.extra.boolFlags = make(map[string]*myui.Signal[bool])
	}
	if _, ok := pg.extra.strFields["prov:key:"+item.Id]; !ok {
		pg.extra.strFields["prov:key:"+item.Id] = myui.NewSignal("")
	}
	var writes []func()
	baseURL := ""
	if item.BaseUrl != nil {
		baseURL = *item.BaseUrl
	}
	if sig, ok := pg.extra.strFields["prov:url:"+item.Id]; !ok {
		pg.extra.strFields["prov:url:"+item.Id] = myui.NewSignal(baseURL)
	} else if !pg.extra.providerDirtySig.Peek() && sig.Peek() != baseURL {
		s, v := sig, baseURL
		writes = append(writes, func() { s.Set(v) })
	}
	if sig, ok := pg.extra.strFields["prov:name:"+item.Id]; !ok {
		pg.extra.strFields["prov:name:"+item.Id] = myui.NewSignal(item.Name)
	} else if !pg.extra.providerDirtySig.Peek() && sig.Peek() != item.Name {
		s, v := sig, item.Name
		writes = append(writes, func() { s.Set(v) })
	}
	if sig, ok := pg.extra.boolFlags["prov:en:"+item.Id]; !ok {
		pg.extra.boolFlags["prov:en:"+item.Id] = myui.NewSignal(item.Enabled)
	} else if !pg.extra.providerDirtySig.Peek() && sig.Peek() != item.Enabled {
		s, v := sig, item.Enabled
		writes = append(writes, func() { s.Set(v) })
	}
	return writes
}
