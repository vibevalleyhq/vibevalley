package design

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// NavRowProps configures a unified sidebar navigation or selectable list row.
type NavRowProps struct {
	Label    string // accessibility / test label (defaults to Text)
	Icon     string // optional 14px leading icon name
	Leading  func() // optional custom leading slot (takes precedence over Icon)
	Text     string // primary single-line label
	Subtext  string // optional secondary muted line below Text
	Trailing func() // optional right-aligned slot (count pill, timestamp, badge)
	Active   bool   // static active state
	ActiveFn func() bool // optional reactive active state (overrides Active when non-nil)
	Compact  bool   // use compact 28px single-line height instead of standard 32px
	Emphasize bool  // lightly emphasize primary text (e.g. unread state) with Medium weight
	OnClick  func()
}

// NavRow renders the canonical Papertrails sidebar navigation / list row with unified
// background selection, hover, spacing, and typography (no ad-hoc accent bars).
func NavRow(props NavRowProps, p Palette) myui.Element {
	label := props.Label
	if label == "" {
		label = props.Text
	}
	attrs := []style.Attr{
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.PaddingX(10),
		style.Gap(10),
		style.Align(style.Center),
		style.Justify(style.Start),
		style.Radius(DefaultRadii.MD),
		style.Hover(style.Background(p.Hover)),
		style.FocusVisible(style.BorderWidth(1), style.BorderColor(p.Focus)),
		style.Cursor(style.CursorPointer),
	}
	if props.Subtext != "" {
		attrs = append(attrs, style.PaddingY(7), style.MinHeight(40))
	} else if props.Compact {
		attrs = append(attrs, style.Height(28), style.Gap(8))
	} else {
		attrs = append(attrs, style.Height(32))
	}

	if props.ActiveFn != nil {
		isActive := props.ActiveFn
		attrs = append(attrs, style.Background(func() style.Color {
			if isActive() {
				return p.Selected
			}
			return style.Transparent
		}))
	} else if props.Active {
		attrs = append(attrs, style.Background(p.Selected))
	} else {
		attrs = append(attrs, style.Background(style.Transparent))
	}

	btn := myui.ButtonBase().Label(label).Style(attrs...)
	if props.ActiveFn == nil && props.Active {
		btn = btn.AccessSelected(true)
	}
	if props.OnClick != nil {
		btn = btn.OnClick(props.OnClick)
	}

	return btn.Children(func() {
		fgStatic := p.Muted
		if props.Active || props.Subtext != "" {
			fgStatic = p.Ink
		}
		if props.Leading != nil {
			props.Leading()
		} else if props.Icon != "" {
			if props.ActiveFn != nil {
				isActive := props.ActiveFn
				IconReactive(func() string { return props.Icon }, 14, func() style.Color {
					if isActive() {
						return p.Ink
					}
					return p.Muted
				})
			} else {
				Icon(props.Icon, 14, fgStatic)
			}
		}

		textExtra := []style.Attr{style.Grow(1), style.MinWidth(0)}
		if props.Emphasize {
			textExtra = append(textExtra, style.FontWeight(FontWeightMedium))
		}
		if props.ActiveFn != nil {
			isActive := props.ActiveFn
			textExtra = append(textExtra, style.TextColor(func() style.Color {
				if isActive() || props.Subtext != "" {
					return p.Ink
				}
				return p.Muted
			}))
		} else {
			textExtra = append(textExtra, style.TextColor(fgStatic))
		}

		if props.Subtext == "" {
			Ellipsis(props.Text, RoleBody, p, textExtra...)
		} else {
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				Ellipsis(props.Text, RoleBody, p, textExtra...)
				Ellipsis(props.Subtext, RoleMuted, p)
			})
		}

		if props.Trailing != nil {
			props.Trailing()
		}
	})
}

// SectionGroup renders a titled rounded-XL elevated card container shared by Settings,
// Runtimes, Agents, and inspector forms.
func SectionGroup(title, note string, p Palette, body func()) myui.Element {
	return myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
		if title != "" || note != "" {
			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.PaddingX(2)).Children(func() {
				if title != "" {
					Text(title, RoleMuted, p)
				}
				if note != "" {
					Text(note, RoleCaption, p)
				}
			})
		}
		myui.Column().
			Style(
				style.Width(style.Percent(100)),
				style.Radius(DefaultRadii.XL),
				style.Background(p.Elevated),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
				style.Overflow(style.Clip),
			).
			Children(body)
	})
}

// SettingRow renders one horizontal setting/property row inside a SectionGroup with
// left title/hint and right-aligned control slot.
func SettingRow(title, hint string, last bool, p Palette, control func()) myui.Element {
	attrs := []style.Attr{
		style.Width(style.Percent(100)),
		style.MinHeight(52),
		style.Padding(12, 16, 12, 16),
		style.Gap(16),
		style.Align(style.Center),
		style.Justify(style.SpaceBetween),
	}
	if !last {
		attrs = append(attrs, style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line))
	}
	return myui.Row().Style(attrs...).Children(func() {
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			Text(title, RoleBody, p)
			if hint != "" {
				Text(hint, RoleMuted, p)
			}
		})
		if control != nil {
			control()
		}
	})
}
