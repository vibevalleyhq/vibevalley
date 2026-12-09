// Package inbox implements VibeValley Mobile's touch-first Inbox & Approvals screen
// with finger swipe-to-approve/dismiss actions and one-tap navigation to target issues/channels.
package inbox

import (
	"context"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	mymobile "github.com/egoist/mygo/ui/mobile"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/device"
	"vibevalley.dev/vibevalley/gui/shell/mobile"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/locales"
)

// Screen holds retained mobile Inbox UI signals (such as pull-to-refresh and dismissed local items).
type Screen struct {
	refreshing *myui.Signal[bool]
}

// New creates a mobile Inbox Screen controller.
func New() *Screen {
	return &Screen{
		refreshing: myui.NewSignal(false),
	}
}

// Render mounts the mobile Inbox list with retained ScrollView, keyed ui.For rows,
// SwipeRow gestures, and pull-to-refresh.
func (sc *Screen) Render(s *shell.Shell) {
	p := s.Store.Env.Palette

	itemsMemo := myui.NewMemoFunc(func() []protocol.InboxItem {
		_ = s.Store.InboxSeq.Get()
		_ = s.Store.Rev.Get()
		slice := s.Store.Bridge.Inbox()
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
			Style(style.Grow(1), style.Width(style.Fill)).
			PullToRefresh(sc.refreshing, func() {
				_ = s.Tasks.Go("mobile-inbox-refresh", func(ctx context.Context) {
					_, _ = s.Store.Bridge.Call(ctx, protocol.EndpointRemoteWhoami.Op(), nil)
					//ward:allow off-thread-signal dispatched onto UI loop via Store.DispatchUI
					s.Store.DispatchUI(func() {
						sc.refreshing.Set(false)
						s.Store.Bump()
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
							sc.renderInboxRow(s, item, p)
						})
					})
			})
	}, func() {
		shell.EmptyState("inbox", locales.MobileInboxEmpty(), p)
	})
}

func (sc *Screen) renderInboxRow(s *shell.Shell, item protocol.InboxItem, p design.Palette) {
	onPrimary := func() {
		sc.activateTarget(s, item)
	}
	onAdvance := func() {
		if item.Target.Issue != nil && item.Target.Issue.Id != "" {
			issueID := item.Target.Issue.Id
			_ = s.Tasks.Go("mobile-inbox-accept", func(ctx context.Context) {
				_, _ = s.Store.Bridge.Call(ctx, protocol.EndpointIssueStatusUpdate.Op(), protocol.IssueStatusUpdateInput{
					Id:     issueID,
					Status: protocol.IssueStatusDone,
				})
				//ward:allow off-thread-signal dispatched onto UI loop via Store.DispatchUI
				s.Store.DispatchUI(func() {
					device.HapticSuccess()
					s.Store.Bump()
				})
			})
			return
		}
		sc.activateTarget(s, item)
	}

	shell.SwipeCard(
		nil,
		nil,
		[]mymobile.SwipeAction{
			{
				Label: locales.MobileApproveAction(),
				Color: p.Leaf,
				OnTap: onAdvance,
			},
		},
		func() {
			shell.TapCard("mobile-inbox-item-"+item.Id, p, func() {
				myui.Row().
					Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).
					Children(func() {
						who := item.Who
						if who == "" {
							who = string(item.Kind)
						}
						myui.Text(who).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(13),
							style.FontWeight(600),
							style.TextColor(p.Ink),
							style.SingleLine(true),
						)
						design.Tag(string(item.Kind), design.TagToneWait, p)
					})
				headline := item.Words.Title
				if headline == "" {
					headline = item.Text
				}
				if headline != "" {
					myui.Text(headline).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(13.5),
						style.FontWeight(400),
						style.TextColor(p.Ink),
					)
				}
				if item.Words.Body != "" {
					myui.Text(item.Words.Body).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(12),
						style.TextColor(p.Muted),
					)
				}
			}).OnClick(onPrimary)
		},
	)
}

func (sc *Screen) activateTarget(s *shell.Shell, item protocol.InboxItem) {
	switch {
	case item.Target.Issue != nil && item.Target.Issue.Id != "":
		s.OpenIssue(item.Target.Issue.Id)
	case item.Target.Chat != nil && item.Target.Chat.Channel != "":
		s.OpenChannel(item.Target.Chat.Channel)
	default:
		s.ActiveTab.Set(shell.TabBoard)
	}
}
