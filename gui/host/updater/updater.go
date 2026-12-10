package updater

import (
	"archive/zip"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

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

const (
	maxManifestBytes = 1 << 20 // 1 MiB
	swapFailedFile   = "swap-failed.txt"
	swapScriptName   = "swap.sh"
)

// ChannelBundleNames lists the known VibeValley macOS .app bundle directory names.
var ChannelBundleNames = []string{
	"VibeValley.app",
	"VibeValley-Alpha.app",
	"VibeValley-Beta.app",
	"VibeValley-Dev.app",
}

// ChannelBundleIDs lists the known VibeValley macOS CFBundleIdentifier values.
var ChannelBundleIDs = []string{
	"dev.vibevalley.app",
	"dev.vibevalley.app.alpha",
	"dev.vibevalley.app.beta",
	"dev.vibevalley.app.dev",
}

// swapScript runs in a detached process group after the app exits, replacing the
// running .app bundle atomically with rollback on failure and optional relaunch.
const swapScript = `#!/bin/sh
pid="$1"; current="$2"; next="$3"; old="$4"; reopen="$5"; state_dir="$6"; target_version="$7"; page="$8"
fail_file=""
if [ -n "$state_dir" ]; then
  /bin/mkdir -p "$state_dir" 2>/dev/null || true
  fail_file="$state_dir/swap-failed.txt"
  exec >>"$state_dir/swap.log" 2>&1
fi
fail() {
  reason="$1"
  printf 'swap failed (%s): %s\n' "${target_version:-unknown}" "$reason" >&2
  if [ -n "$fail_file" ]; then
    tmp_fail="$fail_file.tmp.$$"
    if printf '%s\n%s\n%s\n' "$target_version" "$reason" "$page" >"$tmp_fail" 2>/dev/null; then
      /bin/mv -f "$tmp_fail" "$fail_file" 2>/dev/null || /bin/rm -f "$tmp_fail" 2>/dev/null || true
    fi
  fi
  exit 1
}
while kill -0 "$pid" 2>/dev/null; do sleep 0.2; done
[ -d "$next" ] || fail "staged bundle is missing"
[ ! -e "$old" ] || fail "previous backup bundle already exists"
mv "$current" "$old" || fail "could not move current app aside"
if ! mv "$next" "$current"; then
  mv "$old" "$current" || true
  fail "could not move updated app into place"
fi
/bin/rm -rf "$old" >/dev/null 2>&1 || true
if [ -n "$fail_file" ]; then /bin/rm -f "$fail_file" >/dev/null 2>&1 || true; fi
if [ "$reopen" = 1 ]; then open "$current"; fi
`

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

func (u *Updater) lookAndStage(ctx context.Context) (UpdateSnapshot, error) {
	manifest, notFound, err := u.CheckRelease(ctx, u.FeedURL)
	if err != nil {
		return UpdateSnapshot{}, err
	}
	if notFound {
		return UpdateSnapshot{
			Phase:     UpdateIdle,
			CheckedAt: time.Now().UnixMilli(),
		}, nil
	}
	if !IsValidReleaseVersion(manifest.Version) {
		return UpdateSnapshot{}, withPage(failUpdate(hostproto.UpdateFailureKindIntegrity, "release.json: invalid version"), manifest.Page)
	}
	if !IsNewerVersion(manifest.Version, u.CurrentVersion) {
		return UpdateSnapshot{
			Phase:     UpdateIdle,
			CheckedAt: time.Now().UnixMilli(),
		}, nil
	}

	manualSnap := func(why hostproto.UpdateManual) UpdateSnapshot {
		return UpdateSnapshot{
			Phase:        UpdateManual,
			NextVersion:  manifest.Version,
			Notes:        manifest.Notes,
			Page:         manifest.Page,
			ManualReason: why,
		}
	}

	arch := u.Arch
	if arch == "" {
		arch = CurrentUpdateArch()
	}
	build, ok := FindBuildForArch(manifest.Builds, arch)
	if !ok {
		return manualSnap(hostproto.UpdateManualNoBuild), nil
	}

	if u.BundlePath == "" {
		return manualSnap(hostproto.UpdateManualReadOnly), nil
	}
	canWrite := dirWritable(u.BundlePath) && dirWritable(filepath.Dir(u.BundlePath))
	if why, bad := CheckBundlePlacement(u.BundlePath, canWrite); bad {
		return manualSnap(why), nil
	}

	archiveURL, err := ResolveSiblingURL(u.FeedURL, build.File)
	if err != nil {
		return UpdateSnapshot{}, withPage(failUpdate(hostproto.UpdateFailureKindIntegrity, err.Error()), manifest.Page)
	}

	stageDir := u.StageDir
	if stageDir == "" {
		stageDir = filepath.Join(env.Home(), "updates")
	}
	versionDir := filepath.Join(stageDir, manifest.Version)

	stagedAppPath, err := u.stageAppArchive(ctx, archiveURL, *build, manifest.Version, versionDir, func(done, total, speed int64, pct uint8) {
		u.setSnapshot(UpdateSnapshot{
			Phase:           UpdateDownloading,
			NextVersion:     manifest.Version,
			Notes:           manifest.Notes,
			Page:            manifest.Page,
			Percent:         pct,
			DownloadedBytes: done,
			TotalBytes:      total,
			SpeedBPS:        speed,
		})
	}, func() {
		u.setSnapshot(UpdateSnapshot{
			Phase:       UpdateVerifying,
			NextVersion: manifest.Version,
			Notes:       manifest.Notes,
			Page:        manifest.Page,
		})
	})
	if err != nil {
		return UpdateSnapshot{}, withPage(err, manifest.Page)
	}

	cleanupOldVersionDirs(stageDir, manifest.Version)
	cleanupStaleBundleLeftovers(u.BundlePath)

	u.mu.Lock()
	u.staged = &stagedBundle{
		version:    manifest.Version,
		page:       manifest.Page,
		appPath:    stagedAppPath,
		bundlePath: u.BundlePath,
	}
	u.mu.Unlock()

	return UpdateSnapshot{
		Phase:           UpdateReady,
		NextVersion:     manifest.Version,
		Notes:           manifest.Notes,
		Page:            manifest.Page,
		Percent:         100,
		DownloadedBytes: build.Size,
		TotalBytes:      build.Size,
		StagedPath:      stagedAppPath,
	}, nil
}

// CheckRelease fetches and decodes a release.json manifest from a file:// or HTTP(S) URL.
// Returns notFound=true when the manifest does not yet exist (404 / ENOENT).
func (u *Updater) CheckRelease(ctx context.Context, manifestURL string) (*ReleaseManifest, bool, error) {
	body, notFound, err := u.readManifestBytes(ctx, manifestURL)
	if err != nil || notFound {
		return nil, notFound, err
	}
	var m ReleaseManifest
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, false, failUpdate(hostproto.UpdateFailureKindIntegrity, fmt.Sprintf("release.json: %v", err))
	}
	if strings.TrimSpace(m.Version) == "" {
		return nil, false, failUpdate(hostproto.UpdateFailureKindIntegrity, "release.json: missing version")
	}
	return &m, false, nil
}

