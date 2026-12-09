package protocol

import (
	"encoding/json"
	"fmt"
)

type MemorySourceInfo struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	On          bool   `json:"on"`
	Off         string `json:"off"`
	CanList     bool   `json:"canList"`
	CanForget   bool   `json:"canForget"`
	Transcripts bool   `json:"transcripts"`
}

type MemorySourceKind string

const (
	MemorySourceKindNowledge MemorySourceKind = "nowledge"
	MemorySourceKindEveros   MemorySourceKind = "everos"
)

var AllMemorySourceKinds = []MemorySourceKind{
	MemorySourceKindNowledge,
	MemorySourceKindEveros,
}

func ParseMemorySourceKind(s string) (MemorySourceKind, bool) {
	switch MemorySourceKind(s) {
	case MemorySourceKindNowledge, MemorySourceKindEveros:
		return MemorySourceKind(s), true
	default:
		return "", false
	}
}

func (k *MemorySourceKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MemorySourceKind", ParseMemorySourceKind, k)
}

type MemorySource struct {
	Kind       MemorySourceKind `json:"kind"`
	Url        string           `json:"url"`
	Enabled    bool             `json:"enabled"`
	Read       bool             `json:"read"`
	Write      bool             `json:"write"`
	Everything bool             `json:"everything"`
	User       *string          `json:"user,omitempty"`
	Key        KeyStatus        `json:"key"`
}

type SpacePaths struct {
	Repos string `json:"repos"`
}

type Missing string

const (
	MissingDeepseekKey Missing = "deepseekKey"
	MissingMossAccount Missing = "mossAccount"
	MissingMossKey     Missing = "mossKey"
	MissingMossOff     Missing = "mossOff"
	MissingBinding     Missing = "binding"
)

var AllMissings = []Missing{
	MissingDeepseekKey,
	MissingMossAccount,
	MissingMossKey,
	MissingMossOff,
	MissingBinding,
}

func ParseMissing(s string) (Missing, bool) {
	switch Missing(s) {
	case MissingDeepseekKey, MissingMossAccount, MissingMossKey, MissingMossOff, MissingBinding:
		return Missing(s), true
	default:
		return "", false
	}
}

func (m *Missing) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "Missing", ParseMissing, m)
}

// Readiness is an untagged union:
//   - ready: `{"ready":true}`
//   - not ready: `{"ready":false,"missing":"<Missing>"}`
type Readiness struct {
	Ready   bool     `json:"ready"`
	Missing *Missing `json:"missing,omitempty"`
}

func ReadinessReady() Readiness {
	return Readiness{Ready: true}
}

func ReadinessNotReady(missing Missing) Readiness {
	return Readiness{Ready: false, Missing: &missing}
}

// DefaultReadiness matches Rust's Default for Readiness: not ready until a chat key is known.
func DefaultReadiness() Readiness {
	return ReadinessNotReady(MissingDeepseekKey)
}

func (r Readiness) IsReady() bool {
	return r.Ready
}

func (r Readiness) MarshalJSON() ([]byte, error) {
	if r.Ready {
		return json.Marshal(struct {
			Ready LitTrue `json:"ready"`
		}{})
	}
	missing := MissingDeepseekKey
	if r.Missing != nil {
		missing = *r.Missing
	}
	return json.Marshal(struct {
		Ready   LitFalse `json:"ready"`
		Missing Missing  `json:"missing"`
	}{Missing: missing})
}

