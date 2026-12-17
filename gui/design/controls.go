package design

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// ControlSize selects the vertical height density of controls.
type ControlSize uint8

const (
	ControlSizeMD ControlSize = iota
	ControlSizeSM
	ControlSizeLG
)

func controlHeightFor(size ControlSize) float32 {
	switch size {
	case ControlSizeSM:
		return DefaultControlHeights.Compact
	case ControlSizeLG:
		return DefaultControlHeights.Input
	default:
		return DefaultControlHeights.Control
	}
}

// ButtonOptions configures Button appearance, icons, and accessibility metadata.
type ButtonOptions struct {
	Tone         ButtonVariant
	Size         ControlSize
	LeadingIcon  string
	TrailingIcon string
	IconOnly     bool
	Active       bool
	Tooltip      string
}

// LinkButtonOptions configures an inline LinkButton.
type LinkButtonOptions struct {
	LeadingIcon  string
	TrailingIcon string
	Subtle       bool
	Tooltip      string
}

// ButtonGroupItem defines one segment inside a fused ButtonGroup.
type ButtonGroupItem struct {
	ID      string
	Label   string
	Icon    string
	Tooltip string
}

// InputOptions configures a single-line Input field.
type InputOptions struct {
	Placeholder  string
	Label        string
	LeadingIcon  string
	TrailingText string
	Size         ControlSize
	Invalid      bool
	AutoFocus    bool
	OnTextKey    func(myui.TextKey) bool
}

// TextareaOptions configures a multi-line Textarea field.
type TextareaOptions struct {
	Placeholder string
	Label       string
	MinHeight   float32
	MaxHeight   float32
	Invalid     bool
}

// NumberFieldOptions configures a numeric stepper NumberField.
type NumberFieldOptions struct {
	Min       float64
	Max       float64
	Step      float64
	Unit      string
	Label     string
	Precision int
}

var (
	buiBtnBase = style.Of(
		style.Direction(style.Horizontal),
		style.Gap(6),
		style.NoShrink(true),
		style.MinWidth(0),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(DefaultRadii.MD),
		style.BorderWidth(1),
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Opacity(0.86)),
	)
	buiLinkBtnBase = style.Of(
		style.Direction(style.Horizontal),
		style.Gap(4),
		style.PaddingX(2),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Radius(DefaultRadii.SM),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Opacity(0.8)),
	)
	buiGroupBase = style.Of(
		style.Direction(style.Horizontal),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Radius(DefaultRadii.MD),
		style.BorderWidth(1),
		style.Overflow(style.Clip),
	)
	buiGroupItemBase = style.Of(
		style.Direction(style.Horizontal),
		style.Height(DefaultControlHeights.Control),
		style.PaddingX(10),
		style.Gap(5),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Opacity(0.86)),
	)
	buiInputRowBase = style.Of(
		style.Direction(style.Horizontal),
		style.MinWidth(120),
		style.PaddingX(10),
		style.Gap(6),
		style.Align(style.Center),
		style.Radius(DefaultRadii.MD),
		style.BorderWidth(1),
		style.Overflow(style.Clip),
	)
	buiStepperBtnBase = style.Of(
		style.Width(DefaultControlHeights.Control),
		style.Height(DefaultControlHeights.Control),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Opacity(0.86)),
	)
)

