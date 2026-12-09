package videoeditor

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

// PropStepperProps configures a numeric property stepper row in the Dolly inspector.
type PropStepperProps struct {
	Label     string
	ValueText string
	BaseID    string
	OnStep    func(delta float64)
}

// PropStepper renders a pure inspector numeric stepper row with -/+ controls.
func PropStepper(p design.Palette, props PropStepperProps) {
	myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).Children(func() {
		myui.Text(props.Label).Style(
			style.Width(52),
			style.Font(design.DefaultTypography.Mono),
			style.FontSize(11),
			style.TextColor(p.Faint),
		)
		myui.Text(props.ValueText).Style(
			style.Grow(1),
			style.Font(design.DefaultTypography.Mono),
			style.FontSize(11),
			style.TextColor(p.Ink),
		)
		myui.Row().Style(style.Gap(3)).Children(func() {
			components.CompactIconButton("minus", "-"+props.Label, components.CompactToneDefault, p).
				Label(props.BaseID + "-dec").
				OnClick(func() {
					if props.OnStep != nil {
						props.OnStep(-1)
					}
				})
			components.CompactIconButton("add", "+"+props.Label, components.CompactToneDefault, p).
				Label(props.BaseID + "-inc").
				OnClick(func() {
					if props.OnStep != nil {
						props.OnStep(1)
					}
				})
		})
	})
}
