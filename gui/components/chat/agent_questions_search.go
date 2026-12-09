package chat

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// QuestionOption describes one selectable answer inside Questionnaire.
type QuestionOption struct {
	ID    string
	Label string
	Desc  string
}

// QuestionStep is one page of a multi-step Questionnaire.
type QuestionStep struct {
	ID     string
	Title  string
	Prompt string
	// Multi renders checkboxes (any number of options) instead of single-select numbered rows.
	Multi   bool
	Options []QuestionOption
	// AllowOther appends an "Other…" free-text row that ticks itself as soon as text is typed.
	AllowOther bool
}

// QuestionnaireProps configures the R2 Questionnaire interactive prompt card.
//
// With Steps empty it is the single-question card (Options/Selected/OnSubmit/OnSkip). With Steps set it is a
// multi-step wizard driven by the caller-owned Step and Answers signals.
type QuestionnaireProps struct {
	Title       string
	Prompt      string
	Options     []QuestionOption
	Selected    *myui.Signal[string]
	SubmitLabel string
	OnSubmit    func(string)
	OnSkip      func()

	// Steps enables the multi-step wizard.
	Steps []QuestionStep
	// Step is the 0-based current page; nil keeps a private signal.
	Step *myui.Signal[int]
	// Answers maps step ID to selected option IDs; a typed Other answer is stored as "other:"+text.
	// Build it with myui.NewSignalFunc (maps are not comparable). Nil keeps a private signal.
	Answers *myui.Signal[map[string][]string]
	// OtherText optionally mirrors the typed Other text per step ID.
	OtherText *myui.Signal[map[string]string]
	// OnSubmitAnswers fires from the last step's Submit with a copy of Answers.
	OnSubmitAnswers func(map[string][]string)
}

// QuestionOtherPrefix marks a free-text answer inside QuestionnaireProps.Answers.
const QuestionOtherPrefix = "other:"

var (
	agentFlowOptBase = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Align(style.Center),
		style.Gap(10),
		style.Padding(8, 10),
		style.Radius(design.DefaultRadii.MD),
		style.BorderWidth(1),
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Opacity(0.9)),
	)
	agentFlowOptLabel = style.Of(
		style.Font(design.DefaultTypography.Sans),
		style.FontSize(design.DefaultTypography.SizeSM.Size),
		style.LineHeight(design.DefaultTypography.SizeSM.LineHeight),
		style.FontWeight(design.FontWeightMedium),
		style.SingleLine(true),
	)
	agentFlowPillBase = style.Of(
		style.Width(22),
		style.Height(22),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(design.DefaultRadii.Full),
		style.BorderWidth(1),
		style.Cursor(style.CursorPointer),
	)
	agentFlowPillText = style.Of(
		style.Font(design.DefaultTypography.Sans),
		style.FontSize(design.DefaultTypography.Size2XS.Size),
		style.FontWeight(design.FontWeightSemibold),
		style.FontFeatures("tnum"),
		style.SingleLine(true),
	)
	agentFlowMarkBase = style.Of(
		style.Width(16),
		style.Height(16),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.BorderWidth(1),
	)
)

// Questionnaire renders an agent clarification card: a single question with RadioCard choices, or a
// multi-step wizard with numbered single-select rows, multi-select checkboxes and an "Other…" free-text row.
func Questionnaire(props QuestionnaireProps, p design.Palette) myui.Element {
	if len(props.Steps) > 0 {
		return agentFlowQuestionSteps(props, p)
	}
	sel := props.Selected
	if sel == nil {
		sel = myui.NewSignal("")
	}
	submitLbl := props.SubmitLabel
	if submitLbl == "" {
		submitLbl = "Continue"
	}
	return agentCard("questionnaire", p, func() {
		if props.Title != "" {
			agentTitle(props.Title, p.Ink)
		}
		if props.Prompt != "" {
			agentBody(props.Prompt, p.Muted, 3)
		}
		if len(props.Options) > 0 { // an empty RadioGroup would be a static effect
			myui.RadioGroup(func() {
				for _, opt := range props.Options {
					o := opt
					design.RadioCard(sel, o.ID, o.Label, o.Desc, p).Label("questionnaire-opt-" + o.ID)
				}
			}).Style(style.Direction(style.Vertical), style.Width(style.Percent(100)), style.Gap(6))
		}

		myui.Row().BaseStyle(agentFlowActionRow).Style(style.Justify(style.End)).Children(func() {
			if props.OnSkip != nil {
				design.Button("Skip", design.ButtonOptions{Tone: design.ButtonGhost, Size: design.ControlSizeSM}, p).Label("questionnaire-skip").OnClick(props.OnSkip)
			}
			btn := design.Button(submitLbl, design.ButtonOptions{Tone: design.ButtonPrimary, Size: design.ControlSizeSM}, p).Label("questionnaire-submit")
			if props.OnSubmit != nil {
				btn.OnClick(func() { props.OnSubmit(sel.Peek()) })
			}
		})
	})
}

