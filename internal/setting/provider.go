package setting

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

type persistedProvider struct {
	ID           string                         `json:"id"`
	Name         string                         `json:"name"`
	Kind         protocol.ProviderKind          `json:"kind"`
	Enabled      bool                           `json:"enabled"`
	Key          string                         `json:"key,omitempty"`
	BaseURL      *string                        `json:"baseUrl,omitempty"`
	Models       []protocol.ProviderModel       `json:"models,omitempty"`
	Verification *protocol.ProviderVerification `json:"verification,omitempty"`
}

type persistedWebSearch struct {
	Engine  protocol.WebSearchEngine `json:"engine"`
	Key     string                   `json:"key,omitempty"`
	BaseURL *string                  `json:"baseUrl,omitempty"`
}

type persistedProviders struct {
	Revision      int64                          `json:"revision"`
	Items         []persistedProvider            `json:"items"`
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

// ProviderService manages LLM / multimodal providers and scene bindings.
type ProviderService struct {
	setting  *Service
	discover ModelDiscoverer
}

// NewProvider creates a ProviderService backed by Service's persisted settings.json.
func NewProvider(setting *Service) *ProviderService {
	return &ProviderService{setting: setting}
}

// WithLiveDiscovery enables real upstream `/models` verification and model discovery using client.
func (p *ProviderService) WithLiveDiscovery(client *http.Client) *ProviderService {
	p.discover = func(ctx context.Context, kind protocol.ProviderKind, baseURL, apiKey string) ([]protocol.ProviderModel, error) {
		return discoverModelsWithClient(ctx, client, kind, baseURL, apiKey)
	}
	return p
}

// WithModelDiscoverer overrides the upstream model discovery hook (primarily for tests).
func (p *ProviderService) WithModelDiscoverer(fn ModelDiscoverer) *ProviderService {
	p.discover = fn
	return p
}

func (p *ProviderService) ensureProvidersLocked() *persistedProviders {
	if p.setting.data.Providers == nil {
		p.setting.data.Providers = &persistedProviders{
			Revision: 1,
			Items: []persistedProvider{
				{
					ID:      "deepseek",
					Name:    "DeepSeek",
					Kind:    protocol.ProviderKindDeepSeek,
					Enabled: true,
					Models:  defaultModelsForKind(protocol.ProviderKindDeepSeek),
				},
				{
					ID:      "moss",
					Name:    "MOSS",
					Kind:    protocol.ProviderKindMoss,
					Enabled: true,
					Models:  defaultModelsForKind(protocol.ProviderKindMoss),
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

func (prov *persistedProviders) sceneBindingSlot(scene protocol.ProviderScene) **protocol.ProviderBinding {
	switch scene {
	case protocol.ProviderSceneOrchestrator:
		return &prov.Orchestrator
	case protocol.ProviderScenePolish:
		return &prov.Polish
	case protocol.ProviderSceneImage:
		return &prov.Image
	case protocol.ProviderSceneLive:
		return &prov.Live
	case protocol.ProviderSceneSpeakers:
		return &prov.Speakers
	case protocol.ProviderSceneVoiceDesign:
		return &prov.VoiceDesign
	case protocol.ProviderSceneTranscription:
		return &prov.Transcription
	case protocol.ProviderSceneVision:
		return &prov.Vision
	case protocol.ProviderSceneUnderstanding:
		return &prov.Understanding
	case protocol.ProviderSceneSpeech:
		return &prov.Speech
	default:
		return nil
	}
}

func findProviderIndex(items []persistedProvider, id string) int {
	for i := range items {
		if items[i].ID == id {
			return i
		}
	}
	return -1
}

// SceneAccount resolves the active provider, revision, model, and secret key bound to scene.
func (p *ProviderService) SceneAccount(scene protocol.ProviderScene) (*protocol.SceneAccount, bool) {
	p.setting.mu.Lock()
	defer p.setting.mu.Unlock()
	prov := p.ensureProvidersLocked()
	if slot := prov.sceneBindingSlot(scene); slot != nil && *slot != nil && strings.TrimSpace((*slot).Provider) != "" && strings.TrimSpace((*slot).Model) != "" {
		return p.providerAccountLocked(prov, (*slot).Provider, (*slot).Model)
	}
	if defModel, ok := defaultMossModelForScene(scene); ok {
		for _, item := range prov.Items {
			if item.Kind == protocol.ProviderKindMoss && item.Enabled {
				if acc, ok := p.providerAccountLocked(prov, item.ID, defModel); ok {
					return acc, true
				}
			}
		}
		if p.setting.envMossKey != "" {
			return &protocol.SceneAccount{
				Provider: "moss",
				Revision: prov.Revision,
				Model:    defModel,
				BaseURL:  protocol.MossBaseURL,
				Key:      protocol.NewSecret(p.setting.envMossKey),
			}, true
		}
	}
	return nil, false
}

// ProviderAccount resolves an enabled provider's credentials and revision by provider ID.
func (p *ProviderService) ProviderAccount(providerID, model string) (*protocol.SceneAccount, bool) {
	p.setting.mu.Lock()
	defer p.setting.mu.Unlock()
	prov := p.ensureProvidersLocked()
	return p.providerAccountLocked(prov, providerID, model)
}

func (p *ProviderService) providerAccountLocked(prov *persistedProviders, providerID, model string) (*protocol.SceneAccount, bool) {
	for _, item := range prov.Items {
		if item.ID != providerID || !item.Enabled {
			continue
		}
		key := strings.TrimSpace(item.Key)
		if key == "" && item.Kind == protocol.ProviderKindDeepSeek {
			key = p.setting.envDeepSeekKey
		}
		if key == "" && item.Kind == protocol.ProviderKindMoss {
			key = p.setting.envMossKey
		}
		if key == "" {
			return nil, false
		}
		return &protocol.SceneAccount{
			Provider: item.ID,
			Revision: prov.Revision,
			Model:    model,
			BaseURL:  p.effectiveBaseURLLocked(item),
			Key:      protocol.NewSecret(key),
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

	oldItems := make(map[string]persistedProvider, len(prov.Items))
	for _, item := range prov.Items {
		oldItems[item.ID] = item
	}

	nextItems := make([]persistedProvider, 0, len(upd.Providers))
	seenIDs := make(map[string]struct{}, len(upd.Providers))
	for _, item := range upd.Providers {
		id := strings.TrimSpace(item.Id)
		if id == "" {
			return protocol.ProviderStatus{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "provider id required")
		}
		if strings.ContainsAny(id, "/ \t\r\n") {
			return protocol.ProviderStatus{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "provider id cannot contain '/' or whitespace")
		}
		if _, dup := seenIDs[id]; dup {
			return protocol.ProviderStatus{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "duplicate provider id: "+id)
		}
		seenIDs[id] = struct{}{}
		prev := oldItems[id]
		key := prev.Key
		if item.Key.Set {
			if item.Key.Value == nil {
				key = ""
			} else {
				key = strings.TrimSpace(*item.Key.Value)
			}
		}
		baseURL := prev.BaseURL
		if item.BaseUrl.Set {
			if item.BaseUrl.Value == nil {
				baseURL = nil
			} else {
				v := strings.TrimSpace(*item.BaseUrl.Value)
				baseURL = &v
			}
		}
		verification := prev.Verification
		baseURLChanged := (prev.BaseURL == nil) != (baseURL == nil) || (prev.BaseURL != nil && baseURL != nil && *prev.BaseURL != *baseURL)
		if key != prev.Key || item.Kind != prev.Kind || baseURLChanged {
			verification = nil
		}
		models := prev.Models
		if item.Models != nil {
			models = normalizeSubmittedModels(item.Kind, *item.Models)
		} else if len(models) == 0 || item.Kind != prev.Kind {
			models = defaultModelsForKind(item.Kind)
		}
		nextItems = append(nextItems, persistedProvider{
			ID:           id,
			Name:         strings.TrimSpace(item.Name),
			Kind:         item.Kind,
			Enabled:      item.Enabled,
			Key:          key,
			BaseURL:      baseURL,
			Models:       models,
			Verification: verification,
		})
	}
	if len(upd.Providers) > 0 {
		prov.Items = nextItems
		// Keep legacy DeepSeekAPIKey strictly aligned with enabled DeepSeek providers
		// so disabling or deleting the DeepSeek provider cannot resurrect a stale key.
		syncedDSKey := ""
		for _, item := range prov.Items {
			if item.Kind == protocol.ProviderKindDeepSeek && item.Enabled {
				if k := strings.TrimSpace(item.Key); k != "" {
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
	if len(upd.Providers) > 0 {
		pruneRemovedProviderBindings(prov, seenIDs)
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
	if p.setting.bumpDomain != nil {
		p.setting.bumpDomain(protocol.StampProviders)
	}
	return p.statusLocked(), nil
}

// Verify checks that a configured provider connection has valid credentials, discovers upstream
// models when live discovery is enabled, and updates its verification status.
func (p *ProviderService) Verify(ctx context.Context, req protocol.ProviderVerifyRequest) (protocol.ProviderStatus, *protocol.ApiError) {
	p.setting.mu.Lock()
	prov := p.ensureProvidersLocked()
	if req.Revision != 0 && req.Revision != prov.Revision {
		p.setting.mu.Unlock()
		return protocol.ProviderStatus{}, protocol.NewApiError(protocol.BizCodeProviderRefused, "provider revision conflict")
	}

	idx := findProviderIndex(prov.Items, req.Provider)
	if idx < 0 {
		p.setting.mu.Unlock()
		return protocol.ProviderStatus{}, protocol.NewApiError(protocol.BizCodeNotFound, "provider not found")
	}

	item := prov.Items[idx]
	key := p.effectiveProviderKeyLocked(item)
	baseURL := p.effectiveBaseURLLocked(item)
	discover := p.discover
	p.setting.mu.Unlock()

	var discovered []protocol.ProviderModel
	var probeErr error
	missingEndpoint := item.Kind == protocol.ProviderKindCustomOpenAi && strings.TrimSpace(baseURL) == ""
	if key != "" && !missingEndpoint && discover != nil {
		discovered, probeErr = discover(ctx, item.Kind, baseURL, key)
	}

	p.setting.mu.Lock()
	defer p.setting.mu.Unlock()
	prov = p.ensureProvidersLocked()
	if req.Revision != 0 && req.Revision != prov.Revision {
		return protocol.ProviderStatus{}, protocol.NewApiError(protocol.BizCodeProviderRefused, "provider revision conflict")
	}
	idx = findProviderIndex(prov.Items, req.Provider)
	if idx < 0 {
		return protocol.ProviderStatus{}, protocol.NewApiError(protocol.BizCodeNotFound, "provider not found")
	}

	now := p.setting.nowMS()
	cur := &prov.Items[idx]
	failMsg := ""
	switch {
	case key == "":
		failMsg = "missing API key"
	case missingEndpoint:
		failMsg = "missing endpoint URL"
	case probeErr != nil && !httpErrorStatusIn(probeErr, http.StatusNotFound, http.StatusMethodNotAllowed):
		failMsg = probeErr.Error()
		if httpErrorStatusIn(probeErr, http.StatusUnauthorized, http.StatusForbidden) {
			failMsg = "API key rejected (" + failMsg + ")"
		}
	}
	if failMsg != "" {
		cur.Verification = &protocol.ProviderVerification{
			Status:    protocol.ProviderVerificationStatusFailed,
			CheckedAt: &now,
			Error:     &failMsg,
		}
	} else {
		if len(discovered) > 0 {
			cur.Models = mergeCustomAndDiscoveredModels(cur.Models, discovered)
		} else if len(cur.Models) == 0 {
			cur.Models = defaultModelsForKind(cur.Kind)
		}
		cur.Verification = &protocol.ProviderVerification{
			Status:    protocol.ProviderVerificationStatusVerified,
			CheckedAt: &now,
		}
	}
	prov.Revision++
	_ = p.setting.saveLocked()
	if p.setting.bumpDomain != nil {
		p.setting.bumpDomain(protocol.StampProviders)
	}
	return p.statusLocked(), nil
}

// ListVoices returns built-in or configured voice presets for a provider.
func (p *ProviderService) ListVoices(_ context.Context, req protocol.ProviderVoiceRequest) (protocol.ProviderVoiceListing, *protocol.ApiError) {
	p.setting.mu.RLock()
	defer p.setting.mu.RUnlock()
	rev := int64(1)
	if p.setting.data.Providers != nil {
		rev = p.setting.data.Providers.Revision
	}
	return protocol.ProviderVoiceListing{
		Provider: req.Provider,
		Revision: rev,
		Voices: []protocol.ProviderVoiceListingVoices{
			{Id: "6c3152b1-1d4f-4e49-ade3-09f447712fec", Name: "暖暖", CreatedAtSeconds: 1700000000},
			{Id: "6cc93520-3207-4f7a-bca9-2d560b9c306b", Name: "沐沐", CreatedAtSeconds: 1700000001},
		},
		HasMore: false,
	}, nil
}

func (p *ProviderService) statusLocked() protocol.ProviderStatus {
	prov := p.ensureProvidersLocked()
	items := make([]protocol.Provider, 0, len(prov.Items))
	for _, item := range prov.Items {
		fallback := ""
		if item.Kind == protocol.ProviderKindDeepSeek {
			fallback = p.setting.envDeepSeekKey
		} else if item.Kind == protocol.ProviderKindMoss {
			fallback = p.setting.envMossKey
		}
		items = append(items, protocol.Provider{
			Id:           item.ID,
			Name:         item.Name,
			Kind:         item.Kind,
			Enabled:      item.Enabled,
			Key:          KeyStatusFor(item.Key, fallback),
			BaseUrl:      item.BaseURL,
			Models:       item.Models,
			Verification: item.Verification,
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
		Providers:     items,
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

	if prov.Live != nil && strings.TrimSpace(prov.Live.Provider) != "" {
		for _, item := range prov.Items {
			if item.ID != prov.Live.Provider || !item.Enabled {
				continue
			}
			key := strings.TrimSpace(item.Key)
			if key == "" && item.Kind == protocol.ProviderKindMoss {
				key = p.setting.envMossKey
			}
			if key == "" {
				break
			}
			m := strings.TrimSpace(prov.Live.Model)
			if m == "" || strings.HasPrefix(m, "moss-tts") {
				m = "moss-live-1.1"
			}
			return key, normalizeWS(item.BaseURL), m, true
		}
	}

	for _, item := range prov.Items {
		if item.Kind != protocol.ProviderKindMoss || !item.Enabled {
			continue
		}
		key := strings.TrimSpace(item.Key)
		if key == "" {
			key = p.setting.envMossKey
		}
		if key == "" {
			continue
		}
		return key, normalizeWS(item.BaseURL), "moss-live-1.1", true
	}

	if p.setting.envMossKey != "" {
		return p.setting.envMossKey, "wss://api.mosi.cn/v1/realtime", "moss-live-1.1", true
	}
	return "", "", "", false
}

func pruneRemovedProviderBindings(prov *persistedProviders, liveIDs map[string]struct{}) {
	for _, sc := range protocol.AllProviderScenes {
		if slot := prov.sceneBindingSlot(sc); slot != nil && *slot != nil {
			if _, ok := liveIDs[strings.TrimSpace((*slot).Provider)]; !ok {
				*slot = nil
			}
		}
	}
	for i := range prov.ScenePolicies {
		prov.ScenePolicies[i].Fallbacks = slices.DeleteFunc(prov.ScenePolicies[i].Fallbacks, func(fb protocol.ProviderBinding) bool {
			_, ok := liveIDs[strings.TrimSpace(fb.Provider)]
			return !ok
		})
	}
}