// Button renders a unified button supporting tones, sizes, leading/trailing icons,
// icon-only square mode, and active toggle state.
func Button(label string, opts ButtonOptions, p Palette) myui.Element {
	h := controlHeightFor(opts.Size)
	iconSize := IconSizeSM
	fontSize := DefaultTypography.SizeSM.Size
	padX := float32(10)
	if opts.Size == ControlSizeSM {
		iconSize = IconSizeXS
		fontSize = DefaultTypography.SizeXS.Size
		padX = 8
	} else if opts.Size == ControlSizeLG {
		iconSize = IconSizeMD
		padX = 12
	}

	var bg, border, fg, hoverBg, hoverBorder style.Color
	switch opts.Tone {
	case ButtonPrimary:
		bg, border, fg, hoverBg, hoverBorder = p.Accent, p.Accent, p.OnAccent, p.AccentHover, p.AccentHover
	case ButtonDanger:
		bg, border, fg, hoverBg, hoverBorder = p.Berry, p.Berry, p.OnAccent, p.Berry.Alpha(0.9), p.Berry.Alpha(0.9)
	case ButtonGhost:
		bg, border, fg, hoverBg, hoverBorder = style.Transparent, style.Transparent, p.Ink, p.Hover, style.Transparent
	default:
		bg, border, fg, hoverBg, hoverBorder = p.Page, p.Line, p.Ink, p.Hover, p.Faint
	}
	if opts.Active && (opts.Tone == ButtonGhost || opts.Tone == ButtonSecondary) {
		bg = p.Selected
		border = p.LineStrong
		hoverBg = p.Selected
	}

	hoverAttrs := []style.Attr{style.Background(hoverBg)}
	if hoverBorder.A > 0 {
		hoverAttrs = append(hoverAttrs, style.BorderColor(hoverBorder))
	}

	attrs := []style.Attr{
		buiBtnBase,
		style.Height(h),
		style.Background(bg),
		style.BorderColor(border),
		style.Hover(hoverAttrs...),
		style.FocusVisible(style.BorderColor(p.Focus)),
	}
	if opts.IconOnly {
		attrs = append(attrs, style.Width(h), style.PaddingX(0))
	} else {
		attrs = append(attrs, style.PaddingX(padX))
	}

	el := myui.ButtonBase().AccessSelected(opts.Active).BaseStyle(attrs...)
	accessLabel := label
	if accessLabel == "" {
		accessLabel = opts.Tooltip
	}
	if accessLabel != "" {
		el = el.Label(accessLabel)
	}
	if opts.Tooltip != "" {
		el = el.Tooltip(opts.Tooltip)
	}

	var hg *HoverGroup
	if opts.LeadingIcon != "" || (!opts.IconOnly && opts.TrailingIcon != "") {
		hg = NewHoverGroup()
		el = hg.Attach(el)
	}

	return el.Children(func() {
		if opts.LeadingIcon != "" {
			hg.Icon(opts.LeadingIcon, iconSize, fg)
		}
		if !opts.IconOnly && label != "" {
			wt := FontWeightRegular
			if opts.Tone == ButtonPrimary || opts.Tone == ButtonDanger {
				wt = FontWeightMedium
			}
			myui.Text(label).Style(
				style.Font(DefaultTypography.Sans),
				style.FontSize(fontSize),
				style.FontWeight(style.Weight(wt)),
				style.TextColor(fg),
				style.SingleLine(true),
			)
		}
		if !opts.IconOnly && opts.TrailingIcon != "" {
			hg.Icon(opts.TrailingIcon, iconSize, fg)
		}
	})
}

// CloseButton renders a compact ghost icon-only close button.
func CloseButton(tooltip string, p Palette) myui.Element {
	if tooltip == "" {
		tooltip = "Close"
	}
	return Button("", ButtonOptions{
		Tone:        ButtonGhost,
		Size:        ControlSizeSM,
		LeadingIcon: "close",
		IconOnly:    true,
		Tooltip:     tooltip,
	}, p)
}

// LinkButton renders an inline text-link action button with optional leading or trailing icons.
func LinkButton(label string, opts LinkButtonOptions, p Palette) myui.Element {
	fg := p.Accent
	if opts.Subtle {
		fg = p.Muted
	}
	el := myui.ButtonBase().Label(label).BaseStyle(
		buiLinkBtnBase,
		style.Hover(style.Background(p.Hover)),
		style.FocusVisible(style.BorderColor(p.Focus)),
	)
	if opts.Tooltip != "" {
		el = el.Tooltip(opts.Tooltip)
	}
	var hg *HoverGroup
	if opts.LeadingIcon != "" || opts.TrailingIcon != "" {
		hg = NewHoverGroup()
		el = hg.Attach(el)
	}
	return el.Children(func() {
		if opts.LeadingIcon != "" {
			hg.Icon(opts.LeadingIcon, IconSizeXS, fg)
		}
		myui.Text(label).Style(
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeSM.Size),
			style.LineHeight(DefaultTypography.SizeSM.LineHeight),
			style.FontWeight(FontWeightRegular),
			style.TextColor(fg),
			style.SingleLine(true),
		)
		if opts.TrailingIcon != "" {
			hg.Icon(opts.TrailingIcon, IconSizeXS, fg)
		}
	})
}

