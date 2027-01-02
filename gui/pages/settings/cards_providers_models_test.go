package settings_test

import (
	"fmt"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/pages/settings"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/locales"
)

// --- fixtures ---------------------------------------------------------------

func pmStr(s string) *string { return &s }
func pmI64(n int64) *int64   { return &n }

func pmKey(src protocol.KeySource, hint string) protocol.KeyStatus {
	return protocol.KeyStatus{Source: &src, Hint: &hint}
}

func pmModel(id string, ctx int64, caps ...protocol.ModelCapability) protocol.ProviderModel {
	m := protocol.ProviderModel{Id: id, Owner: "test", Capabilities: caps}
	if ctx > 0 {
		m.ContextWindow = pmI64(ctx)
	}
	return m
}

const pmVerifyErr = "401 Unauthorized: invalid api key"

func pmProviders() []protocol.Provider {
	return []protocol.Provider{
		{
			Id: "deepseek", Name: "DeepSeek", Kind: protocol.ProviderKindDeepSeek, Enabled: true,
			Key:          pmKey(protocol.KeySourceSettings, "…a1b2"),
			Verification: &protocol.ProviderVerification{Status: protocol.ProviderVerificationStatusVerified},
			Models: []protocol.ProviderModel{
				pmModel("deepseek-chat", 128_000, protocol.ModelCapabilityChat),
				pmModel("deepseek-reasoner", 1_000_000, protocol.ModelCapabilityChat, protocol.ModelCapabilityVision),
			},
		},
		{
			Id: "openai", Name: "OpenAI", Kind: protocol.ProviderKindOpenAi, Enabled: true,
			Key:          pmKey(protocol.KeySourceSettings, "…zz99"),
			Verification: &protocol.ProviderVerification{Status: protocol.ProviderVerificationStatusFailed, Error: pmStr(pmVerifyErr)},
		},
		{
			Id: "openai-2", Name: "OpenAI #2", Kind: protocol.ProviderKindOpenAi, Enabled: true,
			Verification: &protocol.ProviderVerification{Status: protocol.ProviderVerificationStatusVerified},
			Key:          pmKey(protocol.KeySourceSettings, "…q7q7"), BaseUrl: pmStr("https://proxy.example/v1"),
			Models: []protocol.ProviderModel{
				pmModel("gpt-5", 400_000, protocol.ModelCapabilityChat, protocol.ModelCapabilityVision),
				pmModel("gpt-image-1", 0, protocol.ModelCapabilityImage),
			},
		},
		{
			Id: "minimax", Name: "MiniMax", Kind: protocol.ProviderKindMiniMax, Enabled: true,
			Key:          pmKey(protocol.KeySourceConfig, ""),
			Verification: &protocol.ProviderVerification{Status: protocol.ProviderVerificationStatusVerified},
			Models: []protocol.ProviderModel{
				pmModel("speech-02", 0, protocol.ModelCapabilityTts),
				pmModel("asr-1", 0, protocol.ModelCapabilityAsr),
				pmModel("realtime-1", 0, protocol.ModelCapabilityRealtime),
			},
		},
		{Id: "moss", Name: "MOSS", Kind: protocol.ProviderKindMoss},
	}
}

func pmReadiness() map[protocol.Feature]protocol.Readiness {
	miss := protocol.MissingBinding
	return map[protocol.Feature]protocol.Readiness{
		protocol.FeatureOrchestrator: {Ready: true},
		protocol.FeatureImage:        {Ready: false, Missing: &miss},
	}
}

// signalBank hands out one stable signal per key; it is created before the tester runs.
type pmStringBank map[string]*myui.Signal[string]

func (b pmStringBank) source() settings.FieldSource {
	return func(k string) *myui.Signal[string] { return b[k] }
}

type pmBoolBank map[string]*myui.Signal[bool]

