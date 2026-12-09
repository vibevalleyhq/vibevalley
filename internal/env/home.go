package env

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
	vdpproto "vibevalley.dev/vibevalley/internal/protocol/vdp"
)

const (
	ServerFile   = "server.json"
	LockFile     = "server.lock"
	DebugFile    = "debug.json"
	SettingsFile = "settings.json"
)

const (
	RecordsDir         = "records"
	BackupDir          = "backup"
	DebugBundlesDir    = "debug-bundles"
	AttachmentsDir     = "attachments"
	MediaStagingDir    = "attachments/.staging/media"
	AttachmentCacheDir = ".cache/storage/attachments"
	NoteDir            = "note"
	NoteSnapshotDir    = "note_snapshot"
	IssuesDir          = "issues"
	IssuesTalkDir      = "issues/talk"
	IssuesReportsDir   = "issues/reports"
	AgentDir           = "agent"
	AgentTemplatesDir  = "agent-templates"
	SkillsDir          = "skills"
	ConversationsDir   = "conversations"
	EvalsDir           = "evals"
	LogsDir            = "logs"
)

type HomeSubdir string

const (
	HomeSubdirRecords         HomeSubdir = RecordsDir
	HomeSubdirBackup          HomeSubdir = BackupDir
	HomeSubdirDebugBundles    HomeSubdir = DebugBundlesDir
	HomeSubdirAttachments     HomeSubdir = AttachmentsDir
	HomeSubdirMediaStaging    HomeSubdir = MediaStagingDir
	HomeSubdirAttachmentCache HomeSubdir = AttachmentCacheDir
	HomeSubdirNote            HomeSubdir = NoteDir
	HomeSubdirNoteSnapshot    HomeSubdir = NoteSnapshotDir
	HomeSubdirIssues          HomeSubdir = IssuesDir
	HomeSubdirIssuesTalk      HomeSubdir = IssuesTalkDir
	HomeSubdirIssuesReports   HomeSubdir = IssuesReportsDir
	HomeSubdirAgent           HomeSubdir = AgentDir
	HomeSubdirAgentTemplates  HomeSubdir = AgentTemplatesDir
	HomeSubdirSkills          HomeSubdir = SkillsDir
	HomeSubdirConversations   HomeSubdir = ConversationsDir
	HomeSubdirEvals           HomeSubdir = EvalsDir
	HomeSubdirLogs            HomeSubdir = LogsDir
)

var AllHomeSubdirs = []HomeSubdir{
	HomeSubdirRecords,
	HomeSubdirBackup,
	HomeSubdirDebugBundles,
	HomeSubdirAttachments,
	HomeSubdirMediaStaging,
	HomeSubdirAttachmentCache,
	HomeSubdirNote,
	HomeSubdirNoteSnapshot,
	HomeSubdirIssues,
	HomeSubdirIssuesTalk,
	HomeSubdirIssuesReports,
	HomeSubdirAgent,
	HomeSubdirAgentTemplates,
	HomeSubdirSkills,
	HomeSubdirConversations,
	HomeSubdirEvals,
	HomeSubdirLogs,
}

func (d HomeSubdir) RelPath() string { return string(d) }
func (d HomeSubdir) PathUnder(home string) string {
	return filepath.Join(home, filepath.FromSlash(string(d)))
}

func RecordsPath(home string) string      { return HomeSubdirRecords.PathUnder(home) }
func BackupPath(home string) string       { return HomeSubdirBackup.PathUnder(home) }
func DebugBundlesPath(home string) string { return HomeSubdirDebugBundles.PathUnder(home) }
func TalkPath(home string) string         { return HomeSubdirIssuesTalk.PathUnder(home) }

