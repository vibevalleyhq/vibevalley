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
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func hasProviderStatus(ps protocol.ProviderStatus) bool {
	return ps.Revision != 0 || len(ps.Providers) > 0
}

func (pg *Page) effectiveProviders(reactive bool) []protocol.Provider {
	ex := pg.extra
	var ps protocol.ProviderStatus
	if reactive {
		ps = ex.providerStore.Get()
	} else {
		ps = ex.providerStore.Peek()
	}
	out := make([]protocol.Provider, 0, len(ps.Providers)+len(ex.providerAdded))
	for _, item := range ps.Providers {
		if ex.providerRemovedIDs[item.Id] {
			continue
		}
		if edited, ok := ex.providerModelsEdited[item.Id]; ok {
			item.Models = append([]protocol.ProviderModel(nil), edited...)
		}
		out = append(out, item)
	}
	for _, item := range ex.providerAdded {
		if ex.providerRemovedIDs[item.Id] {
			continue
		}
		if edited, ok := ex.providerModelsEdited[item.Id]; ok {
			item.Models = append([]protocol.ProviderModel(nil), edited...)
		}
		out = append(out, item)
	}
	return out
}

func (pg *Page) clearProviderLocalEdits() {
	ex := pg.extra
	ex.providerAdded = nil
	ex.providerRemovedIDs = make(map[string]bool)
	ex.providerRemovingKeys = make(map[string]bool)
	ex.providerModelsEdited = make(map[string][]protocol.ProviderModel)
}

// SaveProviders dispatches provider.update with the current provider draft state.
func (pg *Page) SaveProviders(s *state.App) { pg.saveProviders(s, nil) }

// VerifyProvider dispatches provider.verify for the named provider ID.
func (pg *Page) VerifyProvider(s *state.App, id string) { pg.verifyProvider(s, id) }

