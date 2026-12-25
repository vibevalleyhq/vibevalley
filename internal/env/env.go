package env

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

type envScope string

const (
	envScopeServer envScope = "server"
	envScopeMac    envScope = "mac"
	envScopeCli    envScope = "cli"
	envScopeShared envScope = "shared"
)

type envType string

const (
	envTypeString    envType = "string"
	envTypePath      envType = "path"
	envTypeBool      envType = "bool"
	envTypePort      envType = "port"
	envTypeU64       envType = "u64"
	envTypeUsize     envType = "usize"
	envTypeCsv       envType = "csv"
	envTypeChannel   envType = "channel"
	envTypeUrl       envType = "url"
	envTypeLogFilter envType = "log_filter"
)

type envSpec struct {
	Name        string
	Kind        envType
	Default     *string
	Secret      bool
	Scopes      []envScope
	Description string
}

type envError struct {
	Name   string
	Reason string
}

func (e *envError) Error() string {
	return fmt.Sprintf("invalid environment variable %s: %s", e.Name, e.Reason)
}

// EnvRegistry is the single source of truth for all VibeValley environment variables.
var envRegistry = []envSpec{
	{Name: "DEEPSEEK_API_KEY", Kind: envTypeString, Secret: true, Scopes: []envScope{envScopeServer, envScopeCli}, Description: "DeepSeek API key supplied at startup."},
	{Name: "DEEPSEEK_BASE_URL", Kind: envTypeUrl, Default: new("https://api.deepseek.com"), Scopes: []envScope{envScopeServer}, Description: "Override base URL for DeepSeek OpenAI-compatible API."},
	{Name: "GITHUB_TOKEN", Kind: envTypeString, Secret: true, Scopes: []envScope{envScopeServer}, Description: "GitHub personal access token for PR publishing and polling."},
	{Name: "VIBEVALLEY_AGENT_STARTERS", Kind: envTypeCsv, Scopes: []envScope{envScopeServer}, Description: "Comma-separated starter agent template IDs to install on boot."},
	{Name: "VIBEVALLEY_AGENTS_TRACE", Kind: envTypePath, Scopes: []envScope{envScopeServer}, Description: "Directory where raw coding-agent process traces are written."},
	{Name: "VIBEVALLEY_APPS_DIR", Kind: envTypePath, Scopes: []envScope{envScopeMac}, Description: "Override directory where macOS WebView applets are installed."},
	{Name: "VIBEVALLEY_ASSETS", Kind: envTypePath, Scopes: []envScope{envScopeServer, envScopeMac}, Description: "Override path to Papertrails static assets directory."},
	{Name: "VIBEVALLEY_ASSETS_REPO", Kind: envTypePath, Scopes: []envScope{envScopeShared}, Description: "Path to sibling vibevalley-assets repository."},
	{Name: "VIBEVALLEY_CHANNEL", Kind: envTypeChannel, Default: new("dev"), Scopes: []envScope{envScopeShared}, Description: "Release channel override (dev, alpha, beta, release)."},
	{Name: "VIBEVALLEY_CONTROL_PLANE_LABEL", Kind: envTypeString, Scopes: []envScope{envScopeMac}, Description: "Display label for desktop remote control-plane override."},
	{Name: "VIBEVALLEY_CONTROL_PLANE_TOKEN", Kind: envTypeString, Secret: true, Scopes: []envScope{envScopeMac}, Description: "Bearer token for desktop remote control-plane override."},
	{Name: "VIBEVALLEY_CONTROL_PLANE_URL", Kind: envTypeUrl, Scopes: []envScope{envScopeMac}, Description: "Base URL for desktop remote control-plane override."},
	{Name: "VIBEVALLEY_DATABASE_URL", Kind: envTypeUrl, Secret: true, Scopes: []envScope{envScopeServer}, Description: "Database connection URL (SQLite)."},
	{Name: "VIBEVALLEY_DEBUG", Kind: envTypeBool, Default: new("0"), Scopes: []envScope{envScopeServer, envScopeMac}, Description: "Enables debug logging and devtools."},
	{Name: "VIBEVALLEY_DEBUG_PORT", Kind: envTypePort, Scopes: []envScope{envScopeMac}, Description: "Explicit loopback port for the VDP devtools WebSocket server."},
	{Name: "VIBEVALLEY_EMBED_UI", Kind: envTypeBool, Default: new("0"), Scopes: []envScope{envScopeMac}, Description: "Embeds compiled UI bundle into vibevalley-mac binary at build time."},
	{Name: "VIBEVALLEY_FAKE_SERVER", Kind: envTypePath, Scopes: []envScope{envScopeMac}, Description: "Fixture directory for running desktop UI against FakeServer."},
	{Name: "VIBEVALLEY_GIT_EMAILS", Kind: envTypeCsv, Scopes: []envScope{envScopeServer}, Description: "Comma-separated git author emails treated as the user."},
	{Name: "VIBEVALLEY_GITHUB_PR_POLL_SECONDS", Kind: envTypeU64, Default: new("180"), Scopes: []envScope{envScopeServer}, Description: "GitHub PR status polling interval in seconds."},
	{Name: "VIBEVALLEY_HOME", Kind: envTypePath, Scopes: []envScope{envScopeShared}, Description: "VibeValley data home directory override."},
	{Name: "VIBEVALLEY_IO_WORKERS", Kind: envTypeUsize, Scopes: []envScope{envScopeShared}, Description: "Worker thread count for the shared runtime."},
	{Name: "VIBEVALLEY_ISLAND", Kind: envTypePath, Scopes: []envScope{envScopeMac}, Description: "Explicit path to the Dynamic Island helper binary."},
	{Name: "VIBEVALLEY_LOG", Kind: envTypeLogFilter, Scopes: []envScope{envScopeServer, envScopeMac}, Description: "Log filter directive string."},
	{Name: "VIBEVALLEY_NO_ANIMATION", Kind: envTypeBool, Default: new("0"), Scopes: []envScope{envScopeMac}, Description: "Disables UI and diorama animations."},
	{Name: "VIBEVALLEY_NO_ISLAND", Kind: envTypeBool, Default: new("0"), Scopes: []envScope{envScopeMac}, Description: "Disables launching the Dynamic Island helper."},
	{Name: "VIBEVALLEY_NO_OPENING", Kind: envTypeBool, Default: new("0"), Scopes: []envScope{envScopeMac}, Description: "Skips the desktop opening animation."},
	{Name: "VIBEVALLEY_NOTARY_PROFILE", Kind: envTypeString, Scopes: []envScope{envScopeShared}, Description: "Apple notarytool keychain profile for release signing."},
	{Name: "VIBEVALLEY_OAR_DEPTH", Kind: envTypeU64, Scopes: []envScope{envScopeServer}, Description: "Nesting depth counter for spawned coding-agent subprocesses."},
	{Name: "VIBEVALLEY_PORT", Kind: envTypePort, Scopes: []envScope{envScopeServer, envScopeMac}, Description: "Loopback HTTP listener port override."},
	{Name: "VIBEVALLEY_REMOTE_ALLOW_ALL", Kind: envTypeBool, Default: new("0"), Scopes: []envScope{envScopeServer}, Description: "Allows remote listener to bind any interface (including 0.0.0.0)."},
	{Name: "VIBEVALLEY_REMOTE_ALLOW_LAN", Kind: envTypeBool, Default: new("0"), Scopes: []envScope{envScopeServer}, Description: "Allows remote listener to bind plaintext RFC1918 LAN / IPv6 ULA addresses."},
	{Name: "VIBEVALLEY_REMOTE_BIND", Kind: envTypeString, Scopes: []envScope{envScopeServer}, Description: "Explicit IP address for the remote listener."},
	{Name: "VIBEVALLEY_REMOTE_TOKEN", Kind: envTypeString, Secret: true, Scopes: []envScope{envScopeCli}, Description: "Bearer token override for CLI remote requests."},
	{Name: "VIBEVALLEY_S3_ACCESS_KEY_ID", Kind: envTypeString, Secret: true, Scopes: []envScope{envScopeServer}, Description: "S3 access key ID override for object storage backend."},
	{Name: "VIBEVALLEY_S3_ENDPOINT", Kind: envTypeUrl, Scopes: []envScope{envScopeServer}, Description: "Custom S3-compatible endpoint URL for object storage backend."},
	{Name: "VIBEVALLEY_S3_REGION", Kind: envTypeString, Scopes: []envScope{envScopeServer}, Description: "S3 region override for object storage backend."},
	{Name: "VIBEVALLEY_S3_SECRET_ACCESS_KEY", Kind: envTypeString, Secret: true, Scopes: []envScope{envScopeServer}, Description: "S3 secret access key override for object storage backend."},
	{Name: "VIBEVALLEY_SANDBOX", Kind: envTypeBool, Default: new("0"), Scopes: []envScope{envScopeCli}, Description: "Marks the machine agent as running inside an isolated sandbox."},
	{Name: "VIBEVALLEY_SERVER", Kind: envTypeUrl, Scopes: []envScope{envScopeCli}, Description: "Server base URL override for CLI commands."},
	{Name: "VIBEVALLEY_SERVER_BIN", Kind: envTypePath, Scopes: []envScope{envScopeShared}, Description: "Override path to vibevalley-server binary in verification scripts."},
	{Name: "VIBEVALLEY_SERVER_NAME", Kind: envTypeString, Scopes: []envScope{envScopeServer}, Description: "Display name for this VibeValley machine."},
	{Name: "VIBEVALLEY_SHIM_BIN", Kind: envTypePath, Scopes: []envScope{envScopeMac}, Description: "Override path to Applet WebView shim binary."},
	{Name: "VIBEVALLEY_SIGN_IDENTITY", Kind: envTypeString, Scopes: []envScope{envScopeShared}, Description: "Apple codesign identity for release builds."},
	{Name: "VIBEVALLEY_SKIP_LOGIN_PATH", Kind: envTypeBool, Default: new("0"), Scopes: []envScope{envScopeMac}, Description: "Skips login-item installation check."},
	{Name: "VIBEVALLEY_STORAGE_URL", Kind: envTypeUrl, Secret: true, Scopes: []envScope{envScopeServer}, Description: "Object storage URL override (local fs or S3)."},
	{Name: "VIBEVALLEY_STORE", Kind: envTypePath, Scopes: []envScope{envScopeMac}, Description: "Override path to desktop workspace state directory."},
	{Name: "VIBEVALLEY_TEST_MODEL_PORT", Kind: envTypePort, Scopes: []envScope{envScopeServer}, Description: "Port of local mock model server for fake runtime tests."},
	{Name: "VIBEVALLEY_TEST_RUNTIMES", Kind: envTypeBool, Default: new("0"), Scopes: []envScope{envScopeServer}, Description: "Enables scripted fake runtimes on server boot."},
	{Name: "VIBEVALLEY_TOKEN", Kind: envTypeString, Secret: true, Scopes: []envScope{envScopeCli}, Description: "Bearer token override for CLI / machine agent."},
	{Name: "VIBEVALLEY_UI_BUNDLE", Kind: envTypePath, Scopes: []envScope{envScopeMac}, Description: "Override directory containing prebuilt UI bundles."},
	{Name: "VIBEVALLEY_UI_DEV", Kind: envTypeUrl, Scopes: []envScope{envScopeMac}, Description: "Dev server URL for hot-reloading desktop UI."},
	{Name: "VIBEVALLEY_UPDATE_ALLOW_ADHOC", Kind: envTypeBool, Default: new("0"), Scopes: []envScope{envScopeMac}, Description: "Allow auto-updating an ad-hoc signed desktop build (developer opt-in only)."},
	{Name: "VIBEVALLEY_UPDATE_FEED", Kind: envTypeUrl, Scopes: []envScope{envScopeMac}, Description: "Override update feed URL (or 'off' to disable)."},
	{Name: "VIBEVALLEY_WORK_ROOT", Kind: envTypePath, Scopes: []envScope{envScopeServer, envScopeCli}, Description: "Root directory for managed repositories and worktrees."},
}

