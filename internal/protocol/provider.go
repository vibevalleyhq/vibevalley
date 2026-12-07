package protocol

import "encoding/json"

// OptionalNullableString encodes Rust's `#[serde(default, with = "::serde_with::rust::double_option")] Option<Option<String>>`:
//   - Set == false: field omitted on JSON marshal (keeps existing value)
//   - Set == true, Value == nil: field marshals as JSON `null` (clears existing value)
//   - Set == true, Value != nil: field marshals as JSON string (replaces existing value)
type OptionalNullableString struct {
	Set   bool
	Value *string
}

func KeepString() OptionalNullableString {
	return OptionalNullableString{}
}

func ClearString() OptionalNullableString {
	return OptionalNullableString{Set: true, Value: nil}
}

func SetString(v string) OptionalNullableString {
	return OptionalNullableString{Set: true, Value: &v}
}

func (o OptionalNullableString) IsZero() bool { return !o.Set }

func (o OptionalNullableString) MarshalJSON() ([]byte, error) {
	if !o.Set || o.Value == nil {
		return []byte("null"), nil
	}
	return json.Marshal(*o.Value)
}

func (o *OptionalNullableString) UnmarshalJSON(data []byte) error {
	o.Set = true
	if isNullJSON(data) {
		o.Value = nil
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	o.Value = &s
	return nil
}

type ModelCapability string

const (
	ModelCapabilityChat     ModelCapability = "chat"
	ModelCapabilityAsr      ModelCapability = "asr"
	ModelCapabilityTts      ModelCapability = "tts"
	ModelCapabilityRealtime ModelCapability = "realtime"
	ModelCapabilityVision   ModelCapability = "vision"
	ModelCapabilityImage    ModelCapability = "image"
)

var AllModelCapabilities = []ModelCapability{
	ModelCapabilityChat,
	ModelCapabilityAsr,
	ModelCapabilityTts,
	ModelCapabilityRealtime,
	ModelCapabilityVision,
	ModelCapabilityImage,
}

func ParseModelCapability(s string) (ModelCapability, bool) {
	switch ModelCapability(s) {
	case ModelCapabilityChat,
		ModelCapabilityAsr,
		ModelCapabilityTts,
		ModelCapabilityRealtime,
		ModelCapabilityVision,
		ModelCapabilityImage:
		return ModelCapability(s), true
	default:
		return "", false
	}
}

func (c *ModelCapability) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ModelCapability", ParseModelCapability, c)
}

type ProviderModel struct {
	Id             string            `json:"id"`
	Owner          string            `json:"owner"`
	Capabilities   []ModelCapability `json:"capabilities"`
	ContextWindow  *int64            `json:"contextWindow,omitempty"`
	InputPriceUsd  *float64          `json:"inputPriceUsd,omitempty"`
	OutputPriceUsd *float64          `json:"outputPriceUsd,omitempty"`
}

func (m ProviderModel) MarshalJSON() ([]byte, error) {
	type alias ProviderModel
	cp := alias(m)
	cp.Capabilities = NonNilSlice(cp.Capabilities)
	return json.Marshal(cp)
}

type ProviderConnectionAdapter string

const (
	ProviderConnectionAdapterDeepSeek     ProviderConnectionAdapter = "deepseek"
	ProviderConnectionAdapterMiniMax      ProviderConnectionAdapter = "minimax"
	ProviderConnectionAdapterMoss         ProviderConnectionAdapter = "moss"
	ProviderConnectionAdapterKimi         ProviderConnectionAdapter = "kimi"
	ProviderConnectionAdapterOpenRouter   ProviderConnectionAdapter = "openrouter"
	ProviderConnectionAdapterQwen         ProviderConnectionAdapter = "qwen"
	ProviderConnectionAdapterZhipu        ProviderConnectionAdapter = "zhipu"
	ProviderConnectionAdapterSiliconFlow  ProviderConnectionAdapter = "siliconflow"
	ProviderConnectionAdapterDoubao       ProviderConnectionAdapter = "doubao"
	ProviderConnectionAdapterOpenAi       ProviderConnectionAdapter = "openai"
	ProviderConnectionAdapterAnthropic    ProviderConnectionAdapter = "anthropic"
	ProviderConnectionAdapterGemini       ProviderConnectionAdapter = "gemini"
	ProviderConnectionAdapterGrok         ProviderConnectionAdapter = "grok"
	ProviderConnectionAdapterCustomOpenAi ProviderConnectionAdapter = "custom"
)

