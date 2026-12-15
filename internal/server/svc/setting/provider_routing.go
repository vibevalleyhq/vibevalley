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

func defaultModelsForAdapter(adapter protocol.ProviderConnectionAdapter) []protocol.ProviderModel {
	chat := []protocol.ModelCapability{protocol.ModelCapabilityChat}
	switch adapter {
	case protocol.ProviderConnectionAdapterDeepSeek:
		return []protocol.ProviderModel{
			{Id: "deepseek-chat", Owner: "deepseek", Capabilities: chat},
			{Id: "deepseek-reasoner", Owner: "deepseek", Capabilities: chat},
		}
	case protocol.ProviderConnectionAdapterMoss:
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
	case protocol.ProviderConnectionAdapterOpenAi:
		return []protocol.ProviderModel{
			{Id: "gpt-4.1", Owner: "openai", Capabilities: chat},
			{Id: "gpt-4o", Owner: "openai", Capabilities: chat},
		}
	case protocol.ProviderConnectionAdapterAnthropic:
		return []protocol.ProviderModel{
			{Id: "claude-sonnet-4-20250514", Owner: "anthropic", Capabilities: chat},
			{Id: "claude-3-7-sonnet-20250219", Owner: "anthropic", Capabilities: chat},
		}
	case protocol.ProviderConnectionAdapterGemini:
		return []protocol.ProviderModel{
			{Id: "gemini-2.5-pro", Owner: "google", Capabilities: chat},
			{Id: "gemini-2.5-flash", Owner: "google", Capabilities: chat},
		}
	case protocol.ProviderConnectionAdapterMiniMax:
		return []protocol.ProviderModel{{Id: "MiniMax-M2.5", Owner: "minimax", Capabilities: chat}}
	case protocol.ProviderConnectionAdapterKimi:
		return []protocol.ProviderModel{
			{Id: "kimi-k2-0905-preview", Owner: "moonshot", Capabilities: chat},
			{Id: "moonshot-v1-128k", Owner: "moonshot", Capabilities: chat},
		}
	case protocol.ProviderConnectionAdapterQwen:
		return []protocol.ProviderModel{
			{Id: "qwen-max", Owner: "qwen", Capabilities: chat},
			{Id: "qwen-plus", Owner: "qwen", Capabilities: chat},
		}
	case protocol.ProviderConnectionAdapterZhipu:
		return []protocol.ProviderModel{{Id: "glm-4.5", Owner: "zhipu", Capabilities: chat}}
	case protocol.ProviderConnectionAdapterGrok:
		return []protocol.ProviderModel{{Id: "grok-3", Owner: "xai", Capabilities: chat}}
	case protocol.ProviderConnectionAdapterOpenRouter:
		return []protocol.ProviderModel{{Id: "openai/gpt-4.1", Owner: "openrouter", Capabilities: chat}}
	case protocol.ProviderConnectionAdapterSiliconFlow:
		return []protocol.ProviderModel{{Id: "deepseek-ai/DeepSeek-V3", Owner: "siliconflow", Capabilities: chat}}
	case protocol.ProviderConnectionAdapterDoubao:
		return []protocol.ProviderModel{{Id: "doubao-1-5-pro-32k-250115", Owner: "doubao", Capabilities: chat}}
	default:
		return nil
	}
}

func (p *ProviderService) effectiveBaseURLLocked(c persistedConnection) string {
	if c.BaseURL != nil {
		if u := strings.TrimRight(strings.TrimSpace(*c.BaseURL), "/"); u != "" {
			return u
		}
	}
	if c.Adapter == protocol.ProviderConnectionAdapterDeepSeek && p.setting.envDeepSeekBaseURL != "" {
		return p.setting.envDeepSeekBaseURL
	}
	return c.Adapter.DefaultBaseURL()
}

func (p *ProviderService) effectiveConnectionKeyLocked(c persistedConnection) string {
	if k := strings.TrimSpace(c.Key); k != "" {
		return k
	}
	switch c.Adapter {
	case protocol.ProviderConnectionAdapterDeepSeek:
		if k := strings.TrimSpace(p.setting.data.DeepSeekAPIKey); k != "" {
			return k
		}
		return p.setting.envDeepSeekKey
	case protocol.ProviderConnectionAdapterMoss:
		return p.setting.envMossKey
	default:
		return ""
	}
}

