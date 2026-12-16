package board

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
	"vibevalley.dev/vibevalley/gui/shell/mobile"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

type actionDraft struct {
	more, busy   *myui.Signal[bool]
	selected     *myui.Signal[protocol.IssueAct]
	text, notice *myui.Signal[string]
}

func (sc *Screen) draft(id string) *actionDraft {
	d := sc.drafts[id]
	if d == nil {
		d = &actionDraft{more: myui.NewSignal(false), busy: myui.NewSignal(false), selected: myui.NewSignal[protocol.IssueAct](""), text: myui.NewSignal(""), notice: myui.NewSignal("")}
		sc.drafts[id] = d
	}
	return d
}

func needsText(a protocol.IssueAction) bool {
	return a.Does == protocol.IssueActionDoesSay || a.Act == protocol.IssueActReject || (a.Words != nil && *a.Words == protocol.ActWordsRequired)
}

func (sc *Screen) renderIssueActions(s *shell.Shell, iss protocol.Issue, p design.Palette) {
	d := sc.draft(iss.Id)
	shell.Notice(d.notice, p)
	for _, q := range iss.Questions {
		design.Text(q.Question, design.RoleBody, p)
		for _, option := range q.Options {
			if bizboard.StageHasAct(iss.Stage, protocol.IssueActAnswer) {
				shell.ActionButton(option, design.ButtonSecondary, p).Disabled(d.busy).OnClick(func() { d.selected.Set(protocol.IssueActAnswer); d.text.Set(option) })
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
	actionButton := func(a protocol.IssueAction, tone design.ButtonVariant) {
		shell.ActionButton(bizboard.ActLabel(iss.Stage, a.Act), tone, p).Key("mobile-act-" + string(a.Act)).Disabled(d.busy).OnClick(func() {
			d.more.Set(false)
			if needsText(a) || a.Act == protocol.IssueActClose {
				d.selected.Set(a.Act)
				return
			}
			d.submit(s, iss, a.Act, "")
		})
	}
	myui.DynamicOn(d.selected.Get, func(selected protocol.IssueAct) {
		for _, a := range iss.Stage.Acts {
			if selected != a.Act {
				continue
			}
			label := bizboard.ActLabel(iss.Stage, a.Act)
			if needsText(a) {
				placeholder := locales.MobileEnterMessage()
				if a.Act == protocol.IssueActReject {
					placeholder = locales.BoardReviewComment()
				}
				shell.TextField(d.text, placeholder, p).Key("mobile-action-draft").Disabled(d.busy)
			} else {
				label = locales.MobileConfirmClose()
				design.Text(iss.Title, design.RoleBody, p)
			}
			myui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
				shell.ActionButton(label, design.ButtonPrimary, p).Disabled(func() bool { return d.busy.Get() || needsText(a) && strings.TrimSpace(d.text.Get()) == "" }).OnClick(func() {
					words := ""
					if needsText(a) {
						words = d.text.Peek()
					}
					d.submit(s, iss, a.Act, words)
				})
				shell.ActionButton(locales.CommonCancel(), design.ButtonSecondary, p).Disabled(d.busy).OnClick(func() { d.selected.Set("") })
			})
			return
		}
		myui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
			for _, a := range iss.Stage.Acts {
				if a.Act == lead {
					actionButton(a, design.ButtonPrimary)
				} else if a.Act == protocol.IssueActStop || a.Act == protocol.IssueActReject {
					actionButton(a, design.ButtonSecondary)
				}
			}
			secondary := func(a protocol.IssueAction) bool {
				return a.Act != lead && a.Act != protocol.IssueActReject && a.Act != protocol.IssueActStop
			}
			if slices.ContainsFunc(iss.Stage.Acts, secondary) {
				shell.ActionButton(locales.RailMore(), design.ButtonGhost, p).Disabled(d.busy).OnClick(func() { d.more.Set(true) })
				shell.BottomSheet(d.more, locales.RailMore(), nil, p, func() {
					design.ScrollContainer(p, func() {
						myui.Column().Style(style.Padding(12), style.Gap(8)).Children(func() {
							design.Text(iss.Title, design.RoleHeading, p)
							for _, extra := range iss.Stage.Acts {
								if secondary(extra) {
									actionButton(extra, design.ButtonSecondary)
								}
							}
						})
					}).TrackScroll(s.ScrollState("mobile:board:acts:" + string(iss.Id)))
				})
			}
		})
	})
}