func agentFlowQuestionSteps(props QuestionnaireProps, p design.Palette) myui.Element {
	steps := props.Steps
	n := len(steps)
	step := props.Step
	if step == nil {
		step = myui.NewSignal(0)
	}
	answers := props.Answers
	if answers == nil {
		answers = myui.NewSignalFunc(map[string][]string{}, func(a, b map[string][]string) bool { return false })
	}
	submitLbl := props.SubmitLabel
	if submitLbl == "" {
		submitLbl = "Submit"
	}
	cur := func() int { return min(max(step.Get(), 0), n-1) }
	// The other-text signals live outside every Show so typing never loses focus on re-render.
	texts := make([]*myui.Signal[string], n)
	for i, st := range steps {
		seed := ""
		if props.OtherText != nil {
			seed = props.OtherText.Peek()[st.ID]
		}
		for _, a := range answers.Peek()[st.ID] {
			if t, ok := strings.CutPrefix(a, QuestionOtherPrefix); ok {
				seed = t
			}
		}
		texts[i] = myui.NewSignal(seed)
		if !st.AllowOther {
			continue
		}
		sig := texts[i]
		myui.Watch(sig.Get, func(v, _ string) {
			agentFlowSetOther(answers, st, v)
			if props.OtherText != nil {
				m := agentFlowCloneText(props.OtherText.Peek())
				if m[st.ID] != v {
					m[st.ID] = v
					props.OtherText.Set(m)
				}
			}
		})
	}
	done := func(i int) func() bool {
		id := steps[i].ID
		return func() bool { return len(answers.Get()[id]) > 0 }
	}
	return agentCard("questionnaire", p, func() {
		myui.Row().BaseStyle(agentFlowHeaderRow).Children(func() {
			title := props.Title
			if title == "" {
				title = "Questions"
			}
			agentTitle(title, p.Ink).Style(style.Grow(1), style.MinWidth(0))
			myui.Text(func() string { return "Step " + strconv.Itoa(cur()+1) + "/" + strconv.Itoa(n) }).Label("questionnaire-progress").Style(agentCaptionAttrs, style.TextColor(p.Muted), style.NoShrink(true))
		})
		myui.Row().Style(style.Wrap(true), style.Gap(6), style.Width(style.Percent(100)), style.MinWidth(0)).Children(func() {
			for i := range steps {
				agentFlowStepPill(i, step, myui.NewMemo(done(i)), n, p)
			}
		})
		for i, st := range steps {
			at := myui.NewMemo(func() bool { return cur() == i })
			myui.Show(at, func() { agentFlowStepBody(st, answers, texts[i], p) })
		}
		notFirst := myui.NewMemo(func() bool { return cur() > 0 })
		isLast := myui.NewMemo(func() bool { return cur() >= n-1 })
		myui.Row().BaseStyle(agentFlowActionRow).Children(func() {
			if props.OnSkip != nil {
				design.Button("Skip", design.ButtonOptions{Tone: design.ButtonGhost, Size: design.ControlSizeSM}, p).Label("questionnaire-skip").OnClick(props.OnSkip)
			}
			agentSpacer()
			myui.Show(notFirst, func() {
				design.Button("Previous", design.ButtonOptions{Tone: design.ButtonSecondary, Size: design.ControlSizeSM, LeadingIcon: "previous"}, p).Label("questionnaire-prev").
					OnClick(func() { step.Set(min(max(step.Peek()-1, 0), n-1)) })
			})
			myui.Show(isLast, func() {
				btn := design.Button(submitLbl, design.ButtonOptions{Tone: design.ButtonPrimary, Size: design.ControlSizeSM}, p).Label("questionnaire-submit")
				if props.OnSubmitAnswers != nil {
					btn.OnClick(func() { props.OnSubmitAnswers(agentFlowCloneAnswers(answers.Peek())) })
				}
			}, func() {
				design.Button("Next", design.ButtonOptions{Tone: design.ButtonPrimary, Size: design.ControlSizeSM, TrailingIcon: "next"}, p).Label("questionnaire-next").
					OnClick(func() { step.Set(min(max(step.Peek()+1, 0), n-1)) })
			})
		})
	})
}