func (p *ProviderService) endpointForConnectionLocked(c persistedConnection) (ai.ProviderEndpoint, bool) {
	if !c.Enabled || c.Adapter == protocol.ProviderConnectionAdapterMoss {
		return ai.ProviderEndpoint{}, false
	}
	key := p.effectiveConnectionKeyLocked(c)
	if key == "" {
		return ai.ProviderEndpoint{}, false
	}
	baseURL := p.effectiveBaseURLLocked(c)
	switch c.Adapter {
	case protocol.ProviderConnectionAdapterAnthropic:
		return ai.AnthropicEndpoint(baseURL, key), true
	case protocol.ProviderConnectionAdapterGemini:
		return ai.GeminiEndpoint(baseURL, key), true
	case protocol.ProviderConnectionAdapterDeepSeek:
		return ai.OpenAiCompatEndpoint(baseURL, ai.DialectDeepSeek, key), true
	case protocol.ProviderConnectionAdapterMiniMax:
		return ai.OpenAiCompatEndpoint(baseURL, ai.DialectMiniMax, key), true
	case protocol.ProviderConnectionAdapterKimi:
		return ai.OpenAiCompatEndpoint(baseURL, ai.DialectKimi, key), true
	case protocol.ProviderConnectionAdapterOpenRouter:
		return ai.OpenAiCompatEndpoint(baseURL, ai.DialectOpenRouter, key), true
	case protocol.ProviderConnectionAdapterQwen:
		return ai.OpenAiCompatEndpoint(baseURL, ai.DialectQwen, key), true
	case protocol.ProviderConnectionAdapterZhipu:
		return ai.OpenAiCompatEndpoint(baseURL, ai.DialectZhipu, key), true
	case protocol.ProviderConnectionAdapterSiliconFlow:
		return ai.OpenAiCompatEndpoint(baseURL, ai.DialectSiliconFlow, key), true
	case protocol.ProviderConnectionAdapterDoubao:
		return ai.OpenAiCompatEndpoint(baseURL, ai.DialectDoubao, key), true
	case protocol.ProviderConnectionAdapterOpenAi:
		return ai.OpenAiCompatEndpoint(baseURL, ai.DialectOpenAI, key), true
	case protocol.ProviderConnectionAdapterGrok:
		return ai.OpenAiCompatEndpoint(baseURL, ai.DialectGrok, key), true
	default:
		return ai.OpenAiCompatEndpoint(baseURL, ai.DialectCustom, key), true
	}
}

func connectionHasModel(c persistedConnection, model string) bool {
	if model == "" {
		return false
	}
	for _, m := range c.Models {
		if strings.EqualFold(m.Id, model) {
			return true
		}
	}
	return false
}

func defaultChatModelForConn(c persistedConnection) string {
	for _, m := range c.Models {
		if slices.Contains(m.Capabilities, protocol.ModelCapabilityChat) || len(m.Capabilities) == 0 {
			if strings.TrimSpace(m.Id) != "" {
				return strings.TrimSpace(m.Id)
			}
		}
	}
	if defs := defaultModelsForAdapter(c.Adapter); len(defs) > 0 {
		return defs[0].Id
	}
	return ai.DefaultModel
}

