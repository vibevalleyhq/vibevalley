package components

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// SegmentedOption describes one choice in SegmentedControl or SegmentedControlBlock.
type SegmentedOption struct {
	ID        string
	Label     string
	TestLabel string // optional stable accessibility/test label (defaults to Label)
	Icon      string
	Count     int
}

// SegmentedControl renders a Papertrails segmented pill switcher:
// a soft warm track (#EFECE5) containing an elevated white active pill with subtle warm shadow.
func SegmentedControl(options []SegmentedOption, activeID string, onChange func(id string), p Palette) myui.Element {
	return renderSegmented(options, activeID, onChange, false, p)
}

// SegmentedControlBlock renders a full-width equal-column Papertrails segmented switcher
// (e.g. "全部 / 频道 / 私聊" inside the channels sidebar).
func SegmentedControlBlock(options []SegmentedOption, activeID string, onChange func(id string), p Palette) myui.Element {
	return renderSegmented(options, activeID, onChange, true, p)
}

func renderSegmented(options []SegmentedOption, activeID string, onChange func(id string), block bool, p Palette) myui.Element {
	trackBg := p.Side
	outerAttrs := []style.Attr{
		style.Height(30),
		style.Padding(2),
		style.Gap(2),
		style.Align(style.Center),
		style.Radius(DefaultRadii.MD),
		style.Background(trackBg),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	}
	if block {
		outerAttrs = append(outerAttrs, style.Width(style.Percent(100)))
	} else {
		outerAttrs = append(outerAttrs, style.NoShrink(true))
	}
	return myui.Row().Role(myui.RoleTabList).Style(outerAttrs...).Children(func() {
		for _, opt := range options {
			o := opt
			active := o.ID == activeID
			itemAttrs := []style.Attr{
				style.Direction(style.Horizontal),
				style.Height(DefaultControlHeights.Compact),
				style.PaddingX(10),
				style.Gap(6),
				style.Align(style.Center),
				style.Justify(style.Center),
				style.Radius(DefaultRadii.SM),
				style.BorderWidth(1),
				style.Cursor(style.CursorPointer),
				style.FocusVisible(style.BorderColor(p.Focus)),
				style.Pressed(style.Opacity(0.86)),
			}
			if block {
				itemAttrs = append(itemAttrs, style.Grow(1), style.MinWidth(0))
			} else {
				itemAttrs = append(itemAttrs, style.NoShrink(true))
			}
			fg := p.Muted
			if active {
				fg = p.Ink
				itemAttrs = append(itemAttrs,
					style.Background(p.Elevated),
					style.BorderColor(p.Line),
					style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise}),
				)
			} else {
				itemAttrs = append(itemAttrs,
					style.Background(style.Transparent),
					style.BorderColor(style.Transparent),
					style.Hover(style.Background(p.Hover)),
				)
			}
			btnLabel := o.Label
			if o.TestLabel != "" {
				btnLabel = o.TestLabel
			}
			btn := myui.ButtonBase().
				Role(myui.RoleTab).
				Label(btnLabel).
				Selected(active).
				AccessSelected(active).
				Style(itemAttrs...)
			if onChange != nil {
				id := o.ID
				btn.OnClick(func() { onChange(id) })
			}
			btn.Children(func() {
				if o.Icon != "" {
					Icon(o.Icon, 14, fg)
				}
				myui.Text(o.Label).Style(
					style.Font(DefaultTypography.Sans),
					style.FontSize(DefaultTypography.SizeSM.Size),
					style.LineHeight(DefaultTypography.SizeSM.LineHeight),
					style.FontWeight(FontWeightMedium),
					style.TextColor(fg),
					style.SingleLine(true),
				)
				if o.Count > 0 {
					countColor := p.Faint
					if active {
						countColor = p.Muted
					}
					myui.Textf("%d", o.Count).Style(
						style.Font(DefaultTypography.Sans),
						style.FontSize(DefaultTypography.Size2XS.Size),
						style.LineHeight(DefaultTypography.Size2XS.LineHeight),
						style.FontWeight(FontWeightMedium),
						style.FontFeatures("tnum"),
						style.TextColor(countColor),
						style.SingleLine(true),
					)
				}
			})
		}
	})
}

