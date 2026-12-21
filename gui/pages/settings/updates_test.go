package settings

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
	"sync/atomic"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/updater"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
)

func TestSettingsUpdatesPanelCheckAndRestart(t *testing.T) {
	tmp := t.TempDir()
	bundleDir := filepath.Join(tmp, "apps", "VibeValley-Alpha.app")
	_ = os.MkdirAll(filepath.Join(bundleDir, "Contents"), 0o755)
	_ = os.WriteFile(filepath.Join(bundleDir, "Contents", "Info.plist"), []byte(
		`<plist><dict><key>CFBundleIdentifier</key><string>dev.vibevalley.app.alpha</string><key>VibeValleyVersion</key><string>0.0.1-alpha.1</string></dict></plist>`,
	), 0o644)

	feedDir := filepath.Join(tmp, "feed")
	_ = os.MkdirAll(feedDir, 0o755)
	zipName := "VibeValley-0.0.1-alpha.2.zip"
	zipPath := filepath.Join(feedDir, zipName)
	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	w, _ := zw.Create("VibeValley-Alpha.app/Contents/Info.plist")
	_, _ = w.Write([]byte(`<plist><dict><key>CFBundleIdentifier</key><string>dev.vibevalley.app.alpha</string><key>VibeValleyVersion</key><string>0.0.1-alpha.2</string></dict></plist>`))
	_ = zw.Close()
	_ = zf.Close()

	rawZip, _ := os.ReadFile(zipPath)
	sum := sha512.Sum512(rawZip)
	manifestPath := filepath.Join(feedDir, "release.json")
	rawManifest, _ := json.Marshal(updater.ReleaseManifest{
		Version: "0.0.1-alpha.2",
		Notes:   []string{"Working self-updater UI"},
		Builds: []updater.ReleaseBuild{{
			Arch:   updater.CurrentUpdateArch(),
			File:   zipName,
			Size:   int64(len(rawZip)),
			SHA512: hex.EncodeToString(sum[:]),
		}},
	})
	_ = os.WriteFile(manifestPath, rawManifest, 0o644)

	feedURL := (&url.URL{Scheme: "file", Path: filepath.ToSlash(manifestPath)}).String()
	upd := updater.NewUpdater(updater.UpdaterConfig{
		CurrentVersion: "0.0.1-alpha.1",
		BundlePath:     bundleDir,
		FeedURL:        feedURL,
		StageDir:       filepath.Join(tmp, "updates"),
		SkipCodesign:   true,
	})

	b := bridge.NewBridge(nil)
	b.SetStatus(bridge.ConnReady, "")
	sh := state.NewApp(b, false)
	defer sh.Close()

	var quitCalled atomic.Bool
	toInfo := func(snap updater.UpdateSnapshot) state.UpdateInfo {
		return state.UpdateInfo{
			Phase:           state.UpdatePhase(snap.Phase),
			CurrentVersion:  snap.CurrentVersion,
			NextVersion:     snap.NextVersion,
			FeedURL:         snap.FeedURL,
			BundlePath:      snap.BundlePath,
			Percent:         int(snap.Percent),
			DownloadedBytes: snap.DownloadedBytes,
			TotalBytes:      snap.TotalBytes,
			Notes:           snap.Notes,
			ManualReason:    string(snap.ManualReason),
			ErrorMessage:    snap.ErrorMessage,
			CheckedAt:       snap.CheckedAt,
		}
	}
	sh.Port.UpdateSnapshot = func() state.UpdateInfo { return toInfo(upd.Snapshot()) }
	sh.Port.CheckForUpdates = func() state.UpdateInfo {
		if upd.BeginCheck() {
			go func() { _, _ = upd.RunCheck(context.Background()) }()
		}
		return toInfo(upd.Snapshot())
	}
	sh.Port.InstallUpdateAndRestart = func() error {
		if err := upd.InstallUpdate(true); err != nil {
			return err
		}
		quitCalled.Store(true)
		return nil
	}

	wb := New()
	sh.RenderView = func(s *state.App) { wb.Render(s) }
	sh.Navigate("/settings/updates")

	tt := myui.NewTester(sh.View, 1280, 800)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("Check for Updates"); err != nil {
		t.Fatalf("click Check for Updates: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if sh.UpdateSnapshot().Phase == state.UpdateReady {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if sh.UpdateSnapshot().Phase != state.UpdateReady {
		t.Fatalf("expected UpdateReady after clicking Check for Updates, got %+v", sh.UpdateSnapshot())
	}

	sh.Bump()
	tt.Frame()

	waiter := exec.Command("/bin/sleep", "0.2")
	if err := waiter.Start(); err != nil {
		t.Fatal(err)
	}
	upd.WaitPID = waiter.Process.Pid
	if err := tt.Click("Restart to Update"); err != nil {
		_ = waiter.Process.Kill()
		t.Fatalf("click Restart to Update: %v", err)
	}
	_ = waiter.Wait()
	if !quitCalled.Load() {
		t.Fatalf("expected Restart to Update button to trigger graceful quit")
	}
	if untracked := tt.Untracked(); len(untracked) != 0 {
		t.Fatalf("unexpected untracked signals: %+v", untracked)
	}
}
