package components

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// ButtonVariant selects visual styling for ActionButton.
type ButtonVariant uint8

const (
	ButtonSecondary ButtonVariant = iota
	ButtonPrimary
	ButtonDanger
	ButtonGhost
)

// CompactIconTone selects color and hover styling for CompactIconButton.
type CompactIconTone uint8

const (
	CompactToneDefault CompactIconTone = iota
	CompactToneAccent
	CompactToneDanger
	CompactToneDisabled
)

// IconButton renders a fixed 24x24 zero-layout-shift toolbar icon button with tooltip.
func IconButton(iconName, tooltip string, active bool, p Palette) myui.Element {
	attrs := []style.Attr{
		style.Width(24),
		style.Height(24),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(5),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(p.Hover)),
	}
	if active {
		attrs = append(attrs, style.Background(p.Selected), style.BorderWidth(1), style.BorderColor(p.LineStrong))
	}
	el := myui.ButtonBase().Style(attrs...)
	if tooltip != "" {
		el = el.Tooltip(tooltip).Label(tooltip)
	}
	iconColor := p.Muted
	if active {
		iconColor = p.Accent
	}
	return el.Children(func() {
		Icon(iconName, 13.5, iconColor)
	})
}

// IconButtonDanger renders a fixed 24x24 destructive toolbar icon button.
func IconButtonDanger(iconName, tooltip string, p Palette) myui.Element {
	el := myui.ButtonBase().Style(
		style.Width(24),
		style.Height(24),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(5),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(p.RemovedBg), style.BorderWidth(1), style.BorderColor(p.Berry.Alpha(0.35))),
	)
	if tooltip != "" {
		el = el.Tooltip(tooltip).Label(tooltip)
	}
	return el.Children(func() {
		Icon(iconName, 13.5, p.Berry)
	})
}

// CompactIconButton renders a dense 20x20 icon button (e.g. diff hunk headers).
func CompactIconButton(iconName, tooltip string, tone CompactIconTone, p Palette) myui.Element {
	attrs := []style.Attr{
		style.Width(20),
		style.Height(20),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(4),
	}
	var iconColor style.Color
	disabled := false
	switch tone {
	case CompactToneAccent:
		iconColor = p.Accent
		attrs = append(attrs, style.Cursor(style.CursorPointer),
			style.Hover(style.Background(p.AddedBg), style.BorderWidth(1), style.BorderColor(p.Accent.Alpha(0.35))))
	case CompactToneDanger:
		iconColor = p.Berry
		attrs = append(attrs, style.Cursor(style.CursorPointer),
			style.Hover(style.Background(p.RemovedBg), style.BorderWidth(1), style.BorderColor(p.Berry.Alpha(0.35))))
	case CompactToneDisabled:
		iconColor = p.Faint
		disabled = true
	default:
		iconColor = p.Muted
		attrs = append(attrs, style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover)))
	}
	el := myui.ButtonBase().Style(attrs...)
	if disabled {
		el = el.AccessDisabled(true)
	}
	if tooltip != "" {
		el = el.Tooltip(tooltip).Label(tooltip)
	}
	return el.Children(func() {
		Icon(iconName, 12, iconColor)
	})
}

// IconCaretButton renders an icon + downward caret trigger for toolbar popover menus.
func IconCaretButton(iconName, tooltip string, open bool, p Palette) myui.Element {
	attrs := []style.Attr{
		style.Direction(style.Horizontal),
		style.Height(24),
		style.PaddingX(5),
		style.Gap(2),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(5),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(p.Hover)),
	}
	if open {
		attrs = append(attrs, style.Background(p.Selected), style.BorderWidth(1), style.BorderColor(p.LineStrong))
	}
	el := myui.ButtonBase().Style(attrs...)
	if tooltip != "" {
		el = el.Tooltip(tooltip).Label(tooltip)
	}
	mainColor, caretColor := p.Muted, p.Faint
	if open {
		mainColor, caretColor = p.Accent, p.Accent
	}
	return el.Children(func() {
		Icon(iconName, 13.5, mainColor)
		Icon("choose", 9, caretColor)
	})
}

// IconToggleButton renders a 26x26 chrome/tab-bar toggle button.
func IconToggleButton(iconName string, iconSize float32, tooltip string, active bool, p Palette) myui.Element {
	if iconSize <= 0 {
		iconSize = 14
	}
	attrs := []style.Attr{
		style.Width(26),
		style.Height(26),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(DefaultRadii.MD),
		style.Cursor(style.CursorPointer),
	}
	iconColor := p.Muted
	if active {
		attrs = append(attrs, style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.LineStrong))
		iconColor = p.Ink
	} else {
		attrs = append(attrs, style.Hover(style.Background(p.Hover)))
	}
	el := myui.ButtonBase().Style(attrs...)
	if tooltip != "" {
		el = el.Tooltip(tooltip).Label(tooltip)
	}
	return el.Children(func() {
		Icon(iconName, iconSize, iconColor)
	})
}