// CanonicalEnvVars lists all non-standard environment variables recognized across VibeValley.
var CanonicalEnvVars = []string{
	"DEEPSEEK_API_KEY",
	"DEEPSEEK_BASE_URL",
	"GITHUB_TOKEN",
	"GIT_CONFIG_GLOBAL",
	"MAC_TESTS_CONCURRENCY",
	"OAR_SUBAGENT_DEPTH",
	"PR_NUMBER",
	"VIBEVALLEY_AGENT_STARTERS",
	"VIBEVALLEY_AGENTS_TRACE",
	"VIBEVALLEY_APPS_DIR",
	"VIBEVALLEY_ASSETS",
	"VIBEVALLEY_ASSETS_REPO",
	"VIBEVALLEY_CHANNEL",
	"VIBEVALLEY_CONTROL_PLANE_LABEL",
	"VIBEVALLEY_CONTROL_PLANE_TOKEN",
	"VIBEVALLEY_CONTROL_PLANE_URL",
	"VIBEVALLEY_DATABASE_URL",
	"VIBEVALLEY_DEBUG",
	"VIBEVALLEY_DEBUG_PORT",
	"VIBEVALLEY_EMBED_UI",
	"VIBEVALLEY_FAKE_SERVER",
	"VIBEVALLEY_GIT_EMAILS",
	"VIBEVALLEY_GITHUB_PR_POLL_SECONDS",
	"VIBEVALLEY_HOME",
	"VIBEVALLEY_IO_WORKERS",
	"VIBEVALLEY_ISLAND",
	"VIBEVALLEY_LOG",
	"VIBEVALLEY_NO_ANIMATION",
	"VIBEVALLEY_NO_ISLAND",
	"VIBEVALLEY_NO_OPENING",
	"VIBEVALLEY_NOTARY_PROFILE",
	"VIBEVALLEY_OAR_DEPTH",
	"VIBEVALLEY_PORT",
	"VIBEVALLEY_REMOTE_ALLOW_ALL",
	"VIBEVALLEY_REMOTE_ALLOW_LAN",
	"VIBEVALLEY_REMOTE_BIND",
	"VIBEVALLEY_REMOTE_TOKEN",
	"VIBEVALLEY_S3_ACCESS_KEY_ID",
	"VIBEVALLEY_S3_ENDPOINT",
	"VIBEVALLEY_S3_REGION",
	"VIBEVALLEY_S3_SECRET_ACCESS_KEY",
	"VIBEVALLEY_SANDBOX",
	"VIBEVALLEY_SERVER",
	"VIBEVALLEY_SERVER_BIN",
	"VIBEVALLEY_SERVER_NAME",
	"VIBEVALLEY_SHIM_BIN",
	"VIBEVALLEY_SIGN_IDENTITY",
	"VIBEVALLEY_SKIP_LOGIN_PATH",
	"VIBEVALLEY_STORAGE_URL",
	"VIBEVALLEY_STORE",
	"VIBEVALLEY_TEST_MODEL_PORT",
	"VIBEVALLEY_TEST_RUNTIMES",
	"VIBEVALLEY_TOKEN",
	"VIBEVALLEY_UI_BUNDLE",
	"VIBEVALLEY_UI_DEV",
	"VIBEVALLEY_UPDATE_ALLOW_ADHOC",
	"VIBEVALLEY_UPDATE_FEED",
	"VIBEVALLEY_WORK_ROOT",
}

type ReleaseChannel string

const (
	ReleaseChannelRelease ReleaseChannel = "release"
	ReleaseChannelBeta    ReleaseChannel = "beta"
	ReleaseChannelAlpha   ReleaseChannel = "alpha"
	ReleaseChannelDev     ReleaseChannel = "dev"
)

func ParseReleaseChannel(raw string) (ReleaseChannel, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "release", "final", "stable":
		return ReleaseChannelRelease, true
	case "beta":
		return ReleaseChannelBeta, true
	case "alpha":
		return ReleaseChannelAlpha, true
	case "dev":
		return ReleaseChannelDev, true
	default:
		return "", false
	}
}

func (c ReleaseChannel) AsStr() string { return string(c) }

func (c ReleaseChannel) DefaultPort() uint16 {
	switch c {
	case ReleaseChannelRelease:
		return 8787
	case ReleaseChannelBeta:
		return 8788
	case ReleaseChannelAlpha:
		return 8789
	default:
		return 8790
	}
}

func (c ReleaseChannel) HomeDirName() string {
	switch c {
	case ReleaseChannelRelease:
		return ".vibevalley"
	case ReleaseChannelBeta:
		return ".vibevalley-beta"
	case ReleaseChannelAlpha:
		return ".vibevalley-alpha"
	default:
		return ".vibevalley-dev"
	}
}

func bundleRoot(exePath string) (string, bool) {
	const marker = ".app/Contents/MacOS/"
	norm := filepath.ToSlash(exePath)
	idx := strings.LastIndex(norm, marker)
	if idx < 0 {
		return "", false
	}
	return filepath.FromSlash(norm[:idx+len(".app")]), true
}

// ChannelFrom resolves the release channel from explicit env override, executable path, and optional Info.plist XML.
func ChannelFrom(envChannel, exePath, plistXML *string) ReleaseChannel {
	if envChannel != nil {
		if ch, ok := ParseReleaseChannel(*envChannel); ok {
			return ch
		}
	}
	if exePath == nil {
		return ReleaseChannelDev
	}
	if _, ok := bundleRoot(*exePath); !ok {
		return ReleaseChannelDev
	}
	if plistXML == nil {
		return ReleaseChannelDev
	}
	version, ok := PlistVersion(*plistXML)
	if !ok || version == "" {
		return ReleaseChannelDev
	}
	switch {
	case version == "0.0.0":
		return ReleaseChannelDev
	case strings.Contains(version, "-alpha."):
		return ReleaseChannelAlpha
	case strings.Contains(version, "-beta."):
		return ReleaseChannelBeta
	default:
		return ReleaseChannelRelease
	}
}

