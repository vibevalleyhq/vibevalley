package design

import (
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
