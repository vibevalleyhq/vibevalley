package chat

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

func renderComposerFooter(
	p design.Palette,
	props ComposerProps,
	readSnap func() ComposerSnapshot,
	readTier func() uint8,
) {
	tier := func() uint8 {
		if readTier == nil {
			return 0
		}
		return readTier()
	}

	myui.Dynamic(func() {
		snap := readSnap()
		myui.Row().
			Label("chat-composer-footer").
			Style(
				style.Width(style.Percent(100)),
				style.MinWidth(0),
				style.PaddingX(4),
				style.Gap(8),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.Overflow(style.Clip),
			).
			Children(func() {
				myui.Row().
					Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip), style.Align(style.Center), style.Gap(6)).
					Children(func() {
						BranchChip(p, snap.Branch, snap.BranchAdded, snap.BranchRemoved)
					})
				myui.Row().
					Style(style.Shrink(1), style.MinWidth(0), style.Overflow(style.Clip), style.Align(style.Center), style.Gap(6)).
					Children(func() {
						ShortcutHint(p, snap.Working, snap.SentCount, snap.ShortcutHintOpen, readTier, snap.Zh, props.OnToggleShortcutHint)

						verboseIcon := "collapseAll"
						verboseLbl := pickLoc(snap.Zh, "简洁", "Concise")
						verboseTip := pickLoc(snap.Zh, "切换过程详细度（简洁折叠 / 详细展开）", "Toggle detailed process view")
						verboseBg, verboseFg := style.Transparent, p.Faint
						if snap.VerboseProcess {
							verboseIcon = "expandAll"
							verboseLbl = pickLoc(snap.Zh, "详细", "Verbose")
							verboseBg, verboseFg = p.Selected, p.Ink
						}
						myui.ButtonBase().
							Label("chat-verbose-toggle").
							Tooltip(verboseTip).
							Style(
								style.Direction(style.Horizontal),
								style.Height(22),
								style.PaddingX(func() float32 {
									if tier() >= 3 {
										return 5
									}
									return 6
								}),
								style.Gap(4),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Radius(5),
								style.Background(verboseBg),
								style.Cursor(style.CursorPointer),
								style.NoShrink(true),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								if props.OnToggleVerbose != nil {
									props.OnToggleVerbose()
								}
							}).
							Children(func() {
								design.Icon(verboseIcon, 11, verboseFg)
								myui.Show(func() bool { return tier() < 3 }, func() {
									myui.Text(verboseLbl).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(verboseFg), style.SingleLine(true))
								})
							})

						pct := snap.Telemetry.ContextPct
						ringBg, ringCol := style.Transparent, p.Muted
						if snap.TelemetryOpen {
							ringBg = p.Selected
						}
						if pct >= 90 {
							ringCol = p.Berry
						} else if pct >= 75 {
							ringCol = p.Wheat
						}
						hasUsage := snap.Telemetry.Turns > 0 || snap.Telemetry.ContextUsed > 0
						cacheHitPct := snap.Telemetry.CacheHitPct
						zh := snap.Zh
						myui.ButtonBase().
							Label("chat-telemetry-toggle").
							Tooltip(locales.ChatContextWindow()).
							Style(
								style.Direction(style.Horizontal),
								style.Height(24),
								style.PaddingX(6),
								style.Gap(5),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Radius(12),
								style.Background(ringBg),
								style.Cursor(style.CursorPointer),
								style.NoShrink(true),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								if props.OnToggleTelemetry != nil {
									props.OnToggleTelemetry()
								}
							}).
							Children(func() {
								myui.Box().Style(style.Width(14), style.Height(14)).Draw(func(painter *myui.Painter, r myui.Rect) {
									cx, cy := r.X+r.W/2, r.Y+r.H/2
									var bgRing myui.Path
									bgRing.Circle(cx, cy, 5)
									painter.StrokePath(&bgRing, 1.75, p.LineStrong)
									if pct > 0 {
										steps := max(1, int(math.Round(float64(pct)/100.0*14.0)))
										var arc myui.Path
										for i := range steps + 1 {
											ang := -math.Pi/2 + (2*math.Pi*float64(i))/14.0
											x := cx + float32(5*math.Cos(ang))
											y := cy + float32(5*math.Sin(ang))
											if i == 0 {
												arc.MoveTo(x, y)
											} else {
												arc.LineTo(x, y)
											}
										}
										painter.StrokePath(&arc, 1.75, ringCol)
									}
								})
								if hasUsage {
									myui.Text(func() string {
										if cacheHitPct > 0 && tier() < 3 {
											return pickLoc(zh, fmt.Sprintf("%d%% · 缓存 %d%%", pct, cacheHitPct), fmt.Sprintf("%d%% · %d%% hit", pct, cacheHitPct))
										}
										return fmt.Sprintf("%d%%", pct)
									}).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(ringCol), style.SingleLine(true))
								}
							})
					})
			})
	})
}
