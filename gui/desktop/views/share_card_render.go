package views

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
	"vibevalley.dev/vibevalley/kit/ui/components"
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
	cfg = InferShareCardContext(cfg, nil, "")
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

func renderShareCardPaper(cfg ShareCardConfig, cw, ch int, imgBmp *myui.Bitmap, imgW, imgH int) {
	matBg := shareCardHex(0xEFECE4)
	cardBg := shareCardHex(0xFAF7F0)
	borderCol := shareCardHex(0xE1DACB)
	inkCol := shareCardHex(0x1F1C18)
	mutedCol := shareCardHex(0x746D61)
	sealCol := shareCardHex(0xC24A38)

	myui.Box().
		Style(
			style.Width(float32(cw)),
			style.Height(float32(ch)),
			style.Padding(24),
			style.Background(matBg),
			style.Align(style.Center),
			style.Justify(style.Center),
		).
		Children(func() {
			myui.Column().
				Style(
					style.Width(style.Percent(100)),
					style.Height(style.Percent(100)),
					style.Padding(28, 30, 22, 30),
					style.Gap(18),
					style.Justify(style.SpaceBetween),
					style.Radius(14),
					style.Background(cardBg),
					style.BorderWidth(1),
					style.BorderColor(borderCol),
					style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Color: style.RGBA(30, 26, 20, 0.08)}),
				).
				Children(func() {
					// Content area
					myui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100)), style.Gap(16), style.Justify(style.Center)).Children(func() {
						if cfg.ShowImage && imgBmp != nil {
							maxH := float32(ch) - 210
							if cfg.ShowText && strings.TrimSpace(cfg.Text) != "" {
								maxH = min(maxH, 230)
							}
							if maxH < 120 {
								maxH = 120
							}
							bw, bh := shareCardImageBoxSize(cfg, float32(cw-112), maxH, imgW, imgH)
							myui.Box().Style(style.Width(style.Percent(100)), style.Align(style.Center)).Children(func() {
								myui.Box().Style(
									style.Width(bw),
									style.Height(bh),
									style.Radius(10),
									style.BorderWidth(1),
									style.BorderColor(borderCol),
									style.Overflow(style.Clip),
								).Children(func() {
									myui.Image(imgBmp).Fit(shareCardImageFit(cfg)).Style(style.Width(bw), style.Height(bh))
								})
							})
						}
						if cfg.ShowText && strings.TrimSpace(cfg.Text) != "" {
							myui.Row().Style(style.Width(style.Percent(100)), style.Gap(14), style.Align(style.Stretch)).Children(func() {
								myui.Box().Style(style.Width(3), style.Radius(2), style.Background(sealCol))
								myui.Text(shareCardTrimText(cfg.Text, shareCardMaxTextRunes(cfg, 520))).Style(
									style.Grow(1),
									style.MinWidth(0),
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(15),
									style.LineHeight(25),
									style.TextColor(inkCol),
								)
							})
						}
					})

					// Editorial footer with VibeValley seal
					if cfg.ShowWatermarkBar {
						myui.Column().Style(style.Width(style.Percent(100)), style.Gap(10)).Children(func() {
							myui.Box().Style(style.Width(style.Percent(100)), style.Height(1), style.Background(borderCol))
							myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
									myui.Box().Style(
										style.Width(22),
										style.Height(22),
										style.Radius(5),
										style.Background(sealCol),
										style.Align(style.Center),
										style.Justify(style.Center),
									).Children(func() {
										myui.Text("VV").Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(10),
											style.FontWeight(600),
											style.TextColor(shareCardHex(0xFFFDF9)),
										)
									})
									myui.Column().Style(style.Gap(1)).Children(func() {
										myui.Text("VibeValley").Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(12.5),
											style.FontWeight(600),
											style.TextColor(inkCol),
										)
										if strings.TrimSpace(cfg.CustomCaption) != "" {
											myui.Text(strings.TrimSpace(cfg.CustomCaption)).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(10),
												style.TextColor(mutedCol),
											)
										}
									})
								})
								if cfg.ShowMeta {
									myui.Text(shareCardMetaLine(cfg)).Style(
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(10),
										style.TextColor(mutedCol),
										style.SingleLine(true),
									)
								}
							})
						})
					}
				})
		})
}

