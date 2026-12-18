package design

import (
	"fmt"
	"math"
	"strings"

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

// NumberField renders a numeric stepper with minus/plus buttons, min/max clamping, and optional unit.
func NumberField(value *myui.Signal[float64], opts NumberFieldOptions, p Palette) myui.Element {
	if value == nil {
		value = myui.NewSignal(0.0)
	}
	step := opts.Step
	if step <= 0 {
		step = 1
	}
	hasBounds := opts.Max > opts.Min
	clamp := func(v float64) float64 {
		if hasBounds {
			if v < opts.Min {
				return opts.Min
			}
			if v > opts.Max {
				return opts.Max
			}
		}
		return v
	}
	prec := max(opts.Precision, 0)
	if prec == 0 && step != math.Trunc(step) {
		prec = 1
	}
	prefix := "number-field"
	if opts.Label != "" {
		prefix = opts.Label
	}

	return myui.Row().Role(myui.RoleGroup).Label(prefix).BaseStyle(
		buiGroupBase,
		style.Background(p.Page),
		style.BorderColor(p.Line),
	).Children(func() {
		decHG := NewHoverGroup()
		decHG.Attach(myui.ButtonBase().
			Label(prefix+"-dec").
			Tooltip("Decrease").
			BaseStyle(
				buiStepperBtnBase,
				style.Hover(style.Background(p.Hover)),
				style.FocusVisible(style.BorderColor(p.Focus)),
			).
			OnClick(func() {
				value.Set(clamp(value.Peek() - step))
			})).
			Children(func() {
				decHG.Icon("minus", IconSizeXS, p.Muted)
			})

		myui.Box().Style(style.Width(1), style.Height(DefaultControlHeights.Control), style.Background(p.Line))

		myui.Row().Style(
			style.MinWidth(64),
			style.Height(DefaultControlHeights.Control),
			style.PaddingX(10),
			style.Gap(4),
			style.Align(style.Center),
			style.Justify(style.Center),
		).Children(func() {
			myui.Text(func() string {
				return fmt.Sprintf("%.*f", prec, value.Get())
			}).Style(
				style.Font(DefaultTypography.Sans),
				style.FontSize(DefaultTypography.SizeSM.Size),
				style.FontWeight(FontWeightRegular),
				style.FontFeatures("tnum"),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
			if opts.Unit != "" {
				myui.Text(opts.Unit).Style(
					style.Font(DefaultTypography.Sans),
					style.FontSize(DefaultTypography.SizeXS.Size),
					style.TextColor(p.Faint),
					style.SingleLine(true),
				)
			}
		})

		myui.Box().Style(style.Width(1), style.Height(DefaultControlHeights.Control), style.Background(p.Line))

		incHG := NewHoverGroup()
		incHG.Attach(myui.ButtonBase().
			Label(prefix+"-inc").
			Tooltip("Increase").
			BaseStyle(
				buiStepperBtnBase,
				style.Hover(style.Background(p.Hover)),
				style.FocusVisible(style.BorderColor(p.Focus)),
			).
			OnClick(func() {
				value.Set(clamp(value.Peek() + step))
			})).
			Children(func() {
				incHG.Icon("add", IconSizeXS, p.Muted)
			})
	})
}

// Slider renders a Papertrails range slider backed by myui.SliderBase with custom painted track and thumb.
func Slider(value *myui.Signal[float32], minVal, maxVal, step float32, p Palette) myui.Element {
	if value == nil {
		value = myui.NewSignal(minVal)
	}
	if maxVal <= minVal {
		maxVal = minVal + 1
	}
	f64 := myui.NewSignal(float64(value.Peek()))
	myui.Watch(func() float64 { return f64.Get() }, func(v, _ float64) {
		fv := float32(v)
		if value.Peek() != fv {
			value.Set(fv)
		}
	})
	myui.Watch(func() float32 { return value.Get() }, func(v, _ float32) {
		dv := float64(v)
		if f64.Peek() != dv {
			f64.Set(dv)
		}
	})

	var sl myui.Element
	if step > 0 {
		sl = myui.SliderBase(f64, float64(minVal), float64(maxVal), myui.SliderOptions{Step: float64(step)})
	} else {
		sl = myui.SliderBase(f64, float64(minVal), float64(maxVal))
	}
	sl.Label("slider").Style(
		style.Width(style.Percent(100)),
		style.MinWidth(100),
		style.Height(22),
		style.Cursor(style.CursorPointer),
		style.FocusVisible(style.BorderWidth(1), style.BorderColor(p.Focus), style.Radius(DefaultRadii.SM)),
	).Draw(func(pt *myui.Painter, r myui.Rect) {
		const trackH = float32(4)
		const thumbR = float32(6.5)
		cy := r.Y + r.H*0.5
		left := r.X + thumbR
		usableW := max(1, r.W-thumbR*2)

		cur := value.Peek()
		ratio := (cur - minVal) / (maxVal - minVal)
		if ratio < 0 {
			ratio = 0
		} else if ratio > 1 {
			ratio = 1
		}
		fillW := usableW * ratio

		pt.Fill(myui.Rect{X: left, Y: cy - trackH*0.5, W: usableW, H: trackH}, p.LineStrong, trackH*0.5)
		if fillW > 0 {
			pt.Fill(myui.Rect{X: left, Y: cy - trackH*0.5, W: fillW, H: trackH}, p.Accent, trackH*0.5)
		}
		tx := left + fillW
		var thumb myui.Path
		thumb.Circle(tx, cy, thumbR)
		pt.FillPath(&thumb, p.Elevated)
		pt.StrokePath(&thumb, 1.5, p.Accent)
	})
	myui.Effect(func() {
		value.Get()
		sl.Repaint()
	})
	return sl
}

// InputOTP renders a segmented N-digit one-time-passcode input backed by a single reactive string signal.
func InputOTP(code *myui.Signal[string], digits int, p Palette) myui.Element {
	if code == nil {
		code = myui.NewSignal("")
	}
	if digits <= 0 {
		digits = 6
	}
	if digits > 12 {
		digits = 12
	}
	return myui.Column().Style(style.Gap(6), style.NoShrink(true)).Children(func() {
		myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			for idx := range digits {
				i := idx
				myui.Box().Style(
					style.Width(34),
					style.Height(38),
					style.NoShrink(true),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Radius(DefaultRadii.MD),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(func() style.Color {
						n := len([]rune(code.Get()))
						if i == n || (n >= digits && i == digits-1) {
							return p.Accent
						}
						if i < n {
							return p.LineStrong
						}
						return p.Line
					}),
				).Children(func() {
					myui.Text(func() string {
						runes := []rune(code.Get())
						if i < len(runes) {
							return string(runes[i])
						}
						return ""
					}).Style(
						style.Font(DefaultTypography.Mono),
						style.FontSize(DefaultTypography.SizeLG.Size),
						style.FontWeight(FontWeightMedium),
						style.TextColor(p.Ink),
						style.SingleLine(true),
					)
				})
			}
		})
		inp := myui.TextInputBase(code)
		inp.Placeholder(strings.Repeat("•", digits))
		inp.Label("input-otp-entry")
		inp.Style(
			style.Height(DefaultControlHeights.Compact),
			style.Width(float32(digits*34+(digits-1)*6)),
			style.PaddingX(8),
			style.Radius(DefaultRadii.SM),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Focused(style.BorderColor(p.Focus)),
			style.Font(DefaultTypography.Mono),
			style.FontSize(DefaultTypography.SizeXS.Size),
			style.TextColor(p.Ink),
		)
	})
}

