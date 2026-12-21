package design

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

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