func renderShareCardCamera(cfg ShareCardConfig, cw, ch int, imgBmp *myui.Bitmap, imgW, imgH int) {
	frameBg := shareCardHex(0xFFFFFF)
	innerBg := shareCardHex(0xF6F6F4)
	inkCol := shareCardHex(0x141413)
	mutedCol := shareCardHex(0x767570)
	dividerCol := shareCardHex(0xE2E1DC)
	accentCol := shareCardHex(0xE2532B)
	if cfg.CameraDarkFrame {
		frameBg = shareCardHex(0x121316)
		innerBg = shareCardHex(0x1A1C21)
		inkCol = shareCardHex(0xF5F4F0)
		mutedCol = shareCardHex(0x989A9F)
		dividerCol = shareCardHex(0x2A2D35)
	}

	myui.Column().
		Style(
			style.Width(float32(cw)),
			style.Height(float32(ch)),
			style.Padding(22, 22, 18, 22),
			style.Gap(16),
			style.Justify(style.SpaceBetween),
			style.Background(frameBg),
		).
		Children(func() {
			// Gallery mat viewport (photo + optional quote)
			myui.Column().
				Style(
					style.Grow(1),
					style.MinHeight(0),
					style.Width(style.Percent(100)),
					style.Gap(12),
					style.Align(style.Center),
					style.Justify(style.Center),
				).
				Children(func() {
					if cfg.ShowImage && imgBmp != nil {
						maxH := float32(ch) - 132
						if cfg.ShowText && strings.TrimSpace(cfg.Text) != "" {
							maxH = min(maxH, float32(ch)*0.56)
						}
						if maxH < 130 {
							maxH = 130
						}
						bw, bh := shareCardImageBoxSize(cfg, float32(cw-44), maxH, imgW, imgH)
						myui.Box().Style(
							style.Width(bw),
							style.Height(bh),
							style.Radius(6),
							style.Background(innerBg),
							style.Overflow(style.Clip),
						).Children(func() {
							myui.Image(imgBmp).Fit(shareCardImageFit(cfg)).Style(style.Width(bw), style.Height(bh))
						})
					}
					if cfg.ShowText && strings.TrimSpace(cfg.Text) != "" {
						myui.Box().
							Style(
								style.Width(style.Percent(100)),
								style.Padding(12, 14, 12, 14),
								style.Radius(8),
								style.Background(innerBg),
							).
							Children(func() {
								myui.Text(shareCardTrimText(cfg.Text, shareCardMaxTextRunes(cfg, 360))).Style(
									style.Width(style.Percent(100)),
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(13.5),
									style.LineHeight(22),
									style.TextColor(inkCol),
								)
							})
					}
				})

			// Classic OPPO / vivo / Hasselblad bottom watermark bar
			if cfg.ShowWatermarkBar {
				subtitle := strings.TrimSpace(cfg.CustomCaption)
				if subtitle == "" {
					if strings.TrimSpace(cfg.SourceLabel) != "" {
						subtitle = "Crafted with VibeValley · " + strings.TrimSpace(cfg.SourceLabel)
					} else {
						subtitle = "Crafted with VibeValley Studio"
					}
				}
				specTop := strings.TrimSpace(cfg.ModelLabel)
				if imgW > 0 && imgH > 0 {
					dims := fmt.Sprintf("%d × %d", imgW, imgH)
					if specTop != "" {
						specTop = specTop + " · " + dims
					} else {
						specTop = dims
					}
				}
				if specTop == "" {
					specTop = "VIBEVALLEY PRO"
				}
				specBottom := strings.TrimSpace(cfg.Timestamp)
				if strings.TrimSpace(cfg.AuthorLabel) != "" && cfg.AuthorLabel != cfg.ModelLabel {
					specBottom = cfg.AuthorLabel + " · " + specBottom
				}

				myui.Row().
					Style(
						style.Width(style.Percent(100)),
						style.PaddingTop(6),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.Gap(12),
					).
					Children(func() {
						// Left brand mark
						myui.Column().Style(style.Gap(2)).Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
								myui.Text("VibeValley").Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(16),
									style.FontWeight(600),
									style.TextColor(inkCol),
								)
								myui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(accentCol))
								myui.Text("EDITION").Style(
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(9.5),
									style.FontWeight(600),
									style.TextColor(accentCol),
								)
							})
							myui.Text(subtitle).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(10.5),
								style.TextColor(mutedCol),
								style.SingleLine(true),
							)
						})

						// Right camera-spec metadata with vertical hairline divider
						if cfg.ShowMeta {
							myui.Row().Style(style.Align(style.Center), style.Gap(12)).Children(func() {
								myui.Box().Style(style.Width(1), style.Height(26), style.Background(dividerCol))
								myui.Column().Style(style.Align(style.End), style.Gap(2)).Children(func() {
									myui.Text(specTop).Style(
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(10.5),
										style.FontWeight(600),
										style.TextColor(inkCol),
										style.SingleLine(true),
									)
									myui.Text(specBottom).Style(
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(9.5),
										style.TextColor(mutedCol),
										style.SingleLine(true),
									)
								})
							})
						}
					})
			}
		})
}

