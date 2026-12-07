package env

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

type EnvScope string

const (
	EnvScopeServer EnvScope = "server"
	EnvScopeMac    EnvScope = "mac"
	EnvScopeCli    EnvScope = "cli"
	EnvScopeShared EnvScope = "shared"
)

type EnvType string

const (
	EnvTypeString    EnvType = "string"
	EnvTypePath      EnvType = "path"
	EnvTypeBool      EnvType = "bool"
	EnvTypePort      EnvType = "port"
	EnvTypeU64       EnvType = "u64"
	EnvTypeUsize     EnvType = "usize"
	EnvTypeCsv       EnvType = "csv"
	EnvTypeChannel   EnvType = "channel"
	EnvTypeUrl       EnvType = "url"
	EnvTypeLogFilter EnvType = "log_filter"
)

type EnvSpec struct {
	Name        string
	Kind        EnvType
	Default     *string
	Secret      bool
	Scopes      []EnvScope
	Description string
}

type EnvError struct {
	Name   string
	Reason string
}

func (e *EnvError) Error() string {
	return fmt.Sprintf("invalid environment variable %s: %s", e.Name, e.Reason)
}

func strPtr(s string) *string { return &s }

// EnvRegistry is the single source of truth for all VibeValley environment variables.
var EnvRegistry = []EnvSpec{
	{Name: "DEEPSEEK_API_KEY", Kind: EnvTypeString, Secret: true, Scopes: []EnvScope{EnvScopeServer, EnvScopeCli}, Description: "DeepSeek API key supplied at startup."},
	{Name: "DEEPSEEK_BASE_URL", Kind: EnvTypeUrl, Default: strPtr("https://api.deepseek.com"), Scopes: []EnvScope{EnvScopeServer}, Description: "Override base URL for DeepSeek OpenAI-compatible API."},
	{Name: "GITHUB_TOKEN", Kind: EnvTypeString, Secret: true, Scopes: []EnvScope{EnvScopeServer}, Description: "GitHub personal access token for PR publishing and polling."},
	{Name: "VIBEVALLEY_AGENT_STARTERS", Kind: EnvTypeCsv, Scopes: []EnvScope{EnvScopeServer}, Description: "Comma-separated starter agent template IDs to install on boot."},
	{Name: "VIBEVALLEY_AGENTS_TRACE", Kind: EnvTypePath, Scopes: []EnvScope{EnvScopeServer}, Description: "Directory where raw coding-agent process traces are written."},
	{Name: "VIBEVALLEY_APPS_DIR", Kind: EnvTypePath, Scopes: []EnvScope{EnvScopeMac}, Description: "Override directory where macOS WebView applets are installed."},
	{Name: "VIBEVALLEY_ASSETS", Kind: EnvTypePath, Scopes: []EnvScope{EnvScopeServer, EnvScopeMac}, Description: "Override path to Papertrails static assets directory."},
	{Name: "VIBEVALLEY_ASSETS_REPO", Kind: EnvTypePath, Scopes: []EnvScope{EnvScopeShared}, Description: "Path to sibling vibevalley-assets repository."},
	{Name: "VIBEVALLEY_CHANNEL", Kind: EnvTypeChannel, Default: strPtr("dev"), Scopes: []EnvScope{EnvScopeShared}, Description: "Release channel override (dev, alpha, beta, release)."},
	{Name: "VIBEVALLEY_CONTROL_PLANE_LABEL", Kind: EnvTypeString, Scopes: []EnvScope{EnvScopeMac}, Description: "Display label for desktop remote control-plane override."},
	{Name: "VIBEVALLEY_CONTROL_PLANE_TOKEN", Kind: EnvTypeString, Secret: true, Scopes: []EnvScope{EnvScopeMac}, Description: "Bearer token for desktop remote control-plane override."},
	{Name: "VIBEVALLEY_CONTROL_PLANE_URL", Kind: EnvTypeUrl, Scopes: []EnvScope{EnvScopeMac}, Description: "Base URL for desktop remote control-plane override."},
	{Name: "VIBEVALLEY_DATABASE_URL", Kind: EnvTypeUrl, Secret: true, Scopes: []EnvScope{EnvScopeServer}, Description: "Database connection URL (SQLite or PostgreSQL)."},
	{Name: "VIBEVALLEY_DEBUG", Kind: EnvTypeBool, Default: strPtr("0"), Scopes: []EnvScope{EnvScopeServer, EnvScopeMac}, Description: "Enables debug logging and devtools."},
	{Name: "VIBEVALLEY_DEBUG_PORT", Kind: EnvTypePort, Scopes: []EnvScope{EnvScopeMac}, Description: "Explicit loopback port for the VDP devtools WebSocket server."},
	{Name: "VIBEVALLEY_EMBED_UI", Kind: EnvTypeBool, Default: strPtr("0"), Scopes: []EnvScope{EnvScopeMac}, Description: "Embeds compiled UI bundle into vibevalley-mac binary at build time."},
	{Name: "VIBEVALLEY_FAKE_SERVER", Kind: EnvTypePath, Scopes: []EnvScope{EnvScopeMac}, Description: "Fixture directory for running desktop UI against FakeServer."},
	{Name: "VIBEVALLEY_GIT_EMAILS", Kind: EnvTypeCsv, Scopes: []EnvScope{EnvScopeServer}, Description: "Comma-separated git author emails treated as the user."},
	{Name: "VIBEVALLEY_GITHUB_PR_POLL_SECONDS", Kind: EnvTypeU64, Default: strPtr("180"), Scopes: []EnvScope{EnvScopeServer}, Description: "GitHub PR status polling interval in seconds."},
	{Name: "VIBEVALLEY_HOME", Kind: EnvTypePath, Scopes: []EnvScope{EnvScopeShared}, Description: "VibeValley data home directory override."},
	{Name: "VIBEVALLEY_IO_WORKERS", Kind: EnvTypeUsize, Scopes: []EnvScope{EnvScopeShared}, Description: "Worker thread count for the shared runtime."},
	{Name: "VIBEVALLEY_ISLAND", Kind: EnvTypePath, Scopes: []EnvScope{EnvScopeMac}, Description: "Explicit path to the Dynamic Island helper binary."},
	{Name: "VIBEVALLEY_LOG", Kind: EnvTypeLogFilter, Scopes: []EnvScope{EnvScopeServer, EnvScopeMac}, Description: "Log filter directive string."},
	{Name: "VIBEVALLEY_NO_ANIMATION", Kind: EnvTypeBool, Default: strPtr("0"), Scopes: []EnvScope{EnvScopeMac}, Description: "Disables UI and diorama animations."},
	{Name: "VIBEVALLEY_NO_ISLAND", Kind: EnvTypeBool, Default: strPtr("0"), Scopes: []EnvScope{EnvScopeMac}, Description: "Disables launching the Dynamic Island helper."},
	{Name: "VIBEVALLEY_NO_OPENING", Kind: EnvTypeBool, Default: strPtr("0"), Scopes: []EnvScope{EnvScopeMac}, Description: "Skips the desktop opening animation."},
	{Name: "VIBEVALLEY_NOTARY_PROFILE", Kind: EnvTypeString, Scopes: []EnvScope{EnvScopeShared}, Description: "Apple notarytool keychain profile for release signing."},
	{Name: "VIBEVALLEY_OAR_DEPTH", Kind: EnvTypeU64, Scopes: []EnvScope{EnvScopeServer}, Description: "Nesting depth counter for spawned coding-agent subprocesses."},
	{Name: "VIBEVALLEY_PORT", Kind: EnvTypePort, Scopes: []EnvScope{EnvScopeServer, EnvScopeMac}, Description: "Loopback HTTP listener port override."},
	{Name: "VIBEVALLEY_REMOTE_ALLOW_ALL", Kind: EnvTypeBool, Default: strPtr("0"), Scopes: []EnvScope{EnvScopeServer}, Description: "Allows remote listener to bind any interface (including 0.0.0.0)."},
	{Name: "VIBEVALLEY_REMOTE_ALLOW_LAN", Kind: EnvTypeBool, Default: strPtr("0"), Scopes: []EnvScope{EnvScopeServer}, Description: "Allows remote listener to bind plaintext RFC1918 LAN / IPv6 ULA addresses."},
	{Name: "VIBEVALLEY_REMOTE_BIND", Kind: EnvTypeString, Scopes: []EnvScope{EnvScopeServer}, Description: "Explicit IP address for the remote listener."},
	{Name: "VIBEVALLEY_REMOTE_TOKEN", Kind: EnvTypeString, Secret: true, Scopes: []EnvScope{EnvScopeCli}, Description: "Bearer token override for CLI remote requests."},
	{Name: "VIBEVALLEY_S3_ACCESS_KEY_ID", Kind: EnvTypeString, Secret: true, Scopes: []EnvScope{EnvScopeServer}, Description: "S3 access key ID override for object storage backend."},
	{Name: "VIBEVALLEY_S3_ENDPOINT", Kind: EnvTypeUrl, Scopes: []EnvScope{EnvScopeServer}, Description: "Custom S3-compatible endpoint URL for object storage backend."},
	{Name: "VIBEVALLEY_S3_REGION", Kind: EnvTypeString, Scopes: []EnvScope{EnvScopeServer}, Description: "S3 region override for object storage backend."},
	{Name: "VIBEVALLEY_S3_SECRET_ACCESS_KEY", Kind: EnvTypeString, Secret: true, Scopes: []EnvScope{EnvScopeServer}, Description: "S3 secret access key override for object storage backend."},
	{Name: "VIBEVALLEY_SANDBOX", Kind: EnvTypeBool, Default: strPtr("0"), Scopes: []EnvScope{EnvScopeCli}, Description: "Marks the machine agent as running inside an isolated sandbox."},
	{Name: "VIBEVALLEY_SERVER", Kind: EnvTypeUrl, Scopes: []EnvScope{EnvScopeCli}, Description: "Server base URL override for CLI commands."},
	{Name: "VIBEVALLEY_SERVER_BIN", Kind: EnvTypePath, Scopes: []EnvScope{EnvScopeShared}, Description: "Override path to vibevalley-server binary in verification scripts."},
	{Name: "VIBEVALLEY_SERVER_NAME", Kind: EnvTypeString, Scopes: []EnvScope{EnvScopeServer}, Description: "Display name for this VibeValley machine."},
	{Name: "VIBEVALLEY_SHIM_BIN", Kind: EnvTypePath, Scopes: []EnvScope{EnvScopeMac}, Description: "Override path to Applet WebView shim binary."},
	{Name: "VIBEVALLEY_SIGN_IDENTITY", Kind: EnvTypeString, Scopes: []EnvScope{EnvScopeShared}, Description: "Apple codesign identity for release builds."},
	{Name: "VIBEVALLEY_SKIP_LOGIN_PATH", Kind: EnvTypeBool, Default: strPtr("0"), Scopes: []EnvScope{EnvScopeMac}, Description: "Skips login-item installation check."},
	{Name: "VIBEVALLEY_STORAGE_URL", Kind: EnvTypeUrl, Secret: true, Scopes: []EnvScope{EnvScopeServer}, Description: "Object storage URL override (local fs or S3)."},
	{Name: "VIBEVALLEY_STORE", Kind: EnvTypePath, Scopes: []EnvScope{EnvScopeMac}, Description: "Override path to desktop workspace state directory."},
	{Name: "VIBEVALLEY_TEST_MODEL_PORT", Kind: EnvTypePort, Scopes: []EnvScope{EnvScopeServer}, Description: "Port of local mock model server for fake runtime tests."},
	{Name: "VIBEVALLEY_TEST_RUNTIMES", Kind: EnvTypeBool, Default: strPtr("0"), Scopes: []EnvScope{EnvScopeServer}, Description: "Enables scripted fake runtimes on server boot."},
	{Name: "VIBEVALLEY_TOKEN", Kind: EnvTypeString, Secret: true, Scopes: []EnvScope{EnvScopeCli}, Description: "Bearer token override for CLI / machine agent."},
	{Name: "VIBEVALLEY_UI_BUNDLE", Kind: EnvTypePath, Scopes: []EnvScope{EnvScopeMac}, Description: "Override directory containing prebuilt UI bundles."},
	{Name: "VIBEVALLEY_UI_DEV", Kind: EnvTypeUrl, Scopes: []EnvScope{EnvScopeMac}, Description: "Dev server URL for hot-reloading desktop UI."},
	{Name: "VIBEVALLEY_UPDATE_ALLOW_ADHOC", Kind: EnvTypeBool, Default: strPtr("0"), Scopes: []EnvScope{EnvScopeMac}, Description: "Allow auto-updating an ad-hoc signed desktop build (developer opt-in only)."},
	{Name: "VIBEVALLEY_UPDATE_FEED", Kind: EnvTypeUrl, Scopes: []EnvScope{EnvScopeMac}, Description: "Override update feed URL (or 'off' to disable)."},
	{Name: "VIBEVALLEY_WORK_ROOT", Kind: EnvTypePath, Scopes: []EnvScope{EnvScopeServer, EnvScopeCli}, Description: "Root directory for managed repositories and worktrees."},
}

