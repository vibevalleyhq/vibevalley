package board

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/locales"
)

// saQuietAfterMs is how long a working session must be silent to read as quiet.
const saQuietAfterMs int64 = 3 * 60_000

// saTone resolves a semantic tone word ("water" | "wheat" | "berry" | "leaf" | other) to
// foreground, soft fill and border colours.
func saTone(p design.Palette, tone string) (fg, soft, border style.Color) {
	switch tone {
	case "water":
		return p.Water, p.InfoSoft, p.Water.Alpha(0.35)
	case "wheat":
		return p.Wheat, p.WarnSoft, p.Wheat.Alpha(0.4)
	case "berry":
		return p.Berry, p.BadSoft, p.Berry.Alpha(0.3)
	case "leaf":
		return p.Leaf, p.OkSoft, p.Leaf.Alpha(0.35)
	default:
		return p.Muted, p.Side, p.Line
	}
}

// saTook formats a duration as "12s", "4m" or "1h 5m".
func saTook(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	s := ms / 1000
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm", s/60)
	default:
		return fmt.Sprintf("%dh %dm", s/3600, (s%3600)/60)
	}
}

// ActLabel is the localized button label of an act.
func ActLabel(stage protocol.IssueStage, act protocol.IssueAct) string {
	if stage.State == protocol.IssueStageKindReviewing {
		switch act {
		case protocol.IssueActComplete, protocol.IssueActAcknowledge:
			return locales.BoardAccept()
		case protocol.IssueActReject:
			return locales.BoardRequestChanges()
		}
	}
	switch act {
	case protocol.IssueActStart:
		return locales.SharedActStart()
	case protocol.IssueActAnswer:
		return locales.SharedActAnswer()
	case protocol.IssueActReject:
		return locales.SharedActReject()
	case protocol.IssueActComplete:
		return locales.SharedActComplete()
	case protocol.IssueActAcknowledge:
		return locales.SharedActAcknowledge()
	case protocol.IssueActResolve:
		return locales.SharedActResolve()
	case protocol.IssueActResume:
		return locales.SharedActResume()
	case protocol.IssueActCure:
		return locales.SharedActCure()
	case protocol.IssueActTell:
		return locales.SharedActTell()
	case protocol.IssueActStop:
		return locales.SharedActStop()
	case protocol.IssueActClose:
		return locales.SharedActClose()
	case protocol.IssueActReopen:
		return locales.SharedActReopen()
	default:
		return string(act)
	}
}

// StageHasAct reports whether the stage offers act.
func StageHasAct(stage protocol.IssueStage, act protocol.IssueAct) bool {
	for _, a := range stage.Acts {
		if a.Act == act {
			return true
		}
	}
	return false
}

// LiveHeroInput is the raw state LiveHeroOf derives the hero banner from.
type LiveHeroInput struct {
	NowMs          int64
	Open           bool
	Working        bool
	SinceMs        int64 // when the working phase began
	QuietSinceMs   int64 // 0 when the session is not silent
	Doing          string
	AgentName      string
	MergedPRNumber int64
	MergedPRURL    string
	SessionID      string
}

// LiveHero is the derived hero banner model.
type LiveHero struct {
	Tone      string
	Pulse     bool
	Quiet     bool
	Title     string
	Sub       string
	SessionID string
}

// LiveHeroOf derives the live hero: a merged PR, a working session (water, pulsing) or one
// quiet for three minutes or more (wheat, still). Nil when there is nothing live to show.
func LiveHeroOf(in LiveHeroInput) *LiveHero {
	if !in.Open {
		return nil
	}
	if in.MergedPRNumber > 0 {
		return &LiveHero{Tone: "leaf", Title: fmt.Sprintf("PR #%d · merged", in.MergedPRNumber), Sub: in.MergedPRURL, SessionID: in.SessionID}
	}
	if !in.Working {
		return nil
	}
	step := in.Doing
	if step == "" {
		step = "Working"
	}
	var quietMs int64
	if in.QuietSinceMs > 0 {
		quietMs = in.NowMs - in.QuietSinceMs
	}
	quiet := quietMs >= saQuietAfterMs
	hero := &LiveHero{Tone: "water", Pulse: true, Title: step, SessionID: in.SessionID}
	if quiet {
		hero.Tone, hero.Pulse, hero.Quiet = "wheat", false, true
		hero.Title = fmt.Sprintf("Quiet for %s · %s", saTook(quietMs), step)
	}
	took := saTook(in.NowMs - in.SinceMs)
	hero.Sub = took
	if in.AgentName != "" {
		hero.Sub = in.AgentName + " · " + took
	}
	return hero
}

