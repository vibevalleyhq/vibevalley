// Package setting implements the isolated settings.json and provider configuration service.
// It depends solely on filesystem persistence under Home and kit/core.Clock — zero SQL tables.
package setting

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/core"
)

// Deps declares the explicit, immutable dependencies of the Setting service.
type Deps struct {
	Home               string
	WorkRoot           string
	Version            string
	Clock              core.Clock
	EnvDeepSeekKey     string
	EnvDeepSeekBaseURL string
	EnvMossKey         string
	EnvGitHubToken     string
	StorageBackendID   string
	BumpDomain         func(...protocol.DomainStampKind)
}

type persistedMemorySource struct {
	Kind       protocol.MemorySourceKind `json:"kind"`
	URL        string                    `json:"url"`
	Enabled    bool                      `json:"enabled"`
	Read       bool                      `json:"read"`
	Write      bool                      `json:"write"`
	Everything bool                      `json:"everything"`
	User       *string                   `json:"user,omitempty"`
	Key        string                    `json:"key,omitempty"`
}

type persistedSettings struct {
	Locale          protocol.Locale                  `json:"locale,omitempty"`
	GitHubToken     string                           `json:"githubToken,omitempty"`
	Voice           protocol.VoiceSettings           `json:"voice"`
	MemorySources   []persistedMemorySource          `json:"memorySources,omitempty"`
	Profile         *protocol.UserProfile            `json:"profile,omitempty"`
	Providers       *persistedProviders              `json:"providers,omitempty"`
	ConnectorOutbox protocol.ConnectorOutboxSettings `json:"connectorOutbox,omitzero"`
}

// Service owns settings.json persistence and feature readiness computation.
type Service struct {
	mu                 sync.RWMutex
	home               string
	workRoot           string
	version            string
	clock              core.Clock
	filePath           string
	envDeepSeekKey     string
	envDeepSeekBaseURL string
	envMossKey         string
	envGitHubToken     string
	storageBackendID   string
	bumpDomain         func(...protocol.DomainStampKind)
	data               persistedSettings
}

// Open loads (or initializes) settings.json under deps.Home.
func Open(_ context.Context, deps Deps) *Service {
	clk := deps.Clock
	if clk == nil {
		clk = core.SystemClock{}
	}
	svc := &Service{
		home:               deps.Home,
		workRoot:           deps.WorkRoot,
		version:            deps.Version,
		clock:              clk,
		filePath:           filepath.Join(deps.Home, env.SettingsFile),
		envDeepSeekKey:     strings.TrimSpace(deps.EnvDeepSeekKey),
		envDeepSeekBaseURL: strings.TrimRight(strings.TrimSpace(deps.EnvDeepSeekBaseURL), "/"),
		envMossKey:         strings.TrimSpace(deps.EnvMossKey),
		envGitHubToken:     strings.TrimSpace(deps.EnvGitHubToken),
		storageBackendID:   deps.StorageBackendID,
		bumpDomain:         deps.BumpDomain,
		data: persistedSettings{
			Locale:          protocol.LocaleZh,
			Voice:           defaultVoiceSettings(),
			Providers:       defaultPersistedProviders(),
			ConnectorOutbox: DefaultConnectorOutboxSettings(),
		},
	}
	svc.loadFromDisk()
	return svc
}

func (s *Service) nowMS() int64 {
	return s.clock.Now().UnixMilli()
}

func defaultVoiceSettings() protocol.VoiceSettings {
	return protocol.VoiceSettings{
		Persona:  "Calm, concise engineering collaborator.",
		Greeting: "Ready when you are.",
	}
}

// DefaultConnectorOutboxSettings returns the canonical default connector outbox cleanup settings.
func DefaultConnectorOutboxSettings() protocol.ConnectorOutboxSettings {
	return protocol.ConnectorOutboxSettings{
		AutoDropExcess: false,
		MaxPending:     50,
		MaxAgeHours:    24,
	}
}

// NormalizeConnectorOutboxSettings clamps connector outbox cleanup limits to canonical bounds.
func NormalizeConnectorOutboxSettings(in protocol.ConnectorOutboxSettings) protocol.ConnectorOutboxSettings {
	if in.MaxPending <= 0 {
		in.MaxPending = 50
	} else if in.MaxPending > 5000 {
		in.MaxPending = 5000
	}
	if in.MaxAgeHours < 0 {
		in.MaxAgeHours = 0
	} else if in.MaxAgeHours > 720 {
		in.MaxAgeHours = 720
	}
	return in
}

