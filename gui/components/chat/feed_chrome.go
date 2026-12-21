package chat

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

type turnNavWaveState struct {
	count   int
	railIdx int
	tocIdx  int
	center  float64
	energy  float64
	lastNow time.Time
	ticks   []myui.Element
	tocBgs  []myui.Element
	active  []*myui.Signal[bool]
	lastAct int
}

func newTurnNavWaveState(n int) *turnNavWaveState {
	act := make([]*myui.Signal[bool], n)
	for i := range act {
		act[i] = myui.NewSignal(false)
	}
	return &turnNavWaveState{
		count:   n,
		railIdx: -1,
		tocIdx:  -1,
		lastAct: -1,
		ticks:   make([]myui.Element, n),
		tocBgs:  make([]myui.Element, n),
		active:  act,
	}
}

func (w *turnNavWaveState) targetIdx() int {
	if w.railIdx >= 0 {
		return w.railIdx
	}
	return w.tocIdx
}

func (w *turnNavWaveState) syncActive() {
	next := w.targetIdx()
	if next >= 0 && w.energy < 0.04 {
		w.center = float64(next)
	}
	if w.lastAct != next {
		if w.lastAct >= 0 && w.lastAct < len(w.active) {
			w.active[w.lastAct].Set(false)
		}
		if next >= 0 && next < len(w.active) {
			w.active[next].Set(true)
		}
		w.lastAct = next
	}
	w.repaintAll()
}

func (w *turnNavWaveState) setRailHover(idx int, in bool) {
	if in {
		w.railIdx = idx
	} else if w.railIdx == idx {
		w.railIdx = -1
	}
	w.syncActive()
}

func (w *turnNavWaveState) setTocHover(idx int, in bool) {
	if in {
		w.tocIdx = idx
	} else if w.tocIdx == idx {
		w.tocIdx = -1
	}
	w.syncActive()
}

func (w *turnNavWaveState) clearHover() {
	w.railIdx = -1
	w.tocIdx = -1
	w.syncActive()
}

func (w *turnNavWaveState) repaintAll() {
	for _, el := range w.ticks {
		if el != (myui.Element{}) {
			el.Repaint()
		}
	}
	for _, el := range w.tocBgs {
		if el != (myui.Element{}) {
			el.Repaint()
		}
	}
}

func (w *turnNavWaveState) step(now time.Time, reduce bool) bool {
	target := w.targetIdx()
	targetEnergy := 0.0
	if target >= 0 {
		targetEnergy = 1.0
	}
	if reduce {
		if target >= 0 {
			w.center = float64(target)
		}
		w.energy = targetEnergy
		w.lastNow = now
		return false
	}
	if !w.lastNow.IsZero() && now.Equal(w.lastNow) {
		return w.needsFrame(target, targetEnergy)
	}
	dt := 1.0 / 60.0
	if !w.lastNow.IsZero() {
		sec := now.Sub(w.lastNow).Seconds()
		if sec > 0 && sec < 0.1 {
			dt = sec
		}
	}
	w.lastNow = now

	eAlpha := 1.0 - math.Exp(-dt*15.0)
	w.energy += (targetEnergy - w.energy) * eAlpha
	if target >= 0 {
		cAlpha := 1.0 - math.Exp(-dt*20.0)
		w.center += (float64(target) - w.center) * cAlpha
	}
	more := w.needsFrame(target, targetEnergy)
	if !more {
		w.energy = targetEnergy
		if target >= 0 {
			w.center = float64(target)
		}
	}
	return more
}

func (w *turnNavWaveState) needsFrame(target int, targetEnergy float64) bool {
	if math.Abs(w.energy-targetEnergy) > 0.004 {
		return true
	}
	if target >= 0 && math.Abs(w.center-float64(target)) > 0.004 {
		return true
	}
	return false
}

// waveAt returns a smooth Gaussian dock-like wave weight in [0, 1] for tick index i.
func (w *turnNavWaveState) waveAt(i int) float64 {
	if w.energy <= 0.002 {
		return 0
	}
	d := float64(i) - w.center
	return w.energy * math.Exp(-(d*d)/2.35)
}