// LiveHeroBannerProps configures the live hero banner.
type LiveHeroBannerProps struct {
	Hero  LiveHero
	Stage protocol.IssueStage
	// TellOpen highlights the Tell button while the tell box is open.
	TellOpen    bool
	ActDisabled func(act protocol.IssueAct) bool

	OnTell           func()
	OnStop           func()
	OnComplete       func()
	OnOpenTrajectory func(sessionID string)
}

// LiveHeroBanner renders the tinted live status strip with a pulse dot and the Tell, Stop,
// Open Trajectory and Complete actions the stage allows.
func LiveHeroBanner(p design.Palette, props LiveHeroBannerProps) {
	h := props.Hero
	fg, soft, border := saTone(p, h.Tone)
	disabled := func(a protocol.IssueAct) bool { return props.ActDisabled != nil && props.ActDisabled(a) }
	fire := func(fn func(), a protocol.IssueAct) func() {
		return func() {
			if fn != nil && !disabled(a) {
				fn()
			}
		}
	}
	myui.Row().
		Label("issue-live-hero").
		Style(
			style.Width(style.Percent(100)), style.Wrap(true), style.Padding(12, 16, 12, 16), style.Gap(12), style.MarginBottom(20),
			style.Align(style.Center), style.Justify(style.SpaceBetween),
			style.Radius(design.DefaultRadii.XL), style.Background(soft), style.BorderWidth(1), style.BorderColor(border),
		).
		Children(func() {
			myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(10), style.Align(style.Center)).Children(func() {
				dotLabel := "issue-live-hero-dot"
				if h.Pulse {
					dotLabel = "issue-live-hero-pulse"
				}
				design.StatusDot(8, fg).Label(dotLabel)
				myui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					myui.Text(h.Title).Style(design.FontSans(), style.FontSize(13), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Ink), style.SingleLine(true))
					if h.Sub != "" {
						myui.Text(h.Sub).Style(design.FontSans(), style.FontSize(11), style.TextColor(p.Muted), style.SingleLine(true))
					}
				})
			})
			myui.Row().Style(style.NoShrink(true), style.Gap(8), style.Align(style.Center)).Children(func() {
				if props.OnTell != nil && StageHasAct(props.Stage, protocol.IssueActTell) {
					variant := design.ButtonSecondary
					if props.TellOpen {
						variant = design.ButtonGhost
					}
					design.ActionButton(locales.SharedActTell(), variant, p).Label("issue-hero-tell").OnClick(fire(props.OnTell, protocol.IssueActTell))
				}
				if props.OnStop != nil && StageHasAct(props.Stage, protocol.IssueActStop) {
					design.ActionButton(locales.SharedActStop(), design.ButtonDanger, p).Label("issue-hero-stop").OnClick(fire(props.OnStop, protocol.IssueActStop))
				}
				if h.SessionID != "" && props.OnOpenTrajectory != nil {
					sid := h.SessionID
					design.ActionButton(locales.ProjectsOpenTrajectory(), design.ButtonSecondary, p).Label("issue-hero-trajectory").OnClick(func() {
						if props.OnOpenTrajectory != nil {
							props.OnOpenTrajectory(sid)
						}
					})
				}
				if props.OnComplete != nil && StageHasAct(props.Stage, protocol.IssueActComplete) {
					design.ActionButton(locales.SharedActComplete(), design.ButtonPrimary, p).Label("issue-hero-complete").OnClick(fire(props.OnComplete, protocol.IssueActComplete))
				}
			})
		})
}

