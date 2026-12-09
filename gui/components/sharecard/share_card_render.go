package sharecard

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"math"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// ShareCardStyle selects the visual theme of a VibeValley Share Card.
type ShareCardStyle string

const (
	ShareCardStylePaper    ShareCardStyle = "paper"    // 江南宣纸 · Editorial Paper
	ShareCardStyleCamera   ShareCardStyle = "camera"   // 影调水印 · OPPO/vivo/Hasselblad Frame
	ShareCardStyleAurora   ShareCardStyle = "aurora"   // 极光画布 · Studio Mesh
	ShareCardStyleObsidian ShareCardStyle = "obsidian" // 暗夜终端 · Obsidian Studio
)

// ShareCardAspect selects the output canvas aspect ratio.
type ShareCardAspect string

const (
	ShareCardAspectAuto     ShareCardAspect = "auto"
	ShareCardAspectPortrait ShareCardAspect = "3:4"
	ShareCardAspectSquare   ShareCardAspect = "1:1"
	ShareCardAspectWide     ShareCardAspect = "16:9"
)

// ShareCardConfig holds all content and styling choices for a VibeValley Share Card.
type ShareCardConfig struct {
	Text             string
	ImageRaw         []byte
	ImageName        string
	SourceLabel      string
	AuthorLabel      string
	ModelLabel       string
	Timestamp        string
	Style            ShareCardStyle
	Aspect           ShareCardAspect
	CameraDarkFrame  bool
	ShowWatermarkBar bool
	ShowMeta         bool
	ShowImage        bool
	ShowText         bool
	ImageFit         string
	CustomCaption    string
}

func normalizeShareCardConfig(cfg ShareCardConfig) ShareCardConfig {
	cfg = InferShareCardContext(cfg, "", "", "")
	if cfg.Aspect == "" {
		cfg.Aspect = ShareCardAspectAuto
	}
	if cfg.Timestamp == "" {
		cfg.Timestamp = time.Now().Format("2006.01.02 15:04")
	}
	return cfg
}