// ActionButton renders a labeled button styled with VibeValley's design tokens.
func ActionButton(label string, variant ButtonVariant, p Palette) myui.Element {
	var bg, border, fg, hoverBg style.Color
	switch variant {
	case ButtonPrimary:
		bg, border, fg, hoverBg = p.Accent, p.Accent, p.OnAccent, p.AccentHover
	case ButtonDanger:
		bg, border, fg, hoverBg = p.Berry, p.Berry, p.OnAccent, p.Berry.Alpha(0.9)
	case ButtonGhost:
		bg, border, fg, hoverBg = style.Transparent, style.Transparent, p.Ink, p.Hover
	default:
		bg, border, fg, hoverBg = p.Side, p.LineStrong, p.Ink, p.Hover
	}
	attrs := []style.Attr{
		style.Direction(style.Horizontal),
		style.Height(DefaultControlHeights.Control),
		style.PaddingX(12),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(DefaultRadii.MD),
		style.Cursor(style.CursorPointer),
		style.Background(bg),
		style.Hover(style.Background(hoverBg)),
	}
	if border.A > 0 {
		attrs = append(attrs, style.BorderWidth(1), style.BorderColor(border))
	}
	return myui.ButtonBase().Label(label).Style(attrs...).Children(func() {
		myui.Text(label).Style(
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeSM.Size),
			style.FontWeight(500),
			style.TextColor(fg),
			style.NoWrap(true),
		)
	})
}

// TextField renders a single-line styled text input backed by a reactive *myui.Signal[string].
func TextField(value *myui.Signal[string], placeholder string, p Palette) *myui.TextInputElement {
	el := myui.TextInput(value)
	el.Style(
		style.Height(DefaultControlHeights.Input),
		style.PaddingX(10),
		style.Radius(DefaultRadii.MD),
		style.Background(p.Page),
		style.BorderWidth(1),
		style.BorderColor(p.LineStrong),
		style.TextColor(p.Ink),
		style.Font(DefaultTypography.Sans),
		style.FontSize(DefaultTypography.SizeSM.Size),
	)
	if placeholder != "" {
		el.Placeholder(placeholder)
	}
	return el
}

// SearchField renders a single-line search input with leading search icon.
func SearchField(value *myui.Signal[string], placeholder string, p Palette) myui.Element {
	return myui.Row().Style(
		style.Height(DefaultControlHeights.Input),
		style.PaddingX(8),
		style.Gap(6),
		style.Align(style.Center),
		style.Radius(DefaultRadii.MD),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.LineStrong),
	).Children(func() {
		Icon("search", 14, p.Faint)
		inp := myui.SearchField(value)
		inp.Style(
			style.Grow(1),
			style.TextColor(p.Ink),
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeSM.Size),
		)
		if placeholder != "" {
			inp.Placeholder(placeholder)
		}
	})
}

// PillBadge renders a compact neutral rounded badge (e.g. language tag, shortcut hint).
func PillBadge(label string, p Palette) myui.Element {
	return myui.Box().Style(
		style.NoShrink(true),
		style.Radius(DefaultRadii.SM),
		style.Background(p.Hover),
		style.PaddingX(6),
		style.PaddingY(2),
	).Children(func() {
		myui.Text(label).Style(
			style.Font(DefaultTypography.Sans),
			style.FontSize(10.5),
			style.TextColor(p.Muted),
			style.NoWrap(true),
		)
	})
}

// Tag renders a semantic status badge using TagTone colors.
func Tag(label string, tone TagTone, p Palette) myui.Element {
	bg, fg := p.TagColors(tone)
	return myui.Box().Style(
		style.NoShrink(true),
		style.Radius(DefaultRadii.SM),
		style.Background(bg),
		style.PaddingX(6),
		style.PaddingY(2),
	).Children(func() {
		myui.Text(label).Style(
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.Size2XS.Size),
			style.FontWeight(500),
			style.TextColor(fg),
			style.NoWrap(true),
		)
	})
}

// StatusDot renders a circular indicator dot.
func StatusDot(size float32, color style.Color) myui.Element {
	if size <= 0 {
		size = 8
	}
	return myui.Box().Style(
		style.Width(size),
		style.Height(size),
		style.NoShrink(true),
		style.Radius(size*0.5),
		style.Background(color),
	)
}

