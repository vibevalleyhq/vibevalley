package setting

import (
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/agent/ai"
	agentruntime "vibevalley.dev/vibevalley/pkg/agent/runtime"
	"vibevalley.dev/vibevalley/pkg/agent/tools"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

func defaultMossModelForScene(scene protocol.ProviderScene) (string, bool) {
	switch scene {
	case protocol.ProviderSceneImage:
		return protocol.ImageModels[0], true
	case protocol.ProviderSceneSpeech:
		return protocol.SpeechModels[0], true
	case protocol.ProviderSceneSpeakers:
		return protocol.SpeakersModels[0], true
	case protocol.ProviderSceneVoiceDesign:
		return protocol.VoiceDesignModels[0], true
	case protocol.ProviderSceneTranscription:
		return protocol.TranscriptionModels[0], true
	case protocol.ProviderSceneUnderstanding:
		return protocol.UnderstandingModels[0], true
	case protocol.ProviderSceneVision:
		return protocol.VisionModels[0], true
	case protocol.ProviderSceneLive:
		return "moss-live-1.1", true
	default:
		return "", false
	}
}

func defaultModelsForKind(kind protocol.ProviderKind) []protocol.ProviderModel {
	chat := []protocol.ModelCapability{protocol.ModelCapabilityChat}
	switch kind {
	case protocol.ProviderKindDeepSeek:
		return []protocol.ProviderModel{
			{Id: "deepseek-chat", Owner: "deepseek", Capabilities: chat},
			{Id: "deepseek-reasoner", Owner: "deepseek", Capabilities: chat},
		}
	case protocol.ProviderKindMoss:
		return []protocol.ProviderModel{
			{Id: protocol.ImageModels[0], Owner: "moss", Capabilities: []protocol.ModelCapability{protocol.ModelCapabilityImage}},
			{Id: protocol.UnderstandingModels[0], Owner: "moss", Capabilities: []protocol.ModelCapability{protocol.ModelCapabilityVision}},
			{Id: protocol.VisionModels[0], Owner: "moss", Capabilities: []protocol.ModelCapability{protocol.ModelCapabilityVision}},
			{Id: protocol.SpeechModels[0], Owner: "moss", Capabilities: []protocol.ModelCapability{protocol.ModelCapabilityTts}},
			{Id: protocol.SpeakersModels[0], Owner: "moss", Capabilities: []protocol.ModelCapability{protocol.ModelCapabilityTts}},
			{Id: protocol.VoiceDesignModels[0], Owner: "moss", Capabilities: []protocol.ModelCapability{protocol.ModelCapabilityTts}},
			{Id: protocol.TranscriptionModels[0], Owner: "moss", Capabilities: []protocol.ModelCapability{protocol.ModelCapabilityAsr}},
			{Id: "moss-live-1.1", Owner: "moss", Capabilities: []protocol.ModelCapability{protocol.ModelCapabilityRealtime, protocol.ModelCapabilityAsr, protocol.ModelCapabilityTts}},
		}
	case protocol.ProviderKindOpenAi:
		return []protocol.ProviderModel{
			{Id: "gpt-4.1", Owner: "openai", Capabilities: chat},
			{Id: "gpt-4o", Owner: "openai", Capabilities: chat},
		}
	case protocol.ProviderKindAnthropic:
		return []protocol.ProviderModel{
			{Id: "claude-sonnet-4-20250514", Owner: "anthropic", Capabilities: chat},
			{Id: "claude-3-7-sonnet-20250219", Owner: "anthropic", Capabilities: chat},
		}
	case protocol.ProviderKindGemini:
		return []protocol.ProviderModel{
			{Id: "gemini-2.5-pro", Owner: "google", Capabilities: chat},
			{Id: "gemini-2.5-flash", Owner: "google", Capabilities: chat},
		}
	case protocol.ProviderKindMiniMax:
		return []protocol.ProviderModel{{Id: "MiniMax-M2.5", Owner: "minimax", Capabilities: chat}}
	case protocol.ProviderKindKimi:
		return []protocol.ProviderModel{
			{Id: "kimi-k2-0905-preview", Owner: "moonshot", Capabilities: chat},
			{Id: "moonshot-v1-128k", Owner: "moonshot", Capabilities: chat},
		}
	case protocol.ProviderKindQwen:
		return []protocol.ProviderModel{
			{Id: "qwen-max", Owner: "qwen", Capabilities: chat},
			{Id: "qwen-plus", Owner: "qwen", Capabilities: chat},
		}
	case protocol.ProviderKindZhipu:
		return []protocol.ProviderModel{{Id: "glm-4.5", Owner: "zhipu", Capabilities: chat}}
	case protocol.ProviderKindGrok:
		return []protocol.ProviderModel{{Id: "grok-3", Owner: "xai", Capabilities: chat}}
	case protocol.ProviderKindOpenRouter:
		return []protocol.ProviderModel{{Id: "openai/gpt-4.1", Owner: "openrouter", Capabilities: chat}}
	case protocol.ProviderKindSiliconFlow:
		return []protocol.ProviderModel{{Id: "deepseek-ai/DeepSeek-V3", Owner: "siliconflow", Capabilities: chat}}
	case protocol.ProviderKindDoubao:
		return []protocol.ProviderModel{{Id: "doubao-1-5-pro-32k-250115", Owner: "doubao", Capabilities: chat}}
	default:
		return nil
	}
}

func (p *ProviderService) effectiveBaseURLLocked(item persistedProvider) string {
	if item.BaseURL != nil {
		if u := strings.TrimRight(strings.TrimSpace(*item.BaseURL), "/"); u != "" {
			return u
		}
	}
	if item.Kind == protocol.ProviderKindDeepSeek && p.setting.envDeepSeekBaseURL != "" {
		return p.setting.envDeepSeekBaseURL
	}
	return item.Kind.DefaultBaseURL()
}

func (p *ProviderService) effectiveProviderKeyLocked(item persistedProvider) string {
	if k := strings.TrimSpace(item.Key); k != "" {
		return k
	}
	switch item.Kind {
	case protocol.ProviderKindDeepSeek:
		if k := strings.TrimSpace(p.setting.data.DeepSeekAPIKey); k != "" {
			return k
		}
		return p.setting.envDeepSeekKey
	case protocol.ProviderKindMoss:
		return p.setting.envMossKey
	default:
		return ""
	}
}

var openAiCompatDialects = map[protocol.ProviderKind]ai.OpenAiDialect{
	protocol.ProviderKindDeepSeek:    ai.DialectDeepSeek,
	protocol.ProviderKindMiniMax:     ai.DialectMiniMax,
	protocol.ProviderKindKimi:        ai.DialectKimi,
	protocol.ProviderKindOpenRouter:  ai.DialectOpenRouter,
	protocol.ProviderKindQwen:        ai.DialectQwen,
	protocol.ProviderKindZhipu:       ai.DialectZhipu,
	protocol.ProviderKindSiliconFlow: ai.DialectSiliconFlow,
	protocol.ProviderKindDoubao:      ai.DialectDoubao,
	protocol.ProviderKindOpenAi:      ai.DialectOpenAI,
	protocol.ProviderKindGrok:        ai.DialectGrok,
}

func (p *ProviderService) endpointForProviderLocked(item persistedProvider) (ai.ProviderEndpoint, bool) {
	if !item.Enabled || item.Kind == protocol.ProviderKindMoss {
		return ai.ProviderEndpoint{}, false
	}
	key := p.effectiveProviderKeyLocked(item)
	baseURL := p.effectiveBaseURLLocked(item)
	if key == "" || baseURL == "" {
		return ai.ProviderEndpoint{}, false
	}
	switch item.Kind {
	case protocol.ProviderKindAnthropic:
		return ai.AnthropicEndpoint(baseURL, key), true
	case protocol.ProviderKindGemini:
		return ai.GeminiEndpoint(baseURL, key), true
	default:
		dialect, ok := openAiCompatDialects[item.Kind]
		if !ok {
			dialect = ai.DialectCustom
		}
		return ai.OpenAiCompatEndpoint(baseURL, dialect, key), true
	}
}

func providerHasModel(item persistedProvider, model string) bool {
	if model == "" {
		return false
	}
	for _, m := range item.Models {
		if strings.EqualFold(m.Id, model) {
			return true
		}
	}
	return false
}

func defaultChatModelForProvider(item persistedProvider) string {
	for _, m := range item.Models {
		if slices.Contains(m.Capabilities, protocol.ModelCapabilityChat) || len(m.Capabilities) == 0 {
			if strings.TrimSpace(m.Id) != "" {
				return strings.TrimSpace(m.Id)
			}
		}
	}
	if defs := defaultModelsForKind(item.Kind); len(defs) > 0 {
		return defs[0].Id
	}
	return ""
}

func providerDisplayName(item persistedProvider) string {
	if name := strings.TrimSpace(item.Name); name != "" {
		return name
	}
	return item.ID
}

// EffectiveChatRouting builds a live ChatRouting handle backed by ProviderService so Vivian
// honors multi-vendor providers, custom BaseURLs, Orchestrator bindings, and ScenePolicies.
func (p *ProviderService) EffectiveChatRouting() *agentruntime.ChatRouting {
	return &agentruntime.ChatRouting{
		Resolve:      p.ResolveChatPlan,
		ListModels:   p.ListChatModels,
		DefaultModel: p.DefaultChatModel,
		HasReadyKey:  p.setting.HasChatKey,
		DeepSeekBase: p.setting.EffectiveDeepSeekBaseURL,
	}
}

// ResolveChatPlan builds the ordered failover plan for a requested Vivian chat model.
func (p *ProviderService) ResolveChatPlan(requestedModel string) ai.RoutedPlan {
	p.setting.mu.Lock()
	defer p.setting.mu.Unlock()
	prov := p.ensureProvidersLocked()

	reqModel := strings.TrimSpace(requestedModel)
	var explicitProviderID string
	if prefix, rest, ok := strings.Cut(reqModel, "/"); ok && findProviderIndex(prov.Items, prefix) >= 0 {
		explicitProviderID = prefix
		reqModel = strings.TrimSpace(rest)
	}

	var plan ai.RoutedPlan
	for _, pol := range prov.ScenePolicies {
		if pol.Scene == protocol.ProviderSceneOrchestrator && pol.WebSearch != nil {
			plan.WebSearch = *pol.WebSearch
			break
		}
	}

	seen := make(map[string]struct{})
	addTarget := func(item persistedProvider, model string) {
		ep, ok := p.endpointForProviderLocked(item)
		if !ok {
			return
		}
		m := strings.TrimSpace(model)
		if m == "" {
			m = defaultChatModelForProvider(item)
		}
		if m == "" {
			return
		}
		key := item.ID + "|" + m
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		plan.Targets = append(plan.Targets, ai.ResolvedTarget{Endpoint: ep, Model: m})
	}

	findProvider := func(id string) (persistedProvider, bool) {
		if idx := findProviderIndex(prov.Items, id); idx >= 0 {
			return prov.Items[idx], true
		}
		return persistedProvider{}, false
	}

	// 1. Explicit "<providerID>/<model>" prefix takes top priority.
	if explicitProviderID != "" {
		if item, ok := findProvider(explicitProviderID); ok {
			addTarget(item, reqModel)
		}
	}

	// 2. Match a provider that explicitly advertises reqModel (when non-empty).
	if reqModel != "" {
		for _, item := range prov.Items {
			if providerHasModel(item, reqModel) {
				addTarget(item, reqModel)
			}
		}
	}

	// 3. Configured Primary Chat (Orchestrator) scene binding.
	if prov.Orchestrator != nil && strings.TrimSpace(prov.Orchestrator.Provider) != "" {
		if item, ok := findProvider(prov.Orchestrator.Provider); ok {
			m := reqModel
			if m == "" {
				m = prov.Orchestrator.Model
			}
			addTarget(item, m)
		}
	}

	// 4. Configured ScenePolicies failover chain for Primary Chat.
	for _, pol := range prov.ScenePolicies {
		if pol.Scene != protocol.ProviderSceneOrchestrator {
			continue
		}
		for _, fb := range pol.Fallbacks {
			if item, ok := findProvider(fb.Provider); ok {
				addTarget(item, fb.Model)
			}
		}
	}

	// 5. Fallback to any enabled chat provider with a key (DeepSeek first if present).
	for _, wantDeepSeek := range []bool{true, false} {
		for _, item := range prov.Items {
			if (item.Kind == protocol.ProviderKindDeepSeek) == wantDeepSeek {
				addTarget(item, reqModel)
			}
		}
	}

	// 6. Legacy env/settings DeepSeek fallback when no DeepSeek provider exists in prov.Items.
	if len(plan.Targets) == 0 {
		key := p.setting.effectiveDeepSeekSettingsKeyLocked()
		base := p.setting.effectiveDeepSeekBaseURLLocked()
		if key == "" {
			key = p.setting.envDeepSeekKey
			if p.setting.envDeepSeekBaseURL != "" {
				base = p.setting.envDeepSeekBaseURL
			} else {
				base = protocol.ProviderKindDeepSeek.DefaultBaseURL()
			}
		}
		if key != "" {
			m := reqModel
			if m == "" {
				m = "deepseek-chat"
			}
			plan.Targets = append(plan.Targets, ai.ResolvedTarget{
				Endpoint: ai.OpenAiCompatEndpoint(base, ai.DialectDeepSeek, key),
				Model:    m,
			})
		}
	}

	return plan
}

// DefaultChatModel returns the active default chat model for Vivian as "<providerID>/<model>"
// (Primary Chat / Orchestrator binding > first configured chat provider with a model).
func (p *ProviderService) DefaultChatModel() string {
	p.setting.mu.Lock()
	defer p.setting.mu.Unlock()
	prov := p.ensureProvidersLocked()

	if prov.Orchestrator != nil && strings.TrimSpace(prov.Orchestrator.Provider) != "" {
		for _, item := range prov.Items {
			if item.ID == prov.Orchestrator.Provider {
				if _, ok := p.endpointForProviderLocked(item); ok {
					m := strings.TrimSpace(prov.Orchestrator.Model)
					if m == "" {
						m = defaultChatModelForProvider(item)
					}
					if m != "" {
						return item.ID + "/" + m
					}
				}
			}
		}
	}
	for _, item := range prov.Items {
		if _, ok := p.endpointForProviderLocked(item); ok {
			if m := defaultChatModelForProvider(item); m != "" {
				return item.ID + "/" + m
			}
		}
	}
	return "deepseek-chat"
}

// ListChatModels returns the chat models exposed by currently configured & enabled chat
// providers. Each entry carries "<providerID>/<modelID>" as its wire ID and
// "<ProviderName> · <ModelName>" as its display name so Vivian can route across any provider.
func (p *ProviderService) ListChatModels() []oarcore.ModelInfo {
	p.setting.mu.Lock()
	defer p.setting.mu.Unlock()
	prov := p.ensureProvidersLocked()

	defaultProvider := ""
	defaultModel := ""
	if prov.Orchestrator != nil {
		defaultProvider = strings.TrimSpace(prov.Orchestrator.Provider)
		defaultModel = strings.TrimSpace(prov.Orchestrator.Model)
	}

	var out []oarcore.ModelInfo
	seen := make(map[string]struct{})
	appendEntry := func(item persistedProvider, rawID string, isDefault bool) {
		id := strings.TrimSpace(rawID)
		if id == "" {
			return
		}
		qualified := item.ID + "/" + id
		if _, dup := seen[qualified]; dup {
			return
		}
		seen[qualified] = struct{}{}
		modelLabel := id
		var efforts []string
		if spec, ok := ai.FindModel(id); ok {
			modelLabel = spec.DisplayName
			efforts = append([]string(nil), spec.EffortLevels...)
		} else if _, tail, ok := strings.CutLast(id, "/"); ok && tail != "" {
			if spec, ok := ai.FindModel(tail); ok {
				efforts = append([]string(nil), spec.EffortLevels...)
			}
		}
		display := providerDisplayName(item) + " · " + modelLabel
		info := oarcore.NewModelInfo(qualified, display)
		info.EffortLevels = efforts
		info.IsDefault = isDefault
		out = append(out, info)
	}

	// Ensure an explicitly bound Primary Chat model is always present at the top.
	if defaultProvider != "" && defaultModel != "" {
		for _, item := range prov.Items {
			if item.ID == defaultProvider {
				if _, ok := p.endpointForProviderLocked(item); ok {
					appendEntry(item, defaultModel, true)
				}
				break
			}
		}
	}

	for _, item := range prov.Items {
		if _, ok := p.endpointForProviderLocked(item); !ok {
			continue
		}
		models := item.Models
		if len(models) == 0 {
			models = defaultModelsForKind(item.Kind)
		}
		for _, m := range models {
			if len(m.Capabilities) > 0 && !slices.Contains(m.Capabilities, protocol.ModelCapabilityChat) {
				continue
			}
			isDef := defaultProvider != "" && item.ID == defaultProvider && strings.EqualFold(strings.TrimSpace(m.Id), defaultModel)
			appendEntry(item, m.Id, isDef)
		}
	}
	if len(out) > 0 && !slices.ContainsFunc(out, func(m oarcore.ModelInfo) bool { return m.IsDefault }) {
		out[0].IsDefault = true
	}
	return out
}

// EffectiveWebSearch returns the active WebSearch settings (settings.json > environment variables).
func (p *ProviderService) EffectiveWebSearch() tools.SearchSettings {
	envCfg := tools.SearchSettingsFromEnv()
	p.setting.mu.Lock()
	defer p.setting.mu.Unlock()
	prov := p.ensureProvidersLocked()
	if prov.WebSearch == nil {
		return envCfg
	}
	out := envCfg
	switch prov.WebSearch.Engine {
	case protocol.WebSearchEngineTavily:
		out.Engine = tools.SearchTavily
	case protocol.WebSearchEngineExa:
		out.Engine = tools.SearchExa
	case protocol.WebSearchEngineBrave:
		out.Engine = tools.SearchBrave
	case protocol.WebSearchEngineBocha:
		out.Engine = tools.SearchBocha
	case protocol.WebSearchEngineSearxng:
		out.Engine = tools.SearchSearxng
	case protocol.WebSearchEngineAuto:
		out.Engine = tools.SearchAuto
	}
	if k := strings.TrimSpace(prov.WebSearch.Key); k != "" {
		out.APIKey = k
	}
	if prov.WebSearch.BaseURL != nil {
		if u := strings.TrimSpace(*prov.WebSearch.BaseURL); u != "" {
			out.BaseURL = u
		}
	}
	return out
}
