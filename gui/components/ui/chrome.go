package ui

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/kit/shiki"
	"vibevalley.dev/vibevalley/kit/ui/components"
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
func SegmentedTabs(options []LabeledSegment, activeID string, block bool, onChange func(id string), p design.Palette) myui.Element {
	segOpts := make([]components.SegmentedOption, len(options))
	for i, opt := range options {
		lbl := opt.Display
		if opt.Count > 0 {
			lbl = fmt.Sprintf("%s %d", opt.Display, opt.Count)
		}
		segOpts[i] = components.SegmentedOption{
			ID:        opt.ID,
			Label:     lbl,
			TestLabel: opt.TestLabel,
			Icon:      opt.Icon,
		}
	}
	if block {
		return components.SegmentedControlBlock(segOpts, activeID, onChange, p)
	}
	return components.SegmentedControl(segOpts, activeID, onChange, p)
}

// ViewHeader renders a single Papertrails 44px toolbar shared across workbench pages.
func ViewHeader(p design.Palette, icon, title, subtitle string, right func()) {
	components.Toolbar(p, func() {
		if icon != "" {
			components.Icon(icon, 14, p.Muted)
		}
		myui.Text(title).Style(
			style.Font(design.DefaultTypography.Sans),
			style.FontSize(13),
			style.FontWeight(600),
			style.TextColor(p.Ink),
			style.SingleLine(true),
		)
		if subtitle != "" {
			components.PillBadge(subtitle, p)
		}
	}, right)
}

// SoftChip renders a compact 11px tinted badge with an optional leading icon.
func SoftChip(text string, bg, border, fg style.Color, iconName string, iconColor style.Color) myui.Element {
	attrs := []style.Attr{
		style.NoShrink(true),
		style.Align(style.Center),
		style.Gap(3),
		style.Radius(components.DefaultRadii.SM),
		style.Background(bg),
		style.PaddingX(6),
		style.PaddingY(1),
	}
	if border.A > 0 {
		attrs = append(attrs, style.BorderWidth(1), style.BorderColor(border))
	}
	return myui.Row().Style(attrs...).Children(func() {
		if iconName != "" {
			components.Icon(iconName, 10, iconColor)
		}
		myui.Text(text).Style(
			style.Font(design.DefaultTypography.Sans),
			style.FontSize(11),
			style.FontWeight(400),
			style.TextColor(fg),
			style.SingleLine(true),
		)
	})
}

// CountPill renders a numeric count badge.
func CountPill(n int, p design.Palette) myui.Element {
	return components.CountPill(fmt.Sprintf("%d", n), false, p)
}

// SurfaceCard renders an elevated rounded-XL bordered surface card.
func SurfaceCard(p design.Palette, body func()) {
	myui.Column().
		Style(
			style.Width(style.Percent(100)),
			style.Radius(components.DefaultRadii.XL),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Overflow(style.Clip),
		).
		Children(body)
}

// SectionTitle renders a 13px/500 heading paired with an optional 12px muted hint.
func SectionTitle(p design.Palette, title, hint string) {
	myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
		myui.Text(title).Style(
			style.Font(design.DefaultTypography.Sans),
			style.FontSize(13),
			style.FontWeight(500),
			style.TextColor(p.Ink),
		)
		if hint != "" {
			myui.Text(hint).Style(
				style.Font(design.DefaultTypography.Sans),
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

// DetectCodeLanguage infers a Shiki syntax-highlighting language name from a file path.
func DetectCodeLanguage(path string) string {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	if ext == "" || shiki.IsPlainLang(ext) {
		return "text"
	}
	switch ext {
	case "go", "json", "yaml", "yml", "toml", "sh", "bash", "zsh", "sql", "html", "css", "py", "python":
		return ext
	case "ts", "tsx":
		return "typescript"
	case "js", "jsx", "mjs":
		return "javascript"
	case "md", "markdown":
		return "markdown"
	case "rs":
		return "rust"
	default:
		return "go"
	}
}