func blendRGBA(a, b style.Color, t float32) style.Color {
	u := max(0, min(t, 1))
	mix := func(x, y uint8) uint8 {
		return uint8(math.Round(float64(x)*(1-float64(u)) + float64(y)*float64(u)))
	}
	return style.RGBA(mix(a.R, b.R), mix(a.G, b.G), mix(a.B, b.B), float32(mix(a.A, b.A))/255.0)
}

// TurnNavigator renders the right-edge minimalist turn jump strip for multi-turn conversations,
// with a wave-animated hover rail and synchronized left-anchored TOC popover.
func TurnNavigator(p design.Palette, turns []TurnAnchor, totalEntries int, hasTaskHud bool, onSelect func(TurnAnchor, float32)) {
	if len(turns) < 2 {
		return
	}
	denom := max(1, totalEntries)
	topOffset := float32(16)
	if hasTaskHud {
		topOffset = 58
	}
	shown := turns
	if len(shown) > 12 {
		shown = shown[len(shown)-12:]
	}

	openSig := myui.NewSignal(false)
	wave := newTurnNavWaveState(len(shown))

	rail := myui.Column().
		Label("chat-turn-navigator").
		Style(
			style.Position(style.Absolute),
			style.Right(10),
			style.Top(topOffset),
			style.ZIndex(12),
			style.Gap(2),
			style.Padding(6, 4, 6, 4),
			style.Radius(8),
			style.Background(style.Transparent),
			style.Hover(style.Background(p.Elevated.Alpha(0.78))),
		).
		OnHover(func(in bool) {
			if !in {
				wave.railIdx = -1
				wave.syncActive()
			}
		}).
		Children(func() {
			for idx, turn := range shown {
				i, t := idx, turn
				ratio := float32(t.EntryIndex) / float32(denom)
				isLast := i == len(shown)-1
				baseW := float64(7.5)
				baseCol := p.Faint.Alpha(0.55)
				if isLast {
					baseW = 10.5
					baseCol = p.Muted.Alpha(0.75)
				}
				myui.ButtonBase().
					Label(fmt.Sprintf("chat-turn-nav-%d", t.Index)).
					Style(style.Width(26), style.Height(13), style.Align(style.Center), style.Justify(style.End), style.PaddingRight(2), style.Radius(3), style.Cursor(style.CursorPointer)).
					OnHover(func(in bool) {
						wave.setRailHover(i, in)
					}).
					OnClick(func() {
						wave.clearHover()
						openSig.Set(false)
						if onSelect != nil {
							onSelect(t, ratio)
						}
					}).
					Children(func() {
						tick := myui.Box().Style(style.Width(22), style.Height(12))
						wave.ticks[i] = tick
						tick.Draw(func(pt *myui.Painter, r myui.Rect) {
							reduce := pt.ReduceMotion() || design.MotionDisabled()
							if wave.step(pt.Now(), reduce) {
								pt.AnimationFrame()
								wave.repaintAll()
							}
							wv := wave.waveAt(i)
							w := float32(baseW + (21.0-baseW)*wv)
							h := float32(1.6 + 1.1*wv)
							col := blendRGBA(baseCol, p.Accent, float32(wv))
							if wv > 0.72 {
								col = blendRGBA(p.Accent, p.Ink, float32((wv-0.72)/0.28)*0.25)
							}
							rect := myui.Rect{
								X: r.X + r.W - w,
								Y: r.Y + (r.H-h)*0.5,
								W: w,
								H: h,
							}
							pt.Fill(rect, col, h*0.5)
						})
					})
			}
		})

	myui.PreviewCardBase(rail, func(panel myui.Element) {
		panel.Style(
			style.Padding(0),
			style.Background(style.Transparent),
		)
		myui.Column().
			Label("chat-turn-toc").
			Style(
				style.Width(236),
				style.Padding(6),
				style.Gap(2),
				style.Radius(10),
				style.Background(p.Elevated),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
				style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 18, Color: p.Float}),
			).
			OnHover(func(in bool) {
				if !in {
					wave.tocIdx = -1
					wave.syncActive()
				}
			}).
			Children(func() {
				for idx, turn := range shown {
					i, t := idx, turn
					ratio := float32(t.EntryIndex) / float32(denom)
					myui.ButtonBase().
						Label(fmt.Sprintf("chat-turn-toc-%d", t.Index)).
						Style(
							style.Position(style.Relative),
							style.Direction(style.Horizontal),
							style.Width(style.Percent(100)),
							style.Align(style.Center),
							style.Gap(7),
							style.Padding(5, 8, 5, 10),
							style.Radius(6),
							style.Cursor(style.CursorPointer),
						).
						OnHover(func(in bool) {
							wave.setTocHover(i, in)
						}).
						OnClick(func() {
							wave.clearHover()
							openSig.Set(false)
							if onSelect != nil {
								onSelect(t, ratio)
							}
						}).
						Children(func() {
							bgEl := myui.Box().Style(
								style.Position(style.Absolute),
								style.Left(0),
								style.Top(0),
								style.Right(0),
								style.Bottom(0),
								style.Radius(6),
							)
							wave.tocBgs[i] = bgEl
							bgEl.Draw(func(pt *myui.Painter, r myui.Rect) {
								wv := wave.waveAt(i)
								isAct := wave.targetIdx() == i
								if !isAct && wv <= 0.18 {
									return
								}
								if isAct {
									pillAlpha := float32(0.11)
									if p.Dark {
										pillAlpha = 0.16
									}
									pt.Fill(r, p.Accent.Alpha(pillAlpha), 6)
									barH := min(float32(14), max(float32(8), r.H-10))
									pt.Fill(myui.Rect{
										X: r.X + 2.5,
										Y: r.Y + (r.H-barH)*0.5,
										W: 2.5,
										H: barH,
									}, p.Accent, 1.25)
									return
								}
								// Subtle neighboring ripple glow when scrubbing the right rail.
								pt.Fill(r, p.Hover.Alpha(float32((wv-0.18)*0.65)), 6)
							})

							myui.Dynamic(func() {
								isAct := wave.active[i].Get()
								numCol := p.Faint
								weight := design.FontWeightRegular
								if isAct {
									numCol = p.Accent
									weight = design.FontWeightSemibold
								}
								design.Text(fmt.Sprintf("%02d", t.Index), design.RoleCode, p,
									style.FontSize(10.5),
									style.FontWeight(weight),
									style.TextColor(numCol),
									style.NoShrink(true),
									style.SingleLine(true),
								)
							})
							design.Ellipsis(t.Preview, design.RoleMuted, p,
								style.Grow(1),
								style.MinWidth(0),
								style.TextColor(p.Ink),
							)
						})
				}
			})
	}, myui.PreviewCardOptions{
		Open:       openSig,
		Delay:      100 * time.Millisecond,
		CloseDelay: 180 * time.Millisecond,
		Placement: myui.Placement{
			Side:   myui.SideLeft,
			Align:  style.Start,
			Offset: 8,
		},
	})
}

