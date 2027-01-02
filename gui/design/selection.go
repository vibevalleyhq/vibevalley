package design

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// RadioOption describes one choice in a Radio group.
type RadioOption struct {
	Value string
	Label string
	Desc  string
}

// SelectOption describes one choice in a Select dropdown.
type SelectOption struct {
	Value string
	Label string
	Icon  string
}

// TagGroupItem describes one tag inside a TagGroup.
type TagGroupItem struct {
	ID       string
	Label    string
	Icon     string
	Selected bool
	Tone     TagTone
}

var (
	buiCardBase = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Padding(10, 12),
		style.Gap(10),
		style.Align(style.Center),
		style.Justify(style.Start),
		style.Radius(DefaultRadii.LG),
		style.BorderWidth(1),
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Opacity(0.92)),
	)
	buiSelectTriggerBase = style.Of(
		style.Direction(style.Horizontal),
		style.Height(DefaultControlHeights.Input),
		style.MinWidth(140),
		style.PaddingX(10),
		style.Gap(8),
		style.Align(style.Center),
		style.Justify(style.SpaceBetween),
		style.Radius(DefaultRadii.MD),
		style.BorderWidth(1),
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Opacity(0.9)),
	)
	buiSelectItemBase = style.Of(
		style.Direction(style.Horizontal),
		style.Height(DefaultControlHeights.Control),
		style.MinWidth(0),
		style.PaddingX(8),
		style.Gap(8),
		style.Radius(DefaultRadii.MD),
		style.Align(style.Center),
		style.Justify(style.Start),
		style.Cursor(style.CursorPointer),
	)
)

// CheckboxCard renders a selectable card row backed by myui.CheckboxBase with title and description.
func CheckboxCard(checked *myui.Signal[bool], title, desc string, p Palette) myui.Element {
	if checked == nil {
		checked = myui.NewSignal(false)
	}
	return myui.CheckboxBase(checked).Label(title).BaseStyle(
		buiCardBase,
		style.Hover(style.BorderColor(p.LineStrong)),
		style.FocusVisible(style.BorderColor(p.Focus)),
	).Style(
		style.Background(func() style.Color {
			if checked.Get() {
				return p.Selected
			}
			return p.Elevated
		}),
		style.BorderColor(func() style.Color {
			if checked.Get() {
				return p.Accent
			}
			return p.Line
		}),
	).Children(func() {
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
		).Children(func() {
			myui.Show(checked, func() {
				Icon("check", IconSizeXS, p.OnAccent)
			})
		})
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			myui.Text(title).Style(
				style.Font(DefaultTypography.Sans),
				style.FontSize(DefaultTypography.SizeSM.Size),
				style.LineHeight(DefaultTypography.SizeSM.LineHeight),
				style.FontWeight(FontWeightRegular),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
			if desc != "" {
				myui.Text(desc).Style(
					style.Font(DefaultTypography.Sans),
					style.FontSize(DefaultTypography.SizeXS.Size),
					style.LineHeight(DefaultTypography.SizeXS.LineHeight),
					style.TextColor(p.Muted),
					style.MaxLines(2),
				)
			}
		})
	})
}

// Radio renders a vertical group of radio choices backed by myui.RadioGroup and myui.RadioBase.
func Radio(selected *myui.Signal[string], options []RadioOption, p Palette) myui.Element {
	if selected == nil {
		selected = myui.NewSignal("")
	}
	isSel := myui.NewSelector(selected)
	return myui.RadioGroup(func() {
		for _, opt := range options {
			o := opt
			myui.RadioBase(selected, o.Value).Label(o.Label).Style(
				style.Direction(style.Horizontal),
				style.Gap(8),
				style.PaddingY(4),
				style.Align(style.Center),
				style.MinWidth(0),
				style.Cursor(style.CursorPointer),
				style.FocusVisible(style.BorderWidth(1), style.BorderColor(p.Focus), style.Radius(DefaultRadii.SM)),
			).Children(func() {
				radioIndicator(func() bool { return isSel.Is(o.Value) }, p)
				myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
					myui.Text(o.Label).Style(
						style.Font(DefaultTypography.Sans),
						style.FontSize(DefaultTypography.SizeSM.Size),
						style.LineHeight(DefaultTypography.SizeSM.LineHeight),
						style.FontWeight(FontWeightRegular),
						style.TextColor(p.Ink),
						style.SingleLine(true),
					)
					if o.Desc != "" {
						myui.Text(o.Desc).Style(
							style.Font(DefaultTypography.Sans),
							style.FontSize(DefaultTypography.SizeXS.Size),
							style.LineHeight(DefaultTypography.SizeXS.LineHeight),
							style.TextColor(p.Muted),
							style.MaxLines(2),
						)
					}
				})
			})
		}
	}).Style(style.Direction(style.Vertical), style.Gap(4), style.MinWidth(0))
}

