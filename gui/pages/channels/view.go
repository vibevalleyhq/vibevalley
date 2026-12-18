package channels

import (
	"crypto/rand"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// Render mounts the 2-column Papertrails Channels layout (sidebar +
// right timeline/issues/crons pane + optional right drawer, QuickSwitcher, Promote Issue modal, and EmojiPicker).
func (pg *Page) Render(s *shell.Shell) {
	if s == nil {
		return
	}
	p := s.Env.Palette

	// Mounted once per visit so the composer TextArea and timeline ScrollView survive s.MarkDirty() refreshes.
	ex := pg.channelState()
	type channelLoadKey struct {
		activeID  string
		collabSeq int64
	}
	myui.Watch(func() channelLoadKey {
		pg.track(s)
		trackChannelTimeline(s, ex.timelineRev)
		snap := pg.snapshotChannelView(s)
		return channelLoadKey{activeID: snap.ActiveID, collabSeq: snap.Collab.Seq}
	}, func(k, _ channelLoadKey) {
		snap := pg.snapshotChannelView(s)
		pg.ensureChannelMemberProfilesFresh(s, ex, snap.ActiveCh)
		pg.ensureChannelMessagesLoaded(s, snap.ActiveID, snap.ActiveCh, k.collabSeq)
	})
	open := pg.RightPanelOpenSig()
	window := myui.Current().Size()
	myui.Box().
		Label("channels-view").
		Style(style.Grow(1), style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.Row().
				Style(style.Width(style.Percent(100)), style.Height(style.Percent(100))).
				Children(func() {
					myui.Show(func() bool {
						return !open.Get() || window.Get().Width >= 1040
					}, func() {
						pg.renderChannelSidebar(s, p)
					})
					pg.renderChannelTimelinePane(s, p)
				})

			pg.renderChannelPromoteIssueDialog(s, p)
		})
}

func (pg *Page) renderChannelHeaderBar(s *shell.Shell, p design.Palette, ex *channelUIState, tl TimelineSnapshot) {
	ch, id := tl.ActiveCh, tl.ActiveID
	panel := pg.RightPanel()
	design.Toolbar(p, func() {
		if ch != nil && ch.Type == protocol.ChannelTypeDirect {
			design.AgentAvatar(tl.DisplayName, "worker", 34, p)
		} else {
			channelMark(34, true, p)
		}
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			design.Ellipsis(tl.DisplayName, design.RoleHeading, p, style.FontSize(15), style.Width(style.Percent(100)))
			if tl.AboutLine != "" {
				design.Ellipsis(tl.AboutLine, design.RoleMuted, p, style.Width(style.Percent(100)))
			}
		})
	}, func() {
		pg.renderChannelResidentAgentChip(s, p, ex, ch, id)
		design.IconButton("mic", locales.ChannelsVoiceMode(), s.Voice.Snapshot().Active, p).OnClick(func() {
			if s.Voice.Snapshot().Active {
				s.Voice.StopCall()
			} else {
				s.Voice.StartCall("voice-" + id)
			}
			pg.markViewDirty(s)
			s.BumpChrome()
		})
		design.IconButton("more", locales.ChannelsChannelOptions(), panel == ChannelPanelInfo, p).Label("channel-options-toggle").OnClick(func() {
			if ch != nil {
				ex.editChName.Set(channelDisplayName(*ch))
				ex.editChDesc.Set(ch.Description)
			}
			pg.OpenChannelPanel(s, ChannelPanelInfo, nil)
		})
	}).Style(style.Height(56), style.BorderWidth(0))

	myui.Row().Style(style.Width(style.Percent(100)), style.NoShrink(true),
		style.PaddingX(16), style.Gap(6), style.Align(style.Center),
		style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).Children(func() {
		items := []design.TabItem{
			{ID: "chat", Icon: "chat", Label: locales.ChannelsChat(), TestLabel: "channel-tab-chat"},
			{ID: "issues", Icon: "issues", Label: locales.ChannelsIssues(), TestLabel: "channel-tab-issues"},
			{ID: "crons", Icon: "clock", Label: locales.ChannelsCrons(), TestLabel: "channel-tab-crons"},
		}
		current := 0
		for i, item := range items {
			if item.ID == tl.ChTab {
				current = i
			}
		}
		selected := myui.NewSignal(current)
		myui.Watch(selected.Get, func(next, _ int) {
			if next != current {
				pg.SetTab(items[next].ID)
				if panel != ChannelPanelNone {
					pg.OpenChannelPanel(s, ChannelPanelNone, nil)
				} else {
					pg.markViewDirty(s)
				}
			}
		})
		design.Tabs(selected, items, design.TabVariantUnderline, p).Style(style.BorderWidth(0))
		myui.Box().Style(style.Grow(1))
		if tl.ChTab == "chat" {
			if ch != nil && ch.Unread != nil && *ch.Unread > 0 && ch.LastNumber != nil {
				design.IconButton("check", locales.ChannelsMarkRead(), false, p).Label("channel-mark-read").OnClick(func() {
					_ = pg.MarkChannelRead(s, id, *ch.LastNumber)
				})
			}
			design.IconButton("pin", locales.ChannelsPinnedMessages(), panel == ChannelPanelPins, p).Label("channel-pins-toggle").OnClick(func() {
				pg.OpenChannelPanel(s, ChannelPanelPins, nil)
				if panel != ChannelPanelPins {
					_ = pg.LoadChannelPins(s, id)
				}
			})
			design.IconButton("search", locales.ChannelsSearchChannel(), panel == ChannelPanelSearch, p).Label("channel-search-toggle").OnClick(func() {
				pg.OpenChannelPanel(s, ChannelPanelSearch, nil)
			})
		}
	})
	pg.renderChannelConnectorBacklogBanner(s, p, tl.Collab)
}

