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

	shell.RequestServer(s, "provider-source-load", 5*time.Second, protocol.EndpointProviderGet, nil, func(ps protocol.ProviderStatus, err error) {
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
		s.MarkDirty()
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
	s.MarkDirty()

	shell.RequestServer(s, "provider-verify-"+id, 15*time.Second, protocol.EndpointProviderVerify, protocol.ProviderVerifyRequest{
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
		s.MarkDirty()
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
		s.MarkDirty()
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
			s.MarkDirty()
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
					for _, item := range choices {
						design.ActionButton(pmProviderTitle(item), design.ButtonSecondary, p).Label("onboarding-provider-" + item.Id).OnClick(func() { pg.openProviderKey(s, item.Id, "") })
					}
				})
			}
		})
}

// providerModelChipLimit caps the discovered-model chips drawn per provider card;
// the remainder is summarised as "+N more".
const providerModelChipLimit = 12

// ModelProvidersPanelProps configures the pure Model Providers settings panel.
//
// Every signal is caller-owned: per-provider drafts are resolved through FieldSource /
// BoolSource keyed by the provider ID, and the panel never allocates signals while rendering.
type ModelProvidersPanelProps struct {
	Zh        bool
	Providers []protocol.Provider
	Readiness map[protocol.Feature]protocol.Readiness

	// KeyDrafts, BaseURLDrafts, NameDrafts and CustomModelDrafts are keyed by provider ID.
	// EnabledDrafts is the per-provider enable switch (keyed by provider ID).
	KeyDrafts         FieldSource
	BaseURLDrafts     FieldSource
	NameDrafts        FieldSource
	CustomModelDrafts FieldSource
	EnabledDrafts     BoolSource

	// AddOpen expands the provider kind picker under the Add Provider button.
	// When nil the picker is always shown.
	AddOpen *myui.Signal[bool]

	// ExpandedID enables compact accordion mode when non-nil: only the provider matching
	// ExpandedID.Get() expands its inline key/URL editor drawer (nil renders all cards open).
	ExpandedID *myui.Signal[string]

	FocusID      string
	FailedID     string
	RemovingKeys map[string]bool // provider ID -> saved key staged for removal
	VerifyingID  string          // provider currently being verified ("" = none)

	Dirty  bool
	Busy   bool
	Error  string
	Notice string

	OnAddProvider    func(kind protocol.ProviderKind)
	OnRemoveProvider func(id string)
	OnRemoveKey      func(id string, removing bool)
	OnToggleEnabled  func(id string, enabled bool)
	OnAddModel       func(id, modelID string)
	OnRemoveModel    func(id, modelID string)
	OnVerify         func(id string)
	OnSave           func()
	OnUndo           func()
	OnFix            func(tab string, missing protocol.Missing)
}

var providerKindNames = map[protocol.ProviderKind]string{
	protocol.ProviderKindDeepSeek:     "DeepSeek",
	protocol.ProviderKindMiniMax:      "MiniMax",
	protocol.ProviderKindMoss:         "MOSS",
	protocol.ProviderKindKimi:         "Kimi",
	protocol.ProviderKindOpenRouter:   "OpenRouter",
	protocol.ProviderKindQwen:         "Qwen",
	protocol.ProviderKindZhipu:        "Zhipu",
	protocol.ProviderKindSiliconFlow:  "SiliconFlow",
	protocol.ProviderKindDoubao:       "Doubao",
	protocol.ProviderKindOpenAi:       "OpenAI",
	protocol.ProviderKindAnthropic:    "Anthropic",
	protocol.ProviderKindGemini:       "Gemini",
	protocol.ProviderKindGrok:         "Grok",
	protocol.ProviderKindCustomOpenAi: "Custom OpenAI",
}

// ProviderKindName returns the human brand name of a provider kind.
func ProviderKindName(k protocol.ProviderKind) string {
	if name, ok := providerKindNames[k]; ok {
		return name
	}
	return string(k)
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
		return fmt.Sprintf("%d", tokens)
	}
}

// pmProviderActive reports whether a provider belongs in the "Active" group.
func pmProviderActive(prov protocol.Provider) bool {
	return prov.Enabled && prov.Key.Source != nil && prov.Verification != nil && prov.Verification.Status == protocol.ProviderVerificationStatusVerified
}