// EffectiveChatRouting builds a live ChatRouting handle backed by ProviderService so Vivian
// honors multi-vendor connections, custom BaseURLs, Orchestrator bindings, and ScenePolicies.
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
	var explicitConnID string
	if idx := strings.IndexByte(reqModel, '/'); idx > 0 {
		prefix := reqModel[:idx]
		for _, c := range prov.Connections {
			if c.ID == prefix {
				explicitConnID = c.ID
				reqModel = strings.TrimSpace(reqModel[idx+1:])
				break
			}
		}
	}

	var plan ai.RoutedPlan
	for _, pol := range prov.ScenePolicies {
		if pol.Scene == protocol.ProviderSceneOrchestrator && pol.WebSearch != nil {
			plan.WebSearch = *pol.WebSearch
			break
		}
	}

	seen := make(map[string]struct{})
	addTarget := func(c persistedConnection, model string) {
		ep, ok := p.endpointForConnectionLocked(c)
		if !ok {
			return
		}
		m := strings.TrimSpace(model)
		if m == "" {
			m = defaultChatModelForConn(c)
		}
		key := c.ID + "|" + m
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		plan.Targets = append(plan.Targets, ai.ResolvedTarget{Endpoint: ep, Model: m})
	}

	findConn := func(id string) (persistedConnection, bool) {
		for _, c := range prov.Connections {
			if c.ID == id {
				return c, true
			}
		}
		return persistedConnection{}, false
	}

	// 1. Explicit "<connID>/<model>" prefix takes top priority.
	if explicitConnID != "" {
		if c, ok := findConn(explicitConnID); ok {
			addTarget(c, reqModel)
		}
	}

	// 2. Match a connection that explicitly advertises reqModel (when non-empty).
	if reqModel != "" {
		for _, c := range prov.Connections {
			if connectionHasModel(c, reqModel) {
				addTarget(c, reqModel)
			}
		}
	}

	// 3. Configured Orchestrator scene binding.
	if prov.Orchestrator != nil && strings.TrimSpace(prov.Orchestrator.Connection) != "" {
		if c, ok := findConn(prov.Orchestrator.Connection); ok {
			m := reqModel
			if m == "" {
				m = prov.Orchestrator.Model
			}
			addTarget(c, m)
		}
	}

	// 4. Configured ScenePolicies failover chain for Orchestrator.
	for _, pol := range prov.ScenePolicies {
		if pol.Scene != protocol.ProviderSceneOrchestrator {
			continue
		}
		for _, fb := range pol.Fallbacks {
			if c, ok := findConn(fb.Connection); ok {
				addTarget(c, fb.Model)
			}
		}
	}

	// 5. Fallback to any enabled chat connection with a key (DeepSeek first if present).
	for _, c := range prov.Connections {
		if c.Adapter == protocol.ProviderConnectionAdapterDeepSeek {
			m := reqModel
			if m == "" {
				m = defaultChatModelForConn(c)
			}
			addTarget(c, m)
		}
	}
	for _, c := range prov.Connections {
		if c.Adapter != protocol.ProviderConnectionAdapterDeepSeek {
			m := reqModel
			if m == "" {
				m = defaultChatModelForConn(c)
			}
			addTarget(c, m)
		}
	}

	// 6. Legacy env/settings DeepSeek fallback when no DeepSeek connection exists in prov.Connections.
	if len(plan.Targets) == 0 {
		if key := p.setting.effectiveDeepSeekSettingsKeyLocked(); key != "" {
			m := reqModel
			if m == "" {
				m = "deepseek-chat"
			}
			plan.Targets = append(plan.Targets, ai.ResolvedTarget{
				Endpoint: ai.OpenAiCompatEndpoint(p.setting.effectiveDeepSeekBaseURLLocked(), ai.DialectDeepSeek, key),
				Model:    m,
			})
		} else if p.setting.envDeepSeekKey != "" {
			m := reqModel
			if m == "" {
				m = "deepseek-chat"
			}
			base := protocol.ProviderConnectionAdapterDeepSeek.DefaultBaseURL()
			if p.setting.envDeepSeekBaseURL != "" {
				base = p.setting.envDeepSeekBaseURL
			}
			plan.Targets = append(plan.Targets, ai.ResolvedTarget{
				Endpoint: ai.OpenAiCompatEndpoint(base, ai.DialectDeepSeek, p.setting.envDeepSeekKey),
				Model:    m,
			})
		}
	}

	return plan
}

// DefaultChatModel returns the active default chat model for Vivian (Orchestrator binding > first configured chat connection).
func (p *ProviderService) DefaultChatModel() string {
	p.setting.mu.Lock()
	defer p.setting.mu.Unlock()
	prov := p.ensureProvidersLocked()

	if prov.Orchestrator != nil && strings.TrimSpace(prov.Orchestrator.Connection) != "" {
		for _, c := range prov.Connections {
			if c.ID == prov.Orchestrator.Connection {
				if _, ok := p.endpointForConnectionLocked(c); ok {
					if m := strings.TrimSpace(prov.Orchestrator.Model); m != "" {
						return m
					}
					return defaultChatModelForConn(c)
				}
			}
		}
	}
	for _, c := range prov.Connections {
		if _, ok := p.endpointForConnectionLocked(c); ok {
			return defaultChatModelForConn(c)
		}
	}
	return "deepseek-chat"
}

// ListChatModels returns the chat models exposed by currently configured & enabled chat connections.
func (p *ProviderService) ListChatModels() []oarcore.ModelInfo {
	p.setting.mu.Lock()
	defer p.setting.mu.Unlock()
	prov := p.ensureProvidersLocked()

	defaultID := ""
	if prov.Orchestrator != nil && strings.TrimSpace(prov.Orchestrator.Model) != "" {
		defaultID = strings.TrimSpace(prov.Orchestrator.Model)
	}

	var out []oarcore.ModelInfo
	seen := make(map[string]struct{})
	for _, c := range prov.Connections {
		if _, ok := p.endpointForConnectionLocked(c); !ok {
			continue
		}
		models := c.Models
		if len(models) == 0 {
			models = defaultModelsForAdapter(c.Adapter)
		}
		for _, m := range models {
			if len(m.Capabilities) > 0 && !slices.Contains(m.Capabilities, protocol.ModelCapabilityChat) {
				continue
			}
			id := strings.TrimSpace(m.Id)
			if id == "" {
				continue
			}
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			display := id
			var efforts []string
			if spec, ok := ai.FindModel(id); ok {
				display = spec.DisplayName
				efforts = append([]string(nil), spec.EffortLevels...)
			}
			info := oarcore.NewModelInfo(id, display)
			info.EffortLevels = efforts
			if defaultID != "" && strings.EqualFold(id, defaultID) {
				info.IsDefault = true
			}
			out = append(out, info)
		}
	}
	if len(out) > 0 && defaultID == "" {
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
