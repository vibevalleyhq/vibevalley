package design

import (
	"slices"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// SegmentedOption describes one choice in Segmented or SegmentedControl.
type SegmentedOption struct {
	ID        string
	Label     string
	TestLabel string // optional stable accessibility/test label (defaults to Label)
	Icon      string
	Count     int
}

// TabVariant selects the visual style of a paper Tabs bar.
type TabVariant uint8

const (
	// TabVariantPill renders tabs as soft tactile paper pills.
	TabVariantPill TabVariant = iota
	// TabVariantUnderline renders tabs with a bottom olive accent indicator bar.
	TabVariantUnderline
)

// TabItem defines one tab inside paper Tabs.
type TabItem struct {
	ID        string
	Label     string
	TestLabel string
	Icon      string
	Count     int
}

var (
	segmentedGroupBase = style.Of(
		style.Direction(style.Horizontal),
		style.Height(30),
		style.Padding(2),
		style.Gap(2),
		style.Align(style.Center),
		style.Radius(DefaultRadii.MD),
		style.BorderWidth(1),
	)
	segmentedItemBase = style.Of(
		style.Direction(style.Horizontal),
		style.Height(DefaultControlHeights.Compact),
		style.PaddingX(10),
		style.Gap(6),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(DefaultRadii.SM),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
		style.Background(style.Transparent),
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Opacity(0.86)),
	)
	tabListBase = style.Of(
		style.Direction(style.Horizontal),
		style.Gap(2),
		style.Align(style.Center),
		style.MinWidth(0),
	)
	tabItemBase = style.Of(
		style.Direction(style.Horizontal),
		style.Height(DefaultControlHeights.Control),
		style.PaddingX(10),
		style.Gap(6),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Opacity(0.86)),
	)
)

// Segmented renders a reactive `paper` segmented switcher backed by MyGo's headless myui.SegmentedBase
// (native Left/Right arrow navigation, RoleRadioGroup, Checked active pill styling, zero layout shift).
func Segmented(selected *myui.Signal[int], options []SegmentedOption, block bool, p Palette) myui.Element {
	if selected == nil {
		selected = myui.NewSignal(0)
	}
	isSel := myui.NewSelector(selected)
	parts := myui.SegmentedBase(selected)
	outerAttrs := []style.Attr{
		segmentedGroupBase,
		style.Background(p.Side),
		style.BorderColor(p.Line),
	}
	if block {
		outerAttrs = append(outerAttrs, style.Width(style.Percent(100)), style.MinWidth(0))
	} else {
		outerAttrs = append(outerAttrs, style.NoShrink(true))
	}
	return parts.Group.BaseStyle(outerAttrs...).Children(func() {
		for idx, opt := range options {
			i := idx
			o := opt
			segAttrs := []style.Attr{
				segmentedItemBase,
				style.Hover(style.Background(p.Hover)),
				style.Checked(
					style.Background(p.Elevated),
					style.BorderColor(p.Line),
					style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise}),
				),
				style.FocusVisible(style.BorderColor(p.Focus)),
			}
			if block {
				segAttrs = append(segAttrs, style.Grow(1), style.MinWidth(0))
			} else {
				segAttrs = append(segAttrs, style.NoShrink(true))
			}
			btnLabel := o.Label
			if o.TestLabel != "" {
				btnLabel = o.TestLabel
			}
			parts.Segment().Label(btnLabel).BaseStyle(segAttrs...).Children(func() {
				if o.Icon != "" {
					IconReactive(func() string { return o.Icon }, IconSizeSM, func() style.Color {
						if isSel.Is(i) {
							return p.Ink
						}
						return p.Muted
					})
				}
				myui.Text(o.Label).Style(
					style.Font(DefaultTypography.Sans),
					style.FontSize(DefaultTypography.SizeSM.Size),
					style.LineHeight(DefaultTypography.SizeSM.LineHeight),
					style.FontWeight(FontWeightRegular),
					style.TextColor(func() style.Color {
						if isSel.Is(i) {
							return p.Ink
						}
						return p.Muted
					}),
					style.SingleLine(true),
				)
				if o.Count > 0 {
					myui.Textf("%d", o.Count).Style(
						style.Font(DefaultTypography.Sans),
						style.FontSize(DefaultTypography.Size2XS.Size),
						style.LineHeight(DefaultTypography.Size2XS.LineHeight),
						style.FontWeight(FontWeightRegular),
						style.FontFeatures("tnum"),
						style.TextColor(func() style.Color {
							if isSel.Is(i) {
								return p.Muted
							}
							return p.Faint
						}),
						style.SingleLine(true),
					)
				}
			})
		}
	})
}