// RadioCard renders a card-styled single radio option backed by myui.RadioBase.
func RadioCard(selected *myui.Signal[string], value, title, desc string, p Palette) myui.Element {
	if selected == nil {
		selected = myui.NewSignal("")
	}
	isSel := myui.NewSelector(selected)
	return myui.RadioBase(selected, value).Label(title).BaseStyle(
		buiCardBase,
		style.Hover(style.BorderColor(p.LineStrong)),
		style.FocusVisible(style.BorderColor(p.Focus)),
	).Style(
		style.Background(func() style.Color {
			if isSel.Is(value) {
				return p.Selected
			}
			return p.Elevated
		}),
		style.BorderColor(func() style.Color {
			if isSel.Is(value) {
				return p.Accent
			}
			return p.Line
		}),
	).Children(func() {
		radioIndicator(func() bool { return isSel.Is(value) }, p)
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			myui.Text(title).Style(
				style.Font(DefaultTypography.Sans),
				style.FontSize(DefaultTypography.SizeSM.Size),
				style.LineHeight(DefaultTypography.SizeSM.LineHeight),
				style.FontWeight(FontWeightRegular),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
			if desc != "" {
				myui.Text(desc).Style(
					style.Font(DefaultTypography.Sans),
					style.FontSize(DefaultTypography.SizeXS.Size),
					style.LineHeight(DefaultTypography.SizeXS.LineHeight),
					style.TextColor(p.Muted),
					style.MaxLines(2),
				)
			}
		})
	})
}

func radioIndicator(active func() bool, p Palette) myui.Element {
	return myui.Box().Style(
		style.Width(16),
		style.Height(16),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(DefaultRadii.Full),
		style.BorderWidth(1.5),
		style.BorderColor(func() style.Color {
			if active() {
				return p.Accent
			}
			return p.LineStrong
		}),
		style.Background(p.Page),
	).Children(func() {
		myui.Show(active, func() {
			myui.Box().Style(
				style.Width(8),
				style.Height(8),
				style.Radius(DefaultRadii.Full),
				style.Background(p.Accent),
			)
		})
	})
}

// SwitchCard renders a settings-style card with title, description, and trailing Switch.
func SwitchCard(on *myui.Signal[bool], title, desc string, p Palette) myui.Element {
	if on == nil {
		on = myui.NewSignal(false)
	}
	return myui.Row().BaseStyle(
		buiCardBase,
		style.Justify(style.SpaceBetween),
		style.Background(p.Elevated),
		style.BorderColor(p.Line),
		style.Hover(style.BorderColor(p.LineStrong)),
	).Children(func() {
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			myui.Text(title).Style(
				style.Font(DefaultTypography.Sans),
				style.FontSize(DefaultTypography.SizeSM.Size),
				style.LineHeight(DefaultTypography.SizeSM.LineHeight),
				style.FontWeight(FontWeightRegular),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
			if desc != "" {
				myui.Text(desc).Style(
					style.Font(DefaultTypography.Sans),
					style.FontSize(DefaultTypography.SizeXS.Size),
					style.LineHeight(DefaultTypography.SizeXS.LineHeight),
					style.TextColor(p.Muted),
					style.MaxLines(2),
				)
			}
		})
		Switch(on, title, p)
	})
}

