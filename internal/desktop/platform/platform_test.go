package platform_test

import (
	"archive/zip"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/platform/island"
	"vibevalley.dev/vibevalley/internal/desktop/platform/updater"
)

func TestDefaultWindowConfigMatchesNativeTitlebarAndSize(t *testing.T) {
	cfg := platform.DefaultWindowConfig(func() {})
	if cfg.Width != 1440 || cfg.Height != 900 {
		t.Fatalf("expected 1440x900 default window size, got %dx%d", cfg.Width, cfg.Height)
	}
	if cfg.TitleBarStyle != mygo.TitleBarHidden {
		t.Fatalf("expected TitleBarHidden, got %q", cfg.TitleBarStyle)
	}
	if cfg.TrafficLightPosition == nil || cfg.TrafficLightPosition.X != 12 || cfg.TrafficLightPosition.Y != 11 {
		t.Fatalf("expected TrafficLightPosition (12, 11), got %+v", cfg.TrafficLightPosition)
	}
	if cfg.TitleBarHeight != 44 {
		t.Fatalf("expected TitleBarHeight 44, got %d", cfg.TitleBarHeight)
	}
}

func TestStateDBPathsAndMenu(t *testing.T) {
	macPath := platform.StateDBPathForOS("darwin", "/Users/dev", "", "")
	if !strings.Contains(macPath, "Application Support") || !strings.HasSuffix(macPath, "state.db") {
		t.Fatalf("unexpected macOS state.db path: %q", macPath)
	}
	winPath := platform.StateDBPathForOS("windows", `C:\Users\dev`, `C:\Users\dev\AppData\Roaming`, "")
	if !strings.Contains(winPath, "VibeValley") || !strings.HasSuffix(winPath, "state.db") {
		t.Fatalf("unexpected Windows state.db path: %q", winPath)
	}
	menu := platform.BuildAppMenu(platform.MenuActions{})
	if menu == nil {
		t.Fatalf("expected non-nil menu")
	}
}

func TestDynamicIslandCompactAndExpandedRender(t *testing.T) {
	expanded := myui.NewSignal(false)
	snap := island.IslandSnapshot{
		Mode:          island.IslandCompact,
		ActiveAgents:  2,
		RunningTitle:  "2 agents active",
		StatusSummary: "Implementing M5 views",
		VoiceActive:   true,
		UnreadCount:   3,
		Dark:          true,
	}

	tester := myui.NewTester(func() {
		myui.Box().Style(style.Width(360), style.Height(180), style.Padding(10)).Children(func() {
			myui.Dynamic(func() {
				cur := snap
				if expanded.Get() {
					cur.Mode = island.IslandExpanded
				} else {
					cur.Mode = island.IslandCompact
				}
				island.RenderIslandView(cur, island.IslandActions{
					OnToggleExpand: func() { expanded.Set(!expanded.Get()) },
				})
			})
		})
	}, 360, 180)

	tester.Frame()
	if err := tester.Click("Expand island"); err != nil {
		t.Fatalf("click expand island: %v", err)
	}
	if !expanded.Get() {
		t.Fatalf("expected island to expand on click")
	}
	tester.Frame()
	if err := tester.Click("Collapse island"); err != nil {
		t.Fatalf("click collapse island: %v", err)
	}
	if expanded.Get() {
		t.Fatalf("expected island to collapse on click")
	}
}

