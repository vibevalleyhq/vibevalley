package settings

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// UpdateProviderConfig dispatches provider.update with API key/base URL for a provider connection.
func (pg *Page) UpdateProviderConfig(s *shell.Shell, prov ProviderConfig, apiKey string) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	pg.extraMu.Lock()
	upd := pg.buildProviderUpdateLocked()
	if upd.Revision <= 0 {
		upd.Revision = 1
	}
	pg.extraMu.Unlock()

	conn := protocol.ProviderConnectionUpdate{
		Id:      prov.ID,
		Name:    prov.Name,
		Adapter: providerAdapterForID(prov.ID),
		Enabled: true,
		BaseUrl: protocol.SetString(prov.BaseURL),
	}
	if k := strings.TrimSpace(apiKey); k != "" {
		conn.Key = protocol.SetString(k)
	}
	replaced := false
	for i := range upd.Connections {
		if upd.Connections[i].Id == conn.Id {
			upd.Connections[i] = conn
			replaced = true
			break
		}
	}
	if !replaced {
		upd.Connections = append(upd.Connections, conn)
	}
	var retErr error
	shell.RequestServer(s, "provider-update-"+prov.ID, 10*time.Second, protocol.EndpointProviderUpdate, upd, func(ps protocol.ProviderStatus, err error) {
		retErr = err
		pg.mu.Lock()
		pg.SelectedProviderID = prov.ID
		for idx := range pg.ProviderConfigs {
			if pg.ProviderConfigs[idx].ID == prov.ID {
				pg.ProviderConfigs[idx].Configured = err == nil
				if err != nil {
					pg.ProviderConfigs[idx].StatusText = locales.BoardUpdateFailed() + err.Error()
				} else {
					pg.ProviderConfigs[idx].StatusText = prov.Family
				}
			}
		}
		pg.mu.Unlock()
		if err != nil {
			s.NotifyError(prov.Name, err)
		} else {
			pg.markProviderSourceSettings(prov.ID)
			if ps.Revision != 0 || len(ps.Connections) > 0 {
				pg.extraMu.Lock()
				writes := pg.applyProviderStatusLocked(&ps, true)
				pg.extraMu.Unlock()
				flushWrites(writes)
			}
		}
		s.MarkDirty()
	})
	return retErr
}

// VerifyProviderConfig dispatches provider.verify for a provider connection.
func (pg *Page) VerifyProviderConfig(s *shell.Shell, prov ProviderConfig) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	pg.extraMu.Lock()
	rev := pg.extra.providerRevision
	if rev <= 0 {
		rev = 1
	}
	pg.extraMu.Unlock()

	var retErr error
	shell.RequestServer(s, "provider-verify-"+prov.ID, 15*time.Second, protocol.EndpointProviderVerify, protocol.ProviderVerifyRequest{
		Connection: prov.ID,
		Revision:   rev,
	}, func(ps protocol.ProviderStatus, err error) {
		retErr = err
		pg.mu.Lock()
		pg.SelectedProviderID = prov.ID
		for idx := range pg.ProviderConfigs {
			if pg.ProviderConfigs[idx].ID == prov.ID {
				pg.ProviderConfigs[idx].Configured = true
				if err != nil {
					pg.ProviderConfigs[idx].StatusText = locales.ChannelsError() + ": " + err.Error()
				} else {
					pg.ProviderConfigs[idx].StatusText = locales.CommonReady()
				}
			}
		}
		pg.mu.Unlock()
		if err != nil {
			s.NotifyError(prov.Name, err)
		} else {
			pg.markProviderSourceSettings(prov.ID)
			if ps.Revision != 0 || len(ps.Connections) > 0 {
				pg.extraMu.Lock()
				writes := pg.applyProviderStatusLocked(&ps, true)
				pg.extraMu.Unlock()
				flushWrites(writes)
			}
		}
		s.MarkDirty()
	})
	return retErr
}

func (pg *Page) synthesizeFallbackConnections() []protocol.ProviderConnection {
	pg.mu.RLock()
	configs := append([]ProviderConfig(nil), pg.ProviderConfigs...)
	pg.mu.RUnlock()
	out := make([]protocol.ProviderConnection, 0, len(configs))
	for _, cfg := range configs {
		u := cfg.BaseURL
		var key protocol.KeyStatus
		if cfg.Configured {
			src := protocol.KeySourceSettings
			key = protocol.KeyStatus{Source: &src}
		}
		var models []protocol.ProviderModel
		if cfg.Model != "" {
			models = []protocol.ProviderModel{{
				Id:           cfg.Model,
				Owner:        cfg.ID,
				Capabilities: []protocol.ModelCapability{protocol.ModelCapabilityChat},
			}}
		}
		out = append(out, protocol.ProviderConnection{
			Id:      cfg.ID,
			Name:    cfg.Name,
			Adapter: providerAdapterForID(cfg.ID),
			Enabled: cfg.Configured,
			Key:     key,
			BaseUrl: &u,
			Models:  models,
		})
	}
	return out
}

func (pg *Page) ensureProviderStatusLoaded(s *shell.Shell) {
	pg.extraMu.Lock()
	if !pg.extra.providerDraftsSeeded && len(pg.extra.providerConns) == 0 {
		pg.extra.providerDraftsSeeded = true
		pg.extraMu.Unlock()
		fallback := pg.synthesizeFallbackConnections()
		var writes []func()
		pg.extraMu.Lock()
		if len(pg.extra.providerConns) == 0 {
			pg.extra.providerConns = fallback
			for _, c := range fallback {
				writes = append(writes, pg.ensureConnDraftSignalsLocked(c)...)
			}
		}
		pg.extraMu.Unlock()
		flushWrites(writes)
	} else {
		pg.extraMu.Unlock()
	}

	if s == nil || s.Bridge == nil {
		return
	}
	ux := pg.ux
	pg.uxMu.Lock()
	if ux.providerLoaded || ux.providerLoading {
		pg.uxMu.Unlock()
		return
	}
	ux.providerLoading = true
	pg.uxMu.Unlock()

	shell.RequestServer(s, "provider-source-load", 5*time.Second, protocol.EndpointProviderGet, nil, func(ps protocol.ProviderStatus, err error) {
		pg.uxMu.Lock()
		ux.providerLoading = false
		ux.providerLoaded = true
		pg.uxMu.Unlock()
		if err == nil && (ps.Revision != 0 || len(ps.Connections) > 0) {
			pg.extraMu.Lock()
			writes := pg.applyProviderStatusLocked(&ps, false)
			pg.extraMu.Unlock()
			flushWrites(writes)
		}
		s.MarkDirty()
	})
}

