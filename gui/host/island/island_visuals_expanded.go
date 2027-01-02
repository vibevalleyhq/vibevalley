package island

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
)

func renderIslandTopStrip(vm ViewModel, stripH float32, isExpanded, reduce bool, actions GlanceActions) {
	if len(vm.Glance.Rows) > 0 && isComputerControl(vm.Glance.Rows[0]) {
		renderComputerControl(vm.Glance.Rows[0], vm, actions, stripH, true)
		return
	}
	styleKind := vm.Glance.CompactStyle
	if styleKind == "" {
		styleKind = hostproto.HostIslandCompactStyleAvatarsAndAction
	}
	myui.ButtonBase().
		Label("island-strip").
		Style(
			style.Direction(style.Horizontal),
			style.Height(stripH),
			style.PaddingX(12),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			if actions.OnStripTap != nil {
				actions.OnStripTap()
			}
		}).
		Children(func() {
			switch styleKind {
			case hostproto.HostIslandCompactStyleCountDots:
				renderCountDotsStrip(vm, reduce)
			case hostproto.HostIslandCompactStyleMinimalBar:
				renderMinimalBarStrip(vm, reduce)
			default:
				renderAvatarsAndActionStrip(vm, isExpanded, reduce)
			}
		})
}

func renderAvatarsAndActionStrip(vm ViewModel, isExpanded, reduce bool) {
	// Left wing: up to 2 deduplicated overlapping Papertrails avatars + optional "+N" overflow badge
	avatars := CompactAvatars(vm.Glance.Rows, 2)
	totalItems := max(len(vm.Glance.Rows), vm.Glance.Working+vm.Glance.Waiting)
	myui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
		if len(avatars) == 0 {
			myui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(islandDim.Alpha(0.5)))
		} else {
			myui.Row().Style(style.Align(style.Center)).Children(func() {
				for idx, row := range avatars {
					if idx > 0 {
						myui.Box().Style(style.MarginLeft(-5)).Children(func() {
							renderIslandAvatar(row, 21, false, true)
						})
					} else {
						renderIslandAvatar(row, 21, false, false)
					}
				}
			})
			if extra := totalItems - len(avatars); extra > 0 {
				myui.Box().
					Style(
						style.Height(18),
						style.PaddingX(6),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(9),
						style.Background(style.RGBA(255, 255, 255, 0.14)),
						style.BorderWidth(1),
						style.BorderColor(style.RGBA(255, 255, 255, 0.16)),
					).
					Children(func() {
						myui.Textf("+%d", extra).Style(
							design.FontMono(),
							style.FontSize(10),
							style.FontWeight(design.FontWeightMedium),
							style.TextColor(islandCream),
							style.NoWrap(true),
						)
					})
			}
		}
		if vm.Glance.Waiting == 0 && vm.Glance.Strip.Working != "" {
			myui.Text(vm.Glance.Strip.Working).Style(
				design.FontSans(),
				style.FontSize(11),
				style.FontWeight(design.FontWeightRegular),
				style.TextColor(islandCream),
				style.NoWrap(true),
			)
		}
	})

	// Center notch spacer
	if vm.HasNotch && vm.NotchWidth > 0 {
		myui.Box().Style(style.Width(vm.NotchWidth), style.NoShrink(true))
	}

	// Right wing: amber pill alert ("1 项等你确认") OR living 3-bar activity waveform + verb
	myui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
		if vm.Glance.Waiting > 0 {
			alertColor := islandLeadAlertColor(vm.Glance)
			label := vm.Glance.Strip.Waiting
			if label == "" {
				label = fmt.Sprintf("%d waiting", vm.Glance.Waiting)
			}
			myui.Row().
				Style(
					style.Height(22),
					style.PaddingX(8),
					style.Gap(5),
					style.Align(style.Center),
					style.Radius(99),
					style.Background(alertColor.Alpha(0.14)),
					style.BorderWidth(1),
					style.BorderColor(alertColor.Alpha(0.45)),
				).
				Children(func() {
					myui.Box().
						Label("island-alert-ripple").
						Style(style.Width(10), style.Height(10)).
						Draw(func(painter *myui.Painter, r myui.Rect) {
							drawAlertRippleDot(painter, r, alertColor, 5.5, vm.AnimTimeSec, !vm.SnapshotMode, reduce)
						})
					myui.Text(label).Style(
						design.FontSans(),
						style.FontSize(11),
						style.FontWeight(design.FontWeightMedium),
						style.TextColor(alertColor),
						style.NoWrap(true),
					)
				})
		} else if len(vm.Glance.Rows) > 0 {
			lead := vm.Glance.Rows[0]
			leadColor := islandRingColor(lead)
			myui.Box().
				Label("island-living-waveform").
				Style(style.Width(12), style.Height(10)).
				Draw(func(painter *myui.Painter, r myui.Rect) {
					drawLivingWaveform(painter, r, lead.ActivityKind, leadColor, vm.AnimTimeSec, lead.Tone == "working" && !vm.SnapshotMode, reduce)
				})
			detail := lead.ActivityDetail
			if detail == "" {
				detail = lead.Doing
			}
			if detail != "" {
				myui.Text(detail).Style(
					design.FontSans(),
					style.FontSize(11),
					style.TextColor(islandDim),
					style.NoWrap(true),
				)
			}
		} else if !isExpanded {
			myui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(islandDim.Alpha(0.45)))
		}
	})
}

