package design

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// LabeledSegment pairs a localized visible label with a stable accessibility/test label
// so localized UI text and automated English label lookups both resolve cleanly.
type LabeledSegment struct {
	ID        string
	Display   string
	TestLabel string
	Icon      string
	Count     int
}

// SegmentedTabs renders a Paper segmented control from LabeledSegment definitions.
func SegmentedTabs(options []LabeledSegment, activeID string, block bool, onChange func(id string), p Palette) myui.Element {
	segOpts := make([]SegmentedOption, len(options))
	for i, opt := range options {
		lbl := opt.Display
		if opt.Count > 0 {
			lbl = fmt.Sprintf("%s %d", opt.Display, opt.Count)
		}
		segOpts[i] = SegmentedOption{
			ID:        opt.ID,
			Label:     lbl,
			TestLabel: opt.TestLabel,
			Icon:      opt.Icon,
		}
	}
	if block {
		return SegmentedControlBlock(segOpts, activeID, onChange, p)
	}
	return SegmentedControl(segOpts, activeID, onChange, p)
}

var (
	softChipBase = style.Of(
		style.NoShrink(true),
		style.Align(style.Center),
		style.Gap(3),
		style.Radius(DefaultRadii.SM),
		style.PaddingX(6),
		style.PaddingY(1),
	)
	surfaceCardBase = style.Of(
		style.Width(style.Percent(100)),
		style.Radius(DefaultRadii.XL),
		style.BorderWidth(1),
		style.Overflow(style.Clip),
	)
	sectionTitleBase = style.Of(
		style.Grow(1),
		style.MinWidth(0),
		style.Gap(2),
	)
)

// ViewHeader renders a single Papertrails 44px toolbar shared across workbench pages.
func ViewHeader(p Palette, icon, title, subtitle string, right func()) myui.Element {
	return Toolbar(p, func() {
		if icon != "" {
			Icon(icon, 14, p.Muted)
		}
		myui.Text(title).Style(
			style.Font(DefaultTypography.Sans),
			style.FontSize(13),
			style.FontWeight(600),
			style.TextColor(p.Ink),
			style.SingleLine(true),
		)
		if subtitle != "" {
			PillBadge(subtitle, p)
		}
	}, right)
}

// SoftChip renders a compact 11px tinted badge with an optional leading icon.
func SoftChip(text string, bg, border, fg style.Color, iconName string, iconColor style.Color) myui.Element {
	attrs := []style.Attr{
		softChipBase,
		style.Background(bg),
	}
	if border.A > 0 {
		attrs = append(attrs, style.BorderWidth(1), style.BorderColor(border))
	}
	return myui.Row().BaseStyle(attrs...).Children(func() {
		if iconName != "" {
			Icon(iconName, 10, iconColor)
		}
		myui.Text(text).Style(
			style.Font(DefaultTypography.Sans),
			style.FontSize(11),
			style.FontWeight(400),
			style.TextColor(fg),
			style.SingleLine(true),
		)
	})
}

// CountBadge renders a numeric count badge.
func CountBadge(n int, p Palette) myui.Element {
	return CountPill(fmt.Sprintf("%d", n), false, p)
}

// SurfaceCard renders an elevated rounded-XL bordered surface card.
func SurfaceCard(p Palette, body func()) myui.Element {
	return myui.Column().
		BaseStyle(
			surfaceCardBase,
			style.Background(p.Elevated),
			style.BorderColor(p.Line),
		).
		Children(body)
}

// SectionTitle renders a 13px/500 heading paired with an optional 12px muted hint.
func SectionTitle(p Palette, title, hint string) myui.Element {
	return myui.Column().BaseStyle(sectionTitleBase).Children(func() {
		myui.Text(title).Style(
			style.Font(DefaultTypography.Sans),
			style.FontSize(13),
			style.FontWeight(500),
			style.TextColor(p.Ink),
		)
		if hint != "" {
			myui.Text(hint).Style(
				style.Font(DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(400),
				style.TextColor(p.Muted),
			)
		}
	})
}

// WindowWidthOf returns the current window width from a MyGo UI context, or 0 if nil.
func WindowWidthOf(ctx *myui.Context) float32 {
	if ctx != nil {
		return ctx.Size().Get().Width
	}
	return 0
}

// TruncateRunes truncates s to at most maxLen runes, appending an ellipsis when trimmed.
func TruncateRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "…"
}