// SegmentedControl is a string-ID convenience adapter over Segmented (inline width).
// For full-width block layout or signal-owned selection, call Segmented directly.
func SegmentedControl(options []SegmentedOption, activeID string, onChange func(id string), p Palette) myui.Element {
	activeIdx := max(0, slices.IndexFunc(options, func(o SegmentedOption) bool { return o.ID == activeID }))
	sel := myui.NewSignal(activeIdx)
	el := Segmented(sel, options, false, p)
	if onChange != nil {
		el.OnChange(func() {
			if idx := sel.Peek(); idx >= 0 && idx < len(options) {
				onChange(options[idx].ID)
			}
		})
	}
	return el
}

// Tabs renders a reactive `paper` tab bar backed by MyGo's headless myui.TabsBase
// (roving Left/Right/Home/End focus, ARIA tablist/tab, optional icon + tabular count).
func Tabs(selected *myui.Signal[int], items []TabItem, variant TabVariant, p Palette) myui.Element {
	if selected == nil {
		selected = myui.NewSignal(0)
	}
	isSel := myui.NewSelector(selected)
	parts := myui.TabsBase(selected)
	listAttrs := []style.Attr{tabListBase}
	if variant == TabVariantUnderline {
		listAttrs = append(listAttrs,
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		)
	}
	return parts.List.BaseStyle(listAttrs...).Children(func() {
		for idx, item := range items {
			i := idx
			it := item
			tabAttrs := []style.Attr{
				tabItemBase,
				style.FocusVisible(style.BorderColor(p.Focus)),
			}
			if variant == TabVariantUnderline {
				tabAttrs = append(tabAttrs,
					style.BorderWidth(0, 0, 2, 0),
					style.BorderColor(style.Transparent),
					style.Background(style.Transparent),
					style.Hover(style.Background(p.Hover)),
					style.Checked(style.BorderColor(p.Accent)),
				)
			} else {
				tabAttrs = append(tabAttrs,
					style.Radius(DefaultRadii.MD),
					style.BorderWidth(1),
					style.BorderColor(style.Transparent),
					style.Background(style.Transparent),
					style.Hover(style.Background(p.Hover)),
					style.Checked(
						style.BorderColor(p.Line),
						style.Background(p.Elevated),
					),
				)
			}
			tabLabel := it.Label
			if it.TestLabel != "" {
				tabLabel = it.TestLabel
			}
			parts.Tab().Label(tabLabel).BaseStyle(tabAttrs...).Children(func() {
				if it.Icon != "" {
					IconReactive(func() string { return it.Icon }, IconSizeSM, func() style.Color {
						if isSel.Is(i) {
							return p.Ink
						}
						return p.Muted
					})
				}
				myui.Text(it.Label).Style(
					style.Font(DefaultTypography.Sans),
					style.FontSize(DefaultTypography.SizeSM.Size),
					style.LineHeight(DefaultTypography.SizeSM.LineHeight),
					style.FontWeight(FontWeightRegular),
					style.TextColor(func() style.Color {
						if isSel.Is(i) {
							return p.Ink
						}
						return p.Muted
					}),
					style.SingleLine(true),
				)
				if it.Count > 0 {
					myui.Textf("%d", it.Count).Style(
						style.Font(DefaultTypography.Sans),
						style.FontSize(DefaultTypography.Size2XS.Size),
						style.LineHeight(DefaultTypography.Size2XS.LineHeight),
						style.FontWeight(FontWeightRegular),
						style.FontFeatures("tnum"),
						style.TextColor(func() style.Color {
							if isSel.Is(i) {
								return p.Muted
							}
							return p.Faint
						}),
						style.SingleLine(true),
					)
				}
			})
		}
	})
}

// Switch renders a reactive `paper` pill toggle switch backed by MyGo's headless myui.SwitchBase
// (Space/Enter toggle, RoleSwitch, WCAG >= 3.0:1 thumb/track contrast, smooth motion).
func Switch(on *myui.Signal[bool], label string, p Palette) myui.Element {
	if on == nil {
		on = myui.NewSignal(false)
	}
	trackOff := p.ToggleOff
	if trackOff.A == 0 {
		trackOff = p.Idle
	}
	thumbBg := p.OnAccent
	if thumbBg.A == 0 {
		thumbBg = p.Page
	}
	return myui.SwitchBase(on).
		Label(label).
		Style(
			style.Width(28),
			style.Height(16),
			style.NoShrink(true),
			style.Radius(DefaultRadii.LG),
			style.Background(trackOff),
			style.BorderWidth(1),
			style.BorderColor(p.LineStrong),
			style.Cursor(style.CursorPointer),
			style.Hover(style.Opacity(0.92)),
			style.Checked(
				style.Background(p.Accent),
				style.BorderColor(p.Accent),
			),
			style.FocusVisible(style.BorderColor(p.Focus)),
			style.Pressed(style.Opacity(0.86)),
			DefaultMotion.Transition(MotionFast, DefaultMotion.Out, func(tr *myui.Transition) {
				tr.Colors = true
			}),
		).
		Children(func() {
			myui.Box().Style(
				style.Position(style.Absolute),
				style.Left(func() float32 {
					if on.Get() {
						return 14
					}
					return 2
				}),
				style.Top(2),
				style.Width(10),
				style.Height(10),
				style.Radius(DefaultRadii.Full),
				style.Background(thumbBg),
				style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise}),
				DefaultMotion.Transition(MotionFast, DefaultMotion.Spring, func(tr *myui.Transition) {
					tr.Position = true
				}),
			)
		})
}