// Select renders a dropdown selector backed by myui.SelectBaseOpen with an anchored option list.
func Select(selected *myui.Signal[string], open *myui.Signal[bool], options []SelectOption, placeholder string, p Palette) myui.Element {
	if selected == nil {
		selected = myui.NewSignal("")
	}
	if open == nil {
		open = myui.NewSignal(false)
	}
	if placeholder == "" {
		placeholder = "Select…"
	}
	labelByVal := make(map[string]string, len(options))
	for _, o := range options {
		lbl := o.Label
		if lbl == "" {
			lbl = o.Value
		}
		labelByVal[o.Value] = lbl
	}
	isSel := myui.NewSelector(selected)
	parts := myui.SelectBaseOpen(selected, open)

	trigger := parts.Trigger.Label(placeholder).BaseStyle(
		buiSelectTriggerBase,
		style.Background(p.Page),
		style.BorderColor(p.Line),
		style.Hover(style.BorderColor(p.Faint)),
		style.FocusVisible(style.BorderColor(p.Focus)),
	).Children(func() {
		myui.Text(func() string {
			v := selected.Get()
			if lbl, ok := labelByVal[v]; ok {
				return lbl
			}
			return placeholder
		}).Style(
			style.Grow(1),
			style.MinWidth(0),
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeSM.Size),
			style.TextColor(func() style.Color {
				if selected.Get() == "" {
					return p.Faint
				}
				return p.Ink
			}),
			style.SingleLine(true),
		)
		Icon("choose", IconSizeXS, p.Muted)
	})

	parts.Popup(func(panel myui.Element) {
		panel.Style(
			style.Radius(DefaultRadii.LG),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.LineStrong),
			style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Color: p.Float}),
			style.Overflow(style.Clip),
		)
		ScrollContainer(p, func() {
			for _, opt := range options {
				o := opt
				lbl := o.Label
				if lbl == "" {
					lbl = o.Value
				}
				parts.Item(o.Value).Label(lbl).BaseStyle(
					buiSelectItemBase,
					style.Hover(style.Background(p.Hover)),
					style.Focused(style.Background(p.Selected)),
					style.Checked(style.Background(p.Selected)),
				).Children(func() {
					if o.Icon != "" {
						Icon(o.Icon, IconSizeSM, p.Muted)
					}
					myui.Text(lbl).Style(
						style.Grow(1),
						style.MinWidth(0),
						style.Font(DefaultTypography.Sans),
						style.FontSize(DefaultTypography.SizeSM.Size),
						style.TextColor(p.Ink),
						style.SingleLine(true),
					)
					myui.Box().Style(style.Width(14), style.Height(14), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						myui.Show(func() bool { return isSel.Is(o.Value) }, func() {
							Icon("check", IconSizeXS, p.Accent)
						})
					})
				})
			}
		}).Style(style.Grow(0), style.MaxHeight(260), style.Padding(4), style.Gap(2))
	}, myui.Placement{Side: myui.SideBottom, Offset: 4, MatchWidth: true})

	return trigger
}

// TagGroup renders a wrapping collection of interactive or removable tags.
func TagGroup(items []TagGroupItem, onToggle, onRemove func(string), emptyText string, p Palette) myui.Element {
	if len(items) == 0 {
		if emptyText == "" {
			emptyText = "No tags"
		}
		return myui.Box().Style(style.PaddingY(4)).Children(func() {
			myui.Text(emptyText).Style(
				style.Font(DefaultTypography.Sans),
				style.FontSize(DefaultTypography.SizeXS.Size),
				style.TextColor(p.Faint),
			)
		})
	}
	return myui.Row().Role(myui.RoleGroup).Style(
		style.Wrap(true),
		style.Gap(6),
		style.Align(style.Center),
		style.MinWidth(0),
	).Children(func() {
		for _, item := range items {
			it := item
			tone := it.Tone
			if tone == "" {
				tone = TagToneNeutral
			}
			bg, fg := p.TagColors(tone)
			border := p.Line
			if it.Selected {
				bg = p.Selected
				fg = p.Ink
				border = p.Accent
			}
			myui.Row().Style(
				style.Height(24),
				style.NoShrink(true),
				style.Align(style.Center),
				style.Gap(4),
				style.PaddingX(8),
				style.Radius(DefaultRadii.Full),
				style.Background(bg),
				style.BorderWidth(1),
				style.BorderColor(border),
			).Children(func() {
				btn := myui.ButtonBase().Label("tag-"+it.ID).Style(
					style.Direction(style.Horizontal),
					style.Gap(4),
					style.Align(style.Center),
					style.Cursor(style.CursorPointer),
				)
				if onToggle != nil {
					btn.OnClick(func() { onToggle(it.ID) })
				}
				btn.Children(func() {
					if it.Icon != "" {
						Icon(it.Icon, IconSizeXS, fg)
					}
					myui.Text(it.Label).Style(
						style.Font(DefaultTypography.Sans),
						style.FontSize(DefaultTypography.SizeXS.Size),
						style.FontWeight(FontWeightRegular),
						style.TextColor(fg),
						style.SingleLine(true),
					)
				})
				if onRemove != nil {
					myui.ButtonBase().Label("tag-remove-"+it.ID).Style(
						style.Width(14),
						style.Height(14),
						style.Radius(DefaultRadii.Full),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Cursor(style.CursorPointer),
						style.Hover(style.Background(p.Hover)),
					).OnClick(func() {
						onRemove(it.ID)
					}).Children(func() {
						Icon("close", IconSize2XS, fg)
					})
				}
			})
		}
	})
}