func (s *Service) loadFromDisk() {
	raw, err := os.ReadFile(s.filePath)
	if err != nil {
		return
	}
	var loaded persistedSettings
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return
	}
	if loaded.Locale == "" {
		loaded.Locale = protocol.LocaleZh
	}
	if loaded.Voice.Persona == "" && loaded.Voice.Greeting == "" {
		loaded.Voice = defaultVoiceSettings()
	}
	if loaded.Providers == nil {
		loaded.Providers = defaultPersistedProviders()
	} else if loaded.Providers.Revision == 0 {
		loaded.Providers.Revision = 1
	}
	loaded.ConnectorOutbox = NormalizeConnectorOutboxSettings(loaded.ConnectorOutbox)
	s.data = loaded
}

func (s *Service) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.filePath), 0o700); err != nil {
		return err
	}
	body, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	return core.WriteAtomicPrivate(s.filePath, body)
}

// Get returns the current redacted SettingsStatus.
func (s *Service) Get() protocol.SettingsStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.statusLocked()
}

// Validate checks a SettingsUpdate without persisting it.
func (s *Service) Validate(upd protocol.SettingsUpdate) protocol.Validation {
	if upd.Locale != nil {
		if _, ok := protocol.ParseLocale(string(*upd.Locale)); !ok {
			return protocol.Validation{Problem: "unsupported locale"}
		}
	}
	if upd.MemorySources != nil {
		for _, src := range *upd.MemorySources {
			if _, ok := protocol.ParseMemorySourceKind(string(src.Kind)); !ok {
				return protocol.Validation{Problem: "unsupported memory source kind"}
			}
			if src.Enabled && strings.TrimSpace(src.Url) == "" {
				return protocol.Validation{Problem: "enabled memory source requires url"}
			}
		}
	}
	return protocol.Validation{}
}

