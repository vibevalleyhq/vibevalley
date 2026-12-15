package projects

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestChatUIDropFilesFoldersDocumentsImagesAndLargeFiles(t *testing.T) {
	pg, s, stub := newSeededProjectsHarness(t)
	repoDir := initTempGitRepoUX(t)

	// Create workspace folder, code file, image, documents, external spaced file, and a >10MiB large PDF.
	subDir := filepath.Join(repoDir, "pkg", "engine")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatalf("mkdir subDir: %v", err)
	}
	codeFile := filepath.Join(subDir, "scene.go")
	if err := os.WriteFile(codeFile, []byte("package engine\n"), 0o644); err != nil {
		t.Fatalf("write scene.go: %v", err)
	}

	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{R: 32, G: 140, B: 240, A: 255})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	pngPath := filepath.Join(repoDir, "preview.png")
	if err := os.WriteFile(pngPath, pngBuf.Bytes(), 0o644); err != nil {
		t.Fatalf("write preview.png: %v", err)
	}

	pdfPath := filepath.Join(repoDir, "design-spec.pdf")
	if err := os.WriteFile(pdfPath, []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\n"), 0o644); err != nil {
		t.Fatalf("write design-spec.pdf: %v", err)
	}
	mdPath := filepath.Join(repoDir, "notes.md")
	if err := os.WriteFile(mdPath, []byte("# Design Notes\n\nDetails here.\n"), 0o644); err != nil {
		t.Fatalf("write notes.md: %v", err)
	}

	extDir := filepath.Join(t.TempDir(), "Folder With Spaces")
	if err := os.MkdirAll(extDir, 0o755); err != nil {
		t.Fatalf("mkdir extDir: %v", err)
	}
	extLogFile := filepath.Join(extDir, "trace output.log")
	if err := os.WriteFile(extLogFile, []byte("2026-12-15 INFO ready\n"), 0o644); err != nil {
		t.Fatalf("write extLogFile: %v", err)
	}

	// Sparse >10 MiB large PDF file ("大文件只要路径").
	largePDF := filepath.Join(repoDir, "huge_bundle.pdf")
	f, err := os.Create(largePDF)
	if err != nil {
		t.Fatalf("create huge_bundle.pdf: %v", err)
	}
	if err := f.Truncate(MaxDropAttachmentBytes + (2 << 20)); err != nil {
		_ = f.Close()
		t.Fatalf("truncate huge_bundle.pdf: %v", err)
	}
	_ = f.Close()

	var uploaded []protocol.AttachmentUpload
	stub.callFn = func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.EndpointAttachmentCreate.Op() {
			var req protocol.AttachmentUpload
			if err := json.Unmarshal(payload, &req); err != nil {
				t.Fatalf("unmarshal AttachmentUpload: %v", err)
			}
			uploaded = append(uploaded, req)
			resp, _ := json.Marshal(protocol.Attachment{
				Id:   fmt.Sprintf("att-%d", len(uploaded)),
				Name: req.Name,
				Type: req.Type,
				Size: int64(len(req.Data)),
			})
			return bridge.CallReply{Payload: resp}, nil
		}
		return bridge.CallReply{}, nil
	}

	repo := BuildRepoEntry("demo", repoDir, nil, nil)
	repo.Tree = []widgets.TreeItemNode{
		{
			ID:    "pkg",
			Label: "pkg",
			Icon:  "folder",
			Children: []widgets.TreeItemNode{
				{ID: "pkg/engine", Label: "engine", Icon: "folder"},
			},
		},
		{ID: "main.go", Label: "main.go", Icon: "file"},
	}
	repo.TreeLoaded = true
	repo.Layout.OpenChatSession("sess-drop", "antigravity", repoDir, new("Drop Test"))
	if tab, ok := repo.Layout.FindChatBySessionID("sess-drop"); ok {
		repo.Layout.Activate(tab)
	}

	pg.mu.Lock()
	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	pg.RightPaneOpen = true
	pg.ActiveRightTab = RightTabFiles
	pg.ExpandedTreeDirs["pkg"] = true
	pg.SessionEventsLoaded["sess-drop"] = true
	pg.restoreSessionUILocked(SessionKey("sess-drop"), "antigravity")
	pg.mu.Unlock()

	tt := myui.NewTester(func() {
		myui.Box().
			Style(style.Width(style.Percent(100)), style.Height(style.Percent(100))).
			Children(func() {
				pg.Render(s)
			})
	}, 1280, 820)
	defer tt.Close()

	tt.Frame()

	feedRect, ok := tt.Find("chat-feed-viewport")
	if !ok {
		t.Fatalf("expected chat-feed-viewport mounted")
	}
	composerRect, ok := tt.Find("chat-composer-card")
	if !ok {
		t.Fatalf("expected chat-composer-card mounted")
	}
	feedPoint := myui.Point{X: feedRect.X + 40, Y: feedRect.Y + 40}
	composerPoint := composerRect.Center()

	// 1. Hover feedback switches cleanly between outer session feed and inner composer card.
	if !tt.DragFiles(feedPoint) {
		t.Fatalf("expected session feed viewport to accept dragged files")
	}
	tt.Frame()
	if _, ok := tt.Find("chat-session-drop-overlay"); !ok {
		t.Fatalf("expected chat-session-drop-overlay while dragging over chat feed")
	}

	if !tt.DragFiles(composerPoint) {
		t.Fatalf("expected composer card to accept dragged files")
	}
	tt.Frame()
	if _, ok := tt.Find("chat-session-drop-overlay"); ok {
		t.Fatalf("expected session overlay to yield when hovering directly over inner composer card")
	}
	if _, ok := tt.Find("chat-composer-drop-hint"); !ok {
		t.Fatalf("expected chat-composer-drop-hint while hovering over composer card")
	}
	tt.DragFilesOut()
	tt.Frame()

	// 2. Drop Folder + Workspace Code File + External Spaced File -> @path mentions only (0 uploads).
	if !tt.DropFiles(feedPoint, subDir, codeFile, extLogFile) {
		t.Fatalf("expected DropFiles onto feed viewport to succeed")
	}
	tt.Frame()
	if len(uploaded) != 0 {
		t.Fatalf("expected 0 attachment uploads for folders & regular files, got %d", len(uploaded))
	}
	draft := pg.ChatDraft.Peek()
	for _, want := range []string{
		"@pkg/engine/",
		"@pkg/engine/scene.go",
		fmt.Sprintf("@%q", filepath.ToSlash(extLogFile)),
	} {
		if !strings.Contains(draft, want) {
			t.Fatalf("expected draft %q to contain %q", draft, want)
		}
	}

	// 3. Drop Image + PDF Document + Markdown Document -> uploaded as rich attachments with thumbnail & doc cards.
	if !tt.DropFiles(composerPoint, pngPath, pdfPath, mdPath) {
		t.Fatalf("expected DropFiles of image & documents onto composer to succeed")
	}
	tt.Frame()
	if len(uploaded) != 3 {
		t.Fatalf("expected 3 attachment.create calls for image + pdf + md, got %d", len(uploaded))
	}
	if uploaded[0].Type != "image/png" || uploaded[1].Type != "application/pdf" || uploaded[2].Type != "text/markdown" {
		t.Fatalf("unexpected uploaded MIME types: %q, %q, %q", uploaded[0].Type, uploaded[1].Type, uploaded[2].Type)
	}
	if _, ok := tt.Find("chat-att-thumb-0"); !ok {
		t.Fatalf("expected image thumbnail chat-att-thumb-0 in composer")
	}
	if _, ok := tt.Find("chat-att-doc-1"); !ok {
		t.Fatalf("expected PDF document card chat-att-doc-1 in composer")
	}
	if _, ok := tt.Find("chat-att-doc-2"); !ok {
		t.Fatalf("expected Markdown document card chat-att-doc-2 in composer")
	}

	// 4. Drop >10 MiB Large PDF -> 0 new uploads, linked by @path only ("大文件只要路径").
	if !tt.DropFiles(composerPoint, largePDF) {
		t.Fatalf("expected DropFiles of large PDF to succeed")
	}
	tt.Frame()
	if len(uploaded) != 3 {
		t.Fatalf("expected large PDF (>10MiB) NOT to trigger attachment.create, got %d uploads", len(uploaded))
	}
	if !strings.Contains(pg.ChatDraft.Peek(), "@huge_bundle.pdf") {
		t.Fatalf("expected large PDF to insert @huge_bundle.pdf path reference, got draft %q", pg.ChatDraft.Peek())
	}

	// 5. In-app drag from Right-Hub FilesPane tree node directly into ChatUI.
	if err := tt.Click("header-toggle-right-pane"); err != nil {
		t.Fatalf("click header-toggle-right-pane: %v", err)
	}
	tt.Frame()
	treeRow, ok := tt.Find("tree-node-main-go")
	if !ok {
		t.Fatalf("expected right-hub file tree row tree-node-main-go mounted")
	}
	composerRect, ok = tt.Find("chat-composer-card")
	if !ok {
		t.Fatalf("expected chat-composer-card mounted after opening right pane")
	}
	tt.Drag(treeRow.Center(), composerRect.Center())
	tt.Frame()
	if !strings.Contains(pg.ChatDraft.Peek(), "@main.go") {
		t.Fatalf("expected dragging tree-node-main-go into ChatUI to insert @main.go, got %q", pg.ChatDraft.Peek())
	}

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("untracked=%v static=%v", tt.Untracked(), tt.StaticEffects())
	}
}
