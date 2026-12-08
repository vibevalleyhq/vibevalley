package env

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

const (
	AuthFile        = "auth.json"
	MachineAuthFile = "machine-auth.json"
)

// AuthConfig is the persisted remote authentication record stored at $VIBEVALLEY_HOME/auth.json (0600 on Unix).
type AuthConfig struct {
	Server     string          `json:"server"`
	Token      protocol.Secret `json:"token"`
	DeviceId   string          `json:"device_id"`
	DeviceName string          `json:"device_name"`
	ServerName *string         `json:"server_name,omitempty"`
	Scope      *string         `json:"scope,omitempty"`
}

// ParsedPairURL holds the fields parsed from vibevalley://pair?url=<server>&code=<code>[&scope=<scope>].
type ParsedPairURL struct {
	Server string
	Code   string
	Scope  *string
}

func AuthPath(home string) string {
	return filepath.Join(home, AuthFile)
}

func MachineAuthPath(home string) string {
	return filepath.Join(home, MachineAuthFile)
}

func hasScheme(raw string) bool {
	scheme, _, ok := strings.Cut(raw, "://")
	if !ok || len(scheme) == 0 {
		return false
	}
	for i := 0; i < len(scheme); i++ {
		b := scheme[i]
		if i == 0 {
			if !((b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')) {
				return false
			}
		} else {
			if !((b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '+' || b == '-' || b == '.') {
				return false
			}
		}
	}
	return true
}

// NormalizeServerURL trims, adds http:// when no scheme is present, validates http/https + host,
// rejects embedded credentials/query/fragment, canonicalizes default ports and host casing, and strips trailing slashes.
func NormalizeServerURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("server URL must not be empty")
	}
	withScheme := trimmed
	if !hasScheme(trimmed) {
		withScheme = "http://" + trimmed
	}
	u, err := url.Parse(withScheme)
	if err != nil {
		return "", fmt.Errorf("invalid server URL %q: %w", raw, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("unsupported server URL scheme %q (expected http or https)", u.Scheme)
	}
	if u.Hostname() == "" {
		return "", fmt.Errorf("server URL %q is missing a host", raw)
	}
	if u.User != nil {
		return "", fmt.Errorf("server URL must not include embedded credentials; use --token instead")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("server URL %q must not include query parameters or fragments", raw)
	}
	u.Scheme = scheme
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port != "" {
		u.Host = host + ":" + port
	} else {
		u.Host = host
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func NormalizeServerURLLossy(raw string) string {
	if s, err := NormalizeServerURL(raw); err == nil {
		return s
	}
	return strings.TrimRight(strings.TrimSpace(raw), "/")
}

func SameServer(a, b string) bool {
	left, errA := NormalizeServerURL(a)
	right, errB := NormalizeServerURL(b)
	return errA == nil && errB == nil && left == right
}

func ParsePairURL(raw string) (ParsedPairURL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ParsedPairURL{}, fmt.Errorf("pair URL must not be empty")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return ParsedPairURL{}, fmt.Errorf("invalid pair URL: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "vibevalley") {
		return ParsedPairURL{}, fmt.Errorf("invalid pair URL scheme %q (expected vibevalley://pair?...)", u.Scheme)
	}
	if !strings.EqualFold(u.Host, "pair") {
		return ParsedPairURL{}, fmt.Errorf("pair URL must use vibevalley://pair?...")
	}
	if u.Path != "" && u.Path != "/" {
		return ParsedPairURL{}, fmt.Errorf("pair URL must not contain an extra path")
	}
	q := u.Query()
	rawServer := strings.TrimSpace(q.Get("url"))
	if rawServer == "" {
		return ParsedPairURL{}, fmt.Errorf("pair URL is missing required `url` query parameter")
	}
	server, err := NormalizeServerURL(rawServer)
	if err != nil {
		return ParsedPairURL{}, err
	}
	code := strings.TrimSpace(q.Get("code"))
	if code == "" {
		return ParsedPairURL{}, fmt.Errorf("pair URL is missing required `code` query parameter")
	}
	var scope *string
	if sc := strings.TrimSpace(q.Get("scope")); sc != "" {
		scope = &sc
	}
	return ParsedPairURL{Server: server, Code: code, Scope: scope}, nil
}

// LoadAuth loads $VIBEVALLEY_HOME/auth.json, returning (nil, nil) when absent.
func LoadAuth(home string) (*AuthConfig, error) {
	path := AuthPath(home)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var cfg AuthConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	cfg.Server = NormalizeServerURLLossy(cfg.Server)
	return &cfg, nil
}

// SaveAuth atomically writes auth.json with 0600 permissions.
func SaveAuth(home string, cfg AuthConfig) (string, error) {
	normalized, err := NormalizeServerURL(cfg.Server)
	if err != nil {
		return "", err
	}
	cfg.Server = normalized
	body, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return "", err
	}
	body = append(body, '\n')
	path := AuthPath(home)
	if err := atomicWriteFile0600(home, AuthFile, body); err != nil {
		return "", err
	}
	return path, nil
}

// RemoveAuth deletes auth.json, returning (false, nil) if already absent.
func RemoveAuth(home string) (bool, error) {
	err := os.Remove(AuthPath(home))
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, err
}

func atomicWriteFile0600(dir, name string, data []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	dst := filepath.Join(dir, name)
	tmp := filepath.Join(dir, fmt.Sprintf(".%s.%d.tmp", name, os.Getpid()))
	_ = os.Remove(tmp)
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(tmp)
	}
	if _, err := f.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := f.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