// KeyCap renders a crisp tactile Papertrails keyboard shortcut cap (e.g. "C", "⌘J", "⌘K").
// Matches apps/mac/ui/design/layout.tsx Kbd: rounded-xs (3px), border-line, bg-side, shadow-raise, 11px mono 500.
func KeyCap(keys string, p Palette) myui.Element {
	return myui.Box().Style(
		style.Height(20),
		style.MinWidth(24),
		style.PaddingX(6),
		style.PaddingY(1),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(DefaultRadii.XS),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise}),
	).Children(func() {
		myui.Text(keys).Style(
			style.Font(DefaultTypography.Mono),
			style.FontSize(DefaultTypography.Size2XS.Size),
			style.FontWeight(FontWeightRegular),
			style.TextColor(p.Ink),
			style.SingleLine(true),
		)
	})
}

// PriorityBars renders VibeValley's issue priority indicator:
// urgent renders a crimson/berry rounded square with a crisp white "!",
// while high/medium/low/none render 3 ascending signal bars.
func PriorityBars(priority string, p Palette) myui.Element {
	norm := strings.ToLower(strings.TrimSpace(priority))
	if norm == "urgent" {
		return myui.Box().Style(
			style.Width(15),
			style.Height(15),
			style.NoShrink(true),
		).Draw(func(pt *myui.Painter, r myui.Rect) {
			pt.Fill(r, p.Berry, 3.5)
			// Crisp white "!" inside urgent square.
			cx := r.X + r.W*0.5
			barW := float32(2.0)
			pt.Fill(myui.Rect{X: cx - barW*0.5, Y: r.Y + 3.0, W: barW, H: 5.5}, p.OnAccent, 1)
			pt.Fill(myui.Rect{X: cx - barW*0.5, Y: r.Y + 10.0, W: barW, H: 2.0}, p.OnAccent, 1)
		})
	}

	activeBars := 0
	switch norm {
	case "high":
		activeBars = 3
	case "medium":
		activeBars = 2
	case "low":
		activeBars = 1
	default:
		activeBars = 0
	}

	return myui.Box().Style(
		style.Width(15),
		style.Height(14),
		style.NoShrink(true),
	).Draw(func(pt *myui.Painter, r myui.Rect) {
		heights := [3]float32{4.5, 7.5, 11.0}
		barW := float32(2.5)
		gap := float32(2.0)
		totalW := barW*3 + gap*2
		startX := r.X + (r.W-totalW)*0.5
		baseY := r.Y + r.H - 1.5
		for i := range 3 {
			col := p.LineStrong
			if i < activeBars {
				if activeBars == 3 {
					col = p.Ink
				} else {
					col = p.Muted
				}
			}
			h := heights[i]
			pt.Fill(myui.Rect{
				X: startX + float32(i)*(barW+gap),
				Y: baseY - h,
				W: barW,
				H: h,
			}, col, 1)
		}
	})
}

// ProgressRing renders a compact circular pie/ring progress glyph with "done/total" label
// matching VibeValley's issue card acceptance progress indicator (e.g. "1/3").
func ProgressRing(done, total int, p Palette) myui.Element {
	if done < 0 {
		done = 0
	}
	if total < 0 {
		total = 0
	}
	ratio := float32(0)
	if total > 0 {
		ratio = float32(done) / float32(total)
		if ratio > 1 {
			ratio = 1
		}
	}
	ringColor := p.Accent
	if done == 0 {
		ringColor = p.Faint
	}
	label := fmt.Sprintf("%d/%d", done, total)

	return myui.Row().Style(
		style.NoShrink(true),
		style.Align(style.Center),
		style.Gap(4),
	).Children(func() {
		myui.Box().Style(
			style.Width(13),
			style.Height(13),
			style.NoShrink(true),
		).Draw(func(pt *myui.Painter, r myui.Rect) {
			cx := r.X + r.W*0.5
			cy := r.Y + r.H*0.5
			outerR := min(r.W, r.H)*0.5 - 1.0
			var ring myui.Path
			ring.Circle(cx, cy, outerR)
			pt.StrokePath(&ring, 1.35, ringColor)

			if ratio >= 0.999 {
				var full myui.Path
				full.Circle(cx, cy, outerR-1.4)
				pt.FillPath(&full, ringColor)
			} else if ratio > 0 {
				innerR := outerR - 1.4
				steps := max(8, int(ratio*24))
				var wedge myui.Path
				wedge.MoveTo(cx, cy)
				startAngle := -math.Pi / 2
				sweep := float64(ratio) * 2 * math.Pi
				for i := 0; i <= steps; i++ {
					ang := startAngle + sweep*float64(i)/float64(steps)
					px := cx + innerR*float32(math.Cos(ang))
					py := cy + innerR*float32(math.Sin(ang))
					wedge.LineTo(px, py)
				}
				wedge.Close()
				pt.FillPath(&wedge, ringColor)
			}
		})
		myui.Text(label).Style(
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.Size2XS.Size),
			style.LineHeight(DefaultTypography.Size2XS.LineHeight),
			style.FontWeight(400),
			style.FontFeatures("tnum"),
			style.TextColor(p.Muted),
			style.SingleLine(true),
		)
	})
}