// ComposeAnswerLine appends "question: option" to an in-progress multi-question reply.
func ComposeAnswerLine(current, question, option string) string {
	line := question + ": " + option
	cur := strings.TrimSpace(current)
	if cur == "" {
		return line
	}
	return cur + "\n" + line
}

// saTextArea is the shared multiline reply box with Return-to-submit.
func saTextArea(p design.Palette, value *myui.Signal[string], testID, placeholder string, lines int, submit func()) {
	inp := design.HeadlessTextArea(value)
	inp.Lines(lines, lines+4)
	inp.Placeholder(placeholder)
	if submit != nil {
		inp.OnSubmit(func() {
			if !inp.Composing() {
				submit()
			}
		})
	}
	inp.Key(testID).Label(placeholder).Style(
		style.Width(style.Percent(100)), style.Padding(8, 10, 8, 10),
		design.FontSans(), style.FontSize(13), style.TextColor(p.Ink),
		style.Radius(design.DefaultRadii.MD), style.Background(p.Page),
		style.BorderWidth(1), style.BorderColor(p.Line),
		style.FocusVisible(style.BorderColor(p.Focus)),
	)
}

// IssueAskCardProps configures the "yours" card: what the stage asks of the user.
type IssueAskCardProps struct {
	RenderEvidence func()
	Stage          protocol.IssueStage
	Tone           string // "leaf" | "berry" | "wheat" | "water" | other
	Head           string
	Line           string
	SessionID      string
	Questions      []protocol.Question
	Busy           bool
	// Box is the open free-text box: "" | "tell" | "reject".
	Box string
	// Text is the reply buffer; a private one is made when nil.
	Text        *myui.Signal[string]
	ActDisabled func(act protocol.IssueAct) bool

	OnAct            func(act protocol.IssueAct)
	OnSay            func(act protocol.IssueAct, words string)
	OnAnswerOption   func(option string)
	OnCancelReview   func()
	OnOpenTrajectory func(sessionID string)
}

func askIconOf(tone string) string {
	switch tone {
	case "leaf":
		return "check"
	case "berry", "wheat":
		return "warn"
	default:
		return "info"
	}
}

// OtherActs lists the stage acts other than the lead, close and stop.
func OtherActs(stage protocol.IssueStage) []protocol.IssueAct {
	var out []protocol.IssueAct
	for _, a := range stage.Acts {
		if a.Act == protocol.IssueActClose || a.Act == protocol.IssueActStop {
			continue
		}
		if stage.Lead != nil && *stage.Lead == a.Act {
			continue
		}
		out = append(out, a.Act)
	}
	return out
}