func agentFlowStepPill(i int, step *myui.Signal[int], done *myui.Memo[bool], n int, p design.Palette) {
	active := myui.NewMemo(func() bool { return min(max(step.Get(), 0), n-1) == i })
	showCheck := myui.NewMemo(func() bool { return done.Get() && !active.Get() })
	num := strconv.Itoa(i + 1)
	myui.ButtonBase().Label("questionnaire-step-"+num).BaseStyle(agentFlowPillBase,
		style.FocusVisible(style.BorderColor(p.Focus)),
	).Style(
		style.Background(func() style.Color {
			switch {
			case active.Get():
				return p.Accent
			case done.Get():
				return p.OkSoft
			}
			return p.Hover
		}),
		style.BorderColor(func() style.Color {
			switch {
			case active.Get():
				return p.Accent
			case done.Get():
				return p.Leaf.Alpha(0.5)
			}
			return p.Line
		}),
	).OnClick(func() { step.Set(i) }).Children(func() {
		myui.Show(showCheck, func() { design.Icon("check", design.IconSizeXS, p.OkInk) }, func() {
			myui.Text(num).Style(agentFlowPillText, style.TextColor(func() style.Color {
				if active.Get() {
					return p.OnAccent
				}
				return p.Muted
			}))
		})
	})
}

func agentFlowStepBody(st QuestionStep, answers *myui.Signal[map[string][]string], text *myui.Signal[string], p design.Palette) {
	myui.Column().Label("questionnaire-step-body-"+st.ID).Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(6)).Children(func() {
		if st.Title != "" {
			agentTitle(st.Title, p.Ink)
		}
		if st.Prompt != "" {
			agentBody(st.Prompt, p.Muted, 3)
		}
		for j, o := range st.Options {
			agentFlowOptionRow(st, j, o, answers, p)
		}
		if st.AllowOther {
			agentFlowOtherRow(st, answers, text, p)
		}
	})
}

// agentFlowMark draws a 16px check box (multi) or radio dot (single) bound to on.
func agentFlowMark(multi bool, on *myui.Memo[bool], p design.Palette) {
	radius := design.DefaultRadii.SM
	if !multi {
		radius = design.DefaultRadii.Full
	}
	myui.Box().BaseStyle(agentFlowMarkBase, style.Radius(radius)).Style(
		style.BorderColor(func() style.Color {
			if on.Get() {
				return p.Accent
			}
			return p.LineStrong
		}),
		style.Background(func() style.Color {
			if on.Get() && multi {
				return p.Accent
			}
			return p.Page
		}),
	).Children(func() {
		myui.Show(on, func() {
			if multi {
				design.Icon("check", design.IconSizeXS, p.OnAccent)
				return
			}
			myui.Box().Style(style.Width(8), style.Height(8), style.Radius(design.DefaultRadii.Full), style.Background(p.Accent))
		})
	})
}