// EmptyCard renders VibeValley's Papertrails empty-state card with a minimal lined-card
// vector illustration, crisp title, muted hint, optional olive primary action button, and KeyCap.
func EmptyCard(title, subtitle, actionLabel, shortcut string, onAction func(), p Palette) myui.Element {
	return myui.Column().Style(
		style.Width(style.Percent(100)),
		style.PaddingX(16),
		style.PaddingY(24),
		style.Gap(10),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(DefaultRadii.XL),
		style.Background(p.Page),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	).Children(func() {
		// Minimal Papertrails mini-card illustration (matching EmptyArt.tsx).
		myui.Box().Style(
			style.Width(76),
			style.Height(46),
			style.NoShrink(true),
		).Draw(func(pt *myui.Painter, r myui.Rect) {
			// Outer card sheet.
			pt.Fill(r, p.Side, 6)
			pt.Border(r, p.Line, 1.1, 6)
			// Dashed inner tray frame.
			inner := myui.Rect{X: r.X + 4, Y: r.Y + 4, W: r.W - 8, H: r.H - 8}
			pt.StrokeDashed(inner, p.LineStrong.Alpha(0.7), 4, 1)
			// Leaf-green status ring + title skeleton line.
			var dot myui.Path
			dot.Circle(r.X+15, r.Y+16, 3.6)
			pt.StrokePath(&dot, 1.4, p.Accent)
			pt.Fill(myui.Rect{X: r.X + 23, Y: r.Y + 14.5, W: 36, H: 3}, p.Muted.Alpha(0.55), 1.5)
			// Secondary skeleton bars.
			pt.Fill(myui.Rect{X: r.X + 12, Y: r.Y + 25, W: 44, H: 2.5}, p.LineStrong.Alpha(0.85), 1.2)
			pt.Fill(myui.Rect{X: r.X + 12, Y: r.Y + 31.5, W: 20, H: 4}, p.Hover, 2)
			pt.Fill(myui.Rect{X: r.X + 35, Y: r.Y + 31.5, W: 16, H: 4}, p.Hover, 2)
		})

		myui.Text(title).Style(
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeSM.Size),
			style.LineHeight(DefaultTypography.SizeSM.LineHeight),
			style.FontWeight(500),
			style.TextColor(p.Ink),
			style.TextAlign(style.Center),
		)
		if subtitle != "" {
			myui.Text(subtitle).Style(
				style.Font(DefaultTypography.Sans),
				style.FontSize(DefaultTypography.SizeXS.Size),
				style.LineHeight(DefaultTypography.SizeXS.LineHeight),
				style.FontWeight(400),
				style.TextColor(p.Muted),
				style.TextAlign(style.Center),
			)
		}
		if actionLabel != "" {
			myui.Row().Style(
				style.PaddingTop(4),
				style.Gap(8),
				style.Align(style.Center),
				style.Justify(style.Center),
			).Children(func() {
				btn := ActionButtonWithIcon("add", actionLabel, ButtonPrimary, p)
				if onAction != nil {
					btn.OnClick(onAction)
				}
				if shortcut != "" {
					KeyCap(shortcut, p)
				}
			})
		}
	})
}

