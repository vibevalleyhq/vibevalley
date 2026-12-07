package platform_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha512"
	"encoding/base64"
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
	snap := platform.IslandSnapshot{
		Mode:          platform.IslandCompact,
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
					cur.Mode = platform.IslandExpanded
				} else {
					cur.Mode = platform.IslandCompact
				}
				platform.RenderIslandView(cur, platform.IslandActions{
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

func TestUpdaterResumableRangeSHA512Ed25519AndAtomicSwap(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	payload := []byte("vibevalley-release-binary-payload-0123456789abcdefghijklmnopqrstuvwxyz")
	sum := sha512.Sum512(payload)
	sumHex := hex.EncodeToString(sum[:])
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(sumHex)))

	var rangeSeen bool
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/release.json":
			_ = json.NewEncoder(w).Encode(platform.ReleaseManifest{
				Version:   "2.0.0",
				Channel:   "stable",
				URL:       srv.URL + "/payload.pkg",
				SHA512:    sumHex,
				Signature: sig,
				SizeBytes: int64(len(payload)),
			})
		case "/payload.pkg":
			rng := r.Header.Get("Range")
			if strings.HasPrefix(rng, "bytes=") && strings.HasSuffix(rng, "-") {
				off, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rng, "bytes="), "-"))
				if err == nil && off > 0 && off < len(payload) {
					rangeSeen = true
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

	stageDir := t.TempDir()
	// Pre-seed a partial .part file to exercise Range resume!
	partFile := filepath.Join(stageDir, "vibevalley-2.0.0.part")
	if err := os.WriteFile(partFile, payload[:12], 0o600); err != nil {
		t.Fatalf("seed part: %v", err)
	}

	upd := &platform.Updater{
		Client:         srv.Client(),
		PublicKey:      pub,
		CurrentVersion: "1.9.0",
		StageDir:       stageDir,
	}
	ctx := context.Background()
	manifest, err := upd.CheckRelease(ctx, srv.URL+"/release.json")
	if err != nil {
		t.Fatalf("CheckRelease: %v", err)
	}
	var lastDownloaded int64
	staged, err := upd.DownloadResumable(ctx, manifest, func(d, _ int64) {
		lastDownloaded = d
	})
	if err != nil {
		t.Fatalf("DownloadResumable: %v", err)
	}
	if !rangeSeen {
		t.Fatalf("expected HTTP Range header on resume")
	}
	if lastDownloaded != int64(len(payload)) {
		t.Fatalf("expected downloaded=%d, got %d", len(payload), lastDownloaded)
	}

	// Test atomic swap + backup.
	target := filepath.Join(stageDir, "vibevalley.bin")
	if err := os.WriteFile(target, []byte("old-binary"), 0o700); err != nil {
		t.Fatalf("seed target: %v", err)
	}
	backup, err := platform.AtomicSwap(target, staged)
	if err != nil {
		t.Fatalf("AtomicSwap: %v", err)
	}
	gotNew, _ := os.ReadFile(target)
	gotOld, _ := os.ReadFile(backup)
	if string(gotNew) != string(payload) || string(gotOld) != "old-binary" {
		t.Fatalf("unexpected swap files: new=%q old=%q", string(gotNew), string(gotOld))
	}

	// Verify signature rejection on tamper.
	badManifest := *manifest
	badManifest.SHA512 = strings.Repeat("0", 128)
	if err := upd.VerifySignature(&badManifest); err == nil {
		t.Fatalf("expected signature verification failure on tampered sha512")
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
