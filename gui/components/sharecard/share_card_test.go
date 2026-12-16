package sharecard

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

func makeSyntheticPhotoPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x * 255) / max(1, w-1)),
				G: uint8((y * 255) / max(1, h-1)),
				B: 180,
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode synthetic photo: %v", err)
	}
	return buf.Bytes()
}

func TestShareCardRenderAllTemplatesAndWatermarkPNG(t *testing.T) {
	photo := makeSyntheticPhotoPNG(t, 160, 120)

	cases := []struct {
		name string
		cfg  ShareCardConfig
	}{
		{
			name: "paper-text-only",
			cfg: ShareCardConfig{
				Text:             "好的工具像一张温润的宣纸，让人专注在思考本身。",
				SourceLabel:      "vibevalley",
				ModelLabel:       "Antigravity",
				Style:            ShareCardStylePaper,
				Aspect:           ShareCardAspectAuto,
				ShowText:         true,
				ShowWatermarkBar: true,
				ShowMeta:         true,
			},
		},
		{
			name: "camera-white-watermark-image-only",
			cfg: ShareCardConfig{
				ImageRaw:         photo,
				ImageName:        "sunset.png",
				SourceLabel:      "vibevalley",
				ModelLabel:       "Antigravity",
				Style:            ShareCardStyleCamera,
				Aspect:           ShareCardAspectPortrait,
				CameraDarkFrame:  false,
				ShowImage:        true,
				ShowWatermarkBar: true,
				ShowMeta:         true,
			},
		},
		{
			name: "camera-dark-watermark-text-and-image",
			cfg: ShareCardConfig{
				Text:             "图文混排 + 暗夜徕卡水印相框",
				ImageRaw:         photo,
				ImageName:        "night.png",
				SourceLabel:      "#general",
				AuthorLabel:      "沈括",
				Style:            ShareCardStyleCamera,
				Aspect:           ShareCardAspectSquare,
				CameraDarkFrame:  true,
				ShowText:         true,
				ShowImage:        true,
				ShowWatermarkBar: true,
				ShowMeta:         true,
			},
		},
		{
			name: "aurora-text-and-image",
			cfg: ShareCardConfig{
				Text:             "极光画布模板测试",
				ImageRaw:         photo,
				Style:            ShareCardStyleAurora,
				Aspect:           ShareCardAspectWide,
				ShowText:         true,
				ShowImage:        true,
				ShowWatermarkBar: true,
				ShowMeta:         true,
			},
		},
		{
			name: "obsidian-text-only",
			cfg: ShareCardConfig{
				Text:             "CGO_ENABLED=0 pure Go 120fps native AI workbench.",
				SourceLabel:      "core-gateway",
				ModelLabel:       "Claude",
				Style:            ShareCardStyleObsidian,
				Aspect:           ShareCardAspectAuto,
				ShowText:         true,
				ShowWatermarkBar: true,
				ShowMeta:         true,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, pxW, pxH, err := RenderShareCardPNG(tc.cfg)
			if err != nil {
				t.Fatalf("RenderShareCardPNG(%s): %v", tc.name, err)
			}
			if pxW < 1080 || pxH < 600 {
				t.Fatalf("expected 2x Retina PNG dimensions >= 1080x600, got %dx%d", pxW, pxH)
			}
			decoded, err := png.Decode(bytes.NewReader(raw))
			if err != nil {
				t.Fatalf("png.Decode: %v", err)
			}
			b := decoded.Bounds()
			first := decoded.At(b.Min.X, b.Min.Y)
			nonUniform := false
			for y := b.Min.Y; y < b.Max.Y && !nonUniform; y += max(1, b.Dy()/16) {
				for x := b.Min.X; x < b.Max.X; x += max(1, b.Dx()/16) {
					if decoded.At(x, y) != first {
						nonUniform = true
						break
					}
				}
			}
			if !nonUniform {
				t.Fatalf("expected rendered share card %s to have non-uniform pixels", tc.name)
			}
		})
	}
}

