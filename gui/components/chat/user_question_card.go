package chat

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

// PromptQuestionItem describes one question in a single- or multi-question OAR UserQuestionPrompt.
type PromptQuestionItem struct {
	ID          string
	Header      string
	Question    string
	Options     []PromptOption
	MultiSelect bool
	AllowOther  bool
	Secret      bool
}

// PromptItemAnswer aliases sessionmodel.QuestionItemAnswer so UI, protocol, and OAR share one answer value shape.
type PromptItemAnswer = sessionmodel.QuestionItemAnswer

// PromptQuestionsFromModel projects wire/OAR QuestionItems into UI PromptQuestionItems.
func PromptQuestionsFromModel(items []sessionmodel.QuestionItem) []PromptQuestionItem {
	if len(items) == 0 {
		return nil
	}
	out := make([]PromptQuestionItem, 0, len(items))
	for _, qi := range items {
		opts := make([]PromptOption, 0, len(qi.Options))
		for _, qo := range qi.Options {
			opts = append(opts, PromptOption{
				ID:          qo.ID,
				Label:       qo.Label,
				Description: qo.DescriptionText(),
				Warning:     qo.WarningText(),
			})
		}
		out = append(out, PromptQuestionItem{
			ID:          qi.ID,
			Header:      qi.HeaderText(),
			Question:    qi.Question,
			Options:     opts,
			MultiSelect: qi.MultiSelect,
			AllowOther:  qi.AllowOther,
			Secret:      qi.Secret,
		})
	}
	return out
}

// UserQuestionCardProps configures OAR's multi-question, secret-aware UserQuestionCard.
type UserQuestionCardProps struct {
	RequestID       string
	Header          string
	Question        string
	Options         []PromptOption
	MultiSelect     bool
	AllowCustom     bool
	Secret          bool
	Questions       []PromptQuestionItem
	StepSig         *myui.Signal[int]
	Picked          map[string]bool
	MultiPickedSig  *myui.Signal[map[string]map[string]bool]
	CustomInputSig  *myui.Signal[string]
	ItemInputSignal func(questionID string) *myui.Signal[string]
	RevealSecretSig *myui.Signal[bool]
	Error           string
	SubmitLabel     string
	SkipLabel       string
	Zh              bool
	OnToggleOption  func(optionID string)
	OnSubmit        func(picked map[string]bool, custom string) bool
	OnSubmitAnswers func(answers map[string]PromptItemAnswer) bool
	OnDecline       func() bool
}

func normalizePromptQuestions(props UserQuestionCardProps) []PromptQuestionItem {
	if len(props.Questions) > 0 {
		out := make([]PromptQuestionItem, len(props.Questions))
		for i, q := range props.Questions {
			cp := q
			if strings.TrimSpace(cp.ID) == "" {
				cp.ID = fmt.Sprintf("q%d", i)
			}
			cp.Options = slices.Clone(q.Options)
			out[i] = cp
		}
		return out
	}
	return []PromptQuestionItem{{
		ID:          "q0",
		Header:      props.Header,
		Question:    props.Question,
		Options:     slices.Clone(props.Options),
		MultiSelect: props.MultiSelect,
		AllowOther:  props.AllowCustom || len(props.Options) == 0,
		Secret:      props.Secret,
	}}
}

func isQuestionItemAnswered(q PromptQuestionItem, picked map[string]bool, text string) bool {
	if strings.TrimSpace(text) != "" {
		return true
	}
	for _, opt := range q.Options {
		if picked[opt.ID] {
			return true
		}
	}
	return false
}

type questionInputMode struct {
	step   int
	masked bool
}