func renderCountDotsStrip(vm ViewModel, reduce bool) {
	myui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
		limit := min(len(vm.Glance.Rows), 4)
		if limit == 0 {
			myui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(islandDim.Alpha(0.5)))
		} else {
			for i := range limit {
				myui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(islandRingColor(vm.Glance.Rows[i])))
			}
		}
		myui.Text(vm.Glance.Strip.Working).Style(
			design.FontSans(),
			style.FontSize(11),
			style.FontWeight(design.FontWeightRegular),
			style.TextColor(islandCream),
			style.NoWrap(true),
		)
	})
	if vm.Glance.Waiting > 0 {
		alertColor := islandLeadAlertColor(vm.Glance)
		myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
			myui.Box().Style(style.Width(11), style.Height(11)).Draw(func(painter *myui.Painter, r myui.Rect) {
				drawAlertRippleDot(painter, r, alertColor, 5, vm.AnimTimeSec, !vm.SnapshotMode, reduce)
			})
			myui.Text(vm.Glance.Strip.Waiting).Style(
				design.FontSans(),
				style.FontSize(11),
				style.FontWeight(design.FontWeightMedium),
				style.TextColor(alertColor),
				style.NoWrap(true),
			)
		})
	}
}

func renderMinimalBarStrip(vm ViewModel, reduce bool) {
	leadColor := islandDim.Alpha(0.45)
	leadKind := hostproto.HostIslandActivityKindWorking
	if len(vm.Glance.Rows) > 0 {
		leadColor = islandRingColor(vm.Glance.Rows[0])
		leadKind = vm.Glance.Rows[0].ActivityKind
	}
	myui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
		if vm.Glance.Working > 0 {
			myui.Box().Style(style.Width(11), style.Height(9)).Draw(func(painter *myui.Painter, r myui.Rect) {
				drawLivingWaveform(painter, r, leadKind, leadColor, vm.AnimTimeSec, !vm.SnapshotMode, reduce)
			})
		} else {
			myui.Box().Style(style.Width(14), style.Height(3.5), style.Radius(2), style.Background(leadColor))
		}
		myui.Textf("%d", vm.Glance.Working+vm.Glance.Waiting).Style(
			design.FontMono(),
			style.FontSize(10.5),
			style.FontWeight(design.FontWeightMedium),
			style.TextColor(islandCream),
		)
	})
	if vm.Glance.Waiting > 0 {
		alertColor := islandLeadAlertColor(vm.Glance)
		myui.Box().Style(style.Width(11), style.Height(11)).Draw(func(painter *myui.Painter, r myui.Rect) {
			drawAlertRippleDot(painter, r, alertColor, 5.5, vm.AnimTimeSec, !vm.SnapshotMode, reduce)
		})
	} else if len(vm.Glance.Rows) > 0 {
		myui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(islandLeaf))
	}
}

