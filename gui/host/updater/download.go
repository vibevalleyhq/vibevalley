package updater

import (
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
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/env"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
)

const maxManifestBytes = 1 << 20 // 1 MiB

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

func (u *Updater) httpClient() *http.Client {
	if u != nil && u.Client != nil {
		return u.Client
	}
	return &http.Client{Timeout: 10 * time.Minute}
}
