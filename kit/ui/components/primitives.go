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

// IconButton renders a fixed 28x28 zero-layout-shift toolbar icon button with tooltip.
func IconButton(iconName, tooltip string, active bool, p Palette) myui.Element {
	attrs := []style.Attr{
		style.Width(DefaultControlHeights.Control),
		style.Height(DefaultControlHeights.Control),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(DefaultRadii.MD),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
		style.Cursor(style.CursorPointer),
		style.FocusVisible(style.BorderColor(p.Focus)),
		style.Pressed(style.Opacity(0.86)),
	}
	if active {
		attrs = append(attrs, style.Background(p.Selected), style.Hover(style.Background(p.Selected)))
	} else {
		attrs = append(attrs, style.Hover(style.Background(p.Hover)))
	}
	el := myui.ButtonBase().Selected(active).AccessSelected(active).Style(attrs...)
	if tooltip != "" {
		el = el.Tooltip(tooltip).Label(tooltip)
	}
	iconColor := p.Muted
	if active {
		iconColor = p.Ink
	}
	return el.Children(func() {
		Icon(iconName, 16, iconColor)
	})
}

// IconButtonDanger renders a fixed 28x28 destructive toolbar icon button.
func IconButtonDanger(iconName, tooltip string, p Palette) myui.Element {
	el := myui.ButtonBase().Style(
		style.Width(DefaultControlHeights.Control),
		style.Height(DefaultControlHeights.Control),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(DefaultRadii.MD),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(p.BadSoft)),
		style.FocusVisible(style.BorderColor(p.Focus)),
		style.Pressed(style.Opacity(0.86)),
	)
	if tooltip != "" {
		el = el.Tooltip(tooltip).Label(tooltip)
	}
	return el.Children(func() {
		Icon(iconName, 16, p.Berry)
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
		style.Radius(DefaultRadii.SM),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
		style.FocusVisible(style.BorderColor(p.Focus)),
		style.Pressed(style.Opacity(0.86)),
	}
	var iconColor style.Color
	disabled := false
	switch tone {
	case CompactToneAccent:
		iconColor = p.Accent
		attrs = append(attrs, style.Cursor(style.CursorPointer),
			style.Hover(style.Background(p.AddedBg), style.BorderColor(p.Accent.Alpha(0.35))))
	case CompactToneDanger:
		iconColor = p.Berry
		attrs = append(attrs, style.Cursor(style.CursorPointer),
			style.Hover(style.Background(p.RemovedBg), style.BorderColor(p.Berry.Alpha(0.35))))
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
		style.Height(DefaultControlHeights.Compact),
		style.PaddingX(5),
		style.Gap(2),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(DefaultRadii.SM),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(p.Hover)),
		style.FocusVisible(style.BorderColor(p.Focus)),
		style.Pressed(style.Opacity(0.86)),
	}
	if open {
		attrs = append(attrs, style.Background(p.Selected), style.BorderColor(p.LineStrong))
	}
	el := myui.ButtonBase().Expanded(open).Style(attrs...)
	if tooltip != "" {
		el = el.Tooltip(tooltip).Label(tooltip)
	}
	mainColor, caretColor := p.Muted, p.Faint
	if open {
		mainColor, caretColor = p.Accent, p.Accent
	}
	return el.Children(func() {
		Icon(iconName, 14, mainColor)
		Icon("choose", 10, caretColor)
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
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
		style.Cursor(style.CursorPointer),
		style.FocusVisible(style.BorderColor(p.Focus)),
		style.Pressed(style.Opacity(0.86)),
	}
	iconColor := p.Muted
	if active {
		attrs = append(attrs, style.Background(p.Elevated), style.BorderColor(p.LineStrong), style.Hover(style.Background(p.Hover)))
		iconColor = p.Ink
	} else {
		attrs = append(attrs, style.Hover(style.Background(p.Hover)))
	}
	el := myui.ButtonBase().
		Role(myui.RoleToggleButton).
		Checked(active).
		Selected(active).
		AccessSelected(active).
		Style(attrs...)
	if tooltip != "" {
		el = el.Tooltip(tooltip).Label(tooltip)
	}
	return el.Children(func() {
		Icon(iconName, iconSize, iconColor)
	})
}