func renderShareCardAurora(cfg ShareCardConfig, cw, ch int, imgBmp *myui.Bitmap, imgW, imgH int) {
	inkCol := shareCardHex(0x16181F)
	mutedCol := shareCardHex(0x636878)
	cardBg := style.RGBA(255, 255, 255, 0.94)
	accentCol := shareCardHex(0x4F63D2)

	myui.Box().
		Style(
			style.Position(style.Relative),
			style.Width(float32(cw)),
			style.Height(float32(ch)),
			style.Overflow(style.Clip),
		).
		Children(func() {
			myui.Image(auroraBackdropBitmap()).Fit(myui.Cover).Style(
				style.Position(style.Absolute),
				style.Top(0),
				style.Left(0),
				style.Width(float32(cw)),
				style.Height(float32(ch)),
			)
			myui.Box().
				Style(
					style.Position(style.Relative),
					style.Width(float32(cw)),
					style.Height(float32(ch)),
					style.Padding(28),
					style.Align(style.Center),
					style.Justify(style.Center),
				).
				Children(func() {
					myui.Column().
						Style(
							style.Width(style.Percent(100)),
							style.Height(style.Percent(100)),
							style.Padding(24, 26, 20, 26),
							style.Gap(16),
							style.Justify(style.SpaceBetween),
							style.Radius(18),
							style.Background(cardBg),
							style.BorderWidth(1),
							style.BorderColor(style.RGBA(255, 255, 255, 0.72)),
							style.Shadow(style.BoxShadow{X: 0, Y: 14, Blur: 32, Color: style.RGBA(15, 20, 40, 0.24)}),
						).
						Children(func() {
							myui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100)), style.Gap(14), style.Justify(style.Center)).Children(func() {
								if cfg.ShowImage && imgBmp != nil {
									maxH := float32(ch) - 210
									if cfg.ShowText && strings.TrimSpace(cfg.Text) != "" {
										maxH = min(maxH, 220)
									}
									if maxH < 110 {
										maxH = 110
									}
									bw, bh := shareCardImageBoxSize(cfg, float32(cw-112), maxH, imgW, imgH)
									myui.Box().Style(style.Width(style.Percent(100)), style.Align(style.Center)).Children(func() {
										myui.Box().Style(style.Width(bw), style.Height(bh), style.Radius(12), style.Overflow(style.Clip)).Children(func() {
											myui.Image(imgBmp).Fit(shareCardImageFit(cfg)).Style(style.Width(bw), style.Height(bh))
										})
									})
								}
								if cfg.ShowText && strings.TrimSpace(cfg.Text) != "" {
									myui.Text(shareCardTrimText(cfg.Text, shareCardMaxTextRunes(cfg, 500))).Style(
										style.Width(style.Percent(100)),
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(14.5),
										style.LineHeight(24),
										style.TextColor(inkCol),
									)
								}
							})

							if cfg.ShowWatermarkBar {
								myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
									myui.Row().Style(style.Align(style.Center), style.Gap(7)).Children(func() {
										myui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(accentCol))
										myui.Text("VibeValley").Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(12.5),
											style.FontWeight(600),
											style.TextColor(inkCol),
										)
									})
									if cfg.ShowMeta {
										myui.Text(shareCardMetaLine(cfg)).Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(10),
											style.TextColor(mutedCol),
											style.SingleLine(true),
										)
									}
								})
							}
						})
				})
		})
}