// A gesture may outlive the slice from which it was rendered.
func currentAction(s *shell.Shell, iss protocol.Issue, act protocol.IssueAct) (protocol.IssueAction, bool) {
	if b := s.Store.Bridge.Board(); b != nil && s.SelectedIssueID.Peek() == iss.Id {
		for _, current := range b.Issues {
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

func (d *actionDraft) submit(s *shell.Shell, iss protocol.Issue, act protocol.IssueAct, text string) {
	if d.busy.Peek() {
		return
	}
	a, ok := currentAction(s, iss, act)
	text = strings.TrimSpace(text)
	if !ok {
		d.notice.Set(locales.MobileTargetUnavailable())
		return
	}
	if needsText(a) && text == "" {
		d.notice.Set(locales.MobileEnterMessage())
		return
	}
	d.busy.Set(true)
	d.notice.Set(locales.BoardSubmitting())
	_ = s.Tasks.Go("mobile-issue-action", func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		err := runAction(ctx, s.Store.Bridge, iss, a, text)
		//ward:allow off-thread-signal dispatched onto UI loop via Store.DispatchUI
		s.Store.DispatchUI(func() {
			d.busy.Set(false)
			if err != nil {
				switch {
				case errors.Is(err, context.DeadlineExceeded), errors.Is(err, errUnknown):
					d.notice.Set(locales.BoardResultUnknown())
				case iss.Stage.State == protocol.IssueStageKindReviewing && (act == protocol.IssueActReject || act == protocol.IssueActComplete || act == protocol.IssueActAcknowledge):
					d.notice.Set(locales.BoardReviewFailed())
				default:
					d.notice.Set(locales.MobileActionFailed())
				}
				return
			}
			if strings.TrimSpace(d.text.Peek()) == text {
				d.text.Set("")
			}
			d.selected.Set("")
			d.notice.Set("")
			if a.Does == protocol.IssueActionDoesSay {
				d.notice.Set(locales.MobileMessageSent())
			}
			if s.ActiveTab.Peek() == shell.TabBoard && s.SelectedIssueID.Peek() == iss.Id {
				device.HapticSuccess()
			}
		})
	})
}

var errUnknown = errors.New("unconfirmed issue result")

func runAction(ctx context.Context, b *bridge.Bridge, iss protocol.Issue, a protocol.IssueAction, words string) error {
	if !bizboard.StageHasAct(iss.Stage, a.Act) {
		return errUnknown
	}
	if iss.Stage.State == protocol.IssueStageKindReviewing && (a.Act == protocol.IssueActComplete || a.Act == protocol.IssueActAcknowledge || a.Act == protocol.IssueActReject) {
		req := protocol.IssueReviewInput{Id: iss.Id, Pass: a.Act != protocol.IssueActReject}
		if !req.Pass {
			req.Findings = &[]string{words}
		}
		result, err := bridge.CallEndpoint[protocol.Issue](ctx, b, protocol.EndpointIssueReview, req)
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
		result, err := bridge.CallEndpoint[protocol.AppliedIssue](ctx, b, protocol.EndpointIssueStatusUpdate, req)
		if err != nil {
			return err
		}
		if result.Id != iss.Id {
			return errUnknown
		}
		return nil
	}
	var sid string
	if sessions := b.Sessions(); sessions != nil {
		for _, session := range sessions.Sessions {
			id, _ := session.IssueId()
			if (id == iss.Id || session.Issue != nil && *session.Issue == iss.Id) && session.Phase.Tag == protocol.PhaseKindWorking {
				if sid != "" {
					return errors.New("ambiguous issue session")
				}
				sid = string(session.Id)
			}
		}
	}
	var err error
	switch {
	case a.Does == protocol.IssueActionDoesStop && sid != "":
		_, err = b.Call(ctx, protocol.EndpointSessionStop.Op(), protocol.SessionStopInput{Id: sid})
	case a.Does == protocol.IssueActionDoesSay && sid != "" && a.Act == protocol.IssueActAnswer:
		_, err = b.Call(ctx, protocol.EndpointSessionRespondInteraction.Op(), protocol.SessionRespondInteractionInput{
			Id:        sid,
			RequestId: "ask",
			Answers:   map[string]protocol.SessionQuestionItemAnswer{"q1": {Text: words}},
		})
	case a.Does == protocol.IssueActionDoesSay && sid != "":
		_, err = b.Call(ctx, protocol.EndpointSessionSend.Op(), protocol.SessionSendInput{Id: sid, Text: words})
	case a.Does == protocol.IssueActionDoesSay && a.Act == protocol.IssueActTell:
		_, err = b.Call(ctx, protocol.EndpointIssueCommentCreate.Op(), protocol.IssueCommentCreateInput{Id: iss.Id, Text: words, SendKey: &key})
	default:
		return errors.New("unavailable issue action")
	}
	return err
}