var AllProviderConnectionAdapters = []ProviderConnectionAdapter{
	ProviderConnectionAdapterDeepSeek,
	ProviderConnectionAdapterMiniMax,
	ProviderConnectionAdapterMoss,
	ProviderConnectionAdapterKimi,
	ProviderConnectionAdapterOpenRouter,
	ProviderConnectionAdapterQwen,
	ProviderConnectionAdapterZhipu,
	ProviderConnectionAdapterSiliconFlow,
	ProviderConnectionAdapterDoubao,
	ProviderConnectionAdapterOpenAi,
	ProviderConnectionAdapterAnthropic,
	ProviderConnectionAdapterGemini,
	ProviderConnectionAdapterGrok,
	ProviderConnectionAdapterCustomOpenAi,
}

func ParseProviderConnectionAdapter(s string) (ProviderConnectionAdapter, bool) {
	switch ProviderConnectionAdapter(s) {
	case ProviderConnectionAdapterDeepSeek,
		ProviderConnectionAdapterMiniMax,
		ProviderConnectionAdapterMoss,
		ProviderConnectionAdapterKimi,
		ProviderConnectionAdapterOpenRouter,
		ProviderConnectionAdapterQwen,
		ProviderConnectionAdapterZhipu,
		ProviderConnectionAdapterSiliconFlow,
		ProviderConnectionAdapterDoubao,
		ProviderConnectionAdapterOpenAi,
		ProviderConnectionAdapterAnthropic,
		ProviderConnectionAdapterGemini,
		ProviderConnectionAdapterGrok,
		ProviderConnectionAdapterCustomOpenAi:
		return ProviderConnectionAdapter(s), true
	default:
		return "", false
	}
}

func (a *ProviderConnectionAdapter) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ProviderConnectionAdapter", ParseProviderConnectionAdapter, a)
}

type WebSearchEngine string

const (
	WebSearchEngineAuto    WebSearchEngine = "auto"
	WebSearchEngineTavily  WebSearchEngine = "tavily"
	WebSearchEngineExa     WebSearchEngine = "exa"
	WebSearchEngineBrave   WebSearchEngine = "brave"
	WebSearchEngineBocha   WebSearchEngine = "bocha"
	WebSearchEngineSearxng WebSearchEngine = "searxng"
)

var AllWebSearchEngines = []WebSearchEngine{
	WebSearchEngineAuto,
	WebSearchEngineTavily,
	WebSearchEngineExa,
	WebSearchEngineBrave,
	WebSearchEngineBocha,
	WebSearchEngineSearxng,
}

func ParseWebSearchEngine(s string) (WebSearchEngine, bool) {
	switch WebSearchEngine(s) {
	case WebSearchEngineAuto,
		WebSearchEngineTavily,
		WebSearchEngineExa,
		WebSearchEngineBrave,
		WebSearchEngineBocha,
		WebSearchEngineSearxng:
		return WebSearchEngine(s), true
	default:
		return "", false
	}
}

func (e *WebSearchEngine) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "WebSearchEngine", ParseWebSearchEngine, e)
}

type WebSearchConfig struct {
	Engine  WebSearchEngine `json:"engine"`
	Key     KeyStatus       `json:"key"`
	BaseUrl *string         `json:"baseUrl,omitempty"`
}

func (c WebSearchConfig) MarshalJSON() ([]byte, error) {
	type alias WebSearchConfig
	cp := alias(c)
	if cp.Engine == "" {
		cp.Engine = WebSearchEngineAuto
	}
	return json.Marshal(cp)
}

func (c *WebSearchConfig) UnmarshalJSON(data []byte) error {
	type alias WebSearchConfig
	var tmp alias
	if err := json.Unmarshal(data, &tmp); err != nil {
		return err
	}
	if tmp.Engine == "" {
		tmp.Engine = WebSearchEngineAuto
	}
	*c = WebSearchConfig(tmp)
	return nil
}

