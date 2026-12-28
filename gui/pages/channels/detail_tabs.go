package channels

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) renderChannelIssuesTab(s *state.App, p design.Palette, repoName string) {
	board := boardSliceGet(s)
	activeIssueID := ""
	if col := collabSlicePeek(s); col != nil && col.Chat != nil {
		for _, ch := range col.Chat.Channels {
			if ch.Id == pg.SelectedChannelID && ch.IssueId != nil {
				activeIssueID = string(*ch.IssueId)
				break
			}
		}
	}
	var issues []protocol.Issue
	if board != nil {
		for _, iss := range board.Issues {
			if repoName != "" {
				if iss.Repo != nil && *iss.Repo == repoName {
					issues = append(issues, iss)
				}
			} else if activeIssueID != "" && string(iss.Id) == activeIssueID {
				issues = append(issues, iss)
			}
		}
	}
	ex := pg.getExtra()
	myui.Column().Style(style.Grow(1), style.Padding(20), style.Gap(10)).Children(func() {
		myui.Row().Label("channel-issue-quick-create").Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			tIn := design.BareInput(ex.issueTitleDraft, p)
			tIn.Placeholder(locales.ChannelsQuickCreateLinkedIssue())
			tIn.Style(style.Grow(1), style.Height(28), style.FontSize(12))
			design.ActionButton(locales.ChannelsCreateIssue(), design.ButtonPrimary, p).Label("channel-issue-create").OnClick(func() {
				_ = pg.CreateChannelIssue(s, ex.issueTitleDraft.Get(), repoName)
			})
		})
		if len(issues) == 0 {
			design.EmptyCard(locales.ChannelsNoLinkedIssuesIn(), "", "", "", nil, p)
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
				s.OpenTarget(state.RouteBoard, issID)
			}).Children(func() {
				bizboard.StatusMark(string(normalizeBoardStatus(iss.Status)), 14, p)
				myui.Textf("#%d %s", iss.Number, iss.Title).Style(
					style.Grow(1),
					design.FontSans(),
					style.FontSize(13),
					style.FontWeight(design.FontWeightRegular),
					style.TextColor(p.Ink),
				)
				design.Tag(issueStatusLabel(iss.Status), statusTone(iss.Status), p)
			})
		}
	})
}

func (pg *Page) renderChannelCronsTab(s *state.App, p design.Palette, channelID string) {
	s.TrackSlices(protocol.SliceMaskOps)
	status, _ := s.Bridge.Status()
	ops := opsSliceGet(s)
	ex := pg.getExtra()
	pending := getChannelUX(ex).pendingDeleteCrons
	notice, noticeIsErr := ex.statusNotice, ex.statusNoticeIsErr
	var crons []protocol.CronView
	hasPending := false
	if ops != nil {
		for _, cron := range ops.Crons {
			if cron.Channel != channelID || cron.Id == "" {
				continue
			}
			if pending[cron.Id] != nil {
				hasPending = true
				continue
			}
			crons = append(crons, cron)
		}
	}
	myui.Column().Label("channel-crons-tab").Style(style.Grow(1), style.Padding(20), style.Gap(10)).Children(func() {
		if status == bridge.ConnFailed || status == bridge.ConnReconnecting {
			design.Text(locales.ChannelsTasksUnavailable(), design.RoleMuted, p, style.TextColor(p.Berry)).Label("channel-crons-unavailable")
			return
		}
		if status == bridge.ConnBooting || ops == nil {
			design.Text(locales.MobileLoading(), design.RoleMuted, p).Label("channel-crons-loading")
			return
		}
		pg.renderPendingCronUndoStrip(s, p, ex, channelID)
		if len(crons) == 0 && !hasPending {
			design.Text(locales.ChannelsNoTasks(), design.RoleMuted, p).Label("channel-crons-empty")
		}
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
					design.Text(notice, design.RoleMuted, p, style.TextColor(p.Berry))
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
				design.Text(cur.Name, design.RoleBody, p, style.Grow(1))
				toggleLbl := locales.CommonPause()
				if !cur.Enabled {
					toggleLbl = locales.ChannelsEnable()
				}
				design.ActionButton(toggleLbl, design.ButtonSecondary, p).Label("cron-toggle-" + cur.Id).OnClick(func() {
					_ = pg.UpdateChannelCron(s, cur.Id, !cur.Enabled)
				})
				design.ActionButton(locales.CommonDelete(), design.ButtonGhost, p).Label("cron-delete-" + cur.Id).OnClick(func() {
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

func statusTone(st protocol.IssueStatus) design.TagTone {
	switch st {
	case protocol.IssueStatusDone:
		return design.TagToneOk
	case protocol.IssueStatusCanceled:
		return design.TagToneBad
	case protocol.IssueStatusInReview:
		return design.TagToneWait
	case protocol.IssueStatusInProgress, protocol.IssueStatusTodo:
		return design.TagToneInfo
	default:
		return design.TagToneNeutral
	}
}
