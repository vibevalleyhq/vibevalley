package settings

import (
	"maps"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) applyProviderStatusLocked(ps *protocol.ProviderStatus, force bool) []func() {
	ex := pg.extra
	cp := *ps
	ex.providerStatus = &cp
	if ps.Revision > 0 {
		ex.providerRevision = ps.Revision
	}
	var writes []func()

	if force || !ex.providerDirtySig.Peek() {
		ex.providerConns = append([]protocol.ProviderConnection(nil), ps.Connections...)
		ex.providerRemovingKeys = make(map[string]bool)
		for _, c := range ex.providerConns {
			writes = append(writes, pg.ensureConnDraftSignalsLocked(c)...)
			ks := ex.strFields["prov:key:"+c.Id]
			writes = append(writes, func() { ks.Set("") })
		}
		writes = append(writes, func() { ex.providerDirtySig.Set(false) })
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
		w, u := wsOn, baseURL
		writes = append(writes, func() {
			ex.providerWebSearchOn.Set(w)
			ex.providerSearchBaseURLDraft.Set(u)
			ex.providerSearchKeyDraft.Set("")
			ex.modelsDirtySig.Set(false)
		})
	}

	pg.uxMu.Lock()
	pg.ux.providerChatReady = len(pmModelsFor(ps.Connections, protocol.ProviderSceneOrchestrator)) > 0
	clear(pg.ux.providerSources)
	for _, conn := range ps.Connections {
		if conn.Key.Source == nil {
			continue
		}
		switch *conn.Key.Source {
		case protocol.KeySourceSettings:
			pg.ux.providerSources[conn.Id] = "settings"
		case protocol.KeySourceConfig:
			pg.ux.providerSources[conn.Id] = "env"
		}
	}
	pg.uxMu.Unlock()
	return writes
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

func (pg *Page) buildProviderUpdateLocked() protocol.ProviderUpdate {
	ex := pg.extra
	rev := ex.providerRevision
	if rev <= 0 {
		rev = 1
	}
	conns := make([]protocol.ProviderConnectionUpdate, 0, len(ex.providerConns))
	for _, c := range ex.providerConns {
		name := c.Name
		if sig := ex.strFields["prov:name:"+c.Id]; sig != nil {
			if v := strings.TrimSpace(sig.Peek()); v != "" {
				name = v
			}
		}
		enabled := c.Enabled
		if sig := ex.boolFlags["prov:en:"+c.Id]; sig != nil {
			enabled = sig.Peek()
		}
		keyUpd := protocol.KeepString()
		if sig := ex.strFields["prov:key:"+c.Id]; sig != nil && strings.TrimSpace(sig.Peek()) != "" {
			keyUpd = protocol.SetString(strings.TrimSpace(sig.Peek()))
		} else if ex.providerRemovingKeys[c.Id] {
			keyUpd = protocol.ClearString()
		}
		urlUpd := protocol.KeepString()
		if sig := ex.strFields["prov:url:"+c.Id]; sig != nil {
			u := strings.TrimSpace(sig.Peek())
			savedURL := ""
			if c.BaseUrl != nil {
				savedURL = strings.TrimSpace(*c.BaseUrl)
			}
			if u != savedURL {
				if u == "" {
					urlUpd = protocol.ClearString()
				} else {
					urlUpd = protocol.SetString(u)
				}
			}
		}
		conns = append(conns, protocol.ProviderConnectionUpdate{
			Id:      c.Id,
			Name:    name,
			Adapter: c.Adapter,
			Enabled: enabled,
			Key:     keyUpd,
			BaseUrl: urlUpd,
		})
	}

	bindingPtr := func(sc protocol.ProviderScene) *protocol.ProviderBinding {
		if b, ok := ex.providerBindings[sc]; ok && b.Connection != "" && b.Model != "" {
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
	if u := strings.TrimSpace(ex.providerSearchBaseURLDraft.Peek()); u != "" {
		wsUpd.BaseUrl = protocol.SetString(u)
	} else if ex.providerStatus != nil && ex.providerStatus.WebSearch != nil && ex.providerStatus.WebSearch.BaseUrl != nil {
		wsUpd.BaseUrl = protocol.ClearString()
	}

	return protocol.ProviderUpdate{
		Revision:      rev,
		Connections:   conns,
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

func (pg *Page) isModelsDirtyLocked(reactive bool) bool {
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
	if ex.providerStatus != nil {
		for _, pol := range ex.providerStatus.ScenePolicies {
			if pol.Scene == protocol.ProviderSceneOrchestrator && pol.WebSearch != nil {
				savedWS = *pol.WebSearch
			}
		}
		if ex.providerStatus.WebSearch != nil && ex.providerStatus.WebSearch.BaseUrl != nil {
			savedURL = strings.TrimSpace(*ex.providerStatus.WebSearch.BaseUrl)
		}
	}
	return wsOn != savedWS || baseURLDraft != savedURL
}

func (pg *Page) undoModels(s *shell.Shell) {
	var writes []func()
	pg.extraMu.Lock()
	ex := pg.extra
	ex.modelsErr = ""
	ex.modelsNotice = ""
	if ex.providerStatus != nil {
		writes = pg.applyProviderStatusLocked(ex.providerStatus, true)
	} else {
		ex.providerBindings = make(map[protocol.ProviderScene]protocol.ProviderBinding)
		ex.providerPolicies = nil
		ex.providerSearchEngine = protocol.WebSearchEngineAuto
		ex.providerSearchKeyRemoving = false
		writes = []func(){
			func() {
				ex.providerWebSearchOn.Set(false)
				ex.providerSearchKeyDraft.Set("")
				ex.providerSearchBaseURLDraft.Set("")
				ex.modelsDirtySig.Set(false)
			},
		}
	}
	pg.extraMu.Unlock()
	flushWrites(writes)
	if s != nil {
		s.Bump()
	}
}

func (pg *Page) saveModels(s *shell.Shell, onSaved func()) {
	pg.extraMu.Lock()
	ex := pg.extra
	upd := pg.buildProviderUpdateLocked()
	ex.modelsBusy = true
	ex.modelsErr = ""
	ex.modelsNotice = ""
	pg.extraMu.Unlock()
	if s != nil {
		s.Bump()
	}
	if s == nil || s.Bridge == nil {
		pg.extraMu.Lock()
		ex.modelsBusy = false
		pg.extraMu.Unlock()
		ex.modelsDirtySig.Set(false)
		if onSaved != nil {
			onSaved()
		}
		return
	}
	shell.CallRPCAsync(s, "models-save", 10*time.Second, protocol.EndpointProviderUpdate, upd, func(ps protocol.ProviderStatus, err error) {
		var writes []func()
		pg.extraMu.Lock()
		ex.modelsBusy = false
		if err != nil {
			ex.modelsErr = err.Error()
		} else {
			if ps.Revision != 0 || len(ps.Connections) > 0 {
				writes = pg.applyProviderStatusLocked(&ps, true)
			} else {
				ex.providerSearchKeyRemoving = false
				writes = []func(){
					func() {
						ex.modelsDirtySig.Set(false)
						ex.providerSearchKeyDraft.Set("")
					},
				}
			}
			ex.modelsNotice = tr(isZhLocale(s), "Model assignments saved", "模型分配已保存")
		}
		pg.extraMu.Unlock()
		flushWrites(writes)
		s.Bump()
		if err == nil && onSaved != nil {
			onSaved()
		}
	})
}

func (pg *Page) ensureScenePolicyIndexLocked(scene protocol.ProviderScene) int {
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
func (pg *Page) switchModel(s *shell.Shell, scene protocol.ProviderScene, b protocol.ProviderBinding, undo bool) {
	pg.extraMu.Lock()
	ex := pg.extra
	previous := ex.providerBindings[scene]
	if ex.modelsBusy || previous == b {
		pg.extraMu.Unlock()
		return
	}
	if b.Connection == "" {
		delete(ex.providerBindings, scene)
	} else {
		ex.providerBindings[scene] = b
	}
	ex.modelsUndoScene = ""
	pg.extraMu.Unlock()
	ex.modelsDirtySig.Set(true)
	pg.saveModels(s, func() {
		pg.extraMu.Lock()
		if !undo && ex.providerBindings[scene] == b {
			ex.modelsUndoScene = scene
			ex.modelsUndoBinding = previous
			ex.modelsNotice = ""
		}
		pg.extraMu.Unlock()
		if undo {
			pg.flashAutosave(s, locales.NotesSaved())
		} else {
			s.Bump()
		}
	})
}

func (pg *Page) renderModelsPanel(s *shell.Shell, p design.Palette) {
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
	bindings := make(map[protocol.ProviderScene]protocol.ProviderBinding, len(ex.providerBindings))
	maps.Copy(bindings, ex.providerBindings)
	policies := cloneScenePolicies(ex.providerPolicies)

	var searchKeyStatus protocol.KeyStatus
	searchBaseURLSet := strings.TrimSpace(ex.providerSearchBaseURLDraft.Peek()) != ""
	if ex.providerStatus != nil && ex.providerStatus.WebSearch != nil {
		searchKeyStatus = ex.providerStatus.WebSearch.Key
		if ex.providerStatus.WebSearch.BaseUrl != nil && strings.TrimSpace(*ex.providerStatus.WebSearch.BaseUrl) != "" {
			searchBaseURLSet = true
		}
	}

	props := ModelsPolicyPanelProps{
		Zh:                 zh,
		Connections:        conns,
		Readiness:          readiness,
		Bindings:           bindings,
		Policies:           policies,
		PickerOpen:         pg.flagSig,
		PickerQuery:        pg.fieldSig,
		AdvancedOpen:       ex.modelsAdvancedOpen,
		WebSearchOn:        ex.providerWebSearchOn,
		SearchEngine:       ex.providerSearchEngine,
		SearchKeyStatus:    searchKeyStatus,
		SearchKeyDraft:     ex.providerSearchKeyDraft,
		SearchKeyRemoving:  ex.providerSearchKeyRemoving,
		SearchBaseURLDraft: ex.providerSearchBaseURLDraft,
		SearchBaseURLSet:   searchBaseURLSet,
		Dirty:              pg.isModelsDirtyLocked(false),
		Busy:               ex.modelsBusy,
		Error:              ex.modelsErr,
		Notice:             ex.modelsNotice,
		OnVerifyProvider:   func(id, picker string) { pg.openProviderKey(s, id, picker) },
		UndoScene:          ex.modelsUndoScene,
		OnUndoSwitch: func() {
			pg.extraMu.Lock()
			sc, prev := ex.modelsUndoScene, ex.modelsUndoBinding
			pg.extraMu.Unlock()
			if sc != "" {
				pg.switchModel(s, sc, prev, true)
			}
		},
		OnBind:         func(scene protocol.ProviderScene, b protocol.ProviderBinding) { pg.switchModel(s, scene, b, false) },
		OnClearBinding: func(scene protocol.ProviderScene) { pg.switchModel(s, scene, protocol.ProviderBinding{}, false) },
		OnFallbackAdd: func(scene protocol.ProviderScene, b protocol.ProviderBinding) {
			pg.extraMu.Lock()
			idx := pg.ensureScenePolicyIndexLocked(scene)
			ex.providerPolicies[idx].Fallbacks = append(ex.providerPolicies[idx].Fallbacks, b)
			ex.modelsNotice = ""
			pg.extraMu.Unlock()
			pg.saveModels(s, func() { pg.flashAutosave(s, "") })
		},
		OnFallbackMove: func(scene protocol.ProviderScene, index, delta int) {
			changed := false
			pg.extraMu.Lock()
			idx := pg.ensureScenePolicyIndexLocked(scene)
			fbs := ex.providerPolicies[idx].Fallbacks
			next := index + delta
			if index >= 0 && index < len(fbs) && next >= 0 && next < len(fbs) {
				fbs[index], fbs[next] = fbs[next], fbs[index]
				ex.modelsNotice = ""
				changed = true
			}
			pg.extraMu.Unlock()
			if changed {
				pg.saveModels(s, func() { pg.flashAutosave(s, "") })
			}
		},
		OnFallbackRemove: func(scene protocol.ProviderScene, index int) {
			changed := false
			pg.extraMu.Lock()
			idx := pg.ensureScenePolicyIndexLocked(scene)
			fbs := ex.providerPolicies[idx].Fallbacks
			if index >= 0 && index < len(fbs) {
				ex.providerPolicies[idx].Fallbacks = append(fbs[:index], fbs[index+1:]...)
				ex.modelsNotice = ""
				changed = true
			}
			pg.extraMu.Unlock()
			if changed {
				pg.saveModels(s, func() { pg.flashAutosave(s, "") })
			}
		},
		OnSelectEngine: func(engine protocol.WebSearchEngine) {
			pg.extraMu.Lock()
			ex.providerSearchEngine = engine
			ex.modelsNotice = ""
			pg.extraMu.Unlock()
			if engine == protocol.WebSearchEngineAuto {
				pg.saveModels(s, func() { pg.flashAutosave(s, "") })
			} else {
				ex.modelsDirtySig.Set(true)
				s.Bump()
			}
		},
		OnRemoveSearchKey: func(removing bool) {
			pg.extraMu.Lock()
			ex.providerSearchKeyRemoving = removing
			ex.modelsNotice = ""
			pg.extraMu.Unlock()
			ex.modelsDirtySig.Set(true)
			s.Bump()
		},
		OnSave: func() { pg.saveModels(s, func() { pg.flashAutosave(s, "") }) },
		OnUndo: func() { pg.undoModels(s) },
		OnFix:  func(tab string, _ protocol.Missing) { pg.requestSelectTab(s, tab) },
	}
	pg.extraMu.Unlock()
	ModelsPolicyPanel(p, props)
}