type WebSearchUpdate struct {
	Engine  WebSearchEngine        `json:"engine"`
	Key     OptionalNullableString `json:"key,omitzero"`
	BaseUrl OptionalNullableString `json:"baseUrl,omitzero"`
}

func (u WebSearchUpdate) MarshalJSON() ([]byte, error) {
	type alias WebSearchUpdate
	cp := alias(u)
	if cp.Engine == "" {
		cp.Engine = WebSearchEngineAuto
	}
	return json.Marshal(cp)
}

func (u *WebSearchUpdate) UnmarshalJSON(data []byte) error {
	type alias WebSearchUpdate
	var tmp alias
	if err := json.Unmarshal(data, &tmp); err != nil {
		return err
	}
	if tmp.Engine == "" {
		tmp.Engine = WebSearchEngineAuto
	}
	*u = WebSearchUpdate(tmp)
	return nil
}

type ProviderVerificationStatus string

const (
	ProviderVerificationStatusUnverified ProviderVerificationStatus = "unverified"
	ProviderVerificationStatusVerified   ProviderVerificationStatus = "verified"
	ProviderVerificationStatusFailed     ProviderVerificationStatus = "failed"
)

var AllProviderVerificationStatuses = []ProviderVerificationStatus{
	ProviderVerificationStatusUnverified,
	ProviderVerificationStatusVerified,
	ProviderVerificationStatusFailed,
}

func ParseProviderVerificationStatus(s string) (ProviderVerificationStatus, bool) {
	switch ProviderVerificationStatus(s) {
	case ProviderVerificationStatusUnverified,
		ProviderVerificationStatusVerified,
		ProviderVerificationStatusFailed:
		return ProviderVerificationStatus(s), true
	default:
		return "", false
	}
}

func (v *ProviderVerificationStatus) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ProviderVerificationStatus", ParseProviderVerificationStatus, v)
}

type ProviderVerification struct {
	Status    ProviderVerificationStatus `json:"status"`
	CheckedAt *int64                     `json:"checkedAt,omitempty"`
	Error     *string                    `json:"error,omitempty"`
}

func (v ProviderVerification) MarshalJSON() ([]byte, error) {
	type alias ProviderVerification
	cp := alias(v)
	if cp.Status == "" {
		cp.Status = ProviderVerificationStatusUnverified
	}
	return json.Marshal(cp)
}

func (v *ProviderVerification) UnmarshalJSON(data []byte) error {
	type alias ProviderVerification
	var tmp alias
	if err := json.Unmarshal(data, &tmp); err != nil {
		return err
	}
	if tmp.Status == "" {
		tmp.Status = ProviderVerificationStatusUnverified
	}
	*v = ProviderVerification(tmp)
	return nil
}

type ProviderConnection struct {
	Id           string                    `json:"id"`
	Name         string                    `json:"name"`
	Adapter      ProviderConnectionAdapter `json:"adapter"`
	Enabled      bool                      `json:"enabled"`
	Key          KeyStatus                 `json:"key"`
	BaseUrl      *string                   `json:"baseUrl,omitempty"`
	Models       []ProviderModel           `json:"models"`
	Verification *ProviderVerification     `json:"verification,omitempty"`
}

func (c ProviderConnection) MarshalJSON() ([]byte, error) {
	type alias ProviderConnection
	cp := alias(c)
	cp.Models = NonNilSlice(cp.Models)
	return json.Marshal(cp)
}

type ProviderBinding struct {
	Connection string `json:"connection"`
	Model      string `json:"model"`
}

type ProviderScene string

const (
	ProviderSceneOrchestrator  ProviderScene = "orchestrator"
	ProviderScenePolish        ProviderScene = "polish"
	ProviderSceneTranscription ProviderScene = "transcription"
	ProviderSceneSpeech        ProviderScene = "speech"
	ProviderSceneSpeakers      ProviderScene = "speakers"
	ProviderSceneVoiceDesign   ProviderScene = "voiceDesign"
	ProviderSceneLive          ProviderScene = "live"
	ProviderSceneVision        ProviderScene = "vision"
	ProviderSceneImage         ProviderScene = "image"
	ProviderSceneUnderstanding ProviderScene = "understanding"
)

