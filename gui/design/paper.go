package design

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

// SegmentedControl renders a `paper` segmented pill switcher backed by myui.SegmentedBase.
func SegmentedControl(options []SegmentedOption, activeID string, onChange func(id string), p Palette) myui.Element {
	return renderSegmented(options, activeID, onChange, false, p)
}

// SegmentedControlBlock renders a full-width equal-column `paper` segmented switcher
// backed by myui.SegmentedBase.
func SegmentedControlBlock(options []SegmentedOption, activeID string, onChange func(id string), p Palette) myui.Element {
	return renderSegmented(options, activeID, onChange, true, p)
}

func renderSegmented(options []SegmentedOption, activeID string, onChange func(id string), block bool, p Palette) myui.Element {
	activeIdx := 0
	for i, o := range options {
		if o.ID == activeID {
			activeIdx = i
			break
		}
	}
	sel := myui.NewSignal(activeIdx)
	if onChange != nil {
		first := true
		myui.Watch(func() int { return sel.Get() }, func(v, _ int) {
			if first {
				first = false
				return
			}
			if v >= 0 && v < len(options) {
				onChange(options[v].ID)
			}
		})
	}
	return Segmented(sel, options, block, p)
}

var keyCapBase = style.Of(
	style.Height(20),
	style.MinWidth(24),
	style.PaddingX(6),
	style.PaddingY(1),
	style.NoShrink(true),
	style.Align(style.Center),
	style.Justify(style.Center),
	style.Radius(DefaultRadii.XS),
	style.BorderWidth(1),
)

// KeyCap renders a crisp tactile `paper` keyboard shortcut cap (e.g. "C", "⌘J", "⌘K").
// Matches apps/mac/ui/design/layout.tsx Kbd: rounded-xs (3px), border-line, bg-side, shadow-raise, 11px mono 500.
func KeyCap(keys string, p Palette) myui.Element {
	return myui.Box().BaseStyle(
		keyCapBase,
		style.Background(p.Side),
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
			style.FontWeight(FontWeightRegular),
			style.FontFeatures("tnum"),
			style.TextColor(p.Muted),
			style.SingleLine(true),
		)
	})
}

// EmptyCard renders VibeValley's Papertrails empty-state card with a layered Kubai 3D icon,
// crisp title, muted hint, optional olive primary action button, and KeyCap.
func EmptyCard(title, subtitle, actionLabel, shortcut string, onAction func(), p Palette) myui.Element {
	return EmptyCardWithIcon("artifacts", title, subtitle, actionLabel, shortcut, onAction, p)
}