func (pg *Page) isProvidersDirtyLocked(reactive bool) bool {
	ex := pg.extra
	dirty := false
	if reactive {
		dirty = ex.providerDirtySig.Get()
	} else {
		dirty = ex.providerDirtySig.Peek()
	}
	for _, rem := range ex.providerRemovingKeys {
		if rem {
			dirty = true
		}
	}
	readStr := func(sig *myui.Signal[string]) string {
		if sig == nil {
			return ""
		}
		if reactive {
			return sig.Get()
		}
		return sig.Peek()
	}
	readBool := func(sig *myui.Signal[bool]) bool {
		if sig == nil {
			return false
		}
		if reactive {
			return sig.Get()
		}
		return sig.Peek()
	}
	for _, c := range ex.providerConns {
		key := strings.TrimSpace(readStr(ex.strFields["prov:key:"+c.Id]))
		url := strings.TrimSpace(readStr(ex.strFields["prov:url:"+c.Id]))
		name := strings.TrimSpace(readStr(ex.strFields["prov:name:"+c.Id]))
		en := readBool(ex.boolFlags["prov:en:"+c.Id])
		savedURL := ""
		if c.BaseUrl != nil {
			savedURL = strings.TrimSpace(*c.BaseUrl)
		}
		if key != "" || url != savedURL || name != strings.TrimSpace(c.Name) || en != c.Enabled {
			dirty = true
		}
	}
	return dirty
}

func (pg *Page) undoProviders(s *shell.Shell) {
	var writes []func()
	pg.extraMu.Lock()
	ex := pg.extra
	ex.providerRemovingKeys = make(map[string]bool)
	ex.providerErr = ""
	ex.providerNotice = ""
	writes = append(writes, func() { ex.providerDirtySig.Set(false) })
	if ex.providerStatus != nil {
		writes = append(writes, pg.applyProviderStatusLocked(ex.providerStatus, true)...)
	} else {
		pg.extraMu.Unlock()
		fb := pg.synthesizeFallbackConnections()
		pg.extraMu.Lock()
		ex.providerConns = fb
		for _, c := range fb {
			writes = append(writes, pg.ensureConnDraftSignalsLocked(c)...)
			sig := ex.strFields["prov:key:"+c.Id]
			writes = append(writes, func() { sig.Set("") })
		}
	}
	pg.extraMu.Unlock()
	flushWrites(writes)
	if s != nil {
		s.MarkDirty()
	}
}

func (pg *Page) saveProviders(s *shell.Shell, onSaved func()) {
	pg.saveProviderDraft(s, "", onSaved)
}

func (pg *Page) saveProviderDraft(s *shell.Shell, enableID string, onSaved func()) {
	pg.extraMu.Lock()
	ex := pg.extra
	upd := pg.buildProviderUpdateLocked()
	for i, c := range upd.Connections {
		if c.Id == enableID {
			upd.Connections[i].Enabled = true
		}
	}
	ex.providerBusy = true
	ex.providerErr = ""
	ex.providerNotice = ""
	pg.extraMu.Unlock()
	if s != nil {
		s.MarkDirty()
	}
	if s == nil || s.Bridge == nil {
		pg.extraMu.Lock()
		ex.providerBusy = false
		pg.extraMu.Unlock()
		ex.providerDirtySig.Set(false)
		if onSaved != nil {
			onSaved()
		}
		return
	}
	shell.RequestServer(s, "provider-save", 10*time.Second, protocol.EndpointProviderUpdate, upd, func(ps protocol.ProviderStatus, err error) {
		var writes []func()
		pg.extraMu.Lock()
		ex.providerBusy = false
		if err != nil {
			ex.providerErr = err.Error()
		} else {
			if ps.Revision != 0 || len(ps.Connections) > 0 {
				writes = pg.applyProviderStatusLocked(&ps, true)
			} else {
				ex.providerRemovingKeys = make(map[string]bool)
				writes = append(writes, func() { ex.providerDirtySig.Set(false) })
				for _, c := range ex.providerConns {
					if sig := ex.strFields["prov:key:"+c.Id]; sig != nil {
						ks := sig
						writes = append(writes, func() { ks.Set("") })
					}
				}
			}
			ex.providerNotice = tr(isZhLocale(s), "Providers saved", "供应商配置已保存")
		}
		pg.extraMu.Unlock()
		flushWrites(writes)
		if err == nil {
			pg.refreshAfterProviderMutation(s)
		}
		s.MarkDirty()
		if err == nil && onSaved != nil {
			onSaved()
		}
	})
}

