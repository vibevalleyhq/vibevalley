package design

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// CollapsibleHeader configures the trigger row of a `paper` Collapsible or Accordion section.
type CollapsibleHeader struct {
	Title    string
	Subtitle string
	Badge    string
	Icon     string
}

// AccordionSection defines one disclosure section inside a `paper` Accordion.
type AccordionSection struct {
	Open   *myui.Signal[bool]
	Header CollapsibleHeader
	Body   func()
}

func renderDisclosureHeader(parts *myui.CollapsibleParts, open *myui.Signal[bool], header CollapsibleHeader, p Palette) {
	hg := NewHoverGroup()
	hg.Attach(parts.Trigger.Label(header.Title).Style(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.PaddingX(10),
		style.PaddingY(7),
		style.Gap(8),
		style.Align(style.Center),
		style.Radius(DefaultRadii.MD),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
		style.Background(style.Transparent),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(p.Hover)),
		style.FocusVisible(style.BorderColor(p.Focus)),
		style.Pressed(style.Opacity(0.86)),
	)).Children(func() {
		hg.IconReactive(func() string {
			if open != nil && open.Get() {
				return "chevronDown"
			}
			return "chevronRight"
		}, IconSizeXS, func() style.Color { return p.Muted })
		if header.Icon != "" {
			hg.Icon(header.Icon, IconSizeSM, p.Muted)
		}
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
			myui.Text(header.Title).Style(
				style.Font(DefaultTypography.Sans),
				style.FontSize(DefaultTypography.SizeSM.Size),
				style.LineHeight(DefaultTypography.SizeSM.LineHeight),
				style.FontWeight(FontWeightMedium),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
			if header.Subtitle != "" {
				myui.Text(header.Subtitle).Style(
					style.Font(DefaultTypography.Sans),
					style.FontSize(DefaultTypography.SizeXS.Size),
					style.LineHeight(DefaultTypography.SizeXS.LineHeight),
					style.TextColor(p.Muted),
					style.SingleLine(true),
				)
			}
		})
		if header.Badge != "" {
			Tag(header.Badge, TagToneNeutral, p)
		}
	})
}

// Collapsible renders a `paper` disclosure section backed by MyGo's headless myui.CollapsibleBase
// (chevron + SingleLine title + optional subtitle/badge + animated panel, Space/Enter + ARIA disclosure).
func Collapsible(open *myui.Signal[bool], header CollapsibleHeader, body func(), p Palette) *myui.CollapsibleParts {
	if open == nil {
		open = myui.NewSignal(false)
	}
	parts := myui.CollapsibleBase(open)
	renderDisclosureHeader(parts, open, header, p)
	parts.Panel(func(panel myui.Element) {
		panel.Style(
			style.Padding(4, 10, 10, 26),
			style.Gap(6),
			style.MinWidth(0),
			DefaultMotion.Transition(MotionFast, DefaultMotion.Out, func(tr *myui.Transition) {
				tr.Opacity = true
			}),
		)
		if body != nil {
			body()
		}
	})
	return parts
}

// Accordion renders a vertical stack of `paper` disclosure sections backed by MyGo's headless myui.AccordionBase.
func Accordion(sections []AccordionSection, p Palette) myui.Element {
	acc := myui.AccordionBase()
	return acc.Root.Style(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Radius(DefaultRadii.LG),
		style.Background(p.Elevated),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Overflow(style.Clip),
	).Children(func() {
		for idx, sec := range sections {
			if idx > 0 {
				Divider(p)
			}
			open := sec.Open
			if open == nil {
				open = myui.NewSignal(false)
			}
			parts := acc.Item(open)
			renderDisclosureHeader(parts, open, sec.Header, p)
			body := sec.Body
			parts.Panel(func(panel myui.Element) {
				panel.Style(
					style.Padding(4, 12, 12, 28),
					style.Gap(6),
					style.MinWidth(0),
					DefaultMotion.Transition(MotionFast, DefaultMotion.Out, func(tr *myui.Transition) {
						tr.Opacity = true
					}),
				)
				if body != nil {
					body()
				}
			})
		}
	})
}
