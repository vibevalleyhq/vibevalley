package setting

import (
	"context"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

type persistedConnection struct {
	ID           string                             `json:"id"`
	Name         string                             `json:"name"`
	Adapter      protocol.ProviderConnectionAdapter `json:"adapter"`
	Enabled      bool                               `json:"enabled"`
	Key          string                             `json:"key,omitempty"`
	BaseURL      *string                            `json:"baseUrl,omitempty"`
	Models       []protocol.ProviderModel           `json:"models,omitempty"`
	Verification *protocol.ProviderVerification     `json:"verification,omitempty"`
}

type persistedWebSearch struct {
	Engine  protocol.WebSearchEngine `json:"engine"`
	Key     string                   `json:"key,omitempty"`
	BaseURL *string                  `json:"baseUrl,omitempty"`
}

type persistedProviders struct {
	Revision      int64                          `json:"revision"`
	Connections   []persistedConnection          `json:"connections"`
	Orchestrator  *protocol.ProviderBinding      `json:"orchestrator,omitempty"`
	Polish        *protocol.ProviderBinding      `json:"polish,omitempty"`
	Image         *protocol.ProviderBinding      `json:"image,omitempty"`
	Live          *protocol.ProviderBinding      `json:"live,omitempty"`
	Speakers      *protocol.ProviderBinding      `json:"speakers,omitempty"`
	VoiceDesign   *protocol.ProviderBinding      `json:"voiceDesign,omitempty"`
	Transcription *protocol.ProviderBinding      `json:"transcription,omitempty"`
	Vision        *protocol.ProviderBinding      `json:"vision,omitempty"`
	Understanding *protocol.ProviderBinding      `json:"understanding,omitempty"`
	Speech        *protocol.ProviderBinding      `json:"speech,omitempty"`
	ScenePolicies []protocol.ProviderScenePolicy `json:"scenePolicies,omitempty"`
	WebSearch     *persistedWebSearch            `json:"webSearch,omitempty"`
}

// ProviderService manages LLM / multimodal provider connections and bindings.
type ProviderService struct {
	setting *Service
}

// NewProvider creates a ProviderService backed by Service's persisted settings.json.
func NewProvider(setting *Service) *ProviderService {
	return &ProviderService{setting: setting}
}

func (p *ProviderService) ensureProvidersLocked() *persistedProviders {
	if p.setting.data.Providers == nil {
		p.setting.data.Providers = &persistedProviders{
			Revision: 1,
			Connections: []persistedConnection{
				{
					ID:      "deepseek",
					Name:    "DeepSeek",
					Adapter: protocol.ProviderConnectionAdapterDeepSeek,
					Enabled: true,
					Models:  defaultModelsForAdapter(protocol.ProviderConnectionAdapterDeepSeek),
				},
				{
					ID:      "moss",
					Name:    "MOSS",
					Adapter: protocol.ProviderConnectionAdapterMoss,
					Enabled: true,
					Models:  defaultModelsForAdapter(protocol.ProviderConnectionAdapterMoss),
				},
			},
		}
	}
	return p.setting.data.Providers
}

// Get returns the current redacted ProviderStatus.
func (p *ProviderService) Get() protocol.ProviderStatus {
	p.setting.mu.Lock()
	defer p.setting.mu.Unlock()
	return p.statusLocked()
}

// SceneAccount resolves the active provider connection, revision, model, and secret key bound to scene.
func (p *ProviderService) SceneAccount(scene protocol.ProviderScene) (*protocol.SceneAccount, bool) {
	p.setting.mu.Lock()
	defer p.setting.mu.Unlock()
	prov := p.ensureProvidersLocked()
	var binding *protocol.ProviderBinding
	switch scene {
	case protocol.ProviderSceneOrchestrator:
		binding = prov.Orchestrator
	case protocol.ProviderScenePolish:
		binding = prov.Polish
	case protocol.ProviderSceneImage:
		binding = prov.Image
	case protocol.ProviderSceneLive:
		binding = prov.Live
	case protocol.ProviderSceneSpeakers:
		binding = prov.Speakers
	case protocol.ProviderSceneVoiceDesign:
		binding = prov.VoiceDesign
	case protocol.ProviderSceneTranscription:
		binding = prov.Transcription
	case protocol.ProviderSceneVision:
		binding = prov.Vision
	case protocol.ProviderSceneUnderstanding:
		binding = prov.Understanding
	case protocol.ProviderSceneSpeech:
		binding = prov.Speech
	}
	if binding != nil && strings.TrimSpace(binding.Connection) != "" && strings.TrimSpace(binding.Model) != "" {
		return p.connectionAccountLocked(prov, binding.Connection, binding.Model)
	}
	if defModel, ok := defaultMossModelForScene(scene); ok {
		for _, c := range prov.Connections {
			if c.Adapter == protocol.ProviderConnectionAdapterMoss && c.Enabled {
				if acc, ok := p.connectionAccountLocked(prov, c.ID, defModel); ok {
					return acc, true
				}
			}
		}
		if p.setting.envMossKey != "" {
			return &protocol.SceneAccount{
				Connection: "moss",
				Revision:   prov.Revision,
				Model:      defModel,
				BaseURL:    protocol.MossBaseURL,
				Key:        protocol.NewSecret(p.setting.envMossKey),
			}, true
		}
	}
	return nil, false
}

// ConnectionAccount resolves an enabled provider connection's credentials and revision by connection ID.
func (p *ProviderService) ConnectionAccount(connection, model string) (*protocol.SceneAccount, bool) {
	p.setting.mu.Lock()
	defer p.setting.mu.Unlock()
	prov := p.ensureProvidersLocked()
	return p.connectionAccountLocked(prov, connection, model)
}

func (p *ProviderService) connectionAccountLocked(prov *persistedProviders, connection, model string) (*protocol.SceneAccount, bool) {
	for _, c := range prov.Connections {
		if c.ID != connection || !c.Enabled {
			continue
		}
		key := strings.TrimSpace(c.Key)
		if key == "" && c.Adapter == protocol.ProviderConnectionAdapterDeepSeek {
			key = p.setting.envDeepSeekKey
		}
		if key == "" && c.Adapter == protocol.ProviderConnectionAdapterMoss {
			key = p.setting.envMossKey
		}
		if key == "" {
			return nil, false
		}
		return &protocol.SceneAccount{
			Connection: c.ID,
			Revision:   prov.Revision,
			Model:      model,
			BaseURL:    p.effectiveBaseURLLocked(c),
			Key:        protocol.NewSecret(key),
		}, true
	}
	return nil, false
}

// Update applies a ProviderUpdate with optimistic revision locking.
func (p *ProviderService) Update(upd protocol.ProviderUpdate) (protocol.ProviderStatus, *protocol.ApiError) {
	p.setting.mu.Lock()
	defer p.setting.mu.Unlock()
	prov := p.ensureProvidersLocked()
	if upd.Revision != 0 && upd.Revision != prov.Revision {
		return protocol.ProviderStatus{}, protocol.NewApiError(protocol.BizCodeProviderRefused, "provider revision conflict")
	}

	oldKeys := make(map[string]persistedConnection, len(prov.Connections))
	for _, c := range prov.Connections {
		oldKeys[c.ID] = c
	}

	nextConns := make([]persistedConnection, 0, len(upd.Connections))
	for _, c := range upd.Connections {
		if strings.TrimSpace(c.Id) == "" {
			return protocol.ProviderStatus{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "connection id required")
		}
		prev := oldKeys[c.Id]
		key := prev.Key
		if c.Key.Set {
			if c.Key.Value == nil {
				key = ""
			} else {
				key = strings.TrimSpace(*c.Key.Value)
			}
		}
		baseURL := prev.BaseURL
		if c.BaseUrl.Set {
			if c.BaseUrl.Value == nil {
				baseURL = nil
			} else {
				v := strings.TrimSpace(*c.BaseUrl.Value)
				baseURL = &v
			}
		}
		verification := prev.Verification
		baseURLChanged := (prev.BaseURL == nil) != (baseURL == nil) || (prev.BaseURL != nil && baseURL != nil && *prev.BaseURL != *baseURL)
		if key != prev.Key || c.Adapter != prev.Adapter || baseURLChanged {
			verification = nil
		}
		models := prev.Models
		if len(models) == 0 || c.Adapter != prev.Adapter {
			models = defaultModelsForAdapter(c.Adapter)
		}
		nextConns = append(nextConns, persistedConnection{
			ID:           strings.TrimSpace(c.Id),
			Name:         strings.TrimSpace(c.Name),
			Adapter:      c.Adapter,
			Enabled:      c.Enabled,
			Key:          key,
			BaseURL:      baseURL,
			Models:       models,
			Verification: verification,
		})
	}
	if len(upd.Connections) > 0 {
		prov.Connections = nextConns
		// Keep legacy DeepSeekAPIKey strictly aligned with enabled DeepSeek connections
		// so disabling or deleting the DeepSeek connection cannot resurrect a stale key.
		syncedDSKey := ""
		for _, c := range prov.Connections {
			if c.Adapter == protocol.ProviderConnectionAdapterDeepSeek && c.Enabled {
				if k := strings.TrimSpace(c.Key); k != "" {
					syncedDSKey = k
					break
				}
			}
		}
		p.setting.data.DeepSeekAPIKey = syncedDSKey
	}
	prov.Orchestrator = upd.Orchestrator
	prov.Polish = upd.Polish
	prov.Speech = upd.Speech
	prov.Understanding = upd.Understanding
	prov.Image = upd.Image
	prov.Live = upd.Live
	prov.Speakers = upd.Speakers
	prov.VoiceDesign = upd.VoiceDesign
	prov.Transcription = upd.Transcription
	prov.Vision = upd.Vision
	if upd.ScenePolicies != nil {
		prov.ScenePolicies = upd.ScenePolicies
	}
	if upd.WebSearch != nil {
		ws := prov.WebSearch
		if ws == nil {
			ws = &persistedWebSearch{Engine: protocol.WebSearchEngineAuto}
		}
		if upd.WebSearch.Engine != "" {
			ws.Engine = upd.WebSearch.Engine
		}
		if upd.WebSearch.Key.Set {
			if upd.WebSearch.Key.Value == nil {
				ws.Key = ""
			} else {
				ws.Key = strings.TrimSpace(*upd.WebSearch.Key.Value)
			}
		}
		if upd.WebSearch.BaseUrl.Set {
			ws.BaseURL = upd.WebSearch.BaseUrl.Value
		}
		prov.WebSearch = ws
	}
	prov.Revision++
	if err := p.setting.saveLocked(); err != nil {
		return protocol.ProviderStatus{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return p.statusLocked(), nil
}

// Verify checks that a configured provider connection has credentials and updates its verification status.
func (p *ProviderService) Verify(_ context.Context, req protocol.ProviderVerifyRequest) (protocol.ProviderStatus, *protocol.ApiError) {
	p.setting.mu.Lock()
	defer p.setting.mu.Unlock()
	prov := p.ensureProvidersLocked()
	if req.Revision != 0 && req.Revision != prov.Revision {
		return protocol.ProviderStatus{}, protocol.NewApiError(protocol.BizCodeProviderRefused, "provider revision conflict")
	}
	now := p.setting.nowMS()
	found := false
	for i := range prov.Connections {
		if prov.Connections[i].ID == req.Connection {
			found = true
			hasKey := strings.TrimSpace(prov.Connections[i].Key) != "" ||
				(prov.Connections[i].Adapter == protocol.ProviderConnectionAdapterDeepSeek && p.setting.envDeepSeekKey != "") ||
				(prov.Connections[i].Adapter == protocol.ProviderConnectionAdapterMoss && p.setting.envMossKey != "")
			if len(prov.Connections[i].Models) == 0 {
				prov.Connections[i].Models = defaultModelsForAdapter(prov.Connections[i].Adapter)
			}
			if hasKey {
				prov.Connections[i].Verification = &protocol.ProviderVerification{
					Status:    protocol.ProviderVerificationStatusVerified,
					CheckedAt: &now,
				}
			} else {
				msg := "missing API key"
				prov.Connections[i].Verification = &protocol.ProviderVerification{
					Status:    protocol.ProviderVerificationStatusFailed,
					CheckedAt: &now,
					Error:     &msg,
				}
			}
			break
		}
	}
	if !found {
		return protocol.ProviderStatus{}, protocol.NewApiError(protocol.BizCodeNotFound, "provider connection not found")
	}
	prov.Revision++
	_ = p.setting.saveLocked()
	return p.statusLocked(), nil
}

// ListVoices returns built-in or configured voice presets for a connection.
func (p *ProviderService) ListVoices(_ context.Context, req protocol.ProviderVoiceRequest) (protocol.ProviderVoiceListing, *protocol.ApiError) {
	p.setting.mu.RLock()
	defer p.setting.mu.RUnlock()
	rev := int64(1)
	if p.setting.data.Providers != nil {
		rev = p.setting.data.Providers.Revision
	}
	return protocol.ProviderVoiceListing{
		Connection: req.Connection,
		Revision:   rev,
		Voices: []protocol.ProviderVoiceListingVoices{
			{Id: "6c3152b1-1d4f-4e49-ade3-09f447712fec", Name: "暖暖", CreatedAtSeconds: 1700000000},
			{Id: "6cc93520-3207-4f7a-bca9-2d560b9c306b", Name: "沐沐", CreatedAtSeconds: 1700000001},
		},
		HasMore: false,
	}, nil
}

func (p *ProviderService) statusLocked() protocol.ProviderStatus {
	prov := p.ensureProvidersLocked()
	conns := make([]protocol.ProviderConnection, 0, len(prov.Connections))
	for _, c := range prov.Connections {
		fallback := ""
		if c.Adapter == protocol.ProviderConnectionAdapterDeepSeek {
			fallback = p.setting.envDeepSeekKey
		} else if c.Adapter == protocol.ProviderConnectionAdapterMoss {
			fallback = p.setting.envMossKey
		}
		conns = append(conns, protocol.ProviderConnection{
			Id:           c.ID,
			Name:         c.Name,
			Adapter:      c.Adapter,
			Enabled:      c.Enabled,
			Key:          KeyStatusFor(c.Key, fallback),
			BaseUrl:      c.BaseURL,
			Models:       c.Models,
			Verification: c.Verification,
		})
	}
	var ws *protocol.WebSearchConfig
	if prov.WebSearch != nil {
		ws = &protocol.WebSearchConfig{
			Engine:  prov.WebSearch.Engine,
			Key:     KeyStatusFor(prov.WebSearch.Key, ""),
			BaseUrl: prov.WebSearch.BaseURL,
		}
	}
	chat := protocol.ReadinessNotReady(protocol.MissingDeepseekKey)
	if p.setting.hasChatKeyLocked() {
		chat = protocol.ReadinessReady()
	}
	return protocol.ProviderStatus{
		Revision:      prov.Revision,
		Connections:   conns,
		Orchestrator:  prov.Orchestrator,
		Polish:        prov.Polish,
		Image:         prov.Image,
		Live:          prov.Live,
		Speakers:      prov.Speakers,
		VoiceDesign:   prov.VoiceDesign,
		Transcription: prov.Transcription,
		Vision:        prov.Vision,
		Understanding: prov.Understanding,
		Speech:        prov.Speech,
		ScenePolicies: prov.ScenePolicies,
		WebSearch:     ws,
		Chat:          chat,
	}
}

// EffectiveMossLiveAccount resolves the active MOSS-Live-1.1 API key, realtime WebSocket base URL,
// and model ID from the `live` scene binding, any enabled MOSS provider connection, or MOSS_API_KEY.
func (p *ProviderService) EffectiveMossLiveAccount() (apiKey, wsURL, model string, ok bool) {
	p.setting.mu.Lock()
	defer p.setting.mu.Unlock()
	prov := p.ensureProvidersLocked()

	normalizeWS := func(rawBase *string) string {
		if rawBase == nil || strings.TrimSpace(*rawBase) == "" {
			return "wss://api.mosi.cn/v1/realtime"
		}
		u := strings.TrimRight(strings.TrimSpace(*rawBase), "/")
		switch {
		case strings.HasPrefix(u, "wss://") || strings.HasPrefix(u, "ws://"):
			if !strings.HasSuffix(u, "/realtime") {
				if strings.HasSuffix(u, "/v1") {
					return u + "/realtime"
				}
			}
			return u
		case strings.HasPrefix(u, "https://"):
			u = "wss://" + strings.TrimPrefix(u, "https://")
		case strings.HasPrefix(u, "http://"):
			u = "ws://" + strings.TrimPrefix(u, "http://")
		}
		if strings.HasSuffix(u, "/v1") {
			return u + "/realtime"
		}
		if !strings.HasSuffix(u, "/realtime") {
			return u + "/v1/realtime"
		}
		return u
	}

	if prov.Live != nil && strings.TrimSpace(prov.Live.Connection) != "" {
		for _, c := range prov.Connections {
			if c.ID != prov.Live.Connection || !c.Enabled {
				continue
			}
			key := strings.TrimSpace(c.Key)
			if key == "" && c.Adapter == protocol.ProviderConnectionAdapterMoss {
				key = p.setting.envMossKey
			}
			if key == "" {
				break
			}
			m := strings.TrimSpace(prov.Live.Model)
			if m == "" || strings.HasPrefix(m, "moss-tts") {
				m = "moss-live-1.1"
			}
			return key, normalizeWS(c.BaseURL), m, true
		}
	}

	for _, c := range prov.Connections {
		if c.Adapter != protocol.ProviderConnectionAdapterMoss || !c.Enabled {
			continue
		}
		key := strings.TrimSpace(c.Key)
		if key == "" {
			key = p.setting.envMossKey
		}
		if key == "" {
			continue
		}
		return key, normalizeWS(c.BaseURL), "moss-live-1.1", true
	}

	if p.setting.envMossKey != "" {
		return p.setting.envMossKey, "wss://api.mosi.cn/v1/realtime", "moss-live-1.1", true
	}
	return "", "", "", false
}