// EmptyCardWithIcon renders an empty-state card anchored by the named Kubai Layered 3D icon
// whose hover animation activates whenever the pointer hovers anywhere on the card.
func EmptyCardWithIcon(iconName, title, subtitle, actionLabel, shortcut string, onAction func(), p Palette) myui.Element {
	if iconName == "" {
		iconName = "artifacts"
	}
	hg := NewHoverGroup()
	return hg.Attach(myui.Column().Style(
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
	)).Children(func() {
		hg.LayeredIcon(iconName, 44, LayeredIconOptions{
			Color:    p.Muted,
			Variant:  LayeredSoft,
			NoShadow: true,
		})

		myui.Text(title).Style(
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeSM.Size),
			style.LineHeight(DefaultTypography.SizeSM.LineHeight),
			style.FontWeight(FontWeightMedium),
			style.TextColor(p.Ink),
			style.TextAlign(style.Center),
		)
		if subtitle != "" {
			myui.Text(subtitle).Style(
				style.Font(DefaultTypography.Sans),
				style.FontSize(DefaultTypography.SizeXS.Size),
				style.LineHeight(DefaultTypography.SizeXS.LineHeight),
				style.FontWeight(FontWeightRegular),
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

// ToggleSwitch renders VibeValley's `paper` pill switch backed by myui.SwitchBase
// (28x16px, olive-green when on, WCAG >=3.0:1 thumb/track contrast in both light and dark modes).
func ToggleSwitch(on bool, label string, onToggle func(), p Palette) myui.Element {
	sig := myui.NewSignal(on)
	if onToggle != nil {
		first := true
		myui.Watch(func() bool { return sig.Get() }, func(_, _ bool) {
			if first {
				first = false
				return
			}
			onToggle()
		})
	}
	return Switch(sig, label, p)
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

// TabVariant selects the visual style of a paper Tabs bar.
type TabVariant uint8

const (
	// TabVariantPill renders tabs as soft tactile paper pills.
	TabVariantPill TabVariant = iota
	// TabVariantUnderline renders tabs with a bottom olive accent indicator bar.
	TabVariantUnderline
)

// TabItem defines one tab inside paper Tabs.
type TabItem struct {
	ID        string
	Label     string
	TestLabel string
	Icon      string
	Count     int
}

var (
	segmentedGroupBase = style.Of(
		style.Direction(style.Horizontal),
		style.Height(30),
		style.Padding(2),
		style.Gap(2),
		style.Align(style.Center),
		style.Radius(DefaultRadii.MD),
		style.BorderWidth(1),
	)
	segmentedItemBase = style.Of(
		style.Direction(style.Horizontal),
		style.Height(DefaultControlHeights.Compact),
		style.PaddingX(10),
		style.Gap(6),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(DefaultRadii.SM),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
		style.Background(style.Transparent),
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Opacity(0.86)),
	)
	tabListBase = style.Of(
		style.Direction(style.Horizontal),
		style.Gap(2),
		style.Align(style.Center),
		style.MinWidth(0),
	)
	tabItemBase = style.Of(
		style.Direction(style.Horizontal),
		style.Height(DefaultControlHeights.Control),
		style.PaddingX(10),
		style.Gap(6),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Opacity(0.86)),
	)
)

// Segmented renders a reactive `paper` segmented switcher backed by MyGo's headless myui.SegmentedBase
// (native Left/Right arrow navigation, RoleRadioGroup, Checked active pill styling, zero layout shift).
func Segmented(selected *myui.Signal[int], options []SegmentedOption, block bool, p Palette) myui.Element {
	if selected == nil {
		selected = myui.NewSignal(0)
	}
	isSel := myui.NewSelector(selected)
	parts := myui.SegmentedBase(selected)
	outerAttrs := []style.Attr{
		segmentedGroupBase,
		style.Background(p.Side),
		style.BorderColor(p.Line),
	}
	if block {
		outerAttrs = append(outerAttrs, style.Width(style.Percent(100)), style.MinWidth(0))
	} else {
		outerAttrs = append(outerAttrs, style.NoShrink(true))
	}
	return parts.Group.BaseStyle(outerAttrs...).Children(func() {
		for idx, opt := range options {
			i := idx
			o := opt
			segAttrs := []style.Attr{
				segmentedItemBase,
				style.Hover(style.Background(p.Hover)),
				style.Checked(
					style.Background(p.Elevated),
					style.BorderColor(p.Line),
					style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise}),
				),
				style.FocusVisible(style.BorderColor(p.Focus)),
			}
			if block {
				segAttrs = append(segAttrs, style.Grow(1), style.MinWidth(0))
			} else {
				segAttrs = append(segAttrs, style.NoShrink(true))
			}
			btnLabel := o.Label
			if o.TestLabel != "" {
				btnLabel = o.TestLabel
			}
			parts.Segment().Label(btnLabel).BaseStyle(segAttrs...).Children(func() {
				if o.Icon != "" {
					IconReactive(func() string { return o.Icon }, IconSizeSM, func() style.Color {
						if isSel.Is(i) {
							return p.Ink
						}
						return p.Muted
					})
				}
				myui.Text(o.Label).Style(
					style.Font(DefaultTypography.Sans),
					style.FontSize(DefaultTypography.SizeSM.Size),
					style.LineHeight(DefaultTypography.SizeSM.LineHeight),
					style.FontWeight(FontWeightRegular),
					style.TextColor(func() style.Color {
						if isSel.Is(i) {
							return p.Ink
						}
						return p.Muted
					}),
					style.SingleLine(true),
				)
				if o.Count > 0 {
					myui.Textf("%d", o.Count).Style(
						style.Font(DefaultTypography.Sans),
						style.FontSize(DefaultTypography.Size2XS.Size),
						style.LineHeight(DefaultTypography.Size2XS.LineHeight),
						style.FontWeight(FontWeightRegular),
						style.FontFeatures("tnum"),
						style.TextColor(func() style.Color {
							if isSel.Is(i) {
								return p.Muted
							}
							return p.Faint
						}),
						style.SingleLine(true),
					)
				}
			})
		}
	})
}

// Tabs renders a reactive `paper` tab bar backed by MyGo's headless myui.TabsBase
// (roving Left/Right/Home/End focus, ARIA tablist/tab, optional icon + tabular count).
func Tabs(selected *myui.Signal[int], items []TabItem, variant TabVariant, p Palette) myui.Element {
	if selected == nil {
		selected = myui.NewSignal(0)
	}
	isSel := myui.NewSelector(selected)
	parts := myui.TabsBase(selected)
	listAttrs := []style.Attr{tabListBase}
	if variant == TabVariantUnderline {
		listAttrs = append(listAttrs,
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		)
	}
	return parts.List.BaseStyle(listAttrs...).Children(func() {
		for idx, item := range items {
			i := idx
			it := item
			tabAttrs := []style.Attr{
				tabItemBase,
				style.FocusVisible(style.BorderColor(p.Focus)),
			}
			if variant == TabVariantUnderline {
				tabAttrs = append(tabAttrs,
					style.BorderWidth(0, 0, 2, 0),
					style.BorderColor(style.Transparent),
					style.Background(style.Transparent),
					style.Hover(style.Background(p.Hover)),
					style.Checked(style.BorderColor(p.Accent)),
				)
			} else {
				tabAttrs = append(tabAttrs,
					style.Radius(DefaultRadii.MD),
					style.BorderWidth(1),
					style.BorderColor(style.Transparent),
					style.Background(style.Transparent),
					style.Hover(style.Background(p.Hover)),
					style.Checked(
						style.BorderColor(p.Line),
						style.Background(p.Elevated),
					),
				)
			}
			tabLabel := it.Label
			if it.TestLabel != "" {
				tabLabel = it.TestLabel
			}
			tabEl := parts.Tab().Label(tabLabel).BaseStyle(tabAttrs...)
			var tabHG *HoverGroup
			if it.Icon != "" {
				tabHG = NewHoverGroup()
				tabEl = tabHG.Attach(tabEl)
			}
			tabEl.Children(func() {
				if it.Icon != "" {
					tabHG.IconReactive(func() string { return it.Icon }, IconSizeSM, func() style.Color {
						if isSel.Is(i) {
							return p.Ink
						}
						return p.Muted
					})
				}
				myui.Text(it.Label).Style(
					style.Font(DefaultTypography.Sans),
					style.FontSize(DefaultTypography.SizeSM.Size),
					style.LineHeight(DefaultTypography.SizeSM.LineHeight),
					style.FontWeight(FontWeightRegular),
					style.TextColor(func() style.Color {
						if isSel.Is(i) {
							return p.Ink
						}
						return p.Muted
					}),
					style.SingleLine(true),
				)
				if it.Count > 0 {
					myui.Textf("%d", it.Count).Style(
						style.Font(DefaultTypography.Sans),
						style.FontSize(DefaultTypography.Size2XS.Size),
						style.LineHeight(DefaultTypography.Size2XS.LineHeight),
						style.FontWeight(FontWeightRegular),
						style.FontFeatures("tnum"),
						style.TextColor(func() style.Color {
							if isSel.Is(i) {
								return p.Muted
							}
							return p.Faint
						}),
						style.SingleLine(true),
					)
				}
			})
		}
	})
}

// Switch renders a reactive `paper` pill toggle switch backed by MyGo's headless myui.SwitchBase
// (Space/Enter toggle, RoleSwitch, WCAG >= 3.0:1 thumb/track contrast, smooth motion).
func Switch(on *myui.Signal[bool], label string, p Palette) myui.Element {
	if on == nil {
		on = myui.NewSignal(false)
	}
	trackOff := p.ToggleOff
	if trackOff.A == 0 {
		trackOff = p.Idle
	}
	thumbBg := p.OnAccent
	if thumbBg.A == 0 {
		thumbBg = p.Page
	}
	return myui.SwitchBase(on).
		Label(label).
		Style(
			style.Width(28),
			style.Height(16),
			style.NoShrink(true),
			style.Radius(DefaultRadii.LG),
			style.Background(trackOff),
			style.BorderWidth(1),
			style.BorderColor(p.LineStrong),
			style.Cursor(style.CursorPointer),
			style.Hover(style.Opacity(0.92)),
			style.Checked(
				style.Background(p.Accent),
				style.BorderColor(p.Accent),
			),
			style.FocusVisible(style.BorderColor(p.Focus)),
			style.Pressed(style.Opacity(0.86)),
			DefaultMotion.Transition(MotionFast, DefaultMotion.Out, func(tr *myui.Transition) {
				tr.Colors = true
			}),
		).
		Children(func() {
			myui.Box().Style(
				style.Position(style.Absolute),
				style.Left(func() float32 {
					if on.Get() {
						return 14
					}
					return 2
				}),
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

// Checkbox renders a reactive `paper` checkbox backed by MyGo's headless myui.CheckboxBase
// (Space/Enter toggle, RoleCheckbox, tactile 16x16 box + check glyph + SingleLine label).
func Checkbox(checked *myui.Signal[bool], label string, p Palette) myui.Element {
	if checked == nil {
		checked = myui.NewSignal(false)
	}
	el := myui.CheckboxBase(checked).
		Label(label).
		Style(
			style.Gap(8),
			style.Align(style.Center),
			style.MinWidth(0),
			style.Cursor(style.CursorPointer),
			style.FocusVisible(style.BorderColor(p.Focus)),
			style.Pressed(style.Opacity(0.86)),
		)
	return el.Children(func() {
		myui.Box().Style(
			style.Width(16),
			style.Height(16),
			style.NoShrink(true),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Radius(DefaultRadii.SM),
			style.BorderWidth(1),
			style.BorderColor(func() style.Color {
				if checked.Get() {
					return p.Accent
				}
				return p.LineStrong
			}),
			style.Background(func() style.Color {
				if checked.Get() {
					return p.Accent
				}
				return p.Page
			}),
			DefaultMotion.Transition(MotionFast, DefaultMotion.Out, func(tr *myui.Transition) {
				tr.Colors = true
			}),
		).Children(func() {
			myui.Show(checked, func() {
				Icon("check", IconSizeXS, p.OnAccent)
			})
		})
		if label != "" {
			myui.Text(label).Style(
				style.MinWidth(0),
				style.Font(DefaultTypography.Sans),
				style.FontSize(DefaultTypography.SizeSM.Size),
				style.LineHeight(DefaultTypography.SizeSM.LineHeight),
				style.FontWeight(FontWeightRegular),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
		}
	})
}

// EllipsisText renders a single-line text element that truncates with "…" and automatically
// exposes a native hover tooltip containing the full string when truncated.
func EllipsisText(text string, attrs ...style.Attr) myui.Element {
	merged := make([]style.Attr, 0, len(attrs)+1)
	merged = append(merged, style.SingleLine(true))
	merged = append(merged, attrs...)
	return myui.Text(text).Style(merged...).TooltipTruncated()
}

// MiddlePathText renders a single-line file/repo path that middle-truncates ("a/b/…/file.go")
// and exposes a native hover tooltip with the full path when truncated.
func MiddlePathText(path string, attrs ...style.Attr) myui.Element {
	merged := make([]style.Attr, 0, len(attrs)+1)
	merged = append(merged, style.SingleLine(true))
	merged = append(merged, attrs...)
	return myui.Text(path).Style(merged...).TruncateMiddle().TooltipTruncated()
}

func paperSplitDefaults() []style.Attr {
	return []style.Attr{
		style.Grow(1),
		style.MinWidth(0),
		style.MinHeight(0),
		style.Width(style.Percent(100)),
		style.Height(style.Percent(100)),
	}
}

// Split wraps myui.Split with paper's flex-safe defaults (Grow(1), MinWidth(0), MinHeight(0), 100%).
func Split(size *myui.Signal[float32], first, second func()) *myui.SplitElement {
	sp := myui.Split(size, first, second)
	sp.Style(paperSplitDefaults()...)
	return sp
}

// SplitPercent wraps myui.SplitPercent with paper's flex-safe defaults.
func SplitPercent(size *myui.Signal[float32], first, second func()) *myui.SplitElement {
	sp := myui.SplitPercent(size, first, second)
	sp.Style(paperSplitDefaults()...)
	return sp
}

// SplitVertical wraps myui.SplitVertical with paper's flex-safe defaults.
func SplitVertical(size *myui.Signal[float32], first, second func()) *myui.SplitElement {
	sp := myui.SplitVertical(size, first, second)
	sp.Style(paperSplitDefaults()...)
	return sp
}

// CollapsibleHeader configures the trigger row of a `paper` Collapsible or Accordion section.
type CollapsibleHeader struct {
	Title    string
	Subtitle string
	Badge    string
	Icon     string
}

// AccordionSection defines one disclosure section inside a `paper` Accordion.
type AccordionSection struct {
	Open   *myui.Signal[bool]
	Header CollapsibleHeader
	Body   func()
}

func renderDisclosureHeader(parts *myui.CollapsibleParts, open *myui.Signal[bool], header CollapsibleHeader, p Palette) {
	hg := NewHoverGroup()
	hg.Attach(parts.Trigger.Label(header.Title).Style(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.PaddingX(10),
		style.PaddingY(7),
		style.Gap(8),
		style.Align(style.Center),
		style.Radius(DefaultRadii.MD),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
		style.Background(style.Transparent),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(p.Hover)),
		style.FocusVisible(style.BorderColor(p.Focus)),
		style.Pressed(style.Opacity(0.86)),
	)).Children(func() {
		hg.IconReactive(func() string {
			if open != nil && open.Get() {
				return "chevronDown"
			}
			return "chevronRight"
		}, IconSizeXS, func() style.Color { return p.Muted })
		if header.Icon != "" {
			hg.Icon(header.Icon, IconSizeSM, p.Muted)
		}
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
			myui.Text(header.Title).Style(
				style.Font(DefaultTypography.Sans),
				style.FontSize(DefaultTypography.SizeSM.Size),
				style.LineHeight(DefaultTypography.SizeSM.LineHeight),
				style.FontWeight(FontWeightMedium),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
			if header.Subtitle != "" {
				myui.Text(header.Subtitle).Style(
					style.Font(DefaultTypography.Sans),
					style.FontSize(DefaultTypography.SizeXS.Size),
					style.LineHeight(DefaultTypography.SizeXS.LineHeight),
					style.TextColor(p.Muted),
					style.SingleLine(true),
				)
			}
		})
		if header.Badge != "" {
			Tag(header.Badge, TagToneNeutral, p)
		}
	})
}

// Collapsible renders a `paper` disclosure section backed by MyGo's headless myui.CollapsibleBase
// (chevron + SingleLine title + optional subtitle/badge + animated panel, Space/Enter + ARIA disclosure).
func Collapsible(open *myui.Signal[bool], header CollapsibleHeader, body func(), p Palette) *myui.CollapsibleParts {
	if open == nil {
		open = myui.NewSignal(false)
	}
	parts := myui.CollapsibleBase(open)
	renderDisclosureHeader(parts, open, header, p)
	parts.Panel(func(panel myui.Element) {
		panel.Style(
			style.Padding(4, 10, 10, 26),
			style.Gap(6),
			style.MinWidth(0),
			DefaultMotion.Transition(MotionFast, DefaultMotion.Out, func(tr *myui.Transition) {
				tr.Opacity = true
			}),
		)
		if body != nil {
			body()
		}
	})
	return parts
}

// Accordion renders a vertical stack of `paper` disclosure sections backed by MyGo's headless myui.AccordionBase.
func Accordion(sections []AccordionSection, p Palette) myui.Element {
	acc := myui.AccordionBase()
	return acc.Root.Style(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Radius(DefaultRadii.LG),
		style.Background(p.Elevated),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Overflow(style.Clip),
	).Children(func() {
		for idx, sec := range sections {
			if idx > 0 {
				Divider(p)
			}
			open := sec.Open
			if open == nil {
				open = myui.NewSignal(false)
			}
			parts := acc.Item(open)
			renderDisclosureHeader(parts, open, sec.Header, p)
			body := sec.Body
			parts.Panel(func(panel myui.Element) {
				panel.Style(
					style.Padding(4, 12, 12, 28),
					style.Gap(6),
					style.MinWidth(0),
					DefaultMotion.Transition(MotionFast, DefaultMotion.Out, func(tr *myui.Transition) {
						tr.Opacity = true
					}),
				)
				if body != nil {
					body()
				}
			})
		}
	})
}