func TestShareCardStudioModalInteractiveAndExport(t *testing.T) {
	var clipText string
	var clipPNG []byte
	st := NewStudio(HostHooks{
		Locale: func() string { return "zh" },
		WriteClipboardText: func(s string) error {
			clipText = s
			return nil
		},
		WriteClipboardPNG: func(b []byte) error {
			clipPNG = append([]byte(nil), b...)
			return nil
		},
	})
	t.Cleanup(st.Close)

	photo := makeSyntheticPhotoPNG(t, 120, 90)
	st.Open(ShareCardConfig{
		Text:        "选中一段文字，一键生成有格调的 VibeValley 分享卡片。",
		ImageRaw:    photo,
		ImageName:   "demo.png",
		SourceLabel: "vibevalley",
		ModelLabel:  "Antigravity",
	})

	p := design.LightPalette
	tester := myui.NewTester(func() {
		myui.Box().Style(style.Position(style.Relative), style.Width(1280), style.Height(860)).Children(func() {
			st.RenderModal(p)
		})
	}, 1280, 860)
	defer tester.Close()
	tester.Frame()

	if _, ok := tester.Find("share-card-studio-modal"); !ok {
		t.Fatalf("expected share-card-studio-modal to be open")
	}

	if err := tester.Click("share-style-camera"); err != nil {
		t.Fatalf("click share-style-camera: %v", err)
	}
	tester.Frame()
	if err := tester.Click("share-camera-frame-toggle"); err != nil {
		t.Fatalf("click share-camera-frame-toggle: %v", err)
	}
	tester.Frame()
	if err := tester.Click("share-aspect-portrait"); err != nil {
		t.Fatalf("click share-aspect-portrait: %v", err)
	}
	tester.Frame()

	// Copy Retina PNG to clipboard and verify valid PNG bytes.
	clipPNG = nil
	if err := tester.Click("share-export-copy-png"); err != nil {
		t.Fatalf("click share-export-copy-png: %v", err)
	}
	tester.Frame()
	if len(clipPNG) == 0 {
		t.Fatalf("expected share-export-copy-png to write PNG to clipboard")
	}
	if _, err := png.Decode(bytes.NewReader(clipPNG)); err != nil {
		t.Fatalf("clipboard image is not valid PNG: %v", err)
	}

	// Copy Markdown quote and verify VibeValley attribution.
	if err := tester.Click("share-export-copy-md"); err != nil {
		t.Fatalf("click share-export-copy-md: %v", err)
	}
	tester.Frame()
	if !strings.Contains(clipText, "VibeValley") || !strings.Contains(clipText, "分享卡片") {
		t.Fatalf("expected Markdown quote with VibeValley attribution, got %q", clipText)
	}

	// Verify Markdown & plain-text formatters preserve attribution cleanly.
	plain := FormatShareCardPlainText(ShareCardConfig{Text: "hello", SourceLabel: "#general", Timestamp: "2026.12.09"})
	if !strings.Contains(plain, "VibeValley") || !strings.Contains(plain, "#general") {
		t.Fatalf("unexpected plain text format: %q", plain)
	}
}

