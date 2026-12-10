package design

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// MetricCardOptions configures a MetricCard KPI readout.
type MetricCardOptions struct {
	Label         string
	Value         string
	Delta         string
	ValueColor    style.Color
	HasValueColor bool
}

// CalloutTone classifies semantic coloring for CalloutBox and CalloutCard.
type CalloutTone string

const (
	CalloutInfo    CalloutTone = "info"
	CalloutTip     CalloutTone = "tip"
	CalloutWarning CalloutTone = "warning"
	CalloutDanger  CalloutTone = "danger"
	CalloutSuccess CalloutTone = "success"
)

// TableColumn describes a column header and alignment for DataTable.
type TableColumn struct {
	Label string
	Align style.Alignment
}

// PillChoice describes one selectable pill tab or option.
type PillChoice struct {
	ID    string
	Label string
}

// CardBox renders a bordered surface card with optional title and subtitle header.
func CardBox(title, subtitle string, p Palette, children func()) myui.Element {
	return myui.Column().Style(
		style.Gap(8),
		style.Padding(12),
		style.Radius(DefaultRadii.LG),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	).Children(func() {
		if title != "" || subtitle != "" {
			myui.Column().Style(style.Gap(2)).Children(func() {
				if title != "" {
					Text(title, RoleHeading, p)
				}
				if subtitle != "" {
					Text(subtitle, RoleMuted, p)
				}
			})
		}
		if children != nil {
			children()
		}
	})
}

// MetricCard renders a bordered KPI metric card with label, prominent value, and optional delta.
func MetricCard(opts MetricCardOptions, p Palette) myui.Element {
	valColor := p.Ink
	if opts.HasValueColor {
		valColor = opts.ValueColor
	}
	return myui.Column().Style(
		style.Gap(4),
		style.Padding(10),
		style.Radius(DefaultRadii.MD),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	).Children(func() {
		Text(opts.Label, RoleCaption, p)
		Text(opts.Value, RoleMetric, p, style.TextColor(valColor))
		if opts.Delta != "" {
			Text(opts.Delta, RoleCaption, p, style.TextColor(p.Accent))
		}
	})
}

// ProgressCard renders a bordered card with a label, tabular percentage readout, and Progress bar.
func ProgressCard(label string, ratio float64, p Palette) myui.Element {
	if math.IsNaN(ratio) || ratio < 0 {
		ratio = 0
	} else if ratio > 1 {
		ratio = 1
	}
	pct := fmt.Sprintf("%d%%", int(math.Round(ratio*100)))
	return myui.Column().Style(
		style.Gap(6),
		style.Padding(10),
		style.Radius(DefaultRadii.MD),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	).Children(func() {
		myui.Row().Style(style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			Text(label, RoleCaption, p)
			Text(pct, RoleCaption, p, style.TextColor(p.Ink), style.FontFeatures("tnum"), style.NoWrap(true))
		})
		Progress(float32(ratio), false, p)
	})
}

// CalloutColors returns (leftBorder, background, titleForeground) for a CalloutTone.
func CalloutColors(tone CalloutTone, p Palette) (border, bg, titleFG style.Color) {
	switch tone {
	case CalloutTip:
		return p.Accent, p.OkSoft, p.OkInk
	case CalloutWarning:
		return p.Wheat, p.WarnSoft, p.WarnInk
	case CalloutDanger:
		return p.Berry, p.BadSoft, p.Berry
	case CalloutSuccess:
		return p.Leaf, p.OkSoft, p.OkInk
	default:
		return p.Water, p.Side, p.Water
	}
}

// CalloutBox renders a left-accented tinted callout container with an optional title and custom body.
func CalloutBox(tone CalloutTone, title string, p Palette, body func()) myui.Element {
	border, bg, titleFG := CalloutColors(tone, p)
	return myui.Row().Style(
		style.Radius(DefaultRadii.MD),
		style.Background(bg),
		style.Overflow(style.Clip),
	).Children(func() {
		myui.Box().Style(style.Width(3), style.Background(border))
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4), style.PaddingX(12), style.PaddingY(8)).Children(func() {
			if strings.TrimSpace(title) != "" {
				Text(title, RoleHeading, p, style.TextColor(titleFG))
			}
			if body != nil {
				body()
			}
		})
	})
}

