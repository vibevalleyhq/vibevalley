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
	"vibevalley.dev/vibevalley/internal/protocol"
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
		Locale: func() protocol.Locale { return protocol.LocaleZh },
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
		Locale: func() protocol.Locale { return protocol.LocaleZh },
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
		Locale: func() protocol.Locale { return protocol.LocaleZh },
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
	tester.Frame()

	if _, ok := tester.Find("image-lightbox-stage"); !ok {
		t.Fatalf("expected image-lightbox-stage inside lightbox modal")
	}

	lb.CloseModal()
	if open, _ := lb.IsOpen(); open {
		t.Fatalf("expected lightbox closed after CloseModal")
	}
}
