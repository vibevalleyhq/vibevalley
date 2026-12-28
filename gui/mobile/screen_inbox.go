package mobile

import (
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	mymobile "github.com/egoist/mygo/ui/mobile"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type inboxScreen struct {
	refreshing *myui.Signal[bool]
}

func newInboxScreen() *inboxScreen {
	return &inboxScreen{
		refreshing: myui.NewSignal(false),
	}
}

func (sc *inboxScreen) render(a *App, p design.Palette) {
	itemsMemo := myui.NewMemoFunc(func() []protocol.InboxItem {
		return a.Store.Inbox.Get().Items
	}, nil)
	hasItems := myui.NewMemo(func() bool {
		return len(itemsMemo.Get()) > 0
	})

	myui.Show(hasItems, func() {
		design.ScrollContainer(p, func() {
			myui.Column().
				Label("mobile-inbox-list").
				Style(style.Width(style.Fill), style.Padding(12), style.Gap(10)).
				Children(func() {
					myui.For(itemsMemo, func(item protocol.InboxItem) string {
						return item.Id
					}, func(item protocol.InboxItem) {
						sc.renderInboxRow(a, item, p)
					})
				})
		}).
			Label("mobile-inbox-scroll").
			TrackScroll(a.ScrollState("mobile:inbox")).
			Style(style.Width(style.Fill)).
			PullToRefresh(sc.refreshing, func() {
				a.CallOp("mobile-inbox-refresh", 10*time.Second, protocol.OpRemoteWhoami, protocol.NoInput{}, func(_ protocol.RemoteWhoami, err error) {
					sc.refreshing.Set(false)
					if err != nil {
						a.NotifyError(locales.MobileActionFailed(), nil)
						return
					}
					a.Store.Bump()
				})
			})
	}, func() {
		EmptyState("inbox", locales.MobileInboxEmpty(), p)
	})
}

func (sc *inboxScreen) renderInboxRow(a *App, item protocol.InboxItem, p design.Palette) {
	label := itemAction(item)
	open := func() { sc.activateTarget(a, item) }
	// The visible action and the swipe affordance navigate. Only the detail page can write.
	SwipeCard(nil, nil, []mymobile.SwipeAction{{Label: label, Color: design.PaperLight.OkInk, OnTap: open}}, func() {
		headline := item.Words.Title
		if headline == "" {
			headline = item.Text
		}
		kind := rich.InboxKindLabel(item.Kind, "")
		TapCard("mobile-inbox-item-"+item.Id, p, func() {
			myui.Row().Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center)).Children(func() {
				myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(6)).Children(func() {
					myui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
						design.Tag(kind, rich.InboxKindTone(item.Kind), p)
						if item.Who != "" {
							design.Ellipsis(item.Who, design.RoleMuted, p, style.MinWidth(0))
						}
					})
					if headline != "" {
						design.Text(headline, design.RoleHeading, p)
					}
					if item.Words.Body != "" {
						design.Text(item.Words.Body, design.RoleMuted, p)
					}
					if item.Kind == protocol.InboxKindAsk && item.Target.Session != nil {
						var pendSess *protocol.SessionView
						if a.Store != nil && a.Store.Sessions != nil {
							for i := range a.Store.Sessions.Peek().Sessions {
								sv := &a.Store.Sessions.Peek().Sessions[i]
								if sv.Id == item.Target.Session.Id && sv.PendingAction != nil && *sv.PendingAction == protocol.SessionPendingActionApproval && sv.PendingRequestId != nil {
									pendSess = sv
									break
								}
							}
						}
						if pendSess != nil {
							sid, rid := pendSess.Id, *pendSess.PendingRequestId
							myui.Row().Style(style.Gap(8), style.PaddingTop(6)).Children(func() {
								ActionButton(locales.ChannelsApprove(), design.ButtonPrimary, p).Label("mobile-approve-"+sid).OnClick(func() {
									a.CallOpVoid("mobile-perm-allow-"+sid, 10*time.Second, protocol.OpSessionRespondPermission, protocol.SessionRespondPermissionInput{
										Id: sid, RequestId: rid, Decision: protocol.SessionPermissionDecisionAllowOnce,
									}, func(err error) {
										if err != nil {
											a.NotifyError(locales.ChannelsError(), err)
										}
									})
								})
								ActionButton(locales.ChatDeny(), design.ButtonDanger, p).Label("mobile-deny-"+sid).OnClick(func() {
									a.CallOpVoid("mobile-perm-deny-"+sid, 10*time.Second, protocol.OpSessionRespondPermission, protocol.SessionRespondPermissionInput{
										Id: sid, RequestId: rid, Decision: protocol.SessionPermissionDecisionDeny,
									}, func(err error) {
										if err != nil {
											a.NotifyError(locales.ChannelsError(), err)
										}
									})
								})
							})
						}
					}
				})
				myui.Box().Style(style.PaddingX(14), style.NoShrink(true), style.MinHeight(48), style.MinWidth(48), style.Justify(style.Center), style.Radius(design.DefaultRadii.MD), style.Background(p.Selected)).Children(func() {
					design.Text(label, design.RoleBody, p)
				})
			})
		}).Label(label + " · " + headline).OnClick(open)
	})
}

func itemAction(item protocol.InboxItem) string {
	if item.Kind == protocol.InboxKindReview && item.Target.Issue != nil {
		return locales.MobileReview()
	}
	if item.Target.Chat != nil && (item.Kind == protocol.InboxKindMention || item.Kind == protocol.InboxKindAsk) {
		return locales.ChannelsReply()
	}
	if item.Kind == protocol.InboxKindAsk && item.Target.Issue != nil {
		return locales.SharedActAnswer()
	}
	return locales.MobileView()
}

func (sc *inboxScreen) activateTarget(a *App, item protocol.InboxItem) {
	switch {
	case item.Target.Issue != nil:
		if a.Store != nil && a.Store.Board != nil {
			for _, iss := range a.Store.Board.Peek().Issues {
				if iss.Id != "" && iss.Id == item.Target.Issue.Id {
					a.OpenIssue(iss.Id)
					return
				}
			}
		}
	case item.Target.Chat != nil:
		if a.Store != nil && a.Store.Collab != nil {
			if c := a.Store.Collab.Peek(); c.Chat != nil {
				for _, ch := range c.Chat.Channels {
					if ch.Id != "" && ch.Id == item.Target.Chat.Channel {
						a.OpenChannel(ch.Id)
						return
					}
				}
			}
		}
	default:
		a.NotifyInfo(locales.MobileDesktopOnly(), "")
		return
	}
	a.NotifyError(locales.MobileTargetUnavailable(), nil)
}
