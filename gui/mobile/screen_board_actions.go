package mobile

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/device"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

type actionDraft struct {
	more, busy *myui.Signal[bool]
	selected   *myui.Signal[protocol.IssueAct]
	text       *myui.Signal[string]
}

func (sc *boardScreen) draft(id string) *actionDraft {
	d := sc.drafts[id]
	if d == nil {
		d = &actionDraft{
			more:     myui.NewSignal(false),
			busy:     myui.NewSignal(false),
			selected: myui.NewSignal[protocol.IssueAct](""),
			text:     myui.NewSignal(""),
		}
		sc.drafts[id] = d
	}
	return d
}

func needsText(a protocol.IssueAction) bool {
	return a.Does == protocol.IssueActionDoesSay || a.Act == protocol.IssueActReject || (a.Words != nil && *a.Words == protocol.ActWordsRequired)
}

func (sc *boardScreen) renderIssueActions(app *App, iss protocol.Issue, p design.Palette) {
	d := sc.draft(iss.Id)
	myui.Show(d.busy, func() {
		design.Text(locales.BoardSubmitting(), design.RoleMuted, p, style.PaddingY(4))
	})
	for _, q := range iss.Questions {
		design.Text(q.Question, design.RoleBody, p)
		for _, option := range q.Options {
			if bizboard.StageHasAct(iss.Stage, protocol.IssueActAnswer) {
				ActionButton(option, design.ButtonSecondary, p).Disabled(d.busy).OnClick(func() {
					d.selected.Set(protocol.IssueActAnswer)
					d.text.Set(option)
				})
			}
		}
	}
	if len(iss.Stage.Acts) == 0 {
		return
	}
	lead := iss.Stage.Acts[0].Act
	if iss.Stage.Lead != nil && bizboard.StageHasAct(iss.Stage, *iss.Stage.Lead) {
		lead = *iss.Stage.Lead
	}
	actionButton := func(act protocol.IssueAction, tone design.ButtonVariant) {
		ActionButton(bizboard.ActLabel(iss.Stage, act.Act), tone, p).Key("mobile-act-" + string(act.Act)).Disabled(d.busy).OnClick(func() {
			d.more.Set(false)
			if needsText(act) || act.Act == protocol.IssueActClose {
				d.selected.Set(act.Act)
				return
			}
			d.submit(app, iss, act.Act, "")
		})
	}
	myui.DynamicOn(d.selected.Get, func(selected protocol.IssueAct) {
		for _, act := range iss.Stage.Acts {
			if selected != act.Act {
				continue
			}
			label := bizboard.ActLabel(iss.Stage, act.Act)
			if needsText(act) {
				placeholder := locales.MobileEnterMessage()
				if act.Act == protocol.IssueActReject {
					placeholder = locales.BoardReviewComment()
				}
				TextField(d.text, placeholder, p).Key("mobile-action-draft").Disabled(d.busy)
			} else {
				label = locales.MobileConfirmClose()
				design.Text(iss.Title, design.RoleBody, p)
			}
			myui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
				ActionButton(label, design.ButtonPrimary, p).Disabled(func() bool {
					return d.busy.Get() || needsText(act) && strings.TrimSpace(d.text.Get()) == ""
				}).OnClick(func() {
					words := ""
					if needsText(act) {
						words = d.text.Peek()
					}
					d.submit(app, iss, act.Act, words)
				})
				ActionButton(locales.CommonCancel(), design.ButtonSecondary, p).Disabled(d.busy).OnClick(func() { d.selected.Set("") })
			})
			return
		}
		myui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
			for _, act := range iss.Stage.Acts {
				if act.Act == lead {
					actionButton(act, design.ButtonPrimary)
				} else if act.Act == protocol.IssueActStop || act.Act == protocol.IssueActReject {
					actionButton(act, design.ButtonSecondary)
				}
			}
			secondary := func(act protocol.IssueAction) bool {
				return act.Act != lead && act.Act != protocol.IssueActReject && act.Act != protocol.IssueActStop
			}
			if slices.ContainsFunc(iss.Stage.Acts, secondary) {
				ActionButton(locales.RailMore(), design.ButtonGhost, p).Disabled(d.busy).OnClick(func() { d.more.Set(true) })
				BottomSheet(d.more, locales.RailMore(), nil, p, func() {
					design.ScrollContainer(p, func() {
						myui.Column().Style(style.Padding(12), style.Gap(8)).Children(func() {
							design.Text(iss.Title, design.RoleHeading, p)
							for _, extra := range iss.Stage.Acts {
								if secondary(extra) {
									actionButton(extra, design.ButtonSecondary)
								}
							}
						})
					}).TrackScroll(app.ScrollState("mobile:board:acts:" + string(iss.Id)))
				})
			}
		})
	})
}

// A gesture may outlive the slice from which it was rendered.
func currentAction(app *App, iss protocol.Issue, act protocol.IssueAct) (protocol.IssueAction, bool) {
	if app != nil && app.Store != nil && app.Store.Board != nil && app.ActiveIssueID() == iss.Id {
		for _, current := range app.Store.Board.Peek().Issues {
			if current.Id != iss.Id || current.Status != iss.Status || current.Stage.State != iss.Stage.State {
				continue
			}
			for _, a := range current.Stage.Acts {
				if a.Act == act {
					return a, true
				}
			}
		}
	}
	return protocol.IssueAction{}, false
}