func (u *Updater) readManifestBytes(ctx context.Context, rawURL string) ([]byte, bool, error) {
	if strings.HasPrefix(rawURL, "file://") {
		p, err := LocalFilePathFromURL(rawURL)
		if err != nil {
			return nil, false, err
		}
		st, err := os.Stat(p)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, true, nil
			}
			return nil, false, failUpdate(hostproto.UpdateFailureKindPermission, fmt.Sprintf("read release.json: %v", err))
		}
		if st.Size() > maxManifestBytes {
			return nil, false, failUpdate(hostproto.UpdateFailureKindIntegrity, fmt.Sprintf("release.json exceeds %d byte limit", maxManifestBytes))
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, false, failUpdate(hostproto.UpdateFailureKindPermission, fmt.Sprintf("read release.json: %v", err))
		}
		return data, false, nil
	}

	if err := validateRemoteURL(rawURL); err != nil {
		return nil, false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, false, failUpdate(hostproto.UpdateFailureKindNetwork, fmt.Sprintf("build manifest request: %v", err))
	}
	resp, err := u.httpClient().Do(req)
	if err != nil {
		return nil, false, failUpdate(hostproto.UpdateFailureKindNetwork, fmt.Sprintf("fetch release.json: %v", err))
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusNotFound:
		return nil, true, nil
	case http.StatusForbidden, http.StatusTooManyRequests:
		return nil, false, failUpdate(hostproto.UpdateFailureKindRateLimit, fmt.Sprintf("release.json HTTP %d", resp.StatusCode))
	case http.StatusOK:
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxManifestBytes+1))
		if err != nil {
			return nil, false, failUpdate(hostproto.UpdateFailureKindNetwork, fmt.Sprintf("read release.json: %v", err))
		}
		if len(data) > maxManifestBytes {
			return nil, false, failUpdate(hostproto.UpdateFailureKindIntegrity, fmt.Sprintf("release.json exceeds %d byte limit", maxManifestBytes))
		}
		return data, false, nil
	default:
		return nil, false, failUpdate(hostproto.UpdateFailureKindNetwork, fmt.Sprintf("release.json HTTP %d", resp.StatusCode))
	}
}