func (pg *Page) verifyProviderConn(s *shell.Shell, id string) {
	if s == nil || s.Bridge == nil || id == "" {
		return
	}
	pg.extraMu.Lock()
	ex := pg.extra
	rev := ex.providerRevision
	if rev <= 0 {
		rev = 1
	}
	ex.providerVerifyingID = id
	ex.providerFailedID = ""
	ex.providerNotice = ""
	ex.autosaveMsg = ""
	ex.providerErr = ""
	pg.extraMu.Unlock()
	s.MarkDirty()

	shell.RequestServer(s, "provider-verify-"+id, 15*time.Second, protocol.EndpointProviderVerify, protocol.ProviderVerifyRequest{
		Connection: id,
		Revision:   rev,
	}, func(ps protocol.ProviderStatus, err error) {
		var writes []func()
		pg.extraMu.Lock()
		ex.providerVerifyingID = ""
		verified := false
		if err == nil && (ps.Revision != 0 || len(ps.Connections) > 0) {
			writes = pg.applyProviderStatusLocked(&ps, true)
			verified = slices.ContainsFunc(ps.Connections, func(c protocol.ProviderConnection) bool { return c.Id == id && pmConnActive(c) })
		}
		picker := ""
		if !verified {
			ex.providerFailedID = id
		} else {
			ex.providerNotice = locales.SetupLocalValidation()
			if ex.providerReturnID == id {
				picker = ex.providerReturnPicker
				ex.providerReturnPicker = ""
				ex.providerReturnID = ""
			}
		}
		pg.extraMu.Unlock()
		flushWrites(writes)
		if err == nil {
			pg.refreshAfterProviderMutation(s)
		}
		if picker != "" && s.Route == shell.RouteSettings && s.SubRoute == "/providers" {
			pg.fieldSig(picker).Set("")
			pg.flagSig(picker).Set(true)
			pg.requestSelectTab(s, "models")
		}
		s.MarkDirty()
	})
}

func (pg *Page) addProviderConnection(s *shell.Shell, adapter protocol.ProviderConnectionAdapter) {
	pg.extraMu.Lock()
	ex := pg.extra
	baseID := string(adapter)
	id := baseID
	for n := 2; slices.ContainsFunc(ex.providerConns, func(c protocol.ProviderConnection) bool { return c.Id == id }); n++ {
		id = fmt.Sprintf("%s-%d", baseID, n)
	}
	name := ProviderAdapterName(adapter)
	if id != baseID {
		name = fmt.Sprintf("%s (%s)", name, id)
	}
	c := protocol.ProviderConnection{
		Id:      id,
		Name:    name,
		Adapter: adapter,
		Enabled: true,
	}
	ex.providerConns = append(ex.providerConns, c)
	ex.providerFocusID = id
	writes := pg.ensureConnDraftSignalsLocked(c)
	ex.providerNotice = ""
	pg.extraMu.Unlock()
	flushWrites(writes)
	if ex.expandedProviderID != nil {
		ex.expandedProviderID.Set(id)
	}
	ex.providerDirtySig.Set(true)
	if s != nil {
		s.MarkDirty()
	}
}

func (pg *Page) removeProviderConnection(s *shell.Shell, id string) {
	pg.extraMu.Lock()
	ex := pg.extra
	next := make([]protocol.ProviderConnection, 0, len(ex.providerConns))
	for _, c := range ex.providerConns {
		if c.Id != id {
			next = append(next, c)
		}
	}
	ex.providerConns = next
	delete(ex.providerRemovingKeys, id)
	ex.providerNotice = ""
	pg.extraMu.Unlock()
	if ex.expandedProviderID != nil && ex.expandedProviderID.Peek() == id {
		ex.expandedProviderID.Set("")
	}
	pg.saveProviders(s, func() { pg.flashAutosave(s, "") })
}

func (pg *Page) renderProvidersPanel(s *shell.Shell, p design.Palette) {
	zh := isZhLocale(s)

	pg.extraMu.Lock()
	ex := pg.extra
	conns := append([]protocol.ProviderConnection(nil), ex.providerConns...)
	var readiness map[protocol.Feature]protocol.Readiness
	if ex.settingsStatus != nil {
		readiness = ex.settingsStatus.Readiness
	}
	removing := make(map[string]bool, len(ex.providerRemovingKeys))
	maps.Copy(removing, ex.providerRemovingKeys)
	dirty := pg.isProvidersDirtyLocked(false)
	props := ModelProvidersPanelProps{
		Zh:            zh,
		Connections:   conns,
		Readiness:     readiness,
		KeyDrafts:     func(id string) *myui.Signal[string] { return pg.fieldSig("prov:key:" + id) },
		BaseURLDrafts: func(id string) *myui.Signal[string] { return pg.fieldSig("prov:url:" + id) },
		NameDrafts:    func(id string) *myui.Signal[string] { return pg.fieldSig("prov:name:" + id) },
		EnabledDrafts: func(id string) *myui.Signal[bool] { return pg.flagSig("prov:en:" + id) },
		AddOpen:       ex.providerAddOpen,
		ExpandedID:    ex.expandedProviderID,
		RemovingKeys:  removing,
		VerifyingID:   ex.providerVerifyingID,
		FocusID:       ex.providerFocusID,
		FailedID:      ex.providerFailedID,
		Dirty:         dirty,
		Busy:          ex.providerBusy,
		Error:         ex.providerErr,
		Notice:        ex.providerNotice,
		OnAddProvider: func(a protocol.ProviderConnectionAdapter) {
			pg.addProviderConnection(s, a)
		},
		OnAddConnection: func(a protocol.ProviderConnectionAdapter) {
			pg.addProviderConnection(s, a)
		},
		OnRemoveConnection: func(id string) {
			pg.removeProviderConnection(s, id)
		},
		OnRemoveKey: func(id string, rem bool) {
			pg.extraMu.Lock()
			ex.providerRemovingKeys[id] = rem
			pg.extraMu.Unlock()
			ex.providerDirtySig.Set(true)
			s.MarkDirty()
		},
		OnToggleEnabled: func(_ string, _ bool) {
			pg.saveProviders(s, func() { pg.flashAutosave(s, "") })
		},
		OnVerify: func(id string) {
			if pg.isTabDirty("providers") || !pg.flagSig("prov:en:"+id).Peek() {
				pg.saveProviderDraft(s, id, func() { pg.verifyProviderConn(s, id) })
				return
			}
			pg.verifyProviderConn(s, id)
		},
		OnSave: func() { pg.saveProviders(s, func() { pg.flashAutosave(s, "") }) },
		OnUndo: func() { pg.undoProviders(s) },
		OnFix:  func(tab string, _ protocol.Missing) { pg.requestSelectTab(s, tab) },
	}
	ex.providerFocusID = ""
	pg.extraMu.Unlock()

	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(14)).Children(func() {
		pg.RenderNoProviderOnboardingBanner(s, p)
		ModelProvidersPanel(p, props)
	})
}