// ParseBool parses a boolean env value strictly: 1/true/yes/on -> true, 0/false/no/off -> false.
func parseBool(name, raw string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true, nil
	case "0", "false", "no", "off":
		return false, nil
	default:
		return false, &envError{Name: name, Reason: fmt.Sprintf("expected boolean (1/0/true/false), got %q", strings.ToLower(strings.TrimSpace(raw)))}
	}
}

// ParsePort parses a u16 port strictly (trimmed).
func parsePort(name, raw string) (uint16, error) {
	trimmed := strings.TrimSpace(raw)
	v, err := strconv.ParseUint(trimmed, 10, 16)
	if err != nil {
		return 0, &envError{Name: name, Reason: fmt.Sprintf("expected port (0..=65535), got %q: %v", trimmed, err)}
	}
	return uint16(v), nil
}

// ParseU64 parses an unsigned 64-bit integer strictly (trimmed).
func parseU64(name, raw string) (uint64, error) {
	trimmed := strings.TrimSpace(raw)
	v, err := strconv.ParseUint(trimmed, 10, 64)
	if err != nil {
		return 0, &envError{Name: name, Reason: fmt.Sprintf("expected unsigned integer, got %q: %v", trimmed, err)}
	}
	return v, nil
}

// ParseCSV parses a comma-separated list of non-empty trimmed items.
func parseCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func fromProcessImpl() (Env, error) {
	return fromLookup(os.LookupEnv)
}