var AllProviderScenes = []ProviderScene{
	ProviderSceneOrchestrator,
	ProviderScenePolish,
	ProviderSceneTranscription,
	ProviderSceneSpeech,
	ProviderSceneSpeakers,
	ProviderSceneVoiceDesign,
	ProviderSceneLive,
	ProviderSceneVision,
	ProviderSceneImage,
	ProviderSceneUnderstanding,
}

func ParseProviderScene(s string) (ProviderScene, bool) {
	switch ProviderScene(s) {
	case ProviderSceneOrchestrator,
		ProviderScenePolish,
		ProviderSceneTranscription,
		ProviderSceneSpeech,
		ProviderSceneSpeakers,
		ProviderSceneVoiceDesign,
		ProviderSceneLive,
		ProviderSceneVision,
		ProviderSceneImage,
		ProviderSceneUnderstanding:
		return ProviderScene(s), true
	default:
		return "", false
	}
}

func (s ProviderScene) I18nKey() string {
	return "server.provider.use." + string(s)
}

func (s ProviderScene) RequiredCapability() ModelCapability {
	switch s {
	case ProviderSceneOrchestrator, ProviderScenePolish:
		return ModelCapabilityChat
	case ProviderSceneTranscription:
		return ModelCapabilityAsr
	case ProviderSceneSpeech, ProviderSceneSpeakers, ProviderSceneVoiceDesign:
		return ModelCapabilityTts
	case ProviderSceneLive:
		return ModelCapabilityRealtime
	case ProviderSceneVision, ProviderSceneUnderstanding:
		return ModelCapabilityVision
	case ProviderSceneImage:
		return ModelCapabilityImage
	default:
		return ModelCapabilityChat
	}
}

func (s *ProviderScene) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ProviderScene", ParseProviderScene, s)
}

type ProviderScenePolicy struct {
	Scene     ProviderScene     `json:"scene"`
	Fallbacks []ProviderBinding `json:"fallbacks"`
	WebSearch *bool             `json:"webSearch,omitempty"`
}

func (p ProviderScenePolicy) MarshalJSON() ([]byte, error) {
	type alias ProviderScenePolicy
	cp := alias(p)
	cp.Fallbacks = NonNilSlice(cp.Fallbacks)
	return json.Marshal(cp)
}

type ProviderStatus struct {
	Revision      int64                 `json:"revision"`
	Connections   []ProviderConnection  `json:"connections"`
	Orchestrator  *ProviderBinding      `json:"orchestrator"`
	Polish        *ProviderBinding      `json:"polish"`
	Image         *ProviderBinding      `json:"image"`
	Live          *ProviderBinding      `json:"live"`
	Speakers      *ProviderBinding      `json:"speakers"`
	VoiceDesign   *ProviderBinding      `json:"voiceDesign"`
	Transcription *ProviderBinding      `json:"transcription"`
	Vision        *ProviderBinding      `json:"vision"`
	Understanding *ProviderBinding      `json:"understanding"`
	Speech        *ProviderBinding      `json:"speech"`
	ScenePolicies []ProviderScenePolicy `json:"scenePolicies"`
	WebSearch     *WebSearchConfig      `json:"webSearch,omitempty"`
	Chat          Readiness             `json:"chat"`
}

func (s ProviderStatus) MarshalJSON() ([]byte, error) {
	type alias ProviderStatus
	cp := alias(s)
	cp.Connections = NonNilSlice(cp.Connections)
	cp.ScenePolicies = NonNilSlice(cp.ScenePolicies)
	return json.Marshal(cp)
}