func CurrentChannel() ReleaseChannel {
	if raw, ok := Var("VIBEVALLEY_CHANNEL"); ok {
		if ch, valid := ParseReleaseChannel(raw); valid {
			return ch
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return ReleaseChannelDev
	}
	var plistPtr *string
	if root, ok := bundleRoot(exe); ok {
		if data, err := os.ReadFile(filepath.Join(root, "Contents", "Info.plist")); err == nil {
			s := string(data)
			plistPtr = &s
		}
	}
	return ChannelFrom(nil, &exe, plistPtr)
}

func DefaultPort() uint16 {
	return CurrentChannel().DefaultPort()
}

func userHomeDir() string {
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		return h
	}
	if h := os.Getenv("HOME"); h != "" {
		return h
	}
	return string(filepath.Separator)
}

func HomeFor(channel ReleaseChannel) string {
	return filepath.Join(userHomeDir(), channel.HomeDirName())
}

func HomeFrom(envHome, userHome string, channel ReleaseChannel) string {
	if envHome != "" {
		return envHome
	}
	if userHome == "" {
		userHome = string(filepath.Separator)
	}
	return filepath.Join(userHome, channel.HomeDirName())
}

// Home resolves $VIBEVALLEY_HOME, else $HOME/<current_channel().HomeDirName()>.
func Home() string {
	envHome, _ := os.LookupEnv("VIBEVALLEY_HOME")
	return HomeFrom(envHome, userHomeDir(), CurrentChannel())
}

// WorkRootFrom resolves $VIBEVALLEY_WORK_ROOT, defaulting to ~/vibevalley-dev.
func WorkRootFrom(envWorkRoot, userHome string) string {
	if strings.TrimSpace(envWorkRoot) != "" {
		return filepath.Clean(strings.TrimSpace(envWorkRoot))
	}
	if userHome == "" {
		userHome = string(filepath.Separator)
	}
	return filepath.Join(userHome, "vibevalley-dev")
}

// WorkRoot resolves $VIBEVALLEY_WORK_ROOT, defaulting to ~/vibevalley-dev.
func WorkRoot() string {
	envRoot, _ := os.LookupEnv("VIBEVALLEY_WORK_ROOT")
	return WorkRootFrom(envRoot, userHomeDir())
}

// DesktopStateDBPathForOS resolves the desktop shell state.db path for a given OS, home, and channel.
// - Explicit override ($VIBEVALLEY_STORE): if it ends with state.db use as-is, else join state.db.
// - Default channel path under home: <home>/<channel.HomeDirName()>/shell/state.db (matches crates/workspace).
// - OS Application Support / AppData / XDG path helper is also provided via DesktopAppSupportStateDBPathForOS.
func DesktopStateDBPathForOS(goos, envStore, userHome string, channel ReleaseChannel) string {
	if strings.TrimSpace(envStore) != "" {
		p := filepath.Clean(strings.TrimSpace(envStore))
		if filepath.Base(p) == "state.db" {
			return p
		}
		return filepath.Join(p, "state.db")
	}
	_ = goos
	return filepath.Join(HomeFrom("", userHome, channel), "shell", "state.db")
}

// DesktopAppSupportStateDBPathForOS returns the OS-native application-data state.db path:
// - darwin:  ~/Library/Application Support/VibeValley/state.db
// - windows: %APPDATA%\VibeValley\state.db (or <userHome>\AppData\Roaming\VibeValley\state.db)
// - linux:   $XDG_DATA_HOME/vibevalley/state.db (or ~/.local/share/vibevalley/state.db)
func DesktopAppSupportStateDBPathForOS(goos, userHome, appData, xdgDataHome string) string {
	switch goos {
	case "darwin":
		return filepath.Join(userHome, "Library", "Application Support", "VibeValley", "state.db")
	case "windows":
		if strings.TrimSpace(appData) != "" {
			return filepath.Join(strings.TrimSpace(appData), "VibeValley", "state.db")
		}
		return filepath.Join(userHome, "AppData", "Roaming", "VibeValley", "state.db")
	default:
		if strings.TrimSpace(xdgDataHome) != "" {
			return filepath.Join(strings.TrimSpace(xdgDataHome), "vibevalley", "state.db")
		}
		return filepath.Join(userHome, ".local", "share", "vibevalley", "state.db")
	}
}