// ButtonGroup renders a fused horizontal group of action buttons with shared borders.
func ButtonGroup(items []ButtonGroupItem, activeID string, onSelect func(string), p Palette) myui.Element {
	return myui.Row().Role(myui.RoleGroup).BaseStyle(
		buiGroupBase,
		style.Background(p.Page),
		style.BorderColor(p.Line),
	).Children(func() {
		for idx, item := range items {
			it := item
			if idx > 0 {
				myui.Box().Style(style.Width(1), style.Height(DefaultControlHeights.Control), style.Background(p.Line))
			}
			active := it.ID != "" && it.ID == activeID
			bg := style.Transparent
			fg := p.Muted
			if active {
				bg = p.Selected
				fg = p.Ink
			}
			btnLabel := it.Label
			if btnLabel == "" {
				btnLabel = it.Tooltip
			}
			if btnLabel == "" {
				btnLabel = it.ID
			}
			btn := myui.ButtonBase().
				Label(btnLabel).
				AccessSelected(active).
				BaseStyle(
					buiGroupItemBase,
					style.Background(bg),
					style.Hover(style.Background(p.Hover)),
					style.FocusVisible(style.BorderColor(p.Focus)),
				)
			if it.Tooltip != "" {
				btn = btn.Tooltip(it.Tooltip)
			}
			if onSelect != nil {
				btn.OnClick(func() { onSelect(it.ID) })
			}
			var hg *HoverGroup
			if it.Icon != "" {
				hg = NewHoverGroup()
				btn = hg.Attach(btn)
			}
			btn.Children(func() {
				if it.Icon != "" {
					hg.Icon(it.Icon, IconSizeSM, fg)
				}
				if it.Label != "" {
					myui.Text(it.Label).Style(
						style.Font(DefaultTypography.Sans),
						style.FontSize(DefaultTypography.SizeSM.Size),
						style.FontWeight(FontWeightRegular),
						style.TextColor(fg),
						style.SingleLine(true),
					)
				}
			})
		}
	})
}

// Input renders a single-line Papertrails text input with optional leading icon, trailing unit text,
// and invalid-state border styling.
func Input(value *myui.Signal[string], opts InputOptions, p Palette) myui.Element {
	if value == nil {
		value = myui.NewSignal("")
	}
	h := DefaultControlHeights.Input
	if opts.Size == ControlSizeSM {
		h = DefaultControlHeights.Compact
	} else if opts.Size == ControlSizeMD {
		h = DefaultControlHeights.Control
	}
	borderCol := p.Line
	if opts.Invalid {
		borderCol = p.Berry
	}
	return myui.Row().BaseStyle(
		buiInputRowBase,
		style.Height(h),
		style.Background(p.Page),
		style.BorderColor(borderCol),
		style.Hover(style.BorderColor(p.Faint)),
		style.FocusWithin(style.BorderColor(p.Focus)),
	).Children(func() {
		if opts.LeadingIcon != "" {
			Icon(opts.LeadingIcon, IconSizeSM, p.Faint)
		}
		inp := myui.TextInputBase(value)
		inp.Style(
			style.Grow(1),
			style.MinWidth(0),
			style.Height(h-4),
			style.Padding(0),
			style.Background(style.Transparent),
			style.BorderWidth(0),
			style.TextColor(p.Ink),
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeSM.Size),
			style.FontWeight(FontWeightRegular),
			style.Overflow(style.Clip),
		)
		if opts.Placeholder != "" {
			inp.Placeholder(opts.Placeholder)
		}
		if opts.Label != "" {
			inp.Label(opts.Label)
		}
		if opts.AutoFocus {
			inp.AutoFocus()
		}
		if opts.OnTextKey != nil {
			inp.OnTextKey(opts.OnTextKey)
		}
		if opts.TrailingText != "" {
			myui.Text(opts.TrailingText).Style(
				style.NoShrink(true),
				style.Font(DefaultTypography.Sans),
				style.FontSize(DefaultTypography.SizeXS.Size),
				style.TextColor(p.Faint),
				style.SingleLine(true),
			)
		}
	})
}

