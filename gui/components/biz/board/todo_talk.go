package board

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// TodoTalkCardProps configures the backlog refine box: the agent drafting a todo, the
// clarifying questions it asked, and the user's words for the next (re)draft.
type TodoTalkCardProps struct {
	// Drafting is true while an agent is refining; DrafterName names it.
	Drafting    bool
	DrafterName string
	Questions   []protocol.Question
	// Refined is true once the todo has been drafted at least once ("Redraft").
	Refined bool
	Busy    bool
	// CanRefine enables the Draft button (the legacy gate: not busy, not drafting, something to refine).
	CanRefine bool
	// RefineOpen shows Cancel when the user opened the box without questions pending.
	RefineOpen bool
	// Text is the refine buffer; a private one is made when nil.
	Text *myui.Signal[string]

	OnDraft       func(words string)
	OnCancelDraft func()
}

// TodoTalkVisible reports whether the talk card shows at all.
func TodoTalkVisible(backlog bool, p TodoTalkCardProps) bool {
	return backlog && (p.Drafting || len(p.Questions) > 0 || p.RefineOpen)
}

// TodoTalkCard renders the Refining pulse, clarifying questions with option chips, the refine
// input and the Draft / Redraft / Cancel actions.
func TodoTalkCard(p design.Palette, props TodoTalkCardProps) {
	text := props.Text
	if text == nil {
		text = myui.NewSignal("")
	}
	tone := ""
	var title, line string
	switch {
	case props.Drafting:
		tone = "water"
		who := props.DrafterName
		if who == "" {
			who = "An agent"
		}
		title, line = who+" is refining this todo", "It will fill in the title and description, or ask what it needs to know."
	case len(props.Questions) > 0:
		tone = "wheat"
		title, line = fmt.Sprintf("%d question(s) before it can be drafted", len(props.Questions)), "Answer below, then draft again."
	}
	fg, soft, border := saTone(p, tone)
	if tone == "" {
		soft, border = p.Side, p.Line
	}
	draft := func() {
		if props.CanRefine && props.OnDraft != nil {
			props.OnDraft(strings.TrimSpace(text.Peek()))
		}
	}
	pick := func(question, option string) {
		if len(props.Questions) <= 1 {
			text.Set(option)
			return
		}
		text.Set(ComposeAnswerLine(text.Peek(), question, option))
	}
	placeholder := "What should it be?"
	switch {
	case len(props.Questions) > 0:
		placeholder = "Answer the questions…"
	case props.Refined:
		placeholder = "What should change?"
	}
	draftLabel := "Draft"
	if props.Refined {
		draftLabel = "Redraft"
	}

	myui.Column().
		Label("issue-talk-card").
		Style(
			style.Width(style.Percent(100)), style.Padding(12, 16, 12, 16), style.MarginTop(20), style.Gap(8),
			style.Radius(components.DefaultRadii.XL), style.Background(soft), style.BorderWidth(1), style.BorderColor(border),
		).
		Children(func() {
			if tone != "" {
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						if props.Drafting {
							components.Icon("generate", 14, fg).Label("issue-talk-pulse")
						} else {
							components.Icon("info", 14, fg)
						}
						myui.Text(title).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
					})
					myui.Text(line).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11), style.LineHeight(1.5), style.TextColor(p.Muted))
				})
			}
			for _, q := range props.Questions {
				issueQuestion(p, q, props.Busy, pick)
			}
			saTextArea(p, text, "issue-talk", placeholder, 2, draft)
			myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
				btn := components.ActionButton(draftLabel, components.ButtonPrimary, p).Label("issue-draft")
				if props.CanRefine {
					btn.OnClick(draft)
				} else {
					btn.Style(style.Opacity(0.5))
				}
				if props.RefineOpen && len(props.Questions) == 0 {
					components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).Label("issue-draft-cancel").OnClick(func() {
						if props.OnCancelDraft != nil {
							props.OnCancelDraft()
						}
					})
				}
			})
		})
}

// QueuedBannerProps configures the "in queue" note with its Unqueue action.
type QueuedBannerProps struct {
	// AgoText is the elapsed text, e.g. "2m".
	AgoText   string
	Busy      bool
	OnUnqueue func()
}