// --- #005 Provider Config Source Badge & #082 No-Provider Onboarding ---

var providerEnvVars = map[string]string{
	"deepseek": "DEEPSEEK_API_KEY", "minimax": "MINIMAX_API_KEY", "moonshot": "MOONSHOT_API_KEY",
	"openrouter": "OPENROUTER_API_KEY", "qwen": "DASHSCOPE_API_KEY", "zhipu": "ZHIPU_API_KEY",
	"volcengine": "ARK_API_KEY", "openai": "OPENAI_API_KEY", "anthropic": "ANTHROPIC_API_KEY",
	"gemini": "GEMINI_API_KEY", "xai": "XAI_API_KEY",
}

func (pg *Page) markProviderSourceSettings(providerID string) {
	ux := pg.ux
	pg.uxMu.Lock()
	ux.providerSources[providerID] = "settings"
	if providerID != string(protocol.ProviderConnectionAdapterMoss) {
		ux.providerChatReady = true
	}
	pg.uxMu.Unlock()
}

// providerSourceBadge resolves the active config origin for a provider card (#005).
func (pg *Page) providerSourceBadge(s *shell.Shell, prov ProviderConfig) (string, design.TagTone) {
	zh := isZhLocale(s)
	ux := pg.ux
	pg.uxMu.Lock()
	src := ux.providerSources[prov.ID]
	pg.uxMu.Unlock()
	if src == "" {
		if envKey := providerEnvVars[prov.ID]; envKey != "" && strings.TrimSpace(os.Getenv(envKey)) != "" {
			src = "env"
		} else if prov.Configured {
			src = "settings"
		}
	}
	switch src {
	case "settings":
		return design.PickLocale(zh, "来自 settings.json", "From settings.json"), design.TagToneInfo
	case "env":
		return design.PickLocale(zh, "来自环境变量", "From env var"), design.TagToneWait
	default:
		return design.PickLocale(zh, "未配置", "Unconfigured"), design.TagToneNeutral
	}
}

// HasConfiguredAIProvider reports whether at least one AI provider key is configured (#082).
func (pg *Page) HasConfiguredAIProvider(s *shell.Shell) bool {
	if pg == nil {
		return false
	}
	ux := pg.ux
	pg.uxMu.Lock()
	loaded, chatReady := ux.providerLoaded, ux.providerChatReady
	pg.uxMu.Unlock()
	if loaded {
		return chatReady
	}
	if s != nil && s.Bridge != nil {
		return false
	}
	pg.mu.RLock()
	defer pg.mu.RUnlock()
	for _, prov := range pg.ProviderConfigs {
		if prov.Configured {
			return true
		}
		if envKey := providerEnvVars[prov.ID]; envKey != "" && strings.TrimSpace(os.Getenv(envKey)) != "" {
			return true
		}
	}
	return false
}

func (pg *Page) openProviderKey(s *shell.Shell, id, picker string) {
	pg.extraMu.Lock()
	ex := pg.extra
	ex.providerChoosing = false
	ex.providerFocusID = id
	ex.providerReturnPicker = picker
	ex.providerReturnID = id
	pg.extraMu.Unlock()
	ex.expandedProviderID.Set(id)
	pg.mu.Lock()
	pg.Tab = "providers"
	pg.mu.Unlock()
	s.Navigate("/settings/providers")
	s.MarkDirty()
}

// RenderNoProviderOnboardingBanner renders a 1-step setup card when no AI provider is configured (#082).
func (pg *Page) RenderNoProviderOnboardingBanner(s *shell.Shell, p design.Palette) {
	if pg == nil || s == nil {
		return
	}
	myui.Watch(s.OpsSeq.Get, func(_, _ int64) {
		pg.ensureProviderStatusLoaded(s)
	})
	if pg.HasConfiguredAIProvider(s) {
		return
	}
	pg.extraMu.Lock()
	choices := slices.Clone(pg.extra.providerConns)
	choosing := pg.extra.providerChoosing
	pg.extraMu.Unlock()
	zh := isZhLocale(s)
	myui.Column().Label("no-provider-onboarding-banner").
		Style(style.Width(style.Percent(100)), style.Padding(14, 16, 14, 16), style.Gap(10),
			style.Radius(design.DefaultRadii.LG), style.Background(p.WarnSoft), style.BorderWidth(1), style.BorderColor(p.Wheat)).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				design.Icon("key", 14, p.WarnInk)
				design.Text(design.PickLocale(zh, "尚无可用于对话的模型服务", "No chat provider is ready"), design.RoleHeading, p)
			})
			design.Text(design.PickLocale(zh, "选择服务商，填写 API Key 并检查配置。也可以使用本机已安装的 Claude Code 或 Codex。", "Choose a provider and check its API key, or use a locally installed CLI such as Claude Code or Codex."), design.RoleMuted, p)
			myui.Row().Style(style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
				design.ActionButtonWithIcon("key", design.PickLocale(zh, "配置 API Key", "Configure API Key"), design.ButtonPrimary, p).Label("onboarding-go-providers").OnClick(func() {
					if len(choices) == 0 {
						pg.extra.providerAddOpen.Set(true)
						s.Navigate("/settings/providers")
						s.MarkDirty()
						return
					}
					if len(choices) == 1 {
						pg.openProviderKey(s, choices[0].Id, "")
						return
					}
					pg.extraMu.Lock()
					pg.extra.providerChoosing = !choosing
					pg.extraMu.Unlock()
					s.MarkDirty()
				})
				design.ActionButtonWithIcon("terminal", locales.SetupChooseRuntime(), design.ButtonSecondary, p).Label("onboarding-go-runtimes").OnClick(func() { s.Navigate("/runtimes") })
			})
			if choosing {
				myui.Row().Style(style.Width(style.Percent(100)), style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
					design.Text(locales.SetupChooseProvider(), design.RoleBody, p)
					for _, c := range choices {
						design.ActionButton(pmConnTitle(c), design.ButtonSecondary, p).Label("onboarding-provider-" + c.Id).OnClick(func() { pg.openProviderKey(s, c.Id, "") })
					}
				})
			}
		})
}

