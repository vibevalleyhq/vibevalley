package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"vibevalley.dev/vibevalley/kit/core"
)

const (
	AuthFileName   = "auth.json"
	ServerFileName = "server.json"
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

// authDiskRecord is used exclusively at the auth.json disk boundary (0600 file).
type authDiskRecord struct {
	Server     string `json:"server"`
	Token      string `json:"token"`
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	ServerName string `json:"server_name,omitempty"`
	Scope      string `json:"scope,omitempty"`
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

// CurrentChannel returns the active release channel ("prod" or "dev").
func CurrentChannel() string {
	ch := strings.ToLower(strings.TrimSpace(os.Getenv("VIBEVALLEY_CHANNEL")))
	if ch == "dev" {
		return "dev"
	}
	return "prod"
}

// DefaultPort returns the default loopback server port for the active channel (8790 prod, 8791 dev).
func DefaultPort() int {
	if CurrentChannel() == "dev" {
		return 8791
	}
	return 8790
}

// FallbackServerURL returns http://127.0.0.1:<DefaultPort>.
func FallbackServerURL() string {
	return fmt.Sprintf("http://127.0.0.1:%d", DefaultPort())
}

// HomeDir resolves $VIBEVALLEY_HOME, defaulting to ~/.vibevalley (or ~/.vibevalley-dev in dev channel).
func HomeDir() string {
	if envHome := strings.TrimSpace(os.Getenv("VIBEVALLEY_HOME")); envHome != "" {
		return envHome
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = "."
	}
	if CurrentChannel() == "dev" {
		return filepath.Join(home, ".vibevalley-dev")
	}
	return filepath.Join(home, ".vibevalley")
}

// AuthPath returns <home>/auth.json.
func AuthPath(home string) string {
	return filepath.Join(home, AuthFileName)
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

func hasURLScheme(raw string) bool {
	scheme, _, ok := strings.Cut(raw, "://")
	if !ok || len(scheme) == 0 {
		return false
	}
	c0 := scheme[0]
	if !((c0 >= 'a' && c0 <= 'z') || (c0 >= 'A' && c0 <= 'Z')) {
		return false
	}
	for i := 1; i < len(scheme); i++ {
		c := scheme[i]
		okChar := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '+' || c == '-' || c == '.'
		if !okChar {
			return false
		}
	}
	return true
}

// NormalizeServerURL validates and canonicalizes a server base URL (http/https, lowercase host,
// default ports stripped, trailing slashes removed, no embedded credentials/query/fragment).
func NormalizeServerURL(raw string) (string, *Failure) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", UsageFailure("InvalidValue", "server URL must not be empty")
	}
	withScheme := trimmed
	if !hasURLScheme(trimmed) {
		withScheme = "http://" + trimmed
	}
	parsed, err := url.Parse(withScheme)
	if err != nil {
		return "", UsageFailure("InvalidValue", fmt.Sprintf("invalid server URL %q: %v", raw, err))
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", UsageFailure("InvalidValue", fmt.Sprintf("unsupported server URL scheme %q (expected http or https)", parsed.Scheme))
	}
	hostname := strings.ToLower(parsed.Hostname())
	if hostname == "" {
		return "", UsageFailure("InvalidValue", fmt.Sprintf("server URL %q is missing a host", raw))
	}
	if parsed.User != nil {
		return "", UsageFailure("InvalidValue", "server URL must not include embedded credentials; use --token instead")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", UsageFailure("InvalidValue", fmt.Sprintf("server URL %q must not include query parameters or fragments", raw))
	}
	port := parsed.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	host := hostname
	if strings.ContainsRune(hostname, ':') {
		host = "[" + hostname + "]"
	}
	if port != "" {
		host = host + ":" + port
	}
	path := strings.TrimRight(parsed.EscapedPath(), "/")
	return fmt.Sprintf("%s://%s%s", scheme, host, path), nil
}

// NormalizeServerURLLossy normalizes raw if valid, otherwise trims whitespace and trailing slashes.
func NormalizeServerURLLossy(raw string) string {
	if norm, fail := NormalizeServerURL(raw); fail == nil {
		return norm
	}
	return strings.TrimRight(strings.TrimSpace(raw), "/")
}

// SameServer reports whether a and b parse to identical normalized http/https server URLs.
func SameServer(a, b string) bool {
	left, errA := NormalizeServerURL(a)
	right, errB := NormalizeServerURL(b)
	return errA == nil && errB == nil && left == right
}

// ParsePairURL parses `vibevalley://pair?url=<http|https>&code=<code>[&scope=<scope>]`.
func ParsePairURL(raw string) (ParsedPairURL, *Failure) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ParsedPairURL{}, UsageFailure("InvalidValue", "pair URL must not be empty")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return ParsedPairURL{}, UsageFailure("InvalidValue", fmt.Sprintf("invalid pair URL: %v", err))
	}
	if !strings.EqualFold(parsed.Scheme, "vibevalley") {
		return ParsedPairURL{}, UsageFailure("InvalidValue", fmt.Sprintf("invalid pair URL scheme %q (expected vibevalley://pair?...)", parsed.Scheme))
	}
	if !strings.EqualFold(parsed.Hostname(), "pair") {
		return ParsedPairURL{}, UsageFailure("InvalidValue", "pair URL must use vibevalley://pair?...")
	}
	if parsed.Path != "" && parsed.Path != "/" {
		return ParsedPairURL{}, UsageFailure("InvalidValue", "pair URL must not contain an extra path")
	}

	q := parsed.Query()
	rawServer := strings.TrimSpace(q.Get("url"))
	if rawServer == "" {
		return ParsedPairURL{}, UsageFailure("InvalidValue", "pair URL is missing required `url` query parameter")
	}
	server, fail := NormalizeServerURL(rawServer)
	if fail != nil {
		return ParsedPairURL{}, fail
	}
	code := strings.TrimSpace(q.Get("code"))
	if code == "" {
		return ParsedPairURL{}, UsageFailure("InvalidValue", "pair URL is missing required `code` query parameter")
	}
	scope := strings.TrimSpace(q.Get("scope"))
	return ParsedPairURL{Server: server, Code: code, Scope: scope}, nil
}