func (b pmBoolBank) source() settings.BoolSource {
	return func(k string) *myui.Signal[bool] { return b[k] }
}

func pmClean(t *testing.T, tt *myui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tt.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func pmClick(t *testing.T, tt *myui.Tester, labels ...string) {
	t.Helper()
	for _, l := range labels {
		if err := tt.Click(l); err != nil {
			t.Fatalf("click %s: %v", l, err)
		}
		tt.Frame()
	}
}

func pmFind(t *testing.T, tt *myui.Tester, labels ...string) {
	t.Helper()
	for _, l := range labels {
		if _, ok := tt.Find(l); !ok {
			t.Fatalf("expected %q on screen", l)
		}
	}
}

func pmMissing(t *testing.T, tt *myui.Tester, labels ...string) {
	t.Helper()
	for _, l := range labels {
		if _, ok := tt.Find(l); ok {
			t.Fatalf("did not expect %q on screen", l)
		}
	}
}

// --- ModelProvidersPanel ------------------------------------------------------

func TestModelProvidersPanelRendersGroupsAndCards(t *testing.T) {
	providers := pmProviders()
	keys, urls, names := pmStringBank{}, pmStringBank{}, pmStringBank{}
	enabled := pmBoolBank{}
	for _, prov := range providers {
		keys[prov.Id], urls[prov.Id], names[prov.Id] = myui.NewSignal(""), myui.NewSignal(""), myui.NewSignal(prov.Name)
		enabled[prov.Id] = myui.NewSignal(prov.Enabled)
	}
	addOpen := myui.NewSignal(false)

	tt := myui.NewTester(func() {
		settings.ModelProvidersPanel(design.LightPalette, settings.ModelProvidersPanelProps{
			Providers: providers, Readiness: pmReadiness(),
			KeyDrafts: keys.source(), BaseURLDrafts: urls.source(), NameDrafts: names.source(), EnabledDrafts: enabled.source(),
			AddOpen: addOpen, RemovingKeys: map[string]bool{"openai-2": true}, VerifyingID: "deepseek",
		})
	}, 900, 4200)
	defer tt.Close()
	tt.Frame()

	pmFind(t, tt, "settings-providers", "readiness",
		"provider-card-deepseek", "provider-card-openai", "provider-card-openai-2", "provider-card-minimax", "provider-card-moss",
		"provider-enabled-deepseek", "provider-key-deepseek", "provider-baseurl-openai-2", "provider-name-moss",
		"provider-verify-error-openai", "provider-models-deepseek", "provider-model-deepseek-deepseek-reasoner",
		"provider-status-openai", "provider-key-openai-2-status",
	)
	// Failed verification surfaces the server error text.
	if !tt.HasText(pmVerifyErr) {
		t.Fatalf("expected verify error %q, texts=%v", pmVerifyErr, tt.Texts())
	}
	// Non-builtin providers are removable; built-in deepseek/moss are protected.
	pmFind(t, tt, "provider-remove-openai", "provider-remove-openai-2", "provider-remove-minimax")
	pmMissing(t, tt, "provider-remove-deepseek", "provider-remove-moss", "provider-verify-error-deepseek", "provider-add-picker")
	// Context windows and capabilities are summarised on model chips.
	if !tt.HasText("1M") || !tt.HasText("128k") {
		t.Fatalf("expected context windows on chips, texts=%v", tt.Texts())
	}
	// Staged key removal and an in-flight verification are reflected in the card.
	if !tt.HasText(locales.SettingsWillBeRemoved()) || !tt.HasText(locales.SettingsVerifying()) {
		t.Fatalf("expected removal + verifying copy, texts=%v", tt.Texts())
	}
	pmMissing(t, tt, "providers-savebar")

	// Idle group holds moss only; active group holds the rest (order: active then idle).
	activeY, _ := tt.Find("provider-card-minimax")
	idleY, _ := tt.Find("provider-card-moss")
	if !(idleY.Y > activeY.Y) {
		t.Fatalf("idle card should be rendered below active ones: active=%v idle=%v", activeY, idleY)
	}

	// Add Provider opens the 14-kind picker with left-aligned icons and labels.
	pmClick(t, tt, "provider-add")
	if !addOpen.Peek() {
		t.Fatalf("add picker should be open")
	}
	img := tt.Image()
	baseOff := -1
	var baseKind protocol.ProviderKind
	for _, k := range protocol.AllProviderKinds {
		r, ok := tt.Find("provider-add-" + string(k))
		if !ok {
			t.Fatalf("expected %q on screen", "provider-add-"+string(k))
		}
		off := -1
		bg := img.RGBAAt(int(r.X)+1, int(r.Y)+int(r.H)/2)
		for x := int(r.X) + 1; x < int(r.X+r.W)-1 && off < 0; x++ {
			for y := int(r.Y) + 2; y < int(r.Y+r.H)-2; y++ {
				c := img.RGBAAt(x, y)
				dr, dg, db := int(c.R)-int(bg.R), int(c.G)-int(bg.G), int(c.B)-int(bg.B)
				if dr*dr+dg*dg+db*db > 400 {
					off = x - int(r.X)
					break
				}
			}
		}
		if off < 0 {
			t.Fatalf("expected painted content in provider-add-%s", k)
		}
		if baseOff < 0 {
			baseOff, baseKind = off, k
		} else if off-baseOff > 4 || baseOff-off > 4 {
			t.Fatalf("expected provider-add picker rows left-aligned: %s off=%d vs %s off=%d", baseKind, baseOff, k, off)
		}
	}
	pmClean(t, tt)
}

func TestModelProvidersPanelCallbacks(t *testing.T) {
	providers := pmProviders()
	keys, urls, names := pmStringBank{}, pmStringBank{}, pmStringBank{}
	enabled := pmBoolBank{}
	for _, prov := range providers {
		keys[prov.Id], urls[prov.Id], names[prov.Id] = myui.NewSignal(""), myui.NewSignal(""), myui.NewSignal(prov.Name)
		enabled[prov.Id] = myui.NewSignal(prov.Enabled)
	}
	addOpen := myui.NewSignal(false)

	var added protocol.ProviderKind
	var removedProv, verified, keyID string
	var keyRemoving bool
	var saved, undone, fixed int
	var fixTab string

	tt := myui.NewTester(func() {
		settings.ModelProvidersPanel(design.LightPalette, settings.ModelProvidersPanelProps{
			Providers: providers, Readiness: pmReadiness(),
			KeyDrafts: keys.source(), BaseURLDrafts: urls.source(), NameDrafts: names.source(), EnabledDrafts: enabled.source(),
			AddOpen: addOpen, Dirty: true,
			OnAddProvider:    func(k protocol.ProviderKind) { added = k },
			OnRemoveProvider: func(id string) { removedProv = id },
			OnRemoveKey:      func(id string, r bool) { keyID, keyRemoving = id, r },
			OnVerify:         func(id string) { verified = id },
			OnSave:           func() { saved++ },
			OnUndo:           func() { undone++ },
			OnFix:            func(tab string, _ protocol.Missing) { fixed++; fixTab = tab },
		})
	}, 900, 4200)
	defer tt.Close()
	tt.Frame()

	pmClick(t, tt, "provider-add", "provider-add-anthropic")
	if added != protocol.ProviderKindAnthropic {
		t.Fatalf("OnAddProvider = %q", added)
	}
	if addOpen.Peek() {
		t.Fatalf("picker should close after choosing a provider kind")
	}
	pmMissing(t, tt, "provider-add-picker")

	pmClick(t, tt, "provider-remove-openai-2")
	if removedProv != "openai-2" {
		t.Fatalf("OnRemoveProvider = %q", removedProv)
	}
	pmClick(t, tt, "provider-verify-openai")
	if verified != "openai" {
		t.Fatalf("OnVerify = %q", verified)
	}
	pmClick(t, tt, "provider-key-deepseek-remove")
	if keyID != "deepseek" || !keyRemoving {
		t.Fatalf("OnRemoveKey = (%q,%v)", keyID, keyRemoving)
	}

	// Enable switch toggles the caller-owned draft.
	pmClick(t, tt, "provider-enabled-moss")
	if !enabled["moss"].Peek() {
		t.Fatalf("moss switch should be on")
	}
	pmClick(t, tt, "provider-enabled-deepseek")
	if enabled["deepseek"].Peek() {
		t.Fatalf("deepseek switch should be off")
	}

	// A "binding" readiness gap on the providers tab links to Models.
	pmClick(t, tt, "readiness-fix")
	if fixed != 1 || fixTab != "models" {
		t.Fatalf("OnFix tab=%q calls=%d", fixTab, fixed)
	}

	pmFind(t, tt, "providers-savebar")
	pmClick(t, tt, "providers-undo", "providers-save")
	if saved != 1 || undone != 1 {
		t.Fatalf("save=%d undo=%d", saved, undone)
	}
	pmClean(t, tt)
}

func TestModelProvidersPanelSaveBarStatesAndEmpty(t *testing.T) {
	tt := myui.NewTester(func() {
		settings.ModelProvidersPanel(design.LightPalette, settings.ModelProvidersPanelProps{
			Error: "save failed: revision conflict",
		})
	}, 900, 900)
	defer tt.Close()
	tt.Frame()
	pmFind(t, tt, "providers-empty", "providers-savebar", "providers-error", "provider-add-picker")
	if !tt.HasText("save failed: revision conflict") {
		t.Fatalf("missing save error, texts=%v", tt.Texts())
	}
	pmClean(t, tt)
}

// --- ModelsPolicyPanel --------------------------------------------------------

func pmPolicies() []protocol.ProviderScenePolicy {
	pol := make([]protocol.ProviderScenePolicy, 0, len(protocol.AllProviderScenes))
	for _, s := range protocol.AllProviderScenes {
		pol = append(pol, protocol.ProviderScenePolicy{Scene: s, Fallbacks: []protocol.ProviderBinding{}})
	}
	on := true
	pol[0].WebSearch = &on
	pol[0].Fallbacks = []protocol.ProviderBinding{
		{Provider: "openai-2", Model: "gpt-5"},
		{Provider: "deepseek", Model: "deepseek-chat"},
		{Provider: "deepseek", Model: "deepseek-reasoner"},
	}
	return pol
}

func pmBindings() map[protocol.ProviderScene]protocol.ProviderBinding {
	return settings.BindingsFromStatus(protocol.ProviderStatus{
		Orchestrator: &protocol.ProviderBinding{Provider: "deepseek", Model: "deepseek-chat"},
		Speech:       &protocol.ProviderBinding{Provider: "minimax", Model: "speech-02"},
	})
}

func pmPickerSources() (pmBoolBank, pmStringBank) {
	open, query := pmBoolBank{}, pmStringBank{}
	for _, s := range protocol.AllProviderScenes {
		for _, mode := range []string{"bind", "fallback"} {
			k := string(s) + ":" + mode
			open[k], query[k] = myui.NewSignal(false), myui.NewSignal("")
		}
	}
	return open, query
}

func TestModelsPolicyPanelCoversAllScenesAndBindings(t *testing.T) {
	open, query := pmPickerSources()
	webSearch := myui.NewSignal(true)

	tt := myui.NewTester(func() {
		settings.ModelsPolicyPanel(design.LightPalette, settings.ModelsPolicyPanelProps{
			Providers: pmProviders(), Readiness: pmReadiness(), Bindings: pmBindings(), Policies: pmPolicies(),
			PickerOpen: open.source(), PickerQuery: query.source(), WebSearchOn: webSearch,
			SearchEngine: protocol.WebSearchEngineAuto,
		})
	}, 900, 5200)
	defer tt.Close()
	tt.Frame()

	pmFind(t, tt, "settings-models", "readiness", "models-websearch")
	for _, s := range protocol.AllProviderScenes {
		pmFind(t, tt, "models-scene-"+string(s), "models-binding-"+string(s), "models-pick-"+string(s), "models-fallback-add-"+string(s))
	}
	// Bound scenes show connection + model; unbound ones say so; only bound scenes offer Clear.
	if !tt.HasText("DeepSeek · deepseek-chat") || !tt.HasText("MiniMax · speech-02") || !tt.HasText(locales.SettingsNotSet()) {
		t.Fatalf("binding tags missing, texts=%v", tt.Texts())
	}
	pmFind(t, tt, "models-clear-orchestrator", "models-clear-speech")
	pmMissing(t, tt, "models-clear-polish", "models-clear-image")
	// Three ordered fallbacks on the orchestrator: no "up" on the first, no "down" on the last.
	pmFind(t, tt, "models-fallback-orchestrator-0", "models-fallback-orchestrator-2",
		"models-fallback-down-orchestrator-0", "models-fallback-up-orchestrator-2")
	pmMissing(t, tt, "models-fallback-up-orchestrator-0", "models-fallback-down-orchestrator-2", "models-fallback-polish-0")
	// Auto engine needs neither a key nor a base URL.
	pmFind(t, tt, "models-search-engine-auto", "models-search-engine-searxng")
	pmMissing(t, tt, "models-search-key", "models-search-baseurl", "models-savebar", "models-picker-orchestrator:bind")
	pmClean(t, tt)
}

func TestModelsPolicyPanelBindPickerFiltersByCapability(t *testing.T) {
	open, query := pmPickerSources()
	var boundScene protocol.ProviderScene
	var bound protocol.ProviderBinding
	var cleared protocol.ProviderScene

	tt := myui.NewTester(func() {
		settings.ModelsPolicyPanel(design.LightPalette, settings.ModelsPolicyPanelProps{
			Providers: pmProviders(), Bindings: pmBindings(), Policies: pmPolicies(),
			PickerOpen: open.source(), PickerQuery: query.source(),
			OnBind:         func(s protocol.ProviderScene, b protocol.ProviderBinding) { boundScene, bound = s, b },
			OnClearBinding: func(s protocol.ProviderScene) { cleared = s },
		})
	}, 900, 5200)
	defer tt.Close()
	tt.Frame()

	// Image picker lists only image-capable models.
	pmClick(t, tt, "models-pick-image")
	if !open["image:bind"].Peek() {
		t.Fatalf("image picker should open")
	}
	pmFind(t, tt, "models-picker-image:bind", "models-option-image-openai-2-gpt-image-1")
	pmMissing(t, tt, "models-option-image-openai-2-gpt-5", "models-option-image-deepseek-deepseek-chat")

	// Orchestrator picker lists chat models of enabled connections only (moss is idle, openai has none).
	pmClick(t, tt, "models-pick-orchestrator")
	pmFind(t, tt, "models-option-orchestrator-deepseek-deepseek-reasoner", "models-option-orchestrator-openai-2-gpt-5")
	pmMissing(t, tt, "models-option-orchestrator-minimax-speech-02")

	// Typing in the filter narrows the options.
	pmClick(t, tt, "models-filter-orchestrator:bind")
	tt.Type("gpt")
	tt.Frame()
	if got := query["orchestrator:bind"].Peek(); got != "gpt" {
		t.Fatalf("filter signal = %q", got)
	}
	pmFind(t, tt, "models-option-orchestrator-openai-2-gpt-5")
	pmMissing(t, tt, "models-option-orchestrator-deepseek-deepseek-reasoner")

	pmClick(t, tt, "models-option-orchestrator-openai-2-gpt-5")
	if boundScene != protocol.ProviderSceneOrchestrator || bound != (protocol.ProviderBinding{Provider: "openai-2", Model: "gpt-5"}) {
		t.Fatalf("OnBind = (%q, %+v)", boundScene, bound)
	}
	if open["orchestrator:bind"].Peek() {
		t.Fatalf("picker should close after choosing")
	}
	pmMissing(t, tt, "models-picker-orchestrator:bind")

	pmClick(t, tt, "models-clear-speech")
	if cleared != protocol.ProviderSceneSpeech {
		t.Fatalf("OnClearBinding = %q", cleared)
	}
	pmClean(t, tt)
}

func TestModelsPolicyPanelFallbackAddMoveRemove(t *testing.T) {
	open, query := pmPickerSources()
	type move struct {
		scene        protocol.ProviderScene
		index, delta int
	}
	var added protocol.ProviderBinding
	var addedScene protocol.ProviderScene
	var moves []move
	var removed []move

	tt := myui.NewTester(func() {
		settings.ModelsPolicyPanel(design.LightPalette, settings.ModelsPolicyPanelProps{
			Providers: pmProviders(), Bindings: pmBindings(), Policies: pmPolicies(),
			PickerOpen: open.source(), PickerQuery: query.source(),
			OnFallbackAdd:    func(s protocol.ProviderScene, b protocol.ProviderBinding) { addedScene, added = s, b },
			OnFallbackMove:   func(s protocol.ProviderScene, i, d int) { moves = append(moves, move{s, i, d}) },
			OnFallbackRemove: func(s protocol.ProviderScene, i int) { removed = append(removed, move{s, i, 0}) },
		})
	}, 900, 5200)
	defer tt.Close()
	tt.Frame()

	pmClick(t, tt, "models-fallback-add-transcription")
	pmFind(t, tt, "models-picker-transcription:fallback", "models-fb-option-transcription-minimax-asr-1")
	pmClick(t, tt, "models-fb-option-transcription-minimax-asr-1")
	if addedScene != protocol.ProviderSceneTranscription || added != (protocol.ProviderBinding{Provider: "minimax", Model: "asr-1"}) {
		t.Fatalf("OnFallbackAdd = (%q, %+v)", addedScene, added)
	}

	pmClick(t, tt, "models-fallback-down-orchestrator-0", "models-fallback-up-orchestrator-2", "models-fallback-remove-orchestrator-1")
	if len(moves) != 2 || moves[0] != (move{protocol.ProviderSceneOrchestrator, 0, 1}) || moves[1] != (move{protocol.ProviderSceneOrchestrator, 2, -1}) {
		t.Fatalf("OnFallbackMove = %+v", moves)
	}
	if len(removed) != 1 || removed[0] != (move{protocol.ProviderSceneOrchestrator, 1, 0}) {
		t.Fatalf("OnFallbackRemove = %+v", removed)
	}
	// Bound and fallback pickers are independent.
	if open["transcription:bind"].Peek() {
		t.Fatalf("bind picker must stay closed")
	}
	pmClean(t, tt)
}

func TestModelsPolicyPanelWebSearchEngineAndSave(t *testing.T) {
	open, query := pmPickerSources()
	webSearch := myui.NewSignal(false)
	engine := myui.NewSignal(protocol.WebSearchEngineAuto)
	searchKey, searchURL := myui.NewSignal(""), myui.NewSignal("")
	var removing, saved, undone int
	var picked []protocol.WebSearchEngine

	tt := myui.NewTester(func() {
		myui.Dynamic(func() {
			settings.ModelsPolicyPanel(design.LightPalette, settings.ModelsPolicyPanelProps{
				Providers: pmProviders(), Bindings: pmBindings(), Policies: pmPolicies(),
				PickerOpen: open.source(), PickerQuery: query.source(), WebSearchOn: webSearch,
				SearchEngine:    engine.Get(),
				SearchKeyStatus: pmKey(protocol.KeySourceSettings, "…tvly"),
				SearchKeyDraft:  searchKey, SearchBaseURLDraft: searchURL,
				Dirty: true,
				OnSelectEngine: func(e protocol.WebSearchEngine) {
					picked = append(picked, e)
					engine.Set(e)
				},
				OnRemoveSearchKey: func(r bool) {
					if r {
						removing++
					}
				},
				OnSave: func() { saved++ },
				OnUndo: func() { undone++ },
			})
		})
	}, 900, 5600)
	defer tt.Close()
	tt.Frame()

	pmClick(t, tt, "models-websearch")
	if !webSearch.Peek() {
		t.Fatalf("web search toggle should be on")
	}

	pmMissing(t, tt, "models-search-key", "models-search-baseurl")
	pmClick(t, tt, "models-search-engine-tavily")
	pmFind(t, tt, "models-search-key", "models-search-key-status")
	pmMissing(t, tt, "models-search-baseurl")
	pmClick(t, tt, "models-search-key-remove")
	if removing != 1 {
		t.Fatalf("OnRemoveSearchKey calls = %d", removing)
	}

	pmClick(t, tt, "models-search-engine-searxng")
	pmFind(t, tt, "models-search-baseurl")
	pmMissing(t, tt, "models-search-key")
	if len(picked) != 2 || picked[0] != protocol.WebSearchEngineTavily || picked[1] != protocol.WebSearchEngineSearxng {
		t.Fatalf("OnSelectEngine = %v", picked)
	}

	pmFind(t, tt, "models-savebar")
	pmClick(t, tt, "models-undo", "models-save")
	if saved != 1 || undone != 1 {
		t.Fatalf("save=%d undo=%d", saved, undone)
	}
	for _, e := range protocol.AllWebSearchEngines {
		pmFind(t, tt, fmt.Sprintf("models-search-engine-%s", e))
	}
	pmClean(t, tt)
}

func TestModelsPolicyPanelBaseURLShownForSavedValue(t *testing.T) {
	open, query := pmPickerSources()
	searchURL := myui.NewSignal("https://search.example")
	tt := myui.NewTester(func() {
		settings.ModelsPolicyPanel(design.LightPalette, settings.ModelsPolicyPanelProps{
			Providers: pmProviders(), Policies: pmPolicies(),
			PickerOpen: open.source(), PickerQuery: query.source(),
			SearchEngine: protocol.WebSearchEngineBrave, SearchKeyDraft: myui.NewSignal(""), SearchBaseURLDraft: searchURL, SearchBaseURLSet: true,
			Notice: "Saved",
		})
	}, 900, 5200)
	defer tt.Close()
	tt.Frame()
	pmFind(t, tt, "models-search-baseurl", "models-search-key", "models-savebar", "models-notice")
	pmClean(t, tt)
}

func TestProvidersCustomModelAddRemoveAndPrimaryChatFlow(t *testing.T) {
	customProv := protocol.Provider{
		Id: "custom", Name: "Relay Hub", Kind: protocol.ProviderKindCustomOpenAi, Enabled: true,
		Key:          pmKey(protocol.KeySourceSettings, "…9999"),
		Verification: &protocol.ProviderVerification{Status: protocol.ProviderVerificationStatusVerified},
		Models:       nil,
	}
	providers := []protocol.Provider{customProv}

	// 1. Single Custom OpenAI provider can be removed, shows empty-models hint, and supports adding a model ID.
	keys, urls, names, addModels := pmStringBank{}, pmStringBank{}, pmStringBank{}, pmStringBank{}
	enabled := pmBoolBank{}
	keys["custom"], urls["custom"], names["custom"], addModels["custom"] = myui.NewSignal(""), myui.NewSignal(""), myui.NewSignal("Relay Hub"), myui.NewSignal("claude-opus-4-6")
	enabled["custom"] = myui.NewSignal(true)
	var addedProv, addedModel, removedProv string
	ttProv := myui.NewTester(func() {
		settings.ModelProvidersPanel(design.LightPalette, settings.ModelProvidersPanelProps{
			Providers:         providers,
			KeyDrafts:         keys.source(),
			BaseURLDrafts:     urls.source(),
			NameDrafts:        names.source(),
			CustomModelDrafts: addModels.source(),
			EnabledDrafts:     enabled.source(),
			OnAddModel:        func(id, mid string) { addedProv, addedModel = id, mid },
			OnRemoveProvider:  func(id string) { removedProv = id },
		})
	}, 900, 1200)
	defer ttProv.Close()
	ttProv.Frame()

	pmFind(t, ttProv, "provider-remove-custom", "provider-models-empty-custom")
	pmClick(t, ttProv, "provider-add-model-btn-custom")
	if addedProv != "custom" || addedModel != "claude-opus-4-6" {
		t.Fatalf("OnAddModel = (%q, %q), want (custom, claude-opus-4-6)", addedProv, addedModel)
	}
	pmClick(t, ttProv, "provider-remove-custom")
	if removedProv != "custom" {
		t.Fatalf("OnRemoveProvider = %q, want custom", removedProv)
	}
	pmClean(t, ttProv)

	// 2. When a verified custom provider has 0 models, Primary Chat prompts jumping to that provider to add models.
	open, query := pmPickerSources()
	var jumpProv string
	ttEmpty := myui.NewTester(func() {
		settings.ModelsPolicyPanel(design.LightPalette, settings.ModelsPolicyPanelProps{
			Providers:        providers,
			PickerOpen:       open.source(),
			PickerQuery:      query.source(),
			OnVerifyProvider: func(id, _ string) { jumpProv = id },
		})
	}, 900, 1600)
	defer ttEmpty.Close()
	ttEmpty.Frame()

	pmClick(t, ttEmpty, "models-pick-orchestrator")
	pmClick(t, ttEmpty, "models-add-models-custom")
	if jumpProv != "custom" {
		t.Fatalf("jumpProv = %q, want custom", jumpProv)
	}
	pmClean(t, ttEmpty)

	// 3. Once the model is added under the provider, Primary Chat picks it cleanly.
	providersWithModel := []protocol.Provider{{
		Id: "custom", Name: "Relay Hub", Kind: protocol.ProviderKindCustomOpenAi, Enabled: true,
		Key:          pmKey(protocol.KeySourceSettings, "…9999"),
		Verification: &protocol.ProviderVerification{Status: protocol.ProviderVerificationStatusVerified},
		Models:       []protocol.ProviderModel{{Id: "claude-opus-4-6", Owner: "custom", Capabilities: []protocol.ModelCapability{protocol.ModelCapabilityChat}}},
	}}
	open2, query2 := pmPickerSources()
	var bound protocol.ProviderBinding
	ttModels := myui.NewTester(func() {
		settings.ModelsPolicyPanel(design.LightPalette, settings.ModelsPolicyPanelProps{
			Providers:   providersWithModel,
			PickerOpen:  open2.source(),
			PickerQuery: query2.source(),
			OnBind:      func(_ protocol.ProviderScene, b protocol.ProviderBinding) { bound = b },
		})
	}, 900, 1600)
	defer ttModels.Close()
	ttModels.Frame()

	pmClick(t, ttModels, "models-pick-orchestrator")
	pmClick(t, ttModels, "models-option-orchestrator-custom-claude-opus-4-6")
	if bound != (protocol.ProviderBinding{Provider: "custom", Model: "claude-opus-4-6"}) {
		t.Fatalf("primary chat bind = %+v, want {custom claude-opus-4-6}", bound)
	}
	pmClean(t, ttModels)
}