// Update validates and atomically persists a SettingsUpdate.
func (s *Service) Update(upd protocol.SettingsUpdate) (protocol.SettingsStatus, *protocol.ApiError) {
	if v := s.Validate(upd); v.Problem != "" {
		return protocol.SettingsStatus{}, protocol.NewApiError(protocol.BizCodeSettingRefused, v.Problem)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if upd.Locale != nil {
		s.data.Locale = *upd.Locale
	}
	if upd.DeepseekApiKey != nil {
		s.setCanonicalDeepSeekKeyLocked(strings.TrimSpace(*upd.DeepseekApiKey))
	}
	if upd.GithubToken != nil {
		s.data.GitHubToken = strings.TrimSpace(*upd.GithubToken)
	}
	if upd.Voice != nil {
		if upd.Voice.Persona != nil {
			s.data.Voice.Persona = *upd.Voice.Persona
		}
		if upd.Voice.Greeting != nil {
			s.data.Voice.Greeting = *upd.Voice.Greeting
		}
		if upd.Voice.VoiceId != nil {
			s.data.Voice.VoiceId = strings.TrimSpace(*upd.Voice.VoiceId)
		}
		if upd.Voice.ActionModel != nil {
			s.data.Voice.ActionModel = strings.TrimSpace(*upd.Voice.ActionModel)
		}
	}
	if upd.MemorySources != nil {
		next := make([]persistedMemorySource, 0, len(*upd.MemorySources))
		for _, m := range *upd.MemorySources {
			ev := false
			if m.Everything != nil {
				ev = *m.Everything
			}
			key := ""
			if m.Key != nil {
				key = strings.TrimSpace(*m.Key)
			} else {
				for _, old := range s.data.MemorySources {
					if old.Kind == m.Kind && old.URL == m.Url {
						key = old.Key
						break
					}
				}
			}
			next = append(next, persistedMemorySource{
				Kind:       m.Kind,
				URL:        strings.TrimSpace(m.Url),
				Enabled:    m.Enabled,
				Read:       m.Read,
				Write:      m.Write,
				Everything: ev,
				User:       m.User,
				Key:        key,
			})
		}
		s.data.MemorySources = next
	}
	if upd.Profile != nil {
		cp := *upd.Profile
		s.data.Profile = &cp
	}
	if upd.ConnectorOutbox != nil {
		s.data.ConnectorOutbox = NormalizeConnectorOutboxSettings(*upd.ConnectorOutbox)
	}
	if err := s.saveLocked(); err != nil {
		return protocol.SettingsStatus{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if s.bumpDomain != nil {
		if upd.DeepseekApiKey != nil {
			s.bumpDomain(protocol.StampSettings, protocol.StampProviders)
		} else {
			s.bumpDomain(protocol.StampSettings)
		}
	}
	return s.statusLocked(), nil
}

// EffectiveGitHubToken returns the active GitHub token (settings > env).
func (s *Service) EffectiveGitHubToken() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.data.GitHubToken != "" {
		return s.data.GitHubToken
	}
	return s.envGitHubToken
}

func (s *Service) envKeyForKind(kind protocol.ProviderKind) string {
	switch kind {
	case protocol.ProviderKindDeepSeek:
		return s.envDeepSeekKey
	case protocol.ProviderKindMoss:
		return s.envMossKey
	default:
		return ""
	}
}

// providerKeyLocked resolves the effective API key for item using the single canonical
// precedence: configured provider item key -> process environment fallback.
func (s *Service) providerKeyLocked(item persistedProvider) string {
	if k := strings.TrimSpace(item.Key); k != "" {
		return k
	}
	return s.envKeyForKind(item.Kind)
}

func (s *Service) setCanonicalDeepSeekKeyLocked(key string) {
	prov := s.data.Providers
	if prov.Orchestrator != nil && strings.TrimSpace(prov.Orchestrator.Provider) != "" {
		for i := range prov.Items {
			if prov.Items[i].ID == prov.Orchestrator.Provider && prov.Items[i].Kind == protocol.ProviderKindDeepSeek {
				if prov.Items[i].Key != key {
					prov.Items[i].Key = key
					prov.Items[i].Verification = nil
				}
				return
			}
		}
	}
	for i := range prov.Items {
		if prov.Items[i].Kind == protocol.ProviderKindDeepSeek {
			if prov.Items[i].Key != key {
				prov.Items[i].Key = key
				prov.Items[i].Verification = nil
			}
			return
		}
	}
	if key != "" {
		prov.Items = append(prov.Items, persistedProvider{
			ID:      "deepseek",
			Name:    "DeepSeek",
			Kind:    protocol.ProviderKindDeepSeek,
			Enabled: true,
			Key:     key,
			Models:  defaultModelsForKind(protocol.ProviderKindDeepSeek),
		})
	}
}

func (s *Service) canonicalProviderOfKindLocked(kind protocol.ProviderKind) (persistedProvider, bool) {
	prov := s.data.Providers
	if kind == protocol.ProviderKindDeepSeek {
		if b := prov.Orchestrator; b != nil && strings.TrimSpace(b.Provider) != "" {
			for _, item := range prov.Items {
				if item.ID == b.Provider && item.Enabled && item.Kind == kind {
					return item, true
				}
			}
		}
	}
	var firstEnabled *persistedProvider
	for i := range prov.Items {
		item := prov.Items[i]
		if !item.Enabled || item.Kind != kind {
			continue
		}
		if strings.TrimSpace(item.Key) != "" {
			return item, true
		}
		if firstEnabled == nil {
			cp := item
			firstEnabled = &cp
		}
	}
	if firstEnabled != nil {
		return *firstEnabled, true
	}
	return persistedProvider{}, false
}

func (s *Service) configuredDeepSeekKeyLocked() string {
	if item, ok := s.canonicalProviderOfKindLocked(protocol.ProviderKindDeepSeek); ok {
		return strings.TrimSpace(item.Key)
	}
	return ""
}

func (s *Service) effectiveKeyForKindLocked(kind protocol.ProviderKind) string {
	if item, ok := s.canonicalProviderOfKindLocked(kind); ok {
		return s.providerKeyLocked(item)
	}
	return s.envKeyForKind(kind)
}

// EffectiveDeepSeekKey returns the active DeepSeek key (configured provider item -> env).
func (s *Service) EffectiveDeepSeekKey() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.effectiveKeyForKindLocked(protocol.ProviderKindDeepSeek)
}

func (s *Service) effectiveDeepSeekBaseURLLocked() string {
	if item, ok := s.canonicalProviderOfKindLocked(protocol.ProviderKindDeepSeek); ok && item.BaseURL != nil {
		if u := strings.TrimRight(strings.TrimSpace(*item.BaseURL), "/"); u != "" {
			return u
		}
	}
	if s.envDeepSeekBaseURL != "" {
		return s.envDeepSeekBaseURL
	}
	return protocol.ProviderKindDeepSeek.DefaultBaseURL()
}

// EffectiveDeepSeekBaseURL returns the configured DeepSeek base URL (provider connection > env > default).
func (s *Service) EffectiveDeepSeekBaseURL() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.effectiveDeepSeekBaseURLLocked()
}

// HasChatKey reports whether at least one chat-capable AI provider has an active API key.
func (s *Service) HasChatKey() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.hasChatKeyLocked()
}

