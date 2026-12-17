package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/core"
)

const (
	AuthFileName   = env.AuthFile
	ServerFileName = env.ServerFile
	ScopeDefault   = "remote:default"
)

// AuthConfig is the persistent remote credential record stored at $VIBEVALLEY_HOME/auth.json (0600).
// In memory, Token is wrapped in core.Secret[string] so fmt/slog/json.Marshal never leak plaintext.
type AuthConfig struct {
	Server     string              `json:"server"`
	Token      core.Secret[string] `json:"token"`
	DeviceID   string              `json:"device_id"`
	DeviceName string              `json:"device_name"`
	ServerName string              `json:"server_name,omitempty"`
	Scope      string              `json:"scope,omitempty"`
}

// AnnouncedServer is the local server announcement record stored at $VIBEVALLEY_HOME/server.json.
type AnnouncedServer struct {
	URL   string              `json:"url"`
	PID   int                 `json:"pid"`
	Token core.Secret[string] `json:"token"`
}

type announcedDiskRecord struct {
	URL   string `json:"url"`
	PID   int    `json:"pid"`
	Token string `json:"token,omitempty"`
}

// ParsedPairURL holds fields extracted from `vibevalley://pair?url=<server>&code=<code>[&scope=<scope>]`.
type ParsedPairURL struct {
	Server string
	Code   string
	Scope  string
}

// CurrentChannel returns the active release channel ("release", "beta", "alpha", or "dev").
func CurrentChannel() string {
	return env.CurrentChannel().AsStr()
}

// DefaultPort returns the default loopback server port for the active channel.
func DefaultPort() int {
	return int(env.DefaultPort())
}

// FallbackServerURL returns http://127.0.0.1:<DefaultPort>.
func FallbackServerURL() string {
	return fmt.Sprintf("http://127.0.0.1:%d", DefaultPort())
}

// HomeDir resolves $VIBEVALLEY_HOME, defaulting to the active channel's data directory under $HOME.
func HomeDir() string {
	return env.Home()
}

// AuthPath returns <home>/auth.json.
func AuthPath(home string) string {
	return env.AuthPath(home)
}

// ServerPath returns <home>/server.json.
func ServerPath(home string) string {
	return filepath.Join(home, ServerFileName)
}

// DefaultDeviceName returns the local hostname or "vibevalley-cli".
func DefaultDeviceName() string {
	if name, err := os.Hostname(); err == nil {
		trimmed := strings.TrimSpace(name)
		if trimmed != "" {
			return trimmed
		}
	}
	return "vibevalley-cli"
}

// NormalizeServerURL validates and canonicalizes a server base URL via internal/env.
func NormalizeServerURL(raw string) (string, *Failure) {
	norm, err := env.NormalizeServerURL(raw)
	if err != nil {
		return "", UsageFailure("InvalidValue", err.Error())
	}
	return norm, nil
}

// NormalizeServerURLLossy normalizes raw if valid, otherwise trims whitespace and trailing slashes.
func NormalizeServerURLLossy(raw string) string {
	return env.NormalizeServerURLLossy(raw)
}

// SameServer reports whether a and b parse to identical normalized http/https server URLs.
func SameServer(a, b string) bool {
	return env.SameServer(a, b)
}

// ParsePairURL parses `vibevalley://pair?url=<http|https>&code=<code>[&scope=<scope>]` via internal/env.
func ParsePairURL(raw string) (ParsedPairURL, *Failure) {
	parsed, err := env.ParsePairURL(raw)
	if err != nil {
		return ParsedPairURL{}, UsageFailure("InvalidValue", err.Error())
	}
	scope := ""
	if parsed.Scope != nil {
		scope = *parsed.Scope
	}
	return ParsedPairURL{Server: parsed.Server, Code: parsed.Code, Scope: scope}, nil
}

// LoadAuth reads <home>/auth.json via internal/env, returning (nil, nil) when absent.
func LoadAuth(home string) (*AuthConfig, *Failure) {
	cfg, err := env.LoadAuth(home)
	if err != nil {
		return nil, NewFailure(ExitOther, "Auth", err.Error())
	}
	if cfg == nil {
		return nil, nil
	}
	out := &AuthConfig{
		Server:     cfg.Server,
		Token:      core.NewSecret(cfg.Token.Expose()),
		DeviceID:   cfg.DeviceId,
		DeviceName: cfg.DeviceName,
	}
	if cfg.ServerName != nil {
		out.ServerName = *cfg.ServerName
	}
	if cfg.Scope != nil {
		out.Scope = *cfg.Scope
	}
	return out, nil
}

// SaveAuth atomically writes config to <home>/auth.json (0600) via internal/env.
func SaveAuth(home string, cfg AuthConfig) (string, *Failure) {
	if _, fail := NormalizeServerURL(cfg.Server); fail != nil {
		return "", fail
	}
	rec := env.AuthConfig{
		Server:     cfg.Server,
		Token:      protocol.NewSecret(cfg.Token.Expose()),
		DeviceId:   cfg.DeviceID,
		DeviceName: cfg.DeviceName,
	}
	if cfg.ServerName != "" {
		rec.ServerName = new(cfg.ServerName)
	}
	if cfg.Scope != "" {
		rec.Scope = new(cfg.Scope)
	}
	path, err := env.SaveAuth(home, rec)
	if err != nil {
		return "", NewFailure(ExitOther, "Auth", err.Error())
	}
	return path, nil
}

// RemoveAuth deletes <home>/auth.json via internal/env, returning (false, nil) if already absent.
func RemoveAuth(home string) (bool, *Failure) {
	removed, err := env.RemoveAuth(home)
	if err != nil {
		return false, NewFailure(ExitOther, "Auth", err.Error())
	}
	return removed, nil
}

// LoadAnnouncedServer reads <home>/server.json if present and valid.
func LoadAnnouncedServer(home string) *AnnouncedServer {
	raw, err := os.ReadFile(ServerPath(home))
	if err != nil {
		return nil
	}
	var disk announcedDiskRecord
	if err := json.Unmarshal(raw, &disk); err != nil || strings.TrimSpace(disk.URL) == "" {
		return nil
	}
	return &AnnouncedServer{
		URL:   disk.URL,
		PID:   disk.PID,
		Token: core.NewSecret(disk.Token),
	}
}