func pmProviderTitle(prov protocol.Provider) string {
	if strings.TrimSpace(prov.Name) != "" {
		return prov.Name
	}
	return ProviderKindName(prov.Kind)
}

// pmVerifyTag maps the saved verification state to a concise status tag.
func pmVerifyTag(zh bool, prov protocol.Provider) (string, design.TagTone) {
	switch {
	case prov.Key.Source == nil:
		return tr(zh, "Not configured", "未配置"), design.TagToneNeutral
	case prov.Verification != nil && prov.Verification.Status == protocol.ProviderVerificationStatusVerified:
		if !prov.Enabled {
			return locales.CommonDisabled(), design.TagToneNeutral
		}
		return locales.SetupLocalVerified(), design.TagToneOk
	case prov.Verification != nil && prov.Verification.Status == protocol.ProviderVerificationStatusFailed:
		return tr(zh, "Verification failed", "验证失败"), design.TagToneBad
	case *prov.Key.Source == protocol.KeySourceConfig:
		return tr(zh, "From config", "环境变量"), design.TagToneInfo
	default:
		return tr(zh, "Unverified", "待验证"), design.TagToneWait
	}
}

func pmModelSummaryLine(zh bool, prov protocol.Provider) string {
	if len(prov.Models) == 0 {
		if prov.Key.Source == nil {
			return tr(zh, "Click to configure API key", "点击填入密钥启用")
		}
		return ""
	}
	limit := min(len(prov.Models), 3)
	names := make([]string, 0, limit)
	for i := range limit {
		names = append(names, prov.Models[i].Id)
	}
	s := strings.Join(names, ", ")
	if len(prov.Models) > limit {
		s += "…"
	}
	return s
}

// ModelProvidersPanel renders the Model Providers form: readiness, Active / Idle provider
// groups, the Add Provider picker and the sticky save bar. Root label `settings-providers`.
func ModelProvidersPanel(p design.Palette, props ModelProvidersPanelProps) {
	var active, idle []protocol.Provider
	for _, prov := range props.Providers {
		if pmProviderActive(prov) {
			active = append(active, prov)
		} else {
			idle = append(idle, prov)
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

			card := func(prov protocol.Provider, last bool) {
				pmProviderCard(p, props, prov, last)
			}
			if len(active) > 0 {
				Group(p, locales.SetupLocalVerified(), locales.SetupVerifiedCount(fmt.Sprint(len(active))), func() {
					for i, prov := range active {
						card(prov, i == len(active)-1)
					}
				})
			}
			if len(idle) > 0 {
				Group(p, locales.SetupUnverified(), tr(props.Zh, "Click any row to add an API key", "点击任意行展开配置"), func() {
					for i, prov := range idle {
						card(prov, i == len(idle)-1)
					}
				})
			}
			if len(props.Providers) == 0 {
				caption(p, tr(props.Zh, "No providers yet — add one above.", "还没有模型供应商，请先在上方添加。"), 13, 400, p.Muted).Label("providers-empty")
			}

			SaveBar(p, SaveBarProps{
				Zh: props.Zh, Dirty: props.Dirty, Busy: props.Busy, Error: props.Error, Notice: props.Notice,
				TestID: "providers", OnSave: props.OnSave, OnUndo: props.OnUndo,
			})
		})
}