func (u *Updater) stageAppArchive(
	ctx context.Context,
	archiveURL string,
	build ReleaseBuild,
	version string,
	versionDir string,
	onProgress func(done, total, speed int64, pct uint8),
	onVerifying func(),
) (string, error) {
	if build.Size <= 0 || strings.TrimSpace(build.SHA512) == "" {
		return "", failUpdate(hostproto.UpdateFailureKindIntegrity, fmt.Sprintf("%s: incomplete build metadata", build.File))
	}

	var runningSig string
	if !u.SkipCodesign && runtime.GOOS == "darwin" {
		var err error
		runningSig, err = verifyCodesign(ctx, u.BundlePath)
		if err != nil {
			return "", failUpdate(hostproto.UpdateFailureKindSignature, fmt.Sprintf("running app signature: %v", err))
		}
	}
	runningPlist, _ := os.ReadFile(filepath.Join(u.BundlePath, "Contents", "Info.plist"))
	runningBundleID, _ := env.PlistString(string(runningPlist), "CFBundleIdentifier")

	if err := os.MkdirAll(versionDir, 0o700); err != nil {
		return "", failUpdate(hostproto.UpdateFailureKindPermission, fmt.Sprintf("create stage dir: %v", err))
	}
	zipPath := filepath.Join(versionDir, "update.zip")
	partPath := zipPath + ".part"

	needDownload := true
	if st, err := os.Stat(zipPath); err == nil && !st.IsDir() && st.Size() == build.Size {
		if verifyDownloadedArchive(zipPath, build.Size, build.SHA512, build.File) == nil {
			needDownload = false
		} else {
			_ = os.Remove(zipPath)
		}
	} else if err == nil {
		_ = os.Remove(zipPath)
	}

	if needDownload {
		if err := u.downloadArchive(ctx, archiveURL, partPath, zipPath, build.Size, onProgress); err != nil {
			return "", err
		}
	}

	if onVerifying != nil {
		onVerifying()
	}

	if err := verifyDownloadedArchive(zipPath, build.Size, build.SHA512, build.File); err != nil {
		_ = os.Remove(zipPath)
		_ = os.Remove(partPath)
		return "", err
	}

	clearUnpackedApps(versionDir)

	if err := extractZipBundle(ctx, zipPath, versionDir); err != nil {
		return "", failUpdate(hostproto.UpdateFailureKindPermission, fmt.Sprintf("%s: extract failed: %v", build.File, err))
	}
	_ = os.Remove(zipPath)

	appPath, err := findUnpackedApp(versionDir, u.BundlePath)
	if err != nil {
		return "", err
	}

	nextPlistBytes, err := os.ReadFile(filepath.Join(appPath, "Contents", "Info.plist"))
	if err != nil {
		return "", failUpdate(hostproto.UpdateFailureKindIntegrity, fmt.Sprintf("%s: missing Info.plist", build.File))
	}
	nextPlist := string(nextPlistBytes)
	gotVersion, _ := env.PlistVersion(nextPlist)
	if gotVersion != version {
		return "", failUpdate(hostproto.UpdateFailureKindIntegrity, fmt.Sprintf("%s: expected VibeValley %s, got %q", build.File, version, gotVersion))
	}
	nextBundleID, _ := env.PlistString(nextPlist, "CFBundleIdentifier")
	if !ValidUpdateBundleID(runningBundleID, nextBundleID) {
		if runningBundleID != "" && IsChannelBundleID(nextBundleID) {
			return "", failUpdate(hostproto.UpdateFailureKindSignature, fmt.Sprintf("%s: bundle identifier %s does not match running app %s", build.File, nextBundleID, runningBundleID))
		}
		return "", failUpdate(hostproto.UpdateFailureKindSignature, fmt.Sprintf("%s: not a VibeValley app bundle", build.File))
	}

	if !u.SkipCodesign && runtime.GOOS == "darwin" {
		nextSig, err := verifyCodesign(ctx, appPath)
		if err != nil {
			return "", failUpdate(hostproto.UpdateFailureKindSignature, fmt.Sprintf("%s: signature invalid: %v", build.File, err))
		}
		allowAdhoc := u.AllowAdhoc || strings.HasPrefix(archiveURL, "file://") || isLoopbackHTTPURL(archiveURL)
		if !SameSigner(TeamIDFromCodesign(runningSig), TeamIDFromCodesign(nextSig), allowAdhoc) {
			return "", failUpdate(hostproto.UpdateFailureKindSignature, fmt.Sprintf("%s: not signed by the team that signed this app", build.File))
		}
	}

	return appPath, nil
}

func (u *Updater) downloadArchive(
	ctx context.Context,
	archiveURL, partPath, finalPath string,
	expectedSize int64,
	onProgress func(done, total, speed int64, pct uint8),
) error {
	if strings.HasPrefix(archiveURL, "file://") {
		srcPath, err := LocalFilePathFromURL(archiveURL)
		if err != nil {
			return err
		}
		return copyLocalFile(ctx, srcPath, partPath, finalPath, expectedSize, onProgress)
	}
	if err := validateRemoteURL(archiveURL); err != nil {
		return err
	}

	var existingSize int64
	if st, err := os.Stat(partPath); err == nil && !st.IsDir() {
		if st.Size() == expectedSize {
			if onProgress != nil {
				onProgress(expectedSize, expectedSize, 0, 100)
			}
			if err := os.Rename(partPath, finalPath); err != nil {
				return failUpdate(hostproto.UpdateFailureKindPermission, fmt.Sprintf("finalize staged archive: %v", err))
			}
			return nil
		}
		if st.Size() > expectedSize {
			_ = os.Remove(partPath)
		} else {
			existingSize = st.Size()
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, archiveURL, nil)
	if err != nil {
		return failUpdate(hostproto.UpdateFailureKindNetwork, fmt.Sprintf("build download request: %v", err))
	}
	if existingSize > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", existingSize))
	}
	resp, err := u.httpClient().Do(req)
	if err != nil {
		return failUpdate(hostproto.UpdateFailureKindNetwork, fmt.Sprintf("download request: %v", err))
	}
	defer resp.Body.Close()

	var f *os.File
	switch resp.StatusCode {
	case http.StatusPartialContent:
		if existingSize == 0 {
			return failUpdate(hostproto.UpdateFailureKindIntegrity, "unexpected HTTP 206 without range")
		}
		if resp.ContentLength > 0 && existingSize+resp.ContentLength > expectedSize {
			_ = os.Remove(partPath)
			return failUpdate(hostproto.UpdateFailureKindIntegrity, fmt.Sprintf("download exceeds expected %d bytes", expectedSize))
		}
		f, err = os.OpenFile(partPath, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	case http.StatusOK:
		if resp.ContentLength > 0 && resp.ContentLength > expectedSize {
			_ = os.Remove(partPath)
			return failUpdate(hostproto.UpdateFailureKindIntegrity, fmt.Sprintf("download exceeds expected %d bytes", expectedSize))
		}
		existingSize = 0
		f, err = os.OpenFile(partPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	case http.StatusForbidden, http.StatusTooManyRequests:
		return failUpdate(hostproto.UpdateFailureKindRateLimit, fmt.Sprintf("download HTTP %d", resp.StatusCode))
	default:
		return failUpdate(hostproto.UpdateFailureKindNetwork, fmt.Sprintf("download HTTP %d", resp.StatusCode))
	}
	if err != nil {
		return failUpdate(hostproto.UpdateFailureKindPermission, fmt.Sprintf("open part file: %v", err))
	}

	if err := streamBounded(ctx, resp.Body, f, partPath, existingSize, expectedSize, onProgress); err != nil {
		return err
	}
	if err := os.Rename(partPath, finalPath); err != nil {
		return failUpdate(hostproto.UpdateFailureKindPermission, fmt.Sprintf("finalize staged archive: %v", err))
	}
	return nil
}

func copyLocalFile(
	ctx context.Context,
	srcPath, partPath, finalPath string,
	expectedSize int64,
	onProgress func(done, total, speed int64, pct uint8),
) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return failUpdate(hostproto.UpdateFailureKindNetwork, fmt.Sprintf("open local archive: %v", err))
	}
	defer src.Close()
	if st, err := src.Stat(); err == nil && st.Size() > expectedSize {
		return failUpdate(hostproto.UpdateFailureKindIntegrity, fmt.Sprintf("local archive exceeds expected %d bytes", expectedSize))
	}
	dst, err := os.OpenFile(partPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return failUpdate(hostproto.UpdateFailureKindPermission, fmt.Sprintf("open stage file: %v", err))
	}
	if err := streamBounded(ctx, src, dst, partPath, 0, expectedSize, onProgress); err != nil {
		return err
	}
	if err := os.Rename(partPath, finalPath); err != nil {
		return failUpdate(hostproto.UpdateFailureKindPermission, fmt.Sprintf("finalize staged archive: %v", err))
	}
	return nil
}

