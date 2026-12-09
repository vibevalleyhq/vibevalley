package trajectory

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

func sans(size float32, weight int, col style.Color) []style.Attr {
	return []style.Attr{
		style.Font(design.DefaultTypography.Sans),
		style.FontSize(size),
		style.FontWeight(weight),
		style.TextColor(col),
	}
}

func monoAttrs(size float32, weight int, col style.Color) []style.Attr {
	return []style.Attr{
		style.Font(design.DefaultTypography.Mono),
		style.FontSize(size),
		style.FontWeight(weight),
		style.TextColor(col),
	}
}

// label renders single-line sans text.
func label(s string, size float32, weight int, col style.Color) myui.Element {
	return myui.Text(s).Style(append(sans(size, weight, col), style.SingleLine(true))...)
}

// labelGrow renders single-line sans text that fills and truncates in a row.
func labelGrow(s string, size float32, weight int, col style.Color) myui.Element {
	return myui.Text(s).Style(append(sans(size, weight, col), style.SingleLine(true), style.Grow(1), style.MinWidth(0))...)
}

// body renders wrapping sans text.
func body(s string, size float32, col style.Color) myui.Element {
	return myui.Text(s).Style(append(sans(size, 400, col), style.MinWidth(0))...)
}

// monoBody renders wrapping monospace text.
func monoBody(s string, size float32, col style.Color) myui.Element {
	return myui.Text(s).Style(append(monoAttrs(size, 400, col), style.MinWidth(0))...)
}

func toneFg(p design.Palette, t StepTone) style.Color {
	switch t {
	case ToneLeaf:
		return p.OkInk
	case ToneWheat:
		return p.WarnInk
	case ToneBerry, ToneBad:
		return p.Berry
	case ToneWater:
		return p.Water
	}
	return p.Muted
}

func toneBg(p design.Palette, t StepTone) style.Color {
	switch t {
	case ToneLeaf:
		return p.OkSoft
	case ToneWheat:
		return p.WarnSoft
	case ToneBerry, ToneBad:
		return p.BadSoft
	case ToneWater:
		return p.InfoSoft
	}
	return p.Hover
}

// toneBar is the solid waterfall colour of a tone.
func toneBar(p design.Palette, t StepTone) style.Color {
	switch t {
	case ToneLeaf:
		return p.Leaf
	case ToneWheat:
		return p.Wheat
	case ToneBerry, ToneBad:
		return p.Berry
	case ToneWater:
		return p.Water
	}
	return p.Faint
}

// pill renders a small tinted badge.
func pill(text string, bg, fg style.Color) myui.Element {
	return myui.Row().Style(
		style.NoShrink(true),
		style.Align(style.Center),
		style.Radius(components.DefaultRadii.SM),
		style.Background(bg),
		style.PaddingX(6),
		style.PaddingY(1),
	).Children(func() {
		label(text, 10, 600, fg)
	})
}

// toggleButton is a labeled button whose look follows a reactive selected state.
func toggleButton(id, text string, p design.Palette, selected func() bool, onClick func()) myui.Element {
	return myui.ButtonBase().Label(id).Style(
		style.Direction(style.Horizontal),
		style.Height(22),
		style.PaddingX(8),
		style.Gap(4),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Radius(components.DefaultRadii.SM),
		style.Cursor(style.CursorPointer),
		style.Background(func() style.Color {
			if selected() {
				return p.Elevated
			}
			return style.Transparent
		}),
		style.Hover(style.Background(p.Hover)),
		style.FocusVisible(style.BorderColor(p.Focus)),
	).OnClick(onClick).Children(func() {
		myui.Text(text).Style(
			style.Font(design.DefaultTypography.Sans),
			style.FontSize(11),
			style.FontWeight(500),
			style.SingleLine(true),
			style.TextColor(func() style.Color {
				if selected() {
					return p.Ink
				}
				return p.Muted
			}),
		)
	})
}

// segmentRail is the rounded track hosting toggleButtons.
func segmentRail(p design.Palette, id string) myui.Element {
	return myui.Row().Label(id).Style(
		style.NoShrink(true),
		style.Align(style.Center),
		style.Gap(2),
		style.Padding(2),
		style.Radius(components.DefaultRadii.MD),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	)
}

// codeBox is a bordered monospace block surface.
func codeBox(p design.Palette) myui.Element {
	return myui.Column().Style(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Padding(8, 10, 8, 10),
		style.Radius(components.DefaultRadii.MD),
		style.Background(p.CodeBg),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	)
}