// CalloutCard renders a left-accented tinted callout with an optional title and plain text body.
func CalloutCard(tone CalloutTone, title, body string, p Palette) myui.Element {
	return CalloutBox(tone, title, p, func() {
		Text(body, RoleBody, p)
	})
}

// LabeledDivider renders a horizontal rule with an optional centered muted label.
func LabeledDivider(label string, p Palette) myui.Element {
	return myui.Row().Style(style.Gap(8), style.Align(style.Center), style.MarginY(4)).Children(func() {
		myui.Box().Style(style.Grow(1), style.Height(1), style.Background(p.Line))
		if label != "" {
			Text(label, RoleCaption, p, style.TextColor(p.Faint), style.NoWrap(true))
			myui.Box().Style(style.Grow(1), style.Height(1), style.Background(p.Line))
		}
	})
}

// DataTable renders a bordered table with header row, dividers, and zebra-striped rows.
func DataTable(columns []TableColumn, rows [][]string, p Palette) myui.Element {
	return myui.Column().Style(
		style.Background(p.Page),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Radius(DefaultRadii.MD),
		style.Overflow(style.Clip),
	).Children(func() {
		if len(columns) > 0 {
			myui.Row().Style(style.Background(p.Side), style.PaddingX(8), style.PaddingY(6), style.Gap(8)).Children(func() {
				for _, col := range columns {
					Text(col.Label, RoleMuted, p,
						style.Grow(1),
						style.TextAlign(col.Align),
						style.FontWeight(FontWeightMedium),
						style.TextColor(p.Ink),
					)
				}
			})
		}
		for rIdx, row := range rows {
			Divider(p)
			rowAttrs := []style.Attr{style.PaddingX(8), style.PaddingY(5), style.Gap(8)}
			if rIdx%2 == 1 {
				rowAttrs = append(rowAttrs, style.Background(p.Hover))
			}
			myui.Row().Style(rowAttrs...).Children(func() {
				for cIdx, cell := range row {
					align := style.Start
					if cIdx < len(columns) {
						align = columns[cIdx].Align
					}
					Text(cell, RoleBody, p, style.Grow(1), style.TextAlign(align))
				}
			})
		}
	})
}

// PillButton renders a compact bordered pill button with explicit surface, border, and ink colors.
func PillButton(label string, bg, border, fg style.Color, onClick func()) myui.Element {
	el := myui.ButtonBase().Style(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.PaddingX(10),
		style.PaddingY(4),
		style.Radius(DefaultRadii.MD),
		style.Background(bg),
		style.BorderWidth(1),
		style.BorderColor(border),
		style.Cursor(style.CursorPointer),
	).Label(label)
	if onClick != nil {
		el = el.OnClick(onClick)
	}
	return el.Children(func() {
		myui.Text(label).Style(
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeSM.Size),
			style.FontWeight(FontWeightRegular),
			style.TextColor(fg),
			style.NoWrap(true),
		)
	})
}

// PillTabs renders a horizontal row of selectable pill tabs separated by a divider from body.
func PillTabs(tabs []PillChoice, activeID string, onSelect func(string), p Palette, body func()) myui.Element {
	return myui.Column().Style(style.Gap(8)).Children(func() {
		myui.Row().Style(style.Gap(4), style.Wrap(true)).Children(func() {
			for _, tab := range tabs {
				t := tab
				bg, border, fg := p.Page, p.Line, p.Muted
				if t.ID == activeID {
					bg, border, fg = p.Selected, p.Accent, p.Ink
				}
				PillButton(t.Label, bg, border, fg, func() {
					if onSelect != nil {
						onSelect(t.ID)
					}
				})
			}
		})
		Divider(p)
		if body != nil {
			body()
		}
	})
}

// PillSelect renders a labeled group of selectable pill options.
func PillSelect(label string, options []PillChoice, selected string, onSelect func(string), p Palette) myui.Element {
	return myui.Column().Style(style.Gap(6)).Children(func() {
		if label != "" {
			Text(label, RoleMuted, p)
		}
		myui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
			for _, opt := range options {
				o := opt
				bg, border, fg := p.Page, p.Line, p.Muted
				if o.ID == selected {
					bg, border, fg = p.Selected, p.Accent, p.Ink
				}
				PillButton(o.Label, bg, border, fg, func() {
					if onSelect != nil {
						onSelect(o.ID)
					}
				})
			}
		})
	})
}