func streamBounded(
	ctx context.Context,
	r io.Reader,
	w *os.File,
	partPath string,
	startBytes, expectedSize int64,
	onProgress func(done, total, speed int64, pct uint8),
) error {
	downloaded := startBytes
	var sessionBytes int64
	started := time.Now()
	lastEmit := started
	lastPct := percentOf(downloaded, expectedSize)
	if onProgress != nil {
		onProgress(downloaded, expectedSize, 0, lastPct)
	}

	buf := make([]byte, 64*1024)
	for {
		if err := ctx.Err(); err != nil {
			_ = w.Close()
			return failUpdate(hostproto.UpdateFailureKindNetwork, err.Error())
		}
		n, readErr := r.Read(buf)
		if n > 0 {
			downloaded += int64(n)
			sessionBytes += int64(n)
			if downloaded > expectedSize {
				_ = w.Close()
				_ = os.Remove(partPath)
				return failUpdate(hostproto.UpdateFailureKindIntegrity, fmt.Sprintf("download exceeded expected %d bytes", expectedSize))
			}
			if _, werr := w.Write(buf[:n]); werr != nil {
				_ = w.Close()
				return failUpdate(hostproto.UpdateFailureKindPermission, fmt.Sprintf("write archive: %v", werr))
			}
			pct := percentOf(downloaded, expectedSize)
			if onProgress != nil && (pct != lastPct || time.Since(lastEmit) >= 150*time.Millisecond) {
				lastPct = pct
				lastEmit = time.Now()
				onProgress(downloaded, expectedSize, computeSpeedBPS(sessionBytes, time.Since(started)), pct)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = w.Close()
			return failUpdate(hostproto.UpdateFailureKindNetwork, fmt.Sprintf("stream archive: %v", readErr))
		}
	}
	if err := w.Sync(); err != nil {
		_ = w.Close()
		return failUpdate(hostproto.UpdateFailureKindPermission, fmt.Sprintf("sync archive: %v", err))
	}
	if err := w.Close(); err != nil {
		return failUpdate(hostproto.UpdateFailureKindPermission, fmt.Sprintf("close archive: %v", err))
	}
	if downloaded < expectedSize {
		return failUpdate(hostproto.UpdateFailureKindNetwork, fmt.Sprintf("download ended early (%d/%d bytes)", downloaded, expectedSize))
	}
	if onProgress != nil {
		onProgress(downloaded, expectedSize, computeSpeedBPS(sessionBytes, time.Since(started)), 100)
	}
	return nil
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
	nextPath := filepath.Join(parent, fmt.Sprintf(".VibeValley-update-%d.app", pid))
	oldPath := filepath.Join(parent, fmt.Sprintf(".VibeValley-previous-%d.app", pid))
	_ = os.RemoveAll(nextPath)
	_ = os.RemoveAll(oldPath)

	if err := placeNextBundle(staged.appPath, nextPath); err != nil {
		_ = os.RemoveAll(nextPath)
		return restoreOnErr(fmt.Sprintf("stage next bundle beside target: %v", err))
	}

	stageDir := u.StageDir
	if stageDir == "" {
		stageDir = filepath.Join(env.Home(), "updates")
	}
	if err := os.MkdirAll(stageDir, 0o700); err != nil {
		_ = os.RemoveAll(nextPath)
		return restoreOnErr(fmt.Sprintf("prepare swap dir: %v", err))
	}
	scriptPath := filepath.Join(stageDir, swapScriptName)
	if err := os.WriteFile(scriptPath, []byte(swapScript), 0o700); err != nil {
		_ = os.RemoveAll(nextPath)
		return restoreOnErr(fmt.Sprintf("write swap script: %v", err))
	}

	reopenFlag := "0"
	if reopen {
		reopenFlag = "1"
	}
	cmd := exec.Command(
		"/bin/sh",
		scriptPath,
		strconv.Itoa(pid),
		staged.bundlePath,
		nextPath,
		oldPath,
		reopenFlag,
		stageDir,
		staged.version,
		staged.page,
	)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	detachProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(nextPath)
		return restoreOnErr(fmt.Sprintf("launch swap helper: %v", err))
	}
	_ = cmd.Process.Release()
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

func placeNextBundle(stagedApp, nextPath string) error {
	if err := os.Rename(stagedApp, nextPath); err == nil {
		return nil
	}
	if runtime.GOOS == "darwin" {
		if _, err := os.Stat("/usr/bin/ditto"); err == nil {
			out, err := exec.Command("/usr/bin/ditto", stagedApp, nextPath).CombinedOutput()
			if err != nil {
				return fmt.Errorf("ditto: %v (%s)", err, strings.TrimSpace(string(out)))
			}
			_ = os.RemoveAll(stagedApp)
			return nil
		}
	}
	if err := copyDirRecursive(stagedApp, nextPath); err != nil {
		return err
	}
	_ = os.RemoveAll(stagedApp)
	return nil
}

func copyDirRecursive(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm())
		}
		if info.Mode()&os.ModeSymlink != 0 {
			linkTarget, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(linkTarget, target)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			_ = out.Close()
			return err
		}
		return out.Close()
	})
}

