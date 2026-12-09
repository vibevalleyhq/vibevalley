package channels

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/biz/board"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) renderChannelIssuesTab(s *shell.Shell, p components.Palette, repoName string) {
	board := s.Bridge.Board()
	var issues []protocol.Issue
	if board != nil {
		for _, iss := range board.Issues {
			if repoName == "" || (iss.Repo != nil && *iss.Repo == repoName) {
				issues = append(issues, iss)
			}
		}
	}
	ex := pg.getExtra()
	myui.Column().Style(style.Grow(1), style.Padding(20), style.Gap(10)).Children(func() {
		myui.Row().Label("channel-issue-quick-create").Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			tIn := myui.TextInput(ex.issueTitleDraft)
			tIn.Placeholder(locales.ChannelsQuickCreateLinkedIssue())
			tIn.Style(style.Grow(1), style.Height(28), style.FontSize(12))
			components.ActionButton(locales.ChannelsCreateIssue(), components.ButtonPrimary, p).Label("channel-issue-create").OnClick(func() {
				_ = pg.CreateChannelIssue(s, ex.issueTitleDraft.Get(), repoName)
			})
		})
		if len(issues) == 0 {
			components.EmptyCard(locales.ChannelsNoLinkedIssuesIn(), "", "", "", nil, p)
			return
		}
		for _, iss := range issues {
			issID := iss.Id
			myui.ButtonBase().Label("ch-iss-"+issID).Style(
				style.Direction(style.Horizontal),
				style.Width(style.Percent(100)),
				style.Padding(10, 12, 10, 12),
				style.Gap(8),
				style.Align(style.Center),
				style.Radius(8),
				style.Background(p.Card),
				style.BorderWidth(1),
				style.BorderColor(p.ShellBorder),
				style.Cursor(style.CursorPointer),
			).OnClick(func() {
				if pg.OnSelectIssue != nil {
					pg.OnSelectIssue(issID)
				}
				s.Navigate(string(shell.RouteBoard))
			}).Children(func() {
				bizboard.StatusMark(string(normalizeBoardStatus(iss.Status)), 14, p)
				myui.Textf("#%d %s", iss.Number, iss.Title).Style(
					style.Grow(1),
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(500),
					style.TextColor(p.Ink),
				)
				components.Tag(issueStatusLabel(iss.Status), statusTone(iss.Status), p)
			})
		}
	})
}

func (pg *Page) renderChannelCronsTab(s *shell.Shell, p components.Palette, channelName string) {
	ex := pg.getExtra()
	pg.extraMu.Lock()
	crons := append([]protocol.Cron(nil), ex.crons...)
	pendingCount := len(getChannelUXLocked(ex).pendingDeleteCrons)
	notice := ex.statusNotice
	noticeIsErr := ex.statusNoticeIsErr
	pg.extraMu.Unlock()
	if len(crons) == 0 && pendingCount == 0 {
		crons = []protocol.Cron{
			{Id: "cron-digest-" + channelName, Name: locales.ChannelsDailyEngineeringDigest(), Channel: channelName, Enabled: true},
		}
	}
	myui.Column().Label("channel-crons-tab").Style(style.Grow(1), style.Padding(20), style.Gap(10)).Children(func() {
		pg.renderPendingCronUndoStrip(s, p, ex)
		if notice != "" && noticeIsErr {
			myui.Row().
				Label("channel-cron-error").
				Style(
					style.Width(style.Percent(100)),
					style.Padding(6, 10, 6, 10),
					style.Radius(6),
					style.Background(p.BadSoft),
					style.BorderWidth(1),
					style.BorderColor(p.Berry),
				).
				Children(func() {
					myui.Text(notice).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Berry))
				})
		}
		for _, cr := range crons {
			cur := cr
			myui.Row().Style(
				style.Width(style.Percent(100)),
				style.Padding(10, 12, 10, 12),
				style.Gap(8),
				style.Align(style.Center),
				style.Radius(8),
				style.Background(p.Card),
				style.BorderWidth(1),
				style.BorderColor(p.ShellBorder),
			).Children(func() {
				myui.Text(cur.Name).Style(style.Grow(1), style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(500), style.TextColor(p.Ink))
				toggleLbl := locales.CommonPause()
				if !cur.Enabled {
					toggleLbl = locales.ChannelsEnable()
				}
				components.ActionButton(toggleLbl, components.ButtonSecondary, p).Label("cron-toggle-" + cur.Id).OnClick(func() {
					_ = pg.UpdateChannelCron(s, cur.Id, !cur.Enabled)
				})
				components.ActionButton(locales.CommonDelete(), components.ButtonGhost, p).Label("cron-delete-" + cur.Id).OnClick(func() {
					pg.softDeleteChannelCron(s, cur)
				})
			})
		}
	})
}

func normalizeBoardStatus(st protocol.IssueStatus) protocol.IssueStatus {
	switch st {
	case protocol.IssueStatusBacklog, protocol.IssueStatusTodo, protocol.IssueStatusInProgress,
		protocol.IssueStatusInReview, protocol.IssueStatusDone, protocol.IssueStatusCanceled:
		return st
	case protocol.IssueStatus("queued"):
		return protocol.IssueStatusTodo
	default:
		return protocol.IssueStatusBacklog
	}
}

func issueStatusLabel(st protocol.IssueStatus) string {
	switch st {
	case protocol.IssueStatusBacklog:
		return locales.SharedStatusBacklog()
	case protocol.IssueStatusTodo:
		return locales.SharedStatusTodo()
	case protocol.IssueStatusInProgress:
		return locales.SharedStatusInProgress()
	case protocol.IssueStatusInReview:
		return locales.SharedStatusInReview()
	case protocol.IssueStatusDone:
		return locales.SharedStatusDone()
	case protocol.IssueStatusCanceled:
		return locales.SharedStatusCanceled()
	default:
		return string(st)
	}
}

func statusTone(st protocol.IssueStatus) components.TagTone {
	switch st {
	case protocol.IssueStatusDone:
		return components.TagToneOk
	case protocol.IssueStatusCanceled:
		return components.TagToneBad
	case protocol.IssueStatusInReview:
		return components.TagToneWait
	case protocol.IssueStatusInProgress, protocol.IssueStatusTodo:
		return components.TagToneInfo
	default:
		return components.TagToneNeutral
	}
}
