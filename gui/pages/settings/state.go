// Package settings implements the desktop Settings page (general, appearance,
// 13 AI providers, remote pairing, updates, connectors/outbox, GitHub, and MCP).
// All UI state lives on the MyGo main thread using Solid-2 Stores, Signals, Memos,
// and state.Draft[T] with zero mutexes.
package settings

import (
	"context"
	"maps"
	"slices"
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

type memorySourceDraft struct {
	URL        string
	User       string
	Key        string
	Enabled    bool
	Read       bool
	Write      bool
	Everything bool
	RemoveKey  bool
}

func defaultMemorySourceDraft() memorySourceDraft {
	return memorySourceDraft{Read: true, Write: true}
}

func memorySourceDraftEqual(a, b memorySourceDraft) bool {
	return strings.TrimSpace(a.URL) == strings.TrimSpace(b.URL) &&
		strings.TrimSpace(a.User) == strings.TrimSpace(b.User) &&
		strings.TrimSpace(a.Key) == strings.TrimSpace(b.Key) &&
		a.Enabled == b.Enabled &&
		a.Read == b.Read &&
		a.Write == b.Write &&
		a.Everything == b.Everything &&
		a.RemoveKey == b.RemoveKey
}

type memoryDraftData struct {
	Nowledge memorySourceDraft
	Everos   memorySourceDraft
}

func defaultMemoryDraftData() memoryDraftData {
	return memoryDraftData{
		Nowledge: defaultMemorySourceDraft(),
		Everos:   defaultMemorySourceDraft(),
	}
}

func memoryDraftEqual(a, b memoryDraftData) bool {
	return memorySourceDraftEqual(a.Nowledge, b.Nowledge) && memorySourceDraftEqual(a.Everos, b.Everos)
}

func (d *memoryDraftData) sourcePtr(kind protocol.MemorySourceKind) *memorySourceDraft {
	if kind == protocol.MemorySourceKindEveros {
		return &d.Everos
	}
	return &d.Nowledge
}

func memoryDraftFromSources(sources []protocol.MemorySource) memoryDraftData {
	d := defaultMemoryDraftData()
	for i := range sources {
		src := sources[i]
		dst := d.sourcePtr(src.Kind)
		dst.URL = src.Url
		if src.User != nil {
			dst.User = *src.User
		}
		dst.Enabled = src.Enabled
		dst.Read = src.Read
		dst.Write = src.Write
		dst.Everything = src.Everything
	}
	return d
}

type modelsDraftData struct {
	Bindings     map[protocol.ProviderScene]protocol.ProviderBinding
	Policies     []protocol.ProviderScenePolicy
	WebSearchOn  bool
	SearchEngine protocol.WebSearchEngine
	SearchKey    string
	RemovingKey  bool
	SearchURL    string
}

func defaultModelsDraftData() modelsDraftData {
	return modelsDraftData{
		Bindings:     make(map[protocol.ProviderScene]protocol.ProviderBinding),
		SearchEngine: protocol.WebSearchEngineAuto,
	}
}

func modelsDraftFromStatus(ps protocol.ProviderStatus) modelsDraftData {
	wsOn := false
	for _, pol := range ps.ScenePolicies {
		if pol.Scene == protocol.ProviderSceneOrchestrator && pol.WebSearch != nil {
			wsOn = *pol.WebSearch
		}
	}
	engine := protocol.WebSearchEngineAuto
	baseURL := ""
	if ps.WebSearch != nil {
		if ps.WebSearch.Engine != "" {
			engine = ps.WebSearch.Engine
		}
		if ps.WebSearch.BaseUrl != nil {
			baseURL = *ps.WebSearch.BaseUrl
		}
	}
	return modelsDraftData{
		Bindings:     BindingsFromStatus(ps),
		Policies:     cloneScenePolicies(ps.ScenePolicies),
		WebSearchOn:  wsOn,
		SearchEngine: engine,
		SearchURL:    baseURL,
	}
}

func scenePoliciesEqual(a, b []protocol.ProviderScenePolicy) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Scene != b[i].Scene {
			return false
		}
		if !slices.Equal(a[i].Fallbacks, b[i].Fallbacks) {
			return false
		}
		aw := a[i].WebSearch != nil && *a[i].WebSearch
		bw := b[i].WebSearch != nil && *b[i].WebSearch
		if (a[i].WebSearch != nil) != (b[i].WebSearch != nil) || aw != bw {
			return false
		}
	}
	return true
}

