package chat

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// WebSearchSource describes one retrieved source in WebSearchTrail.
type WebSearchSource struct {
	Title   string
	Domain  string
	Snippet string
	URL     string
}

// WebSearchTrailProps configures the R2 WebSearchTrail search progress and source list.
type WebSearchTrailProps struct {
	Query     string
	Searching bool
	Sources   []WebSearchSource
	OnOpen    func(WebSearchSource)
}

// QuestionOption describes one selectable answer inside Questionnaire.
type QuestionOption struct {
	ID    string
	Label string
	Desc  string
}

// QuestionnaireProps configures the R2 Questionnaire interactive prompt card.
type QuestionnaireProps struct {
	Title       string
	Prompt      string
	Options     []QuestionOption
	Selected    *myui.Signal[string]
	SubmitLabel string
	OnSubmit    func(string)
	OnSkip      func()
}

// WebSearchTrail renders an agent web-search status header and clickable source trail cards.
func WebSearchTrail(props WebSearchTrailProps, p design.Palette) myui.Element {
	return myui.Column().Label("web-search-trail").BaseStyle(
		agentBlockCardBase,
		style.Background(p.Elevated),
		style.BorderColor(p.Line),
	).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
			myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
				if props.Searching {
					design.Spinner(13, p.Accent)
				} else {
					design.Icon("web", design.IconSizeSM, p.Accent)
				}
				myui.Text(props.Query).Style(
					style.Grow(1),
					style.MinWidth(0),
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(design.DefaultTypography.SizeSM.Size),
					style.FontWeight(design.FontWeightMedium),
					style.TextColor(p.Ink),
					style.SingleLine(true),
				)
			})
			design.Counter(len(props.Sources), !props.Searching, p)
		})
		if len(props.Sources) > 0 {
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
				for idx, src := range props.Sources {
					s := src
					row := myui.ButtonBase().
						Label(fmt.Sprintf("web-search-source-%d", idx)).
						Style(
							style.Direction(style.Vertical),
							style.Width(style.Percent(100)),
							style.MinWidth(0),
							style.Padding(8, 10),
							style.Gap(2),
							style.Radius(design.DefaultRadii.MD),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Cursor(style.CursorPointer),
							style.Hover(style.BorderColor(p.LineStrong)),
							style.FocusVisible(style.BorderColor(p.Focus)),
						)
					if props.OnOpen != nil {
						row.OnClick(func() { props.OnOpen(s) })
					}
					row.Children(func() {
						myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).Children(func() {
							myui.Text(s.Title).Style(
								style.Grow(1),
								style.MinWidth(0),
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(design.DefaultTypography.SizeXS.Size),
								style.FontWeight(design.FontWeightMedium),
								style.TextColor(p.Ink),
								style.SingleLine(true),
							)
							if s.Domain != "" {
								myui.Text(s.Domain).Style(
									style.NoShrink(true),
									style.Font(design.DefaultTypography.Mono),
									style.FontSize(design.DefaultTypography.Size2XS.Size),
									style.TextColor(p.Faint),
									style.SingleLine(true),
								)
							}
						})
						if s.Snippet != "" {
							myui.Text(s.Snippet).Style(
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(design.DefaultTypography.SizeXS.Size),
								style.LineHeight(design.DefaultTypography.SizeXS.LineHeight),
								style.TextColor(p.Muted),
								style.MaxLines(2),
							)
						}
					})
				}
			})
		}
	})
}

// Questionnaire renders an interactive agent clarification card using design.RadioCard choices
// and submit/skip actions.
func Questionnaire(props QuestionnaireProps, p design.Palette) myui.Element {
	sel := props.Selected
	if sel == nil {
		sel = myui.NewSignal("")
	}
	submitLbl := props.SubmitLabel
	if submitLbl == "" {
		submitLbl = "Continue"
	}
	return myui.Column().Label("questionnaire").BaseStyle(
		agentBlockCardBase,
		style.Background(p.Elevated),
		style.BorderColor(p.Line),
	).Children(func() {
		if props.Title != "" {
			myui.Text(props.Title).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(design.DefaultTypography.SizeSM.Size),
				style.FontWeight(design.FontWeightSemibold),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
		}
		if props.Prompt != "" {
			myui.Text(props.Prompt).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(design.DefaultTypography.SizeXS.Size),
				style.LineHeight(design.DefaultTypography.SizeXS.LineHeight),
				style.TextColor(p.Muted),
				style.MaxLines(3),
			)
		}
		myui.RadioGroup(func() {
			for _, opt := range props.Options {
				o := opt
				design.RadioCard(sel, o.ID, o.Label, o.Desc, p).Label("questionnaire-opt-" + o.ID)
			}
		}).Style(style.Direction(style.Vertical), style.Width(style.Percent(100)), style.Gap(6))

		myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.End), style.Gap(8), style.PaddingTop(4)).Children(func() {
			if props.OnSkip != nil {
				design.Button("Skip", design.ButtonOptions{
					Tone: design.ButtonGhost,
					Size: design.ControlSizeSM,
				}, p).Label("questionnaire-skip").OnClick(props.OnSkip)
			}
			btn := design.Button(submitLbl, design.ButtonOptions{
				Tone: design.ButtonPrimary,
				Size: design.ControlSizeSM,
			}, p).Label("questionnaire-submit")
			if props.OnSubmit != nil {
				btn.OnClick(func() {
					props.OnSubmit(sel.Peek())
				})
			}
		})
	})
}
