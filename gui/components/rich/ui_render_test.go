package rich

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

func TestVvMarkdownHeadlessRenderAndInteractions(t *testing.T) {
	p := design.LightPalette
	dir := NewIssueDirectory()
	dir.Set([]IssueEntry{
		{Number: 7, Title: "Fix login timeout", Status: "in_progress"},
	})

	var (
		clickedIssue      uint32
		clickedMention    string
		clickedNoteID     string
		clickedLink       string
		toggledTaskIdx    = -1
		toggledTaskState  bool
		copiedCode        string
		clickedAttachment string
	)

	mdSource := strings.Join([]string{
		"# Sprint Report",
		"",
		"Working on #7 with @agent:laozhou and [[note:arch1|Architecture]]. Repeat #7 and see file:///tmp/demo.go:12.",
		"",
		"- [ ] Ship markdown renderer",
		"- [x] Verify pinyin table",
		"",
		"| Module | Status |",
		"| :--- | ---: |",
		"| rich | ready |",
		"",
		"```go",
		"package main",
		"func main() {}",
		"```",
		"",
		"```kpi",
		`{"items":[{"label":"Done","value":"12","delta":"+3","tone":"ok"}]}`,
		"```",
		"",
		"```callout",
		`{"tone":"tip","title":"Heads up","text":"All pure Go"}`,
		"```",
		"",
		"![Shot](/api/v1/attachment/att_42)",
	}, "\n")

	tester := myui.NewTester(func() {
		VvMarkdown(p, VvMarkdownProps{
			Source:         mdSource,
			Size:           MarkdownSizeDoc,
			Mentions:       true,
			Selectable:     true,
			Width:          640,
			IssueDirectory: dir,
			OnIssuePress: func(ev VvIssuePressEvent) {
				clickedIssue = ev.Number
			},
			OnMentionPress: func(ev VvMentionPressEvent) {
				clickedMention = ev.Name
			},
			OnNotePress: func(ev VvNotePressEvent) {
				clickedNoteID = ev.ID
			},
			OnLinkPress: func(ev VvLinkPressEvent) {
				clickedLink = ev.URL
			},
			OnTaskPress: func(ev VvTaskPressEvent) {
				toggledTaskIdx = ev.Index
				toggledTaskState = ev.Checked
			},
			OnCodeCopy: func(code string) {
				copiedCode = code
			},
			OnAttachmentPress: func(img VvMarkdownAttachmentImage) {
				clickedAttachment = img.ID
			},
		})
	}, 680, 900)

	if !tester.HasText("Sprint Report") {
		t.Fatalf("expected heading text 'Sprint Report', got texts=%v", tester.Texts())
	}
	if !tester.HasText("#7 Fix login timeout") {
		t.Fatalf("expected first issue chip '#7 Fix login timeout', got texts=%v", tester.Texts())
	}
	if !tester.HasText("Heads up") || !tester.HasText("12") {
		t.Fatalf("expected callout & KPI rendered, got texts=%v", tester.Texts())
	}

	if err := tester.Click("#7 Fix login timeout"); err != nil {
		t.Fatalf("click issue chip: %v", err)
	}
	if clickedIssue != 7 {
		t.Fatalf("expected clickedIssue=7, got %d", clickedIssue)
	}

	if err := tester.Click("@agent:laozhou"); err != nil {
		t.Fatalf("click mention: %v", err)
	}
	if clickedMention != "agent:laozhou" {
		t.Fatalf("expected clickedMention='agent:laozhou', got %q", clickedMention)
	}

	if err := tester.Click("Architecture"); err != nil {
		t.Fatalf("click note card: %v", err)
	}
	if clickedNoteID != "arch1" || clickedLink != "/notes/arch1" {
		t.Fatalf("expected note click arch1, got id=%q link=%q", clickedNoteID, clickedLink)
	}

	if err := tester.Click("demo.go (L12)"); err != nil {
		t.Fatalf("click file link: %v", err)
	}
	if clickedLink != "file:///tmp/demo.go:12" {
		t.Fatalf("expected file link click, got %q", clickedLink)
	}

	if err := tester.Click("task-0"); err != nil {
		t.Fatalf("click task checkbox: %v", err)
	}
	if toggledTaskIdx != 0 || !toggledTaskState {
		t.Fatalf("expected task 0 toggled true, got idx=%d checked=%v", toggledTaskIdx, toggledTaskState)
	}

	if err := tester.Click("Copy code"); err != nil {
		t.Fatalf("click copy code: %v", err)
	}
	if !strings.Contains(copiedCode, "package main") {
		t.Fatalf("expected copied code to contain 'package main', got %q", copiedCode)
	}

	if err := tester.Click("Shot"); err != nil {
		t.Fatalf("click attachment preview: %v", err)
	}
	if clickedAttachment != "att_42" {
		t.Fatalf("expected clickedAttachment='att_42', got %q", clickedAttachment)
	}

	// Render file hover card directly in headless tester.
	tmpFile := filepath.Join(t.TempDir(), "sample.go")
	_ = os.WriteFile(tmpFile, []byte("package demo\nfunc Hi() {}\n"), 0o600)
	parsed := ParsedFileURL{Path: tmpFile, Kind: FilePreviewCode}
	snap := InspectFilePreview(parsed)
	cardTester := myui.NewTester(func() {
		RenderFileHoverCard(p, parsed, snap)
	}, 360, 240)
	if !cardTester.HasText("sample.go") || !cardTester.HasText("package demo") {
		t.Fatalf("expected file hover card to render snippet, got texts=%v", cardTester.Texts())
	}
}