func modelsDraftEqual(a, b modelsDraftData) bool {
	return maps.Equal(a.Bindings, b.Bindings) &&
		scenePoliciesEqual(a.Policies, b.Policies) &&
		a.WebSearchOn == b.WebSearchOn &&
		a.SearchEngine == b.SearchEngine &&
		strings.TrimSpace(a.SearchKey) == strings.TrimSpace(b.SearchKey) &&
		a.RemovingKey == b.RemovingKey &&
		strings.TrimSpace(a.SearchURL) == strings.TrimSpace(b.SearchURL)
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

	mcpReloadRev       *myui.Signal[uint64]
	mcpSelectedHost    *myui.Signal[protocol.McpHostId]
	mcpActiveAsync     *myui.Async[mcpAsyncData]
	mcpRepoPath        *myui.Signal[string]
	mcpSnippetHost     protocol.McpHostId
	mcpFormOpen        bool
	mcpServerName      *myui.Signal[string]
	mcpServerTransport protocol.McpServerTransportKind
	mcpServerCommand   *myui.Signal[string]
	mcpServerArgs      *myui.Signal[string]
	mcpServerURL       *myui.Signal[string]

	startupLanding      string
	islandEnabled       *myui.Signal[bool]
	islandTriggerMode   string
	islandCompactStyle  string
	islandHidePaths     *myui.Signal[bool]
	islandSynced        bool
	islandAgentPolicies map[string]IslandAgentPolicy
	agentsReloadRev     *myui.Signal[uint64]

	// Appearance (device-local preferences).
	motionChoice     string // "on" | "off" | "system"
	monoFont         string
	terminalFontSize int
	fontPickerOpen   *myui.Signal[bool]
	fontQuery        *myui.Signal[string]
	previewFont      *myui.Signal[string]

	// Shared SettingsStatus (setting.get) backed by native myui.NewAsync + Solid-2 Store.
	settingsReloadRev *myui.Signal[uint64]
	settingsStore     *myui.Store[protocol.SettingsStatus]
	settingsHasData   bool

	// Profile drafts & state powered by Go 1.27 state.Draft[profileDraftData].
	profileDraft       *state.Draft[profileDraftData]
	profileDisplayName *myui.Signal[string]
	profileTagline     *myui.Signal[string]
	profileAvatarPNG   []byte
	profileUploading   bool

	// Voice drafts & state powered by Go 1.27 state.Draft[voiceDraftData].
	voiceDraft            *state.Draft[voiceDraftData]
	voicePersona          *myui.Signal[string]
	voiceGreeting         *myui.Signal[string]
	voiceActionModel      *myui.Signal[string]
	voiceCallBusy         bool
	voiceMoss             MossVerifyState
	voiceCatalogReloadRev *myui.Signal[uint64]

	// Memory drafts & state powered by Go 1.27 state.Draft[memoryDraftData].
	memoryDraft *state.Draft[memoryDraftData]

	// GitHub state powered by native myui.NewAsync + state.Draft[githubDraftData].
	ghReloadRev     *myui.Signal[uint64]
	ghRefreshing    bool
	ghDraft         *state.Draft[githubDraftData]
	ghTokenDraft    *myui.Signal[string]
	ghTokenRemoving *myui.Signal[bool]

	// Full ProviderStatus & Models Policy state backed by native myui.NewAsync + Solid-2 Store.
	providerReloadRev          *myui.Signal[uint64]
	shellProvidersAsync        *myui.Async[protocol.ProviderStatus]
	providerStore              *myui.Store[protocol.ProviderStatus]
	modelsDraft                *state.Draft[modelsDraftData]
	providerWebSearchOn        *myui.Signal[bool]
	providerSearchKeyDraft     *myui.Signal[string]
	providerSearchBaseURLDraft *myui.Signal[string]
	providerAdded              []protocol.Provider
	providerRemovedIDs         map[string]bool
	providerAddOpen            *myui.Signal[bool]
	providerRemovingKeys       map[string]bool
	providerModelsEdited       map[string][]protocol.ProviderModel
	providerVerifyingID        string
	providerChoosing           *myui.Signal[bool]
	providerFocusID            string
	providerReturnPicker       string
	providerReturnID           string
	pendingModelsPicker        string
	providerFailedID           string
	modelsUndoScene            protocol.ProviderScene
	modelsUndoBinding          protocol.ProviderBinding
	providerBusy               bool
	providerErr                string
	providerNotice             string

	// Skills catalog state backed by native myui.NewAsync.
	skillsReloadRev  *myui.Signal[uint64]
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
	updateNotesHighlighted bool
}