// UserQuestionCard renders an OAR `userQuestions: "host"` interactive prompt card supporting
// 1..N stepped questions, single/multi-select 1..9 keycap options, `allowOther` free-text input,
// `secret: true` masked input with transcript-redaction badge, and Answer / Decline actions.
func UserQuestionCard(p design.Palette, props UserQuestionCardProps) {
	reqID := props.RequestID
	if reqID == "" {
		reqID = "standalone"
	}
	questions := normalizePromptQuestions(props)
	isMultiStep := len(questions) > 1

	stepSig := props.StepSig
	if stepSig == nil {
		stepSig = myui.NewSignal(0)
	}
	revealSig := props.RevealSecretSig
	if revealSig == nil {
		revealSig = myui.NewSignal(false)
	}
	multiPicked := props.MultiPickedSig
	if multiPicked == nil {
		initMap := make(map[string]map[string]bool, len(questions))
		for i, q := range questions {
			sub := make(map[string]bool)
			if i == 0 && len(props.Picked) > 0 {
				for k, v := range props.Picked {
					if v {
						sub[k] = true
					}
				}
			} else if !q.MultiSelect && len(q.Options) > 0 && !q.AllowOther {
				sub[q.Options[0].ID] = true
			}
			initMap[q.ID] = sub
		}
		multiPicked = myui.NewSignalFunc(initMap, func(_, _ map[string]map[string]bool) bool { return false })
	}

	localInputs := make(map[string]*myui.Signal[string], len(questions))
	inputSigFor := func(idx int, q PromptQuestionItem) *myui.Signal[string] {
		if !isMultiStep && idx == 0 && props.CustomInputSig != nil {
			return props.CustomInputSig
		}
		if props.ItemInputSignal != nil {
			if sig := props.ItemInputSignal(q.ID); sig != nil {
				return sig
			}
		}
		if sig, ok := localInputs[q.ID]; ok {
			return sig
		}
		sig := myui.NewSignal("")
		localInputs[q.ID] = sig
		return sig
	}

	readPicked := func(all map[string]map[string]bool, idx int, q PromptQuestionItem) map[string]bool {
		if !isMultiStep && idx == 0 && props.OnToggleOption != nil {
			out := make(map[string]bool)
			for k, v := range props.Picked {
				if v {
					out[k] = true
				}
			}
			if len(out) == 0 && !q.MultiSelect && len(q.Options) > 0 && props.Picked == nil {
				out[q.Options[0].ID] = true
			}
			return out
		}
		out := make(map[string]bool)
		for k, v := range all[q.ID] {
			if v {
				out[k] = true
			}
		}
		return out
	}

	pickedFor := func(idx int, q PromptQuestionItem) map[string]bool {
		return readPicked(multiPicked.Get(), idx, q)
	}

	peekPickedFor := func(idx int, q PromptQuestionItem) map[string]bool {
		return readPicked(multiPicked.Peek(), idx, q)
	}

	toggleOption := func(idx int, q PromptQuestionItem, optID string) {
		if !isMultiStep && idx == 0 && props.OnToggleOption != nil {
			props.OnToggleOption(optID)
			return
		}
		curAll := multiPicked.Peek()
		nextAll := make(map[string]map[string]bool, len(curAll)+1)
		for k, sub := range curAll {
			nextAll[k] = maps.Clone(sub)
		}
		sub := maps.Clone(nextAll[q.ID])
		if sub == nil {
			sub = make(map[string]bool)
		}
		if q.MultiSelect {
			sub[optID] = !sub[optID]
		} else {
			was := sub[optID]
			clear(sub)
			if !was || !q.AllowOther {
				sub[optID] = true
			}
		}
		nextAll[q.ID] = sub
		multiPicked.Set(nextAll)
		if sig := inputSigFor(idx, q); strings.TrimSpace(sig.Peek()) != "" && !q.MultiSelect {
			sig.Set("")
		}
	}

	submitAll := func() {
		if props.OnSubmitAnswers != nil {
			answers := make(map[string]PromptItemAnswer, len(questions))
			for idx, q := range questions {
				pMap := peekPickedFor(idx, q)
				var sel []string
				for _, o := range q.Options {
					if pMap[o.ID] {
						sel = append(sel, o.ID)
					}
				}
				txt := strings.TrimSpace(inputSigFor(idx, q).Peek())
				if txt != "" && !q.MultiSelect {
					sel = nil
				}
				answers[q.ID] = PromptItemAnswer{
					Selected: sel,
					Text:     txt,
				}
			}
			props.OnSubmitAnswers(answers)
			return
		}
		if props.OnSubmit != nil && len(questions) > 0 {
			q0 := questions[0]
			props.OnSubmit(peekPickedFor(0, q0), strings.TrimSpace(inputSigFor(0, q0).Peek()))
		}
	}

	submitLbl := props.SubmitLabel
	if submitLbl == "" {
		submitLbl = locales.ChatSubmit()
	}
	skipLbl := props.SkipLabel
	if skipLbl == "" {
		skipLbl = design.PickLocale(props.Zh, "跳过提问", "Decline")
	}

	myui.Column().
		Label("chat-interaction-"+reqID).
		BaseStyle(promptCardBaseStyle, style.Background(p.Elevated), style.BorderColor(p.Water), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float})).
		Children(func() {
			myui.Dynamic(func() {
				stepIdx := max(0, min(stepSig.Get(), len(questions)-1))
				q := questions[stepIdx]
				picked := pickedFor(stepIdx, q)
				stepAnswered := make([]bool, len(questions))
				for qi, item := range questions {
					stepAnswered[qi] = isQuestionItemAnswered(item, pickedFor(qi, item), inputSigFor(qi, item).Get())
				}

				header := strings.TrimSpace(q.Header)
				if header == "" {
					header = locales.ChatQuestion()
				}

				// Top header + multi-question step pills + secret redaction badge
				myui.Row().Style(style.Align(style.Center), style.Wrap(true), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
					design.TagWithIcon("chat", header, design.TagToneInfo, p)
					if q.MultiSelect {
						design.Tag(locales.ChatMultiSelect(), design.TagToneNeutral, p)
					}
					if q.Secret {
						secretBadge := design.PickLocale(props.Zh, "敏感回答 · 轨迹自动脱敏", "Secret · redacted in stream")
						design.TagWithIcon("lock", secretBadge, design.TagToneWait, p)
					}
					if isMultiStep {
						myui.Box().Style(style.Grow(1))
						myui.Textf("%d / %d", stepIdx+1, len(questions)).
							Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Muted), style.SingleLine(true))
					}
				})

				if isMultiStep {
					myui.Row().
						Label("chat-question-steps-"+reqID).
						Style(style.Wrap(true), style.Gap(5), style.Width(style.Percent(100))).
						Children(func() {
							for qi, item := range questions {
								idxCopy := qi
								stepTitle := strings.TrimSpace(item.Header)
								if stepTitle == "" {
									stepTitle = fmt.Sprintf("Q%d", qi+1)
								}
								answered := stepAnswered[qi]
								isCurrent := qi == stepIdx
								bg, border, fg := p.Side, p.Line, p.Muted
								if isCurrent {
									bg, border, fg = p.Selected, p.Accent, p.Ink
								} else if answered {
									bg, border, fg = p.OkSoft, p.Leaf, p.OkInk
								}
								myui.ButtonBase().
									Label(fmt.Sprintf("chat-question-step-%s-%d", reqID, qi)).
									Style(
										style.Direction(style.Horizontal),
										style.Height(24),
										style.PaddingX(8),
										style.Gap(5),
										style.Align(style.Center),
										style.Radius(6),
										style.Background(bg),
										style.BorderWidth(1),
										style.BorderColor(border),
										style.Cursor(style.CursorPointer),
										style.Hover(style.Background(p.Hover)),
										style.Pressed(style.Opacity(0.88)),
									).
									OnClick(func() { stepSig.Set(idxCopy) }).
									Children(func() {
										if answered && !isCurrent {
											design.Icon("check", 10.5, fg)
										} else {
											myui.Textf("%d.", idxCopy+1).Style(design.FontMono(), style.FontSize(10.5), style.TextColor(fg), style.SingleLine(true))
										}
										design.Text(design.TruncateRunes(stepTitle, 18), design.RoleCaption, p, style.TextColor(fg), style.SingleLine(true))
									})
							}
						})
				}

				design.Text(q.Question, design.RoleHeading, p)

				if len(q.Options) > 0 {
					myui.Column().Style(style.Gap(5), style.Width(style.Percent(100))).Children(func() {
						for idx, opt := range q.Options {
							o := opt
							bg, border, icon, iconCol := p.Page, p.Line, "choose", p.Muted
							if picked[o.ID] {
								bg, border, icon, iconCol = p.OkSoft, p.Accent, "ticked", p.Accent
							}
							myui.ButtonBase().
								Label("chat-interaction-option-"+o.ID).
								BaseStyle(
									promptOptionBtnBaseStyle,
									style.Background(bg),
									style.BorderColor(border),
									style.Hover(style.Background(p.Hover)),
									style.Pressed(style.Opacity(0.88)),
								).
								OnClick(func() { toggleOption(stepIdx, q, o.ID) }).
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
			})

			// Footer input row: TextField is mounted via DynamicOn keyed strictly on (step, masked)
			// so typing never unmounts or resets IME/caret/focus state.
			myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
				myui.DynamicOn(func() questionInputMode {
					idx := max(0, min(stepSig.Get(), len(questions)-1))
					masked := questions[idx].Secret && !revealSig.Get()
					return questionInputMode{step: idx, masked: masked}
				}, func(mode questionInputMode) {
					q := questions[mode.step]
					if q.AllowOther || len(q.Options) == 0 {
						replySig := inputSigFor(mode.step, q)
						placeholder := locales.ChatCustomAnswer()
						if q.Secret {
							placeholder = design.PickLocale(props.Zh, "输入敏感凭据（不会写入明文日志）...", "Enter secret value (redacted in logs)...")
						}
						inp := design.TextField(replySig, placeholder, p)
						if mode.masked {
							inp.Password(true)
						}
						inp.Label("chat-interaction-input-" + reqID).Style(style.Grow(1))
						inp.OnSubmit(func() {
							if isMultiStep && mode.step < len(questions)-1 {
								stepSig.Set(mode.step + 1)
								return
							}
							submitAll()
						})
						if q.Secret {
							eyeIcon := "hide"
							eyeTip := design.PickLocale(props.Zh, "隐藏内容", "Mask secret")
							if mode.masked {
								eyeIcon = "show"
								eyeTip = design.PickLocale(props.Zh, "显示内容", "Reveal secret")
							}
							design.CompactIconButton(eyeIcon, eyeTip, design.CompactToneDefault, p).
								Label("chat-question-secret-toggle-" + reqID).
								OnClick(func() { revealSig.Set(!revealSig.Peek()) })
						}
					} else {
						myui.Box().Style(style.Grow(1))
					}
				})

				myui.Dynamic(func() {
					stepIdx := max(0, min(stepSig.Get(), len(questions)-1))
					q := questions[stepIdx]
					picked := pickedFor(stepIdx, q)
					customText := strings.TrimSpace(inputSigFor(stepIdx, q).Get())
					allAnswered := true
					for qi, item := range questions {
						if !isQuestionItemAnswered(item, pickedFor(qi, item), inputSigFor(qi, item).Get()) {
							allAnswered = false
						}
					}

					onPrimaryAction := func() {
						if isMultiStep && stepIdx < len(questions)-1 {
							stepSig.Set(stepIdx + 1)
							return
						}
						submitAll()
					}

					if isMultiStep && stepIdx > 0 {
						design.ActionButton(design.PickLocale(props.Zh, "上一题", "Back"), design.ButtonSecondary, p).
							Label("chat-question-prev-" + reqID).
							OnClick(func() { stepSig.Set(stepIdx - 1) })
					}

					design.ActionButton(skipLbl, design.ButtonGhost, p).
						Label("chat-interaction-cancel-" + reqID).
						OnClick(func() {
							if props.OnDecline != nil {
								props.OnDecline()
							}
						})

					canAdvance := len(picked) > 0 || customText != ""
					if isMultiStep && stepIdx == len(questions)-1 && !allAnswered {
						canAdvance = false
					}
					primaryText := submitLbl
					if isMultiStep && stepIdx < len(questions)-1 {
						primaryText = design.PickLocale(props.Zh, "下一题", "Next")
					}
					btn := design.ActionButton(primaryText, design.ButtonPrimary, p).
						Label("chat-interaction-submit-" + reqID)
					if !canAdvance {
						btn.AccessDisabled(true).Style(style.Background(p.Hover), style.BorderColor(p.Line), style.TextColor(p.Faint), style.Cursor(style.CursorDefault))
					} else {
						btn.OnClick(onPrimaryAction)
					}
				})
			})

			myui.Dynamic(func() {
				stepIdx := max(0, min(stepSig.Get(), len(questions)-1))
				q := questions[stepIdx]
				picked := pickedFor(stepIdx, q)
				customText := strings.TrimSpace(inputSigFor(stepIdx, q).Get())
				var caption string
				switch {
				case q.Secret:
					caption = design.PickLocale(props.Zh, "答案直传运行时，OAR 事件流与会话轨迹自动记录为 [REDACTED]", "Delivered to runtime; recorded as [REDACTED] in OAR stream & session history")
				case customText != "" && len(picked) > 0 && !q.MultiSelect:
					caption = design.PickLocale(props.Zh, "将提交自定义回答（点击选项可切回选项）", "Will submit custom answer (click an option to switch back)")
				case len(q.Options) > 0:
					caption = design.PickLocale(props.Zh, "1-9 快速选择 · Enter 确认 · Esc 跳过", "1-9 Select · Enter Confirm · Esc Decline")
				default:
					caption = design.PickLocale(props.Zh, "Enter 提交 · Esc 跳过", "Enter Submit · Esc Decline")
				}
				design.Text(caption, design.RoleCaption, p)
			})
		})
}