// QueuedBanner tells the todo is waiting in the start queue and offers to take it back out.
func QueuedBanner(p design.Palette, props QueuedBannerProps) {
	_, soft, border := saTone(p, "water")
	msg := "In the queue"
	if props.AgoText != "" {
		msg = "In the queue for " + props.AgoText
	}
	myui.Column().
		Label("issue-queued-banner").
		Style(
			style.Width(style.Percent(100)), style.Padding(10, 14, 10, 14), style.MarginTop(12), style.Gap(8),
			style.Radius(components.DefaultRadii.LG), style.Background(soft), style.BorderWidth(1), style.BorderColor(border),
		).
		Children(func() {
			myui.Text(msg).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(13), style.TextColor(p.Ink))
			btn := components.ActionButton("Unqueue", components.ButtonSecondary, p).Label("issue-unqueue")
			if props.Busy {
				btn.Style(style.Opacity(0.5))
				return
			}
			btn.OnClick(func() {
				if props.OnUnqueue != nil {
					props.OnUnqueue()
				}
			})
		})
}

// SaveState is the lifecycle of a todo draft save.
type SaveState string

const (
	SaveIdle   SaveState = "idle"
	SaveSaving SaveState = "saving"
	SaveSaved  SaveState = "saved"
)

// TodoSaveBarProps configures the Save button and the Saving / Saved indicator.
type TodoSaveBarProps struct {
	Edited  bool
	CanSave bool
	State   SaveState
	OnSave  func()
}

// TodoSaveBar renders the unsaved dot, Save button and the transient Saving… / Saved indicator.
// It renders nothing when there is nothing to save and no save in flight.
func TodoSaveBar(p design.Palette, props TodoSaveBarProps) {
	if !props.Edited && (props.State == "" || props.State == SaveIdle) {
		return
	}
	myui.Row().Label("issue-save-bar").Style(style.MinHeight(28), style.Gap(8), style.Align(style.Center)).Children(func() {
		if props.Edited {
			components.StatusDot(6, p.Wheat).Label("issue-unsaved-dot")
			btn := components.ActionButton(locales.CommonSave(), components.ButtonPrimary, p).Label("issue-save")
			if props.CanSave {
				btn.OnClick(func() {
					if props.OnSave != nil {
						props.OnSave()
					}
				})
			} else {
				btn.Style(style.Opacity(0.5))
			}
		}
		switch {
		case props.State == SaveSaving:
			myui.Row().Label("issue-save-status").Style(style.Gap(4), style.Align(style.Center)).Children(func() {
				components.Icon("wait", 12, p.Muted)
				myui.Text("Saving…").Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
			})
		case props.State == SaveSaved && !props.Edited:
			myui.Row().Label("issue-save-status").Style(style.Gap(4), style.Align(style.Center)).Children(func() {
				components.Icon("check", 12, p.Leaf)
				myui.Text("Saved").Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Leaf))
			})
		}
	})
}

// TodoTriageActionsProps configures the backlog triage action row.
type TodoTriageActionsProps struct {
	Backlog bool
	// Startable enables Mark Ready.
	Startable bool
	Busy      bool
	Drafting  bool
	// TalkVisible hides the Draft/Polish toggle while the talk card is open.
	TalkVisible bool
	// Refined (or having a description) reads "Polish" instead of "Draft".
	Polish bool

	OnMarkReady func()
	OnOpenDraft func()
}

// TodoTriageActions renders Mark Ready and the Draft/Polish toggle of a backlog todo.
func TodoTriageActions(p design.Palette, props TodoTriageActionsProps) {
	if !props.Backlog {
		return
	}
	myui.Row().Label("todo-triage-actions").Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
		ready := components.ActionButton("Mark ready", components.ButtonSecondary, p).Label("todo-mark-ready")
		if props.Startable {
			ready.OnClick(func() {
				if props.OnMarkReady != nil {
					props.OnMarkReady()
				}
			})
		} else {
			ready.Style(style.Opacity(0.5))
		}
		if props.TalkVisible {
			return
		}
		label := "Draft"
		if props.Polish {
			label = "Polish"
		}
		toggle := components.ActionButton(label, components.ButtonGhost, p).Label("issue-draft-toggle")
		if props.Busy || props.Drafting {
			toggle.Style(style.Opacity(0.5))
			return
		}
		toggle.OnClick(func() {
			if props.OnOpenDraft != nil {
				props.OnOpenDraft()
			}
		})
	})
}