func renderChannelWelcome(p design.Palette, tl TimelineSnapshot) {
	hg := design.NewHoverGroup()
	hg.Attach(myui.Column().Style(style.Width(style.Percent(100)), style.Padding(64, 20), style.Align(style.Center), style.Gap(10))).Children(func() {
		if tl.ActiveCh != nil && tl.ActiveCh.Type == protocol.ChannelTypeDirect {
			design.AgentAvatar(tl.DisplayName, "worker", 44, p)
			design.Text(fmt.Sprintf(locales.ChannelsChatPrivatelyWith(), tl.DisplayName), design.RoleHeading, p)
			design.Text(locales.ChannelsNoMessagesYet2(), design.RoleMuted, p)
			return
		}
		hg.LayeredIcon("hash", 44, design.LayeredIconOptions{
			Color:    p.Muted,
			Variant:  design.LayeredSoft,
			NoShadow: true,
		})
		design.Text(locales.ChannelsNoMessagesYet2(), design.RoleHeading, p, style.FontSize(16))
		design.Text(locales.ChannelsSaySomethingOrMention(), design.RoleMuted, p)
	})
}

// Only quote messages already available to the viewer. Older replies can
// acquire a preview when the previous page of history arrives.
func replyPreviews(messages []protocol.ChatMessage) map[int64]string {
	needed := make(map[int64]string)
	for _, msg := range messages {
		if msg.ReplyTo != nil {
			needed[*msg.ReplyTo] = ""
		}
	}
	for _, msg := range messages {
		if _, ok := needed[msg.Number]; !ok {
			continue
		}
		text := strings.TrimSpace(msg.Text)
		if text == "" && msg.Note != nil {
			text = msg.Note.Title
		}
		if text != "" {
			if msg.Name != "" {
				text = msg.Name + " · " + text
			}
			needed[msg.Number] = strings.Join(strings.Fields(text), " ")
		}
	}
	return needed
}

func dayHeading(now time.Time, at, before int64) string {
	if at <= 0 {
		return ""
	}
	t := time.UnixMilli(at).In(now.Location())
	same := func(other time.Time) bool {
		return t.Year() == other.Year() && t.YearDay() == other.YearDay()
	}
	switch {
	case before > 0 && same(time.UnixMilli(before).In(now.Location())):
		return ""
	case same(now):
		return locales.BoardToday()
	case same(now.AddDate(0, 0, -1)):
		return locales.BoardYesterday()
	default:
		return t.Format("2006/01/02")
	}
}