// providerModelChipLimit caps the discovered-model chips drawn per connection card;
// the remainder is summarised as "+N more".
const providerModelChipLimit = 12

// ModelProvidersPanelProps configures the pure Model Providers settings panel.
//
// Every signal is caller-owned: per-connection drafts are resolved through FieldSource /
// BoolSource keyed by the connection ID, and the panel never allocates signals while rendering.
type ModelProvidersPanelProps struct {
	Zh          bool
	Connections []protocol.ProviderConnection
	Readiness   map[protocol.Feature]protocol.Readiness

	// KeyDrafts, BaseURLDrafts and NameDrafts are keyed by connection ID.
	// EnabledDrafts is the per-connection enable switch (keyed by connection ID).
	KeyDrafts     FieldSource
	BaseURLDrafts FieldSource
	NameDrafts    FieldSource
	EnabledDrafts BoolSource

	// AddOpen expands the adapter picker under the Add Provider button.
	// When nil the picker is always shown.
	AddOpen *myui.Signal[bool]

	// ExpandedID enables compact accordion mode when non-nil: only the connection matching
	// ExpandedID.Get() expands its inline key/URL editor drawer (nil renders all cards open).
	ExpandedID *myui.Signal[string]

	FocusID      string
	FailedID     string
	RemovingKeys map[string]bool // connection ID -> saved key staged for removal
	VerifyingID  string          // connection currently being verified ("" = none)

	Dirty  bool
	Busy   bool
	Error  string
	Notice string

	OnAddProvider      func(adapter protocol.ProviderConnectionAdapter)
	OnAddConnection    func(adapter protocol.ProviderConnectionAdapter)
	OnRemoveConnection func(id string)
	OnRemoveKey        func(id string, removing bool)
	OnToggleEnabled    func(id string, enabled bool)
	OnVerify           func(id string)
	OnSave             func()
	OnUndo             func()
	OnFix              func(tab string, missing protocol.Missing)
}

// ProviderAdapterName returns the human brand name of a provider adapter.
func ProviderAdapterName(a protocol.ProviderConnectionAdapter) string {
	switch a {
	case protocol.ProviderConnectionAdapterDeepSeek:
		return "DeepSeek"
	case protocol.ProviderConnectionAdapterMiniMax:
		return "MiniMax"
	case protocol.ProviderConnectionAdapterMoss:
		return "MOSS"
	case protocol.ProviderConnectionAdapterKimi:
		return "Kimi"
	case protocol.ProviderConnectionAdapterOpenRouter:
		return "OpenRouter"
	case protocol.ProviderConnectionAdapterQwen:
		return "Qwen"
	case protocol.ProviderConnectionAdapterZhipu:
		return "Zhipu"
	case protocol.ProviderConnectionAdapterSiliconFlow:
		return "SiliconFlow"
	case protocol.ProviderConnectionAdapterDoubao:
		return "Doubao"
	case protocol.ProviderConnectionAdapterOpenAi:
		return "OpenAI"
	case protocol.ProviderConnectionAdapterAnthropic:
		return "Anthropic"
	case protocol.ProviderConnectionAdapterGemini:
		return "Gemini"
	case protocol.ProviderConnectionAdapterGrok:
		return "Grok"
	case protocol.ProviderConnectionAdapterCustomOpenAi:
		return "Custom OpenAI"
	default:
		return string(a)
	}
}

func pmCapabilityLabel(c protocol.ModelCapability) string {
	switch c {
	case protocol.ModelCapabilityChat:
		return "chat"
	case protocol.ModelCapabilityAsr:
		return "asr"
	case protocol.ModelCapabilityTts:
		return "tts"
	case protocol.ModelCapabilityRealtime:
		return "realtime"
	case protocol.ModelCapabilityVision:
		return "vision"
	case protocol.ModelCapabilityImage:
		return "image"
	default:
		return string(c)
	}
}

func pmCapabilityTone(c protocol.ModelCapability) design.TagTone {
	switch c {
	case protocol.ModelCapabilityAsr, protocol.ModelCapabilityTts:
		return design.TagToneOk
	case protocol.ModelCapabilityRealtime:
		return design.TagToneWait
	case protocol.ModelCapabilityImage:
		return design.TagToneNeutral
	default:
		return design.TagToneInfo
	}
}

func pmContextWindow(tokens int64) string {
	switch {
	case tokens >= 1_000_000:
		if tokens%1_000_000 == 0 {
			return fmt.Sprintf("%dM", tokens/1_000_000)
		}
		return fmt.Sprintf("%.1fM", float64(tokens)/1_000_000)
	case tokens >= 1_000:
		return fmt.Sprintf("%dk", (tokens+500)/1_000)
	default:
		return strconv.FormatInt(tokens, 10)
	}
}

// pmConnActive reports whether a connection belongs in the "Active" group.
func pmConnActive(c protocol.ProviderConnection) bool {
	return c.Enabled && c.Key.Source != nil && c.Verification != nil && c.Verification.Status == protocol.ProviderVerificationStatusVerified
}

func pmConnTitle(c protocol.ProviderConnection) string {
	if strings.TrimSpace(c.Name) != "" {
		return c.Name
	}
	return ProviderAdapterName(c.Adapter)
}

