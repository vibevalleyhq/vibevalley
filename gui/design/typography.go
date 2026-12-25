package design

import (
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// TextRole identifies a semantic typography slot in the Papertrails design system.
// Every text element in pages and components should choose a role instead of
// assembling ad-hoc Font/FontSize/FontWeight/TextColor tuples.
type TextRole uint8

const (
	// RoleBody is the default 13px regular text for UI copy, nav items, form labels, and list rows.
	RoleBody TextRole = iota
	// RolePageTitle is the 24px semibold page-level display title.
	RolePageTitle
	// RoleTitle is the 16px medium dialog, drawer, or main panel title.
	RoleTitle
	// RoleHeading is the 13px medium card, section, or toolbar heading.
	RoleHeading
	// RoleMuted is the 12px regular secondary text for hints, subtitles, and descriptions.
	RoleMuted
	// RoleCaption is the 11px regular faint text for section overlines, timestamps, and metadata.
	RoleCaption
	// RoleCode is the 12px regular monospace text for inline code, paths, and identifiers.
	RoleCode
	// RoleMetric is the 20px semibold tabular-numeral readout for KPI values.
	RoleMetric
)

// TextAttrs returns the canonical style attributes for a semantic TextRole.
func TextAttrs(role TextRole, p Palette) []style.Attr {
	switch role {
	case RolePageTitle:
		return []style.Attr{
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.Size2XL.Size),
			style.LineHeight(DefaultTypography.Size2XL.LineHeight),
			style.FontWeight(FontWeightSemibold),
			style.TextColor(p.Ink),
		}
	case RoleTitle:
		return []style.Attr{
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeLG.Size),
			style.LineHeight(DefaultTypography.SizeLG.LineHeight),
			style.FontWeight(FontWeightMedium),
			style.TextColor(p.Ink),
		}
	case RoleHeading:
		return []style.Attr{
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeSM.Size),
			style.FontWeight(FontWeightMedium),
			style.TextColor(p.Ink),
		}
	case RoleMuted:
		return []style.Attr{
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeXS.Size),
			style.FontWeight(FontWeightRegular),
			style.TextColor(p.Muted),
		}
	case RoleCaption:
		return []style.Attr{
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.Size2XS.Size),
			style.FontWeight(FontWeightRegular),
			style.TextColor(p.Faint),
		}
	case RoleCode:
		return []style.Attr{
			style.Font(DefaultTypography.Mono),
			style.FontSize(DefaultTypography.SizeXS.Size),
			style.FontWeight(FontWeightRegular),
			style.TextColor(p.Ink),
		}
	case RoleMetric:
		return []style.Attr{
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeXL.Size),
			style.FontWeight(FontWeightSemibold),
			style.FontFeatures("tnum"),
			style.TextColor(p.Ink),
		}
	default: // RoleBody
		return []style.Attr{
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeSM.Size),
			style.FontWeight(FontWeightRegular),
			style.TextColor(p.Ink),
		}
	}
}

// Text renders a semantic Papertrails text element. Optional extra attributes
// are appended after the role defaults to allow targeted overrides (color, layout, alignment).
func Text(s string, role TextRole, p Palette, extra ...style.Attr) myui.Element {
	attrs := TextAttrs(role, p)
	if len(extra) > 0 {
		attrs = append(attrs, extra...)
	}
	return myui.Text(s).Style(attrs...)
}

// Ellipsis renders a single-line ellipsis-truncated semantic text element.
func Ellipsis(s string, role TextRole, p Palette, extra ...style.Attr) myui.Element {
	attrs := TextAttrs(role, p)
	if len(extra) > 0 {
		attrs = append(attrs, extra...)
	}
	return EllipsisText(s, attrs...)
}

// FontSans returns the canonical sans-serif font-family style attribute from DefaultTypography.
func FontSans() style.Attr { return style.Font(DefaultTypography.Sans) }

// FontMono returns the canonical monospace font-family style attribute from DefaultTypography.
func FontMono() style.Attr { return style.Font(DefaultTypography.Mono) }

// FontMonoPreview returns a monospace preview font-family attribute with CJK and monospace fallbacks.
func FontMonoPreview(family string) style.Attr {
	family = strings.TrimSpace(family)
	if family == "" {
		return style.Font("PingFang SC, Menlo, monospace") //cse:allow raw-font font picker CJK preview fallback
	}
	return style.Font(family + ", PingFang SC, Menlo, monospace")
}