func verifyDownloadedArchive(zipPath string, expectedSize int64, expectedSHA512, fileName string) error {
	st, err := os.Stat(zipPath)
	if err != nil {
		return failUpdate(hostproto.UpdateFailureKindIntegrity, fmt.Sprintf("%s: %v", fileName, err))
	}
	if st.Size() != expectedSize {
		return failUpdate(hostproto.UpdateFailureKindIntegrity, fmt.Sprintf("%s: size mismatch (got %d, want %d)", fileName, st.Size(), expectedSize))
	}
	if err := VerifyFileSHA512(zipPath, expectedSHA512); err != nil {
		return failUpdate(hostproto.UpdateFailureKindIntegrity, fmt.Sprintf("%s: %v", fileName, err))
	}
	return inspectZipArchive(zipPath)
}

func inspectZipArchive(zipPath string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return failUpdate(hostproto.UpdateFailureKindIntegrity, fmt.Sprintf("zip: %v", err))
	}
	defer r.Close()

	var rootApp string
	for _, f := range r.File {
		if f.Mode()&os.ModeSymlink != 0 {
			return failUpdate(hostproto.UpdateFailureKindIntegrity, "update archive contains symbolic links")
		}
		name := f.Name
		if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") || strings.Contains(name, "\x00") {
			return failUpdate(hostproto.UpdateFailureKindIntegrity, "update archive contains unsafe path")
		}
		parts := strings.Split(name, "/")
		if slices.Contains(parts, "..") {
			return failUpdate(hostproto.UpdateFailureKindIntegrity, "update archive contains path traversal")
		}
		top := parts[0]
		if top == "__MACOSX" {
			continue
		}
		if !strings.HasSuffix(top, ".app") {
			return failUpdate(hostproto.UpdateFailureKindIntegrity, "update archive contains paths outside its .app bundle")
		}
		if rootApp == "" {
			rootApp = top
		} else if rootApp != top {
			return failUpdate(hostproto.UpdateFailureKindIntegrity, "update archive contains multiple top-level bundles")
		}
	}
	if rootApp == "" {
		return failUpdate(hostproto.UpdateFailureKindIntegrity, "update archive contains no .app bundle")
	}
	return nil
}

func extractZipBundle(ctx context.Context, zipPath, destDir string) error {
	if runtime.GOOS == "darwin" {
		if _, err := os.Stat("/usr/bin/ditto"); err == nil {
			out, err := exec.CommandContext(ctx, "/usr/bin/ditto", "-x", "-k", zipPath, destDir).CombinedOutput()
			if err != nil {
				return fmt.Errorf("ditto: %v (%s)", err, strings.TrimSpace(string(out)))
			}
			return nil
		}
	}
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer r.Close()
	for _, f := range r.File {
		if strings.HasPrefix(f.Name, "__MACOSX/") || f.Name == "__MACOSX" {
			continue
		}
		target := filepath.Join(destDir, filepath.FromSlash(f.Name))
		if !strings.HasPrefix(filepath.Clean(target)+string(os.PathSeparator), filepath.Clean(destDir)+string(os.PathSeparator)) {
			return errors.New("zip path escapes destination")
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, f.Mode().Perm()|0o700); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		perm := f.Mode().Perm()
		if perm == 0 {
			perm = 0o644
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		closeErr := out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

func findUnpackedApp(dir, runningBundle string) (string, error) {
	if runningBundle != "" {
		expected := filepath.Join(dir, filepath.Base(runningBundle))
		if st, err := os.Stat(expected); err == nil && st.IsDir() {
			return expected, nil
		}
	}
	for _, name := range ChannelBundleNames {
		cand := filepath.Join(dir, name)
		if st, err := os.Stat(cand); err == nil && st.IsDir() {
			return cand, nil
		}
	}
	return "", failUpdate(hostproto.UpdateFailureKindIntegrity, "update archive contains no VibeValley app bundle")
}

func clearUnpackedApps(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasSuffix(name, ".app") || name == "__MACOSX" {
			_ = os.RemoveAll(filepath.Join(dir, name))
		}
	}
}

func verifyCodesign(ctx context.Context, appPath string) (string, error) {
	verifyCmd := exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--deep", "--strict", appPath)
	if out, err := verifyCmd.CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(msg)
	}
	infoCmd := exec.CommandContext(ctx, "/usr/bin/codesign", "-dv", "--verbose=2", appPath)
	out, err := infoCmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("codesign info: %v", err)
	}
	return string(out), nil
}