func TestVvMarkdownCalibratedTypographyAlertsAndCodeFold(t *testing.T) {
	// Verify calibrated heading hierarchy and tight display leading across all 3 presets.
	for _, sz := range []VvMarkdownSize{MarkdownSizeSm, MarkdownSizeBase, MarkdownSizeDoc} {
		if !(sz.HeadingPt(1) > sz.HeadingPt(2) && sz.HeadingPt(2) > sz.HeadingPt(3) && sz.HeadingPt(3) >= sz.BodyPt()) {
			t.Fatalf("heading hierarchy broken for size=%v", sz)
		}
		h1Ratio := sz.HeadingLineHeightPt(1) / sz.HeadingPt(1)
		h2Ratio := sz.HeadingLineHeightPt(2) / sz.HeadingPt(2)
		if h1Ratio < 1.15 || h1Ratio > 1.35 || h2Ratio < 1.20 || h2Ratio > 1.40 {
			t.Fatalf("heading line-height ratio out of calibrated range for size=%v: h1=%.2f h2=%.2f", sz, h1Ratio, h2Ratio)
		}
	}

	// Long 20-line code block should fold at 16 lines and expand via "code-more", and GitHub alert should preserve inline formatting.
	var codeLines []string
	for i := 1; i <= 20; i++ {
		codeLines = append(codeLines, "line_"+string(rune('a'+(i%26))))
	}
	src := strings.Join([]string{
		"> [!IMPORTANT]",
		"> Keep **bold** and `inline_code` intact.",
		"",
		"> Plain muted blockquote.",
		"",
		"```go",
		strings.Join(codeLines, "\n"),
		"```",
	}, "\n")

	tester := myui.NewTester(func() {
		VvMarkdown(design.LightPalette, VvMarkdownProps{
			Source:     src,
			Size:       MarkdownSizeBase,
			Selectable: true,
		})
	}, 680, 900)

	if !tester.HasText("IMPORTANT") || !tester.HasText("inline_code") || !tester.HasText("Plain muted blockquote.") {
		t.Fatalf("expected formatted alert and blockquote rendered, got texts=%v", tester.Texts())
	}
	if !tester.HasText("go · 20 lines") {
		t.Fatalf("expected calibrated code header 'go · 20 lines', got texts=%v", tester.Texts())
	}
	if err := tester.Click("code-more"); err != nil {
		t.Fatalf("click code-more fold toggle: %v", err)
	}
	if !tester.HasText("Show less") {
		t.Fatalf("expected expanded code block to show 'Show less', got texts=%v", tester.Texts())
	}
	if err := tester.Click("code-wrap"); err != nil {
		t.Fatalf("click code-wrap toggle: %v", err)
	}
	if !tester.HasText("Unwrap") {
		t.Fatalf("expected wrap toggle to switch to 'Unwrap', got texts=%v", tester.Texts())
	}

	// Verify local Markdown image renders a copy button that delivers raw image bytes to OnImageCopy.
	tmpDir := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(2, 2, color.RGBA{R: 120, G: 200, B: 80, A: 255})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	imgPath := filepath.Join(tmpDir, "preview.png")
	if err := os.WriteFile(imgPath, pngBuf.Bytes(), 0o600); err != nil {
		t.Fatalf("write png: %v", err)
	}
	var copiedImg []byte
	imgTester := myui.NewTester(func() {
		VvMarkdown(design.LightPalette, VvMarkdownProps{
			Source:  "![Preview](preview.png)",
			BaseDir: tmpDir,
			OnImageCopy: func(raw []byte) {
				copiedImg = raw
			},
		})
	}, 520, 320)
	waitLocalImageLoadsForTest()
	imgTester.Frame()
	if err := imgTester.Click("md-image-copy"); err != nil {
		t.Fatalf("click md-image-copy: %v", err)
	}
	if !bytes.Equal(copiedImg, pngBuf.Bytes()) {
		t.Fatalf("expected OnImageCopy to receive original PNG bytes, got %d bytes", len(copiedImg))
	}
}

