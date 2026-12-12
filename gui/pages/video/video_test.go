package video

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/pkg/motion"
)

func newTestVideoShell(t *testing.T) (*Page, *shell.Shell) {
	t.Helper()
	b := bridge.NewBridge(nil)
	sh := shell.NewShell(b, platform.NewHost(), false)
	// Match desktop startup order. On macOS, loading MyGo's AppKit font backend
	// after the motion compiler uses CoreText can crash NSFont initialization.
	_ = (myui.Font{}).Metrics()
	pg := New()
	pg.mu.Lock()
	if len(pg.Catalog) == 0 {
		mp, src := newStarterMotionProject("Test Film")
		entry := catalogEntryFromMotion(mp)
		entry.Script = src
		pg.Catalog = []*motionCatalogEntry{entry}
		pg.CatalogTotalCount = 1
	}
	pg.mu.Unlock()
	t.Cleanup(func() {
		pg.Close()
		sh.Close()
		b.Close()
	})
	return pg, sh
}

func TestVideoUX020AspectPresetsAndCollapsedAdvancedEncoding(t *testing.T) {
	pg, sh := newTestVideoShell(t)
	proj := pg.Catalog[0]
	pg.openProject(sh, proj)

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			pg.Render(sh)
		})
	}, 1440, 900)
	tester.Frame()

	if err := tester.Click("video-params-trigger"); err != nil {
		t.Fatalf("click video-params-trigger: %v", err)
	}
	tester.Frame()

	if err := tester.Click("video-codec-hevc"); err == nil {
		t.Fatalf("expected advanced encoding controls hidden before expanding toggle")
	}

	if err := tester.Click("video-preset-9x16"); err != nil {
		t.Fatalf("click video-preset-9x16: %v", err)
	}
	tester.Frame()
	if proj.Width != 1080 || proj.Height != 1920 || proj.FPS != 60 {
		t.Fatalf("expected 1080x1920@60 after 9:16 preset, got %dx%d@%d", proj.Width, proj.Height, proj.FPS)
	}

	if err := tester.Click("video-advanced-encoding-toggle"); err != nil {
		t.Fatalf("click video-advanced-encoding-toggle: %v", err)
	}
	tester.Frame()
	for _, btn := range []string{"video-codec-hevc", "video-crf-dec", "video-bitrate-inc", "video-audio-rate-toggle"} {
		if err := tester.Click(btn); err != nil {
			t.Fatalf("click %s: %v", btn, err)
		}
		tester.Frame()
	}
	pg.mu.Lock()
	ux := *pg.uxLocked()
	pg.mu.Unlock()
	if ux.Codec != "HEVC" || ux.CRF != 16 || ux.BitrateMbps != 14 || ux.AudioRateHz != 44100 {
		t.Fatalf("unexpected advanced encoding state: %+v", ux)
	}
}

func TestVV022VideoExportAsyncCancellationAndDirectPosterSHA256(t *testing.T) {
	started := make(chan struct{})
	cancelled := make(chan struct{})
	RegisterMP4Exporter(func(ctx context.Context, _ string, _ *motion.Project, _ int, _ string) (string, error) {
		close(started)
		<-ctx.Done()
		close(cancelled)
		return "", ctx.Err()
	})
	t.Cleanup(func() { RegisterMP4Exporter(nil) })

	pg, sh := newTestVideoShell(t)
	pg.mu.Lock()
	proj := pg.Catalog[0]
	pg.ActiveProjectID = proj.ID
	pg.mu.Unlock()

	start := time.Now()
	pg.exportVideoMP4(sh, proj, false)
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("expected exportVideoMP4 to return asynchronously without blocking, took %v", elapsed)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatalf("expected async MP4 exporter goroutine to start")
	}
	if !pg.Snapshot().ExportRunning {
		t.Fatalf("expected ExportRunning=true while export is in flight")
	}

	pg.CancelExport(sh)
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatalf("expected CancelExport to cancel exporter context")
	}
	pg.WaitExport()
	if pg.Snapshot().ExportRunning {
		t.Fatalf("expected ExportRunning=false after cancel")
	}

	pg.exportPosterFrame(sh, proj, false)
	pg.WaitExport()
	snap := pg.Snapshot()
	if snap.ExportBytes == 0 || len(snap.ExportDigest) != 64 {
		t.Fatalf("expected non-empty poster export with 64-char SHA-256 digest, got bytes=%d digest=%q", snap.ExportBytes, snap.ExportDigest)
	}
}