func renderShareCardObsidian(cfg ShareCardConfig, cw, ch int, imgBmp *myui.Bitmap, imgW, imgH int) {
	outerBg := shareCardHex(0x0B0D12)
	cardBg := shareCardHex(0x131720)
	borderCol := shareCardHex(0x242B3A)
	inkCol := shareCardHex(0xF1EFEA)
	mutedCol := shareCardHex(0x8E97AB)
	accentCol := shareCardHex(0x63A4FF)

	myui.Box().
		Style(
			style.Width(float32(cw)),
			style.Height(float32(ch)),
			style.Padding(24),
			style.Background(outerBg),
			style.Align(style.Center),
			style.Justify(style.Center),
		).
		Children(func() {
			myui.Column().
				Style(
					style.Width(style.Percent(100)),
					style.Height(style.Percent(100)),
					style.Padding(20, 24, 20, 24),
					style.Gap(16),
					style.Justify(style.SpaceBetween),
					style.Radius(14),
					style.Background(cardBg),
					style.BorderWidth(1),
					style.BorderColor(borderCol),
				).
				Children(func() {
					// Minimal studio top bar
					myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
							myui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(shareCardHex(0xE06C75)))
							myui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(shareCardHex(0xE5C07B)))
							myui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(shareCardHex(0x98C379)))
						})
						if cfg.ShowMeta && strings.TrimSpace(cfg.SourceLabel) != "" {
							myui.Text(strings.TrimSpace(cfg.SourceLabel)).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(10.5),
								style.TextColor(mutedCol),
							)
						}
					})

					myui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100)), style.Gap(14), style.Justify(style.Center)).Children(func() {
						if cfg.ShowImage && imgBmp != nil {
							maxH := float32(ch) - 210
							if cfg.ShowText && strings.TrimSpace(cfg.Text) != "" {
								maxH = min(maxH, 220)
							}
							if maxH < 110 {
								maxH = 110
							}
							bw, bh := shareCardImageBoxSize(cfg, float32(cw-100), maxH, imgW, imgH)
							myui.Box().Style(style.Width(style.Percent(100)), style.Align(style.Center)).Children(func() {
								myui.Box().Style(
									style.Width(bw),
									style.Height(bh),
									style.Radius(10),
									style.BorderWidth(1),
									style.BorderColor(borderCol),
									style.Overflow(style.Clip),
								).Children(func() {
									myui.Image(imgBmp).Fit(shareCardImageFit(cfg)).Style(style.Width(bw), style.Height(bh))
								})
							})
						}
						if cfg.ShowText && strings.TrimSpace(cfg.Text) != "" {
							myui.Text(shareCardTrimText(cfg.Text, shareCardMaxTextRunes(cfg, 520))).Style(
								style.Width(style.Percent(100)),
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(14.5),
								style.LineHeight(24),
								style.TextColor(inkCol),
							)
						}
					})

					if cfg.ShowWatermarkBar {
						myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
								myui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(accentCol))
								myui.Text("VibeValley").Style(
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(12),
									style.FontWeight(600),
									style.TextColor(inkCol),
								)
							})
							if cfg.ShowMeta {
								myui.Text(shareCardMetaLine(cfg)).Style(
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(10),
									style.TextColor(mutedCol),
									style.SingleLine(true),
								)
							}
						})
					}
				})
		})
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