// pmVerifyTag maps the saved verification state to a concise status tag.
func pmVerifyTag(zh bool, c protocol.ProviderConnection) (string, design.TagTone) {
	switch {
	case c.Key.Source == nil:
		return tr(zh, "Not configured", "未配置"), design.TagToneNeutral
	case c.Verification != nil && c.Verification.Status == protocol.ProviderVerificationStatusVerified:
		if !c.Enabled {
			return locales.CommonDisabled(), design.TagToneNeutral
		}
		return locales.SetupLocalVerified(), design.TagToneOk
	case c.Verification != nil && c.Verification.Status == protocol.ProviderVerificationStatusFailed:
		return tr(zh, "Verification failed", "验证失败"), design.TagToneBad
	case *c.Key.Source == protocol.KeySourceConfig:
		return tr(zh, "From config", "环境变量"), design.TagToneInfo
	default:
		return tr(zh, "Unverified", "待验证"), design.TagToneWait
	}
}

func pmModelSummaryLine(zh bool, c protocol.ProviderConnection) string {
	if len(c.Models) == 0 {
		if c.Key.Source == nil {
			return tr(zh, "Click to configure API key", "点击填入密钥启用")
		}
		return ""
	}
	limit := min(len(c.Models), 3)
	names := make([]string, 0, limit)
	for i := range limit {
		names = append(names, c.Models[i].Id)
	}
	s := strings.Join(names, ", ")
	if len(c.Models) > limit {
		s += "…"
	}
	return s
}

// ModelProvidersPanel renders the Model Providers form: readiness, Active / Idle connection
// groups, the Add Provider picker and the sticky save bar. Root label `settings-providers`.
func ModelProvidersPanel(p design.Palette, props ModelProvidersPanelProps) {
	var active, idle []protocol.ProviderConnection
	perAdapter := map[protocol.ProviderConnectionAdapter]int{}
	firstOfAdapter := map[string]bool{}
	for _, c := range props.Connections {
		perAdapter[c.Adapter]++
		if perAdapter[c.Adapter] == 1 {
			firstOfAdapter[c.Id] = true
		}
		if pmConnActive(c) {
			active = append(active, c)
		} else {
			idle = append(idle, c)
		}
	}

	myui.Column().
		Label("settings-providers").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			ReadinessCard(p, ReadinessCardProps{
				Zh: props.Zh,
				Features: []protocol.Feature{
					protocol.FeatureOrchestrator, protocol.FeatureImage, protocol.FeatureUnderstanding,
					protocol.FeatureSpeech, protocol.FeatureTranscription,
				},
				All:                props.Readiness,
				CollapseSameReason: true,
				SelfTab:            "providers",
				OnFix:              props.OnFix,
			})

			pmAddProvider(p, props)

			card := func(c protocol.ProviderConnection, last bool) {
				pmConnectionCard(p, props, c, last, firstOfAdapter[c.Id], perAdapter[c.Adapter])
			}
			if len(active) > 0 {
				Group(p, locales.SetupLocalVerified(), locales.SetupVerifiedCount(strconv.Itoa(len(active))), func() {
					for i, c := range active {
						card(c, i == len(active)-1)
					}
				})
			}
			if len(idle) > 0 {
				Group(p, locales.SetupUnverified(), tr(props.Zh, "Click any row to add an API key", "点击任意行展开配置"), func() {
					for i, c := range idle {
						card(c, i == len(idle)-1)
					}
				})
			}
			if len(props.Connections) == 0 {
				caption(p, tr(props.Zh, "No provider connections yet — add one above.", "还没有服务商连接，请先在上方添加。"), 13, 400, p.Muted).Label("providers-empty")
			}

			SaveBar(p, SaveBarProps{
				Zh: props.Zh, Dirty: props.Dirty, Busy: props.Busy, Error: props.Error, Notice: props.Notice,
				TestID: "providers", OnSave: props.OnSave, OnUndo: props.OnUndo,
			})
		})
}

// pmAddProvider renders the Add Provider button and its anchored adapter Popover with brand logos.
func pmAddProvider(p design.Palette, props ModelProvidersPanelProps) {
	picker := func() {
		myui.Column().
			Label("provider-add-picker").
			Style(style.Width(style.Percent(100)), style.Gap(2)).
			Children(func() {
				for _, a := range protocol.AllProviderConnectionAdapters {
					adapter := a
					myui.ButtonBase().
						Label("provider-add-"+string(adapter)).
						Style(
							style.Direction(style.Horizontal),
							style.Width(style.Percent(100)),
							style.Height(30),
							style.PaddingX(8),
							style.Gap(8),
							style.Align(style.Center),
							style.Radius(design.DefaultRadii.MD),
							style.Background(style.Transparent),
							style.Hover(style.Background(p.Hover)),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							if props.AddOpen != nil {
								props.AddOpen.Set(false)
							}
							if props.OnAddProvider != nil {
								props.OnAddProvider(adapter)
							}
						}).
						Children(func() {
							design.ProviderLogo(string(adapter), 18, p)
							design.Text(ProviderAdapterName(adapter), design.RoleBody, p, style.SingleLine(true))
						})
				}
			})
	}
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.End)).Children(func() {
			addBtn := design.ActionButtonWithIcon("add", tr(props.Zh, "Add Provider", "新增连接"), design.ButtonSecondary, p).
				Label("provider-add").
				OnClick(func() {
					if props.AddOpen != nil {
						props.AddOpen.Set(!props.AddOpen.Peek())
					}
				})
			if props.AddOpen != nil {
				endPlace := myui.Placement{Side: myui.SideBottom, Align: style.End}
				design.Popover(addBtn, props.AddOpen, design.PopoverOptions{Width: 236, Placement: &endPlace}, picker, p)
			}
		})
		if props.AddOpen == nil {
			picker()
		}
	})
}