// IssueAskCard renders the state head and prompt line, option chips for each question, a
// multiline reply input, and the dynamic lead / other act buttons of the stage.
func IssueAskCard(p design.Palette, props IssueAskCardProps) {
	fg, soft, border := saTone(p, props.Tone)
	text := props.Text
	if text == nil {
		text = myui.NewSignal("")
	}
	state := props.Stage.State
	asking := state == protocol.IssueStageKindAsking
	showBox := asking || state == protocol.IssueStageKindCanceled || props.Box != ""
	disabled := func(a protocol.IssueAct) bool {
		return props.Busy || (props.ActDisabled != nil && props.ActDisabled(a))
	}

	say := func() {
		act := protocol.IssueActAnswer
		switch {
		case props.Box == "tell":
			act = protocol.IssueActTell
		case props.Box == "reject":
			act = protocol.IssueActReject
		case state == protocol.IssueStageKindCanceled:
			act = protocol.IssueActReopen
		}
		if props.OnSay != nil {
			props.OnSay(act, strings.TrimSpace(text.Peek()))
		}
	}
	pick := func(question, option string) {
		if len(props.Questions) <= 1 {
			if props.OnAnswerOption != nil {
				props.OnAnswerOption(option)
				text.Set("")
			}
			return
		}
		text.Set(ComposeAnswerLine(text.Peek(), question, option))
	}
	actButton := func(act protocol.IssueAct, lead bool) {
		variant := design.ButtonSecondary
		switch {
		case lead:
			variant = design.ButtonPrimary
		case act == protocol.IssueActReject || act == protocol.IssueActClose:
			variant = design.ButtonDanger
		}
		label := ActLabel(props.Stage, act)
		btn := design.ActionButton(label, variant, p).Key("act-" + string(act)).Label(label)
		if disabled(act) {
			btn.Disabled(true)
			return
		}
		btn.OnClick(func() {
			if props.OnAct != nil {
				props.OnAct(act)
			}
		})
	}

	myui.Column().
		Label("issue-ask").
		Style(
			style.Width(style.Percent(100)), style.Padding(14, 16, 14, 16), style.MarginBottom(24), style.Gap(6),
			style.Radius(design.DefaultRadii.XL), style.Background(soft), style.BorderWidth(1), style.BorderColor(border),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center)).Children(func() {
				design.Icon(askIconOf(props.Tone), 15, fg)
				myui.Text(props.Head).Style(style.Grow(1), style.MinWidth(0), design.FontSans(), style.FontSize(13), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Ink))
				if props.SessionID != "" {
					sid := props.SessionID
					design.ActionButton(locales.ProjectsOpenTrajectory(), design.ButtonSecondary, p).Label("issue-ask-trajectory").OnClick(func() {
						if props.OnOpenTrajectory != nil {
							props.OnOpenTrajectory(sid)
						}
					})
				}
			})
			if props.Line != "" {
				myui.Text(props.Line).Label("issue-ask-line").Style(style.Width(style.Percent(100)), design.FontSans(), style.FontSize(13), style.LineHeight(1.5), style.TextColor(p.Ink), style.MaxLines(4))
			}
			if props.RenderEvidence != nil {
				props.RenderEvidence()
			}
			if asking {
				for _, q := range props.Questions {
					issueQuestion(p, q, props.Busy, pick)
				}
			}
			if showBox {
				placeholder, label, rows := locales.MobileEnterMessage(), "issue-words", 2
				switch {
				case props.Box == "reject":
					placeholder, rows = locales.BoardReviewComment(), 3
				case state == protocol.IssueStageKindCanceled:
					placeholder = locales.BoardReviewComment()
				}
				submit := say
				if props.Box == "reject" || state == protocol.IssueStageKindCanceled {
					submit = nil // Return keeps the line break for findings and reopen words
				}
				saTextArea(p, text, label, placeholder, rows, submit)
			}
			if props.Box == "reject" && AllowsReview(props.Stage, false) {
				myui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
					design.ActionButton(locales.BoardRequestChanges(), design.ButtonPrimary, p).Disabled(func() bool { return props.Busy || strings.TrimSpace(text.Get()) == "" }).OnClick(say)
					if props.OnCancelReview != nil {
						design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).Disabled(props.Busy).OnClick(props.OnCancelReview)
					}
				})
				return
			}
			others := OtherActs(props.Stage)
			if props.Stage.Lead != nil || len(others) > 0 {
				myui.Row().
					Label("issue-ask-acts").
					Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(8), style.Align(style.Center), style.MarginTop(8), style.PaddingTop(12), style.BorderWidth(1, 0, 0, 0), style.BorderColor(border)).
					Children(func() {
						if props.Stage.Lead != nil {
							actButton(*props.Stage.Lead, true)
						}
						for _, a := range others {
							actButton(a, false)
						}
					})
			}
		})
}

// issueQuestion renders one agent question with one-click option chips.
func issueQuestion(p design.Palette, q protocol.Question, busy bool, pick func(question, option string)) {
	myui.Column().Label("issue-question").Style(style.Width(style.Percent(100)), style.Gap(6), style.MarginTop(8)).Children(func() {
		myui.Text(q.Question).Style(design.FontSans(), style.FontSize(13), style.TextColor(p.Ink))
		if len(q.Options) == 0 {
			return
		}
		myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6)).Children(func() {
			for _, o := range q.Options {
				opt := o
				btn := design.ActionButton(opt, design.ButtonSecondary, p).Label("answer-option-" + opt)
				if busy {
					btn.Disabled(true)
					continue
				}
				btn.OnClick(func() { pick(q.Question, opt) })
			}
		})
	})
}

