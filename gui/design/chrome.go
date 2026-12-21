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

// ImageSourceDims returns the intrinsic pixel/logical dimensions of a decoded image source.
func ImageSourceDims(src myui.ImageSource) (float32, float32, bool) {
	switch v := src.(type) {
	case *myui.Bitmap:
		w, h := v.Size()
		if w > 0 && h > 0 {
			return float32(w), float32(h), true
		}
	case *myui.SVG:
		w, h := v.Size()
		if w > 0 && h > 0 {
			return w, h, true
		}
	}
	return 0, 0, false
}

// TruncateRunes truncates s to at most maxLen runes, ending with "…" when trimmed.
func TruncateRunes(s string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	if maxLen == 1 {
		return "…"
	}
	return string(r[:maxLen-1]) + "…"
}

// LiveVoiceBarProps configures the canonical LiveVoiceBar strip shared by desktop shell and inbox views.
type LiveVoiceBarProps struct {
	Label       string
	DotColor    style.Color
	Background  style.Color
	BorderColor style.Color
	Title       string
	PhaseTag    string
	WarningTag  string
	Subtitle    string
	Actions     func()
}

// LiveVoiceBar renders the horizontal live voice call status strip with dot, icon, status tags, transcript tail, and actions.
func LiveVoiceBar(p Palette, props LiveVoiceBarProps) myui.Element {
	bg := props.Background
	if bg.A == 0 {
		bg = p.OkSoft
	}
	border := props.BorderColor
	if border.A == 0 {
		border = p.Accent.Alpha(0.28)
	}
	dotColor := props.DotColor
	if dotColor.A == 0 {
		dotColor = p.Leaf
	}
	row := myui.Row().Style(
		style.NoShrink(true),
		style.Width(style.Percent(100)),
		style.Padding(6, 14),
		style.Gap(10),
		style.Align(style.Center),
		style.Justify(style.SpaceBetween),
		style.Background(bg),
		style.BorderWidth(0, 0, 1, 0),
		style.BorderColor(border),
	)
	if props.Label != "" {
		row = row.Label(props.Label)
	}
	return row.Children(func() {
		myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
			StatusDot(7, dotColor)
			Icon("call", 13, p.Ink)
			if props.Title != "" {
				Ellipsis(props.Title, RoleBody, p, style.MinWidth(0))
			}
			if props.PhaseTag != "" {
				Tag(props.PhaseTag, TagToneInfo, p)
			}
			if props.WarningTag != "" {
				Tag(props.WarningTag, TagToneWait, p)
			}
			if props.Subtitle != "" {
				Ellipsis(props.Subtitle, RoleMuted, p, style.MinWidth(0))
			}
		})
		if props.Actions != nil {
			myui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(props.Actions)
		}
	})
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
