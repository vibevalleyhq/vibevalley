package sharecard

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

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
									style.Font(design.DefaultTypography.Sans),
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
											style.Font(design.DefaultTypography.Mono),
											style.FontSize(10),
											style.FontWeight(design.FontWeightMedium),
											style.TextColor(shareCardHex(0xFFFDF9)),
										)
									})
									myui.Column().Style(style.Gap(1)).Children(func() {
										myui.Text("VibeValley").Style(
											style.Font(design.DefaultTypography.Sans),
											style.FontSize(12.5),
											style.FontWeight(design.FontWeightMedium),
											style.TextColor(inkCol),
										)
										if strings.TrimSpace(cfg.CustomCaption) != "" {
											myui.Text(strings.TrimSpace(cfg.CustomCaption)).Style(
												style.Font(design.DefaultTypography.Sans),
												style.FontSize(10),
												style.TextColor(mutedCol),
											)
										}
									})
								})
								if cfg.ShowMeta {
									myui.Text(shareCardMetaLine(cfg)).Style(
										style.Font(design.DefaultTypography.Mono),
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
									style.Font(design.DefaultTypography.Sans),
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
									style.Font(design.DefaultTypography.Sans),
									style.FontSize(16),
									style.FontWeight(design.FontWeightMedium),
									style.TextColor(inkCol),
								)
								myui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(accentCol))
								myui.Text("EDITION").Style(
									style.Font(design.DefaultTypography.Mono),
									style.FontSize(9.5),
									style.FontWeight(design.FontWeightMedium),
									style.TextColor(accentCol),
								)
							})
							myui.Text(subtitle).Style(
								style.Font(design.DefaultTypography.Sans),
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
										style.Font(design.DefaultTypography.Mono),
										style.FontSize(10.5),
										style.FontWeight(design.FontWeightMedium),
										style.TextColor(inkCol),
										style.SingleLine(true),
									)
									myui.Text(specBottom).Style(
										style.Font(design.DefaultTypography.Mono),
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
										style.Font(design.DefaultTypography.Sans),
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
											style.Font(design.DefaultTypography.Sans),
											style.FontSize(12.5),
											style.FontWeight(design.FontWeightMedium),
											style.TextColor(inkCol),
										)
									})
									if cfg.ShowMeta {
										myui.Text(shareCardMetaLine(cfg)).Style(
											style.Font(design.DefaultTypography.Mono),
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
								style.Font(design.DefaultTypography.Mono),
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
								style.Font(design.DefaultTypography.Sans),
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
									style.Font(design.DefaultTypography.Mono),
									style.FontSize(12),
									style.FontWeight(design.FontWeightMedium),
									style.TextColor(inkCol),
								)
							})
							if cfg.ShowMeta {
								myui.Text(shareCardMetaLine(cfg)).Style(
									style.Font(design.DefaultTypography.Mono),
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