// PendingWord is something the user said that the frame does not show yet.
type PendingWord struct {
	Key    string
	Text   string
	Failed bool
	Reason string
}

// PendingMove is a status move the frame does not show yet.
type PendingMove struct {
	Key    string
	Moving bool
	Reason string
}

// PendingActsProps configures the optimistic "what you did that is not shown yet" lines.
type PendingActsProps struct {
	Move  *PendingMove
	Words []PendingWord

	OnSayAgain    func(key string)
	OnTakeBack    func(key string)
	OnRetryMove   func(key string)
	OnPutBackMove func(key string)
}

// PendingActs renders a pending/failed move line and pending/failed words, with Retry / Put
// back for moves and Say again / Take back for words.
func PendingActs(p design.Palette, props PendingActsProps) {
	if props.Move == nil && len(props.Words) == 0 {
		return
	}
	row := func(testID string, failed bool, body, trailing func()) {
		bg, border := p.Side, p.Line
		if failed {
			bg, border = p.BadSoft, p.Berry.Alpha(0.25)
		}
		myui.Row().
			Label(testID).
			Style(
				style.Width(style.Percent(100)), style.MinWidth(0), style.Padding(8, 12, 8, 12), style.Gap(8), style.Align(style.Center),
				style.Radius(design.DefaultRadii.LG), style.Background(bg), style.BorderWidth(1), style.BorderColor(border),
			).
			Children(func() {
				if failed {
					design.Icon("cross", 14, p.Berry)
				} else {
					design.Icon("wait", 14, p.Muted)
				}
				body()
				trailing()
			})
	}
	iconBtn := func(icon, tip, testID string, fn func()) {
		design.IconButton(icon, tip, false, p).Label(testID).OnClick(func() {
			if fn != nil {
				fn()
			}
		})
	}
	myui.Column().Label("issue-pending-acts").Style(style.Width(style.Percent(100)), style.Gap(8), style.MarginBottom(16)).Children(func() {
		if m := props.Move; m != nil {
			failed := !m.Moving
			msg := "Moving…"
			if failed {
				msg = m.Reason
				if msg == "" {
					msg = "The move did not go through"
				}
			}
			row("issue-move", failed, func() {
				fg := p.Muted
				if failed {
					fg = p.Berry
				}
				myui.Text(msg).Style(style.Grow(1), style.MinWidth(0), design.FontSans(), style.FontSize(13), style.TextColor(fg), style.SingleLine(true))
			}, func() {
				if !failed {
					return
				}
				iconBtn("retry", "Retry", "move-retry", func() {
					if props.OnRetryMove != nil {
						props.OnRetryMove(m.Key)
					}
				})
				iconBtn("undo", "Put back", "move-put-back", func() {
					if props.OnPutBackMove != nil {
						props.OnPutBackMove(m.Key)
					}
				})
			})
		}
		for _, w := range props.Words {
			word := w
			row("issue-said", word.Failed, func() {
				myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					myui.Text(word.Text).Style(design.FontSans(), style.FontSize(13), style.TextColor(p.Ink), style.MaxLines(3))
					if word.Failed {
						reason := word.Reason
						if reason == "" {
							reason = "Not said"
						}
						myui.Text(reason).Style(design.FontSans(), style.FontSize(11), style.TextColor(p.Berry))
					}
				})
			}, func() {
				if !word.Failed {
					myui.Text("Sending…").Style(design.FontSans(), style.FontSize(11), style.TextColor(p.Muted))
					return
				}
				iconBtn("retry", "Say again", "said-retry", func() {
					if props.OnSayAgain != nil {
						props.OnSayAgain(word.Key)
					}
				})
				iconBtn("undo", "Take back", "said-take-back", func() {
					if props.OnTakeBack != nil {
						props.OnTakeBack(word.Key)
					}
				})
			})
		}
	})
}