// Page owns all desktop Settings UI state, sub-panel caches, and async RPC tasks
// on the MyGo main thread with zero mutexes.
type Page struct {
	RemoteURLInput   *myui.Signal[string]
	RemoteTokenInput *myui.Signal[string]
	remote           remoteAccess
	rev              *myui.Signal[uint64]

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

	memoryDraft := state.NewDraftFunc(nil, memoryDraftEqual)
	memoryDraft.Commit(defaultMemoryDraftData())

	modelsDraft := state.NewDraftFunc(nil, modelsDraftEqual)
	modelsDraft.Commit(defaultModelsDraftData())

	return &Page{
		RemoteURLInput:   myui.NewSignal("http://127.0.0.1:4193"),
		RemoteTokenInput: myui.NewSignal(""),
		rev:              myui.NewSignal[uint64](1),
		extra: &settingsExtraState{
			bots: map[protocol.ConnectorID]botInputs{
				protocol.ConnectorIDFeishu: newBotInputs(),
				protocol.ConnectorIDQq:     newBotInputs(),
			},
			connectorVerifyCode: myui.NewSignal(""),
			connectorChannelID:  myui.NewSignal("general"),
			tasks:               kitcore.NewTaskGroup(context.Background()),

			busyConnector:      make(map[string]bool),
			mcpReloadRev:       myui.NewSignal[uint64](0),
			mcpSelectedHost:    myui.NewSignal(protocol.McpHostIdClaude),
			mcpRepoPath:        myui.NewSignal(""),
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
			islandAgentPolicies: map[string]IslandAgentPolicy{
				"O-01": {Visibility: "normal", RingTone: "auto", ShowRuntimeBadge: true},
				"W-01": {Visibility: "normal", RingTone: "auto", ShowRuntimeBadge: true},
				"W-02": {Visibility: "normal", RingTone: "auto", ShowRuntimeBadge: true},
			},
			agentsReloadRev: myui.NewSignal[uint64](0),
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
			memoryDraft:                memoryDraft,
			ghReloadRev:                myui.NewSignal[uint64](0),
			ghDraft:                    ghDraft,
			ghTokenDraft:               ghDraft.Field(func(d *githubDraftData) *string { return &d.Token }),
			ghTokenRemoving:            ghDraft.Field(func(d *githubDraftData) *bool { return &d.Removing }),
			providerReloadRev:          myui.NewSignal[uint64](0),
			providerStore:              myui.NewStore(protocol.ProviderStatus{}),
			modelsDraft:                modelsDraft,
			providerWebSearchOn:        modelsDraft.Field(func(d *modelsDraftData) *bool { return &d.WebSearchOn }),
			providerSearchKeyDraft:     modelsDraft.Field(func(d *modelsDraftData) *string { return &d.SearchKey }),
			providerSearchBaseURLDraft: modelsDraft.Field(func(d *modelsDraftData) *string { return &d.SearchURL }),
			providerRemovedIDs:         make(map[string]bool),
			providerAddOpen:            myui.NewSignal(false),
			providerRemovingKeys:       make(map[string]bool),
			providerModelsEdited:       make(map[string][]protocol.ProviderModel),
			providerChoosing:           myui.NewSignal(false),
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
			strFields:                  initStrFields(memoryDraft),
			boolFlags:                  initBoolFlags(memoryDraft),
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

// bump increments only the Settings page-local revision signal without touching global shell revisions.
func (pg *Page) bump(s *state.App) {
	if pg == nil {
		return
	}
	if s != nil {
		s.BumpLocal(pg.rev)
		return
	}
	bumpRev(pg.rev)
}

func (pg *Page) isConnectorBusy(id string) bool {
	return pg.extra.busyConnector[id]
}

func (pg *Page) trackSignals(s *state.App) {
	if pg != nil {
		state.TrackLocal(pg.rev)
	}
	s.TrackSlices(protocol.SliceMaskOps)
	if s != nil && s.Store != nil {
		if s.Store.ConnStatus != nil {
			_ = s.Store.ConnStatus.Get()
		}
		if s.Store.Locale != nil {
			_ = s.Store.Locale.Get()
		}
		if s.Store.Dark != nil {
			_ = s.Store.Dark.Get()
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
	pg.bump(s)
}

func defaultIslandAgents() []IslandAgent {
	return []IslandAgent{
		{ID: "O-01", Name: "全能主助手", Code: "O-01", Role: "orchestrator"},
		{ID: "W-01", Name: "Claude Code", Code: "W-01", Role: "backend"},
		{ID: "W-02", Name: "Codex", Code: "W-02", Role: "fullstack"},
	}
}

func initStrFields(memoryDraft *state.Draft[memoryDraftData]) map[string]*myui.Signal[string] {
	m := make(map[string]*myui.Signal[string], 48)
	for _, k := range protocol.AllMemorySourceKinds {
		kind := k
		m[MemorySourceKey(kind, "url")] = memoryDraft.Field(func(d *memoryDraftData) *string { return &d.sourcePtr(kind).URL })
		m[MemorySourceKey(kind, "user")] = memoryDraft.Field(func(d *memoryDraftData) *string { return &d.sourcePtr(kind).User })
		m[MemorySourceKey(kind, "key")] = memoryDraft.Field(func(d *memoryDraftData) *string { return &d.sourcePtr(kind).Key })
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

func initBoolFlags(memoryDraft *state.Draft[memoryDraftData]) map[string]*myui.Signal[bool] {
	m := make(map[string]*myui.Signal[bool], 36)
	for _, k := range protocol.AllMemorySourceKinds {
		kind := k
		m[MemorySourceKey(kind, "enabled")] = memoryDraft.Field(func(d *memoryDraftData) *bool { return &d.sourcePtr(kind).Enabled })
		m[MemorySourceKey(kind, "read")] = memoryDraft.Field(func(d *memoryDraftData) *bool { return &d.sourcePtr(kind).Read })
		m[MemorySourceKey(kind, "write")] = memoryDraft.Field(func(d *memoryDraftData) *bool { return &d.sourcePtr(kind).Write })
		m[MemorySourceKey(kind, "everything")] = memoryDraft.Field(func(d *memoryDraftData) *bool { return &d.sourcePtr(kind).Everything })
		m[MemorySourceKey(kind, "open")] = myui.NewSignal(false)
		m[MemorySourceKey(kind, "removeKey")] = memoryDraft.Field(func(d *memoryDraftData) *bool { return &d.sourcePtr(kind).RemoveKey })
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

func (pg *Page) ensureProviderDraftSignals(item protocol.Provider, force bool) {
	if pg.extra.strFields == nil {
		pg.extra.strFields = make(map[string]*myui.Signal[string])
	}
	if pg.extra.boolFlags == nil {
		pg.extra.boolFlags = make(map[string]*myui.Signal[bool])
	}
	if _, ok := pg.extra.strFields["prov:key:"+item.Id]; !ok {
		pg.extra.strFields["prov:key:"+item.Id] = myui.NewSignal("")
	} else if force {
		pg.extra.strFields["prov:key:"+item.Id].Set("")
	}
	baseURL := ""
	if item.BaseUrl != nil {
		baseURL = *item.BaseUrl
	}
	if sig, ok := pg.extra.strFields["prov:url:"+item.Id]; !ok {
		pg.extra.strFields["prov:url:"+item.Id] = myui.NewSignal(baseURL)
	} else if force && sig.Peek() != baseURL {
		sig.Set(baseURL)
	}
	if sig, ok := pg.extra.strFields["prov:name:"+item.Id]; !ok {
		pg.extra.strFields["prov:name:"+item.Id] = myui.NewSignal(item.Name)
	} else if force && sig.Peek() != item.Name {
		sig.Set(item.Name)
	}
	if sig, ok := pg.extra.boolFlags["prov:en:"+item.Id]; !ok {
		pg.extra.boolFlags["prov:en:"+item.Id] = myui.NewSignal(item.Enabled)
	} else if force && sig.Peek() != item.Enabled {
		sig.Set(item.Enabled)
	}
}