// ParseBool parses a boolean env value strictly: 1/true/yes/on -> true, 0/false/no/off -> false.
func ParseBool(name, raw string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true, nil
	case "0", "false", "no", "off":
		return false, nil
	default:
		return false, &EnvError{Name: name, Reason: fmt.Sprintf("expected boolean (1/0/true/false), got %q", strings.ToLower(strings.TrimSpace(raw)))}
	}
}

// ParsePort parses a u16 port strictly (trimmed).
func ParsePort(name, raw string) (uint16, error) {
	trimmed := strings.TrimSpace(raw)
	v, err := strconv.ParseUint(trimmed, 10, 16)
	if err != nil {
		return 0, &EnvError{Name: name, Reason: fmt.Sprintf("expected port (0..=65535), got %q: %v", trimmed, err)}
	}
	return uint16(v), nil
}

// ParseU64 parses an unsigned 64-bit integer strictly (trimmed).
func ParseU64(name, raw string) (uint64, error) {
	trimmed := strings.TrimSpace(raw)
	v, err := strconv.ParseUint(trimmed, 10, 64)
	if err != nil {
		return 0, &EnvError{Name: name, Reason: fmt.Sprintf("expected unsigned integer, got %q: %v", trimmed, err)}
	}
	return v, nil
}

// ParseCSV parses a comma-separated list of non-empty trimmed items.
func ParseCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// Env is the typed, startup-decoded snapshot of server/CLI environment configuration.
type Env struct {
	DeepSeekAPIKey      protocol.Secret
	DeepSeekBaseURL     *string
	GitHubToken         *protocol.Secret
	AgentStarters       []string
	GitEmails           []string
	GitHubPRPollSeconds uint64
	Debug               bool
	DatabaseURL         *string
	Port                *uint16
	RemoteAllowAll      bool
	RemoteAllowLan      bool
	RemoteBind          *string
}