// LoadAuth reads <home>/auth.json, returning (nil, nil) when absent.
func LoadAuth(home string) (*AuthConfig, *Failure) {
	path := AuthPath(home)
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, NewFailure(ExitOther, "Auth", fmt.Sprintf("failed to read %s: %v", path, err))
	}
	var disk authDiskRecord
	if err := json.Unmarshal(raw, &disk); err != nil {
		return nil, NewFailure(ExitOther, "Auth", fmt.Sprintf("invalid credentials file %s: %v", path, err))
	}
	return &AuthConfig{
		Server:     NormalizeServerURLLossy(disk.Server),
		Token:      core.NewSecret(disk.Token),
		DeviceID:   disk.DeviceID,
		DeviceName: disk.DeviceName,
		ServerName: disk.ServerName,
		Scope:      disk.Scope,
	}, nil
}

// SaveAuth atomically writes config to <home>/auth.json with 0600 permissions on Unix.
func SaveAuth(home string, cfg AuthConfig) (string, *Failure) {
	norm, fail := NormalizeServerURL(cfg.Server)
	if fail != nil {
		return "", fail
	}
	disk := authDiskRecord{
		Server:     norm,
		Token:      cfg.Token.Expose(),
		DeviceID:   cfg.DeviceID,
		DeviceName: cfg.DeviceName,
		ServerName: cfg.ServerName,
		Scope:      cfg.Scope,
	}
	encoded, err := json.MarshalIndent(disk, "", "  ")
	if err != nil {
		return "", NewFailure(ExitOther, "Auth", fmt.Sprintf("failed to encode credentials: %v", err))
	}
	encoded = append(encoded, '\n')
	path := AuthPath(home)
	if err := core.WriteAtomicPrivate(path, encoded); err != nil {
		return "", NewFailure(ExitOther, "Auth", fmt.Sprintf("failed to write %s: %v", path, err))
	}
	return path, nil
}

// RemoveAuth deletes <home>/auth.json, returning (false, nil) if already absent.
func RemoveAuth(home string) (bool, *Failure) {
	path := AuthPath(home)
	err := os.Remove(path)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, NewFailure(ExitOther, "Auth", fmt.Sprintf("failed to remove %s: %v", path, err))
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