// JumpToLatestThresholdPx is the minimum scrollable overflow and upward scroll distance
// required before the subtle Jump-to-Latest affordance appears.
const JumpToLatestThresholdPx float32 = 220

// ShouldShowJumpToLatest reports whether a scrollable feed has meaningful overflow and
// is scrolled sufficiently far away from the latest message.
func ShouldShowJumpToLatest(maxY, curY float32) bool {
	return maxY > JumpToLatestThresholdPx && (maxY-curY) >= JumpToLatestThresholdPx
}

// JumpToLatestButton renders the subtle circular icon-only "Jump to latest" affordance with a custom accessibility label.
func JumpToLatestButton(p design.Palette, label string, shouldShow func() bool, zh bool, onJump func()) {
	JumpToLatestButtonAt(p, label, 14, shouldShow, zh, onJump)
}

// JumpToLatestButtonAt renders the floating "Jump to latest" button anchored at a dynamic bottom inset.
func JumpToLatestButtonAt(p design.Palette, label string, bottom any, shouldShow func() bool, zh bool, onJump func()) {
	if shouldShow == nil {
		return
	}
	var bottomAttr style.Attr
	switch b := bottom.(type) {
	case float32:
		bottomAttr = style.Bottom(b)
	case int:
		bottomAttr = style.Bottom(float32(b))
	case func() float32:
		bottomAttr = style.Dynamic(func() style.Attr { return style.Bottom(b()) })
	default:
		bottomAttr = style.Bottom(14)
	}
	myui.Show(shouldShow, func() {
		lbl := design.PickLocale(zh, "回到底部", "Jump to latest")
		myui.Box().
			Style(style.Position(style.Absolute), style.Right(18), bottomAttr, style.ZIndex(15)).
			Children(func() {
				myui.ButtonBase().
					Label(label).
					Tooltip(lbl).
					Style(
						style.Direction(style.Horizontal),
						style.Width(28),
						style.Height(28),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(999),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 8, Color: p.Raise}),
						style.Cursor(style.CursorPointer),
						style.Hover(style.Background(p.Elevated)),
					).
					OnClick(func() {
						if onJump != nil {
							onJump()
						}
					}).
					Children(func() {
						design.Icon("moveDown", 12, p.Muted)
					})
			})
	})
}