// ActiveSecrets returns all non-empty persisted and environment API keys/tokens for output scrubbing.
func (s *Service) ActiveSecrets() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	seen := make(map[string]struct{}, 8)
	var out []string
	add := func(raw string) {
		k := strings.TrimSpace(raw)
		if k == "" {
			return
		}
		if _, dup := seen[k]; dup {
			return
		}
		seen[k] = struct{}{}
		out = append(out, k)
	}
	add(s.envDeepSeekKey)
	add(s.envMossKey)
	add(s.data.GitHubToken)
	add(s.envGitHubToken)
	for _, item := range s.data.Providers.Items {
		add(item.Key)
	}
	if s.data.Providers.WebSearch != nil {
		add(s.data.Providers.WebSearch.Key)
	}
	for _, m := range s.data.MemorySources {
		add(m.Key)
	}
	return out
}

// ConnectorOutboxSettings returns the active connector outbox auto-cleanup settings.
func (s *Service) ConnectorOutboxSettings() protocol.ConnectorOutboxSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return NormalizeConnectorOutboxSettings(s.data.ConnectorOutbox)
}

func (s *Service) hasChatKeyLocked() bool {
	for _, item := range s.data.Providers.Items {
		if item.Kind == protocol.ProviderKindMoss || !item.Enabled {
			continue
		}
		if s.providerKeyLocked(item) != "" {
			return true
		}
	}
	return s.envKeyForKind(protocol.ProviderKindDeepSeek) != ""
}

func (s *Service) hasMossKeyLocked() bool {
	return s.effectiveKeyForKindLocked(protocol.ProviderKindMoss) != ""
}

func (s *Service) readinessLocked() map[protocol.Feature]protocol.Readiness {
	chatReady := protocol.ReadinessNotReady(protocol.MissingDeepseekKey)
	if s.hasChatKeyLocked() {
		chatReady = protocol.ReadinessReady()
	}
	mossReady := protocol.ReadinessNotReady(protocol.MissingMossKey)
	if s.hasMossKeyLocked() {
		mossReady = protocol.ReadinessReady()
	}
	return map[protocol.Feature]protocol.Readiness{
		protocol.FeatureOrchestrator:  chatReady,
		protocol.FeatureImage:         mossReady,
		protocol.FeatureUnderstanding: mossReady,
		protocol.FeatureSpeech:        mossReady,
		protocol.FeatureSpeakers:      mossReady,
		protocol.FeatureVoiceDesign:   mossReady,
		protocol.FeatureTranscription: mossReady,
		protocol.FeatureLive:          mossReady,
		protocol.FeatureVision:        mossReady,
		protocol.FeatureCall:          mossReady,
	}
}

func (s *Service) statusLocked() protocol.SettingsStatus {
	sources := make([]protocol.MemorySource, 0, len(s.data.MemorySources))
	for _, m := range s.data.MemorySources {
		sources = append(sources, protocol.MemorySource{
			Kind:       m.Kind,
			Url:        m.URL,
			Enabled:    m.Enabled,
			Read:       m.Read,
			Write:      m.Write,
			Everything: m.Everything,
			User:       m.User,
			Key:        KeyStatusFor(m.Key, ""),
		})
	}
	var backend *string
	if s.storageBackendID != "" {
		b := s.storageBackendID
		backend = &b
	}
	return protocol.SettingsStatus{
		File:            s.filePath,
		Home:            s.home,
		Paths:           protocol.SpacePaths{Repos: filepath.Join(s.workRoot, "repos")},
		Version:         s.version,
		Locale:          s.data.Locale,
		DeepseekApiKey:  KeyStatusFor(s.configuredDeepSeekKeyLocked(), s.envDeepSeekKey),
		GithubToken:     KeyStatusFor(s.data.GitHubToken, s.envGitHubToken),
		Voice:           s.data.Voice,
		VoiceDefaults:   defaultVoiceSettings(),
		Readiness:       s.readinessLocked(),
		MemorySources:   sources,
		Profile:         s.data.Profile,
		StorageBackend:  backend,
		ConnectorOutbox: NormalizeConnectorOutboxSettings(s.data.ConnectorOutbox),
	}
}

// MaskSecretHint returns a safe redacted key hint without leaking secret material.
func MaskSecretHint(raw string) *string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	if len(trimmed) <= 6 {
		h := "****"
		return &h
	}
	h := trimmed[:3] + "..." + trimmed[len(trimmed)-3:]
	return &h
}

// KeyStatusFor builds a redacted KeyStatus from settings and fallback env keys.
func KeyStatusFor(settingsKey, configKey string) protocol.KeyStatus {
	if k := strings.TrimSpace(settingsKey); k != "" {
		src := protocol.KeySourceSettings
		return protocol.KeyStatus{Source: &src, Hint: MaskSecretHint(k)}
	}
	if k := strings.TrimSpace(configKey); k != "" {
		src := protocol.KeySourceConfig
		return protocol.KeyStatus{Source: &src, Hint: MaskSecretHint(k)}
	}
	return protocol.KeyStatus{}
}