func FromProcess() (Env, error) {
	return FromLookup(os.LookupEnv)
}

func FromLookup(lookup func(string) (string, bool)) (Env, error) {
	nonEmpty := func(name string) (string, bool) {
		raw, ok := lookup(name)
		if !ok {
			return "", false
		}
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return "", false
		}
		return trimmed, true
	}

	pollSeconds := uint64(180)
	if raw, ok := nonEmpty("VIBEVALLEY_GITHUB_PR_POLL_SECONDS"); ok {
		v, err := ParseU64("VIBEVALLEY_GITHUB_PR_POLL_SECONDS", raw)
		if err != nil {
			return Env{}, err
		}
		pollSeconds = v
	}

	debug := false
	if raw, ok := nonEmpty("VIBEVALLEY_DEBUG"); ok {
		v, err := ParseBool("VIBEVALLEY_DEBUG", raw)
		if err != nil {
			return Env{}, err
		}
		debug = v
	}

	var port *uint16
	if raw, ok := nonEmpty("VIBEVALLEY_PORT"); ok {
		v, err := ParsePort("VIBEVALLEY_PORT", raw)
		if err != nil {
			return Env{}, err
		}
		port = &v
	}

	remoteAllowAll := false
	if raw, ok := nonEmpty("VIBEVALLEY_REMOTE_ALLOW_ALL"); ok {
		v, err := ParseBool("VIBEVALLEY_REMOTE_ALLOW_ALL", raw)
		if err != nil {
			return Env{}, err
		}
		remoteAllowAll = v
	}

	remoteAllowLan := false
	if raw, ok := nonEmpty("VIBEVALLEY_REMOTE_ALLOW_LAN"); ok {
		v, err := ParseBool("VIBEVALLEY_REMOTE_ALLOW_LAN", raw)
		if err != nil {
			return Env{}, err
		}
		remoteAllowLan = v
	}

	if rawChannel, ok := nonEmpty("VIBEVALLEY_CHANNEL"); ok {
		if _, valid := ParseReleaseChannel(rawChannel); !valid {
			return Env{}, &EnvError{
				Name:   "VIBEVALLEY_CHANNEL",
				Reason: fmt.Sprintf("unknown release channel %q (expected dev, alpha, beta, or release)", rawChannel),
			}
		}
	}

	var deepSeekKey protocol.Secret
	if raw, ok := nonEmpty("DEEPSEEK_API_KEY"); ok {
		deepSeekKey = protocol.NewSecret(raw)
	}

	var deepSeekBaseURL *string
	if raw, ok := nonEmpty("DEEPSEEK_BASE_URL"); ok {
		trimmed := strings.TrimRight(raw, "/")
		deepSeekBaseURL = &trimmed
	}

	var ghToken *protocol.Secret
	if raw, ok := nonEmpty("GITHUB_TOKEN"); ok {
		s := protocol.NewSecret(raw)
		ghToken = &s
	}

	var starters []string
	if raw, ok := nonEmpty("VIBEVALLEY_AGENT_STARTERS"); ok {
		starters = ParseCSV(raw)
	}
	var gitEmails []string
	if raw, ok := nonEmpty("VIBEVALLEY_GIT_EMAILS"); ok {
		gitEmails = ParseCSV(raw)
	}

	var dbURL *string
	if raw, ok := nonEmpty("VIBEVALLEY_DATABASE_URL"); ok {
		dbURL = &raw
	}
	var remoteBind *string
	if raw, ok := nonEmpty("VIBEVALLEY_REMOTE_BIND"); ok {
		remoteBind = &raw
	}

	return Env{
		DeepSeekAPIKey:      deepSeekKey,
		DeepSeekBaseURL:     deepSeekBaseURL,
		GitHubToken:         ghToken,
		AgentStarters:       starters,
		GitEmails:           gitEmails,
		GitHubPRPollSeconds: pollSeconds,
		Debug:               debug,
		DatabaseURL:         dbURL,
		Port:                port,
		RemoteAllowAll:      remoteAllowAll,
		RemoteAllowLan:      remoteAllowLan,
		RemoteBind:          remoteBind,
	}, nil
}

func Var(name string) (string, bool) { return os.LookupEnv(name) }

func VarTrimmed(name string) (string, bool) {
	v, ok := os.LookupEnv(name)
	if !ok {
		return "", false
	}
	t := strings.TrimSpace(v)
	if t == "" {
		return "", false
	}
	return t, true
}

func IsSet(name string) bool {
	_, ok := os.LookupEnv(name)
	return ok
}

func VarPath(name string) (string, bool) {
	v, ok := os.LookupEnv(name)
	if !ok || v == "" {
		return "", false
	}
	return filepath.Clean(v), true
}

func VarSecret(name string) (protocol.Secret, bool) {
	v, ok := VarTrimmed(name)
	if !ok {
		return protocol.Secret{}, false
	}
	return protocol.NewSecret(v), true
}

func VarFlag(name string) bool {
	v, ok := os.LookupEnv(name)
	if !ok {
		return false
	}
	b, err := ParseBool(name, v)
	return err == nil && b
}
