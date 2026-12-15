package projects

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
)

func makeSamplePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{R: 72, G: 132, B: 196, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestOpenImageInRightCompanionPaneFromTerminalAndMemoryAttachment(t *testing.T) {
	repoDir := t.TempDir()
	extDir := t.TempDir()
	termImg := filepath.Join(extDir, "terminal-preview.png")
	raw := makeSamplePNG(t, 96, 64)
	if err := os.WriteFile(termImg, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	s := shell.NewShell(nil, platform.NewHost(), true)
	pg := New()
	repo := &RepoEntry{
		ID:   "repo-img",
		Name: "demo",
		Path: repoDir,
	}
	pg.mu.Lock()
	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	pg.RightPaneOpen = true
	pg.ActiveRightTab = RightTabTerminal
	pg.mu.Unlock()

	// 1. Terminal link click (outside repo root) switches from Terminal tab to Files image viewer.
	res, ok := shell.ResolveTerminalFileLink(termImg, repoDir, repoDir)
	if !ok || res.AbsPath != termImg {
		t.Fatalf("ResolveTerminalFileLink(%q) = (%+v, %v)", termImg, res, ok)
	}
	pg.openFileInPrimarySource(s, repo, res.TargetWithLine())

	pg.mu.Lock()
	gotTab := pg.ActiveRightTab
	gotActive := pg.ActiveOpenFile
	gotOpen := pg.RightPaneOpen
	var curFile *RightOpenFile
	for i := range pg.OpenFiles {
		if pg.OpenFiles[i].Path == gotActive {
			cp := pg.OpenFiles[i]
			curFile = &cp
		}
	}
	pg.mu.Unlock()

	if !gotOpen || gotTab != RightTabFiles {
		t.Fatalf("expected right pane open on RightTabFiles, got open=%v tab=%v", gotOpen, gotTab)
	}
	if curFile == nil || !curFile.IsImage || curFile.AbsPath != termImg || curFile.Content != "" {
		t.Fatalf("unexpected RightOpenFile for image: %+v", curFile)
	}

	// 2. Memory image attachment (user bubble thumbnail click) opens in the right companion pane.
	pg.openMemoryImageInPrimarySource(s, repo, "att-42", "pasted.png", raw)
	pg.mu.Lock()
	memActive := pg.ActiveOpenFile
	pg.mu.Unlock()
	imgKey := AttachmentImageKey("att-42")
	if memActive != imgKey.TabID() {
		t.Fatalf("expected ActiveOpenFile=%s, got %q", imgKey.TabID(), memActive)
	}
	cached := pg.loadOrGetRightImage(s, imgKey, "")
	if cached.errMsg != "" || cached.src == nil || !cached.hasDims || cached.width != 96 || cached.height != 64 {
		t.Fatalf("unexpected cached memory image: %+v", cached)
	}

	// 3. Tool output image path without :line is extracted as a clickable location chip.
	locs := chat.ExtractOutputFileLocations("Rendered screenshot -> "+termImg+"\nDone.", 6)
	if len(locs) != 1 || locs[0].Path != termImg || locs[0].Line != 0 || locs[0].Label != "terminal-preview.png" {
		t.Fatalf("unexpected ExtractOutputFileLocations for image: %+v", locs)
	}
}
