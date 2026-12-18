package rich

import (
	"bytes"
	"fmt"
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
	defer tester.Close()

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
	defer cardTester.Close()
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
	defer tester.Close()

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
	defer imgTester.Close()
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
	defer tt.Close()
	tt.Frame()

	if !tt.HasText("iphone-duo-farm.png") {
		t.Fatalf("expected rendered image link label iphone-duo-farm.png, got texts=%v", tt.Texts())
	}

	// Hover over the image link -> PreviewCard opens with IMG badge, 120×90 dimensions, and decoded image stage.
	if err := tt.Hover("iphone-duo-farm.png"); err != nil {
		t.Fatalf("hover image link: %v", err)
	}
	awaitFilePreview(t, tt, "file-hover-image-open")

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
	tt.Drag(myui.Point{X: 1, Y: 10}, myui.Point{X: 220, Y: 110})
	tt.Frame()
	tt.Key(myui.Cmd, myui.KeyC)
	tt.Frame()

	got := tt.Clipboard()
	if !strings.Contains(got, "alpha") || !strings.Contains(got, "Second beta") || !strings.Contains(got, "Third gamma") {
		t.Fatalf("expected cross-paragraph selection to copy all three lines, got %q", got)
	}
}

func TestFileLinkCodeHoverPreviewCardClipsLongLinesInsideBounds(t *testing.T) {
	deepDir := filepath.Join(t.TempDir(), "internal", "server", "svc", "channel")
	if err := os.MkdirAll(deepDir, 0o755); err != nil {
		t.Fatal(err)
	}
	goPath := filepath.Join(deepDir, "service.go")
	srcLines := []string{
		"package channel",
		"// Update modifies channel metadata in store.ChannelService and emits Outbox notifications across all active subscribers.",
		"func (c *Service) Update(ctx context.Context, req protocol.ChannelUpdateRequest) (*protocol.ChannelSummary, error) {",
		"\texisting, err := c.findChannel(ctx, req.ChannelID, protocol.CallerContext{Role: protocol.CallerUser})",
		"\tif err != nil {",
		"\t\treturn nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())",
		"\t}",
		"\tif existing == nil {",
		"\t\treturn nil, protocol.NewApiError(protocol.BizCodeChannelNotFound, \"channel does not exist in workspace\")",
		"\t}",
		"\treturn existing, nil",
		"}",
	}
	if err := os.WriteFile(goPath, []byte(strings.Join(srcLines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	fileURL := "file://" + filepath.ToSlash(goPath) + "#L3-L10"
	md := strings.Join([]string{
		"### 频道与驻场架构校验",
		"",
		"- **项目目录挂载** 已完成隔离校验",
		"- **权限与回环网关** 已接入统一鉴权",
		"- **码仓调研与 Issues 联动** 已全链路接通（常驻会话复用与自动上下文挂载）",
		"- **频道驻场会话**（码仓 + 常驻会话复用）",
		"- 迁移脚本 `014_channel_agent.up.sql`（`channel_agent_binding`）已落库",
		"- 在默认前提下通过 `orchestrator`（默认驻场 Agent）与 `researcher` 协同",
		"- 详见 [service.go](" + fileURL + ")。",
	}, "\n")

	for _, dark := range []bool{false, true} {
		pal := design.LightPalette
		if dark {
			pal = design.DarkPalette
		}
		tt := myui.NewTester(func() {
			VvMarkdown(pal, VvMarkdownProps{
				Source: md,
				Size:   MarkdownSizeBase,
			})
		}, 760, 420)
		defer tt.Close()
		tt.Frame()

		if err := tt.Hover("service.go"); err != nil {
			t.Fatalf("dark=%v hover service.go: %v", dark, err)
		}
		awaitFilePreview(t, tt, "file-hover-code")

		cardRect, ok := tt.Find("file-hover-card")
		if !ok {
			t.Fatalf("dark=%v expected file-hover-card to be open", dark)
		}
		if cardRect.W > fileHoverCodeCardMaxW+1 || cardRect.W < 360 {
			t.Fatalf("dark=%v expected code card width in [360, %.1f], got %.1f", dark, fileHoverCodeCardMaxW, cardRect.W)
		}
		codeRect, ok := tt.Find("file-hover-code")
		if !ok {
			t.Fatalf("dark=%v expected file-hover-code container", dark)
		}
		cardRight := cardRect.X + cardRect.W
		codeRight := codeRect.X + codeRect.W
		if codeRight > cardRight+0.5 {
			t.Fatalf("dark=%v code box right %.1f escaped card right %.1f", dark, codeRight, cardRight)
		}
		for i := range maxSnippetLines {
			rowLbl := fmt.Sprintf("file-hover-line-%d", i)
			rowRect, rok := tt.Find(rowLbl)
			if !rok {
				t.Fatalf("dark=%v missing %s", dark, rowLbl)
			}
			if rowRect.X+rowRect.W > codeRight+0.5 {
				t.Fatalf("dark=%v %s right %.1f escaped code box right %.1f", dark, rowLbl, rowRect.X+rowRect.W, codeRight)
			}
			txtLbl := fmt.Sprintf("file-hover-text-%d", i)
			txtRect, tok := tt.Find(txtLbl)
			if !tok {
				t.Fatalf("dark=%v missing %s", dark, txtLbl)
			}
			if txtRect.X+txtRect.W > rowRect.X+rowRect.W+0.5 {
				t.Fatalf("dark=%v %s right %.1f escaped row right %.1f (card right %.1f)", dark, txtLbl, txtRect.X+txtRect.W, rowRect.X+rowRect.W, cardRight)
			}
		}
		if dirRect, dok := tt.Find("file-hover-dir"); dok {
			if dirRect.X+dirRect.W > cardRight+0.5 {
				t.Fatalf("dark=%v file-hover-dir right %.1f escaped card right %.1f", dark, dirRect.X+dirRect.W, cardRight)
			}
		}
	}
}

// Worker completion precedes delivery to the UI. Pump frames until the
// requested preview is visible without advancing the hover clock again.
func awaitFilePreview(t *testing.T, tt *myui.Tester, label string) {
	t.Helper()
	tt.Advance(300 * time.Millisecond)
	tt.Advance(32 * time.Millisecond)
	deadline := time.Now().Add(2 * time.Second)
	for {
		tt.Frame()
		if _, ok := tt.Find(label); ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("preview %q did not render: %v", label, tt.Texts())
		}
		time.Sleep(time.Millisecond)
	}
}

func TestVvMarkdownListBulletAlignsWithFileLink(t *testing.T) {
	md := "- [agent.go](file:///tmp/agent.go#L1-L2) & [MarshalJSON](file:///tmp/agent.go#L10-L20)：给 `Agent.MarshalJSON()` 自动补齐空字段\n"
	tester := myui.NewTester(func() {
		VvMarkdown(design.LightPalette, VvMarkdownProps{
			Source:      md,
			Size:        MarkdownSizeBase,
			Width:       460,
			OnLinkPress: func(VvLinkPressEvent) {},
		})
	}, 500, 200)
	defer tester.Close()
	tester.Frame()

	bullet, ok := tester.Find("•")
	if !ok {
		t.Fatalf("expected bullet marker")
	}
	link, ok := tester.Find("agent.go")
	if !ok {
		t.Fatalf("expected file link 'agent.go'")
	}
	if link.H > MarkdownSizeBase.LineHeightPt() {
		t.Fatalf("file link height %.1f exceeds body line height %.1f", link.H, MarkdownSizeBase.LineHeightPt())
	}
	bulletMid := bullet.Y + bullet.H/2
	linkMid := link.Y + link.H/2
	delta := bulletMid - linkMid
	if delta < 0 {
		delta = -delta
	}
	if delta > 1.5 {
		t.Fatalf("bullet midY=%.2f misaligned with file link midY=%.2f (delta=%.2f; bullet=%+v link=%+v)", bulletMid, linkMid, delta, bullet, link)
	}
}