func TestShareCardUXSwatchesPresetsCollapsibleShortcutsUndoAndContext(t *testing.T) {
	// #087 Context-aware style & metadata inference.
	codeCfg := InferShareCardContext(ShareCardConfig{Text: "```go\nfunc main() { return }\n```"}, "vibevalley", "feat/ux", "Antigravity")
	if codeCfg.Style != ShareCardStyleObsidian || !strings.Contains(codeCfg.SourceLabel, "feat/ux") || codeCfg.ModelLabel != "Antigravity" {
		t.Fatalf("unexpected code context inference: %+v", codeCfg)
	}
	photo := makeSyntheticPhotoPNG(t, 480, 120) // 4:1 extreme aspect ratio
	imgCfg := InferShareCardContext(ShareCardConfig{ImageRaw: photo}, "vibevalley", "feat/ux", "Claude")
	if imgCfg.Style != ShareCardStyleCamera {
		t.Fatalf("expected camera style for image-only card, got %q", imgCfg.Style)
	}
	proseCfg := InferShareCardContext(ShareCardConfig{Text: "好的工具像一张温润的宣纸。"}, "vibevalley", "feat/ux", "Antigravity")
	if proseCfg.Style != ShareCardStylePaper {
		t.Fatalf("expected paper style for prose quote, got %q", proseCfg.Style)
	}

	// #081 Contain fit renders valid PNG cleanly.
	if raw, w, h, err := RenderShareCardPNG(ShareCardConfig{
		ImageRaw: photo, ShowImage: true, Style: ShareCardStyleCamera, Aspect: ShareCardAspectSquare, ImageFit: ShareCardImageFitContain,
	}); err != nil || len(raw) == 0 || w < 1000 || h < 1000 {
		t.Fatalf("contain-fit PNG render failed: err=%v %dx%d", err, w, h)
	}

	var clipPNG []byte
	st := NewStudio(HostHooks{
		Locale: func() string { return "zh" },
		WriteClipboardPNG: func(b []byte) error {
			clipPNG = append([]byte(nil), b...)
			return nil
		},
	})
	t.Cleanup(st.Close)

	longText := strings.Repeat("这是一段用于测试超长文本自适应提示的分享金句。", 24)
	st.Open(ShareCardConfig{
		Text:      longText,
		ImageRaw:  photo,
		ImageName: "wide-banner.png",
		Style:     ShareCardStylePaper,
		Aspect:    ShareCardAspectSquare,
	})
	p := design.LightPalette
	tester := myui.NewTester(func() {
		myui.Box().Style(style.Position(style.Relative), style.Width(1280), style.Height(860)).Children(func() {
			st.RenderModal(p)
		})
	}, 1280, 860)
	defer tester.Close()
	tester.Frame()

	// #012 Dual-color swatches present.
	for _, id := range []string{"paper", "camera", "aurora", "obsidian"} {
		if _, ok := tester.Find("share-style-swatch-" + id); !ok {
			t.Fatalf("expected style swatch share-style-swatch-%s", id)
		}
	}

	// #023 Advanced watermark section starts collapsed; clicking toggle expands it.
	if _, ok := tester.Find("share-advanced-watermark-body"); ok {
		t.Fatalf("expected advanced watermark body collapsed by default")
	}
	if err := tester.Click("share-advanced-watermark-toggle"); err != nil {
		t.Fatalf("toggle advanced watermark: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("share-advanced-watermark-body"); !ok {
		t.Fatalf("expected advanced watermark body expanded after click")
	}

	// #081 Long text hint + extreme ratio hint + fit toggle + switch to Auto.
	if _, ok := tester.Find("share-card-long-text-hint"); !ok {
		t.Fatalf("expected long text recommendation hint")
	}
	if _, ok := tester.Find("share-extreme-ratio-hint"); !ok {
		t.Fatalf("expected extreme ratio hint for 4:1 image")
	}
	if err := tester.Click("share-image-fit-toggle"); err != nil {
		t.Fatalf("click share-image-fit-toggle: %v", err)
	}
	if err := tester.Click("share-card-suggest-auto"); err != nil {
		t.Fatalf("click share-card-suggest-auto: %v", err)
	}
	tester.Frame()

	// #105 Scene presets apply Style + Aspect in 1 click.
	if err := tester.Click("share-preset-tech"); err != nil {
		t.Fatalf("click share-preset-tech: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	gotStyle, gotAspect := st.cfg.Style, st.cfg.Aspect
	st.mu.Unlock()
	if gotStyle != ShareCardStyleObsidian || gotAspect != ShareCardAspectWide {
		t.Fatalf("expected tech preset Obsidian/16:9, got %q/%q", gotStyle, gotAspect)
	}

	// #072 Remove image -> Undo restores image cleanly.
	if err := tester.Click("share-card-clear-image"); err != nil {
		t.Fatalf("click share-card-clear-image: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("share-card-undo-image"); !ok {
		t.Fatalf("expected inline undo button after removing image")
	}
	if err := tester.Click("share-card-undo-image"); err != nil {
		t.Fatalf("click share-card-undo-image: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	restoredLen := len(st.cfg.ImageRaw)
	st.mu.Unlock()
	if restoredLen == 0 {
		t.Fatalf("expected undo to restore removed image bytes")
	}

	// #043 Keyboard shortcuts: 1 switches to Paper, Cmd+C copies Retina PNG, Esc closes modal.
	tester.Key(0, myui.Key1)
	tester.Frame()
	st.mu.Lock()
	afterKey1 := st.cfg.Style
	st.mu.Unlock()
	if afterKey1 != ShareCardStylePaper {
		t.Fatalf("expected key 1 to select Paper style, got %q", afterKey1)
	}
	clipPNG = nil
	tester.Key(myui.Cmd, myui.KeyC)
	tester.Frame()
	if len(clipPNG) == 0 {
		t.Fatalf("expected Cmd+C shortcut to copy Retina PNG to clipboard")
	}
	tester.Key(0, myui.KeyEscape)
	tester.Frame()
	if _, ok := tester.Find("share-card-studio-modal"); ok {
		t.Fatalf("expected Esc shortcut to close share-card-studio-modal")
	}
}

func TestLightboxOpenRenderAndClose(t *testing.T) {
	imgPath := filepath.Join(t.TempDir(), "sample.png")
	if err := os.WriteFile(imgPath, makeSyntheticPhotoPNG(t, 80, 60), 0o644); err != nil {
		t.Fatal(err)
	}

	lb := NewLightbox(HostHooks{
		Locale: func() string { return "zh" },
	})
	t.Cleanup(lb.Close)

	lb.Open(imgPath, "sample.png")
	open, gotPath := lb.IsOpen()
	if !open || gotPath != imgPath {
		t.Fatalf("expected lightbox open for %q, got open=%v path=%q", imgPath, open, gotPath)
	}

	p := design.LightPalette
	tester := myui.NewTester(func() {
		myui.Box().Style(style.Position(style.Relative), style.Width(1280), style.Height(860)).Children(func() {
			lb.RenderModal(p)
		})
	}, 1280, 860)
	defer tester.Close()
	tester.Frame()

	if _, ok := tester.Find("image-lightbox-stage"); !ok {
		t.Fatalf("expected image-lightbox-stage inside lightbox modal")
	}

	lb.CloseModal()
	if open, _ := lb.IsOpen(); open {
		t.Fatalf("expected lightbox closed after CloseModal")
	}
}

func TestShareCardBodyLineHeight(t *testing.T) {
	const body = "Preview\n正文与署名\nEnd"
	for theme, line := range map[ShareCardStyle]float32{
		ShareCardStylePaper: 25, ShareCardStyleCamera: 22,
		ShareCardStyleAurora: 24, ShareCardStyleObsidian: 24,
	} {
		t.Run(string(theme), func(t *testing.T) {
			cfg := ShareCardConfig{Text: body, Style: theme, ShowText: true, ShowWatermarkBar: true}
			w, h := shareCardCanvasSize(cfg, 0, 0)
			tt := myui.NewTester(func() { RenderShareCardView(cfg, nil, 0, 0) }, float32(w), float32(h))
			defer tt.Close()
			tt.Frame()
			r, ok := tt.Find(body)
			if !ok || r.H < line*3-1 || r.H > line*3+1 || r.Y < 0 || r.Y+r.H > float32(h) {
				t.Fatalf("three lines at %v DIP should fit on the card, got %+v (found=%v)", line, r, ok)
			}
		})
	}
}

func TestShareCardPreviewFitsStage(t *testing.T) {
	st := NewStudio(HostHooks{})
	defer st.Close()
	st.Open(ShareCardConfig{Text: strings.Repeat("多行正文和署名\n", 18)})
	tt := myui.NewTester(func() { st.RenderModal(design.LightPalette) }, 1440, 900)
	defer tt.Close()
	for _, size := range [][2]float32{{1440, 900}, {860, 620}} {
		tt.Resize(size[0], size[1])
		for _, aspect := range []string{"auto", "wide", "portrait", "square"} {
			tt.Frame()
			if err := tt.Click("share-aspect-" + aspect); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Frame()
			stage, ok := tt.Find("share-card-preview-stage")
			card, found := tt.Find("share-card-preview-canvas")
			if !ok || !found || card.W <= 0 || card.H <= 0 || card.X < stage.X || card.Y < stage.Y || card.X+card.W > stage.X+stage.W || card.Y+card.H > stage.Y+stage.H {
				t.Fatalf("%v %s: canvas %+v must fit stage %+v", size, aspect, card, stage)
			}
		}
	}
	if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
		t.Fatalf("untracked %v, static effects %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestShareCardLongTextClearsFooter(t *testing.T) {
	photo := makeSyntheticPhotoPNG(t, 120, 160)
	bmp, iw, ih := decodeShareCardImage(photo)
	body := strings.TrimSpace(strings.Repeat("长文\n", 40))
	for _, theme := range []ShareCardStyle{ShareCardStylePaper, ShareCardStyleCamera, ShareCardStyleAurora, ShareCardStyleObsidian} {
		for _, aspect := range []ShareCardAspect{ShareCardAspectAuto, ShareCardAspectPortrait, ShareCardAspectSquare, ShareCardAspectWide} {
			for _, withPhoto := range []bool{false, true} {
				cfg := ShareCardConfig{Style: theme, Aspect: aspect, Text: body, ShowText: true, ShowWatermarkBar: true, CustomCaption: "Photo"}
				if withPhoto {
					cfg.ImageRaw, cfg.ShowImage = photo, true
				}
				w, h := shareCardCanvasSize(cfg, iw, ih)
				tt := myui.NewTester(func() { RenderShareCardView(cfg, bmp, iw, ih) }, float32(w), float32(h))
				tt.Frame()
				r, ok := tt.Find(body)
				footer, found := tt.Find("VibeValley")
				tt.Close()
				if !ok || !found || r.H <= 0 || r.Y < 0 || r.Y+r.H+10 > footer.Y || footer.Y+footer.H > float32(h) {
					t.Errorf("%s %s photo=%v: text %+v must clear footer %+v on height %d", theme, aspect, withPhoto, r, footer, h)
				}
			}
		}
	}
}

func TestShareCardFooterKeepsBrandSeparateFromLongSource(t *testing.T) {
	for _, theme := range []ShareCardStyle{ShareCardStylePaper, ShareCardStyleAurora, ShareCardStyleObsidian} {
		cfg := ShareCardConfig{Style: theme, ShowWatermarkBar: true, ShowMeta: true, SourceLabel: strings.Repeat("较长的标题", 14), Timestamp: "2026.12.15"}
		w, h := shareCardCanvasSize(cfg, 0, 0)
		tt := myui.NewTester(func() { RenderShareCardView(cfg, nil, 0, 0) }, float32(w), float32(h))
		tt.Frame()
		brand, ok := tt.Find("VibeValley")
		meta, found := tt.Find(shareCardMetaLine(cfg))
		tt.Close()
		if !ok || !found || brand.W < 55 || brand.X+brand.W+12 > meta.X || meta.X+meta.W > float32(w) {
			t.Errorf("%s: brand %+v too close to metadata %+v", theme, brand, meta)
		}
	}
}

func TestShareCardOverflowPreviewMatchesExport(t *testing.T) {
	st := NewStudio(HostHooks{})
	defer st.Close()
	body := strings.TrimSpace(strings.Repeat("原文预览\n", 50))
	cfg := ShareCardConfig{Text: body, Style: ShareCardStylePaper, Aspect: ShareCardAspectWide, ShowText: true, ShowWatermarkBar: true, SourceLabel: "文档标题"}
	st.Open(cfg)
	tt := myui.NewTester(func() { st.RenderModal(design.LightPalette) }, 1440, 900)
	defer tt.Close()
	settle := func() { tt.Frame(); tt.Frame(); tt.Frame() }
	settle()
	if !tt.HasText("42") {
		t.Fatalf("expected 50 - 8 = 42 hidden lines, got %v", tt.Texts())
	}
	before, _, _, _ := st.previewSnapshot(st.textSig.Peek(), st.captionSig.Peek())
	if err := tt.Click("share-card-expand"); err != nil {
		t.Fatal(err)
	}
	settle()
	if _, ok := tt.Find("share-card-full-text"); !ok {
		t.Fatal("missing scrollable original text")
	}
	after, _, _, _ := st.previewSnapshot(st.textSig.Peek(), st.captionSig.Peek())
	if before.Text != after.Text || before.SourceLabel != after.SourceLabel || before.Aspect != after.Aspect {
		t.Fatal("expanded preview changed exported content")
	}
	if err := tt.Click("share-card-expand"); err != nil {
		t.Fatal(err)
	}
	settle()
	if _, ok := tt.Find("share-card-full-text"); ok {
		t.Fatal("preview failed to collapse")
	}
	if len(tt.Untracked())+len(tt.StaticEffects()) > 0 {
		t.Fatalf("untracked=%v static=%v", tt.Untracked(), tt.StaticEffects())
	}
}