func renderIslandExpandedBody(vm ViewModel, p design.Palette, reduce bool, actions GlanceActions) {
	myui.Column().
		Label("island-expanded-body").
		Style(style.PaddingTop(4), style.PaddingX(8), style.PaddingBottom(6), style.Gap(5)).
		Children(func() {
			// Subtle obsidian divider under top strip matching Swift VibeValleyIsland
			myui.Box().Style(style.Height(1), style.Width(style.Percent(100)), style.MarginBottom(2), style.Background(islandCream.Alpha(0.09)))
			if len(vm.Glance.Rows) == 0 {
				// Calm zen idle line
				idleText := vm.Glance.Strip.Idle
				if idleText == "" {
					idleText = "All clear — quiet courtyard"
				}
				myui.Row().
					Label("island-zen-idle").
					Style(
						style.Height(float32(IslandRowHeight)),
						style.PaddingX(12),
						style.Gap(8),
						style.Align(style.Center),
						style.Justify(style.Center),
					).
					Children(func() {
						design.Icon("idea", 13, islandLeaf)
						myui.Text(idleText).Style(
							design.FontSans(),
							style.FontSize(12),
							style.TextColor(islandDim),
						)
					})
				return
			}

			shown := min(len(vm.Glance.Rows), islandMaxRows)
			for i := range shown {
				row := vm.Glance.Rows[i]
				renderIslandExpandedRow(row, vm, p, reduce, actions)
			}

			if overflow := OverflowCount(vm.Glance); overflow > 0 {
				myui.ButtonBase().
					Label("island-overflow-footer").
					Style(
						style.Direction(style.Horizontal),
						style.Height(float32(IslandOverflowFooterHeight)),
						style.Gap(8),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(8),
						style.Cursor(style.CursorPointer),
						style.Hover(style.Background(islandCream.Alpha(0.08))),
					).
					OnClick(func() {
						if actions.OnOpenIssue != nil {
							actions.OnOpenIssue("inbox")
						}
					}).
					Children(func() {
						myui.Box().Style(style.Width(20), style.Height(1), style.Background(islandDim.Alpha(0.30)))
						myui.Text(OverflowLabel(overflow, vm.Glance)).Style(
							design.FontSans(),
							style.FontSize(11),
							style.TextColor(islandDim),
						)
						myui.Box().Style(style.Width(20), style.Height(1), style.Background(islandDim.Alpha(0.30)))
					})
			}
		})
}

func renderIslandExpandedRow(row hostproto.HostIslandGlanceRow, vm ViewModel, _ design.Palette, reduce bool, actions GlanceActions) {
	if isComputerControl(row) {
		renderComputerControl(row, vm, actions, float32(IslandRowHeight), false)
		return
	}
	accent := islandRingColor(row)
	railH := float32(6)
	railAlpha := float32(0.25)
	if row.NeedsHuman {
		railH = 16
		railAlpha = 0.85
	}
	rowBg := style.Transparent
	rowBorder := style.Transparent
	if row.NeedsHuman {
		rowBg = accent.Alpha(0.09)
		rowBorder = accent.Alpha(0.30)
	}
	attrs := []style.Attr{
		style.Direction(style.Horizontal),
		style.Height(float32(IslandRowHeight)),
		style.PaddingX(9),
		style.Gap(10),
		style.Align(style.Center),
		style.Radius(12),
		style.Background(rowBg),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(islandCream.Alpha(0.09))),
	}
	if rowBorder.A > 0 {
		attrs = append(attrs, style.BorderWidth(1), style.BorderColor(rowBorder))
	}
	myui.ButtonBase().
		Label("island-row-" + row.Issue).
		Style(attrs...).
		OnClick(func() {
			if actions.OnOpenIssue != nil {
				actions.OnOpenIssue(row.Issue)
			}
		}).
		Children(func() {
			// Left semantic accent rail (prominent on waiting/needsHuman rows)
			if row.NeedsHuman {
				myui.Box().Style(
					style.Width(2.5),
					style.Height(railH),
					style.Radius(1.5),
					style.NoShrink(true),
					style.Background(accent.Alpha(railAlpha)),
				)
			} else {
				myui.Box().Style(style.Width(2.5), style.NoShrink(true))
			}

			// Circular Papertrails avatar
			renderIslandAvatar(row, 29, row.ShowRuntimeBadge, false)

			// Title + agent metadata + inline activity waveform/icon + verb
			myui.Column().Style(style.Grow(1), style.Gap(2), style.Overflow(style.Clip)).Children(func() {
				myui.Row().Style(style.Gap(5), style.Align(style.Center), style.Overflow(style.Clip)).Children(func() {
					if row.AgentName != nil && *row.AgentName != "" {
						myui.Text(*row.AgentName).Style(
							design.FontSans(),
							style.FontSize(12),
							style.FontWeight(design.FontWeightMedium),
							style.TextColor(islandCream),
							style.NoWrap(true),
						)
					}
					if row.AgentCode != nil && *row.AgentCode != "" {
						myui.Box().Style(
							style.PaddingX(4.5),
							style.PaddingY(1),
							style.Radius(4),
							style.Background(style.RGBA(255, 255, 255, 0.10)),
						).Children(func() {
							myui.Text(*row.AgentCode).Style(
								design.FontMono(),
								style.FontSize(9.5),
								style.TextColor(islandDim),
								style.NoWrap(true),
							)
						})
					}
					if row.Number > 0 {
						myui.Textf("#%d", row.Number).Style(
							design.FontMono(),
							style.FontSize(10.5),
							style.TextColor(islandDim),
							style.NoWrap(true),
						)
					}
					maxTitleRunes := 21
					if row.NeedsHuman || row.Tone != "working" {
						maxTitleRunes = 14
					}
					myui.Text(truncateIslandRunes(row.Title, maxTitleRunes)).Style(
						design.FontSans(),
						style.FontSize(12),
						style.TextColor(islandCream.Alpha(0.92)),
						style.NoWrap(true),
					)
				})

				myui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
					if row.NeedsHuman || row.Tone != "working" {
						design.StatusDot(8, accent)
					} else {
						myui.Box().Style(style.Width(11), style.Height(9), style.NoShrink(true)).Draw(func(painter *myui.Painter, r myui.Rect) {
							drawLivingWaveform(painter, r, row.ActivityKind, accent, vm.AnimTimeSec, !vm.SnapshotMode, reduce)
						})
					}
					detail := row.ActivityDetail
					if detail == "" {
						detail = row.Doing
					}
					detailColor := islandDim
					if row.NeedsHuman {
						detailColor = accent
					}
					myui.Text(detail).Style(
						design.FontSans(),
						style.FontSize(11),
						style.TextColor(detailColor),
						style.NoWrap(true),
					)
					if row.SinceMs != nil && *row.SinceMs > 0 && vm.NowMs > *row.SinceMs {
						elapsed := int((vm.NowMs - *row.SinceMs) / 1000)
						myui.Text(FormatElapsed(elapsed)).Style(
							design.FontMono(),
							style.FontSize(10),
							style.TextColor(islandDim.Alpha(0.8)),
							style.NoWrap(true),
						)
					}
				})
			})

			// Right indicator: localized amber/berry CTA pill on waiting/stuck rows, subtle chevron on working rows
			if row.NeedsHuman || row.Tone != "working" {
				ctaText := RowCTALabel(row, vm.Glance)
				myui.Row().
					Style(
						style.Height(24),
						style.PaddingX(10),
						style.Gap(4),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(99),
						style.Background(accent),
						style.NoShrink(true),
					).
					Children(func() {
						myui.Text(ctaText).Style(
							design.FontSans(),
							style.FontSize(11),
							style.FontWeight(design.FontWeightMedium),
							style.TextColor(islandBarkDark),
							style.NoWrap(true),
						)
						design.Icon("open", 11, islandBarkDark)
					})
			} else {
				design.Icon("next", 12, islandDim.Alpha(0.75))
			}
		})
}