// SelectionToolbar renders the floating text-selection intent bar (Quote / Share Card / Copy / Close).
func SelectionToolbar(p design.Palette, selectedText string, zh bool, onQuote, onShare, onCopy, onClose func()) {
	if selectedText == "" {
		return
	}
	myui.Box().
		Style(style.Position(style.Absolute), style.Top(10), style.Left(0), style.Right(0), style.Align(style.Center), style.ZIndex(22)).
		Children(func() {
			myui.Row().
				Label("chat-selection-toolbar").
				Style(
					style.Align(style.Center),
					style.Gap(4),
					style.Padding(4, 6, 4, 6),
					style.Radius(10),
					style.Background(p.Elevated),
					style.BorderWidth(1),
					style.BorderColor(p.LineStrong),
					style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 18, Color: p.Float}),
				).
				Children(func() {
					if onQuote != nil {
						design.ActionButtonWithIcon("reply", design.PickLocale(zh, "引用追问", "Quote"), design.ButtonSecondary, p).
							Label("chat-selection-quote").
							Style(style.Height(24), style.PaddingX(8)).
							OnClick(onQuote)
					}
					if onShare != nil {
						design.ActionButtonWithIcon("wbCard", design.PickLocale(zh, "生成分享卡片", "Share Card"), design.ButtonSecondary, p).
							Label("chat-selection-share").
							Style(style.Height(24), style.PaddingX(8)).
							OnClick(onShare)
					}
					if onCopy != nil {
						design.ActionButtonWithIcon("copy", design.PickLocale(zh, "复制", "Copy"), design.ButtonGhost, p).
							Label("chat-selection-copy").
							Style(style.Height(24), style.PaddingX(8)).
							OnClick(onCopy)
					}
					if onClose != nil {
						design.CompactIconButton("close", locales.CommonClose(), design.CompactToneDefault, p).
							Label("chat-selection-close").
							OnClick(onClose)
					}
				})
		})
}

var (
	contextUsageCardStyle = style.Of(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Padding(10, 12, 10, 12),
		style.Gap(8),
		style.Radius(design.DefaultRadii.LG),
		style.BorderWidth(1),
	)
	contextUsageBannerOuterStyle = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.Padding(3, 14, 3, 14),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.NoShrink(true),
	)
	contextUsageBannerInnerStyle = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.MaxWidth(800),
		style.Padding(4, 10, 4, 10),
		style.Gap(8),
		style.Align(style.Center),
		style.Justify(style.SpaceBetween),
		style.Radius(8),
		style.BorderWidth(1),
	)
	contextUsagePillStyle = style.Of(
		style.Direction(style.Horizontal),
		style.Height(22),
		style.PaddingX(7),
		style.Gap(4),
		style.Align(style.Center),
		style.Radius(6),
		style.BorderWidth(1),
		style.Cursor(style.CursorPointer),
		style.NoShrink(true),
	)
	contextUsageCacheBadgeStyle = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Gap(4),
		style.Padding(1, 6, 1, 6),
		style.Radius(design.DefaultRadii.SM),
		style.BorderWidth(1),
		style.NoShrink(true),
	)
)

// ContextUsageMode selects how ContextUsageBar renders.
type ContextUsageMode string

const (
	// ContextUsageFull renders the segmented context-window usage meter with token counts,
	// cache-hit %, optional quota segments, and >=80% amber /compact trigger.
	ContextUsageFull ContextUsageMode = "full"
	// ContextUsageBanner renders the compact >=80% amber warning strip above the composer.
	ContextUsageBanner ContextUsageMode = "banner"
	// ContextUsagePill renders the compact top-bar percentage pill.
	ContextUsagePill ContextUsageMode = "pill"
)