// pmAddProvider renders the Add Provider button and its anchored kind Popover with brand logos.
func pmAddProvider(p design.Palette, props ModelProvidersPanelProps) {
	picker := func() {
		myui.Column().
			Label("provider-add-picker").
			Style(style.Width(style.Percent(100)), style.Gap(2)).
			Children(func() {
				for _, k := range protocol.AllProviderKinds {
					kind := k
					myui.ButtonBase().
						Label("provider-add-"+string(kind)).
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
								props.OnAddProvider(kind)
							}
						}).
						Children(func() {
							design.ProviderLogo(string(kind), 18, p)
							design.Text(ProviderKindName(kind), design.RoleBody, p, style.SingleLine(true))
						})
				}
			})
	}
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.End)).Children(func() {
			addBtn := design.ActionButtonWithIcon("add", tr(props.Zh, "Add Provider", "新增供应商"), design.ButtonSecondary, p).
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

// pmProviderCard renders one provider row (with embedded brand logo and accordion drawer when ExpandedID != nil).
func pmProviderCard(p design.Palette, props ModelProvidersPanelProps, prov protocol.Provider, last bool) {
	id := prov.Id
	attrs := []style.Attr{style.Width(style.Percent(100)), style.Gap(0)}
	if !last {
		attrs = append(attrs, style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line))
	}
	statusText, statusTone := pmVerifyTag(props.Zh, prov)
	verifying := props.VerifyingID == id
	isBuiltin := id == string(protocol.ProviderKindDeepSeek) || id == string(protocol.ProviderKindMoss)
	canRemove := !isBuiltin
	accordion := props.ExpandedID != nil

	myui.Column().Label("provider-card-" + id).Style(attrs...).Children(func() {
		// Summary row: Brand Logo, Name, Status Tag, Model Preview, Instant Enable Switch, Chevron.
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
					Style(
						style.Grow(1),
						style.MinWidth(0),
						style.Gap(10),
						style.Align(style.Center),
					)
				if accordion {
					clickHeader.Style(style.Cursor(style.CursorPointer)).OnClick(func() {
						if props.ExpandedID.Peek() == id {
							props.ExpandedID.Set("")
						} else {
							props.ExpandedID.Set(id)
						}
					})
				}
				clickHeader.Children(func() {
					design.ProviderLogo(string(prov.Kind), 22, p)
					nameCol := p.Ink
					if !pmProviderActive(prov) {
						nameCol = p.Muted
					}
					design.Text(pmProviderTitle(prov), design.RoleHeading, p, style.TextColor(nameCol), style.SingleLine(true))
					if strings.TrimSpace(prov.Name) != "" && prov.Name != ProviderKindName(prov.Kind) {
						design.Tag(ProviderKindName(prov.Kind), design.TagToneNeutral, p).Label("provider-kind-" + id)
					}
					design.Tag(statusText, statusTone, p).Label("provider-status-" + id)
					if summary := pmModelSummaryLine(props.Zh, prov); summary != "" {
						design.Ellipsis(summary, design.RoleMuted, p, style.FontSize(12), style.Grow(1), style.MinWidth(0))
					} else {
						myui.Box().Style(style.Grow(1))
					}
				})

				if sw := props.EnabledDrafts.Bind(id); sw != nil {
					swEl := design.Switch(sw, tr(props.Zh, "Enable "+pmProviderTitle(prov), "启用 "+pmProviderTitle(prov)), p).Label("provider-enabled-" + id)
					if props.OnToggleEnabled != nil {
						first := true
						myui.Watch(func() bool { return sw.Get() }, func(val, _ bool) {
							if first {
								first = false
								return
							}
							props.OnToggleEnabled(id, val)
						})
					}
					_ = swEl
				}

				if accordion {
					myui.Dynamic(func() {
						open := props.ExpandedID.Get() == id
						chev := "chevronDown"
						if open {
							chev = "chevronUp"
						}
						myui.ButtonBase().
							Style(style.Padding(4), style.Radius(design.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
							OnClick(func() {
								if props.ExpandedID.Peek() == id {
									props.ExpandedID.Set("")
								} else {
									props.ExpandedID.Set(id)
								}
							}).
							Children(func() { design.Icon(chev, 12, p.Faint) })
					})
				}
			})

		failed := prov.Verification != nil && prov.Verification.Status == protocol.ProviderVerificationStatusFailed
		if failed || props.FailedID == id {
			msg := locales.SetupVerifyInterrupted()
			if failed {
				msg = locales.SetupKeySavedFailed()
			}
			myui.Row().
				Label("provider-verify-error-"+id).
				Style(
					style.Width(style.Percent(100)), style.Padding(8, 16, 8, 16), style.Gap(8), style.Align(style.Center),
					style.Background(p.Berry.Alpha(0.1)),
				).
				Children(func() {
					design.Icon("warn", 14, p.Berry)
					myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
						caption(p, msg, 12, 400, p.Berry)
						if failed && prov.Verification.Error != nil {
							design.Ellipsis(*prov.Verification.Error, design.RoleCaption, p, style.TextColor(p.Berry), style.Width(style.Percent(100)))
						}
					})
					design.ActionButton(locales.ChatRetry(), design.ButtonSecondary, p).Label("provider-retry-" + id).Disabled(props.Busy || props.VerifyingID != "").OnClick(func() {
						if props.OnVerify != nil {
							props.OnVerify(id)
						}
					})
				})
		}

		renderDrawer := func() {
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
					InputRow(p, tr(props.Zh, "Name", "供应商名称"), "", ProviderKindName(prov.Kind), "provider-name-"+id, sig, false)
				}
				KeyRow(p, KeyRowProps{
					AutoFocus:   props.FocusID == id,
					Zh:          props.Zh,
					Title:       tr(props.Zh, "API key", "API 密钥"),
					Status:      prov.Key,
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
					urlHint := tr(props.Zh, "Leave empty for the default endpoint.", "留空使用官方默认地址")
					urlPlaceholder := "https://"
					if prov.Kind == protocol.ProviderKindCustomOpenAi {
						urlHint = tr(props.Zh, "Required for OpenAI-compatible relays (e.g. https://relay.example/v1).", "OpenAI 兼容中转必填（如 https://relay.example/v1）")
						urlPlaceholder = "https://relay.example/v1"
					}
					InputRow(p, tr(props.Zh, "Endpoint", "接口地址"), urlHint, urlPlaceholder, "provider-baseurl-"+id, sig, false)
				}

				myui.Row().Style(style.Width(style.Percent(100)), style.Padding(10, 16, 10, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
					verifyLabel := tr(props.Zh, "Save and verify", "保存并验证")
					if !prov.Enabled {
						verifyLabel = locales.SetupEnableAndCheck()
					} else if failed {
						verifyLabel = locales.SetupVerifyAgain()
					}
					if !accordion {
						verifyLabel = locales.SettingsVerify()
					}
					if verifying {
						design.Spinner(14, p.Muted)
						verifyLabel = tr(props.Zh, "Verifying…", "验证中…")
					}
					btnKind := design.ButtonSecondary
					if accordion {
						btnKind = design.ButtonPrimary
					}
					design.ActionButton(verifyLabel, btnKind, p).
						Label("provider-verify-" + id).Disabled(props.VerifyingID != "" || props.Busy).
						OnClick(func() {
							if props.OnVerify != nil && !verifying && !props.Busy {
								props.OnVerify(id)
							}
						})
					myui.Box().Style(style.Grow(1))
					if canRemove {
						design.ActionButton(tr(props.Zh, "Remove", "移除"), design.ButtonDanger, p).
							Label("provider-remove-" + id).
							OnClick(func() {
								if props.OnRemoveProvider != nil {
									props.OnRemoveProvider(id)
								}
							})
					}
				})

				myui.Box().Style(style.Padding(0, 16, 10, 16)).Children(func() {
					caption(p, tr(props.Zh, "Verification queries the free /models endpoint to discover available models (no chat tokens consumed).", "验证将请求上游免费 /models 接口发现可用模型，不消耗对话额度。"), 12, 400, p.Muted)
				})
				pmModelsSection(p, props, prov)
			})
		}

		if accordion {
			myui.Show(func() bool { return props.ExpandedID.Get() == id || verifying }, renderDrawer)
		} else {
			renderDrawer()
		}
	})
}