// Toolbar renders VibeValley's canonical single 44px draggable page header right beside the left rail
// (matching apps/mac/ui/design/layout.tsx PageHeader: h-11, px-4, gap-2, border-b border-line, windowDrag).
func Toolbar(p Palette, left func(), right func()) myui.Element {
	return myui.Row().DragWindow().Style(
		style.Height(44),
		style.Width(style.Percent(100)),
		style.NoShrink(true),
		style.Dynamic(func() style.Attr {
			padRight := float32(16)
			if bar := myui.Current().TitleBar().Get(); bar.Right > 0 {
				padRight += bar.Right
			}
			return style.Padding(0, padRight, 0, 16)
		}),
		style.Gap(8),
		style.Align(style.Center),
		style.Justify(style.SpaceBetween),
		style.Background(p.Page),
		style.BorderWidth(0, 0, 1, 0),
		style.BorderColor(p.Line),
	).Children(func() {
		myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
			if left != nil {
				left()
			}
		})
		if right != nil {
			myui.Row().Style(style.NoShrink(true), style.Gap(6), style.Align(style.Center)).Children(right)
		}
	})
}

// Card renders a Papertrails elevated card with delicate 1px hairline border and hover-only raise shadow
// (matching CardView.tsx: rounded-lg 8px, px-3 py-2.5, border-line bg-elevated).
func Card(p Palette, fn func()) myui.Element {
	return myui.Column().Style(
		style.Padding(10, 12),
		style.Gap(6),
		style.Radius(DefaultRadii.LG),
		style.Background(p.Elevated),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Hover(
			style.BorderColor(p.LineStrong),
			style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise}),
		),
	).Children(fn)
}

// ColumnWell renders a soft warm Papertrails column surface (e.g. Kanban status columns).
func ColumnWell(p Palette, fn func()) myui.Element {
	wellBg := p.Well
	if wellBg.A == 0 {
		wellBg = p.Side
	}
	return myui.Column().Style(
		style.Padding(10),
		style.Gap(8),
		style.Radius(DefaultRadii.XL),
		style.Background(wellBg),
	).Children(fn)
}

// NoticeStrip renders a sleek soft-tinted banner strip (e.g. suggestion review or missing API key hint)
// with an optional right-aligned action button.
func NoticeStrip(iconName, message, actionLabel string, tone TagTone, onAction func(), p Palette) myui.Element {
	bg, fg := p.TagColors(tone)
	return myui.Row().Style(
		style.Width(style.Percent(100)),
		style.NoShrink(true),
		style.PaddingX(12),
		style.PaddingY(8),
		style.Gap(8),
		style.Align(style.Center),
		style.Justify(style.SpaceBetween),
		style.Background(bg),
		style.BorderWidth(0, 0, 1, 0),
		style.BorderColor(p.Line),
	).Children(func() {
		myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(7), style.Align(style.Center)).Children(func() {
			if iconName != "" {
				Icon(iconName, 12, fg)
			}
			myui.Text(message).Style(
				style.Grow(1),
				style.MinWidth(0),
				style.Font(DefaultTypography.Sans),
				style.FontSize(DefaultTypography.SizeXS.Size),
				style.LineHeight(DefaultTypography.SizeXS.LineHeight),
				style.FontWeight(FontWeightRegular),
				style.MaxLines(2),
				style.TextColor(fg),
			)
		})
		if actionLabel != "" {
			btn := myui.ButtonBase().Label(actionLabel).Style(
				style.Height(DefaultControlHeights.Compact),
				style.PaddingX(8),
				style.NoShrink(true),
				style.Align(style.Center),
				style.Justify(style.Center),
				style.Radius(DefaultRadii.MD),
				style.BorderWidth(1),
				style.BorderColor(style.Transparent),
				style.Cursor(style.CursorPointer),
				style.Hover(style.Background(fg.Alpha(0.12))),
				style.FocusVisible(style.BorderColor(p.Focus)),
				style.Pressed(style.Opacity(0.86)),
			).Children(func() {
				myui.Text(actionLabel).Style(
					style.Font(DefaultTypography.Sans),
					style.FontSize(DefaultTypography.SizeXS.Size),
					style.FontWeight(FontWeightRegular),
					style.TextColor(fg),
					style.SingleLine(true),
				)
			})
			if onAction != nil {
				btn.OnClick(onAction)
			}
		}
	})
}

