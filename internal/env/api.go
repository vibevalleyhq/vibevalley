package env

import (
	"os"
	"vibevalley.dev/vibevalley/internal/protocol"
	vdpproto "vibevalley.dev/vibevalley/internal/protocol/vdp"
)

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

const (
	serverFile   = "server.json"
	lockFile     = "server.lock"
	debugFile    = "debug.json"
	SettingsFile = "settings.json"
)

const (
	recordsDir         = "records"
	backupDir          = "backup"
	debugBundlesDir    = "debug-bundles"
	attachmentsDir     = "attachments"
	mediaStagingDir    = "attachments/.staging/media"
	attachmentCacheDir = ".cache/storage/attachments"
	noteDir            = "note"
	noteSnapshotDir    = "note_snapshot"
	issuesDir          = "issues"
	issuesTalkDir      = "issues/talk"
	issuesReportsDir   = "issues/reports"
	agentDir           = "agent"
	agentTemplatesDir  = "agent-templates"
	skillsDir          = "skills"
	conversationsDir   = "conversations"
	evalsDir           = "evals"
	LogsDir            = "logs"
)

type HomeSubdir string

const (
	HomeSubdirRecords         HomeSubdir = recordsDir
	HomeSubdirBackup          HomeSubdir = backupDir
	HomeSubdirDebugBundles    HomeSubdir = debugBundlesDir
	HomeSubdirAttachments     HomeSubdir = attachmentsDir
	HomeSubdirMediaStaging    HomeSubdir = mediaStagingDir
	HomeSubdirAttachmentCache HomeSubdir = attachmentCacheDir
	HomeSubdirNote            HomeSubdir = noteDir
	HomeSubdirNoteSnapshot    HomeSubdir = noteSnapshotDir
	HomeSubdirIssues          HomeSubdir = issuesDir
	HomeSubdirIssuesTalk      HomeSubdir = issuesTalkDir
	HomeSubdirIssuesReports   HomeSubdir = issuesReportsDir
	HomeSubdirAgent           HomeSubdir = agentDir
	HomeSubdirAgentTemplates  HomeSubdir = agentTemplatesDir
	HomeSubdirSkills          HomeSubdir = skillsDir
	HomeSubdirConversations   HomeSubdir = conversationsDir
	HomeSubdirEvals           HomeSubdir = evalsDir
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

type ReleaseChannel string

const (
	ReleaseChannelRelease ReleaseChannel = "release"
	ReleaseChannelBeta    ReleaseChannel = "beta"
	ReleaseChannelAlpha   ReleaseChannel = "alpha"
	ReleaseChannelDev     ReleaseChannel = "dev"
)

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

type DebugEndpointGuard struct {
	path string
	pid  uint32
}

// HomeLockError is returned by AcquireLock when the lock is held or an I/O error occurs.
type HomeLockError struct {
	AlreadyLocked bool
	Path          string
	Pid           *uint32
	Cause         error
}

func FromProcess() (Env, error) {
	return fromProcessImpl()
}

func Var(name string) (string, bool) {
	return varImpl(name)
}

func VarTrimmed(name string) (string, bool) {
	return varTrimmedImpl(name)
}

func VarFlag(name string) bool {
	return varFlagImpl(name)
}

func DebugBundlesPath(home string) string {
	return debugBundlesPathImpl(home)
}

func ParseReleaseChannel(raw string) (ReleaseChannel, bool) {
	return parseReleaseChannelImpl(raw)
}

func CurrentChannel() ReleaseChannel {
	return currentChannelImpl()
}

func DefaultPort() uint16 {
	return defaultPortImpl()
}

// Home resolves $VIBEVALLEY_HOME, else $HOME/<current_channel().HomeDirName()>.
func Home() string {
	return homeImpl()
}

// WorkRootFrom resolves $VIBEVALLEY_WORK_ROOT, defaulting to ~/vibevalley-dev.
func WorkRootFrom(envWorkRoot, userHome string) string {
	return workRootFromImpl(envWorkRoot, userHome)
}

// DesktopAppSupportStateDBPathForOS returns the OS-native application-data state.db path:
// - darwin:  ~/Library/Application Support/VibeValley/state.db
// - windows: %APPDATA%\VibeValley\state.db (or <userHome>\AppData\Roaming\VibeValley\state.db)
// - linux:   $XDG_DATA_HOME/vibevalley/state.db (or ~/.local/share/vibevalley/state.db)
func DesktopAppSupportStateDBPathForOS(goos, userHome, appData, xdgDataHome string) string {
	return desktopAppSupportStateDBPathForOSImpl(goos, userHome, appData, xdgDataHome)
}

// DesktopStateDBPath returns the desktop shell state.db path for the current process and channel.
func DesktopStateDBPath() string {
	return desktopStateDBPathImpl()
}

// Announce atomically writes <home>/server.json with 0600 permissions.
func Announce(home, serverURL, token string) (*Announced, error) {
	return announceImpl(home, serverURL, token)
}

// AnnouncedInfo reads <home>/server.json while that server process is alive.
func AnnouncedInfo(home string) (*AnnouncedServer, bool) {
	return announcedInfoImpl(home)
}

func WriteDebugEndpoint(home string, info vdpproto.VdpEndpointInfo) (*DebugEndpointGuard, error) {
	return writeDebugEndpointImpl(home, info)
}

func ReadDebugEndpoint(home string) (*vdpproto.VdpEndpointInfo, bool) {
	return readDebugEndpointImpl(home)
}

func DiscoverLocalDebugEndpoints(extraHomes []string) []vdpproto.VdpEndpointInfo {
	return discoverLocalDebugEndpointsImpl(extraHomes)
}

// MCPAuthHeaderCommand returns a Pi-compatible `!command` header expression that
// resolves the local VibeValley Bearer token dynamically from $VIBEVALLEY_TOKEN
// or <homeDir>/server.json without writing plaintext secrets into mcp.json.
func MCPAuthHeaderCommand(homeDir string) string {
	return mCPAuthHeaderCommandImpl(homeDir)
}

func PlistString(xmlText, key string) (string, bool) {
	return plistStringImpl(xmlText, key)
}

func PlistVersion(xmlText string) (string, bool) {
	return plistVersionImpl(xmlText)
}

// HomeLock is an exclusive advisory file lock guard on $VIBEVALLEY_HOME/server.lock.
type HomeLock struct {
	file *os.File
}

// AcquireLock acquires an exclusive non-blocking lock on <home>/server.lock.
func AcquireLock(home string) (*HomeLock, error) {
	return acquireLock(home)
}