func recoverSwapFailure(stageDir, currentVersion string) *UpdateSnapshot {
	marker := filepath.Join(stageDir, swapFailedFile)
	raw, err := os.ReadFile(marker)
	if err != nil {
		return nil
	}
	_ = os.Remove(marker)
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) == 0 {
		return nil
	}
	target := strings.TrimSpace(lines[0])
	if target == "" || target == currentVersion {
		return nil
	}
	reason := "could not replace the application bundle"
	if len(lines) > 1 && strings.TrimSpace(lines[1]) != "" {
		reason = strings.TrimSpace(lines[1])
	}
	page := ""
	if len(lines) > 2 {
		page = strings.TrimSpace(lines[2])
	}
	return &UpdateSnapshot{
		Phase:        UpdateError,
		NextVersion:  target,
		Page:         page,
		FailureKind:  hostproto.UpdateFailureKindInstall,
		ErrorMessage: fmt.Sprintf("Failed to install %s: %s", target, reason),
	}
}

func cleanupOldVersionDirs(stageDir, keepVersion string) {
	entries, err := os.ReadDir(stageDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if name != keepVersion && IsValidReleaseVersion(name) {
			_ = os.RemoveAll(filepath.Join(stageDir, name))
		}
	}
}

func cleanupStaleBundleLeftovers(bundlePath string) {
	parent := filepath.Dir(bundlePath)
	entries, err := os.ReadDir(parent)
	if err != nil {
		return
	}
	ownPID := os.Getpid()
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, ok := leftoverBundlePID(e.Name())
		if !ok || pid == ownPID {
			continue
		}
		if processMissing(pid) {
			_ = os.RemoveAll(filepath.Join(parent, e.Name()))
		}
	}
}

func leftoverBundlePID(name string) (int, bool) {
	var rest string
	switch {
	case strings.HasPrefix(name, ".VibeValley-update-"):
		rest = strings.TrimPrefix(name, ".VibeValley-update-")
	case strings.HasPrefix(name, ".VibeValley-previous-"):
		rest = strings.TrimPrefix(name, ".VibeValley-previous-")
	default:
		return 0, false
	}
	digits, ok := strings.CutSuffix(rest, ".app")
	if !ok || digits == "" {
		return 0, false
	}
	pid, err := strconv.Atoi(digits)
	if err != nil || pid <= 0 {
		return 0, false
	}
	return pid, true
}

func dirWritable(dir string) bool {
	probe := filepath.Join(dir, fmt.Sprintf(".vibevalley-update-probe-%d-%d", os.Getpid(), time.Now().UnixNano()))
	f, err := os.OpenFile(probe, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return false
	}
	_ = f.Close()
	_ = os.Remove(probe)
	return true
}

// BundleRootOf returns the enclosing .app bundle directory if exePath lives inside one.
func BundleRootOf(exePath string) (string, bool) {
	const marker = ".app/Contents/MacOS/"
	norm := filepath.ToSlash(exePath)
	idx := strings.LastIndex(norm, marker)
	if idx < 0 {
		return "", false
	}
	return filepath.FromSlash(norm[:idx+len(".app")]), true
}

// ResolveFeedURL determines the active update feed URL from env override and Info.plist.
// GitHub Release auto-discovery is intentionally omitted; feeds must be explicitly configured
// via VIBEVALLEY_UPDATE_FEED or Info.plist VibeValleyUpdateFeed.
func ResolveFeedURL(envFeed, plistFeed string, packaged bool, version string) string {
	asked := strings.TrimSpace(envFeed)
	if strings.EqualFold(asked, "off") {
		return ""
	}
	if asked != "" {
		return asked
	}
	if !packaged || version == "" || version == "0.0.0" {
		return ""
	}
	pf := strings.TrimSpace(plistFeed)
	if pf == "" {
		return ""
	}
	stage := ReleaseStageOf(version)
	if stage == "alpha" && strings.HasPrefix(pf, "file://") {
		return pf
	}
	if isValidHTTPSURL(pf) || isLoopbackHTTPURL(pf) {
		return pf
	}
	return ""
}

type parsedSemver struct {
	major int
	minor int
	patch int
	stage string // "" (stable), "beta", "alpha"
	pre   int
}

func parseReleaseSemver(raw string) (parsedSemver, bool) {
	v := strings.TrimSpace(raw)
	if v == "" || strings.Contains(v, "+") {
		return parsedSemver{}, false
	}
	core, pre, hasPre := strings.Cut(v, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return parsedSemver{}, false
	}
	major, err1 := parseStrictUint(parts[0])
	minor, err2 := parseStrictUint(parts[1])
	patch, err3 := parseStrictUint(parts[2])
	if err1 != nil || err2 != nil || err3 != nil {
		return parsedSemver{}, false
	}
	out := parsedSemver{major: major, minor: minor, patch: patch}
	if hasPre {
		tag, numStr, ok := strings.Cut(pre, ".")
		if !ok || (tag != "alpha" && tag != "beta") {
			return parsedSemver{}, false
		}
		num, err := parseStrictUint(numStr)
		if err != nil {
			return parsedSemver{}, false
		}
		out.stage = tag
		out.pre = num
	}
	return out, true
}

func parseStrictUint(s string) (int, error) {
	if s == "" {
		return 0, errors.New("empty")
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return 0, errors.New("non-digit")
		}
	}
	return strconv.Atoi(s)
}