// pmModelsSection renders the provider's model catalog header, chips, empty guidance, and inline add-model input.
func pmModelsSection(p design.Palette, props ModelProvidersPanelProps, prov protocol.Provider) {
	if prov.Kind == protocol.ProviderKindMoss {
		pmModelChips(p, props, prov)
		return
	}
	myui.Column().
		Style(style.Width(style.Percent(100)), style.Gap(0), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line)).
		Children(func() {
			myui.Row().
				Style(style.Width(style.Percent(100)), style.Padding(10, 16, 6, 16), style.Gap(8), style.Align(style.Center)).
				Children(func() {
					design.Text(tr(props.Zh, "Models", "模型列表"), design.RoleHeading, p, style.FontSize(12))
					caption(p, fmt.Sprintf("%d", len(prov.Models)), 11, 500, p.Faint)
				})
			if len(prov.Models) > 0 {
				pmModelChips(p, props, prov)
			} else {
				myui.Box().Style(style.Padding(0, 16, 8, 16)).Children(func() {
					caption(p, tr(props.Zh, "No models yet. Click Save and verify to discover from /models, or add model IDs below.", "暂无模型。点击“保存并验证”自动从 /models 发现，或在下方手动添加模型 ID。"), 12, 400, p.Muted).
						Label("provider-models-empty-" + prov.Id)
				})
			}
			pmCustomModelInput(p, props, prov)
		})
}

