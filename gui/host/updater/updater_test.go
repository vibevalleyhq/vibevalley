package updater

import (
	"archive/zip"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/env"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
)

func createSignedLikeAppZip(t *testing.T, zipPath, appName, version, bundleID string) (int64, string) {
	t.Helper()
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatalf("create zip: %v", err)
	}
	zw := zip.NewWriter(f)
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
  <key>CFBundleIdentifier</key><string>` + bundleID + `</string>
  <key>VibeValleyVersion</key><string>` + version + `</string>
  <key>CFBundleShortVersionString</key><string>` + version + `</string>
</dict></plist>`
	w, err := zw.Create(appName + "/Contents/Info.plist")
	if err != nil {
		t.Fatalf("zip Info.plist: %v", err)
	}
	if _, err := w.Write([]byte(plist)); err != nil {
		t.Fatalf("write Info.plist: %v", err)
	}
	bin, err := zw.Create(appName + "/Contents/MacOS/vibevalley")
	if err != nil {
		t.Fatalf("zip bin: %v", err)
	}
	if _, err := bin.Write([]byte("payload-" + version)); err != nil {
		t.Fatalf("write bin: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close file: %v", err)
	}
	raw, err := os.ReadFile(zipPath)
	if err != nil {
		t.Fatalf("read zip: %v", err)
	}
	sum := sha512.Sum512(raw)
	return int64(len(raw)), hex.EncodeToString(sum[:])
}

func TestUpdaterSemverAndFeedResolution(t *testing.T) {
	for _, tc := range []struct {
		cand, cur string
		newer     bool
	}{
		{"0.0.1-alpha.2", "0.0.1-alpha.1", true},
		{"0.0.1-alpha.10", "0.0.1-alpha.2", true},
		{"0.0.1-beta.1", "0.0.1-alpha.99", true},
		{"0.0.1", "0.0.1-beta.9", true},
		{"0.9.0", "0.9.0", false},
		{"0.0.1-alpha.1", "0.0.1-alpha.2", false},
		{"0.9.0-beta.1", "0.9.0", false},
		{"not-a-version", "0.0.1", false},
	} {
		if got := IsNewerVersion(tc.cand, tc.cur); got != tc.newer {
			t.Fatalf("IsNewerVersion(%q, %q) = %v, want %v", tc.cand, tc.cur, got, tc.newer)
		}
	}

	if got := ResolveFeedURL("off", "file:///tmp/release.json", true, "0.0.1-alpha.1"); got != "" {
		t.Fatalf("expected off to disable feed, got %q", got)
	}
	if got := ResolveFeedURL("", "file:///tmp/release.json", true, "0.0.1-alpha.1"); got != "file:///tmp/release.json" {
		t.Fatalf("expected alpha file:// plist feed, got %q", got)
	}
	if got := ResolveFeedURL("", "file:///tmp/release.json", true, "0.9.0"); got != "" {
		t.Fatalf("expected stable channel to reject file:// plist feed, got %q", got)
	}
	if got := ResolveFeedURL("", "https://updates.example.test/release.json", true, "0.9.0"); got != "https://updates.example.test/release.json" {
		t.Fatalf("expected https plist feed, got %q", got)
	}
	if got := ResolveFeedURL("", "https://updates.example.test/release.json", false, "0.0.0"); got != "" {
		t.Fatalf("expected unpackaged dev build without env override to disable feed, got %q", got)
	}
	if got := ResolveFeedURL("file:///custom/release.json", "", false, "0.0.0"); got != "file:///custom/release.json" {
		t.Fatalf("expected explicit env feed override, got %q", got)
	}
}

func TestUpdaterURLAndSecurityChecks(t *testing.T) {
	if _, err := LocalFilePathFromURL("file:///Users/dev/../secret.json"); err == nil {
		t.Fatalf("expected traversal rejection")
	}
	if _, err := LocalFilePathFromURL("file:///Users/dev/%2e%2e/secret.json"); err == nil {
		t.Fatalf("expected encoded traversal rejection")
	}
	if _, err := LocalFilePathFromURL("file://evil.example/dist/release.json"); err == nil {
		t.Fatalf("expected remote file host rejection")
	}
	if _, err := LocalFilePathFromURL("file:///Users/dev/release.json?x=1"); err == nil {
		t.Fatalf("expected query rejection")
	}
	p, err := LocalFilePathFromURL("file:///Users/dev/My%20Apps/release.json")
	if err != nil || p != "/Users/dev/My Apps/release.json" {
		t.Fatalf("unexpected decoded local path: %q err=%v", p, err)
	}

	sib, err := ResolveSiblingURL("file:///Users/dev/My%20Apps/release.json", "VibeValley-0.0.1-alpha.2-arm64.zip")
	if err != nil || !strings.HasSuffix(sib, "/My%20Apps/VibeValley-0.0.1-alpha.2-arm64.zip") {
		t.Fatalf("unexpected sibling file URL: %q err=%v", sib, err)
	}
	if _, err := ResolveSiblingURL("file:///Users/dev/release.json", "../evil.zip"); err == nil {
		t.Fatalf("expected sibling traversal rejection")
	}
	if _, err := ResolveSiblingURL("https://example.test/release.json", "https://evil.test/a.zip"); err == nil {
		t.Fatalf("expected cross-origin sibling rejection")
	}

	if why, bad := CheckBundlePlacement("/Volumes/VibeValley/VibeValley.app", true); !bad || why != hostproto.UpdateManualDiskImage {
		t.Fatalf("expected diskImage manual reason, got %q %v", why, bad)
	}
	if why, bad := CheckBundlePlacement("/private/var/folders/AppTranslocation/123/VibeValley.app", true); !bad || why != hostproto.UpdateManualTranslocated {
		t.Fatalf("expected translocated manual reason, got %q %v", why, bad)
	}
	if why, bad := CheckBundlePlacement("/Applications/VibeValley.app", false); !bad || why != hostproto.UpdateManualReadOnly {
		t.Fatalf("expected readOnly manual reason, got %q %v", why, bad)
	}

	if !ValidUpdateBundleID("dev.vibevalley.app.alpha", "dev.vibevalley.app.alpha") {
		t.Fatalf("expected matching alpha bundle ID valid")
	}
	if ValidUpdateBundleID("dev.vibevalley.app.alpha", "dev.vibevalley.app") {
		t.Fatalf("expected cross-channel bundle ID rejected")
	}
	if ValidUpdateBundleID("dev.vibevalley.app.alpha", "com.evil.app") {
		t.Fatalf("expected foreign bundle ID rejected")
	}
	if !SameSigner("TEAM123", "TEAM123", false) || SameSigner("TEAM123", "OTHER", true) {
		t.Fatalf("unexpected SameSigner team comparison")
	}
	if SameSigner("", "", false) || !SameSigner("", "", true) {
		t.Fatalf("unexpected SameSigner ad-hoc policy")
	}
	if got := TeamIDFromCodesign("Authority=Developer ID\nTeamIdentifier=ABC123XYZ\n"); got != "ABC123XYZ" {
		t.Fatalf("unexpected TeamIDFromCodesign: %q", got)
	}
	if got := TeamIDFromCodesign("TeamIdentifier=not set\n"); got != "" {
		t.Fatalf("expected empty team for ad-hoc, got %q", got)
	}
}

func TestUpdaterLocalFileFeedAndEndToEndSwap(t *testing.T) {
	tmp := t.TempDir()
	appsDir := filepath.Join(tmp, "Applications")
	bundleDir := filepath.Join(appsDir, "VibeValley-Alpha.app")
	if err := os.MkdirAll(filepath.Join(bundleDir, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundleDir, "Contents", "Info.plist"), []byte(
		`<plist><dict><key>CFBundleIdentifier</key><string>dev.vibevalley.app.alpha</string><key>VibeValleyVersion</key><string>0.0.1-alpha.1</string></dict></plist>`,
	), 0o644); err != nil {
		t.Fatal(err)
	}

	feedDir := filepath.Join(tmp, "alpha-feed")
	if err := os.MkdirAll(feedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	zipName := "VibeValley-0.0.1-alpha.2-arm64.zip"
	zipSize, zipSHA := createSignedLikeAppZip(t, filepath.Join(feedDir, zipName), "VibeValley-Alpha.app", "0.0.1-alpha.2", "dev.vibevalley.app.alpha")

	manifest := ReleaseManifest{
		Version: "0.0.1-alpha.2",
		Notes:   []string{"Fix self-updater pipeline", "Add local alpha swap"},
		Page:    "",
		Builds: []ReleaseBuild{{
			Arch:   CurrentUpdateArch(),
			File:   zipName,
			Size:   zipSize,
			SHA512: zipSHA,
		}},
	}
	rawManifest, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(feedDir, "release.json")
	if err := os.WriteFile(manifestPath, rawManifest, 0o644); err != nil {
		t.Fatal(err)
	}
	feedURL := (&url.URL{Scheme: "file", Path: filepath.ToSlash(manifestPath)}).String()

	stageDir := filepath.Join(tmp, "home", "updates")
	// Seed an older cached version directory to verify cleanup.
	oldCacheDir := filepath.Join(stageDir, "0.0.1-alpha.1")
	_ = os.MkdirAll(oldCacheDir, 0o700)

	u := NewUpdater(UpdaterConfig{
		CurrentVersion: "0.0.1-alpha.1",
		BundlePath:     bundleDir,
		FeedURL:        feedURL,
		StageDir:       stageDir,
		SkipCodesign:   true,
	})

	snap, err := u.CheckAndStage(context.Background())
	if err != nil {
		t.Fatalf("CheckAndStage failed: %v", err)
	}
	if snap.Phase != UpdateReady || snap.NextVersion != "0.0.1-alpha.2" {
		t.Fatalf("expected UpdateReady 0.0.1-alpha.2, got %+v", snap)
	}
	if _, err := os.Stat(oldCacheDir); !os.IsNotExist(err) {
		t.Fatalf("expected old cached version dir to be cleaned up")
	}
	protoState := snap.ToProtocol()
	if protoState.Tag != hostproto.UpdateStateTagReady || protoState.Ready.Next != "0.0.1-alpha.2" {
		t.Fatalf("unexpected protocol state: %+v", protoState)
	}

	// Spawn a short-lived child process so swap.sh waits for it to exit and then atomically replaces the bundle.
	waiter := exec.Command("/bin/sleep", "0.3")
	if err := waiter.Start(); err != nil {
		t.Fatalf("start waiter: %v", err)
	}
	u.WaitPID = waiter.Process.Pid
	if err := u.InstallUpdate(false); err != nil {
		_ = waiter.Process.Kill()
		t.Fatalf("InstallUpdate failed: %v", err)
	}
	_ = waiter.Wait()

	// Poll briefly for swap.sh to finish moving the new .app into place.
	deadline := time.Now().Add(5 * time.Second)
	var swappedVersion string
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(filepath.Join(bundleDir, "Contents", "Info.plist")); err == nil {
			if v, ok := env.PlistVersion(string(raw)); ok && v == "0.0.1-alpha.2" {
				swappedVersion = v
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if swappedVersion != "0.0.1-alpha.2" {
		logBytes, _ := os.ReadFile(filepath.Join(stageDir, "swap.log"))
		t.Fatalf("expected swapped bundle version 0.0.1-alpha.2, got %q (swap.log: %s)", swappedVersion, string(logBytes))
	}
}

func TestUpdaterRejectsTamperedHashSymlinkAndCrossChannel(t *testing.T) {
	tmp := t.TempDir()
	bundleDir := filepath.Join(tmp, "VibeValley-Alpha.app")
	_ = os.MkdirAll(filepath.Join(bundleDir, "Contents"), 0o755)
	_ = os.WriteFile(filepath.Join(bundleDir, "Contents", "Info.plist"), []byte(
		`<plist><dict><key>CFBundleIdentifier</key><string>dev.vibevalley.app.alpha</string><key>VibeValleyVersion</key><string>0.0.1-alpha.1</string></dict></plist>`,
	), 0o644)

	feedDir := filepath.Join(tmp, "feed")
	_ = os.MkdirAll(feedDir, 0o755)

	// 1. Cross-channel bundle ID must be rejected.
	zipName := "wrong-channel.zip"
	zipSize, zipSHA := createSignedLikeAppZip(t, filepath.Join(feedDir, zipName), "VibeValley.app", "0.0.1-alpha.2", "dev.vibevalley.app")
	manifestPath := filepath.Join(feedDir, "release.json")
	writeManifest := func(file string, size int64, sha string) string {
		raw, _ := json.Marshal(ReleaseManifest{
			Version: "0.0.1-alpha.2",
			Builds:  []ReleaseBuild{{Arch: CurrentUpdateArch(), File: file, Size: size, SHA512: sha}},
		})
		_ = os.WriteFile(manifestPath, raw, 0o644)
		return (&url.URL{Scheme: "file", Path: filepath.ToSlash(manifestPath)}).String()
	}

	u := NewUpdater(UpdaterConfig{
		CurrentVersion: "0.0.1-alpha.1",
		BundlePath:     bundleDir,
		FeedURL:        writeManifest(zipName, zipSize, zipSHA),
		StageDir:       filepath.Join(tmp, "stage1"),
		SkipCodesign:   true,
	})
	snap, err := u.CheckAndStage(context.Background())
	if err == nil || snap.Phase != UpdateError || snap.FailureKind != hostproto.UpdateFailureKindSignature {
		t.Fatalf("expected signature failure on cross-channel bundle, got snap=%+v err=%v", snap, err)
	}

	// 2. Tampered SHA-512 must be rejected.
	u2 := NewUpdater(UpdaterConfig{
		CurrentVersion: "0.0.1-alpha.1",
		BundlePath:     bundleDir,
		FeedURL:        writeManifest(zipName, zipSize, strings.Repeat("0", 128)),
		StageDir:       filepath.Join(tmp, "stage2"),
		SkipCodesign:   true,
	})
	snap2, err := u2.CheckAndStage(context.Background())
	if err == nil || snap2.Phase != UpdateError || snap2.FailureKind != hostproto.UpdateFailureKindIntegrity {
		t.Fatalf("expected integrity failure on bad sha512, got snap=%+v err=%v", snap2, err)
	}

	// 3. Zip containing symlink must be rejected.
	symZip := filepath.Join(feedDir, "symlink.zip")
	sf, _ := os.Create(symZip)
	sw := zip.NewWriter(sf)
	hdr := &zip.FileHeader{Name: "VibeValley-Alpha.app/Contents/evil"}
	hdr.SetMode(os.ModeSymlink | 0o777)
	ew, _ := sw.CreateHeader(hdr)
	_, _ = ew.Write([]byte("/etc/passwd"))
	_ = sw.Close()
	_ = sf.Close()
	symRaw, _ := os.ReadFile(symZip)
	symSum := sha512.Sum512(symRaw)
	u3 := NewUpdater(UpdaterConfig{
		CurrentVersion: "0.0.1-alpha.1",
		BundlePath:     bundleDir,
		FeedURL:        writeManifest("symlink.zip", int64(len(symRaw)), hex.EncodeToString(symSum[:])),
		StageDir:       filepath.Join(tmp, "stage3"),
		SkipCodesign:   true,
	})
	snap3, err := u3.CheckAndStage(context.Background())
	if err == nil || snap3.Phase != UpdateError || snap3.FailureKind != hostproto.UpdateFailureKindIntegrity {
		t.Fatalf("expected integrity failure on symlink zip, got snap=%+v err=%v", snap3, err)
	}
}

func TestUpdaterRecoversSwapFailureOnNextBoot(t *testing.T) {
	stageDir := t.TempDir()
	marker := filepath.Join(stageDir, swapFailedFile)
	if err := os.WriteFile(marker, []byte("0.0.1-alpha.2\ncould not move current app aside\nhttps://example.test/r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	u := NewUpdater(UpdaterConfig{
		CurrentVersion: "0.0.1-alpha.1",
		FeedURL:        "file:///tmp/release.json",
		StageDir:       stageDir,
	})
	snap := u.Snapshot()
	if snap.Phase != UpdateError || snap.FailureKind != hostproto.UpdateFailureKindInstall || !strings.Contains(snap.ErrorMessage, "0.0.1-alpha.2") {
		t.Fatalf("expected recovered install error, got %+v", snap)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("expected swap-failed marker to be consumed on recovery")
	}
}
