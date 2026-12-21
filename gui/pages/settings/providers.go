package settings

import (
	"fmt"
	"maps"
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

// SaveProviders dispatches provider.update with the current provider draft state.
func (pg *Page) SaveProviders(s *shell.Shell) { pg.saveProviders(s, nil) }

// VerifyProvider dispatches provider.verify for the named provider ID.
func (pg *Page) VerifyProvider(s *shell.Shell, id string) { pg.verifyProvider(s, id) }

func (pg *Page) ensureProviderStatusLoaded(s *shell.Shell) {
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
		if err == nil && (ps.Revision != 0 || len(ps.Providers) > 0) {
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
	for _, item := range ex.providers {
		key := strings.TrimSpace(readStr(ex.strFields["prov:key:"+item.Id]))
		url := strings.TrimSpace(readStr(ex.strFields["prov:url:"+item.Id]))
		name := strings.TrimSpace(readStr(ex.strFields["prov:name:"+item.Id]))
		en := readBool(ex.boolFlags["prov:en:"+item.Id])
		savedURL := ""
		if item.BaseUrl != nil {
			savedURL = strings.TrimSpace(*item.BaseUrl)
		}
		if key != "" || url != savedURL || name != strings.TrimSpace(item.Name) || en != item.Enabled {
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
		ex.providers = nil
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
	for i, item := range upd.Providers {
		if item.Id == enableID {
			upd.Providers[i].Enabled = true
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
			if ps.Revision != 0 || len(ps.Providers) > 0 {
				writes = pg.applyProviderStatusLocked(&ps, true)
			} else {
				ex.providerRemovingKeys = make(map[string]bool)
				writes = append(writes, func() { ex.providerDirtySig.Set(false) })
				for _, item := range ex.providers {
					if sig := ex.strFields["prov:key:"+item.Id]; sig != nil {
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

func (pg *Page) verifyProvider(s *shell.Shell, id string) {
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
		Provider: id,
		Revision: rev,
	}, func(ps protocol.ProviderStatus, err error) {
		var writes []func()
		pg.extraMu.Lock()
		ex.providerVerifyingID = ""
		verified := false
		if err == nil && (ps.Revision != 0 || len(ps.Providers) > 0) {
			writes = pg.applyProviderStatusLocked(&ps, true)
			verified = slices.ContainsFunc(ps.Providers, func(item protocol.Provider) bool { return item.Id == id && pmProviderActive(item) })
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

func (pg *Page) addProvider(s *shell.Shell, kind protocol.ProviderKind) {
	pg.extraMu.Lock()
	ex := pg.extra
	baseID := string(kind)
	id := baseID
	for n := 2; slices.ContainsFunc(ex.providers, func(item protocol.Provider) bool { return item.Id == id }); n++ {
		id = fmt.Sprintf("%s-%d", baseID, n)
	}
	name := ProviderKindName(kind)
	if id != baseID {
		name = fmt.Sprintf("%s (%s)", name, id)
	}
	item := protocol.Provider{
		Id:      id,
		Name:    name,
		Kind:    kind,
		Enabled: true,
	}
	ex.providers = append(ex.providers, item)
	ex.providerFocusID = id
	writes := pg.ensureProviderDraftSignalsLocked(item)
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

func (pg *Page) mutateProviderModels(s *shell.Shell, providerID string, fn func([]protocol.ProviderModel) ([]protocol.ProviderModel, bool)) {
	if providerID == "" {
		return
	}
	changed := false
	pg.extraMu.Lock()
	ex := pg.extra
	for i := range ex.providers {
		if ex.providers[i].Id != providerID {
			continue
		}
		if next, ok := fn(ex.providers[i].Models); ok {
			ex.providers[i].Models = next
			if ex.providerModelsEdited == nil {
				ex.providerModelsEdited = make(map[string]bool)
			}
			ex.providerModelsEdited[providerID] = true
			changed = true
		}
		break
	}
	pg.extraMu.Unlock()
	if changed {
		pg.saveProviders(s, func() { pg.flashAutosave(s, "") })
	}
}

func (pg *Page) addProviderModel(s *shell.Shell, providerID, modelID string) {
	mid := strings.TrimSpace(modelID)
	if mid == "" {
		return
	}
	pg.mutateProviderModels(s, providerID, func(models []protocol.ProviderModel) ([]protocol.ProviderModel, bool) {
		if slices.ContainsFunc(models, func(m protocol.ProviderModel) bool { return strings.EqualFold(strings.TrimSpace(m.Id), mid) }) {
			return models, false
		}
		return append(models, protocol.ProviderModel{
			Id:           mid,
			Owner:        "custom",
			Capabilities: []protocol.ModelCapability{protocol.ModelCapabilityChat},
		}), true
	})
}

func (pg *Page) removeProviderModel(s *shell.Shell, providerID, modelID string) {
	mid := strings.TrimSpace(modelID)
	if mid == "" {
		return
	}
	pg.mutateProviderModels(s, providerID, func(models []protocol.ProviderModel) ([]protocol.ProviderModel, bool) {
		next := slices.DeleteFunc(slices.Clone(models), func(m protocol.ProviderModel) bool { return m.Id == mid })
		return next, len(next) != len(models)
	})
}

func (pg *Page) removeProvider(s *shell.Shell, id string) {
	pg.extraMu.Lock()
	ex := pg.extra
	ex.providers = slices.DeleteFunc(ex.providers, func(item protocol.Provider) bool { return item.Id == id })
	delete(ex.providerRemovingKeys, id)
	delete(ex.providerModelsEdited, id)
	for sc, b := range ex.providerBindings {
		if b.Provider == id {
			delete(ex.providerBindings, sc)
		}
	}
	for i := range ex.providerPolicies {
		ex.providerPolicies[i].Fallbacks = slices.DeleteFunc(ex.providerPolicies[i].Fallbacks, func(fb protocol.ProviderBinding) bool {
			return fb.Provider == id
		})
	}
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
	providers := append([]protocol.Provider(nil), ex.providers...)
	var readiness map[protocol.Feature]protocol.Readiness
	if ex.settingsStatus != nil {
		readiness = ex.settingsStatus.Readiness
	}
	removing := make(map[string]bool, len(ex.providerRemovingKeys))
	maps.Copy(removing, ex.providerRemovingKeys)
	dirty := pg.isProvidersDirtyLocked(false)
	props := ModelProvidersPanelProps{
		Zh:                zh,
		Providers:         providers,
		Readiness:         readiness,
		KeyDrafts:         func(id string) *myui.Signal[string] { return pg.fieldSig("prov:key:" + id) },
		BaseURLDrafts:     func(id string) *myui.Signal[string] { return pg.fieldSig("prov:url:" + id) },
		NameDrafts:        func(id string) *myui.Signal[string] { return pg.fieldSig("prov:name:" + id) },
		CustomModelDrafts: func(id string) *myui.Signal[string] { return pg.fieldSig("prov:addmodel:" + id) },
		EnabledDrafts:     func(id string) *myui.Signal[bool] { return pg.flagSig("prov:en:" + id) },
		AddOpen:           ex.providerAddOpen,
		ExpandedID:        ex.expandedProviderID,
		RemovingKeys:      removing,
		VerifyingID:       ex.providerVerifyingID,
		FocusID:           ex.providerFocusID,
		FailedID:          ex.providerFailedID,
		Dirty:             dirty,
		Busy:              ex.providerBusy,
		Error:             ex.providerErr,
		Notice:            ex.providerNotice,
		OnAddProvider: func(k protocol.ProviderKind) {
			pg.addProvider(s, k)
		},
		OnRemoveProvider: func(id string) {
			pg.removeProvider(s, id)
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
		OnAddModel: func(id, modelID string) {
			pg.addProviderModel(s, id, modelID)
		},
		OnRemoveModel: func(id, modelID string) {
			pg.removeProviderModel(s, id, modelID)
		},
		OnVerify: func(id string) {
			if pg.isTabDirty("providers") || !pg.flagSig("prov:en:"+id).Peek() {
				pg.saveProviderDraft(s, id, func() { pg.verifyProvider(s, id) })
				return
			}
			pg.verifyProvider(s, id)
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

// HasConfiguredAIProvider reports whether at least one verified chat AI provider is ready (#082).
func (pg *Page) HasConfiguredAIProvider(_ *shell.Shell) bool {
	if pg == nil {
		return false
	}
	pg.uxMu.Lock()
	ready := pg.ux.providerLoaded && pg.ux.providerChatReady
	pg.uxMu.Unlock()
	return ready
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
	myui.Watch(s.OpsSeq.Get, func(_, _ int64) {
		pg.ensureProviderStatusLoaded(s)
	})
	if pg.HasConfiguredAIProvider(s) {
		return
	}
	pg.extraMu.Lock()
	choices := slices.Clone(pg.extra.providers)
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
					for _, item := range choices {
						design.ActionButton(pmProviderTitle(item), design.ButtonSecondary, p).Label("onboarding-provider-" + item.Id).OnClick(func() { pg.openProviderKey(s, item.Id, "") })
					}
				})
			}
		})
}