// DesktopStateDBPath returns the desktop shell state.db path for the current process and channel.
func DesktopStateDBPath() string {
	store, _ := os.LookupEnv("VIBEVALLEY_STORE")
	return DesktopStateDBPathForOS(runtime.GOOS, store, userHomeDir(), CurrentChannel())
}

// AnnouncedServer is the live local server record stored in <home>/server.json (0600 on Unix).
type AnnouncedServer struct {
	Url   string           `json:"url"`
	Pid   uint64           `json:"pid"`
	Token *protocol.Secret `json:"token,omitempty"`
}

type Announced struct {
	path string
	pid  uint64
}

func (a *Announced) Path() string { return a.path }

// Close removes server.json only if its recorded PID still matches ours.
func (a *Announced) Close() error {
	if a == nil || a.path == "" {
		return nil
	}
	data, err := os.ReadFile(a.path)
	if err != nil {
		return nil
	}
	var said AnnouncedServer
	if err := json.Unmarshal(data, &said); err == nil && said.Pid == a.pid {
		_ = os.Remove(a.path)
	}
	return nil
}

// Announce atomically writes <home>/server.json with 0600 permissions.
func Announce(home, serverURL, token string) (*Announced, error) {
	pid := uint64(os.Getpid())
	trimmed := strings.TrimSpace(token)
	var tok *protocol.Secret
	if trimmed != "" {
		s := protocol.NewSecret(trimmed)
		tok = &s
	}
	body, err := json.Marshal(AnnouncedServer{
		Url:   serverURL,
		Pid:   pid,
		Token: tok,
	})
	if err != nil {
		return nil, err
	}
	body = append(body, '\n')
	if err := atomicWriteFile0600(home, ServerFile, body); err != nil {
		return nil, err
	}
	return &Announced{path: filepath.Join(home, ServerFile), pid: pid}, nil
}

// AnnouncedInfo reads <home>/server.json while that server process is alive.
func AnnouncedInfo(home string) (*AnnouncedServer, bool) {
	data, err := os.ReadFile(filepath.Join(home, ServerFile))
	if err != nil {
		return nil, false
	}
	var said AnnouncedServer
	if err := json.Unmarshal(data, &said); err != nil {
		return nil, false
	}
	if said.Pid == 0 || said.Pid > uint64(^uint32(0)) || !IsPIDAlive(uint32(said.Pid)) {
		return nil, false
	}
	return &said, true
}

func AnnouncedURL(home string) (string, bool) {
	info, ok := AnnouncedInfo(home)
	if !ok {
		return "", false
	}
	return info.Url, true
}

func DebugJSONPath(home string) string {
	return filepath.Join(home, DebugFile)
}

type DebugEndpointGuard struct {
	path string
	pid  uint32
}

func (g *DebugEndpointGuard) Path() string { return g.path }

func (g *DebugEndpointGuard) Close() error {
	if g == nil || g.path == "" {
		return nil
	}
	data, err := os.ReadFile(g.path)
	if err != nil {
		return nil
	}
	var info vdpproto.VdpEndpointInfo
	if err := json.Unmarshal(data, &info); err == nil && info.Pid == g.pid {
		_ = os.Remove(g.path)
	}
	return nil
}

func WriteDebugEndpoint(home string, info vdpproto.VdpEndpointInfo) (*DebugEndpointGuard, error) {
	body, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return nil, err
	}
	body = append(body, '\n')
	if err := atomicWriteFile0600(home, DebugFile, body); err != nil {
		return nil, err
	}
	return &DebugEndpointGuard{path: DebugJSONPath(home), pid: info.Pid}, nil
}

func ReadDebugEndpoint(home string) (*vdpproto.VdpEndpointInfo, bool) {
	data, err := os.ReadFile(DebugJSONPath(home))
	if err != nil {
		return nil, false
	}
	var info vdpproto.VdpEndpointInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, false
	}
	if !IsPIDAlive(info.Pid) {
		return nil, false
	}
	return &info, true
}