func stageRank(stage string) int {
	switch stage {
	case "alpha":
		return 1
	case "beta":
		return 2
	case "":
		return 3
	default:
		return 0
	}
}

// IsValidReleaseVersion reports whether v matches major.minor.patch[-alpha.N|-beta.N].
func IsValidReleaseVersion(v string) bool {
	_, ok := parseReleaseSemver(v)
	return ok
}

// ReleaseStageOf returns "stable", "beta", "alpha", or "" if v is not a valid release version.
func ReleaseStageOf(v string) string {
	p, ok := parseReleaseSemver(v)
	if !ok {
		return ""
	}
	if p.stage == "" {
		return "stable"
	}
	return p.stage
}

// IsNewerVersion reports whether candidate is strictly newer than current using SemVer order.
func IsNewerVersion(candidate, current string) bool {
	a, okA := parseReleaseSemver(candidate)
	b, okB := parseReleaseSemver(current)
	if !okA || !okB {
		return false
	}
	if a.major != b.major {
		return a.major > b.major
	}
	if a.minor != b.minor {
		return a.minor > b.minor
	}
	if a.patch != b.patch {
		return a.patch > b.patch
	}
	ra, rb := stageRank(a.stage), stageRank(b.stage)
	if ra != rb {
		return ra > rb
	}
	return a.pre > b.pre
}

// CurrentUpdateArch returns the normalized architecture tag used in release manifests.
func CurrentUpdateArch() string {
	switch runtime.GOARCH {
	case "arm64":
		return "arm64"
	case "amd64":
		return "x64"
	default:
		return runtime.GOARCH
	}
}

func normalizeArch(arch string) string {
	switch strings.ToLower(strings.TrimSpace(arch)) {
	case "arm64", "aarch64":
		return "arm64"
	case "x64", "amd64", "x86_64":
		return "x64"
	default:
		return strings.ToLower(strings.TrimSpace(arch))
	}
}

// FindBuildForArch selects the build entry matching arch (normalizing x64/amd64/x86_64).
func FindBuildForArch(builds []ReleaseBuild, arch string) (*ReleaseBuild, bool) {
	want := normalizeArch(arch)
	for i := range builds {
		if normalizeArch(builds[i].Arch) == want {
			b := builds[i]
			return &b, true
		}
	}
	return nil, false
}

// CheckBundlePlacement validates whether bundlePath can be updated in place.
func CheckBundlePlacement(bundlePath string, writable bool) (hostproto.UpdateManual, bool) {
	norm := filepath.ToSlash(bundlePath)
	if strings.Contains(norm, "/AppTranslocation/") {
		return hostproto.UpdateManualTranslocated, true
	}
	if strings.HasPrefix(norm, "/Volumes/") {
		return hostproto.UpdateManualDiskImage, true
	}
	if !writable {
		return hostproto.UpdateManualReadOnly, true
	}
	return "", false
}

// IsChannelBundleID reports whether id is one of the 4 known VibeValley channel bundle IDs.
func IsChannelBundleID(id string) bool {
	return slices.Contains(ChannelBundleIDs, id)
}

// ValidUpdateBundleID checks that nextID is a known VibeValley channel ID and matches runningID.
func ValidUpdateBundleID(runningID, nextID string) bool {
	if !IsChannelBundleID(nextID) {
		return false
	}
	if runningID != "" && runningID != nextID {
		return false
	}
	return true
}

// TeamIDFromCodesign parses TeamIdentifier from `codesign -dv --verbose=2` output.
// Returns "" for ad-hoc ("not set") or unsigned bundles.
func TeamIDFromCodesign(output string) string {
	for line := range strings.SplitSeq(output, "\n") {
		if team, ok := strings.CutPrefix(line, "TeamIdentifier="); ok {
			team = strings.TrimSpace(team)
			if team != "" && team != "not set" {
				return team
			}
		}
	}
	return ""
}

// SameSigner enforces signing continuity between running and next bundles.
func SameSigner(runningTeam, nextTeam string, allowAdhoc bool) bool {
	if runningTeam != "" && nextTeam != "" {
		return runningTeam == nextTeam
	}
	if runningTeam == "" {
		return allowAdhoc
	}
	return false
}