// pmConnectionCard renders one connection row (with embedded brand logo and accordion drawer when ExpandedID != nil).
func pmConnectionCard(p design.Palette, props ModelProvidersPanelProps, c protocol.ProviderConnection, last, firstOfAdapter bool, siblings int) {
	id := c.Id
	attrs := []style.Attr{style.Width(style.Percent(100)), style.Gap(0)}
	if !last {
		attrs = append(attrs, style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line))
	}
	verifying := props.VerifyingID == id
	canRemove := siblings > 1 || id != string(c.Adapter)
	accordion := props.ExpandedID != nil
	failed := c.Verification != nil && c.Verification.Status == protocol.ProviderVerificationStatusFailed

	myui.Column().Label("provider-card-" + id).Style(attrs...).Children(func() {
		renderPMConnectionSummaryRow(p, props, c, siblings, accordion)
		if failed || props.FailedID == id {
			renderPMVerifyErrorBanner(p, props, c, failed)
		}
		renderDrawer := func() {
			renderPMConnectionDrawer(p, props, c, failed, verifying, firstOfAdapter, canRemove, accordion)
		}
		if accordion {
			myui.Show(func() bool { return props.ExpandedID.Get() == id || verifying }, renderDrawer)
		} else {
			renderDrawer()
		}
	})
}

func togglePMConnectionExpanded(props ModelProvidersPanelProps, id string) {
	if props.ExpandedID.Peek() == id {
		props.ExpandedID.Set("")
	} else {
		props.ExpandedID.Set(id)
	}
}

func renderPMConnectionSummaryRow(p design.Palette, props ModelProvidersPanelProps, c protocol.ProviderConnection, siblings int, accordion bool) {
	id := c.Id
	statusText, statusTone := pmVerifyTag(props.Zh, c)
	myui.Row().
		Style(
			style.Width(style.Percent(100)),
			style.MinHeight(48),
			style.Padding(10, 16, 10, 16),
			style.Gap(10),
			style.Align(style.Center),
		).
		Children(func() {
			clickHeader := myui.Row().
				Label("provider-summary-"+id).
				Style(style.Grow(1), style.MinWidth(0), style.Gap(10), style.Align(style.Center))
			if accordion {
				clickHeader.Style(style.Cursor(style.CursorPointer)).OnClick(func() {
					togglePMConnectionExpanded(props, id)
				})
			}
			clickHeader.Children(func() {
				renderPMConnectionSummaryMeta(p, props.Zh, c, siblings, statusText, statusTone)
			})
			renderPMEnabledSwitch(p, props, c)
			if accordion {
				renderPMExpandChevron(p, props, id)
			}
		})
}

func renderPMConnectionSummaryMeta(
	p design.Palette,
	zh bool,
	c protocol.ProviderConnection,
	siblings int,
	statusText string,
	statusTone design.TagTone,
) {
	design.ProviderLogo(string(c.Adapter), 22, p)
	nameCol := p.Ink
	if !pmConnActive(c) {
		nameCol = p.Muted
	}
	design.Text(pmConnTitle(c), design.RoleHeading, p, style.TextColor(nameCol), style.SingleLine(true))
	if siblings > 1 || (strings.TrimSpace(c.Name) != "" && c.Name != ProviderAdapterName(c.Adapter)) {
		design.Tag(ProviderAdapterName(c.Adapter), design.TagToneNeutral, p).Label("provider-adapter-" + c.Id)
	}
	design.Tag(statusText, statusTone, p).Label("provider-status-" + c.Id)
	if summary := pmModelSummaryLine(zh, c); summary != "" {
		design.Ellipsis(summary, design.RoleMuted, p, style.FontSize(12), style.Grow(1), style.MinWidth(0))
	} else {
		myui.Box().Style(style.Grow(1))
	}
}

func renderPMEnabledSwitch(p design.Palette, props ModelProvidersPanelProps, c protocol.ProviderConnection) {
	sw := props.EnabledDrafts.Bind(c.Id)
	if sw == nil {
		return
	}
	_ = design.Switch(sw, tr(props.Zh, "Enable "+pmConnTitle(c), "启用 "+pmConnTitle(c)), p).Label("provider-enabled-" + c.Id)
	if props.OnToggleEnabled == nil {
		return
	}
	first := true
	myui.Watch(func() bool { return sw.Get() }, func(val, _ bool) {
		if first {
			first = false
			return
		}
		props.OnToggleEnabled(c.Id, val)
	})
}

func renderPMExpandChevron(p design.Palette, props ModelProvidersPanelProps, id string) {
	myui.Dynamic(func() {
		chev := "chevronDown"
		if props.ExpandedID.Get() == id {
			chev = "chevronUp"
		}
		myui.ButtonBase().
			Style(style.Padding(4), style.Radius(design.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
			OnClick(func() { togglePMConnectionExpanded(props, id) }).
			Children(func() { design.Icon(chev, 12, p.Faint) })
	})
}

func renderPMVerifyErrorBanner(p design.Palette, props ModelProvidersPanelProps, c protocol.ProviderConnection, failed bool) {
	msg := locales.SetupVerifyInterrupted()
	if failed {
		msg = locales.SetupKeySavedFailed()
	}
	myui.Row().
		Label("provider-verify-error-"+c.Id).
		Style(
			style.Width(style.Percent(100)), style.Padding(8, 16, 8, 16), style.Gap(8), style.Align(style.Center),
			style.Background(p.Berry.Alpha(0.1)),
		).
		Children(func() {
			design.Icon("warn", 14, p.Berry)
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
				caption(p, msg, 12, 400, p.Berry)
				if failed && c.Verification.Error != nil {
					design.Ellipsis(*c.Verification.Error, design.RoleCaption, p, style.TextColor(p.Berry), style.Width(style.Percent(100)))
				}
			})
			design.ActionButton(locales.ChatRetry(), design.ButtonSecondary, p).Label("provider-retry-" + c.Id).Disabled(props.Busy || props.VerifyingID != "").OnClick(func() {
				if props.OnVerify != nil {
					props.OnVerify(c.Id)
				}
			})
		})
}