func truncateIslandRunes(s string, maxRunes int) string {
	rs := []rune(s)
	if len(rs) <= maxRunes {
		return s
	}
	if maxRunes <= 1 {
		return "…"
	}
	return string(rs[:maxRunes-1]) + "…"
}

func renderIslandAvatar(row hostproto.HostIslandGlanceRow, size float32, showRuntimeBadge, cutoutCollar bool) {
	ring := islandRingColor(row)
	var bmp *myui.Bitmap
	if row.AvatarPath != nil && *row.AvatarPath != "" {
		bmp = loadCachedIslandAvatar(*row.AvatarPath)
	}
	var runtimeBmp *myui.Bitmap
	if showRuntimeBadge && row.RuntimeIconPath != nil && *row.RuntimeIconPath != "" {
		runtimeBmp = loadCachedIslandAvatar(*row.RuntimeIconPath)
	}

	outerBorder := ring
	borderW := float32(1.6)
	if cutoutCollar {
		borderW = 2.0
	}

	paperBg := islandAvatarPaper
	switch row.Tone {
	case "waiting":
		paperBg = style.RGB(0xFC, 0xF2, 0xD9)
	case "stuck":
		paperBg = style.RGB(0xFA, 0xE6, 0xE2)
	default:
		paperBg = style.RGB(0xE8, 0xF1, 0xDC)
	}

	myui.Box().
		Style(
			style.Width(size),
			style.Height(size),
			style.NoShrink(true),
			style.Radius(size/2),
			style.Background(paperBg),
			style.BorderWidth(borderW),
			style.BorderColor(outerBorder),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Overflow(style.Clip),
		).
		Draw(func(painter *myui.Painter, r myui.Rect) {
			if bmp != nil {
				clip := (&myui.Path{}).Circle(r.X+r.W/2, r.Y+r.H/2, (r.W-3)/2)
				painter.ClipPath(clip, func() {
					painter.Image(bmp, myui.Rect{X: r.X + 1.5, Y: r.Y + 1.5, W: r.W - 3, H: r.H - 3}, myui.Cover)
				})
			}
			if runtimeBmp != nil {
				badgeR := myui.Rect{X: r.X + r.W - 11, Y: r.Y + r.H - 11, W: 11, H: 11}
				painter.Fill(badgeR, islandAvatarPaper, 5.5)
				badgeClip := (&myui.Path{}).Circle(badgeR.X+badgeR.W/2, badgeR.Y+badgeR.H/2, (badgeR.W-1.5)/2)
				painter.ClipPath(badgeClip, func() {
					painter.Image(runtimeBmp, myui.Rect{X: badgeR.X + 0.75, Y: badgeR.Y + 0.75, W: badgeR.W - 1.5, H: badgeR.H - 1.5}, myui.Cover)
				})
			}
		}).
		Children(func() {
			if bmp != nil {
				return
			}
			if mono := AgentMonogram(row); mono != "" {
				myui.Text(mono).Style(
					design.FontSans(),
					style.FontSize(size*0.46),
					style.FontWeight(design.FontWeightMedium),
					style.TextColor(islandBarkDark),
					style.NoWrap(true),
				)
			} else {
				design.Icon(islandActivityIcon(row.ActivityKind), size*0.44, ring)
			}
		})
}