// Textarea renders a multi-line Papertrails text area backed by myui.TextAreaBase.
func Textarea(value *myui.Signal[string], opts TextareaOptions, p Palette) *myui.TextAreaElement {
	if value == nil {
		value = myui.NewSignal("")
	}
	minH := opts.MinHeight
	if minH <= 0 {
		minH = 84
	}
	borderCol := p.Line
	if opts.Invalid {
		borderCol = p.Berry
	}
	ta := myui.TextAreaBase(value)
	attrs := []style.Attr{
		style.Width(style.Percent(100)),
		style.MinHeight(minH),
		style.Padding(8, 10),
		style.Radius(DefaultRadii.MD),
		style.Background(p.Page),
		style.BorderWidth(1),
		style.BorderColor(borderCol),
		style.Hover(style.BorderColor(p.Faint)),
		style.Focused(style.BorderColor(p.Focus)),
		style.TextColor(p.Ink),
		style.Font(DefaultTypography.Sans),
		style.FontSize(DefaultTypography.SizeSM.Size),
		style.LineHeight(DefaultTypography.SizeSM.LineHeight),
		style.FontWeight(FontWeightRegular),
	}
	if opts.MaxHeight > 0 {
		attrs = append(attrs, style.MaxHeight(opts.MaxHeight))
	}
	ta.Style(attrs...)
	if opts.Placeholder != "" {
		ta.Placeholder(opts.Placeholder)
	}
	if opts.Label != "" {
		ta.Label(opts.Label)
	}
	return ta
}

// BareInput renders a single-line text input pre-styled with Papertrails Sans font and Ink color,
// preserving full TextInputElement chaining (.Placeholder, .Label, .Password, .OnSubmit, .Style).
func BareInput(value *myui.Signal[string], p Palette) *myui.TextInputElement {
	if value == nil {
		value = myui.NewSignal("")
	}
	inp := myui.TextInput(value)
	inp.Style(
		style.TextColor(p.Ink),
		style.Font(DefaultTypography.Sans),
	)
	return inp
}

// BareTextArea renders a multi-line text area pre-styled with Papertrails Sans font and Ink color,
// preserving full TextAreaElement chaining (.Lines, .Placeholder, .Label, .OnTextKey, .Style).
func BareTextArea(value *myui.Signal[string], p Palette) *myui.TextAreaElement {
	if value == nil {
		value = myui.NewSignal("")
	}
	ta := myui.TextArea(value)
	ta.Style(
		style.TextColor(p.Ink),
		style.Font(DefaultTypography.Sans),
	)
	return ta
}

// SwitchControl wraps myui.Switch so callers do not depend directly on raw myui switch constructors.
func SwitchControl(checked *myui.Signal[bool], label string) myui.Element {
	if checked == nil {
		checked = myui.NewSignal(false)
	}
	return myui.Switch(checked, label)
}

// HeadlessInput wraps myui.TextInputBase for custom-chromed inline search or edit containers.
func HeadlessInput(value *myui.Signal[string]) *myui.TextInputElement {
	if value == nil {
		value = myui.NewSignal("")
	}
	return myui.TextInputBase(value)
}

// HeadlessTextArea wraps myui.TextAreaBase for custom-chromed multi-line composer or code boxes.
func HeadlessTextArea(value *myui.Signal[string]) *myui.TextAreaElement {
	if value == nil {
		value = myui.NewSignal("")
	}
	return myui.TextAreaBase(value)
}

// PathDrag carries a workspace or filesystem file/directory path dragged across panes into drop zones (e.g. ChatUI).
type PathDrag struct {
	Path  string
	IsDir bool
}
