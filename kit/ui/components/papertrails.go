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
	ID    string
	Label string
	Icon  string
	Count int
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
	trackBg := p.Track
	if trackBg.A == 0 {
		trackBg = p.Side
	}
	outerAttrs := []style.Attr{
		style.Height(30),
		style.Padding(2),
		style.Gap(2),
		style.Align(style.Center),
		style.Radius(DefaultRadii.LG),
		style.Background(trackBg),
		style.BorderWidth(1),
		style.BorderColor(p.ShellBorder.Alpha(0.8)),
	}
	if block {
		outerAttrs = append(outerAttrs, style.Width(style.Percent(100)))
	} else {
		outerAttrs = append(outerAttrs, style.NoShrink(true))
	}
	return myui.Row().Style(outerAttrs...).Children(func() {
		for _, opt := range options {
			o := opt
			active := o.ID == activeID
			itemAttrs := []style.Attr{
				style.Direction(style.Horizontal),
				style.Height(24),
				style.PaddingX(10),
				style.Gap(4),
				style.Align(style.Center),
				style.Justify(style.Center),
				style.Radius(DefaultRadii.MD),
				style.Cursor(style.CursorPointer),
			}
			if block {
				itemAttrs = append(itemAttrs, style.Grow(1), style.MinWidth(0))
			} else {
				itemAttrs = append(itemAttrs, style.NoShrink(true))
			}
			fg := p.Muted
			weight := style.Weight(500)
			if active {
				fg = p.Ink
				weight = style.Weight(600)
				itemAttrs = append(itemAttrs,
					style.Background(p.Elevated),
					style.BorderWidth(1),
					style.BorderColor(p.ShellBorder),
					style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise}),
				)
			} else {
				itemAttrs = append(itemAttrs,
					style.Background(style.Transparent),
					style.Hover(style.Background(p.Hover)),
				)
			}
			btn := myui.ButtonBase().Label(o.Label).Style(itemAttrs...)
			if onChange != nil {
				id := o.ID
				btn.OnClick(func() { onChange(id) })
			}
			btn.Children(func() {
				if o.Icon != "" {
					Icon(o.Icon, 12.5, fg)
				}
				myui.Text(o.Label).Style(
					style.Font(DefaultTypography.Sans),
					style.FontSize(DefaultTypography.SizeXS.Size),
					style.FontWeight(weight),
					style.TextColor(fg),
					style.NoWrap(true),
				)
				if o.Count > 0 {
					myui.Text(fmt.Sprintf("%d", o.Count)).Style(
						style.Font(DefaultTypography.Sans),
						style.FontSize(10.5),
						style.FontWeight(500),
						style.TextColor(p.Faint),
						style.NoWrap(true),
					)
				}
			})
		}
	})
}

// KeyCap renders a crisp tactile Papertrails keyboard shortcut cap (e.g. "C", "⌘J", "⌘K").
func KeyCap(keys string, p Palette) myui.Element {
	return myui.Box().Style(
		style.Height(20),
		style.MinWidth(20),
		style.PaddingX(5),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(DefaultRadii.SM),
		style.Background(p.Page),
		style.BorderWidth(1),
		style.BorderColor(p.LineStrong),
		style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 0, Color: p.LineStrong.Alpha(0.6)}),
	).Children(func() {
		myui.Text(keys).Style(
			style.Font(DefaultTypography.Mono),
			style.FontSize(10.5),
			style.FontWeight(500),
			style.TextColor(p.Muted),
			style.NoWrap(true),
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
			style.FontSize(11),
			style.FontWeight(500),
			style.TextColor(p.Muted),
			style.NoWrap(true),
		)
	})
}

