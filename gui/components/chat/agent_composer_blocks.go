package chat

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// ComposerLoaderProps configures the R2 ComposerLoader status strip.
type ComposerLoaderProps struct {
	Label         string
	Stage         string
	Progress      float32
	Indeterminate bool
	OnCancel      func()
}

// ComposerLoader renders an inline loading/progress strip shown above or inside a chat composer.
func ComposerLoader(props ComposerLoaderProps, p design.Palette) myui.Element {
	label := props.Label
	if label == "" {
		label = "Generating response…"
	}
	return myui.Column().Role(myui.RoleStatus).Label("composer-loader").BaseStyle(
		agentBlockCardBase,
		style.Padding(8, 12),
		style.Gap(6),
		style.Background(p.Side),
		style.BorderColor(p.Line),
	).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
			myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
				design.Spinner(13, p.Accent)
				myui.Text(label).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(design.DefaultTypography.SizeXS.Size),
					style.FontWeight(design.FontWeightMedium),
					style.TextColor(p.Ink),
					style.SingleLine(true),
				)
				if props.Stage != "" {
					design.Chip(props.Stage, design.ChipOptions{Tone: design.TagToneNeutral, Soft: true}, p)
				}
			})
			if props.OnCancel != nil {
				design.Button("Stop", design.ButtonOptions{
					Tone:        design.ButtonGhost,
					Size:        design.ControlSizeSM,
					LeadingIcon: "stop",
				}, p).Label("composer-loader-cancel").OnClick(props.OnCancel)
			}
		})
		design.Progress(props.Progress, props.Indeterminate, p)
	})
}