func renderPMConnectionDrawer(
	p design.Palette,
	props ModelProvidersPanelProps,
	c protocol.ProviderConnection,
	failed, verifying, firstOfAdapter, canRemove, accordion bool,
) {
	id := c.Id
	drawerAttrs := []style.Attr{style.Width(style.Percent(100)), style.Gap(0)}
	if accordion {
		drawerAttrs = append(drawerAttrs,
			style.Background(p.Side),
			style.BorderWidth(1, 0, 0, 0),
			style.BorderColor(p.Line),
		)
	}
	myui.Column().Style(drawerAttrs...).Children(func() {
		if sig := props.NameDrafts.Bind(id); sig != nil {
			InputRow(p, tr(props.Zh, "Name", "连接名称"), "", ProviderAdapterName(c.Adapter), "provider-name-"+id, sig, false)
		}
		KeyRow(p, KeyRowProps{
			AutoFocus:   props.FocusID == id,
			Zh:          props.Zh,
			Title:       tr(props.Zh, "API key", "API 密钥"),
			Status:      c.Key,
			Draft:       props.KeyDrafts.Bind(id),
			Placeholder: tr(props.Zh, "Paste a key to replace the saved one", "粘贴新密钥以保存或替换"),
			TestID:      "provider-key-" + id,
			Removing:    props.RemovingKeys[id],
			OnRemove: func(removing bool) {
				if props.OnRemoveKey != nil {
					props.OnRemoveKey(id, removing)
				}
			},
		})
		if sig := props.BaseURLDrafts.Bind(id); sig != nil {
			InputRow(p, tr(props.Zh, "Endpoint", "接口地址"), tr(props.Zh, "Leave empty for the default endpoint.", "留空使用官方默认地址"), "https://", "provider-baseurl-"+id, sig, false)
		}
		renderPMDrawerActions(p, props, c, failed, verifying, firstOfAdapter, canRemove, accordion)
		myui.Box().Style(style.Padding(0, 16, 10, 16)).Children(func() {
			caption(p, locales.SetupLocalValidation(), 12, 400, p.Muted)
		})
		pmModelChips(p, props.Zh, c)
	})
}

func renderPMDrawerActions(
	p design.Palette,
	props ModelProvidersPanelProps,
	c protocol.ProviderConnection,
	failed, verifying, firstOfAdapter, canRemove, accordion bool,
) {
	verifyLabel := pmVerifyButtonLabel(props.Zh, c.Enabled, failed, accordion, verifying)
	btnKind := design.ButtonSecondary
	if accordion {
		btnKind = design.ButtonPrimary
	}
	myui.Row().Style(style.Width(style.Percent(100)), style.Padding(10, 16, 10, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
		if verifying {
			design.Spinner(14, p.Muted)
		}
		design.ActionButton(verifyLabel, btnKind, p).
			Label("provider-verify-" + c.Id).Disabled(props.VerifyingID != "" || props.Busy).
			OnClick(func() {
				if props.OnVerify != nil && !verifying && !props.Busy {
					props.OnVerify(c.Id)
				}
			})
		myui.Box().Style(style.Grow(1))
		if firstOfAdapter {
			design.ActionButtonWithIcon("add", tr(props.Zh, "Add Connection", "同源连接"), design.ButtonGhost, p).
				Label("provider-add-connection-" + string(c.Adapter)).
				OnClick(func() {
					if props.OnAddConnection != nil {
						props.OnAddConnection(c.Adapter)
					}
				})
		}
		if canRemove {
			design.ActionButton(tr(props.Zh, "Remove", "移除"), design.ButtonDanger, p).
				Label("provider-remove-" + c.Id).
				OnClick(func() {
					if props.OnRemoveConnection != nil {
						props.OnRemoveConnection(c.Id)
					}
				})
		}
	})
}

func pmVerifyButtonLabel(zh, enabled, failed, accordion, verifying bool) string {
	if verifying {
		return tr(zh, "Verifying…", "验证中…")
	}
	if !accordion {
		return locales.SettingsVerify()
	}
	if !enabled {
		return locales.SetupEnableAndCheck()
	}
	if failed {
		return locales.SetupVerifyAgain()
	}
	return tr(zh, "Save and verify", "保存并验证")
}

// pmModelChips lists the discovered models of a connection: id, capability tags, context window.
func pmModelChips(p design.Palette, zh bool, c protocol.ProviderConnection) {
	if len(c.Models) == 0 {
		return
	}
	shown := c.Models
	if len(shown) > providerModelChipLimit {
		shown = shown[:providerModelChipLimit]
	}
	myui.Row().
		Label("provider-models-"+c.Id).
		Style(style.Width(style.Percent(100)), style.Padding(0, 16, 12, 16), style.Gap(6), style.Wrap(true)).
		Children(func() {
			for _, m := range shown {
				model := m
				myui.Row().
					Label("provider-model-"+c.Id+"-"+model.Id).
					Style(
						style.Gap(6), style.Align(style.Center), style.PaddingX(8), style.Height(24),
						style.Radius(design.DefaultRadii.MD), style.Background(p.Side),
						style.BorderWidth(1), style.BorderColor(p.Line),
					).
					Children(func() {
						mono(p, model.Id, 11, p.Ink)
						for _, cp := range model.Capabilities {
							design.Tag(pmCapabilityLabel(cp), pmCapabilityTone(cp), p)
						}
						if model.ContextWindow != nil && *model.ContextWindow > 0 {
							caption(p, pmContextWindow(*model.ContextWindow), 11, 400, p.Faint)
						}
					})
			}
			if extra := len(c.Models) - len(shown); extra > 0 {
				caption(p, tr(zh, fmt.Sprintf("+%d more", extra), fmt.Sprintf("另有 %d 个", extra)), 11, 400, p.Faint).Label("provider-models-more-" + c.Id)
			}
		})
}

// pmModelsFor lists the (connection, model) pairs that can serve a scene, honouring the
// scene's required capability and skipping disabled/keyless connections.
func pmModelsFor(conns []protocol.ProviderConnection, scene protocol.ProviderScene) []protocol.ProviderBinding {
	want := scene.RequiredCapability()
	var out []protocol.ProviderBinding
	for _, c := range conns {
		if !pmConnActive(c) {
			continue
		}
		for _, m := range c.Models {
			if slices.Contains(m.Capabilities, want) {
				out = append(out, protocol.ProviderBinding{Connection: c.Id, Model: m.Id})
			}
		}
	}
	return out
}