func DiscoverDebugEndpointsIn(homes []string) []vdpproto.VdpEndpointInfo {
	seen := make(map[string]struct{}, len(homes))
	var found []vdpproto.VdpEndpointInfo
	for _, h := range homes {
		key := h
		if resolved, err := filepath.EvalSymlinks(h); err == nil {
			key = resolved
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		if info, ok := ReadDebugEndpoint(h); ok {
			found = append(found, *info)
		}
	}
	return found
}

func DiscoverLocalDebugEndpoints(extraHomes []string) []vdpproto.VdpEndpointInfo {
	candidates := make([]string, 0, len(extraHomes)+5)
	candidates = append(candidates, extraHomes...)
	if envHome, ok := VarPath("VIBEVALLEY_HOME"); ok {
		candidates = append(candidates, envHome)
	}
	for _, ch := range []ReleaseChannel{ReleaseChannelDev, ReleaseChannelAlpha, ReleaseChannelBeta, ReleaseChannelRelease} {
		candidates = append(candidates, HomeFor(ch))
	}
	return DiscoverDebugEndpointsIn(candidates)
}

type savedProviderConnection struct {
	Adapter *string `json:"adapter"`
	Enabled *bool   `json:"enabled"`
	Key     *string `json:"key"`
}

type savedProviders struct {
	Connections []savedProviderConnection `json:"connections"`
}

type savedSettings struct {
	Locale         *string         `json:"locale"`
	DeepSeekAPIKey *string         `json:"deepseekApiKey"`
	Providers      *savedProviders `json:"providers"`
}

// SavedLocale returns "en" when settings.json explicitly sets locale to "en", else "zh".
func SavedLocale(home string) protocol.Locale {
	data, err := os.ReadFile(filepath.Join(home, SettingsFile))
	if err != nil {
		return protocol.LocaleZh
	}
	var s savedSettings
	if err := json.Unmarshal(data, &s); err != nil {
		return protocol.LocaleZh
	}
	if s.Locale != nil && *s.Locale == "en" {
		return protocol.LocaleEn
	}
	return protocol.LocaleZh
}

// SavedDeepSeekKey returns the trimmed DeepSeek API key from settings.json if present.
func SavedDeepSeekKey(home string) (string, bool) {
	data, err := os.ReadFile(filepath.Join(home, SettingsFile))
	if err != nil {
		return "", false
	}
	var s savedSettings
	if err := json.Unmarshal(data, &s); err != nil {
		return "", false
	}
	if s.Providers != nil {
		for _, c := range s.Providers.Connections {
			enabled := c.Enabled == nil || *c.Enabled
			if c.Adapter != nil && *c.Adapter == string(protocol.ProviderConnectionAdapterDeepSeek) && enabled && c.Key != nil {
				if k := strings.TrimSpace(*c.Key); k != "" {
					return k, true
				}
			}
		}
	}
	if s.DeepSeekAPIKey != nil {
		if k := strings.TrimSpace(*s.DeepSeekAPIKey); k != "" {
			return k, true
		}
	}
	return "", false
}

var (
	computerNameOnce sync.Once
	computerNameVal  string
)

// ComputerName resolves this machine's display name (cached per process).
func ComputerName() string {
	computerNameOnce.Do(func() {
		if name, ok := VarTrimmed("VIBEVALLEY_SERVER_NAME"); ok {
			computerNameVal = name
			return
		}
		readCmd := func(bin string, args ...string) (string, bool) {
			out, err := exec.Command(bin, args...).Output()
			if err != nil {
				return "", false
			}
			s := strings.TrimSpace(string(out))
			return s, s != ""
		}
		if runtime.GOOS == "darwin" {
			if name, ok := readCmd("scutil", "--get", "ComputerName"); ok {
				computerNameVal = name
				return
			}
		}
		if name, ok := readCmd("hostname", "-s"); ok {
			computerNameVal = name
			return
		}
		if name, err := os.Hostname(); err == nil && strings.TrimSpace(name) != "" {
			computerNameVal = strings.TrimSpace(name)
			return
		}
		for _, k := range []string{"HOSTNAME", "COMPUTERNAME"} {
			if v := strings.TrimSpace(os.Getenv(k)); v != "" {
				computerNameVal = v
				return
			}
		}
		computerNameVal = "VibeValley"
	})
	return computerNameVal
}

// HomeLockError is returned by AcquireLock when the lock is held or an I/O error occurs.
type HomeLockError struct {
	AlreadyLocked bool
	Path          string
	Pid           *uint32
	Cause         error
}

func (e *HomeLockError) Error() string {
	if e.AlreadyLocked {
		if e.Pid != nil {
			return fmt.Sprintf("another VibeValley instance (pid %d) already holds %s", *e.Pid, e.Path)
		}
		return fmt.Sprintf("another VibeValley instance already holds %s", e.Path)
	}
	return fmt.Sprintf("could not lock home directory: %v", e.Cause)
}

func (e *HomeLockError) Unwrap() error { return e.Cause }

func IsAlreadyLocked(err error) bool {
	var le *HomeLockError
	return errors.As(err, &le) && le.AlreadyLocked
}