// AvatarChip renders a circular monogram avatar chip.
func AvatarChip(initials string, size float32, bg, fg style.Color) myui.Element {
	if size <= 0 {
		size = 24
	}
	fontSize := size * 0.46
	if fontSize < 9 {
		fontSize = 9
	}
	return myui.Box().Style(
		style.Width(size),
		style.Height(size),
		style.NoShrink(true),
		style.Radius(size*0.5),
		style.Background(bg),
		style.Align(style.Center),
		style.Justify(style.Center),
	).Children(func() {
		myui.Text(initials).Style(
			style.Font(DefaultTypography.Sans),
			style.FontSize(fontSize),
			style.FontWeight(600),
			style.TextColor(fg),
			style.NoWrap(true),
		)
	})
}

// Divider renders a 1px horizontal hairline divider.
func Divider(p Palette) myui.Element {
	return myui.Box().Style(style.Height(1), style.Width(style.Percent(100)), style.Background(p.Line))
}

// PopoverSurface renders an elevated popover/menu container styled with theme tokens and shadow.
func PopoverSurface(width float32, p Palette, fn func()) myui.Element {
	attrs := []style.Attr{
		style.Padding(4),
		style.Gap(1),
		style.Radius(DefaultRadii.LG),
		style.Background(p.Elevated),
		style.BorderWidth(1),
		style.BorderColor(p.LineStrong),
		style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Color: p.Float}),
	}
	if width > 0 {
		attrs = append(attrs, style.Width(width))
	}
	return myui.Column().Style(attrs...).Children(fn)
}

// MenuRow renders a single interactive row inside a popover or context menu.
func MenuRow(iconName, label, shortcut string, danger bool, p Palette) myui.Element {
	hoverBg := p.Hover
	fg := p.Ink
	if danger {
		hoverBg = p.RemovedBg
		fg = p.Berry
	}
	return myui.ButtonBase().Label(label).Style(
		style.Direction(style.Horizontal),
		style.Height(28),
		style.PaddingX(8),
		style.Gap(8),
		style.Radius(DefaultRadii.MD),
		style.Align(style.Center),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(hoverBg)),
	).Children(func() {
		if iconName != "" {
			Icon(iconName, 14, fg)
		}
		myui.Text(label).Style(
			style.Grow(1),
			style.Font(DefaultTypography.Sans),
			style.FontSize(12.5),
			style.TextColor(fg),
			style.NoWrap(true),
		)
		if shortcut != "" {
			myui.Text(shortcut).Style(
				style.Font(DefaultTypography.Mono),
				style.FontSize(11),
				style.TextColor(p.Faint),
				style.NoWrap(true),
			)
		}
	})
}

// MenuDivider renders a hairline separator inside a popover or context menu.
func MenuDivider(p Palette) myui.Element {
	return myui.Box().Style(style.Height(1), style.MarginY(2), style.MarginX(4), style.Background(p.Line))
}

// FloatingPill renders a horizontal floating HUD toolbar pill.
func FloatingPill(p Palette, fn func()) myui.Element {
	return myui.Row().Style(
		style.Gap(3),
		style.PaddingX(6),
		style.PaddingY(4),
		style.Align(style.Center),
		style.Radius(DefaultRadii.XL),
		style.Background(p.Elevated),
		style.BorderWidth(1),
		style.BorderColor(p.LineStrong),
		style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float}),
	).Children(fn)
}

// FloatingCard renders an elevated floating card container (minimaps, inspectors, overlays).
func FloatingCard(p Palette, fn func()) myui.Element {
	return myui.Column().Style(
		style.Radius(DefaultRadii.XL),
		style.Background(p.Elevated),
		style.BorderWidth(1),
		style.BorderColor(p.LineStrong),
		style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Color: p.Float}),
	).Children(fn)
}

// PillDivider renders a vertical hairline separator inside a FloatingPill.
func PillDivider(p Palette) myui.Element {
	return myui.Box().Style(style.Width(1), style.Height(16), style.MarginX(2), style.Background(p.Line))
}

// TooltipBox renders a themed tooltip surface.
func TooltipBox(text string, p Palette) myui.Element {
	return myui.Box().Style(
		style.PaddingX(8),
		style.PaddingY(4),
		style.Radius(DefaultRadii.MD),
		style.Background(p.Elevated),
		style.BorderWidth(1),
		style.BorderColor(p.LineStrong),
		style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 12, Color: p.Float}),
	).Children(func() {
		myui.Text(text).Style(
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeXS.Size),
			style.TextColor(p.Ink),
			style.NoWrap(true),
		)
	})
}

// ScrollContainer returns a vertically scrollable container styled with VibeValley scrollbar tokens.
func ScrollContainer(p Palette, fn func()) myui.Element {
	return myui.ScrollView().
		ScrollbarStyle(myui.ScrollbarStyle{
			ThumbWidth: 6,
			Radius:     3,
			Thumb:      p.Faint.Alpha(0.35),
			Hover:      p.Muted.Alpha(0.6),
			Active:     p.Muted.Alpha(0.8),
		}).
		Children(fn)
}
