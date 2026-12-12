package design

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

var sectionTitleBase = style.Of(
	style.Grow(1),
	style.MinWidth(0),
	style.Gap(2),
)

// ViewHeader renders a single Papertrails 44px toolbar shared across workbench pages.
func ViewHeader(p Palette, icon, title, subtitle string, right func()) myui.Element {
	return Toolbar(p, func() {
		if icon != "" {
			Icon(icon, 14, p.Muted)
		}
		Text(title, RoleHeading, p, style.SingleLine(true))
		if subtitle != "" {
			Tag(subtitle, TagToneNeutral, p)
		}
	}, right)
}

// SectionTitle renders a standard heading paired with an optional muted hint.
func SectionTitle(p Palette, title, hint string) myui.Element {
	return myui.Column().BaseStyle(sectionTitleBase).Children(func() {
		Text(title, RoleHeading, p)
		if hint != "" {
			Text(hint, RoleMuted, p)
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

// PickLocale returns zhVal when zh is true, otherwise enVal.
func PickLocale(zh bool, zhVal, enVal string) string {
	if zh {
		return zhVal
	}
	return enVal
}

// FormatHumanBytes formats a byte count into human-readable B/KB/MB/GB text.
func FormatHumanBytes(n int64) string {
	if n < 0 {
		n = 0
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case n >= gb:
		return fmt.Sprintf("%.1f GB", float64(n)/float64(gb))
	case n >= mb:
		return fmt.Sprintf("%.1f MB", float64(n)/float64(mb))
	case n >= kb:
		return fmt.Sprintf("%.1f KB", float64(n)/float64(kb))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// FormatCompactTokens formats token counts compactly (e.g. `12.4k`, `1.2M`).
func FormatCompactTokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}
