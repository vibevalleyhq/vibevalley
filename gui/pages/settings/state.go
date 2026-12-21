// Package settings implements the desktop Settings page (general, appearance,
// 13 AI providers, remote pairing, updates, connectors/outbox, GitHub, and MCP).
// All UI state lives on the MyGo main thread using Solid-2 Stores, Signals, Memos,
// and state.Draft[T] with zero mutexes.
package settings

import (
	"context"
	"strings"
	"sync"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

type profileDraftData struct {
	DisplayName        string
	Tagline            string
	AvatarPreset       string
	AvatarAttachmentID string
}

func profileDraftEqual(a, b profileDraftData) bool {
	return strings.TrimSpace(a.DisplayName) == strings.TrimSpace(b.DisplayName) &&
		strings.TrimSpace(a.Tagline) == strings.TrimSpace(b.Tagline) &&
		a.AvatarPreset == b.AvatarPreset &&
		a.AvatarAttachmentID == b.AvatarAttachmentID
}

type voiceDraftData struct {
	Persona     string
	Greeting    string
	ActionModel string
}

type githubDraftData struct {
	Token    string
	Removing bool
}

func githubDraftEqual(a, b githubDraftData) bool {
	return strings.TrimSpace(a.Token) == strings.TrimSpace(b.Token) && a.Removing == b.Removing
}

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
	islandAgentPolicies   map[string]IslandAgentPolicy
	agentPolicyVisibility map[string]string
	agentPolicyBadge      map[string]*myui.Signal[bool]
	agentsReloadRev       *myui.Signal[uint64]

	// Unsaved switch dialog state.
	unsavedOpen        *myui.Signal[bool]
	unsavedTarget      string
	unsavedTargetLabel string

	// Appearance (device-local preferences).
	motionChoice string // "on" | "off" | "system"

	monoFont         string
	terminalFontSize int
	installedFonts   []string
	fontPickerOpen   *myui.Signal[bool]
	fontQuery        *myui.Signal[string]
	previewFont      *myui.Signal[string]

	// Shared SettingsStatus (setting.get) backed by native myui.NewAsync + Solid-2 Store.
	settingsReloadRev *myui.Signal[uint64]
	settingsStore     *myui.Store[protocol.SettingsStatus]
	settingsHasData   bool

	// Profile drafts & state powered by Go 1.27 state.Draft[profileDraftData].
	profileDraft          *state.Draft[profileDraftData]
	profileDisplayName    *myui.Signal[string]
	profileTagline        *myui.Signal[string]
	profileAvatarAttachID string
	profileAvatarPNG      []byte
	profileUploading      bool

	// Voice drafts & state powered by Go 1.27 state.Draft[voiceDraftData].
	voiceDraft          *state.Draft[voiceDraftData]
	voicePersona        *myui.Signal[string]
	voiceGreeting       *myui.Signal[string]
	voiceActionModel    *myui.Signal[string]
	voiceCallBusy         bool
	voiceMoss             MossVerifyState
	voiceCatalog          []string
	voiceCatalogReloadRev *myui.Signal[uint64]
	voiceProviderSig      *myui.Signal[string]

	// Memory drafts & state (fields/flags live in strFields/boolFlags).
	memorySaved  map[protocol.MemorySourceKind]*protocol.MemorySource
	memoryBusy   bool
	memoryErr    string
	memoryNotice string

	// GitHub state powered by native myui.NewAsync + state.Draft[githubDraftData].
	ghReloadRev     *myui.Signal[uint64]
	ghRefreshing    bool
	ghStatus        *protocol.GitHubStatus
	ghDraft         *state.Draft[githubDraftData]
	ghTokenDraft    *myui.Signal[string]
	ghTokenRemoving *myui.Signal[bool]

	// Full ProviderStatus & Models Policy state backed by native myui.NewAsync + Solid-2 Store.
	providerReloadRev          *myui.Signal[uint64]
	shellProvidersAsync        *myui.Async[protocol.ProviderStatus]
	providerStore              *myui.Store[protocol.ProviderStatus]
	providerHasData            bool
	providerRevision           int64
	providerRevSig             *myui.Signal[int64]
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
	pendingModelsPicker        string
	providerFailedID           string
	modelsUndoScene            protocol.ProviderScene
	modelsUndoBinding          protocol.ProviderBinding
	providerDirtySig           *myui.Signal[bool]
	modelsDirtySig             *myui.Signal[bool]
	providerBusy               bool
	providerErr                string
	providerNotice             string
	modelsBusy                 bool
	modelsErr                  string
	modelsNotice               string

	// Skills catalog state backed by native myui.NewAsync.
	skillsReloadRev  *myui.Signal[uint64]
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
	autosaveMsg        *myui.Signal[string]

	// Stable signal pools keyed by field/flag name (owned by Page).
	strFields map[string]*myui.Signal[string]
	boolFlags map[string]*myui.Signal[bool]
}