func decodeShareCardImage(raw []byte) (*myui.Bitmap, int, int) {
	if len(raw) == 0 {
		return nil, 0, 0
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil || img == nil {
		return nil, 0, 0
	}
	b := img.Bounds()
	return myui.NewBitmap(img), b.Dx(), b.Dy()
}

var (
	auroraBackdropOnce sync.Once
	auroraBackdropBmp  *myui.Bitmap
)

func auroraBackdropBitmap() *myui.Bitmap {
	auroraBackdropOnce.Do(func() {
		const w, h = 240, 240
		rgba := image.NewRGBA(image.Rect(0, 0, w, h))
		type orb struct {
			x, y, rad float64
			r, g, b   float64
		}
		orbs := []orb{
			{0.18, 0.20, 0.72, 94, 129, 244},
			{0.85, 0.24, 0.68, 244, 152, 128},
			{0.78, 0.84, 0.72, 72, 186, 174},
			{0.20, 0.86, 0.65, 168, 128, 242},
		}
		for py := range h {
			ny := float64(py) / float64(h-1)
			for px := range w {
				nx := float64(px) / float64(w-1)
				// Soft studio base
				br, bg, bb := 28.0+nx*22.0, 34.0+ny*18.0, 56.0+(1-nx)*28.0
				var wr, wg, wb, wsum float64
				for _, o := range orbs {
					dx, dy := nx-o.x, ny-o.y
					d := math.Sqrt(dx*dx + dy*dy)
					if d >= o.rad {
						continue
					}
					t := 1.0 - d/o.rad
					wgt := t * t * (3.0 - 2.0*t)
					wr += o.r * wgt
					wg += o.g * wgt
					wb += o.b * wgt
					wsum += wgt
				}
				blend := math.Min(wsum, 1.0)
				if wsum > 0 {
					wr /= wsum
					wg /= wsum
					wb /= wsum
				}
				r := uint8(math.Round(br*(1-blend) + wr*blend))
				g := uint8(math.Round(bg*(1-blend) + wg*blend))
				b := uint8(math.Round(bb*(1-blend) + wb*blend))
				rgba.SetRGBA(px, py, color.RGBA{R: r, G: g, B: b, A: 255})
			}
		}
		auroraBackdropBmp = myui.NewBitmap(rgba)
	})
	return auroraBackdropBmp
}

func shareCardCanvasSize(cfg ShareCardConfig, imgW, imgH int) (int, int) {
	switch cfg.Aspect {
	case ShareCardAspectPortrait:
		return 540, 720
	case ShareCardAspectSquare:
		return 560, 560
	case ShareCardAspectWide:
		return 680, 382
	default:
		w := 560
		h := 220
		if cfg.ShowImage && imgW > 0 && imgH > 0 {
			maxImgW := 480.0
			if cfg.Style == ShareCardStyleCamera {
				maxImgW = 508.0
			}
			scaledH := int(math.Round(maxImgW * float64(imgH) / float64(imgW)))
			if scaledH < 180 {
				scaledH = 180
			} else if scaledH > 420 {
				scaledH = 420
			}
			h += scaledH
		}
		if cfg.ShowText && strings.TrimSpace(cfg.Text) != "" {
			lines := 0
			for para := range strings.SplitSeq(strings.TrimSpace(cfg.Text), "\n") {
				rc := utf8.RuneCountInString(para)
				lines += max(1, (rc+25)/26)
			}
			textH := min(lines*24+40, 440)
			h += textH
		}
		if h < 320 {
			h = 320
		} else if h > 920 {
			h = 920
		}
		return w, h
	}
}

func shareCardHex(rgb uint32) style.Color {
	return style.RGBA(
		uint8((rgb>>16)&0xff),
		uint8((rgb>>8)&0xff),
		uint8(rgb&0xff),
		1,
	)
}

func shareCardImageBoxSize(cfg ShareCardConfig, maxW, maxH float32, imgW, imgH int) (float32, float32) {
	if imgW <= 0 || imgH <= 0 {
		return maxW, min(maxH, 240)
	}
	fw, fh := float32(imgW), float32(imgH)
	scale := min(maxW/fw, maxH/fh)
	if scale <= 0 {
		scale = 1
	}
	return fw * scale, fh * scale
}

// RenderShareCardView renders the declarative VibeValley Share Card used by both
// the live Studio preview and the 2x Retina offscreen PNG exporter.
func RenderShareCardView(cfg ShareCardConfig, imgBmp *myui.Bitmap, imgW, imgH int) {
	cfg = normalizeShareCardConfig(cfg)
	cw, ch := shareCardCanvasSize(cfg, imgW, imgH)
	switch cfg.Style {
	case ShareCardStyleCamera:
		renderShareCardCamera(cfg, cw, ch, imgBmp, imgW, imgH)
	case ShareCardStyleAurora:
		renderShareCardAurora(cfg, cw, ch, imgBmp, imgW, imgH)
	case ShareCardStyleObsidian:
		renderShareCardObsidian(cfg, cw, ch, imgBmp, imgW, imgH)
	default:
		renderShareCardPaper(cfg, cw, ch, imgBmp, imgW, imgH)
	}
}

func shareCardTrimText(text string, maxRunes int) string {
	t := strings.TrimSpace(text)
	if maxRunes <= 0 || utf8.RuneCountInString(t) <= maxRunes {
		return t
	}
	rs := []rune(t)
	return strings.TrimSpace(string(rs[:maxRunes])) + "…"
}

func shareCardMetaLine(cfg ShareCardConfig) string {
	var parts []string
	if strings.TrimSpace(cfg.SourceLabel) != "" {
		parts = append(parts, strings.TrimSpace(cfg.SourceLabel))
	}
	if strings.TrimSpace(cfg.ModelLabel) != "" {
		parts = append(parts, strings.TrimSpace(cfg.ModelLabel))
	} else if strings.TrimSpace(cfg.AuthorLabel) != "" {
		parts = append(parts, strings.TrimSpace(cfg.AuthorLabel))
	}
	if strings.TrimSpace(cfg.Timestamp) != "" {
		parts = append(parts, strings.TrimSpace(cfg.Timestamp))
	}
	return strings.Join(parts, " · ")
}

// RenderShareCardPNG renders the Share Card offscreen at 2x Retina into PNG bytes.
// Must be called outside a window's active frame pass (e.g. from a background goroutine or unit test).
func RenderShareCardPNG(cfg ShareCardConfig) ([]byte, int, int, error) {
	cfg = normalizeShareCardConfig(cfg)
	bmp, imgW, imgH := decodeShareCardImage(cfg.ImageRaw)
	cw, ch := shareCardCanvasSize(cfg, imgW, imgH)
	rgba := myui.Render(func() {
		RenderShareCardView(cfg, bmp, imgW, imgH)
	}, cw, ch, 2.0)
	if rgba == nil {
		return nil, 0, 0, fmt.Errorf("share card render returned nil image")
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, rgba); err != nil {
		return nil, 0, 0, err
	}
	return buf.Bytes(), rgba.Bounds().Dx(), rgba.Bounds().Dy(), nil
}

// FormatShareCardMarkdown returns a Markdown quote block with VibeValley attribution.
func FormatShareCardMarkdown(cfg ShareCardConfig) string {
	cfg = normalizeShareCardConfig(cfg)
	var b strings.Builder
	text := strings.TrimSpace(cfg.Text)
	if text != "" {
		for line := range strings.SplitSeq(text, "\n") {
			b.WriteString("> ")
			b.WriteString(line)
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}
	meta := shareCardMetaLine(cfg)
	if meta != "" {
		b.WriteString("— **VibeValley** · ")
		b.WriteString(meta)
	} else {
		b.WriteString("— **VibeValley**")
	}
	return b.String()
}

// FormatShareCardPlainText returns a plain-text excerpt with VibeValley attribution.
func FormatShareCardPlainText(cfg ShareCardConfig) string {
	cfg = normalizeShareCardConfig(cfg)
	text := strings.TrimSpace(cfg.Text)
	meta := shareCardMetaLine(cfg)
	if text == "" {
		if meta != "" {
			return "VibeValley · " + meta
		}
		return "VibeValley"
	}
	if meta != "" {
		return text + "\n\n— VibeValley · " + meta
	}
	return text + "\n\n— VibeValley"
}