// EmptyCard renders VibeValley's Papertrails empty-state card with a minimal lined-card
// vector illustration, crisp title, muted hint, optional olive primary action button, and KeyCap.
func EmptyCard(title, subtitle, actionLabel, shortcut string, onAction func(), p Palette) myui.Element {
	return myui.Column().Style(
		style.Width(style.Percent(100)),
		style.Padding(24),
		style.Gap(10),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(10),
		style.Background(p.Elevated),
		style.BorderWidth(1),
		style.BorderColor(p.ShellBorder),
	).Children(func() {
		// Minimal Papertrails mini-card illustration (matching native-workbench.png).
		myui.Box().Style(
			style.Width(76),
			style.Height(46),
			style.NoShrink(true),
		).Draw(func(pt *myui.Painter, r myui.Rect) {
			// Outer card sheet.
			pt.Fill(r, p.Page, 6)
			pt.Border(r, p.ShellBorder, 1.1, 6)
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
			pt.Fill(myui.Rect{X: r.X + 12, Y: r.Y + 31.5, W: 20, H: 4}, p.TagNeutralBg, 2)
			pt.Fill(myui.Rect{X: r.X + 35, Y: r.Y + 31.5, W: 16, H: 4}, p.TagNeutralBg, 2)
		})

		myui.Text(title).Style(
			style.Font(DefaultTypography.Sans),
			style.FontSize(13.5),
			style.FontWeight(600),
			style.TextColor(p.Ink),
			style.TextAlign(style.Center),
		)
		if subtitle != "" {
			myui.Text(subtitle).Style(
				style.Font(DefaultTypography.Sans),
				style.FontSize(DefaultTypography.SizeXS.Size),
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

// Toolbar renders VibeValley's canonical single 52px page top toolbar right beside the left rail.
func Toolbar(p Palette, left func(), right func()) myui.Element {
	return myui.Row().Style(
		style.Height(52),
		style.Width(style.Percent(100)),
		style.NoShrink(true),
		style.PaddingX(16),
		style.Gap(12),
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
			myui.Row().Style(style.NoShrink(true), style.Gap(8), style.Align(style.Center)).Children(right)
		}
	})
}

// Card renders a Papertrails elevated white card with delicate 1px border and subtle warm shadow.
func Card(p Palette, fn func()) myui.Element {
	attrs := []style.Attr{
		style.Padding(12),
		style.Gap(8),
		style.Radius(10),
		style.Background(p.Card),
		style.BorderWidth(1),
		style.BorderColor(p.ShellBorder),
	}
	if !p.Dark {
		attrs = append(attrs, style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise}))
	}
	return myui.Column().Style(attrs...).Children(fn)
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
	border := fg.Alpha(0.22)
	return myui.Row().Style(
		style.Width(style.Percent(100)),
		style.NoShrink(true),
		style.PaddingX(14),
		style.PaddingY(8),
		style.Gap(8),
		style.Align(style.Center),
		style.Justify(style.SpaceBetween),
		style.Background(bg),
		style.BorderWidth(0, 0, 1, 0),
		style.BorderColor(border),
	).Children(func() {
		myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(7), style.Align(style.Center)).Children(func() {
			if iconName != "" {
				Icon(iconName, 13.5, fg)
			}
			myui.Text(message).Style(
				style.Font(DefaultTypography.Sans),
				style.FontSize(DefaultTypography.SizeXS.Size),
				style.FontWeight(500),
				style.TextColor(fg),
			)
		})
		if actionLabel != "" {
			btn := myui.ButtonBase().Label(actionLabel).Style(
				style.Height(24),
				style.PaddingX(8),
				style.NoShrink(true),
				style.Align(style.Center),
				style.Justify(style.Center),
				style.Radius(DefaultRadii.SM),
				style.Cursor(style.CursorPointer),
				style.Hover(style.Background(fg.Alpha(0.12))),
			).Children(func() {
				myui.Text(actionLabel).Style(
					style.Font(DefaultTypography.Sans),
					style.FontSize(DefaultTypography.SizeXS.Size),
					style.FontWeight(600),
					style.TextColor(fg),
					style.NoWrap(true),
				)
			})
			if onAction != nil {
				btn.OnClick(onAction)
			}
		}
	})
}

// ToggleSwitch renders VibeValley's Papertrails pill switch (28x16px, olive-green when on).
func ToggleSwitch(on bool, label string, onToggle func(), p Palette) myui.Element {
	trackBg := p.LineStrong
	thumbLeft := float32(2)
	if on {
		trackBg = p.Accent
		thumbLeft = 14
	}
	thumbBg := p.Card
	if p.Dark && !on {
		thumbBg = p.Ink
	}
	btn := myui.ButtonBase().Label(label).Style(
		style.Width(30),
		style.Height(18),
		style.NoShrink(true),
		style.Radius(9),
		style.Background(trackBg),
		style.Cursor(style.CursorPointer),
	)
	if onToggle != nil {
		btn.OnClick(onToggle)
	}
	return btn.Children(func() {
		myui.Box().Style(
			style.Position(style.Absolute),
			style.Left(thumbLeft),
			style.Top(2),
			style.Width(14),
			style.Height(14),
			style.Radius(7),
			style.Background(thumbBg),
			style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise}),
		)
	})
}
