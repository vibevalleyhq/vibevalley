package video

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// PropStepperProps configures a numeric property stepper row in the Motion inspector.
type PropStepperProps struct {
	Label     string
	ValueText string
	BaseID    string
	OnStep    func(delta float64)
}

// PropStepper renders a pure inspector numeric stepper row with -/+ controls.
func PropStepper(p design.Palette, props PropStepperProps) {
	myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).Children(func() {
		design.Text(props.Label, design.RoleCode, p, style.TextColor(p.Faint), style.Width(52))
		design.Text(props.ValueText, design.RoleCode, p, style.Grow(1))
		myui.Row().Style(style.Gap(3)).Children(func() {
			design.CompactIconButton("minus", "-"+props.Label, design.CompactToneDefault, p).
				Label(props.BaseID + "-dec").
				OnClick(func() {
					if props.OnStep != nil {
						props.OnStep(-1)
					}
				})
			design.CompactIconButton("add", "+"+props.Label, design.CompactToneDefault, p).
				Label(props.BaseID + "-inc").
				OnClick(func() {
					if props.OnStep != nil {
						props.OnStep(1)
					}
				})
		})
	})
}
