package updater

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/env"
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

// ToProtocol converts UpdateSnapshot into the closed hostproto.UpdateState wire union.
func (s UpdateSnapshot) ToProtocol() hostproto.UpdateState {
	ver := s.CurrentVersion
	if ver == "" {
		ver = "0.0.0"
	}
	switch s.Phase {
	case UpdateDisabled:
		return hostproto.UpdateState{
			Tag:      hostproto.UpdateStateTagDisabled,
			Disabled: &hostproto.UpdateStateDisabled{Version: ver},
		}
	case UpdateChecking:
		return hostproto.UpdateState{
			Tag:      hostproto.UpdateStateTagChecking,
			Checking: &hostproto.UpdateStateChecking{Version: ver},
		}
	case UpdateDownloading:
		dl := &hostproto.UpdateStateDownloading{
			Version:         ver,
			Next:            s.NextVersion,
			Percent:         s.Percent,
			DownloadedBytes: uint64(max(0, s.DownloadedBytes)),
			TotalBytes:      uint64(max(0, s.TotalBytes)),
		}
		if s.SpeedBPS > 0 {
			spd := uint64(s.SpeedBPS)
			dl.SpeedBps = &spd
		}
		return hostproto.UpdateState{
			Tag:         hostproto.UpdateStateTagDownloading,
			Downloading: dl,
		}
	case UpdateVerifying:
		return hostproto.UpdateState{
			Tag:       hostproto.UpdateStateTagVerifying,
			Verifying: &hostproto.UpdateStateVerifying{Version: ver, Next: s.NextVersion},
		}
	case UpdateReady:
		notes := append([]string(nil), s.Notes...)
		if notes == nil {
			notes = []string{}
		}
		return hostproto.UpdateState{
			Tag: hostproto.UpdateStateTagReady,
			Ready: &hostproto.UpdateStateReady{
				Version: ver,
				Next:    s.NextVersion,
				Notes:   notes,
				Page:    s.Page,
			},
		}
	case UpdateInstalling:
		return hostproto.UpdateState{
			Tag:        hostproto.UpdateStateTagInstalling,
			Installing: &hostproto.UpdateStateInstalling{Version: ver, Next: s.NextVersion},
		}
	case UpdateManual:
		why := s.ManualReason
		if why == "" {
			why = hostproto.UpdateManualReadOnly
		}
		return hostproto.UpdateState{
			Tag: hostproto.UpdateStateTagManual,
			Manual: &hostproto.UpdateStateManual{
				Version: ver,
				Next:    s.NextVersion,
				Why:     why,
				Page:    s.Page,
			},
		}
	case UpdateError:
		failed := &hostproto.UpdateStateFailed{
			Version: ver,
			Why:     s.ErrorMessage,
		}
		if s.FailureKind != "" {
			k := s.FailureKind
			failed.Kind = &k
		}
		if s.Page != "" {
			p := s.Page
			failed.Page = &p
		}
		return hostproto.UpdateState{
			Tag:    hostproto.UpdateStateTagFailed,
			Failed: failed,
		}
	default:
		idle := &hostproto.UpdateStateIdle{Version: ver}
		if s.CheckedAt > 0 {
			ts := s.CheckedAt
			idle.CheckedAt = &ts
		}
		return hostproto.UpdateState{
			Tag:  hostproto.UpdateStateTagIdle,
			Idle: idle,
		}
	}
}

type stagedBundle struct {
	version    string
	page       string
	appPath    string
	bundlePath string
}