func (pg *Page) isProvidersDirty(reactive bool) bool {
	ex := pg.extra
	if reactive {
		state.TrackLocal(pg.rev)
	}
	dirty := len(ex.providerAdded) > 0 || len(ex.providerRemovedIDs) > 0 || len(ex.providerModelsEdited) > 0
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
	for _, item := range pg.effectiveProviders(reactive) {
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

func (pg *Page) undoProviders(s *state.App) {
	ex := pg.extra
	pg.clearProviderLocalEdits()
	ex.providerErr = ""
	ex.providerNotice = ""
	ps := ex.providerStore.Peek()
	if hasProviderStatus(ps) {
		pg.applyProviderStatus(&ps, true)
	}
	pg.bump(s)
}

func (pg *Page) saveProviders(s *state.App, onSaved func()) {
	pg.saveProviderDraft(s, "", onSaved)
}

func (pg *Page) saveProviderDraft(s *state.App, enableID string, onSaved func()) {
	ex := pg.extra
	upd := pg.buildProviderUpdate()
	for i, item := range upd.Providers {
		if item.Id == enableID {
			upd.Providers[i].Enabled = true
		}
	}
	ex.providerBusy = true
	ex.providerErr = ""
	ex.providerNotice = ""
	pg.bump(s)
	if s == nil || s.Bridge == nil {
		ex.providerBusy = false
		pg.clearProviderLocalEdits()
		if onSaved != nil {
			onSaved()
		}
		return
	}
	s.CallOp(pg.ensureTasks(), "settings-provider-save", 10*time.Second, protocol.OpProviderUpdate, upd, func(ps protocol.ProviderStatus, err error) {
		ex.providerBusy = false
		if err != nil {
			ex.providerErr = err.Error()
		} else {
			if hasProviderStatus(ps) {
				pg.applyProviderStatus(&ps, true)
			} else {
				pg.clearProviderLocalEdits()
				for _, item := range pg.effectiveProviders(false) {
					if sig := ex.strFields["prov:key:"+item.Id]; sig != nil {
						sig.Set("")
					}
				}
			}
			ex.providerNotice = tr(isZhLocale(s), "Providers saved", "供应商配置已保存")
		}
		if err == nil {
			pg.refreshAfterProviderMutation(s)
		}
		pg.bump(s)
		if err == nil && onSaved != nil {
			onSaved()
		}
	})
}

func (pg *Page) verifyProvider(s *state.App, id string) {
	if s == nil || s.Bridge == nil || id == "" {
		return
	}
	ex := pg.extra
	rev := ex.providerStore.Peek().Revision
	if rev <= 0 {
		rev = 1
	}
	ex.providerVerifyingID = id
	ex.providerFailedID = ""
	ex.providerNotice = ""
	ex.autosaveMsg.Set("")
	ex.providerErr = ""
	pg.bump(s)

	s.CallOp(pg.ensureTasks(), "settings-provider-verify-"+id, 15*time.Second, protocol.OpProviderVerify, protocol.ProviderVerifyRequest{
		Provider: id,
		Revision: rev,
	}, func(ps protocol.ProviderStatus, err error) {
		ex.providerVerifyingID = ""
		verified := false
		if err == nil && hasProviderStatus(ps) {
			pg.applyProviderStatus(&ps, true)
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
		if err == nil {
			pg.refreshAfterProviderMutation(s)
		}
		if picker != "" && s.CurrentRoute() == state.RouteSettings && s.CurrentSubRoute() == "/providers" {
			pg.fieldSig(picker).Set("")
			pg.extra.pendingModelsPicker = picker
			pg.requestSelectTab(s, "models")
		}
		pg.bump(s)
	})
}

func (pg *Page) addProvider(s *state.App, kind protocol.ProviderKind) {
	ex := pg.extra
	existing := pg.effectiveProviders(false)
	baseID := string(kind)
	id := baseID
	for n := 2; slices.ContainsFunc(existing, func(item protocol.Provider) bool { return item.Id == id }); n++ {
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
	ex.providerAdded = append(ex.providerAdded, item)
	delete(ex.providerRemovedIDs, id)
	ex.providerFocusID = id
	pg.ensureProviderDraftSignals(item, true)
	ex.providerNotice = ""
	if ex.expandedProviderID != nil {
		ex.expandedProviderID.Set(id)
	}
	pg.bump(s)
}

func (pg *Page) mutateProviderModels(s *state.App, providerID string, fn func([]protocol.ProviderModel) ([]protocol.ProviderModel, bool)) {
	if providerID == "" {
		return
	}
	changed := false
	ex := pg.extra
	for _, item := range pg.effectiveProviders(false) {
		if item.Id != providerID {
			continue
		}
		if next, ok := fn(item.Models); ok {
			if ex.providerModelsEdited == nil {
				ex.providerModelsEdited = make(map[string][]protocol.ProviderModel)
			}
			ex.providerModelsEdited[providerID] = next
			changed = true
		}
		break
	}
	if changed {
		pg.saveProviders(s, func() { pg.flashAutosave(s, "") })
	}
}

func (pg *Page) addProviderModel(s *state.App, providerID, modelID string) {
	mid := strings.TrimSpace(modelID)
	if mid == "" {
		return
	}
	pg.mutateProviderModels(s, providerID, func(models []protocol.ProviderModel) ([]protocol.ProviderModel, bool) {
		if slices.ContainsFunc(models, func(m protocol.ProviderModel) bool { return strings.EqualFold(strings.TrimSpace(m.Id), mid) }) {
			return models, false
		}
		return append(slices.Clone(models), protocol.ProviderModel{
			Id:           mid,
			Owner:        "custom",
			Capabilities: []protocol.ModelCapability{protocol.ModelCapabilityChat},
		}), true
	})
}

func (pg *Page) removeProviderModel(s *state.App, providerID, modelID string) {
	mid := strings.TrimSpace(modelID)
	if mid == "" {
		return
	}
	pg.mutateProviderModels(s, providerID, func(models []protocol.ProviderModel) ([]protocol.ProviderModel, bool) {
		next := slices.DeleteFunc(slices.Clone(models), func(m protocol.ProviderModel) bool { return m.Id == mid })
		return next, len(next) != len(models)
	})
}

func (pg *Page) removeProvider(s *state.App, id string) {
	ex := pg.extra
	ex.providerAdded = slices.DeleteFunc(ex.providerAdded, func(item protocol.Provider) bool { return item.Id == id })
	if ex.providerRemovedIDs == nil {
		ex.providerRemovedIDs = make(map[string]bool)
	}
	ex.providerRemovedIDs[id] = true
	delete(ex.providerRemovingKeys, id)
	delete(ex.providerModelsEdited, id)
	ex.modelsDraft.Update(func(d *modelsDraftData) {
		bindings := maps.Clone(d.Bindings)
		for sc, b := range bindings {
			if b.Provider == id {
				delete(bindings, sc)
			}
		}
		d.Bindings = bindings
		policies := cloneScenePolicies(d.Policies)
		for i := range policies {
			policies[i].Fallbacks = slices.DeleteFunc(policies[i].Fallbacks, func(fb protocol.ProviderBinding) bool {
				return fb.Provider == id
			})
		}
		d.Policies = policies
	})
	ex.providerNotice = ""
	if ex.expandedProviderID != nil && ex.expandedProviderID.Peek() == id {
		ex.expandedProviderID.Set("")
	}
	pg.saveProviders(s, func() { pg.flashAutosave(s, "") })
}

func (pg *Page) renderProvidersPanel(s *state.App, p design.Palette) {
	zh := isZhLocale(s)
	ex := pg.extra
	providers := pg.effectiveProviders(true)
	var readiness map[protocol.Feature]protocol.Readiness
	if st := ex.settingsStore.Get(); ex.settingsHasData {
		readiness = st.Readiness
	}
	removing := make(map[string]bool, len(ex.providerRemovingKeys))
	maps.Copy(removing, ex.providerRemovingKeys)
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
		Dirty:             pg.isProvidersDirty(false),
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
			ex.providerRemovingKeys[id] = rem
			pg.bump(s)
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

	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(14)).Children(func() {
		pg.RenderNoProviderOnboardingBanner(s, p)
		ModelProvidersPanel(p, props)
	})
}

func isProviderChatReady(ps protocol.ProviderStatus) bool {
	return hasProviderStatus(ps) && len(pmModelsFor(ps.Providers, protocol.ProviderSceneOrchestrator)) > 0
}

// HasConfiguredAIProvider reports whether at least one verified chat AI provider is ready (#082).
func (pg *Page) HasConfiguredAIProvider(_ *state.App) bool {
	if pg == nil || pg.extra == nil || pg.extra.providerStore == nil {
		return false
	}
	return isProviderChatReady(pg.extra.providerStore.Peek())
}

func (pg *Page) openProviderKey(s *state.App, id, picker string) {
	ex := pg.extra
	ex.providerChoosing.Set(false)
	ex.providerFocusID = id
	ex.providerReturnPicker = picker
	ex.providerReturnID = id
	ex.expandedProviderID.Set(id)
	s.Navigate("/settings/providers")
	pg.bump(s)
}

// RenderNoProviderOnboardingBanner renders a 1-step setup card when no AI provider is configured (#082).
func (pg *Page) RenderNoProviderOnboardingBanner(s *state.App, p design.Palette) {
	if pg == nil || s == nil {
		return
	}
	myui.Dynamic(func() {
		if isProviderChatReady(pg.extra.providerStore.Get()) {
			return
		}
		choices := pg.effectiveProviders(true)
		choosing := pg.extra.providerChoosing.Get()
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
							pg.bump(s)
							return
						}
						if len(choices) == 1 {
							pg.openProviderKey(s, choices[0].Id, "")
							return
						}
						pg.extra.providerChoosing.Set(!choosing)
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
	})
}