type connectorPendingOverride struct {
	pending     int64
	atCollabRev int64
}

type connectorOutboxUIState struct {
	saving           bool
	cfg              protocol.ConnectorOutboxSettings
	pendingOverrides map[string]connectorPendingOverride
}

type setupUXState struct {
	settingsSearch         *myui.Signal[string]
	searchIdx              *myui.Signal[int]
	highlightSection       string
	highlightTitle         string
	providerChatReady      bool
	updateNotesHighlighted bool
}

// Page owns all desktop Settings UI state, sub-panel caches, and async RPC tasks
// on the MyGo main thread with zero mutexes.
type Page struct {
	Tab              string // one of the 13 settings section IDs
	RemoteURLInput   *myui.Signal[string]
	RemoteTokenInput *myui.Signal[string]
	remote           remoteAccess

	extra  *settingsExtraState
	outbox *connectorOutboxUIState
	ux     *setupUXState
}

var settingsLogoOnce sync.Once

// New constructs a Settings page initialized with defaults.
func New() *Page {
	settingsLogoOnce.Do(func() {
		design.SetProviderLogoResolver(assets.ProviderIconPNG)
		design.SetEngineLogoResolver(assets.EngineLogoPNG)
	})

	profileDraft := state.NewDraftFunc(nil, profileDraftEqual)
	profileDraft.Commit(profileDraftData{AvatarPreset: "user"})

	voiceDraft := state.NewDraft[voiceDraftData](nil)
	ghDraft := state.NewDraftFunc(nil, githubDraftEqual)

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
			tasks:               kitcore.NewTaskGroup(context.Background()),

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
			agentsReloadRev: myui.NewSignal[uint64](0),
			unsavedOpen:     myui.NewSignal(false),
			motionChoice:    "system",

			terminalFontSize:           13,
			fontPickerOpen:             myui.NewSignal(false),
			fontQuery:                  myui.NewSignal(""),
			previewFont:                myui.NewSignal(""),
			settingsReloadRev:          myui.NewSignal[uint64](0),
			settingsStore:              myui.NewStore(protocol.SettingsStatus{}),
			profileDraft:               profileDraft,
			profileDisplayName:         profileDraft.Field(func(d *profileDraftData) *string { return &d.DisplayName }),
			profileTagline:             profileDraft.Field(func(d *profileDraftData) *string { return &d.Tagline }),
			voiceDraft:                 voiceDraft,
			voicePersona:               voiceDraft.Field(func(d *voiceDraftData) *string { return &d.Persona }),
			voiceGreeting:              voiceDraft.Field(func(d *voiceDraftData) *string { return &d.Greeting }),
			voiceActionModel:           voiceDraft.Field(func(d *voiceDraftData) *string { return &d.ActionModel }),
			voiceCatalogReloadRev:      myui.NewSignal[uint64](0),
			voiceProviderSig:           myui.NewSignal("moss"),
			memorySaved:                make(map[protocol.MemorySourceKind]*protocol.MemorySource),
			ghReloadRev:                myui.NewSignal[uint64](0),
			ghDraft:                    ghDraft,
			ghTokenDraft:               ghDraft.Field(func(d *githubDraftData) *string { return &d.Token }),
			ghTokenRemoving:            ghDraft.Field(func(d *githubDraftData) *bool { return &d.Removing }),
			providerReloadRev:          myui.NewSignal[uint64](0),
			providerStore:              myui.NewStore(protocol.ProviderStatus{}),
			providerRevision:           1,
			providerRevSig:             myui.NewSignal[int64](1),
			providerBindings:           make(map[protocol.ProviderScene]protocol.ProviderBinding),
			providerWebSearchOn:        myui.NewSignal(false),
			providerSearchEngine:       protocol.WebSearchEngineAuto,
			providerSearchKeyDraft:     myui.NewSignal(""),
			providerSearchBaseURLDraft: myui.NewSignal(""),
			providerAddOpen:            myui.NewSignal(false),
			providerRemovingKeys:       make(map[string]bool),
			providerDirtySig:           myui.NewSignal(false),
			modelsDirtySig:             myui.NewSignal(false),
			skillsReloadRev:            myui.NewSignal[uint64](0),
			skillsFilter:               string(SkillSourceInstalled),
			skillsSearch:               myui.NewSignal(""),
			skillsDisabled:             make(map[string]bool),
			profileAvatarOpen:          myui.NewSignal(false),
			expandedProviderID:         myui.NewSignal(""),
			expandedMemoryKind:         myui.NewSignal(""),
			modelsAdvancedOpen:         myui.NewSignal(false),
			collapsedDomains:           make(map[string]bool),
			autosaveMsg:                myui.NewSignal(""),
			strFields:                  initStrFields(),
			boolFlags:                  initBoolFlags(),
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
	if pg == nil || pg.extra == nil || pg.extra.tasks == nil {
		return
	}
	_ = pg.extra.tasks.Shutdown(time.Second)
}

