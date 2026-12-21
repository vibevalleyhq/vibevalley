package settings

import (
	"maps"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) applyProviderStatus(ps *protocol.ProviderStatus, force bool) {
	ex := pg.extra
	wasDirty := !force && pg.isProvidersDirty(false)
	ex.providerStore.Set(*ps)

	if force || !wasDirty {
		pg.clearProviderLocalEdits()
		for _, item := range ps.Providers {
			pg.ensureProviderDraftSignals(item, true)
		}
	} else {
		for _, item := range ps.Providers {
			pg.ensureProviderDraftSignals(item, false)
		}
	}

	md := modelsDraftFromStatus(*ps)
	if force {
		ex.modelsDraft.Commit(md)
	} else {
		ex.modelsDraft.Sync(md)
	}
}

func cloneScenePolicies(src []protocol.ProviderScenePolicy) []protocol.ProviderScenePolicy {
	out := make([]protocol.ProviderScenePolicy, len(src))
	for i, pol := range src {
		cp := pol
		cp.Fallbacks = append([]protocol.ProviderBinding(nil), pol.Fallbacks...)
		if pol.WebSearch != nil {
			v := *pol.WebSearch
			cp.WebSearch = &v
		}
		out[i] = cp
	}
	return out
}

func (pg *Page) buildProviderUpdate() protocol.ProviderUpdate {
	ex := pg.extra
	savedProvider := ex.providerStore.Peek()
	rev := savedProvider.Revision
	if rev <= 0 {
		rev = 1
	}
	effective := pg.effectiveProviders(false)
	items := make([]protocol.ProviderItemUpdate, 0, len(effective))
	for _, item := range effective {
		name := item.Name
		if sig := ex.strFields["prov:name:"+item.Id]; sig != nil {
			if v := strings.TrimSpace(sig.Peek()); v != "" {
				name = v
			}
		}
		enabled := item.Enabled
		if sig := ex.boolFlags["prov:en:"+item.Id]; sig != nil {
			enabled = sig.Peek()
		}
		keyUpd := protocol.KeepString()
		if sig := ex.strFields["prov:key:"+item.Id]; sig != nil && strings.TrimSpace(sig.Peek()) != "" {
			keyUpd = protocol.SetString(strings.TrimSpace(sig.Peek()))
		} else if ex.providerRemovingKeys[item.Id] {
			keyUpd = protocol.ClearString()
		}
		urlUpd := protocol.KeepString()
		if sig := ex.strFields["prov:url:"+item.Id]; sig != nil {
			u := strings.TrimSpace(sig.Peek())
			savedURL := ""
			if item.BaseUrl != nil {
				savedURL = strings.TrimSpace(*item.BaseUrl)
			}
			if u != savedURL {
				if u == "" {
					urlUpd = protocol.ClearString()
				} else {
					urlUpd = protocol.SetString(u)
				}
			}
		}
		var modelsUpd *[]protocol.ProviderModel
		if edited, ok := ex.providerModelsEdited[item.Id]; ok {
			cp := append([]protocol.ProviderModel(nil), edited...)
			modelsUpd = &cp
		}
		items = append(items, protocol.ProviderItemUpdate{
			Id:      item.Id,
			Name:    name,
			Kind:    item.Kind,
			Enabled: enabled,
			Key:     keyUpd,
			BaseUrl: urlUpd,
			Models:  modelsUpd,
		})
	}

	md := ex.modelsDraft.Value()
	bindingPtr := func(sc protocol.ProviderScene) *protocol.ProviderBinding {
		if b, ok := md.Bindings[sc]; ok && b.Provider != "" && b.Model != "" {
			cp := b
			return &cp
		}
		return nil
	}

	policies := cloneScenePolicies(md.Policies)
	wsOn := md.WebSearchOn
	orchFound := false
	for i := range policies {
		if policies[i].Scene == protocol.ProviderSceneOrchestrator {
			v := wsOn
			policies[i].WebSearch = &v
			orchFound = true
			break
		}
	}
	if !orchFound && wsOn {
		v := true
		policies = append(policies, protocol.ProviderScenePolicy{
			Scene:     protocol.ProviderSceneOrchestrator,
			WebSearch: &v,
		})
	}

	wsUpd := &protocol.WebSearchUpdate{Engine: md.SearchEngine}
	if wsUpd.Engine == "" {
		wsUpd.Engine = protocol.WebSearchEngineAuto
	}
	if k := strings.TrimSpace(md.SearchKey); k != "" {
		wsUpd.Key = protocol.SetString(k)
	} else if md.RemovingKey {
		wsUpd.Key = protocol.ClearString()
	}
	if u := strings.TrimSpace(md.SearchURL); u != "" {
		wsUpd.BaseUrl = protocol.SetString(u)
	} else if hasProviderStatus(savedProvider) && savedProvider.WebSearch != nil && savedProvider.WebSearch.BaseUrl != nil {
		wsUpd.BaseUrl = protocol.ClearString()
	}

	return protocol.ProviderUpdate{
		Revision:      rev,
		Providers:     items,
		Orchestrator:  bindingPtr(protocol.ProviderSceneOrchestrator),
		Polish:        bindingPtr(protocol.ProviderScenePolish),
		Speech:        bindingPtr(protocol.ProviderSceneSpeech),
		Understanding: bindingPtr(protocol.ProviderSceneUnderstanding),
		Image:         bindingPtr(protocol.ProviderSceneImage),
		Live:          bindingPtr(protocol.ProviderSceneLive),
		Speakers:      bindingPtr(protocol.ProviderSceneSpeakers),
		VoiceDesign:   bindingPtr(protocol.ProviderSceneVoiceDesign),
		Transcription: bindingPtr(protocol.ProviderSceneTranscription),
		Vision:        bindingPtr(protocol.ProviderSceneVision),
		ScenePolicies: policies,
		WebSearch:     wsUpd,
	}
}