func buildTestAppZip(t *testing.T, zipPath, appName, version, bundleID string) (int64, string) {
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
</dict></plist>`
	w, err := zw.Create(appName + "/Contents/Info.plist")
	if err != nil {
		t.Fatalf("zip create Info.plist: %v", err)
	}
	if _, err := w.Write([]byte(plist)); err != nil {
		t.Fatalf("zip write Info.plist: %v", err)
	}
	bin, err := zw.Create(appName + "/Contents/MacOS/vibevalley")
	if err != nil {
		t.Fatalf("zip create bin: %v", err)
	}
	if _, err := bin.Write([]byte("binary-" + version + "-" + strings.Repeat("x", 128))); err != nil {
		t.Fatalf("zip write bin: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("file close: %v", err)
	}
	raw, err := os.ReadFile(zipPath)
	if err != nil {
		t.Fatalf("read zip: %v", err)
	}
	sum := sha512.Sum512(raw)
	return int64(len(raw)), hex.EncodeToString(sum[:])
}

func TestUpdaterResumableRangeSHA512AndStage(t *testing.T) {
	tmp := t.TempDir()
	zipSrc := filepath.Join(tmp, "VibeValley-2.0.0-arm64.zip")
	zipSize, sumHex := buildTestAppZip(t, zipSrc, "VibeValley.app", "2.0.0", "dev.vibevalley.app")
	payload, err := os.ReadFile(zipSrc)
	if err != nil {
		t.Fatal(err)
	}

	var rangeSeen bool
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/release.json":
			_ = json.NewEncoder(w).Encode(updater.ReleaseManifest{
				Version: "2.0.0",
				Notes:   []string{"HTTP range resume test"},
				Builds: []updater.ReleaseBuild{{
					Arch:   updater.CurrentUpdateArch(),
					File:   "VibeValley-2.0.0-arm64.zip",
					Size:   zipSize,
					SHA512: sumHex,
				}},
			})
		case "/VibeValley-2.0.0-arm64.zip":
			rng := r.Header.Get("Range")
			if strings.HasPrefix(rng, "bytes=") && strings.HasSuffix(rng, "-") {
				off, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rng, "bytes="), "-"))
				if err == nil && off > 0 && off < len(payload) {
					rangeSeen = true
					w.Header().Set("Content-Length", strconv.Itoa(len(payload)-off))
					w.WriteHeader(http.StatusPartialContent)
					_, _ = w.Write(payload[off:])
					return
				}
			}
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	bundleDir := filepath.Join(tmp, "apps", "VibeValley.app")
	if err := os.MkdirAll(filepath.Join(bundleDir, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundleDir, "Contents", "Info.plist"), []byte(
		`<plist><dict><key>CFBundleIdentifier</key><string>dev.vibevalley.app</string><key>VibeValleyVersion</key><string>1.9.0</string></dict></plist>`,
	), 0o644); err != nil {
		t.Fatal(err)
	}

	stageDir := filepath.Join(tmp, "updates")
	partDir := filepath.Join(stageDir, "2.0.0")
	if err := os.MkdirAll(partDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// Pre-seed a partial .part file to exercise HTTP Range resume.
	if err := os.WriteFile(filepath.Join(partDir, "update.zip.part"), payload[:32], 0o600); err != nil {
		t.Fatalf("seed part: %v", err)
	}

	upd := updater.NewUpdater(updater.UpdaterConfig{
		Client:         srv.Client(),
		CurrentVersion: "1.9.0",
		BundlePath:     bundleDir,
		FeedURL:        srv.URL + "/release.json",
		StageDir:       stageDir,
		SkipCodesign:   true,
	})
	snap, err := upd.CheckAndStage(context.Background())
	if err != nil {
		t.Fatalf("CheckAndStage: %v", err)
	}
	if snap.Phase != updater.UpdateReady || snap.NextVersion != "2.0.0" || snap.StagedPath == "" {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	if !rangeSeen {
		t.Fatalf("expected HTTP Range header on resume")
	}

	// Verify AtomicReplace still atomically swaps files with rollback backup.
	target := filepath.Join(tmp, "vibevalley.bin")
	replacement := filepath.Join(tmp, "vibevalley.new")
	_ = os.WriteFile(target, []byte("old-binary"), 0o700)
	_ = os.WriteFile(replacement, []byte("new-binary"), 0o700)
	backup, err := updater.AtomicReplace(target, replacement)
	if err != nil {
		t.Fatalf("AtomicReplace: %v", err)
	}
	gotNew, _ := os.ReadFile(target)
	gotOld, _ := os.ReadFile(backup)
	if string(gotNew) != "new-binary" || string(gotOld) != "old-binary" {
		t.Fatalf("unexpected swap files: new=%q old=%q", string(gotNew), string(gotOld))
	}
}

func TestAppletRegistryLifecycle(t *testing.T) {
	reg := platform.NewAppletRegistry()
	if err := reg.Install(platform.AppletSpec{ID: "preview", Name: "HTML Preview", URL: "http://127.0.0.1:8080"}); err != nil {
		t.Fatalf("Install: %v", err)
	}
	list := reg.List()
	if len(list) != 1 || list[0].ID != "preview" {
		t.Fatalf("unexpected list: %+v", list)
	}
	if !reg.Uninstall("preview") {
		t.Fatalf("expected Uninstall true")
	}
	if len(reg.List()) != 0 {
		t.Fatalf("expected empty registry")
	}
}