// Checkbox renders a reactive `paper` checkbox backed by MyGo's headless myui.CheckboxBase
// (Space/Enter toggle, RoleCheckbox, tactile 16x16 box + check glyph + SingleLine label).
func Checkbox(checked *myui.Signal[bool], label string, p Palette) myui.Element {
	if checked == nil {
		checked = myui.NewSignal(false)
	}
	el := myui.CheckboxBase(checked).
		Label(label).
		Style(
			style.Gap(8),
			style.Align(style.Center),
			style.MinWidth(0),
			style.Cursor(style.CursorPointer),
			style.FocusVisible(style.BorderColor(p.Focus)),
			style.Pressed(style.Opacity(0.86)),
		)
	return el.Children(func() {
		myui.Box().Style(
			style.Width(16),
			style.Height(16),
			style.NoShrink(true),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Radius(DefaultRadii.SM),
			style.BorderWidth(1),
			style.BorderColor(func() style.Color {
				if checked.Get() {
					return p.Accent
				}
				return p.LineStrong
			}),
			style.Background(func() style.Color {
				if checked.Get() {
					return p.Accent
				}
				return p.Page
			}),
			DefaultMotion.Transition(MotionFast, DefaultMotion.Out, func(tr *myui.Transition) {
				tr.Colors = true
			}),
		).Children(func() {
			myui.Show(checked, func() {
				Icon("check", IconSizeXS, p.OnAccent)
			})
		})
		if label != "" {
			myui.Text(label).Style(
				style.MinWidth(0),
				style.Font(DefaultTypography.Sans),
				style.FontSize(DefaultTypography.SizeSM.Size),
				style.LineHeight(DefaultTypography.SizeSM.LineHeight),
				style.FontWeight(FontWeightRegular),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
		}
	})
}

// EllipsisText renders a single-line text element that truncates with "…" and automatically
// exposes a native hover tooltip containing the full string when truncated.
func EllipsisText(text string, attrs ...style.Attr) myui.Element {
	merged := make([]style.Attr, 0, len(attrs)+1)
	merged = append(merged, style.SingleLine(true))
	merged = append(merged, attrs...)
	return myui.Text(text).Style(merged...).TooltipTruncated()
}

// MiddlePathText renders a single-line file/repo path that middle-truncates ("a/b/…/file.go")
// and exposes a native hover tooltip with the full path when truncated.
func MiddlePathText(path string, attrs ...style.Attr) myui.Element {
	merged := make([]style.Attr, 0, len(attrs)+1)
	merged = append(merged, style.SingleLine(true))
	merged = append(merged, attrs...)
	return myui.Text(path).Style(merged...).TruncateMiddle().TooltipTruncated()
}

func paperSplitDefaults() []style.Attr {
	return []style.Attr{
		style.Grow(1),
		style.MinWidth(0),
		style.MinHeight(0),
		style.Width(style.Percent(100)),
		style.Height(style.Percent(100)),
	}
}

// Split wraps myui.Split with paper's flex-safe defaults (Grow(1), MinWidth(0), MinHeight(0), 100%).
func Split(size *myui.Signal[float32], first, second func()) *myui.SplitElement {
	sp := myui.Split(size, first, second)
	sp.Style(paperSplitDefaults()...)
	return sp
}

// SplitPercent wraps myui.SplitPercent with paper's flex-safe defaults.
func SplitPercent(size *myui.Signal[float32], first, second func()) *myui.SplitElement {
	sp := myui.SplitPercent(size, first, second)
	sp.Style(paperSplitDefaults()...)
	return sp
}

// SplitVertical wraps myui.SplitVertical with paper's flex-safe defaults.
func SplitVertical(size *myui.Signal[float32], first, second func()) *myui.SplitElement {
	sp := myui.SplitVertical(size, first, second)
	sp.Style(paperSplitDefaults()...)
	return sp
}
