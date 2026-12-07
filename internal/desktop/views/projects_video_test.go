package views_test

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/desktop/views"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func newProjectsVideoWorkbench(t *testing.T, dark bool) (*shell.Shell, *views.Workbench, *myui.Tester) {
	t.Helper()
	b := bridge.NewBridge(nil)
	b.SetStatus(bridge.ConnReady, "")
	cwd := t.TempDir()
	// Seed a real file on disk so kit/vfs.Walk & os.ReadFile exercise the real filesystem path.
	if err := os.WriteFile(filepath.Join(cwd, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o600); err != nil {
		t.Fatalf("seed repo file: %v", err)
	}
	b.ApplyBundle(protocol.SliceMaskAll, protocol.SliceBundle{
		Board: protocol.BoardSlice{
			Seq: 10,
			RepoHealth: []protocol.RepoHealth{
				{Repo: "core-gateway", Status: protocol.RepoHealthStatusOnTrack, OpenIssues: 4},
				{Repo: "console-web", Status: protocol.RepoHealthStatusAtRisk, OpenIssues: 3},
			},
			Issues: []protocol.Issue{
				{Id: "iss-1", Number: 5, Title: "实现 Refresh Token 轮换", Status: protocol.IssueStatusInReview},
			},
		},
		Sessions: protocol.SessionsSlice{
			Seq: 12,
			Sessions: []protocol.SessionView{
				{
					Id:        "sess-antigravity",
					Name:      "Antigravity",
					Runtime:   "antigravity",
					Brief:     "2-Pane session-first project workspace",
					Cwd:       &cwd,
					Runs:      4,
					Phase:     protocol.PhaseView{Tag: protocol.PhaseKindWorking},
					PhaseText: "Reviewing diff",
				},
			},
		},
	})
	sh := shell.NewShell(b, platform.NewHost(), dark)
	sh.Locale = protocol.LocaleZh
	wb := views.NewWorkbench()
	wb.Bind(sh)
	tester := myui.NewTester(sh.View, 1440, 900)
	return sh, wb, tester
}

func saveTestPNG(t *testing.T, tester *myui.Tester, filename string) {
	t.Helper()
	dir := os.Getenv("VV_PV_SHOTS_DIR")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir shots dir: %v", err)
	}
	img := tester.Image()
	outPath := filepath.Join(dir, filename)
	f, err := os.Create(outPath)
	if err != nil {
		t.Fatalf("create png %s: %v", outPath, err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode png %s: %v", outPath, err)
	}
}

func TestProjectsViewWorkspaceInteractions(t *testing.T) {
	sh, _, tester := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/projects")
	tester.Frame()
	saveTestPNG(t, tester, "projects-light.png")

	// Switch mounted repositories in the left sidebar.
	if err := tester.Click("repo-core-gateway"); err != nil {
		t.Fatalf("click repo-core-gateway: %v", err)
	}
	tester.Frame()

	// Toggle all 4 companion panes (History, Git Diff, File Tree, Terminal) matching workspace-light.png.
	if err := tester.Click("projects-toggle-diff"); err != nil {
		t.Fatalf("open Git Diff companion: %v", err)
	}
	tester.Frame()
	saveTestPNG(t, tester, "projects-diff-split-light.png")

	// Toggle Unified <-> Split diff & stage/commit/PR actions.
	if err := tester.Click("Split Diff"); err != nil {
		t.Fatalf("switch to Split Diff: %v", err)
	}
	tester.Frame()
	if err := tester.Click("projects-git-stage-all"); err != nil {
		t.Fatalf("click Stage All: %v", err)
	}
	tester.Frame()
	if err := tester.Click("projects-git-pr"); err != nil {
		t.Fatalf("click Create PR: %v", err)
	}
	tester.Frame()

	// Toggle File Tree companion pane.
	if err := tester.Click("projects-toggle-files"); err != nil {
		t.Fatalf("open File Tree companion: %v", err)
	}
	tester.Frame()

	// Toggle History/Trajectory companion pane.
	if err := tester.Click("projects-toggle-history"); err != nil {
		t.Fatalf("open History companion: %v", err)
	}
	tester.Frame()

	// Toggle Companion Terminal split pane.
	if err := tester.Click("projects-toggle-terminal"); err != nil {
		t.Fatalf("open Terminal companion: %v", err)
	}
	tester.Frame()

	// Collapse companion pane back to single primary pane.
	if err := tester.Click("projects-close-companion"); err != nil {
		t.Fatalf("collapse companion pane: %v", err)
	}
	tester.Frame()

	// Switch primary tabs (Terminal, Source, Session) and add a new tab.
	if err := tester.Click("primary-tab-terminal-ptab-2"); err != nil {
		t.Fatalf("click primary terminal tab: %v", err)
	}
	tester.Frame()
	if err := tester.Click("primary-tab-source-ptab-3"); err != nil {
		t.Fatalf("click primary source tab: %v", err)
	}
	tester.Frame()
	if err := tester.Click("projects-new-tab"); err != nil {
		t.Fatalf("click new primary tab: %v", err)
	}
	tester.Frame()

	// Also verify Dark mode renders cleanly without panics.
	sh.SetTheme("dark")
	tester.Frame()
	saveTestPNG(t, tester, "projects-dark.png")
}

func TestVideoViewDollyGalleryAndStudio(t *testing.T) {
	sh, _, tester := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/video")
	tester.Frame()
	saveTestPNG(t, tester, "video-light.png")

	// Verify gallery search filter works cleanly.
	if err := tester.Click("video-gallery-search"); err != nil {
		t.Fatalf("focus video gallery search: %v", err)
	}
	tester.Type("P001")
	tester.Frame()

	// Open P001-basic into interactive Dolly Studio.
	if err := tester.Click("video-card-P001-basic"); err != nil {
		t.Fatalf("open P001-basic studio card: %v", err)
	}
	tester.Frame()
	saveTestPNG(t, tester, "video-studio-light.png")

	// Exercise Dolly Studio playback, stepping, scene seek, rate, loop, zoom, and overlays.
	for _, label := range []string{
		"video-play-btn",
		"video-play-btn", // pause back
		"video-step-fwd-btn",
		"video-step-back-btn",
		"video-scene-sc-main",
		"video-rate-btn",
		"video-loop-btn",
		"video-zoom-cycle",
		"video-toggle-boxes",
		"video-toggle-safe",
		"Dolly Script",
		"video-eval-script",
		"Dolly Activity",
		"video-export-poster",
		"Dolly Inspector",
	} {
		if err := tester.Click(label); err != nil {
			t.Fatalf("click studio control %q: %v", label, err)
		}
		tester.Frame()
	}

	// Return to Dolly Gallery.
	if err := tester.Click("video-back-gallery"); err != nil {
		t.Fatalf("click back to gallery: %v", err)
	}
	tester.Frame()

	// Create a new project from gallery toolbar.
	if err := tester.Click("video-gallery-new-project"); err != nil {
		t.Fatalf("open new project bar: %v", err)
	}
	tester.Frame()
	if err := tester.Click("video-create-confirm"); err != nil {
		t.Fatalf("confirm create new project: %v", err)
	}
	tester.Frame()

	// Return to Gallery and verify Dark theme renders cleanly.
	if err := tester.Click("video-back-gallery"); err != nil {
		t.Fatalf("return to gallery after create: %v", err)
	}
	sh.SetTheme("dark")
	tester.Frame()
	saveTestPNG(t, tester, "video-dark.png")
}