// ContextUsageBarProps configures ContextUsageBar (converging ContextTelemetryBanner,
// ContextPctPill, and stacked context-window usage segments).
type ContextUsageBarProps struct {
	Mode       ContextUsageMode
	Title      string
	Telemetry  TelemetrySummary
	Segments   []AgentContextSegment
	Quotas     []AgentQuota
	Expanded   *myui.Signal[string]
	CanCompact bool
	Zh         bool
	OnCompact  func()
	OnToggle   func()
}

// ContextUsageBar renders a segmented context-window usage meter, amber >=80% warning banner,
// or compact top-bar percentage pill depending on props.Mode.
// Preserves labels: chat-context-telemetry-strip, chat-context-compact-now, chat-context-pct-pill.
func ContextUsageBar(p design.Palette, props ContextUsageBarProps) {
	switch props.Mode {
	case ContextUsageBanner:
		renderContextUsageBanner(p, props)
	case ContextUsagePill:
		renderContextUsagePill(p, props)
	default:
		renderContextUsageFull(p, props)
	}
}

func renderContextUsageFull(p design.Palette, props ContextUsageBarProps) {
	tel := props.Telemetry
	pct := min(100, max(0, tel.ContextPct))
	if pct == 0 && tel.ContextWindow > 0 && tel.ContextUsed > 0 {
		pct = min(100, int(100*tel.ContextUsed/tel.ContextWindow))
	}
	high := pct >= 80
	critical := pct >= 90
	bg, border := p.Elevated, p.Line
	if critical {
		bg, border = p.BadSoft, p.Berry
	} else if high {
		bg, border = p.WarnSoft, p.Wheat
	}
	title := props.Title
	if title == "" {
		title = design.PickLocale(props.Zh, "上下文窗口", "Context window")
	}
	exp := props.Expanded
	if exp == nil {
		exp = myui.NewSignal("")
	}

	segs := props.Segments
	if len(segs) == 0 && tel.ContextUsed > 0 {
		if tel.CachedRead > 0 && tel.UncachedInput > 0 {
			segs = []AgentContextSegment{
				{ID: "cached", Label: design.PickLocale(props.Zh, "缓存命中", "Cached"), Tokens: int(tel.CachedRead), Color: p.Leaf},
				{ID: "input", Label: design.PickLocale(props.Zh, "输入", "Input"), Tokens: int(tel.UncachedInput), Color: p.Water},
			}
			if tel.Output > 0 {
				segs = append(segs, AgentContextSegment{ID: "output", Label: design.PickLocale(props.Zh, "输出", "Output"), Tokens: int(tel.Output), Color: p.Accent})
			}
		} else {
			barCol := p.Accent
			if critical {
				barCol = p.Berry
			} else if high {
				barCol = p.Wheat
			}
			segs = []AgentContextSegment{
				{ID: "used", Label: design.PickLocale(props.Zh, "已使用", "Used"), Tokens: int(tel.ContextUsed), Color: barCol},
			}
		}
	}
	limit := int(tel.ContextWindow)

	myui.Column().
		Label("chat-context-telemetry-strip").
		BaseStyle(contextUsageCardStyle, style.Background(bg), style.BorderColor(border)).
		Children(func() {
			myui.Row().BaseStyle(agentFullRow).Children(func() {
				if high {
					ink := p.WarnInk
					if critical {
						ink = p.Berry
					}
					design.Icon("warn", 12, ink)
				}
				agentTitle(title, p.Ink)
				if tel.ContextUsed > 0 {
					usageTxt := design.FormatCompactTokens(tel.ContextUsed)
					if tel.ContextWindow > 0 {
						usageTxt = fmt.Sprintf("%s / %s · %d%%", design.FormatCompactTokens(tel.ContextUsed), design.FormatCompactTokens(tel.ContextWindow), pct)
					}
					myui.Text(usageTxt).Style(agentMonoAttrs, style.TextColor(p.Muted))
				}
				if tel.CacheHitPct > 0 {
					myui.Row().BaseStyle(contextUsageCacheBadgeStyle, style.Background(p.Page), style.BorderColor(p.Line)).Children(func() {
						cacheLbl := design.PickLocale(props.Zh, fmt.Sprintf("缓存 %d%%", tel.CacheHitPct), fmt.Sprintf("Cache %d%%", tel.CacheHitPct))
						myui.Text(cacheLbl).Style(agentMonoAttrs, style.TextColor(p.OkInk))
					})
				}
				agentSpacer()
				if high && props.CanCompact && props.OnCompact != nil {
					design.ActionButtonWithIcon("collapse", design.PickLocale(props.Zh, "压缩上下文", "Compact now"), design.ButtonSecondary, p).
						Label("chat-context-compact-now").
						Style(style.Height(22), style.PaddingX(8)).
						OnClick(props.OnCompact)
				}
			})

			if len(segs) > 0 {
				agentContextBar(segs, limit, p)
				if len(props.Segments) > 0 {
					agentContextLegend(props.Segments, limit, exp, p)
				}
			}

			for _, q := range props.Quotas {
				agentQuotaMeter(q, p)
			}
		})
}

