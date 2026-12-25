package updater

import (
	"net/http"
	"sync"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
)

// UpdatePhase tracks the lifecycle of the pure-Go desktop self-updater.
type UpdatePhase string

const (
	UpdateDisabled    UpdatePhase = "disabled"
	UpdateIdle        UpdatePhase = "idle"
	UpdateChecking    UpdatePhase = "checking"
	UpdateDownloading UpdatePhase = "downloading"
	UpdateVerifying   UpdatePhase = "verifying"
	UpdateReady       UpdatePhase = "ready"
	UpdateInstalling  UpdatePhase = "installing"
	UpdateManual      UpdatePhase = "manual"
	UpdateError       UpdatePhase = "error"
)

// ReleaseBuild describes one architecture-specific archive entry in release.json.
type ReleaseBuild struct {
	Arch   string `json:"arch"`
	File   string `json:"file"`
	Size   int64  `json:"size"`
	SHA512 string `json:"sha512"`
}

// ReleaseManifest matches the release.json emitted by `make alpha` and release feeds.
type ReleaseManifest struct {
	Version string         `json:"version"`
	Notes   []string       `json:"notes,omitempty"`
	Page    string         `json:"page,omitempty"`
	Builds  []ReleaseBuild `json:"builds"`
}

// UpdateSnapshot reports current updater state to UI views, HostOp, and VDP.
type UpdateSnapshot struct {
	Phase           UpdatePhase                 `json:"phase"`
	CurrentVersion  string                      `json:"currentVersion"`
	FeedURL         string                      `json:"feedUrl,omitempty"`
	BundlePath      string                      `json:"bundlePath,omitempty"`
	CheckedAt       int64                       `json:"checkedAt,omitempty"`
	NextVersion     string                      `json:"nextVersion,omitempty"`
	Notes           []string                    `json:"notes,omitempty"`
	Page            string                      `json:"page,omitempty"`
	Percent         uint8                       `json:"percent,omitempty"`
	DownloadedBytes int64                       `json:"downloadedBytes,omitempty"`
	TotalBytes      int64                       `json:"totalBytes,omitempty"`
	SpeedBPS        int64                       `json:"speedBps,omitempty"`
	StagedPath      string                      `json:"stagedPath,omitempty"`
	ManualReason    hostproto.UpdateManual      `json:"manualReason,omitempty"`
	FailureKind     hostproto.UpdateFailureKind `json:"failureKind,omitempty"`
	ErrorMessage    string                      `json:"errorMessage,omitempty"`
}

// Config configures an Updater instance.
type Config struct {
	Client         *http.Client
	CurrentVersion string
	BundlePath     string
	FeedURL        string
	StageDir       string
	Arch           string
	AllowAdhoc     bool
	SkipCodesign   bool // test-only hook when testing without real macOS codesign
}

// Updater checks local file:// or HTTP(S) release.json feeds, downloads with HTTP Range
// resume, verifies SHA-512 / zip structure / Info.plist / codesign, stages the unpacked
// .app bundle, and coordinates atomic post-exit swap + relaunch.
type Updater struct {
	Client         *http.Client
	CurrentVersion string
	BundlePath     string
	FeedURL        string
	StageDir       string
	Arch           string
	AllowAdhoc     bool
	SkipCodesign   bool

	// WaitPID overrides os.Getpid() when launching swap.sh in unit tests.
	WaitPID int

	mu        sync.RWMutex
	snapshot  UpdateSnapshot
	staged    *stagedBundle
	listeners []func(UpdateSnapshot)
}

// AtomicReplace atomically swaps a file or macOS `.app` bundle directory at targetPath
// with stagedPath while keeping a rollback backup at targetPath+".prev".
// If promoting stagedPath fails, the previous bundle/binary is automatically restored.
func AtomicReplace(targetPath, stagedPath string) (backupPath string, err error) {
	return atomicReplaceImpl(targetPath, stagedPath)
}

// NewUpdater constructs an Updater from explicit configuration and recovers any prior
// post-exit swap failure recorded in StageDir.
func NewUpdater(cfg Config) *Updater {
	return newUpdaterImpl(cfg)
}

// NewUpdaterFromEnv inspects the running executable's .app bundle, Info.plist, and
// VIBEVALLEY_UPDATE_FEED environment variable to build a configured Updater.
func NewUpdaterFromEnv(homeDir string) *Updater {
	return newUpdaterFromEnvImpl(homeDir)
}

// CurrentUpdateArch returns the normalized architecture tag used in release manifests.
func CurrentUpdateArch() string {
	return currentUpdateArchImpl()
}

// ExtractLoginPath extracts the shell PATH wrapped between __VV_PATH__ and __VV_END__.
func ExtractLoginPath(output string) (string, bool) {
	return extractLoginPathImpl(output)
}

// MergePathEntries merges existing PATH entries with login-shell PATH entries without duplicates,
// keeping unique existing entries first, then login entries.
func MergePathEntries(existing, login string) string {
	return mergePathEntriesImpl(existing, login)
}
