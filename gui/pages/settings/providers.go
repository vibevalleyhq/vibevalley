package settings

import (
	"fmt"
	"maps"
	"os"
	"slices"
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
	shell.CallRPCAsync(s, "provider-update-"+prov.ID, 10*time.Second, protocol.EndpointProviderUpdate, upd, func(ps protocol.ProviderStatus, err error) {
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
		s.Bump()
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
	shell.CallRPCAsync(s, "provider-verify-"+prov.ID, 15*time.Second, protocol.EndpointProviderVerify, protocol.ProviderVerifyRequest{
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
		s.Bump()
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

	shell.CallRPCAsync(s, "provider-source-load", 5*time.Second, protocol.EndpointProviderGet, nil, func(ps protocol.ProviderStatus, err error) {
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
		s.Bump()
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
		s.Bump()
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
		s.Bump()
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
	shell.CallRPCAsync(s, "provider-save", 10*time.Second, protocol.EndpointProviderUpdate, upd, func(ps protocol.ProviderStatus, err error) {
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
		s.Bump()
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
	s.Bump()

	shell.CallRPCAsync(s, "provider-verify-"+id, 15*time.Second, protocol.EndpointProviderVerify, protocol.ProviderVerifyRequest{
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
		s.Bump()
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
		s.Bump()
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
	pg.ensureProviderStatusLoaded(s)
	pg.ensureSettingsStatusLoaded(s)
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
			s.Bump()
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
	s.Bump()
}

// RenderNoProviderOnboardingBanner renders a 1-step setup card when no AI provider is configured (#082).
func (pg *Page) RenderNoProviderOnboardingBanner(s *shell.Shell, p design.Palette) {
	if pg == nil || s == nil {
		return
	}
	pg.ensureProviderStatusLoaded(s)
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
						s.Bump()
						return
					}
					if len(choices) == 1 {
						pg.openProviderKey(s, choices[0].Id, "")
						return
					}
					pg.extraMu.Lock()
					pg.extra.providerChoosing = !choosing
					pg.extraMu.Unlock()
					s.Bump()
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