func (pg *Page) isModelsDirty(reactive bool) bool {
	if reactive {
		return pg.extra.modelsDraft.Dirty().Get()
	}
	return pg.extra.modelsDraft.Dirty().Peek()
}

func (pg *Page) undoModels(s *state.App) {
	pg.extra.modelsDraft.Reset()
	pg.bump(s)
}

func (pg *Page) saveModels(s *state.App, onSaved func()) {
	ex := pg.extra
	upd := pg.buildProviderUpdate()
	ex.modelsDraft.Saving.Set(true)
	ex.modelsDraft.Err.Set("")
	ex.modelsDraft.Notice.Set("")
	pg.bump(s)
	if s == nil || s.Bridge == nil {
		cur := ex.modelsDraft.Value()
		cur.SearchKey = ""
		cur.RemovingKey = false
		ex.modelsDraft.Commit(cur)
		if onSaved != nil {
			onSaved()
		}
		return
	}
	s.CallOp(pg.ensureTasks(), "settings-models-save", 10*time.Second, protocol.OpProviderUpdate, upd, func(ps protocol.ProviderStatus, err error) {
		if err != nil {
			ex.modelsDraft.Saving.Set(false)
			ex.modelsDraft.Err.Set(err.Error())
		} else {
			if hasProviderStatus(ps) {
				pg.applyProviderStatus(&ps, true)
			} else {
				cur := ex.modelsDraft.Value()
				cur.SearchKey = ""
				cur.RemovingKey = false
				ex.modelsDraft.Commit(cur)
			}
			ex.modelsDraft.Notice.Set(tr(isZhLocale(s), "Model assignments saved", "模型分配已保存"))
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

func ensureScenePolicyInSlice(policies []protocol.ProviderScenePolicy, scene protocol.ProviderScene) ([]protocol.ProviderScenePolicy, int) {
	for i := range policies {
		if policies[i].Scene == scene {
			return policies, i
		}
	}
	policies = append(policies, protocol.ProviderScenePolicy{Scene: scene})
	return policies, len(policies) - 1
}

// switchModel changes just this scene. Undo submits the previous binding (or clears
// the first assignment), preserving unrelated policies from the latest status.
func (pg *Page) switchModel(s *state.App, scene protocol.ProviderScene, b protocol.ProviderBinding, undo bool) {
	ex := pg.extra
	previous := ex.modelsDraft.Value().Bindings[scene]
	if ex.modelsDraft.Saving.Peek() || previous == b {
		return
	}
	ex.modelsDraft.Update(func(d *modelsDraftData) {
		next := maps.Clone(d.Bindings)
		if next == nil {
			next = make(map[protocol.ProviderScene]protocol.ProviderBinding)
		}
		if b.Provider == "" {
			delete(next, scene)
		} else {
			next[scene] = b
		}
		d.Bindings = next
	})
	ex.modelsUndoScene = ""
	pg.saveModels(s, func() {
		if !undo && ex.modelsDraft.Value().Bindings[scene] == b {
			ex.modelsUndoScene = scene
			ex.modelsUndoBinding = previous
			ex.modelsDraft.Notice.Set("")
		}
		if undo {
			pg.flashAutosave(s, locales.NotesSaved())
		} else {
			pg.bump(s)
		}
	})
}

func (pg *Page) renderModelsPanel(s *state.App, p design.Palette, pickerOpen func(string) *myui.Signal[bool]) {
	zh := isZhLocale(s)
	ex := pg.extra
	providers := pg.effectiveProviders(true)
	var readiness map[protocol.Feature]protocol.Readiness
	if st := ex.settingsStore.Get(); ex.settingsHasData {
		readiness = st.Readiness
	}
	md := ex.modelsDraft.Get()
	bindings := make(map[protocol.ProviderScene]protocol.ProviderBinding, len(md.Bindings))
	maps.Copy(bindings, md.Bindings)
	policies := cloneScenePolicies(md.Policies)

	var searchKeyStatus protocol.KeyStatus
	searchBaseURLSet := strings.TrimSpace(md.SearchURL) != ""
	if ps := ex.providerStore.Get(); hasProviderStatus(ps) && ps.WebSearch != nil {
		searchKeyStatus = ps.WebSearch.Key
		if ps.WebSearch.BaseUrl != nil && strings.TrimSpace(*ps.WebSearch.BaseUrl) != "" {
			searchBaseURLSet = true
		}
	}

	props := ModelsPolicyPanelProps{
		Zh:                 zh,
		Providers:          providers,
		Readiness:          readiness,
		Bindings:           bindings,
		Policies:           policies,
		PickerOpen:         pickerOpen,
		PickerQuery:        pg.fieldSig,
		AdvancedOpen:       ex.modelsAdvancedOpen,
		WebSearchOn:        ex.providerWebSearchOn,
		SearchEngine:       md.SearchEngine,
		SearchKeyStatus:    searchKeyStatus,
		SearchKeyDraft:     ex.providerSearchKeyDraft,
		SearchKeyRemoving:  md.RemovingKey,
		SearchBaseURLDraft: ex.providerSearchBaseURLDraft,
		SearchBaseURLSet:   searchBaseURLSet,
		Dirty:              pg.isModelsDirty(false),
		Busy:               ex.modelsDraft.Saving.Peek(),
		Error:              ex.modelsDraft.Err.Peek(),
		Notice:             ex.modelsDraft.Notice.Peek(),
		OnVerifyProvider:   func(id, picker string) { pg.openProviderKey(s, id, picker) },
		UndoScene:          ex.modelsUndoScene,
		OnUndoSwitch: func() {
			sc, prev := ex.modelsUndoScene, ex.modelsUndoBinding
			if sc != "" {
				pg.switchModel(s, sc, prev, true)
			}
		},
		OnBind:         func(scene protocol.ProviderScene, b protocol.ProviderBinding) { pg.switchModel(s, scene, b, false) },
		OnClearBinding: func(scene protocol.ProviderScene) { pg.switchModel(s, scene, protocol.ProviderBinding{}, false) },
		OnFallbackAdd: func(scene protocol.ProviderScene, b protocol.ProviderBinding) {
			ex.modelsDraft.Update(func(d *modelsDraftData) {
				pols, idx := ensureScenePolicyInSlice(cloneScenePolicies(d.Policies), scene)
				pols[idx].Fallbacks = append(pols[idx].Fallbacks, b)
				d.Policies = pols
			})
			ex.modelsDraft.Notice.Set("")
			pg.saveModels(s, func() { pg.flashAutosave(s, "") })
		},
		OnFallbackMove: func(scene protocol.ProviderScene, index, delta int) {
			moved := false
			ex.modelsDraft.Update(func(d *modelsDraftData) {
				pols, idx := ensureScenePolicyInSlice(cloneScenePolicies(d.Policies), scene)
				fbs := pols[idx].Fallbacks
				next := index + delta
				if index >= 0 && index < len(fbs) && next >= 0 && next < len(fbs) {
					fbs[index], fbs[next] = fbs[next], fbs[index]
					d.Policies = pols
					moved = true
				}
			})
			if moved {
				ex.modelsDraft.Notice.Set("")
				pg.saveModels(s, func() { pg.flashAutosave(s, "") })
			}
		},
		OnFallbackRemove: func(scene protocol.ProviderScene, index int) {
			removed := false
			ex.modelsDraft.Update(func(d *modelsDraftData) {
				pols, idx := ensureScenePolicyInSlice(cloneScenePolicies(d.Policies), scene)
				fbs := pols[idx].Fallbacks
				if index >= 0 && index < len(fbs) {
					pols[idx].Fallbacks = append(fbs[:index], fbs[index+1:]...)
					d.Policies = pols
					removed = true
				}
			})
			if removed {
				ex.modelsDraft.Notice.Set("")
				pg.saveModels(s, func() { pg.flashAutosave(s, "") })
			}
		},
		OnSelectEngine: func(engine protocol.WebSearchEngine) {
			ex.modelsDraft.Update(func(d *modelsDraftData) {
				d.SearchEngine = engine
			})
			ex.modelsDraft.Notice.Set("")
			if engine == protocol.WebSearchEngineAuto {
				pg.saveModels(s, func() { pg.flashAutosave(s, "") })
			} else {
				pg.bump(s)
			}
		},
		OnRemoveSearchKey: func(removing bool) {
			ex.modelsDraft.Update(func(d *modelsDraftData) {
				d.RemovingKey = removing
			})
			ex.modelsDraft.Notice.Set("")
			pg.bump(s)
		},
		OnSave: func() { pg.saveModels(s, func() { pg.flashAutosave(s, "") }) },
		OnUndo: func() { pg.undoModels(s) },
		OnFix:  func(tab string, _ protocol.Missing) { pg.requestSelectTab(s, tab) },
	}
	ModelsPolicyPanel(p, props)
}