// UpdaterConfig configures an Updater instance.
type UpdaterConfig struct {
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

// NewUpdater constructs an Updater from explicit configuration and recovers any prior
// post-exit swap failure recorded in StageDir.
func NewUpdater(cfg UpdaterConfig) *Updater {
	ver := strings.TrimSpace(cfg.CurrentVersion)
	if ver == "" {
		ver = "0.0.0"
	}
	arch := strings.TrimSpace(cfg.Arch)
	if arch == "" {
		arch = CurrentUpdateArch()
	}
	stageDir := strings.TrimSpace(cfg.StageDir)
	if stageDir == "" {
		stageDir = filepath.Join(env.Home(), "updates")
	}
	feed := strings.TrimSpace(cfg.FeedURL)

	u := &Updater{
		Client:         cfg.Client,
		CurrentVersion: ver,
		BundlePath:     strings.TrimSpace(cfg.BundlePath),
		FeedURL:        feed,
		StageDir:       stageDir,
		Arch:           arch,
		AllowAdhoc:     cfg.AllowAdhoc,
		SkipCodesign:   cfg.SkipCodesign,
	}

	initial := UpdateSnapshot{
		Phase:          UpdateIdle,
		CurrentVersion: ver,
		FeedURL:        feed,
		BundlePath:     u.BundlePath,
	}
	if feed == "" {
		_ = recoverSwapFailure(stageDir, ver)
		initial.Phase = UpdateDisabled
	} else if failed := recoverSwapFailure(stageDir, ver); failed != nil {
		failed.CurrentVersion = ver
		failed.FeedURL = feed
		failed.BundlePath = u.BundlePath
		initial = *failed
	}
	u.snapshot = initial
	return u
}

// NewUpdaterFromEnv inspects the running executable's .app bundle, Info.plist, and
// VIBEVALLEY_UPDATE_FEED environment variable to build a configured Updater.
func NewUpdaterFromEnv(homeDir string) *Updater {
	exePath, _ := os.Executable()
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil && resolved != "" {
		exePath = resolved
	}
	bundlePath, packaged := BundleRootOf(exePath)

	var plistXML string
	if packaged {
		if raw, err := os.ReadFile(filepath.Join(bundlePath, "Contents", "Info.plist")); err == nil {
			plistXML = string(raw)
		}
	}

	ver := "0.0.0"
	if v, ok := env.PlistVersion(plistXML); ok && v != "" {
		ver = v
	}
	plistFeed, _ := env.PlistString(plistXML, "VibeValleyUpdateFeed")
	envFeed := strings.TrimSpace(os.Getenv("VIBEVALLEY_UPDATE_FEED"))
	feed := ResolveFeedURL(envFeed, plistFeed, packaged, ver)

	allowAdhoc := false
	if raw := strings.TrimSpace(os.Getenv("VIBEVALLEY_UPDATE_ALLOW_ADHOC")); raw != "" {
		if b, err := env.ParseBool("VIBEVALLEY_UPDATE_ALLOW_ADHOC", raw); err == nil {
			allowAdhoc = b
		}
	}

	if strings.TrimSpace(homeDir) == "" {
		homeDir = env.Home()
	}

	return NewUpdater(UpdaterConfig{
		CurrentVersion: ver,
		BundlePath:     bundlePath,
		FeedURL:        feed,
		StageDir:       filepath.Join(homeDir, "updates"),
		AllowAdhoc:     allowAdhoc,
	})
}

// HasFeed reports whether an update feed URL is configured and enabled.
func (u *Updater) HasFeed() bool {
	if u == nil {
		return false
	}
	return strings.TrimSpace(u.FeedURL) != ""
}

// Snapshot returns the current updater FSM snapshot.
func (u *Updater) Snapshot() UpdateSnapshot {
	if u == nil {
		return UpdateSnapshot{Phase: UpdateDisabled, CurrentVersion: "0.0.0"}
	}
	u.mu.RLock()
	defer u.mu.RUnlock()
	snap := u.snapshot
	if snap.Phase == "" {
		if u.HasFeed() {
			snap.Phase = UpdateIdle
		} else {
			snap.Phase = UpdateDisabled
		}
	}
	if snap.CurrentVersion == "" {
		snap.CurrentVersion = u.CurrentVersion
	}
	if snap.FeedURL == "" {
		snap.FeedURL = u.FeedURL
	}
	if snap.BundlePath == "" {
		snap.BundlePath = u.BundlePath
	}
	if len(snap.Notes) > 0 {
		snap.Notes = append([]string(nil), snap.Notes...)
	}
	return snap
}

// OnChange registers a state-change listener invoked whenever the updater FSM transitions.
func (u *Updater) OnChange(fn func(UpdateSnapshot)) {
	if u == nil || fn == nil {
		return
	}
	u.mu.Lock()
	u.listeners = append(u.listeners, fn)
	u.mu.Unlock()
}

func (u *Updater) setSnapshot(next UpdateSnapshot) UpdateSnapshot {
	if next.CurrentVersion == "" {
		next.CurrentVersion = u.CurrentVersion
	}
	if next.FeedURL == "" {
		next.FeedURL = u.FeedURL
	}
	if next.BundlePath == "" {
		next.BundlePath = u.BundlePath
	}
	if len(next.Notes) > 0 {
		next.Notes = append([]string(nil), next.Notes...)
	}
	u.mu.Lock()
	u.snapshot = next
	ls := append([]func(UpdateSnapshot){}, u.listeners...)
	u.mu.Unlock()
	for _, fn := range ls {
		fn(next)
	}
	return next
}

func isBusyPhase(p UpdatePhase) bool {
	switch p {
	case UpdateChecking, UpdateDownloading, UpdateVerifying, UpdateReady, UpdateInstalling:
		return true
	default:
		return false
	}
}

// BeginCheck atomically transitions idle/error/manual -> checking.
// Returns false if updates are disabled or an operation/ready update is already active.
func (u *Updater) BeginCheck() bool {
	if u == nil || !u.HasFeed() {
		return false
	}
	u.mu.Lock()
	if isBusyPhase(u.snapshot.Phase) {
		u.mu.Unlock()
		return false
	}
	next := UpdateSnapshot{
		Phase:          UpdateChecking,
		CurrentVersion: u.CurrentVersion,
		FeedURL:        u.FeedURL,
		BundlePath:     u.BundlePath,
	}
	u.snapshot = next
	ls := append([]func(UpdateSnapshot){}, u.listeners...)
	u.mu.Unlock()
	for _, fn := range ls {
		fn(next)
	}
	return true
}

// CheckAndStage checks the configured feed and, if a newer release is available and
// replaceable in place, downloads, verifies, unpacks, and stages the .app bundle.
func (u *Updater) CheckAndStage(ctx context.Context) (UpdateSnapshot, error) {
	if u == nil || !u.HasFeed() {
		snap := u.Snapshot()
		return snap, nil
	}
	if !u.BeginCheck() {
		return u.Snapshot(), nil
	}
	return u.RunCheck(ctx)
}

// RunCheck executes the check/download/verify pipeline assuming BeginCheck already succeeded.
func (u *Updater) RunCheck(ctx context.Context) (UpdateSnapshot, error) {
	snap, err := u.lookAndStage(ctx)
	if err != nil {
		kind := hostproto.UpdateFailureKindUnknown
		page := ""
		msg := err.Error()
		if uerr, ok := errors.AsType[*updateFailure](err); ok {
			kind = uerr.kind
			page = uerr.page
			msg = uerr.why
		}
		return u.setSnapshot(UpdateSnapshot{
			Phase:          UpdateError,
			CurrentVersion: u.CurrentVersion,
			FailureKind:    kind,
			ErrorMessage:   msg,
			Page:           page,
		}), err
	}
	return u.setSnapshot(snap), nil
}

type updateFailure struct {
	kind hostproto.UpdateFailureKind
	why  string
	page string
}

func (e *updateFailure) Error() string { return e.why }

func failUpdate(kind hostproto.UpdateFailureKind, why string) *updateFailure {
	return &updateFailure{kind: kind, why: why}
}

func withPage(err error, page string) error {
	if err == nil || page == "" {
		return err
	}
	if uerr, ok := errors.AsType[*updateFailure](err); ok && uerr.page == "" {
		uerr.page = page
	}
	return err
}

// InstallUpdate hands the staged .app bundle to a detached swap helper that waits for
// the current process to exit, atomically swaps the bundle, and optionally relaunches it.
func (u *Updater) InstallUpdate(reopen bool) error {
	if u == nil {
		return failUpdate(hostproto.UpdateFailureKindInstall, "updater unavailable")
	}
	u.mu.Lock()
	staged := u.staged
	u.staged = nil
	u.mu.Unlock()

	if staged == nil {
		return failUpdate(hostproto.UpdateFailureKindInstall, "no update is ready")
	}

	restoreOnErr := func(why string) error {
		if reopen {
			u.setSnapshot(UpdateSnapshot{
				Phase:        UpdateError,
				NextVersion:  staged.version,
				Page:         staged.page,
				FailureKind:  hostproto.UpdateFailureKindInstall,
				ErrorMessage: why,
			})
		} else {
			u.mu.Lock()
			u.staged = staged
			u.mu.Unlock()
		}
		return &updateFailure{kind: hostproto.UpdateFailureKindInstall, why: why, page: staged.page}
	}

	parent := filepath.Dir(staged.bundlePath)
	if parent == "" || parent == "." {
		return restoreOnErr("installed bundle has no parent directory")
	}
	if reopen {
		u.setSnapshot(UpdateSnapshot{
			Phase:       UpdateInstalling,
			NextVersion: staged.version,
			Page:        staged.page,
			StagedPath:  staged.appPath,
		})
	}

	pid := u.WaitPID
	if pid <= 0 {
		pid = os.Getpid()
	}
	stageDir := u.StageDir
	if stageDir == "" {
		stageDir = filepath.Join(env.Home(), "updates")
	}
	if err := launchSwapHelper(pid, parent, stageDir, staged, reopen); err != nil {
		return restoreOnErr(err.Error())
	}
	return nil
}

// HasReadyUpdate reports whether a verified update bundle is staged and ready to install.
func (u *Updater) HasReadyUpdate() bool {
	if u == nil {
		return false
	}
	u.mu.RLock()
	defer u.mu.RUnlock()
	return u.staged != nil && u.snapshot.Phase == UpdateReady
}
