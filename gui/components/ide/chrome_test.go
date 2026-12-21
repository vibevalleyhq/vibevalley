package ide_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/ide"
	"vibevalley.dev/vibevalley/gui/design"
)

func encodeTestPNG(t *testing.T, w, h int) myui.ImageSource {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{R: 64, G: 144, B: 220, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	src, err := myui.DecodeImage(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return src
}

func TestImageViewerToolbarZoomAndStates(t *testing.T) {
	src := encodeTestPNG(t, 120, 80)
	w, h, ok := design.ImageSourceDims(src)
	if !ok || w != 120 || h != 80 {
		t.Fatalf("ImageSourceDims = (%v, %v, %v), want (120, 80, true)", w, h, ok)
	}
	if got := ide.ImageFormatLabel("photo.jpeg"); got != "JPG" {
		t.Fatalf("ImageFormatLabel(photo.jpeg) = %q, want JPG", got)
	}

	zoom := myui.NewSignal[float32](0)
	var zoomOutHit, zoomInHit, copyHit, lightboxHit, revealHit bool
	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			ide.ImageViewer(design.LightPalette, ide.ImageViewerProps{
				Path:        "assets/preview.png",
				Title:       "preview.png",
				Width:       w,
				Height:      h,
				HasDims:     true,
				SizeLabel:   "1.2 KB",
				Zoom:        zoom.Get(),
				Image:       src,
				CanCopy:     true,
				CanLightbox: true,
				CanReveal:   true,
				OnZoomOut: func() {
					zoomOutHit = true
					zoom.Set(0.75)
				},
				OnToggleZoom: func() {
					if zoom.Peek() <= 0 {
						zoom.Set(1.0)
					} else {
						zoom.Set(0)
					}
				},
				OnZoomIn: func() {
					zoomInHit = true
					zoom.Set(1.25)
				},
				OnCopyImage:      func() { copyHit = true },
				OnOpenLightbox:   func() { lightboxHit = true },
				OnRevealInFinder: func() { revealHit = true },
			})
		})
	}, 640, 480)
	defer tester.Close()
	tester.Frame()

	for _, lbl := range []string{
		"projects-image-zoom-in",
		"projects-image-zoom-out",
		"projects-image-zoom-reset",
		"projects-image-copy",
		"projects-image-lightbox",
		"projects-image-reveal",
	} {
		if err := tester.Click(lbl); err != nil {
			t.Fatalf("click %s: %v", lbl, err)
		}
		tester.Frame()
	}
	if !zoomOutHit || !zoomInHit || !copyHit || !lightboxHit || !revealHit {
		t.Fatalf("expected all image viewer callbacks fired: out=%v in=%v copy=%v lb=%v rev=%v",
			zoomOutHit, zoomInHit, copyHit, lightboxHit, revealHit)
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func TestRightHubChromeTabBarGitSubBarAndEmptyState(t *testing.T) {
	var pickedTab, pickedGitTab, openedEdited string
	collapsed, initGit := false, false

	tester := myui.NewTester(func() {
		myui.Column().Children(func() {
			ide.RightHubTabBar(design.LightPalette, ide.RightHubTabBarProps{
				ActiveTab:    ide.HubTabFiles,
				ChangedCount: 3,
				OnSelectTab:  func(tabID string) { pickedTab = tabID },
				OnCollapse:   func() { collapsed = true },
			})
			ide.GitSubBar(design.LightPalette, ide.GitSubBarProps{
				ActiveTab:   ide.HubTabChanges,
				OnSelectTab: func(tabID string) { pickedGitTab = tabID },
			})
			ide.EditedFilesList(design.LightPalette, ide.EditedFilesListProps{
				Files:      []ide.EditedFileItem{{Path: "gui/components/ide/hub_chrome.go", Added: 12, Removed: 2}},
				OnOpenFile: func(path string) { openedEdited = path },
			})
			ide.NonGitEmptyState(design.LightPalette, ide.NonGitEmptyStateProps{
				Label:     "projects-companion-diff",
				OnInitGit: func() { initGit = true },
			})
		})
	}, 640, 560)
	defer tester.Close()
	tester.Frame()

	for _, lbl := range []string{
		"right-tab-changes",
		"collapse-right-pane",
		"right-tab-commits",
		"traj-file-hub-chrome-go",
		"projects-git-init",
	} {
		if err := tester.Click(lbl); err != nil {
			t.Fatalf("click %s: %v", lbl, err)
		}
		tester.Frame()
	}
	if pickedTab != ide.HubTabChanges || !collapsed || pickedGitTab != ide.HubTabCommits || openedEdited != "gui/components/ide/hub_chrome.go" || !initGit {
		t.Fatalf("unexpected chrome callbacks: tab=%q collapsed=%v gitTab=%q edited=%q init=%v",
			pickedTab, collapsed, pickedGitTab, openedEdited, initGit)
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func TestSourcePaneAndTerminalChrome(t *testing.T) {
	query := myui.NewSignal("hello")
	var prevHit, nextHit, closeSearchHit bool
	var openedImg, selectedTerm, closedTerm string
	var newTermHit, mdRendered bool

	tester := myui.NewTester(func() {
		myui.Column().Children(func() {
			ide.TerminalTabStrip(design.LightPalette, ide.TerminalTabStripProps{
				Tabs: []ide.TerminalTabItem{
					{TermID: "term-1", Title: "zsh 1"},
					{TermID: "term-2", Title: "zsh 2"},
				},
				ActiveTermID: "term-1",
				OnSelectTab:  func(id string) { selectedTerm = id },
				OnCloseTab:   func(id string) { closedTerm = id },
				OnNewTab:     func() { newTermHit = true },
			})
			ide.TerminalSearchBar(design.LightPalette, ide.TerminalSearchBarProps{
				Query:           query,
				ReadMatchStatus: func(_ string) (int, int) { return 1, 4 },
				OnPrev:          func() { prevHit = true },
				OnNext:          func() { nextHit = true },
				OnClose:         func() { closeSearchHit = true },
			})
			ide.TerminalImageBar(design.LightPalette, ide.TerminalImageBarProps{
				Images:      []ide.TerminalImageChip{{AbsPath: "/tmp/out.png"}},
				OnOpenImage: func(p string) { openedImg = p },
			})
			ide.TerminalEmptyState(design.LightPalette, ide.TerminalEmptyStateProps{
				StatusMessage: "Starting shell…",
			})
			ide.SourcePane(design.LightPalette, ide.SourcePaneProps{
				FilePath:       "README.md",
				Content:        "# Hello\n",
				RenderMarkdown: func(_ string) { mdRendered = true },
			})
		})
	}, 640, 720)
	defer tester.Close()
	tester.Frame()

	for _, lbl := range []string{
		"open-terminal-tab-term-2",
		"close-terminal-tab-term-2",
		"projects-terminal-new-tab",
		"projects-term-search-prev",
		"projects-term-search-next",
		"projects-term-search-close",
		"projects-term-image-chip-0",
		"projects-toggle-markdown",
	} {
		if err := tester.Click(lbl); err != nil {
			t.Fatalf("click %s: %v", lbl, err)
		}
		tester.Frame()
	}
	if selectedTerm != "term-2" || closedTerm != "term-2" || !newTermHit || !prevHit || !nextHit || !closeSearchHit || openedImg != "/tmp/out.png" || !mdRendered {
		t.Fatalf("unexpected callbacks: selTerm=%q closeTerm=%q newTerm=%v prev=%v next=%v closeSearch=%v img=%q md=%v",
			selectedTerm, closedTerm, newTermHit, prevHit, nextHit, closeSearchHit, openedImg, mdRendered)
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}