// ActionButton renders a labeled button styled with VibeValley's Papertrails design tokens.
func ActionButton(label string, variant ButtonVariant, p Palette) myui.Element {
	return ActionButtonWithIcon("", label, variant, p)
}

// ActionButtonWithIcon renders a Papertrails button with an optional leading icon.
// Matches apps/mac/ui/design/Button.tsx: h-7 (28px), px-2.5 (10px), gap-1.5 (6px),
// rounded-md (6px), 14px icon, 400 regular for plain/quiet and 500 medium for primary/destructive, zero shadow.
func ActionButtonWithIcon(iconName, label string, variant ButtonVariant, p Palette) myui.Element {
	var bg, border, fg, hoverBg, hoverBorder style.Color
	switch variant {
	case ButtonPrimary:
		bg, border, fg, hoverBg, hoverBorder = p.Accent, p.Accent, p.OnAccent, p.AccentHover, p.AccentHover
	case ButtonDanger:
		bg, border, fg, hoverBg, hoverBorder = p.Berry, p.Berry, p.OnAccent, p.Berry.Alpha(0.9), p.Berry.Alpha(0.9)
	case ButtonGhost:
		bg, border, fg, hoverBg, hoverBorder = style.Transparent, style.Transparent, p.Ink, p.Hover, style.Transparent
	default:
		bg, border, fg, hoverBg, hoverBorder = p.Page, p.Line, p.Ink, p.Hover, p.Faint
	}
	hoverAttrs := []style.Attr{style.Background(hoverBg)}
	if hoverBorder.A > 0 {
		hoverAttrs = append(hoverAttrs, style.BorderColor(hoverBorder))
	}
	attrs := []style.Attr{
		style.Direction(style.Horizontal),
		style.Height(DefaultControlHeights.Control),
		style.PaddingX(10),
		style.Gap(6),
		style.NoShrink(true),
		style.MinWidth(0),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(DefaultRadii.MD),
		style.BorderWidth(1),
		style.BorderColor(border),
		style.Cursor(style.CursorPointer),
		style.Background(bg),
		style.Hover(hoverAttrs...),
		style.FocusVisible(style.BorderColor(p.Focus)),
		style.Pressed(style.Opacity(0.86)),
	}
	weight := style.Weight(FontWeightMedium)
	return myui.ButtonBase().Label(label).Style(attrs...).Children(func() {
		if iconName != "" {
			Icon(iconName, 14, fg)
		}
		if label != "" {
			myui.Text(label).Style(
				style.Font(DefaultTypography.Sans),
				style.FontSize(DefaultTypography.SizeSM.Size),
				style.FontWeight(weight),
				style.TextColor(fg),
				style.SingleLine(true),
			)
		}
	})
}

// TextField renders a single-line Papertrails text input backed by a reactive *myui.Signal[string].
// Uses TextInputBase so there is strictly one crisp border and zero nested input chrome.
func TextField(value *myui.Signal[string], placeholder string, p Palette) *myui.TextInputElement {
	el := myui.TextInputBase(value)
	el.Style(
		style.Height(DefaultControlHeights.Input),
		style.PaddingX(10),
		style.PaddingY(6),
		style.Radius(DefaultRadii.MD),
		style.Background(p.Page),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Hover(style.BorderColor(p.Faint)),
		style.Focused(style.BorderColor(p.Focus)),
		style.TextColor(p.Ink),
		style.Font(DefaultTypography.Sans),
		style.FontSize(DefaultTypography.SizeSM.Size),
		style.FontWeight(400),
		style.Overflow(style.Clip),
	)
	if placeholder != "" {
		el.Placeholder(placeholder)
	}
	return el
}

// SearchFieldLabels provides injectable localized labels for SearchField.
type SearchFieldLabels struct {
	ClearLabel string
}