func (s *ProviderStatus) UnmarshalJSON(data []byte) error {
	type rawStatus struct {
		Revision      int64                 `json:"revision"`
		Connections   []ProviderConnection  `json:"connections"`
		Orchestrator  *ProviderBinding      `json:"orchestrator"`
		Polish        *ProviderBinding      `json:"polish"`
		Image         *ProviderBinding      `json:"image"`
		Live          *ProviderBinding      `json:"live"`
		Speakers      *ProviderBinding      `json:"speakers"`
		VoiceDesign   *ProviderBinding      `json:"voiceDesign"`
		Transcription *ProviderBinding      `json:"transcription"`
		Vision        *ProviderBinding      `json:"vision"`
		Understanding *ProviderBinding      `json:"understanding"`
		Speech        *ProviderBinding      `json:"speech"`
		ScenePolicies []ProviderScenePolicy `json:"scenePolicies"`
		WebSearch     *WebSearchConfig      `json:"webSearch,omitempty"`
		Chat          *Readiness            `json:"chat"`
	}
	var raw rawStatus
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	chat := DefaultReadiness()
	if raw.Chat != nil {
		chat = *raw.Chat
	}
	*s = ProviderStatus{
		Revision:      raw.Revision,
		Connections:   raw.Connections,
		Orchestrator:  raw.Orchestrator,
		Polish:        raw.Polish,
		Image:         raw.Image,
		Live:          raw.Live,
		Speakers:      raw.Speakers,
		VoiceDesign:   raw.VoiceDesign,
		Transcription: raw.Transcription,
		Vision:        raw.Vision,
		Understanding: raw.Understanding,
		Speech:        raw.Speech,
		ScenePolicies: raw.ScenePolicies,
		WebSearch:     raw.WebSearch,
		Chat:          chat,
	}
	return nil
}

type ProviderConnectionUpdate struct {
	Id      string                    `json:"id"`
	Name    string                    `json:"name"`
	Adapter ProviderConnectionAdapter `json:"adapter"`
	Enabled bool                      `json:"enabled"`
	Key     OptionalNullableString    `json:"key,omitzero"`
	BaseUrl OptionalNullableString    `json:"baseUrl,omitzero"`
}

type ProviderUpdate struct {
	Revision      int64                      `json:"revision"`
	Connections   []ProviderConnectionUpdate `json:"connections"`
	Orchestrator  *ProviderBinding           `json:"orchestrator"`
	Polish        *ProviderBinding           `json:"polish"`
	Speech        *ProviderBinding           `json:"speech"`
	Understanding *ProviderBinding           `json:"understanding"`
	Image         *ProviderBinding           `json:"image"`
	Live          *ProviderBinding           `json:"live"`
	Speakers      *ProviderBinding           `json:"speakers"`
	VoiceDesign   *ProviderBinding           `json:"voiceDesign"`
	Transcription *ProviderBinding           `json:"transcription"`
	Vision        *ProviderBinding           `json:"vision"`
	ScenePolicies []ProviderScenePolicy      `json:"scenePolicies"`
	WebSearch     *WebSearchUpdate           `json:"webSearch,omitempty"`
}

func (u ProviderUpdate) MarshalJSON() ([]byte, error) {
	type alias ProviderUpdate
	cp := alias(u)
	cp.Connections = NonNilSlice(cp.Connections)
	cp.ScenePolicies = NonNilSlice(cp.ScenePolicies)
	return json.Marshal(cp)
}

type ProviderVerifyRequest struct {
	Connection string `json:"connection"`
	Revision   int64  `json:"revision"`
}

type ProviderVoiceRequest struct {
	Connection string  `json:"connection"`
	Revision   int64   `json:"revision"`
	Limit      *int64  `json:"limit,omitempty"`
	Offset     *int64  `json:"offset,omitempty"`
	After      *string `json:"after,omitempty"`
	Status     *string `json:"status,omitempty"`
}

type ProviderVoiceListingVoices struct {
	Id               string `json:"id"`
	Name             string `json:"name"`
	CreatedAtSeconds int64  `json:"createdAtSeconds"`
}

type ProviderVoiceListing struct {
	Connection string                       `json:"connection"`
	Revision   int64                        `json:"revision"`
	Voices     []ProviderVoiceListingVoices `json:"voices"`
	HasMore    bool                         `json:"hasMore"`
	NextCursor *string                      `json:"nextCursor"`
}

func (l ProviderVoiceListing) MarshalJSON() ([]byte, error) {
	type alias ProviderVoiceListing
	cp := alias(l)
	cp.Voices = NonNilSlice(cp.Voices)
	return json.Marshal(cp)
}