func (d *actionDraft) submit(app *App, iss protocol.Issue, act protocol.IssueAct, text string) {
	if d.busy.Peek() {
		return
	}
	a, ok := currentAction(app, iss, act)
	text = strings.TrimSpace(text)
	if !ok {
		app.NotifyError(locales.MobileTargetUnavailable(), nil)
		return
	}
	if needsText(a) && text == "" {
		app.NotifyInfo(locales.MobileEnterMessage(), "")
		return
	}
	d.busy.Set(true)
	var sessions []protocol.SessionView
	if app != nil && app.Store != nil && app.Store.Sessions != nil {
		sessions = slices.Clone(app.Store.Sessions.Peek().Sessions)
	}
	_ = app.Tasks().Go("mobile-issue-action", func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		err := runAction(ctx, app.Bridge, sessions, iss, a, text)
		//ward:allow off-thread-signal dispatched onto UI loop via UpdateOnMain
		app.UpdateOnMain(func() {
			d.busy.Set(false)
			if err != nil {
				switch {
				case errors.Is(err, context.DeadlineExceeded), errors.Is(err, errUnknown):
					app.NotifyError(locales.BoardResultUnknown(), nil)
				case iss.Stage.State == protocol.IssueStageKindReviewing && (act == protocol.IssueActReject || act == protocol.IssueActComplete || act == protocol.IssueActAcknowledge):
					app.NotifyError(locales.BoardReviewFailed(), nil)
				default:
					app.NotifyError(locales.MobileActionFailed(), nil)
				}
				return
			}
			if strings.TrimSpace(d.text.Peek()) == text {
				d.text.Set("")
			}
			d.selected.Set("")
			if a.Does == protocol.IssueActionDoesSay {
				app.NotifyInfo(locales.MobileMessageSent(), "")
			}
			if app.ActiveIssueID() == iss.Id {
				device.HapticSuccess()
			}
		})
	})
}

var errUnknown = errors.New("unconfirmed issue result")

func runAction(ctx context.Context, b *bridge.Bridge, sessions []protocol.SessionView, iss protocol.Issue, a protocol.IssueAction, words string) error {
	if !bizboard.StageHasAct(iss.Stage, a.Act) {
		return errUnknown
	}
	if iss.Stage.State == protocol.IssueStageKindReviewing && (a.Act == protocol.IssueActComplete || a.Act == protocol.IssueActAcknowledge || a.Act == protocol.IssueActReject) {
		req := protocol.IssueReviewInput{Id: iss.Id, Pass: a.Act != protocol.IssueActReject}
		if !req.Pass {
			req.Findings = &[]string{words}
		}
		result, err := b.Call(ctx, protocol.OpIssueReview, req)
		if err != nil {
			return err
		}
		if !bizboard.ReviewConfirmed(req, result) {
			return errUnknown
		}
		return nil
	}
	key := kitcore.PrefixedID("mobile")
	if a.Does == protocol.IssueActionDoesMove && a.Status != nil {
		req := protocol.IssueStatusUpdateInput{Id: iss.Id, Status: *a.Status, RequestKey: &key}
		if words != "" {
			req.Text = &words
		}
		result, err := b.Call(ctx, protocol.OpIssueStatusUpdate, req)
		if err != nil {
			return err
		}
		if result.Id != iss.Id {
			return errUnknown
		}
		return nil
	}
	var sid string
	for _, session := range sessions {
		id, _ := session.IssueId()
		if (id == iss.Id || session.Issue != nil && *session.Issue == iss.Id) && session.Phase.Tag == protocol.PhaseKindWorking {
			if sid != "" {
				return errors.New("ambiguous issue session")
			}
			sid = string(session.Id)
		}
	}
	var err error
	switch {
	case a.Does == protocol.IssueActionDoesStop && sid != "":
		err = b.CallVoid(ctx, protocol.OpSessionStop, protocol.SessionStopInput{Id: sid})
	case a.Does == protocol.IssueActionDoesSay && sid != "" && a.Act == protocol.IssueActAnswer:
		err = b.CallVoid(ctx, protocol.OpSessionRespondInteraction, protocol.SessionRespondInteractionInput{
			Id:        sid,
			RequestId: "ask",
			Answers:   map[string]protocol.SessionQuestionItemAnswer{"q1": {Text: words}},
		})
	case a.Does == protocol.IssueActionDoesSay && sid != "":
		_, err = b.Call(ctx, protocol.OpSessionSend, protocol.SessionSendInput{Id: sid, Text: words})
	case a.Does == protocol.IssueActionDoesSay && a.Act == protocol.IssueActTell:
		_, err = b.Call(ctx, protocol.OpIssueCommentCreate, protocol.IssueCommentCreateInput{Id: iss.Id, Text: words, SendKey: &key})
	default:
		return errors.New("unavailable issue action")
	}
	return err
}