// pmModelChips lists the discovered and custom models of a provider: id, capability tags, context window.
func pmModelChips(p design.Palette, props ModelProvidersPanelProps, prov protocol.Provider) {
	if len(prov.Models) == 0 {
		return
	}
	zh := props.Zh
	shown := prov.Models
	if len(shown) > providerModelChipLimit {
		shown = shown[:providerModelChipLimit]
	}
	myui.Row().
		Label("provider-models-"+prov.Id).
		Style(style.Width(style.Percent(100)), style.Padding(0, 16, 12, 16), style.Gap(6), style.Wrap(true)).
		Children(func() {
			for _, m := range shown {
				model := m
				myui.Row().
					Label("provider-model-"+prov.Id+"-"+model.Id).
					Style(
						style.Gap(6), style.Align(style.Center), style.PaddingX(8), style.Height(24),
						style.Radius(design.DefaultRadii.MD), style.Background(p.Side),
						style.BorderWidth(1), style.BorderColor(p.Line),
					).
					Children(func() {
						mono(p, model.Id, 11, p.Ink)
						for _, cp := range model.Capabilities {
							design.Tag(string(cp), pmCapabilityTone(cp), p)
						}
						if model.ContextWindow != nil && *model.ContextWindow > 0 {
							caption(p, pmContextWindow(*model.ContextWindow), 11, 400, p.Faint)
						}
						if props.OnRemoveModel != nil {
							mid := model.Id
							myui.ButtonBase().
								Label("provider-model-remove-"+prov.Id+"-"+mid).
								Style(style.Padding(2), style.Cursor(style.CursorPointer)).
								OnClick(func() { props.OnRemoveModel(prov.Id, mid) }).
								Children(func() { design.Icon("close", 10, p.Faint) })
						}
					})
			}
			if extra := len(prov.Models) - len(shown); extra > 0 {
				caption(p, tr(zh, fmt.Sprintf("+%d more", extra), fmt.Sprintf("另有 %d 个", extra)), 11, 400, p.Faint).Label("provider-models-more-" + prov.Id)
			}
		})
}

func pmCustomModelInput(p design.Palette, props ModelProvidersPanelProps, prov protocol.Provider) {
	if props.CustomModelDrafts == nil || props.OnAddModel == nil || prov.Kind == protocol.ProviderKindMoss {
		return
	}
	sig := props.CustomModelDrafts.Bind(prov.Id)
	if sig == nil {
		return
	}
	submit := func() {
		mid := strings.TrimSpace(sig.Peek())
		if mid == "" {
			return
		}
		sig.Set("")
		props.OnAddModel(prov.Id, mid)
	}
	myui.Row().
		Label("provider-custom-model-"+prov.Id).
		Style(style.Width(style.Percent(100)), style.Padding(0, 16, 12, 16), style.Gap(8), style.Align(style.Center)).
		Children(func() {
			inp := design.TextField(sig, tr(props.Zh, "Add model ID (e.g. gpt-5, claude-sonnet-4)…", "手动添加模型 ID（如 gpt-5、claude-sonnet-4）…"), p)
			inp.Label("provider-add-model-input-"+prov.Id).Style(style.Grow(1), style.MinWidth(0), style.Height(28), design.FontMono(), style.FontSize(11.5))
			inp.OnSubmit(submit)
			design.ActionButtonWithIcon("add", tr(props.Zh, "Add Model", "添加模型"), design.ButtonSecondary, p).
				Label("provider-add-model-btn-" + prov.Id).
				Disabled(props.Busy).
				OnClick(submit)
		})
}

// pmModelsFor lists the (provider, model) pairs that can serve a scene, honouring the
// scene's required capability and skipping disabled/keyless providers.
func pmModelsFor(providers []protocol.Provider, scene protocol.ProviderScene) []protocol.ProviderBinding {
	want := scene.RequiredCapability()
	var out []protocol.ProviderBinding
	for _, prov := range providers {
		if !pmProviderActive(prov) {
			continue
		}
		for _, m := range prov.Models {
			if slices.Contains(m.Capabilities, want) {
				out = append(out, protocol.ProviderBinding{Provider: prov.Id, Model: m.Id})
			}
		}
	}
	return out
}