// ResolveSiblingURL resolves a plain archive filename beside manifestURL without allowing
// path traversal, subdirectories, or cross-origin redirects.
func ResolveSiblingURL(manifestURL, file string) (string, error) {
	if file == "" || file == "." || file == ".." ||
		strings.ContainsAny(file, "/\\?#@\x00") ||
		strings.Contains(file, "://") {
		return "", fmt.Errorf("%q: not a plain filename beside release.json", file)
	}
	if strings.HasPrefix(manifestURL, "file://") {
		manifestPath, err := LocalFilePathFromURL(manifestURL)
		if err != nil {
			return "", err
		}
		sibPath := filepath.Join(filepath.Dir(manifestPath), file)
		return (&url.URL{Scheme: "file", Path: filepath.ToSlash(sibPath)}).String(), nil
	}
	parsed, err := url.Parse(manifestURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return "", fmt.Errorf("invalid manifest URL %q", manifestURL)
	}
	dir := path.Dir(parsed.Path)
	if dir == "." || dir == "" {
		dir = "/"
	}
	parsed.Path = path.Join(dir, file)
	parsed.RawPath = ""
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

// LocalFilePathFromURL validates a local file:/// URL and rejects traversal, remote hosts,
// queries, fragments, and NUL bytes.
func LocalFilePathFromURL(rawURL string) (string, error) {
	rest, ok := strings.CutPrefix(rawURL, "file://")
	if !ok {
		return "", failUpdate(hostproto.UpdateFailureKindNetwork, "local file URL must start with file:///")
	}
	if !strings.HasPrefix(rest, "/") {
		return "", failUpdate(hostproto.UpdateFailureKindNetwork, "local file URL must use an absolute local path")
	}
	if strings.ContainsAny(rest, "?#") {
		return "", failUpdate(hostproto.UpdateFailureKindNetwork, "local file URL must not contain query or fragment")
	}
	for seg := range strings.SplitSeq(rest, "/") {
		decoded, err := url.PathUnescape(seg)
		if err != nil {
			return "", failUpdate(hostproto.UpdateFailureKindNetwork, "local file URL contains invalid percent-encoding")
		}
		if decoded == ".." || strings.ContainsAny(decoded, "/\\\x00") {
			return "", failUpdate(hostproto.UpdateFailureKindNetwork, "local file URL must not contain path traversal")
		}
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != "file" || parsed.Host != "" {
		return "", failUpdate(hostproto.UpdateFailureKindNetwork, "invalid local file URL")
	}
	return filepath.FromSlash(parsed.Path), nil
}

func isValidHTTPSURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host != ""
}

func isLoopbackHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.Host == "" {
		return false
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func validateRemoteURL(raw string) error {
	if isValidHTTPSURL(raw) || isLoopbackHTTPURL(raw) {
		return nil
	}
	return failUpdate(hostproto.UpdateFailureKindNetwork, fmt.Sprintf("update URL must use https://, file://, or loopback http:// (got %q)", raw))
}

func percentOf(done, total int64) uint8 {
	if total <= 0 {
		return 0
	}
	if done >= total {
		return 100
	}
	return uint8((done * 100) / total)
}

func computeSpeedBPS(bytes int64, elapsed time.Duration) int64 {
	if bytes <= 0 || elapsed < 50*time.Millisecond {
		return 0
	}
	return int64(float64(bytes) / elapsed.Seconds())
}

// VerifyFileSHA512 hashes path and verifies it equals expectedHex (case-insensitive).
func VerifyFileSHA512(path, expectedHex string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("updater: open for sha512: %w", err)
	}
	defer f.Close()
	h := sha512.New()
	if _, err := io.Copy(h, f); err != nil {
		return fmt.Errorf("updater: hash file: %w", err)
	}
	got := hex.EncodeToString(h.Sum(nil))
	want := strings.ToLower(strings.TrimSpace(expectedHex))
	if got != want {
		return fmt.Errorf("updater: sha512 mismatch (got %s, want %s)", got, want)
	}
	return nil
}

// AtomicReplace atomically swaps a file or macOS `.app` bundle directory at targetPath
// with stagedPath while keeping a rollback backup at targetPath+".prev".
// If promoting stagedPath fails, the previous bundle/binary is automatically restored.
func AtomicReplace(targetPath, stagedPath string) (backupPath string, err error) {
	if strings.TrimSpace(targetPath) == "" || strings.TrimSpace(stagedPath) == "" {
		return "", errors.New("updater: targetPath and stagedPath are required")
	}
	if _, err := os.Stat(stagedPath); err != nil {
		return "", fmt.Errorf("updater: staged path missing: %w", err)
	}
	backupPath = targetPath + ".prev"
	_ = os.RemoveAll(backupPath)

	hadTarget := false
	if _, statErr := os.Stat(targetPath); statErr == nil {
		hadTarget = true
		if err := os.Rename(targetPath, backupPath); err != nil {
			return "", fmt.Errorf("updater: move current target to backup: %w", err)
		}
	}
	if err := os.Rename(stagedPath, targetPath); err != nil {
		if hadTarget {
			_ = os.Rename(backupPath, targetPath)
		}
		return "", fmt.Errorf("updater: promote staged update: %w", err)
	}
	return backupPath, nil
}

// ExtractLoginPath extracts the shell PATH wrapped between __VV_PATH__ and __VV_END__.
func ExtractLoginPath(output string) (string, bool) {
	_, rest, ok := strings.Cut(output, "__VV_PATH__")
	if !ok {
		return "", false
	}
	p, _, ok := strings.Cut(rest, "__VV_END__")
	if !ok || p == "" {
		return "", false
	}
	return p, true
}

// MergePathEntries merges existing PATH entries with login-shell PATH entries without duplicates,
// keeping unique existing entries first, then login entries.
func MergePathEntries(existing, login string) string {
	sep := string(os.PathListSeparator)
	splitClean := func(raw string) []string {
		var out []string
		for part := range strings.SplitSeq(raw, sep) {
			if part != "" {
				out = append(out, part)
			}
		}
		return out
	}
	existingParts := splitClean(existing)
	loginParts := splitClean(login)
	loginSet := make(map[string]bool, len(loginParts))
	for _, p := range loginParts {
		loginSet[p] = true
	}

	seen := make(map[string]bool, len(existingParts)+len(loginParts))
	merged := make([]string, 0, len(existingParts)+len(loginParts))
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			merged = append(merged, p)
		}
	}
	for _, p := range existingParts {
		if !loginSet[p] {
			add(p)
		}
	}
	for _, p := range loginParts {
		add(p)
	}
	for _, p := range existingParts {
		add(p)
	}
	return strings.Join(merged, sep)
}

func (u *Updater) httpClient() *http.Client {
	if u != nil && u.Client != nil {
		return u.Client
	}
	return &http.Client{Timeout: 10 * time.Minute}
}