// SnapshotIsland renders deterministic headless closed.png, open.png, and frames.txt
// into outDir using myui.NewTester — matching apps/island's --snapshot QA harness.
func snapshotIslandImpl(glance hostproto.HostIslandGlance, outDir string) error {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	screen := ScreenShape{
		Frame:         Rect{X: 0, Y: 0, W: 1512, H: 982},
		Notch:         &Rect{X: 660, Y: 944, W: 192, H: 38},
		MenuBarHeight: 38,
	}
	openLines := islandOpenLines(glance)
	hasOverflow := OverflowCount(glance) > 0
	closedRect := Frame(screen, false, openLines, glance.CompactStyle, hasOverflow)
	openRect := Frame(screen, true, openLines, glance.CompactStyle, hasOverflow)
	canvasRect := CanvasFrame(screen)

	renderAndSave := func(name string, canvasW, canvasH int, open bool) error {
		w := canvasW
		h := canvasH
		if w < 120 {
			w = 120
		}
		if h < 28 {
			h = 28
		}
		vm := ViewModel{
			Glance:       glance,
			Open:         open,
			HasNotch:     screen.Notch != nil,
			NotchWidth:   float32(screen.Notch.W),
			StripHeight:  32,
			NowMs:        1700000060000,
			AnimTimeSec:  1.2,
			ReduceMotion: true,
			SnapshotMode: true,
		}
		tester := myui.NewTester(func() {
			RenderIslandGlanceView(vm, GlanceActions{})
		}, float32(w), float32(h))
		tester.Frame()
		img := tester.Image()
		f, err := os.Create(filepath.Join(outDir, name))
		if err != nil {
			return err
		}
		encodeErr := png.Encode(f, img)
		closeErr := f.Close()
		if encodeErr != nil {
			return encodeErr
		}
		return closeErr
	}

	// Match Swift VibeValleyIsland --snapshot logical canvas sizes (443x42 closed, 490x190 open).
	closedW := 443
	closedH := 42
	openW := 490
	openH := 190
	if err := renderAndSave("closed.png", closedW, closedH, false); err != nil {
		return err
	}
	if err := renderAndSave("open.png", openW, openH, true); err != nil {
		return err
	}

	framesTxt := fmt.Sprintf(
		"closed: x=%.0f y=%.0f w=%.0f h=%.0f\nopen: x=%.0f y=%.0f w=%.0f h=%.0f\ncanvas: x=%.0f y=%.0f w=%.0f h=%.0f\nrows: %d working: %d waiting: %d overflow: %d\n",
		closedRect.X, closedRect.Y, closedRect.W, closedRect.H,
		openRect.X, openRect.Y, openRect.W, openRect.H,
		canvasRect.X, canvasRect.Y, canvasRect.W, canvasRect.H,
		len(glance.Rows), glance.Working, glance.Waiting, OverflowCount(glance),
	)
	return os.WriteFile(filepath.Join(outDir, "frames.txt"), []byte(framesTxt), 0o644)
}
