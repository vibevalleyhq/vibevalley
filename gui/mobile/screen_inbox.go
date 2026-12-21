package mobile

import (
	"context"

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
	notice     *myui.Signal[string]
}

func newInboxScreen() *inboxScreen {
	return &inboxScreen{
		refreshing: myui.NewSignal(false),
		notice:     myui.NewSignal(""),
	}
}

func (sc *inboxScreen) render(a *App, p design.Palette) {
	Notice(sc.notice, p)
	itemsMemo := myui.NewMemoFunc(func() []protocol.InboxItem {
		_ = a.Store.InboxSeq.Get()
		_ = a.Store.Rev.Get()
		slice := a.Store.Bridge.Inbox()
		if slice == nil {
			return nil
		}
		return slice.Items
	}, nil)
	hasItems := myui.NewMemo(func() bool {
		return len(itemsMemo.Get()) > 0
	})

	myui.Show(hasItems, func() {
		myui.ScrollView().
			Label("mobile-inbox-scroll").
			TrackScroll(a.ScrollState("mobile:inbox")).
			Style(style.Grow(1), style.Width(style.Fill)).
			PullToRefresh(sc.refreshing, func() {
				_ = a.Tasks.Go("mobile-inbox-refresh", func(ctx context.Context) {
					_, err := a.Store.Bridge.Call(ctx, protocol.OpRemoteWhoami, protocol.NoInput{})
					//ward:allow off-thread-signal dispatched onto UI loop via Store.DispatchUI
					a.Store.DispatchUI(func() {
						sc.refreshing.Set(false)
						if err != nil {
							sc.notice.Set(locales.MobileActionFailed())
							return
						}
						sc.notice.Set("")
						a.Store.Bump()
					})
				})
			}).
			Children(func() {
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
	sc.notice.Set("")
	switch {
	case item.Target.Issue != nil:
		if b := a.Store.Bridge.Board(); b != nil {
			for _, iss := range b.Issues {
				if iss.Id != "" && iss.Id == item.Target.Issue.Id {
					a.OpenIssue(iss.Id)
					return
				}
			}
		}
	case item.Target.Chat != nil:
		if c := a.Store.Bridge.Collab(); c != nil && c.Chat != nil {
			for _, ch := range c.Chat.Channels {
				if ch.Id != "" && ch.Id == item.Target.Chat.Channel {
					a.OpenChannel(ch.Id)
					return
				}
			}
		}
	default:
		sc.notice.Set(locales.MobileDesktopOnly())
		return
	}
	sc.notice.Set(locales.MobileTargetUnavailable())
}
