package rich

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/genui"
	"vibevalley.dev/vibevalley/kit/js"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

func TestVvMarkdownHeadlessRenderAndInteractions(t *testing.T) {
	p := components.LightPalette
	dir := NewIssueDirectory()
	dir.Set([]protocol.Issue{
		{Number: 7, Title: "Fix login timeout", Status: protocol.IssueStatusInProgress},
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
		VvMarkdown(components.LightPalette, VvMarkdownProps{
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
		VvMarkdown(components.LightPalette, VvMarkdownProps{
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

func TestVvGenUiStreamingInteractiveAndFallback(t *testing.T) {
	p := components.DarkPalette
	sess := NewGenUiSession()

	jsonl := strings.Join([]string{
		`{"op":"title","title":"Budget Planner","subtitle":"Live model"}`,
		`{"op":"state_init","state":{"rate":10,"tab":"overview","tier":"pro","rows":[{"k":"Status","v":"OK"}]}}`,
		`{"op":"set_node","node":{"id":"m1","kind":"metric","label":"Total","value":"=rate * 10"}}`,
		`{"op":"set_node","node":{"id":"s1","kind":"slider","bind":"rate","label":"Rate","min":0,"max":100,"step":5,"unit":"%"}}`,
		`{"op":"set_node","node":{"id":"sel1","kind":"select","bind":"tier","label":"Tier","options":[{"value":"free","label":"Free"},{"value":"pro","label":"Pro"}]}}`,
		`{"op":"set_node","node":{"id":"t1","kind":"table","columns":[{"key":"k","label":"Metric"},{"key":"v","label":"Value"}],"rows":"=rows"}}`,
		`{"op":"set_node","node":{"id":"ch1","kind":"chart","title":"Trend","source":{"mode":"reactive","chart_kind":"bar","categories":["Q1","Q2"],"series":[{"name":"Rev","values":"=[rate * 10, rate * 20]"}]}}}`,
		`{"op":"set_node","node":{"id":"tabs1","kind":"tabs","bind":"tab","tabs":[{"id":"overview","label":"Overview","children":["m1","ch1"]},{"id":"details","label":"Details","children":["t1"]}]}}`,
		`{"op":"set_node","root":true,"node":{"id":"root","kind":"stack","direction":"vertical","gap":8,"children":["tabs1","s1","sel1"]}}`,
		`{"op":"done"}`,
	}, "\n")

	// Stream in two chunks first: progressive first node renders immediately, then full root replaces it.
	before, _, _ := strings.Cut(jsonl, `{"op":"set_node","node":{"id":"sel1"`)
	if !sess.Sync(before, true, nil) {
		t.Fatalf("expected streaming chunk Sync to report change")
	}
	if r := sess.Resolve().Root; r == nil || r.ID != "m1" {
		t.Fatalf("expected progressive first node m1 while streaming, got %+v", r)
	}

	var actions []VvGenUiActionEvent
	tester := myui.NewTester(func() {
		VvGenUi(p, VvGenUiProps{
			Session:   sess,
			Spec:      jsonl,
			Streaming: false,
			Width:     600,
			OnAction: func(ev VvGenUiActionEvent) {
				actions = append(actions, ev)
			},
		})
	}, 640, 960)

	if !tester.HasText("Budget Planner") || !tester.HasText("100") {
		t.Fatalf("expected title 'Budget Planner' and metric '100', got texts=%v", tester.Texts())
	}

	// Click "+" button on slider: rate 10 -> 15, Total 100 -> 150.
	if err := tester.Click("+"); err != nil {
		t.Fatalf("click slider +: %v", err)
	}
	if len(actions) == 0 || actions[len(actions)-1].Payload != "rate=15" {
		t.Fatalf("expected rate=15 action, got %+v", actions)
	}
	if !tester.HasText("150") {
		t.Fatalf("expected reactive metric to update to 150, got texts=%v", tester.Texts())
	}

	// Click "Free" select pill.
	if err := tester.Click("Free"); err != nil {
		t.Fatalf("click select Free: %v", err)
	}
	if actions[len(actions)-1].Payload != "tier=free" {
		t.Fatalf("expected tier=free action, got %+v", actions[len(actions)-1])
	}

	// Switch to Details tab and verify table renders.
	if err := tester.Click("Details"); err != nil {
		t.Fatalf("click Details tab: %v", err)
	}
	if !tester.HasText("Status") || !tester.HasText("OK") {
		t.Fatalf("expected table in Details tab, got texts=%v", tester.Texts())
	}

	// External state update.
	if !sess.Sync(jsonl, false, map[string]genui.StateValue{"rate": genui.MustNumberValue(25)}) {
		t.Fatalf("expected Sync with external state to report change")
	}

	// Error fallback rendering on malformed spec.
	errTester := myui.NewTester(func() {
		VvGenUi(p, VvGenUiProps{
			Spec:      "{invalid jsonl",
			Streaming: false,
			Width:     480,
		})
	}, 520, 300)
	if !errTester.HasText("line 1:") {
		t.Fatalf("expected GenUI error readout, got texts=%v", errTester.Texts())
	}
}

func TestVvWidgetSandboxDeterminismInteractionAndFaults(t *testing.T) {
	ctx := context.Background()
	ctxInfo := BuildWidgetContext(`{"step":2}`, `{"note":{"id":"n1"}}`, false, false)

	// 1. ESM-style widget with state updates, action emit, and deterministic Date/Math.random.
	src := `
export function render(state, ctx) {
  const count = state.get("count", 10);
  const step = (ctx.props && ctx.props.step) || 1;
  return vv.ui.Card({ title: "Counter", subtitle: "now=" + Date.now() }, [
    vv.ui.Metric({ label: "Count", value: String(count), delta: "+" + step }),
    vv.ui.Row({ gap: 8 }, [
      vv.ui.Button({
        label: "Increment",
        tone: "accent",
        onPress: () => {
          state.set("count", count + step);
          vv.action.copy("count=" + (count + step));
        }
      }),
      vv.ui.Canvas2D({
        width: 120,
        height: 40,
        commands: [{ op: "rect", x: 4, y: 4, w: 40, h: 20, fill: "#4d7a2a" }]
      })
    ])
  ]);
}
`
	lim := DefaultWidgetLimits()
	lim.Deterministic = &js.DeterministicConfig{StartTimeMs: 1700000000000, Seed: 42}

	out1, fault := EvalWidgetRender(ctx, src, nil, ctxInfo, lim)
	if fault != nil {
		t.Fatalf("unexpected fault: %v", fault)
	}
	if out1.Tree.Kind != "card" || out1.Tree.Title != "Counter" || out1.Tree.Subtitle != "now=1700000000000" {
		t.Fatalf("unexpected widget tree: %+v", out1.Tree)
	}

	// Headless UI interaction via VvWidget + myui.NewTester.
	sess := NewWidgetSession(nil)
	var stateEvents []VvWidgetStateEvent
	var actionEvents []VvWidgetActionEvent
	p := components.LightPalette

	tester := myui.NewTester(func() {
		VvWidget(p, VvWidgetProps{
			WidgetID:  "w_counter",
			Title:     "Counter",
			Source:    src,
			PropsJSON: `{"step":3}`,
			Session:   sess,
			Limits:    &lim,
			Width:     480,
			OnStateChange: func(ev VvWidgetStateEvent) {
				stateEvents = append(stateEvents, ev)
			},
			OnAction: func(ev VvWidgetActionEvent) {
				actionEvents = append(actionEvents, ev)
			},
		})
	}, 520, 400)

	if !tester.HasText("Counter") || !tester.HasText("10") {
		t.Fatalf("expected Counter and initial 10, got texts=%v", tester.Texts())
	}

	if err := tester.Click("Increment"); err != nil {
		t.Fatalf("click Increment: %v", err)
	}
	if len(stateEvents) != 1 || !strings.Contains(stateEvents[0].StateJSON, `"count":13`) {
		t.Fatalf("expected state event with count=13, got %+v", stateEvents)
	}
	if len(actionEvents) != 1 || actionEvents[0].Action != "copy" || actionEvents[0].Payload.Text != "count=13" {
		t.Fatalf("expected copy action with count=13, got %+v", actionEvents)
	}
	if !tester.HasText("13") {
		t.Fatalf("expected updated count '13' rendered, got texts=%v", tester.Texts())
	}

	// 2. Fault boundary checks: EmptySource, Syntax, Security (import), Timeout, OOM.
	if _, f := EvalWidgetRender(ctx, "   ", nil, ctxInfo, lim); f == nil || f.Kind != FaultEmptySource {
		t.Fatalf("expected FaultEmptySource, got %v", f)
	}
	if _, f := EvalWidgetRender(ctx, "function render( { broken", nil, ctxInfo, lim); f == nil || f.Kind != FaultSyntax {
		t.Fatalf("expected FaultSyntax, got %v", f)
	}
	if _, f := EvalWidgetRender(ctx, `import fs from "fs";`, nil, ctxInfo, lim); f == nil || f.Kind != FaultSecurity {
		t.Fatalf("expected FaultSecurity, got %v", f)
	}
	fastLim := DefaultWidgetLimits()
	fastLim.Timeout = 15 * time.Millisecond
	if _, f := EvalWidgetRender(ctx, `function render() { while (true) {} }`, nil, ctxInfo, fastLim); f == nil || f.Kind != FaultTimeout {
		t.Fatalf("expected FaultTimeout, got %v", f)
	}
	oomLim := DefaultWidgetLimits()
	oomLim.Timeout = 2 * time.Second
	if _, f := EvalWidgetRender(ctx, `function render() { return vv.ui.Text({ value: "a".repeat(2000000) }); }`, nil, ctxInfo, oomLim); f == nil || f.Kind != FaultOutOfMemory {
		t.Fatalf("expected FaultOutOfMemory, got %v", f)
	}

	// Verify ambient IO globals are blocked.
	if _, f := EvalWidgetRender(ctx, `function render() { if (typeof fetch !== "undefined" || typeof process !== "undefined") throw new Error("leaked"); return vv.ui.Text({ value: "safe" }); }`, nil, ctxInfo, lim); f != nil {
		t.Fatalf("expected ambient IO globals blocked, got %v", f)
	}

	// Fault boundary card renders and triggers askAgentFix + resetState in headless Tester.
	var faultAction string
	faultTester := myui.NewTester(func() {
		VvWidget(p, VvWidgetProps{
			WidgetID: "w_bad",
			Title:    "Broken",
			Source:   "function render() { throw new Error('boom'); }",
			OnAction: func(ev VvWidgetActionEvent) {
				faultAction = ev.Action
			},
		})
	}, 480, 260)
	faultTester.SetLocale("en")
	if !faultTester.HasText("RuntimeError") {
		t.Fatalf("expected RuntimeError badge on fault card, got texts=%v", faultTester.Texts())
	}
	if err := faultTester.Click("Ask Agent to Fix"); err != nil {
		t.Fatalf("click Ask Agent to Fix: %v", err)
	}
	faultTester.SetLocale("")
	if faultAction != "askAgentFix" {
		t.Fatalf("expected askAgentFix action, got %q", faultAction)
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
		VvMarkdown(components.LightPalette, VvMarkdownProps{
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

	// Clicking the inline link triggers OnLinkPress with the intact file:// URL.
	if err := tt.Click("iphone-duo-farm.png"); err != nil {
		t.Fatalf("click image link: %v", err)
	}
	if openedURL != fileURL {
		t.Fatalf("expected OnLinkPress(%q), got %q", fileURL, openedURL)
	}
}