// TaskMark paints a single check inside a 16 pt square. The parent owns
// input and accessibility so a whole row and a standalone toggle can share it.
func TaskMark(p Palette, checked bool) {
	fill, edge := style.Transparent, p.LineStrong
	if checked {
		fill, edge = p.OkSoft, p.Accent.Alpha(0.45)
	}
	myui.Box().Style(style.Width(16), style.Height(16), style.NoShrink(true),
		style.Radius(DefaultRadii.SM), style.BorderWidth(1), style.BorderColor(edge),
		style.Align(style.Center), style.Justify(style.Center), style.Background(fill)).Children(func() {
		if checked {
			IconWithOptions("check", IconOptions{Size: 11, Color: p.OkInk, Still: true})
		}
	})
}

// ProgressDial renders a label-less circular pie progress glyph of the given edge size:
// a faint ring with a filled wedge covering ratio (0..1) clockwise from 12 o'clock.
func ProgressDial(ratio, size float32, color style.Color) myui.Element {
	if size <= 0 {
		size = 14
	}
	ratio = min(max(ratio, 0), 1)
	return myui.Box().Role(myui.RoleProgress).Style(style.Width(size), style.Height(size), style.NoShrink(true)).
		Draw(func(pt *myui.Painter, r myui.Rect) {
			cx, cy := r.X+r.W*0.5, r.Y+r.H*0.5
			outer := min(r.W, r.H)*0.5 - 0.75
			var ring myui.Path
			ring.Circle(cx, cy, outer)
			pt.StrokePath(&ring, 1.3, color.Alpha(0.3))
			switch {
			case ratio >= 0.999:
				var full myui.Path
				full.Circle(cx, cy, outer-1.6)
				pt.FillPath(&full, color)
			case ratio > 0:
				inner := outer - 1.6
				steps := max(6, int(ratio*28))
				var wedge myui.Path
				wedge.MoveTo(cx, cy)
				for i := 0; i <= steps; i++ {
					a := -math.Pi/2 + 2*math.Pi*float64(ratio)*float64(i)/float64(steps)
					wedge.LineTo(cx+inner*float32(math.Cos(a)), cy+inner*float32(math.Sin(a)))
				}
				wedge.Close()
				pt.FillPath(&wedge, color)
			}
		})
}