func agentFlowOptionRow(st QuestionStep, j int, o QuestionOption, answers *myui.Signal[map[string][]string], p design.Palette) {
	on := myui.NewMemo(func() bool { return slices.Contains(answers.Get()[st.ID], o.ID) })
	myui.ButtonBase().Label("questionnaire-opt-"+st.ID+"-"+o.ID).AccessSelected(on).BaseStyle(
		agentFlowOptBase,
		style.Hover(style.BorderColor(p.LineStrong)),
		style.FocusVisible(style.BorderColor(p.Focus)),
	).Style(
		style.Background(func() style.Color {
			if on.Get() {
				return p.Selected
			}
			return p.Elevated
		}),
		style.BorderColor(func() style.Color {
			if on.Get() {
				return p.Accent
			}
			return p.Line
		}),
	).OnClick(func() {
		agentFlowPick(answers, st, o.ID)
	}).Children(func() {
		if st.Multi {
			agentFlowMark(true, on, p)
		} else {
			design.Kbd(strconv.Itoa(j+1), p)
		}
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			myui.Text(o.Label).Style(agentFlowOptLabel, style.TextColor(p.Ink))
			if o.Desc != "" {
				agentBody(o.Desc, p.Muted, 2)
			}
		})
		if st.Multi {
			design.Kbd(strconv.Itoa(j+1), p)
		} else {
			myui.Box().Style(style.Width(14), style.Height(14), style.NoShrink(true)).Children(func() {
				myui.Show(on, func() { design.Icon("check", design.IconSizeSM, p.Accent) })
			})
		}
	})
}

func agentFlowOtherRow(st QuestionStep, answers *myui.Signal[map[string][]string], text *myui.Signal[string], p design.Palette) {
	on := myui.NewMemo(func() bool {
		return slices.ContainsFunc(answers.Get()[st.ID], func(a string) bool { return strings.HasPrefix(a, QuestionOtherPrefix) })
	})
	myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Align(style.Center), style.Gap(10), style.PaddingX(10)).Children(func() {
		myui.ButtonBase().Label("questionnaire-other-toggle-"+st.ID).Style(style.NoShrink(true), style.Cursor(style.CursorPointer)).
			OnClick(func() {
				if on.Peek() {
					agentFlowSetOther(answers, st, "")
					return
				}
				agentFlowSetOther(answers, st, text.Peek())
			}).Children(func() { agentFlowMark(st.Multi, on, p) })
		design.Input(text, design.InputOptions{Placeholder: "Other…", Label: "questionnaire-other-" + st.ID, Size: design.ControlSizeSM}, p).Style(style.Grow(1))
	})
}

// agentFlowPick selects (single) or toggles (multi) one option while keeping a ticked Other answer in multi mode.
func agentFlowPick(answers *myui.Signal[map[string][]string], st QuestionStep, id string) {
	cur := answers.Peek()[st.ID]
	var next []string
	if st.Multi {
		if slices.Contains(cur, id) {
			next = slices.DeleteFunc(slices.Clone(cur), func(a string) bool { return a == id })
		} else {
			next = append(slices.Clone(cur), id)
		}
	} else {
		next = []string{id}
	}
	agentFlowWrite(answers, st.ID, next)
}

// agentFlowSetOther ticks the Other answer for non-blank text (replacing the pick in single mode) and clears it otherwise.
func agentFlowSetOther(answers *myui.Signal[map[string][]string], st QuestionStep, text string) {
	cur := answers.Peek()[st.ID]
	next := slices.DeleteFunc(slices.Clone(cur), func(a string) bool { return strings.HasPrefix(a, QuestionOtherPrefix) })
	if strings.TrimSpace(text) != "" {
		if !st.Multi {
			next = nil
		}
		next = append(next, QuestionOtherPrefix+text)
	}
	if !slices.Equal(next, cur) {
		agentFlowWrite(answers, st.ID, next)
	}
}

func agentFlowWrite(answers *myui.Signal[map[string][]string], id string, v []string) {
	m := agentFlowCloneAnswers(answers.Peek())
	if len(v) == 0 {
		delete(m, id)
	} else {
		m[id] = v
	}
	answers.Set(m)
}

func agentFlowCloneAnswers(src map[string][]string) map[string][]string {
	out := make(map[string][]string, len(src))
	for k, v := range src {
		out[k] = slices.Clone(v)
	}
	return out
}

func agentFlowCloneText(m map[string]string) map[string]string {
	out := make(map[string]string, len(m)+1)
	for k, v := range m {
		out[k] = v
	}
	return out
}