func fromLookup(lookup func(string) (string, bool)) (Env, error) {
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
		v, err := parseU64("VIBEVALLEY_GITHUB_PR_POLL_SECONDS", raw)
		if err != nil {
			return Env{}, err
		}
		pollSeconds = v
	}

	debug := false
	if raw, ok := nonEmpty("VIBEVALLEY_DEBUG"); ok {
		v, err := parseBool("VIBEVALLEY_DEBUG", raw)
		if err != nil {
			return Env{}, err
		}
		debug = v
	}

	var port *uint16
	if raw, ok := nonEmpty("VIBEVALLEY_PORT"); ok {
		v, err := parsePort("VIBEVALLEY_PORT", raw)
		if err != nil {
			return Env{}, err
		}
		port = &v
	}

	remoteAllowAll := false
	if raw, ok := nonEmpty("VIBEVALLEY_REMOTE_ALLOW_ALL"); ok {
		v, err := parseBool("VIBEVALLEY_REMOTE_ALLOW_ALL", raw)
		if err != nil {
			return Env{}, err
		}
		remoteAllowAll = v
	}

	remoteAllowLan := false
	if raw, ok := nonEmpty("VIBEVALLEY_REMOTE_ALLOW_LAN"); ok {
		v, err := parseBool("VIBEVALLEY_REMOTE_ALLOW_LAN", raw)
		if err != nil {
			return Env{}, err
		}
		remoteAllowLan = v
	}

	if rawChannel, ok := nonEmpty("VIBEVALLEY_CHANNEL"); ok {
		if _, valid := ParseReleaseChannel(rawChannel); !valid {
			return Env{}, &envError{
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
		starters = parseCSV(raw)
	}
	var gitEmails []string
	if raw, ok := nonEmpty("VIBEVALLEY_GIT_EMAILS"); ok {
		gitEmails = parseCSV(raw)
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

func varImpl(name string) (string, bool) { return os.LookupEnv(name) }

func varTrimmedImpl(name string) (string, bool) {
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

func varPath(name string) (string, bool) {
	v, ok := os.LookupEnv(name)
	if !ok || v == "" {
		return "", false
	}
	return filepath.Clean(v), true
}

func varFlagImpl(name string) bool {
	v, ok := os.LookupEnv(name)
	if !ok {
		return false
	}
	b, err := parseBool(name, v)
	return err == nil && b
}
