package chat

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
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
		style.FontWeight(design.FontWeightRegular),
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
		style.FontWeight(design.FontWeightMedium),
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
			design.KeyCap(strconv.Itoa(j+1), p)
		}
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			myui.Text(o.Label).Style(agentFlowOptLabel, style.TextColor(p.Ink))
			if o.Desc != "" {
				agentBody(o.Desc, p.Muted, 2)
			}
		})
		if st.Multi {
			design.KeyCap(strconv.Itoa(j+1), p)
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
	maps.Copy(out, m)
	return out
}

// AskUserCardProps configures the interactive AskUserCard (converging InteractionCard and Questionnaire).
type AskUserCardProps struct {
	RequestID      string
	Header         string
	Question       string
	MultiSelect    bool
	AllowCustom    bool
	Options        []PromptOption
	Steps          []QuestionStep
	StepSig        *myui.Signal[int]
	AnswersSig     *myui.Signal[map[string][]string]
	OtherTextSig   *myui.Signal[map[string]string]
	Picked         map[string]bool
	CustomInputSig *myui.Signal[string]
	Error          string
	SubmitLabel    string
	SkipLabel      string
	Zh             bool
	OnToggleOption func(optionID string)
	OnSubmit       func(picked map[string]bool, custom string) bool
	OnSubmitSteps  func(map[string][]string)
	OnSkip         func() bool
}

// AskUserCard renders tactile single/multi-select option cards with 1-9 key badges,
// descriptions, custom answer input, and Submit / Skip actions. When Steps is non-empty,
// it delegates to the multi-step wizard in Questionnaire.
// Preserves labels: chat-interaction-*, chat-interaction-option-*, chat-interaction-input-*,
// chat-interaction-cancel-*, chat-interaction-submit-*.
func AskUserCard(p design.Palette, props AskUserCardProps) {
	if len(props.Steps) > 0 {
		var onSkip func()
		if props.OnSkip != nil {
			onSkip = func() { props.OnSkip() }
		}
		Questionnaire(QuestionnaireProps{
			Title:           props.Header,
			Prompt:          props.Question,
			Steps:           props.Steps,
			Step:            props.StepSig,
			Answers:         props.AnswersSig,
			OtherText:       props.OtherTextSig,
			SubmitLabel:     props.SubmitLabel,
			OnSubmitAnswers: props.OnSubmitSteps,
			OnSkip:          onSkip,
		}, p)
		return
	}

	reqID := props.RequestID
	if reqID == "" {
		reqID = "standalone"
	}
	replySig := props.CustomInputSig
	if replySig == nil {
		replySig = myui.NewSignal("")
	}
	picked := map[string]bool{}
	for k, v := range props.Picked {
		if v {
			picked[k] = true
		}
	}
	if len(picked) == 0 && !props.MultiSelect && len(props.Options) > 0 && props.Picked == nil {
		picked[props.Options[0].ID] = true
	}
	header := props.Header
	if header == "" {
		header = locales.ChatQuestion()
	}
	submitLbl := props.SubmitLabel
	if submitLbl == "" {
		submitLbl = locales.ChatSubmit()
	}
	skipLbl := props.SkipLabel
	if skipLbl == "" {
		skipLbl = locales.CommonCancel()
	}
	submitCurrent := func() {
		if props.OnSubmit != nil {
			props.OnSubmit(picked, strings.TrimSpace(replySig.Peek()))
		}
	}

	myui.Column().
		Label("chat-interaction-"+reqID).
		BaseStyle(promptCardBaseStyle, style.Background(p.Elevated), style.BorderColor(p.Water), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float})).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
				design.TagWithIcon("chat", header, design.TagToneInfo, p)
				if props.MultiSelect {
					design.Text(locales.ChatMultiSelect(), design.RoleCaption, p)
				}
			})
			design.Text(props.Question, design.RoleHeading, p)
			if len(props.Options) > 0 {
				myui.Column().Style(style.Gap(5), style.Width(style.Percent(100))).Children(func() {
					for idx, opt := range props.Options {
						o := opt
						bg, border, icon, iconCol := p.Page, p.Line, "choose", p.Muted
						if picked[o.ID] {
							bg, border, icon, iconCol = p.OkSoft, p.Accent, "ticked", p.Accent
						}
						myui.ButtonBase().
							Label("chat-interaction-option-"+o.ID).
							BaseStyle(promptOptionBtnBaseStyle, style.Background(bg), style.BorderColor(border), style.Hover(style.Background(p.Hover))).
							OnClick(func() {
								if props.OnToggleOption != nil {
									props.OnToggleOption(o.ID)
								}
							}).
							Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
									design.Icon(icon, 12, iconCol)
									design.Text(o.Label, design.RoleBody, p, style.Grow(1), style.MinWidth(0))
									if idx < 9 {
										renderKeycapPill(p, strconv.Itoa(idx+1))
									}
								})
								if o.Description != "" {
									design.Text(o.Description, design.RoleMuted, p)
								}
								if strings.TrimSpace(o.Warning) != "" {
									myui.Row().Style(style.Align(style.Center), style.Gap(5), style.Padding(3, 6, 3, 6), style.Radius(5), style.Background(p.WarnSoft)).Children(func() {
										design.Icon("warn", 11, p.WarnInk)
										design.Text(strings.TrimSpace(o.Warning), design.RoleCaption, p, style.TextColor(p.WarnInk), style.Grow(1), style.MinWidth(0))
									})
								}
							})
					}
				})
			}
			if props.Error != "" {
				renderPromptError(p, props.Error)
			}
			myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
				if props.AllowCustom || len(props.Options) == 0 {
					inp := design.TextField(replySig, locales.ChatCustomAnswer(), p)
					inp.Label("chat-interaction-input-" + reqID).Style(style.Grow(1))
					inp.OnSubmit(submitCurrent)
				} else {
					myui.Box().Style(style.Grow(1))
				}
				design.ActionButton(skipLbl, design.ButtonGhost, p).
					Label("chat-interaction-cancel-" + reqID).
					OnClick(func() {
						if props.OnSkip != nil {
							props.OnSkip()
						}
					})
				myui.Dynamic(func() {
					customText := strings.TrimSpace(replySig.Get())
					canSubmit := len(picked) > 0 || customText != ""
					btn := design.ActionButton(submitLbl, design.ButtonPrimary, p).
						Label("chat-interaction-submit-" + reqID)
					if !canSubmit {
						btn.AccessDisabled(true).Style(style.Background(p.Hover), style.BorderColor(p.Line), style.TextColor(p.Faint), style.Cursor(style.CursorDefault))
					} else {
						btn.OnClick(submitCurrent)
					}
				})
			})
			myui.Dynamic(func() {
				customText := strings.TrimSpace(replySig.Get())
				var caption string
				switch {
				case customText != "" && len(picked) > 0:
					caption = pickLoc(props.Zh, "将提交自定义回答（点击选项可切回选项）", "Will submit custom answer (click an option to switch back)")
				case len(props.Options) > 0:
					caption = pickLoc(props.Zh, "1-9 快速选择 · Enter 提交 · Esc 取消", "1-9 Select · Enter Submit · Esc Cancel")
				default:
					caption = pickLoc(props.Zh, "Enter 提交 · Esc 取消", "Enter Submit · Esc Cancel")
				}
				design.Text(caption, design.RoleCaption, p)
			})
		})
}
