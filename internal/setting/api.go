package setting

import (
	"context"
	"sync"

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

// ProviderService manages LLM / multimodal providers and scene bindings.
type ProviderService struct {
	setting  *Service
	discover ModelDiscoverer
}

// ModelDiscoverer probes a provider's upstream endpoint to verify credentials and list models.
type ModelDiscoverer func(ctx context.Context, kind protocol.ProviderKind, baseURL, apiKey string) ([]protocol.ProviderModel, error)

// Open loads (or initializes) settings.json under deps.Home.
func Open(ctx context.Context, deps Deps) *Service {
	return openService(ctx, deps)
}

// NewProvider creates a ProviderService backed by Service's persisted settings.json.
func NewProvider(setting *Service) *ProviderService {
	return newProvider(setting)
}

// DefaultConnectorOutboxSettings returns the canonical default connector outbox cleanup settings.
func DefaultConnectorOutboxSettings() protocol.ConnectorOutboxSettings {
	return defaultConnectorOutboxSettings()
}

// NormalizeConnectorOutboxSettings clamps connector outbox cleanup limits to canonical bounds.
func NormalizeConnectorOutboxSettings(in protocol.ConnectorOutboxSettings) protocol.ConnectorOutboxSettings {
	return normalizeConnectorOutboxSettings(in)
}

// MaskSecretHint returns a safe redacted key hint without leaking secret material.
func MaskSecretHint(raw string) *string {
	return maskSecretHint(raw)
}

// KeyStatusFor builds a redacted KeyStatus from settings and fallback env keys.
func KeyStatusFor(settingsKey, configKey string) protocol.KeyStatus {
	return keyStatusFor(settingsKey, configKey)
}