func TestFileLinkImageHoverPreviewCardAndClick(t *testing.T) {
	imgPath := filepath.Join(t.TempDir(), "iphone-duo-farm.png")
	img := image.NewRGBA(image.Rect(0, 0, 120, 90))
	for y := range 90 {
		for x := range 120 {
			img.SetRGBA(x, y, color.RGBA{R: 72, G: 138, B: 88, A: 255})
		}
	}
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	fileURL := "file://" + filepath.ToSlash(imgPath)
	md := "- Pixelcore 2:1 等距江南像素农场（Metal 原生渲染）：[iphone-duo-farm.png](" + fileURL + ")"

	var openedURL string
	tt := myui.NewTester(func() {
		VvMarkdown(design.LightPalette, VvMarkdownProps{
			Source: md,
			Size:   MarkdownSizeBase,
			OnLinkPress: func(ev VvLinkPressEvent) {
				openedURL = ev.URL
			},
		})
	}, 720, 480)
	tt.Frame()

	if !tt.HasText("iphone-duo-farm.png") {
		t.Fatalf("expected rendered image link label iphone-duo-farm.png, got texts=%v", tt.Texts())
	}

	// Hover over the image link -> PreviewCard opens with IMG badge, 120×90 dimensions, and decoded image stage.
	if err := tt.Hover("iphone-duo-farm.png"); err != nil {
		t.Fatalf("hover image link: %v", err)
	}
	tt.Advance(300 * time.Millisecond)
	waitFileHoverLoadsForTest()
	tt.Advance(32 * time.Millisecond)
	tt.Frame()

	if !tt.HasText("IMG") {
		t.Fatalf("expected hover preview card to display IMG badge, got texts=%v", tt.Texts())
	}
	foundDims := false
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "120×90") {
			foundDims = true
			break
		}
	}
	if !foundDims {
		t.Fatalf("expected hover preview card to display 120×90 dimensions, got texts=%v", tt.Texts())
	}
	if _, ok := tt.Find("file-hover-image-open"); !ok {
		t.Fatalf("expected hover preview card to render clickable image preview stage")
	}

	// Clicking the hover preview card itself opens the file link.
	if err := tt.Click("file-hover-card"); err != nil {
		t.Fatalf("click file hover card: %v", err)
	}
	if openedURL != fileURL {
		t.Fatalf("expected hover card click OnLinkPress(%q), got %q", fileURL, openedURL)
	}

	// Clicking the inline link also triggers OnLinkPress with the intact file:// URL.
	openedURL = ""
	if err := tt.Click("iphone-duo-farm.png"); err != nil {
		t.Fatalf("click image link: %v", err)
	}
	if openedURL != fileURL {
		t.Fatalf("expected OnLinkPress(%q), got %q", fileURL, openedURL)
	}
}

func TestVvMarkdownCrossParagraphDragSelectionCopiesAllLines(t *testing.T) {
	tt := myui.NewTester(func() {
		VvMarkdown(design.LightPalette, VvMarkdownProps{
			Source:     "First alpha paragraph line.\n\nSecond beta paragraph line.\n\n- Third gamma list item",
			Size:       MarkdownSizeBase,
			Selectable: true,
		})
	}, 460, 260)
	defer tt.Close()
	tt.Frame()

	// Drag from the start of paragraph 1 down through the list item and press Cmd+C.
	tt.Drag(myui.Point{X: 4, Y: 10}, myui.Point{X: 220, Y: 110})
	tt.Frame()
	tt.Key(myui.Cmd, myui.KeyC)
	tt.Frame()

	got := tt.Clipboard()
	if !strings.Contains(got, "First alpha") || !strings.Contains(got, "Second beta") || !strings.Contains(got, "Third gamma") {
		t.Fatalf("expected cross-paragraph selection to copy all three lines, got %q", got)
	}
}