func TestDiscoverMotionProjectsFastInstantAndAllCardsVisible(t *testing.T) {
	root := t.TempDir()
	const count = 18
	for i := range count {
		dir := filepath.Join(root, fmt.Sprintf("P%03d-sample", i+1))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "project.tsx"), []byte(defaultStarterProjectTSX(fmt.Sprintf("P%03d-sample", i+1))), 0o600); err != nil {
			t.Fatalf("write project.tsx: %v", err)
		}
		if i%3 == 0 {
			meta := `{"shared":{"size":[1080,1920]},"preview":{"fps":60}}`
			if err := os.WriteFile(filepath.Join(dir, "project.meta"), []byte(meta), 0o600); err != nil {
				t.Fatalf("write project.meta: %v", err)
			}
		}
	}

	entries := DiscoverMotionProjectsFast(root)
	if len(entries) != count {
		t.Fatalf("expected %d fast entries, got %d", count, len(entries))
	}
	for _, e := range entries {
		if e.Motion != nil {
			t.Fatalf("expected fast discovery to defer JS VM load, but %s had non-nil Motion", e.Name)
		}
	}
	if entries[0].Aspect != "9:16" {
		t.Fatalf("expected P001-sample to read 9:16 from project.meta, got %s (%dx%d)", entries[0].Aspect, entries[0].Width, entries[0].Height)
	}

	pg, sh := newTestVideoShell(t)
	if n := pg.LoadLibraryDirs(root); n != count {
		t.Fatalf("expected LoadLibraryDirs=%d, got %d", count, n)
	}
	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			pg.Render(sh)
		})
	}, 1440, 2400)
	tester.Frame()

	// All 18 cards must be mounted without a manual "Load more" button.
	if err := tester.Click("video-gallery-load-more"); err == nil {
		t.Fatalf("expected no video-gallery-load-more pagination button")
	}
	if err := tester.Click("video-card-P018-sample"); err != nil {
		t.Fatalf("expected 18th card video-card-P018-sample to be directly visible & clickable: %v", err)
	}
	tester.Frame()
	if snap := pg.Snapshot(); snap.ActiveProject != "tsx-p018-sample" {
		t.Fatalf("expected ActiveProject=tsx-p018-sample after click, got %q", snap.ActiveProject)
	}
}

func TestDiscoverNestedSampleMotionProjects(t *testing.T) {
	root := t.TempDir()
	samples := []struct {
		rel  string
		name string
		id   string
	}{
		{filepath.Join("pelican", "studio"), "pelican", "tsx-pelican"},
		{filepath.Join("gear-ratio", "gear"), "gear-ratio", "tsx-gear-ratio"},
		{filepath.Join("follow-the-dot", "gear"), "follow-the-dot", "tsx-follow-the-dot"},
	}
	for _, s := range samples {
		dir := filepath.Join(root, s.rel)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
		if err := os.WriteFile(filepath.Join(dir, "project.tsx"), []byte(defaultStarterProjectTSX(s.name)), 0o600); err != nil {
			t.Fatalf("write project.tsx: %v", err)
		}
	}

	fast := DiscoverMotionProjectsFast(root)
	if len(fast) != len(samples) {
		t.Fatalf("expected %d nested sample projects from fast discovery, got %d", len(samples), len(fast))
	}
	ids := make(map[string]bool, len(fast))
	for _, e := range fast {
		ids[e.ID] = true
	}
	for _, s := range samples {
		if !ids[s.id] {
			t.Fatalf("missing expected nested project ID %q in %v", s.id, ids)
		}
	}

	compiled := DiscoverMotionProjects(root)
	if len(compiled) != len(samples) {
		t.Fatalf("expected %d compiled nested sample projects, got %d", len(samples), len(compiled))
	}
	for _, e := range compiled {
		if !ids[e.ID] {
			t.Fatalf("compiled nested project ID %q did not match fast discovery IDs %v", e.ID, ids)
		}
	}
}