func (r *Readiness) UnmarshalJSON(data []byte) error {
	var raw struct {
		Ready   *bool    `json:"ready"`
		Missing *Missing `json:"missing"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw.Ready == nil {
		return fmt.Errorf("Readiness: missing ready field")
	}
	if *raw.Ready {
		*r = Readiness{Ready: true}
		return nil
	}
	if raw.Missing == nil {
		return fmt.Errorf("Readiness(false): missing field required")
	}
	*r = Readiness{Ready: false, Missing: raw.Missing}
	return nil
}

type Feature string

const (
	FeatureOrchestrator  Feature = "orchestrator"
	FeatureImage         Feature = "image"
	FeatureUnderstanding Feature = "understanding"
	FeatureSpeech        Feature = "speech"
	FeatureSpeakers      Feature = "speakers"
	FeatureVoiceDesign   Feature = "voiceDesign"
	FeatureTranscription Feature = "transcription"
	FeatureLive          Feature = "live"
	FeatureVision        Feature = "vision"
	FeatureCall          Feature = "call"
)

var AllFeatures = []Feature{
	FeatureOrchestrator,
	FeatureImage,
	FeatureUnderstanding,
	FeatureSpeech,
	FeatureSpeakers,
	FeatureVoiceDesign,
	FeatureTranscription,
	FeatureLive,
	FeatureVision,
	FeatureCall,
}

func ParseFeature(s string) (Feature, bool) {
	switch Feature(s) {
	case FeatureOrchestrator,
		FeatureImage,
		FeatureUnderstanding,
		FeatureSpeech,
		FeatureSpeakers,
		FeatureVoiceDesign,
		FeatureTranscription,
		FeatureLive,
		FeatureVision,
		FeatureCall:
		return Feature(s), true
	default:
		return "", false
	}
}

func (f *Feature) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "Feature", ParseFeature, f)
}

type UserProfile struct {
	DisplayName        *string `json:"displayName,omitempty"`
	AvatarAttachmentId *string `json:"avatarAttachmentId,omitempty"`
	AvatarPreset       *string `json:"avatarPreset,omitempty"`
	Tagline            *string `json:"tagline,omitempty"`
}

type SettingsStatus struct {
	File            string                  `json:"file"`
	Home            string                  `json:"home"`
	Paths           SpacePaths              `json:"paths"`
	Version         string                  `json:"version"`
	Locale          Locale                  `json:"locale"`
	DeepseekApiKey  KeyStatus               `json:"deepseekApiKey"`
	GithubToken     KeyStatus               `json:"githubToken"`
	Voice           VoiceSettings           `json:"voice"`
	VoiceDefaults   VoiceSettings           `json:"voiceDefaults"`
	Readiness       map[Feature]Readiness   `json:"readiness"`
	MemorySources   []MemorySource          `json:"memorySources"`
	Profile         *UserProfile            `json:"profile,omitempty"`
	StorageBackend  *string                 `json:"storageBackend,omitempty"`
	ConnectorOutbox ConnectorOutboxSettings `json:"connectorOutbox"`
}

func (s SettingsStatus) MarshalJSON() ([]byte, error) {
	type alias SettingsStatus
	cp := alias(s)
	cp.Readiness = NonNilMap(cp.Readiness)
	cp.MemorySources = NonNilSlice(cp.MemorySources)
	return json.Marshal(cp)
}

type MemorySourceUpdate struct {
	Kind       MemorySourceKind `json:"kind"`
	Url        string           `json:"url"`
	Enabled    bool             `json:"enabled"`
	Read       bool             `json:"read"`
	Write      bool             `json:"write"`
	Everything *bool            `json:"everything,omitempty"`
	User       *string          `json:"user,omitempty"`
	Key        *string          `json:"key,omitempty"`
}

type SettingsUpdate struct {
	Locale          *Locale                  `json:"locale,omitempty"`
	DeepseekApiKey  *string                  `json:"deepseekApiKey,omitempty"`
	GithubToken     *string                  `json:"githubToken,omitempty"`
	Voice           *SettingsUpdateVoice     `json:"voice,omitempty"`
	MemorySources   *[]MemorySourceUpdate    `json:"memorySources,omitempty"`
	Profile         *UserProfile             `json:"profile,omitempty"`
	ConnectorOutbox *ConnectorOutboxSettings `json:"connectorOutbox,omitempty"`
}