// SearchFieldOptions configures SearchFieldWithOptions (optional AutoFocus, OnTextKey, localized labels).
type SearchFieldOptions struct {
	Placeholder string
	Shortcut    string
	AutoFocus   bool
	OnTextKey   func(myui.TextKey) bool
	Labels      SearchFieldLabels
}

// SearchField renders a single-border Papertrails search input with a leading search icon
// and automatic clear control when non-empty (zero nested borders or duplicate magnifiers).
func SearchField(value *myui.Signal[string], placeholder string, p Palette) myui.Element {
	return SearchFieldWithOptions(value, SearchFieldOptions{Placeholder: placeholder}, p)
}

// SearchFieldWithHint renders a single-border Papertrails search input with an optional
// trailing keyboard shortcut KeyCap (e.g. "⌘J") when empty.
// Matches apps/mac/ui/design/Field.tsx: h-7 (28px), px-2 (8px), gap-1.5 (6px), icon 14px.
func SearchFieldWithHint(value *myui.Signal[string], placeholder, shortcut string, p Palette) myui.Element {
	return SearchFieldWithOptions(value, SearchFieldOptions{Placeholder: placeholder, Shortcut: shortcut}, p)
}

// SearchFieldWithOptions renders SearchField with explicit AutoFocus, OnTextKey, and localized labels.
func SearchFieldWithOptions(value *myui.Signal[string], opts SearchFieldOptions, p Palette) myui.Element {
	clearLabel := opts.Labels.ClearLabel
	if clearLabel == "" {
		clearLabel = "Clear search"
	}
	return myui.Row().Role(myui.RoleSearch).Style(
		style.Height(DefaultControlHeights.Control),
		style.MinWidth(140),
		style.PaddingX(8),
		style.Gap(6),
		style.Align(style.Center),
		style.Radius(DefaultRadii.MD),
		style.Background(p.Page),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Hover(style.BorderColor(p.Faint)),
		style.FocusWithin(style.BorderColor(p.Focus)),
		style.Overflow(style.Clip),
	).Children(func() {
		Icon("search", 14, p.Faint)
		inp := myui.TextInputBase(value).Search()
		inp.Style(
			style.Grow(1),
			style.MinWidth(0),
			style.Height(DefaultControlHeights.Compact),
			style.Padding(0),
			style.Background(style.Transparent),
			style.BorderWidth(0),
			style.TextColor(p.Ink),
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeSM.Size),
			style.FontWeight(FontWeightRegular),
			style.Overflow(style.Clip),
		)
		if opts.Placeholder != "" {
			inp.Placeholder(opts.Placeholder)
		}
		if opts.AutoFocus {
			inp.AutoFocus()
		}
		if opts.OnTextKey != nil {
			inp.OnTextKey(opts.OnTextKey)
		}
		myui.Dynamic(func() {
			hasValue := value != nil && value.Get() != ""
			if hasValue {
				myui.ButtonBase().Label(clearLabel).Style(
					style.Width(18),
					style.Height(18),
					style.NoShrink(true),
					style.Radius(DefaultRadii.SM),
					style.BorderWidth(1),
					style.BorderColor(style.Transparent),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Cursor(style.CursorPointer),
					style.Hover(style.Background(p.Hover)),
					style.FocusVisible(style.BorderColor(p.Focus)),
					style.Pressed(style.Opacity(0.86)),
				).OnClick(func() {
					value.Set("")
				}).Children(func() {
					Icon("close", 10, p.Muted)
				})
			} else if opts.Shortcut != "" {
				KeyCap(opts.Shortcut, p)
			}
		})
	})
}

// PillBadge renders a compact neutral rounded badge (e.g. issue tag pill, language tag, metadata pill).
// Matches TSX TagPills: rounded-sm (4px), border-line, bg-side, px-1.5 py-px, 11px 400 regular text-muted.
func PillBadge(label string, p Palette) myui.Element {
	return myui.Box().Style(
		style.NoShrink(true),
		style.MinWidth(0),
		style.Radius(DefaultRadii.SM),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.PaddingX(6),
		style.PaddingY(1),
	).Children(func() {
		myui.Text(label).Style(
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.Size2XS.Size),
			style.FontWeight(400),
			style.TextColor(p.Muted),
			style.SingleLine(true),
		)
	})
}