// ToggleSwitch renders VibeValley's Papertrails pill switch (28x16px, olive-green when on,
// WCAG >=3.0:1 thumb/track contrast in both light and dark modes).
func ToggleSwitch(on bool, label string, onToggle func(), p Palette) myui.Element {
	trackBg := p.ToggleOff
	if trackBg.A == 0 {
		trackBg = p.Idle
	}
	trackBorder := p.LineStrong
	thumbLeft := float32(2)
	if on {
		trackBg = p.Accent
		trackBorder = p.Accent
		thumbLeft = 14
	}
	thumbBg := p.OnAccent
	if thumbBg.A == 0 {
		thumbBg = p.Page
	}
	btn := myui.ButtonBase().
		Role(myui.RoleSwitch).
		Label(label).
		Checked(on).
		Style(
			style.Width(28),
			style.Height(16),
			style.NoShrink(true),
			style.Radius(DefaultRadii.LG),
			style.Background(trackBg),
			style.BorderWidth(1),
			style.BorderColor(trackBorder),
			style.Cursor(style.CursorPointer),
			style.Hover(style.Opacity(0.92)),
			style.FocusVisible(style.BorderColor(p.Focus)),
			style.Pressed(style.Opacity(0.86)),
			DefaultMotion.Transition(MotionFast, DefaultMotion.Out, func(tr *myui.Transition) {
				tr.Colors = true
			}),
		)
	if onToggle != nil {
		btn.OnClick(onToggle)
	}
	return btn.Children(func() {
		myui.Box().Style(
			style.Position(style.Absolute),
			style.Left(thumbLeft),
			style.Top(2),
			style.Width(10),
			style.Height(10),
			style.Radius(DefaultRadii.Full),
			style.Background(thumbBg),
			style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise}),
			DefaultMotion.Transition(MotionFast, DefaultMotion.Spring, func(tr *myui.Transition) {
				tr.Position = true
			}),
		)
	})
}

// Spinner renders a compact vector loading indicator honoring MotionDisabled().
func Spinner(size float32, color style.Color) myui.Element {
	if size <= 0 {
		size = 16
	}
	return myui.Box().Role(myui.RoleStatus).Style(
		style.Width(size),
		style.Height(size),
		style.NoShrink(true),
	).Draw(func(pt *myui.Painter, r myui.Rect) {
		cx := r.X + r.W*0.5
		cy := r.Y + r.H*0.5
		rad := min(r.W, r.H)*0.5 - 1.5
		if rad < 2 {
			rad = 2
		}
		strokeW := max(size*0.12, 1.5)
		var track myui.Path
		track.Circle(cx, cy, rad)
		pt.StrokePath(&track, strokeW, color.Alpha(0.22))

		angle := float64(0)
		if !MotionDisabled() {
			t := float64(myui.Current().Now().UnixMilli()%900) / 900.0
			angle = t * 2 * math.Pi
		}
		var arc myui.Path
		const steps = 10
		const sweep = math.Pi * 0.85
		for i := 0; i <= steps; i++ {
			a := angle + sweep*float64(i)/float64(steps)
			px := cx + rad*float32(math.Cos(a))
			py := cy + rad*float32(math.Sin(a))
			if i == 0 {
				arc.MoveTo(px, py)
			} else {
				arc.LineTo(px, py)
			}
		}
		pt.StrokePath(&arc, strokeW, color)
	})
}

// Skeleton renders a rounded theme-aware loading placeholder block.
func Skeleton(width, height, radius float32, p Palette) myui.Element {
	if height <= 0 {
		height = 14
	}
	if radius <= 0 {
		radius = DefaultRadii.SM
	}
	attrs := []style.Attr{
		style.Height(height),
		style.Radius(radius),
		style.Background(p.Hover),
	}
	if width > 0 {
		attrs = append(attrs, style.Width(width), style.NoShrink(true))
	} else {
		attrs = append(attrs, style.Width(style.Percent(100)))
	}
	return myui.Box().Style(attrs...)
}

// PageWidth selects a canonical Papertrails content max-width for PageBody.
type PageWidth float32

const (
	PageWidthFull   PageWidth = 0
	PageWidthProse  PageWidth = 720
	PageWidthManage PageWidth = 960
)

// PageBody renders a canonical Papertrails page body container with standard padding and optional max-width.
func PageBody(width PageWidth, p Palette, fn func()) myui.Element {
	innerAttrs := []style.Attr{
		style.Width(style.Percent(100)),
		style.PaddingX(24),
		style.PaddingY(20),
		style.Gap(16),
	}
	if width > 0 {
		innerAttrs = append(innerAttrs, style.MaxWidth(float32(width)))
	}
	return myui.Column().Style(
		style.Width(style.Percent(100)),
		style.Align(style.Center),
		style.Background(p.Page),
	).Children(func() {
		myui.Column().Style(innerAttrs...).Children(fn)
	})
}