func (pg *Page) ensureTasks() *kitcore.TaskGroup {
	return pg.extra.tasks
}

// callRPC executes a compile-time typed protocol.Descriptor[Req, Resp] over s.Bridge.
// In native app mode it runs off-thread on pg.extra.tasks and always delivers onDone on
// the MyGo UI main thread via s.UpdateOnMain so signals and UI state are never written off-thread.
// In headless test mode it executes synchronously for deterministic tester frames.
func (pg *Page) callRPC[Req, Resp any](
	s *state.App,
	name string,
	timeout time.Duration,
	op protocol.Descriptor[Req, Resp],
	req Req,
	onDone func(Resp, error),
) {
	if s == nil || s.Bridge == nil {
		return
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	if !s.IsAppRunning() || !s.HasLiveWindow() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		resp, err := s.Bridge.Call(ctx, op, req)
		cancel()
		if onDone != nil {
			onDone(resp, err)
		}
		return
	}
	pg.extra.tasks.Go("settings-"+name, func(parentCtx context.Context) {
		ctx, cancel := context.WithTimeout(parentCtx, timeout)
		resp, err := s.Bridge.Call(ctx, op, req)
		cancel()
		if onDone != nil {
			s.UpdateOnMain(func() {
				onDone(resp, err)
			})
		}
	})
}

// callRPCVoid executes a compile-time typed void protocol.Descriptor[Req, protocol.NoOutput].
func (pg *Page) callRPCVoid[Req any](
	s *state.App,
	name string,
	timeout time.Duration,
	op protocol.Descriptor[Req, protocol.NoOutput],
	req Req,
	onDone func(error),
) {
	pg.callRPC(s, name, timeout, op, req, func(_ protocol.NoOutput, err error) {
		if onDone != nil {
			onDone(err)
		}
	})
}

func (pg *Page) isConnectorBusy(id string) bool {
	return pg.extra.busyConnector[id]
}

func trackSignals(s *state.App) {
	s.TrackSlices(protocol.SliceMaskOps)
	if s != nil && s.Store != nil {
		if s.Store.Rev != nil {
			_ = s.Store.Rev.Get()
		}
		if s.Store.ConnStatus != nil {
			_ = s.Store.ConnStatus.Get()
		}
	}
}

func isZhLocale(s *state.App) bool { return s == nil || s.Locale != protocol.LocaleEn }

func (pg *Page) cachedQRBitmap(text string) *myui.Bitmap {
	if text == "" {
		return nil
	}
	if pg.extra.qrCacheText == text && pg.extra.qrCacheBmp != nil {
		return pg.extra.qrCacheBmp
	}
	bmp, err := design.EncodeQRBitmap(text, 2, 6)
	if err != nil {
		return nil
	}
	pg.extra.qrCacheText = text
	pg.extra.qrCacheBmp = bmp
	return bmp
}

func (pg *Page) setMcpNotice(s *state.App, err error, okMsg string) {
	if err != nil {
		pg.extra.mcpNotice = "操作失败: " + err.Error()
	} else {
		pg.extra.mcpNotice = okMsg
	}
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

func (pg *Page) ensureProviderDraftSignals(item protocol.Provider) {
	if pg.extra.strFields == nil {
		pg.extra.strFields = make(map[string]*myui.Signal[string])
	}
	if pg.extra.boolFlags == nil {
		pg.extra.boolFlags = make(map[string]*myui.Signal[bool])
	}
	if _, ok := pg.extra.strFields["prov:key:"+item.Id]; !ok {
		pg.extra.strFields["prov:key:"+item.Id] = myui.NewSignal("")
	}
	baseURL := ""
	if item.BaseUrl != nil {
		baseURL = *item.BaseUrl
	}
	if sig, ok := pg.extra.strFields["prov:url:"+item.Id]; !ok {
		pg.extra.strFields["prov:url:"+item.Id] = myui.NewSignal(baseURL)
	} else if !pg.extra.providerDirtySig.Peek() && sig.Peek() != baseURL {
		sig.Set(baseURL)
	}
	if sig, ok := pg.extra.strFields["prov:name:"+item.Id]; !ok {
		pg.extra.strFields["prov:name:"+item.Id] = myui.NewSignal(item.Name)
	} else if !pg.extra.providerDirtySig.Peek() && sig.Peek() != item.Name {
		sig.Set(item.Name)
	}
	if sig, ok := pg.extra.boolFlags["prov:en:"+item.Id]; !ok {
		pg.extra.boolFlags["prov:en:"+item.Id] = myui.NewSignal(item.Enabled)
	} else if !pg.extra.providerDirtySig.Peek() && sig.Peek() != item.Enabled {
		sig.Set(item.Enabled)
	}
}