// Tag renders a semantic status badge using Papertrails TagTone colors.
func Tag(label string, tone TagTone, p Palette) myui.Element {
	return TagWithIcon("", label, tone, p)
}

// TagWithIcon renders a semantic status badge with an optional leading 12px icon.
// Matches apps/mac/ui/design/Tag.tsx: h-5 (20px), px-1.5 (6px), gap-1 (4px), rounded-sm (4px),
// 12px text-xs font-medium (500), no border on neutral.
func TagWithIcon(iconName, label string, tone TagTone, p Palette) myui.Element {
	bg, fg := p.TagColors(tone)
	return myui.Box().Style(
		style.Direction(style.Horizontal),
		style.Height(20),
		style.NoShrink(true),
		style.MinWidth(0),
		style.Align(style.Center),
		style.Gap(4),
		style.Radius(DefaultRadii.SM),
		style.Background(bg),
		style.PaddingX(6),
	).Children(func() {
		if iconName != "" {
			Icon(iconName, 12, fg)
		}
		myui.Text(label).Style(
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeXS.Size),
			style.FontWeight(FontWeightMedium),
			style.TextColor(fg),
			style.SingleLine(true),
		)
	})
}

// CountPill renders a subtle tabular-nums count badge (column counts, sidebar totals).
// Matches apps/mac/ui/design/Tag.tsx CountPill: rounded-full px-1.5 py-px bg-hover/bg-page, 11px 500.
func CountPill(count string, active bool, p Palette) myui.Element {
	bg := p.Hover
	fg := p.Muted
	if active {
		bg = p.Page
		fg = p.Ink
	}
	return myui.Box().Style(
		style.NoShrink(true),
		style.Radius(DefaultRadii.Full),
		style.Background(bg),
		style.PaddingX(6),
		style.PaddingY(1),
	).Children(func() {
		myui.Text(count).Style(
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.Size2XS.Size),
			style.LineHeight(DefaultTypography.Size2XS.LineHeight),
			style.FontWeight(FontWeightMedium),
			style.FontFeatures("tnum"),
			style.TextColor(fg),
			style.SingleLine(true),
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
			style.FontWeight(FontWeightRegular),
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
	return myui.ButtonBase().Role(myui.RoleMenuItem).Label(label).Style(
		style.Direction(style.Horizontal),
		style.Height(DefaultControlHeights.Control),
		style.MinWidth(0),
		style.PaddingX(8),
		style.Gap(8),
		style.Radius(DefaultRadii.MD),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
		style.Align(style.Center),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(hoverBg)),
		style.FocusVisible(style.BorderColor(p.Focus)),
		style.Pressed(style.Opacity(0.86)),
	).Children(func() {
		if iconName != "" {
			Icon(iconName, 14, fg)
		}
		myui.Text(label).Style(
			style.Grow(1),
			style.MinWidth(0),
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeSM.Size),
			style.FontWeight(400),
			style.TextColor(fg),
			style.SingleLine(true),
		)
		if shortcut != "" {
			myui.Text(shortcut).Style(
				style.Font(DefaultTypography.Mono),
				style.FontSize(11),
				style.TextColor(p.Faint),
				style.SingleLine(true),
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
			style.SingleLine(true),
		)
	})
}

// ScrollContainer returns a vertically scrollable container styled with VibeValley scrollbar tokens.
// Defaults to Grow(1) + MinHeight(0) + MinWidth(0) so flex parents keep a bounded viewport height.
func ScrollContainer(p Palette, fn func()) myui.Element {
	return myui.ScrollView().
		Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0)).
		ScrollbarStyle(myui.ScrollbarStyle{
			ThumbWidth: 6,
			Radius:     3,
			Thumb:      p.Faint.Alpha(0.35),
			Hover:      p.Muted.Alpha(0.6),
			Active:     p.Muted.Alpha(0.8),
		}).
		Children(fn)
}