func renderContextUsageBanner(p design.Palette, props ContextUsageBarProps) {
	tel := props.Telemetry
	if tel.ContextUsed <= 0 && tel.Turns <= 0 {
		return
	}
	pct := min(100, max(0, tel.ContextPct))
	if pct < 80 {
		return
	}
	myui.Row().
		Label("chat-context-telemetry-strip").
		BaseStyle(contextUsageBannerOuterStyle).
		Children(func() {
			myui.Row().
				BaseStyle(contextUsageBannerInnerStyle, style.Background(p.WarnSoft), style.BorderColor(p.Wheat)).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
						design.Icon("warn", 11.5, p.WarnInk)
						summary := design.PickLocale(props.Zh, fmt.Sprintf("上下文已达 %d%%，建议 /compact 压缩", pct), fmt.Sprintf("Context %d%% — /compact recommended", pct))
						design.Text(summary, design.RoleCode, p, style.TextColor(p.WarnInk), style.SingleLine(true))
						if tel.CacheHitPct > 0 {
							cacheLbl := design.PickLocale(props.Zh, fmt.Sprintf("缓存 %d%%", tel.CacheHitPct), fmt.Sprintf("Cache %d%%", tel.CacheHitPct))
							agentCaption(cacheLbl, p.WarnInk)
						}
					})
					if props.CanCompact && props.OnCompact != nil {
						design.ActionButtonWithIcon("collapse", design.PickLocale(props.Zh, "压缩上下文", "Compact now"), design.ButtonSecondary, p).
							Label("chat-context-compact-now").
							Style(style.Height(22), style.PaddingX(8)).
							OnClick(props.OnCompact)
					}
				})
		})
}

func renderContextUsagePill(p design.Palette, props ContextUsageBarProps) {
	tel := props.Telemetry
	if tel.ContextUsed <= 0 && tel.Turns <= 0 {
		return
	}
	pct := min(100, max(0, tel.ContextPct))
	high := pct >= 80
	bg, border, fg := p.Page, p.Line, p.Muted
	if high {
		bg, border, fg = p.WarnSoft, p.Wheat, p.WarnInk
	}
	tip := fmt.Sprintf("%s / %s", design.FormatCompactTokens(tel.ContextUsed), design.FormatCompactTokens(tel.ContextWindow))
	if tel.CacheHitPct > 0 {
		tip += fmt.Sprintf(" · %s %d%%", design.PickLocale(props.Zh, "缓存", "Cache"), tel.CacheHitPct)
	}
	if high {
		tip = design.PickLocale(props.Zh, fmt.Sprintf("上下文 %d%%（%s），建议 /compact 压缩", pct, tip), fmt.Sprintf("Context %d%% (%s) — /compact recommended", pct, tip))
	}
	myui.ButtonBase().
		Label("chat-context-pct-pill").
		Tooltip(tip).
		BaseStyle(contextUsagePillStyle, style.Background(bg), style.BorderColor(border), style.Hover(style.Background(p.Hover))).
		OnClick(func() {
			if props.OnToggle != nil {
				props.OnToggle()
			}
		}).
		Children(func() {
			if high {
				design.Icon("warn", 11, fg)
			}
			myui.Textf("%d%%", pct).Style(design.FontMono(), style.FontSize(10.5), style.FontWeight(design.FontWeightRegular), style.TextColor(fg), style.SingleLine(true))
		})
}
