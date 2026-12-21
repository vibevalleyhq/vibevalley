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
	ex.providerStore.Set(*ps)
	ex.providerHasData = true
	if ps.Revision > 0 {
		ex.providerRevision = ps.Revision
		if ex.providerRevSig != nil {
			ex.providerRevSig.Set(ps.Revision)
		}
	}
	if ex.voiceProviderSig != nil {
		pid := ""
		if ps.Speech != nil && ps.Speech.Provider != "" {
			pid = ps.Speech.Provider
		} else {
			for _, item := range ps.Providers {
				if item.Kind == protocol.ProviderKindMoss {
					pid = item.Id
					break
				}
			}
		}
		if pid == "" {
			pid = "moss"
		}
		ex.voiceProviderSig.Set(pid)
	}

	if force || !ex.providerDirtySig.Peek() {
		ex.providers = append([]protocol.Provider(nil), ps.Providers...)
		ex.providerRemovingKeys = make(map[string]bool)
		ex.providerModelsEdited = make(map[string]bool)
		for _, item := range ex.providers {
			pg.ensureProviderDraftSignals(item)
			ex.strFields["prov:key:"+item.Id].Set("")
		}
		ex.providerDirtySig.Set(false)
	}

	if force || !ex.modelsDirtySig.Peek() {
		ex.providerBindings = BindingsFromStatus(*ps)
		ex.providerPolicies = cloneScenePolicies(ps.ScenePolicies)
		wsOn := false
		for _, pol := range ps.ScenePolicies {
			if pol.Scene == protocol.ProviderSceneOrchestrator && pol.WebSearch != nil {
				wsOn = *pol.WebSearch
			}
		}
		baseURL := ""
		if ps.WebSearch != nil {
			ex.providerSearchEngine = ps.WebSearch.Engine
			if ps.WebSearch.BaseUrl != nil {
				baseURL = *ps.WebSearch.BaseUrl
			}
		} else {
			ex.providerSearchEngine = protocol.WebSearchEngineAuto
		}
		ex.providerSearchKeyRemoving = false
		ex.providerWebSearchOn.Set(wsOn)
		ex.providerSearchBaseURLDraft.Set(baseURL)
		ex.providerSearchKeyDraft.Set("")
		ex.modelsDirtySig.Set(false)
	}

	pg.ux.providerChatReady = len(pmModelsFor(ps.Providers, protocol.ProviderSceneOrchestrator)) > 0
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
	rev := ex.providerRevision
	if rev <= 0 {
		rev = 1
	}
	items := make([]protocol.ProviderItemUpdate, 0, len(ex.providers))
	for _, item := range ex.providers {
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
		if ex.providerModelsEdited[item.Id] {
			cp := append([]protocol.ProviderModel(nil), item.Models...)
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

	bindingPtr := func(sc protocol.ProviderScene) *protocol.ProviderBinding {
		if b, ok := ex.providerBindings[sc]; ok && b.Provider != "" && b.Model != "" {
			cp := b
			return &cp
		}
		return nil
	}

	policies := cloneScenePolicies(ex.providerPolicies)
	wsOn := ex.providerWebSearchOn.Peek()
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

	wsUpd := &protocol.WebSearchUpdate{Engine: ex.providerSearchEngine}
	if wsUpd.Engine == "" {
		wsUpd.Engine = protocol.WebSearchEngineAuto
	}
	if k := strings.TrimSpace(ex.providerSearchKeyDraft.Peek()); k != "" {
		wsUpd.Key = protocol.SetString(k)
	} else if ex.providerSearchKeyRemoving {
		wsUpd.Key = protocol.ClearString()
	}
	savedProvider := ex.providerStore.Peek()
	if u := strings.TrimSpace(ex.providerSearchBaseURLDraft.Peek()); u != "" {
		wsUpd.BaseUrl = protocol.SetString(u)
	} else if ex.providerHasData && savedProvider.WebSearch != nil && savedProvider.WebSearch.BaseUrl != nil {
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
	ex := pg.extra
	var dirty, wsOn bool
	var keyDraft, baseURLDraft string
	if reactive {
		dirty = ex.modelsDirtySig.Get()
		wsOn = ex.providerWebSearchOn.Get()
		keyDraft = strings.TrimSpace(ex.providerSearchKeyDraft.Get())
		baseURLDraft = strings.TrimSpace(ex.providerSearchBaseURLDraft.Get())
	} else {
		dirty = ex.modelsDirtySig.Peek()
		wsOn = ex.providerWebSearchOn.Peek()
		keyDraft = strings.TrimSpace(ex.providerSearchKeyDraft.Peek())
		baseURLDraft = strings.TrimSpace(ex.providerSearchBaseURLDraft.Peek())
	}
	if dirty || keyDraft != "" || ex.providerSearchKeyRemoving {
		return true
	}
	savedWS := false
	savedURL := ""
	var ps protocol.ProviderStatus
	if reactive {
		ps = ex.providerStore.Get()
	} else {
		ps = ex.providerStore.Peek()
	}
	if ex.providerHasData {
		for _, pol := range ps.ScenePolicies {
			if pol.Scene == protocol.ProviderSceneOrchestrator && pol.WebSearch != nil {
				savedWS = *pol.WebSearch
			}
		}
		if ps.WebSearch != nil && ps.WebSearch.BaseUrl != nil {
			savedURL = strings.TrimSpace(*ps.WebSearch.BaseUrl)
		}
	}
	return wsOn != savedWS || baseURLDraft != savedURL
}

func (pg *Page) undoModels(s *state.App) {
	ex := pg.extra
	ex.modelsErr = ""
	ex.modelsNotice = ""
	if ex.providerHasData {
		ps := ex.providerStore.Peek()
		pg.applyProviderStatus(&ps, true)
	} else {
		ex.providerBindings = make(map[protocol.ProviderScene]protocol.ProviderBinding)
		ex.providerPolicies = nil
		ex.providerSearchEngine = protocol.WebSearchEngineAuto
		ex.providerSearchKeyRemoving = false
		ex.providerWebSearchOn.Set(false)
		ex.providerSearchKeyDraft.Set("")
		ex.providerSearchBaseURLDraft.Set("")
		ex.modelsDirtySig.Set(false)
	}
	if s != nil {
		s.Bump()
	}
}

func (pg *Page) saveModels(s *state.App, onSaved func()) {
	ex := pg.extra
	upd := pg.buildProviderUpdate()
	ex.modelsBusy = true
	ex.modelsErr = ""
	ex.modelsNotice = ""
	if s != nil {
		s.Bump()
	}
	if s == nil || s.Bridge == nil {
		ex.modelsBusy = false
		ex.modelsDirtySig.Set(false)
		if onSaved != nil {
			onSaved()
		}
		return
	}
	pg.callRPC(s, "models-save", 10*time.Second, protocol.OpProviderUpdate, upd, func(ps protocol.ProviderStatus, err error) {
		ex.modelsBusy = false
		if err != nil {
			ex.modelsErr = err.Error()
		} else {
			if ps.Revision != 0 || len(ps.Providers) > 0 {
				pg.applyProviderStatus(&ps, true)
			} else {
				ex.providerSearchKeyRemoving = false
				ex.modelsDirtySig.Set(false)
				ex.providerSearchKeyDraft.Set("")
			}
			ex.modelsNotice = tr(isZhLocale(s), "Model assignments saved", "模型分配已保存")
		}
		if err == nil {
			pg.refreshAfterProviderMutation(s)
		}
		s.Bump()
		if err == nil && onSaved != nil {
			onSaved()
		}
	})
}

func (pg *Page) ensureScenePolicyIndex(scene protocol.ProviderScene) int {
	ex := pg.extra
	for i := range ex.providerPolicies {
		if ex.providerPolicies[i].Scene == scene {
			return i
		}
	}
	ex.providerPolicies = append(ex.providerPolicies, protocol.ProviderScenePolicy{Scene: scene})
	return len(ex.providerPolicies) - 1
}

// switchModel changes just this scene. Undo submits the previous binding (or clears
// the first assignment), preserving unrelated policies from the latest status.
func (pg *Page) switchModel(s *state.App, scene protocol.ProviderScene, b protocol.ProviderBinding, undo bool) {
	ex := pg.extra
	previous := ex.providerBindings[scene]
	if ex.modelsBusy || previous == b {
		return
	}
	if b.Provider == "" {
		delete(ex.providerBindings, scene)
	} else {
		ex.providerBindings[scene] = b
	}
	ex.modelsUndoScene = ""
	ex.modelsDirtySig.Set(true)
	pg.saveModels(s, func() {
		if !undo && ex.providerBindings[scene] == b {
			ex.modelsUndoScene = scene
			ex.modelsUndoBinding = previous
			ex.modelsNotice = ""
		}
		if undo {
			pg.flashAutosave(s, locales.NotesSaved())
		} else {
			s.Bump()
		}
	})
}

func (pg *Page) renderModelsPanel(s *state.App, p design.Palette, pickerOpen func(string) *myui.Signal[bool]) {
	zh := isZhLocale(s)
	ex := pg.extra
	providers := append([]protocol.Provider(nil), ex.providers...)
	var readiness map[protocol.Feature]protocol.Readiness
	if st := ex.settingsStore.Get(); ex.settingsHasData {
		readiness = st.Readiness
	}
	bindings := make(map[protocol.ProviderScene]protocol.ProviderBinding, len(ex.providerBindings))
	maps.Copy(bindings, ex.providerBindings)
	policies := cloneScenePolicies(ex.providerPolicies)

	var searchKeyStatus protocol.KeyStatus
	searchBaseURLSet := strings.TrimSpace(ex.providerSearchBaseURLDraft.Peek()) != ""
	if ps := ex.providerStore.Get(); ex.providerHasData && ps.WebSearch != nil {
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
		SearchEngine:       ex.providerSearchEngine,
		SearchKeyStatus:    searchKeyStatus,
		SearchKeyDraft:     ex.providerSearchKeyDraft,
		SearchKeyRemoving:  ex.providerSearchKeyRemoving,
		SearchBaseURLDraft: ex.providerSearchBaseURLDraft,
		SearchBaseURLSet:   searchBaseURLSet,
		Dirty:              pg.isModelsDirty(false),
		Busy:               ex.modelsBusy,
		Error:              ex.modelsErr,
		Notice:             ex.modelsNotice,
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
			idx := pg.ensureScenePolicyIndex(scene)
			ex.providerPolicies[idx].Fallbacks = append(ex.providerPolicies[idx].Fallbacks, b)
			ex.modelsNotice = ""
			pg.saveModels(s, func() { pg.flashAutosave(s, "") })
		},
		OnFallbackMove: func(scene protocol.ProviderScene, index, delta int) {
			idx := pg.ensureScenePolicyIndex(scene)
			fbs := ex.providerPolicies[idx].Fallbacks
			next := index + delta
			if index >= 0 && index < len(fbs) && next >= 0 && next < len(fbs) {
				fbs[index], fbs[next] = fbs[next], fbs[index]
				ex.modelsNotice = ""
				pg.saveModels(s, func() { pg.flashAutosave(s, "") })
			}
		},
		OnFallbackRemove: func(scene protocol.ProviderScene, index int) {
			idx := pg.ensureScenePolicyIndex(scene)
			fbs := ex.providerPolicies[idx].Fallbacks
			if index >= 0 && index < len(fbs) {
				ex.providerPolicies[idx].Fallbacks = append(fbs[:index], fbs[index+1:]...)
				ex.modelsNotice = ""
				pg.saveModels(s, func() { pg.flashAutosave(s, "") })
			}
		},
		OnSelectEngine: func(engine protocol.WebSearchEngine) {
			ex.providerSearchEngine = engine
			ex.modelsNotice = ""
			if engine == protocol.WebSearchEngineAuto {
				pg.saveModels(s, func() { pg.flashAutosave(s, "") })
			} else {
				ex.modelsDirtySig.Set(true)
				s.Bump()
			}
		},
		OnRemoveSearchKey: func(removing bool) {
			ex.providerSearchKeyRemoving = removing
			ex.modelsNotice = ""
			ex.modelsDirtySig.Set(true)
			s.Bump()
		},
		OnSave: func() { pg.saveModels(s, func() { pg.flashAutosave(s, "") }) },
		OnUndo: func() { pg.undoModels(s) },
		OnFix:  func(tab string, _ protocol.Missing) { pg.requestSelectTab(s, tab) },
	}
	ModelsPolicyPanel(p, props)
}
