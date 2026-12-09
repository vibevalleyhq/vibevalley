package domains

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/core"
)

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
	DeepSeekAPIKey  string                           `json:"deepseekApiKey,omitempty"`
	GitHubToken     string                           `json:"githubToken,omitempty"`
	Voice           protocol.VoiceSettings           `json:"voice"`
	MemorySources   []persistedMemorySource          `json:"memorySources,omitempty"`
	Profile         *protocol.UserProfile            `json:"profile,omitempty"`
	Providers       *persistedProviders              `json:"providers,omitempty"`
	ConnectorOutbox protocol.ConnectorOutboxSettings `json:"connectorOutbox,omitzero"`
}

// SettingService owns settings.json persistence and feature readiness computation.
type SettingService struct {
	mu               sync.RWMutex
	store            *Store
	filePath         string
	envDeepSeekKey   string
	envGitHubToken   string
	storageBackendID string
	data             persistedSettings
}

// OpenSetting loads (or initializes) settings.json under store.Home.
func OpenSetting(store *Store, envDeepSeekKey, envGitHubToken, storageBackendID string) *SettingService {
	svc := &SettingService{
		store:            store,
		filePath:         filepath.Join(store.Home, env.SettingsFile),
		envDeepSeekKey:   strings.TrimSpace(envDeepSeekKey),
		envGitHubToken:   strings.TrimSpace(envGitHubToken),
		storageBackendID: storageBackendID,
		data: persistedSettings{
			Locale:          protocol.LocaleZh,
			Voice:           defaultVoiceSettings(),
			ConnectorOutbox: defaultConnectorOutboxSettings(),
		},
	}
	svc.loadFromDisk()
	return svc
}

func defaultVoiceSettings() protocol.VoiceSettings {
	return protocol.VoiceSettings{
		Persona:  "Calm, concise engineering collaborator.",
		Greeting: "Ready when you are.",
	}
}

func defaultConnectorOutboxSettings() protocol.ConnectorOutboxSettings {
	return protocol.ConnectorOutboxSettings{
		AutoDropExcess: false,
		MaxPending:     50,
		MaxAgeHours:    24,
	}
}

func normalizeConnectorOutboxSettings(in protocol.ConnectorOutboxSettings) protocol.ConnectorOutboxSettings {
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

func (s *SettingService) loadFromDisk() {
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
	loaded.ConnectorOutbox = normalizeConnectorOutboxSettings(loaded.ConnectorOutbox)
	s.data = loaded
}

func (s *SettingService) saveLocked() error {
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
func (s *SettingService) Get() protocol.SettingsStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.statusLocked()
}

// Validate checks a SettingsUpdate without persisting it.
func (s *SettingService) Validate(upd protocol.SettingsUpdate) protocol.Validation {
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
func (s *SettingService) Update(upd protocol.SettingsUpdate) (protocol.SettingsStatus, *protocol.ApiError) {
	if v := s.Validate(upd); v.Problem != "" {
		return protocol.SettingsStatus{}, protocol.NewApiError(protocol.BizCodeSettingRefused, v.Problem)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if upd.Locale != nil {
		s.data.Locale = *upd.Locale
	}
	if upd.DeepseekApiKey != nil {
		s.data.DeepSeekAPIKey = strings.TrimSpace(*upd.DeepseekApiKey)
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
		s.data.ConnectorOutbox = normalizeConnectorOutboxSettings(*upd.ConnectorOutbox)
	}
	if err := s.saveLocked(); err != nil {
		return protocol.SettingsStatus{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return s.statusLocked(), nil
}

// EffectiveGitHubToken returns the active GitHub token (settings > env).
func (s *SettingService) EffectiveGitHubToken() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.data.GitHubToken != "" {
		return s.data.GitHubToken
	}
	return s.envGitHubToken
}

// EffectiveDeepSeekKey returns the active DeepSeek key (settings > env).
func (s *SettingService) EffectiveDeepSeekKey() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.data.DeepSeekAPIKey != "" {
		return s.data.DeepSeekAPIKey
	}
	return s.envDeepSeekKey
}

// ConnectorOutboxSettings returns the active connector outbox auto-cleanup settings.
func (s *SettingService) ConnectorOutboxSettings() protocol.ConnectorOutboxSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return normalizeConnectorOutboxSettings(s.data.ConnectorOutbox)
}

func (s *SettingService) hasChatKeyLocked() bool {
	if s.data.DeepSeekAPIKey != "" || s.envDeepSeekKey != "" {
		return true
	}
	if s.data.Providers != nil {
		for _, c := range s.data.Providers.Connections {
			if c.Enabled && strings.TrimSpace(c.Key) != "" {
				return true
			}
		}
	}
	return false
}

func (s *SettingService) hasMossKeyLocked() bool {
	if s.data.Providers != nil {
		for _, c := range s.data.Providers.Connections {
			if c.Adapter == protocol.ProviderConnectionAdapterMoss && c.Enabled && strings.TrimSpace(c.Key) != "" {
				return true
			}
		}
	}
	return false
}

func (s *SettingService) readinessLocked() map[protocol.Feature]protocol.Readiness {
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

func (s *SettingService) statusLocked() protocol.SettingsStatus {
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
		Home:            s.store.Home,
		Paths:           protocol.SpacePaths{Repos: filepath.Join(s.store.WorkRoot, "repos")},
		Version:         s.store.Version,
		Locale:          s.data.Locale,
		DeepseekApiKey:  KeyStatusFor(s.data.DeepSeekAPIKey, s.envDeepSeekKey),
		GithubToken:     KeyStatusFor(s.data.GitHubToken, s.envGitHubToken),
		Voice:           s.data.Voice,
		VoiceDefaults:   defaultVoiceSettings(),
		Readiness:       s.readinessLocked(),
		MemorySources:   sources,
		Profile:         s.data.Profile,
		StorageBackend:  backend,
		ConnectorOutbox: normalizeConnectorOutboxSettings(s.data.ConnectorOutbox),
	}
}