func renderMessageDivider(label string, unread bool, p design.Palette) {
	ink, line := p.Muted, p.Line
	if unread {
		ink, line = p.Accent, p.Accent.Alpha(0.3)
	}
	myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(10), style.Padding(5, 8)).Children(func() {
		myui.Box().Style(style.Grow(1), style.Height(1), style.Background(line))
		design.Text(label, design.RoleCaption, p, style.TextColor(ink), style.FontWeight(design.FontWeightMedium))
		myui.Box().Style(style.Grow(1), style.Height(1), style.Background(line))
	})
}

// A thread owns its input and retry identity independently of the channel composer.
type threadDraft struct {
	text               *myui.Signal[string]
	sending            *myui.Signal[bool]
	submitted, sendKey string
	threadID           string
}

func (ex *channelUIState) draftForThread(key string) *threadDraft {
	if d := ex.threadDrafts[key]; d != nil {
		return d
	}
	d := &threadDraft{text: myui.NewSignal(""), sending: myui.NewSignal(false)}
	ex.threadDrafts[key] = d
	return d
}

func (pg *Page) replyInThread(s *shell.Shell, key string, root *protocol.ChatMessage, d *threadDraft) {
	raw := d.text.Peek()
	body := strings.TrimSpace(raw)
	if d.sending.Peek() || body == "" || s == nil || s.Bridge == nil {
		return
	}
	if key == "" || root == nil || root.Id == "" {
		s.NotifyError(locales.ChannelThreadNotReady(), nil)
		return
	}
	d.sending.Set(true)
	if d.submitted != body || d.sendKey == "" {
		d.submitted, d.sendKey = body, rand.Text()
	}
	sendKey := d.sendKey
	send := func(id string) {
		req := protocol.SayRequest{Id: id, Text: body, SendKey: &sendKey}
		s.RunServerAction("reply-in-thread-"+key, 10*time.Second, protocol.EndpointChannelMessageSend.Op(), req, func(_ bridge.CallReply, err error) {
			d.sending.Set(false)
			if err != nil {
				s.NotifyError(locales.ChannelReplyNotSent(), err)
				return
			}
			d.submitted, d.sendKey = "", ""
			if d.text.Peek() == raw {
				d.text.Set("")
			}
			ex := pg.channelState()
			pg.extraMu.Lock()
			ex.threadReplies[key] = append(ex.threadReplies[key], LocalChatMessage{Author: locales.CommonYou(), Body: body})
			pg.extraMu.Unlock()
			pg.markViewDirty(s)
		})
	}
	if d.threadID != "" {
		send(d.threadID)
		return
	}
	shell.RequestServer[string](s, "open-thread-"+key, 10*time.Second, protocol.EndpointChannelThreadCreate, protocol.ChannelThreadCreateInput{Id: root.Id}, func(id string, err error) {
		if err != nil || strings.TrimSpace(id) == "" {
			d.sending.Set(false)
			s.NotifyError(locales.ChannelThreadNotReady(), err)
			return
		}
		d.threadID = id
		send(id)
	})
}

func (pg *Page) renderChannelIssuesTab(s *shell.Shell, p design.Palette, repoName string) {
	board := s.Bridge.Board()
	var issues []protocol.Issue
	if board != nil {
		for _, iss := range board.Issues {
			if repoName == "" || (iss.Repo != nil && *iss.Repo == repoName) {
				issues = append(issues, iss)
			}
		}
	}
	ex := pg.channelState()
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
				s.OpenTarget(shell.RouteBoard, issID)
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

func (pg *Page) renderChannelCronsTab(s *shell.Shell, p design.Palette, channelID string) {
	s.TrackSlices(protocol.SliceMaskOps)
	status, _ := s.Bridge.Status()
	ops := s.Bridge.Ops()
	ex := pg.channelState()
	pg.extraMu.Lock()
	pending := getChannelUXLocked(ex).pendingDeleteCrons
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
	pg.extraMu.Unlock()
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
	return rich.IssueStatusLabel(string(st))
}

func statusTone(st protocol.IssueStatus) design.TagTone {
	return rich.IssueStatusTagTone(string(st))
}
