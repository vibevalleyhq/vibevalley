package views

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

type inboxUndoBatch struct {
	Items    []protocol.InboxItem
	PrevRead map[string]bool
	Undone   bool
}

type inboxUXState struct {
	focusedID   string
	replyingID  string
	replyDraft  *myui.Signal[string]
	undoBatches map[int64]*inboxUndoBatch
	nextUndoID  int64
}

type dashboardUXState struct {
	secondaryOpen *myui.Signal[bool]
	digestOpen    *myui.Signal[bool]
}

func getInboxUX(w *Workbench) *inboxUXState {
	st := getDashboardState(w)
	dashboardStateMu.Lock()
	defer dashboardStateMu.Unlock()
	if st.inboxUX == nil {
		st.inboxUX = &inboxUXState{
			replyDraft:  myui.NewSignal(""),
			undoBatches: make(map[int64]*inboxUndoBatch),
		}
	}
	return st.inboxUX
}

func getDashboardUX(w *Workbench) *dashboardUXState {
	st := getDashboardState(w)
	dashboardStateMu.Lock()
	defer dashboardStateMu.Unlock()
	if st.ux == nil {
		st.ux = &dashboardUXState{
			secondaryOpen: myui.NewSignal(true),
			digestOpen:    myui.NewSignal(true),
		}
	}
	return st.ux
}

// #034 / #054 / #063: Optimistically archive a single inbox item, advance focus smoothly,
// deduct sidebar badge immediately, dispatch background RPC, and offer Undo toast.
func (w *Workbench) ArchiveInboxItem(s *shell.Shell, item protocol.InboxItem) {
	if s == nil || item.Id == "" {
		return
	}
	_, _, _, _, visible := w.visibleInboxItems(s)
	nextFocus := nextInboxFocusAfter(visible, item.Id)
	wasRead := isInboxItemRead(w, item.Id)

	w.mu.Lock()
	if w.InboxArchived == nil {
		w.InboxArchived = make(map[string]bool)
	}
	w.InboxArchived[item.Id] = true
	w.NextLocalMsgSeq++
	seq := w.NextLocalMsgSeq
	w.mu.Unlock()

	inboxReadSet(w)
	inboxReadMu.Lock()
	w.inboxRead[item.Id] = true
	inboxReadMu.Unlock()

	ux := getInboxUX(w)
	dashboardStateMu.Lock()
	ux.focusedID = nextFocus
	if ux.replyingID == item.Id {
		ux.replyingID = ""
	}
	ux.nextUndoID++
	batchID := ux.nextUndoID
	ux.undoBatches[batchID] = &inboxUndoBatch{
		Items:    []protocol.InboxItem{item},
		PrevRead: map[string]bool{item.Id: wasRead},
	}
	dashboardStateMu.Unlock()

	applyOptimisticInboxRemove(s, map[string]bool{item.Id: true})
	if s.Bridge != nil {
		_, err := s.Bridge.CallOptimistic(
			context.Background(), protocol.SliceKindInbox,
			fmt.Sprintf("inbox:archive:%s:%d", item.Id, seq), "Archive inbox item",
			"inbox.markRead", inboxBatchPayload{Ids: []string{item.Id}},
		)
		if err != nil {
			w.restoreInboxUndoBatch(s, batchID)
			s.NotifyError(uxText(s, "归档通知失败", "Failed to archive notification"), err)
			return
		}
	}
	title := item.Words.Title
	if title == "" {
		title = item.Text
	}
	s.NotifyUndo(uxText(s, "已归档 1 条通知", "Archived 1 notification"), title, "", 5*time.Second, func() {
		w.restoreInboxUndoBatch(s, batchID)
	})
	s.Bump()
}

// #054 / #063: Optimistically archive all inbox items with 6-second Undo toast restoring unread state.
func (w *Workbench) archiveAllInboxWithUndo(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	inbox := s.Bridge.Inbox()
	if inbox == nil || len(inbox.Items) == 0 {
		return
	}
	w.mu.Lock()
	if w.InboxArchived == nil {
		w.InboxArchived = make(map[string]bool)
	}
	var snapItems []protocol.InboxItem
	var ids []string
	removeSet := make(map[string]bool)
	prevRead := make(map[string]bool)
	for _, item := range inbox.Items {
		if w.InboxArchived[item.Id] {
			continue
		}
		w.InboxArchived[item.Id] = true
		snapItems = append(snapItems, item)
		ids = append(ids, item.Id)
		removeSet[item.Id] = true
		prevRead[item.Id] = isInboxItemRead(w, item.Id)
	}
	w.NextLocalMsgSeq++
	seq := w.NextLocalMsgSeq
	w.mu.Unlock()

	if len(ids) == 0 {
		return
	}
	inboxReadSet(w)
	inboxReadMu.Lock()
	for _, id := range ids {
		w.inboxRead[id] = true
	}
	inboxReadMu.Unlock()

	ux := getInboxUX(w)
	dashboardStateMu.Lock()
	ux.focusedID = ""
	ux.replyingID = ""
	ux.nextUndoID++
	batchID := ux.nextUndoID
	ux.undoBatches[batchID] = &inboxUndoBatch{Items: snapItems, PrevRead: prevRead}
	dashboardStateMu.Unlock()

	applyOptimisticInboxRemove(s, removeSet)
	_, err := s.Bridge.CallOptimistic(
		context.Background(), protocol.SliceKindInbox,
		fmt.Sprintf("inbox:archive-all:%d", seq), "Archive all inbox",
		"inbox.markRead", inboxBatchPayload{Ids: ids},
	)
	if err != nil {
		w.restoreInboxUndoBatch(s, batchID)
		s.NotifyError(uxText(s, "全部归档失败", "Archive all failed"), err)
		return
	}
	s.NotifyUndo(
		uxText(s, fmt.Sprintf("已归档 %d 条通知", len(ids)), fmt.Sprintf("Archived %d notifications", len(ids))),
		uxText(s, "点击撤销可恢复全部未读通知", "Click Undo to restore all notifications"),
		"", 6*time.Second,
		func() { w.restoreInboxUndoBatch(s, batchID) },
	)
	s.Bump()
}

func (w *Workbench) restoreInboxUndoBatch(s *shell.Shell, batchID int64) {
	ux := getInboxUX(w)
	dashboardStateMu.Lock()
	batch, ok := ux.undoBatches[batchID]
	if !ok || batch == nil || batch.Undone {
		dashboardStateMu.Unlock()
		return
	}
	batch.Undone = true
	items := slices.Clone(batch.Items)
	prevRead := make(map[string]bool, len(batch.PrevRead))
	maps.Copy(prevRead, batch.PrevRead)
	if len(items) > 0 {
		ux.focusedID = items[0].Id
	}
	dashboardStateMu.Unlock()

	w.mu.Lock()
	for _, it := range items {
		delete(w.InboxArchived, it.Id)
	}
	w.mu.Unlock()

	inboxReadSet(w)
	inboxReadMu.Lock()
	for id, wasRead := range prevRead {
		if wasRead {
			w.inboxRead[id] = true
		} else {
			delete(w.inboxRead, id)
		}
	}
	inboxReadMu.Unlock()

	applyOptimisticInboxRestore(s, items)
	if s != nil {
		s.Bump()
	}
}

// #042: Superhuman/Linear-style keyboard navigation for Inbox (J/K, E, Enter, U, R, Esc).
func mapInboxKeyEvent(ev myui.KeyEvent) string {
	if ev.Mods&(myui.Cmd|myui.Ctrl|myui.Alt) != 0 {
		return ""
	}
	switch ev.Key {
	case myui.KeyDown, myui.KeyJ:
		return "j"
	case myui.KeyUp, myui.KeyK:
		return "k"
	case myui.KeyE:
		return "e"
	case myui.KeyEnter:
		return "Enter"
	case myui.KeyU:
		return "u"
	case myui.KeyR:
		return "r"
	case myui.KeyEscape:
		return "Escape"
	}
	return ""
}

// HandleInboxKeyInput processes Inbox triage shortcuts (J/K move, E archive, Enter open, U unread, R reply, Esc close).
func (w *Workbench) HandleInboxKeyInput(s *shell.Shell, key string) bool {
	if s == nil {
		return false
	}
	low := strings.ToLower(strings.TrimSpace(key))
	ux := getInboxUX(w)
	_, _, _, _, visible := w.visibleInboxItems(s)

	if low == "escape" || low == "esc" {
		dashboardStateMu.Lock()
		hadReply := ux.replyingID != ""
		ux.replyingID = ""
		if !hadReply {
			ux.focusedID = ""
		}
		dashboardStateMu.Unlock()
		s.Bump()
		return true
	}
	if len(visible) == 0 {
		return false
	}
	dashboardStateMu.Lock()
	curID := ux.focusedID
	dashboardStateMu.Unlock()
	curIdx := -1
	for i, it := range visible {
		if it.Id == curID {
			curIdx = i
			break
		}
	}
	switch low {
	case "j", "arrowdown":
		nextIdx := curIdx + 1
		if nextIdx >= len(visible) {
			nextIdx = 0
		}
		w.SetInboxFocusedID(visible[nextIdx].Id)
		s.Bump()
		return true
	case "k", "arrowup":
		prevIdx := curIdx - 1
		if prevIdx < 0 {
			prevIdx = len(visible) - 1
		}
		w.SetInboxFocusedID(visible[prevIdx].Id)
		s.Bump()
		return true
	case "e":
		if curIdx < 0 {
			curIdx = 0
		}
		w.ArchiveInboxItem(s, visible[curIdx])
		return true
	case "enter":
		if curIdx < 0 {
			curIdx = 0
		}
		item := visible[curIdx]
		w.SetInboxFocusedID(nextInboxFocusAfter(visible, item.Id))
		w.navigateInboxTarget(s, item)
		return true
	case "u":
		if curIdx < 0 {
			curIdx = 0
		}
		w.ToggleInboxItemUnread(s, visible[curIdx].Id)
		return true
	case "r":
		if curIdx < 0 {
			curIdx = 0
		}
		if inboxCanInlineReply(visible[curIdx]) {
			w.ToggleInboxInlineReply(s, visible[curIdx].Id)
			return true
		}
	}
	return false
}

func (w *Workbench) ToggleInboxInlineReply(s *shell.Shell, itemID string) {
	ux := getInboxUX(w)
	dashboardStateMu.Lock()
	if ux.replyingID == itemID {
		ux.replyingID = ""
	} else {
		ux.replyingID = itemID
		ux.focusedID = itemID
		ux.replyDraft.Set("")
	}
	dashboardStateMu.Unlock()
	if s != nil {
		s.Bump()
	}
}

// #106: Post inline reply to originating channel/issue and mark inbox item read.
func (w *Workbench) SendInboxInlineReply(s *shell.Shell, item protocol.InboxItem, text string) bool {
	trimmed := strings.TrimSpace(text)
	if s == nil || trimmed == "" || !inboxCanInlineReply(item) {
		return false
	}
	if item.Target.Kind == protocol.InboxTargetKindChat && item.Target.Chat != nil {
		w.SendChannelMessage(s, item.Target.Chat.Channel, trimmed, "")
	} else if item.Target.Kind == protocol.InboxTargetKindIssue && item.Target.Issue != nil {
		_ = w.CommentOnBoardIssue(s, item.Target.Issue.Id, trimmed)
	}
	inboxReadSet(w)
	inboxReadMu.Lock()
	w.inboxRead[item.Id] = true
	inboxReadMu.Unlock()
	if s.Bridge != nil {
		w.mu.Lock()
		w.NextLocalMsgSeq++
		seq := w.NextLocalMsgSeq
		w.mu.Unlock()
		_, _ = s.Bridge.CallOptimistic(
			context.Background(), protocol.SliceKindInbox,
			fmt.Sprintf("inbox:reply-read:%s:%d", item.Id, seq), "Mark inbox read after reply",
			"inbox.markRead", inboxBatchPayload{Ids: []string{item.Id}},
		)
	}
	ux := getInboxUX(w)
	dashboardStateMu.Lock()
	ux.replyingID = ""
	ux.replyDraft.Set("")
	dashboardStateMu.Unlock()
	s.NotifyInfo(uxText(s, "已发送快速回复并标为已读", "Reply sent and marked read"), trimmed)
	s.Bump()
	return true
}

func (w *Workbench) renderInboxShortcutHints(s *shell.Shell, p components.Palette) {
	myui.Row().Label("inbox-shortcut-hints").Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		for _, h := range [][2]string{
			{"J/K", uxText(s, "移动", "Move")},
			{"E", uxText(s, "归档", "Archive")},
			{"Enter", uxText(s, "打开", "Open")},
			{"U", uxText(s, "未读", "Unread")},
			{"R", uxText(s, "回复", "Reply")},
		} {
			myui.Row().Style(style.Gap(3), style.Align(style.Center)).Children(func() {
				components.KeyCap(h[0], p)
				myui.Text(h[1]).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Faint), style.SingleLine(true))
			})
		}
	})
}

func (w *Workbench) renderInboxInlineReplyBar(s *shell.Shell, p components.Palette, item protocol.InboxItem) {
	ux := getInboxUX(w)
	itemCopy := item
	placeholder := uxText(s, "输入回复内容，回车发送…", "Write a quick reply, Enter to send...")
	if item.Target.Kind == protocol.InboxTargetKindChat && item.Target.Chat != nil {
		placeholder = uxText(s, "回复 #"+item.Target.Chat.Channel+"，回车即发送并已读…", "Reply in #"+item.Target.Chat.Channel+" (Enter to send)...")
	}
	submit := func() { w.SendInboxInlineReply(s, itemCopy, ux.replyDraft.Peek()) }
	myui.Row().
		Label("inbox-inline-reply-"+item.Id).
		Style(style.Width(style.Percent(100)), style.Padding(8, 16, 10, 56), style.Gap(8), style.Align(style.Center), style.Background(p.Side)).
		Children(func() {
			in := myui.TextInput(ux.replyDraft)
			in.Label("inbox-reply-input-" + item.Id)
			in.Placeholder(placeholder)
			in.Style(style.Grow(1), style.Height(28), style.FontSize(12))
			in.AutoFocus(myui.FocusOptions{PreventScroll: true})
			in.OnSubmit(submit)
			components.ActionButtonWithIcon("send", uxText(s, "发送", "Send"), components.ButtonPrimary, p).
				Label("inbox-reply-send-" + item.Id).OnClick(submit)
			components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).
				Label("inbox-reply-cancel-" + item.Id).OnClick(func() { w.ToggleInboxInlineReply(s, itemCopy.Id) })
		})
}

// ── Dashboard Overview UX (#022 Progressive Disclosure & #094 Work-State Awareness) ─

func renderDashboardOverviewUX(w *Workbench, s *shell.Shell, p components.Palette, st *dashboardViewState) {
	board := s.Bridge.Board()
	if board == nil {
		board = &protocol.BoardSlice{}
	}
	sessionsSlice := s.Bridge.Sessions()
	if sessionsSlice == nil {
		sessionsSlice = &protocol.SessionsSlice{}
	}
	inbox := s.Bridge.Inbox()
	if inbox == nil {
		inbox = &protocol.InboxSlice{}
	}

	working := workingSessionsOf(sessionsSlice.Sessions)
	waitingCount := countWaitingInbox(inbox.Items)
	openIssues, reviewIssues := countDashboardIssues(board)
	decisions := buildDashboardDecisionQueue(w, s, board, sessionsSlice, inbox)
	digest := resolveMorningDigest(s, st, board, sessionsSlice)
	order := computeDashboardSectionOrder(decisions, working)
	ux := getDashboardUX(w)

	greeting, greetIcon := dashboardTimeGreeting(s, time.Now())
	ctaLabel, ctaIcon := uxText(s, "新建工单", "New Issue"), "add"
	ctaHeadline := uxText(s, "当前没有阻塞项，可以按计划推进待办。", "All clear — no blockers waiting on you.")
	ctaAction := func() {
		s.Navigate("/board")
		w.TriggerNewIssueInLane(s, protocol.IssueStatusTodo)
	}
	if len(decisions) > 0 {
		top := decisions[0]
		switch top.Category {
		case "approval":
			ctaHeadline = uxText(s, fmt.Sprintf("有 %d 项待审批/阻塞需要你第一时间决策。", len(decisions)), fmt.Sprintf("%d urgent decision(s) waiting on your approval.", len(decisions)))
			ctaLabel, ctaIcon = uxText(s, "立即处理", "Review Now"), "warn"
			ctaAction = func() { openDashboardDecisionTarget(w, s, top.Item) }
		case "mention":
			ctaHeadline = uxText(s, fmt.Sprintf("收件箱有 %d 条待处理提及与通知。", len(decisions)), fmt.Sprintf("%d unread mention(s) waiting in Inbox.", len(decisions)))
			ctaLabel, ctaIcon = uxText(s, "回复 @提及", "Reply Mentions"), "mention"
			ctaAction = func() { s.Navigate("/inbox") }
		case "review":
			ctaHeadline = uxText(s, fmt.Sprintf("有 %d 条工单等待验收，点击即可进入审阅。", reviewIssues), fmt.Sprintf("%d issue(s) waiting for your review.", reviewIssues))
			ctaLabel, ctaIcon = uxText(s, "验收首条工单", "Review First Issue"), "check"
			ctaAction = func() { openDashboardDecisionTarget(w, s, top.Item) }
		default:
			ctaHeadline = uxText(s, fmt.Sprintf("共有 %d 条高优待办，可一键开工。", len(decisions)), fmt.Sprintf("%d high-priority issue(s) ready to start.", len(decisions)))
			ctaLabel, ctaIcon = uxText(s, "打开看板", "Open Board"), "issues"
			ctaAction = func() { openDashboardDecisionTarget(w, s, top.Item) }
		}
	} else if len(working) > 0 {
		ctaHeadline = uxText(s, fmt.Sprintf("当前有 %d 个 Agent 会话正在执行中。", len(working)), fmt.Sprintf("%d active agent session(s) running.", len(working)))
		ctaLabel, ctaIcon = uxText(s, "查看运行脉冲", "View Active Runs"), "play"
		ctaAction = func() {
			dashboardStateMu.Lock()
			st.tab, st.runsFilter = "runs", "active"
			dashboardStateMu.Unlock()
			s.Bump()
		}
	}

	myui.Column().Style(style.Width(style.Percent(100)), style.Align(style.Center)).Children(func() {
		myui.Column().Style(style.Width(style.Percent(100)), style.MaxWidth(1024), style.Padding(20, 24, 32, 24), style.Gap(16)).Children(func() {
			myui.Row().
				Label("dashboard-context-hero").
				Style(style.Width(style.Percent(100)), style.Padding(14, 16, 14, 16), style.Gap(12), style.Align(style.Center),
					style.Justify(style.SpaceBetween), style.Radius(12), style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line)).
				Children(func() {
					myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(10), style.Align(style.Center)).Children(func() {
						components.Icon(greetIcon, 18, p.Accent)
						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							myui.Text(greeting).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(14), style.FontWeight(600), style.TextColor(p.Ink))
							myui.Text(ctaHeadline).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted), style.SingleLine(true))
						})
					})
					components.ActionButtonWithIcon(ctaIcon, ctaLabel, components.ButtonPrimary, p).
						Label("dashboard-hero-cta").OnClick(ctaAction)
				})

			for _, section := range order {
				switch section {
				case "decisions":
					renderDashboardDecisionCard(w, s, p, decisions)
				case "secondary":
					renderDashboardSecondaryCollapsible(w, s, p, st, ux, working, board, waitingCount, openIssues, reviewIssues)
				case "digest":
					renderMorningDigestCard(w, s, p, st, digest)
				}
			}
		})
	})
}

func renderDashboardDecisionCard(w *Workbench, s *shell.Shell, p components.Palette, items []dashboardDecisionItem) {
	borderCol := p.Line
	if len(items) > 0 && items[0].Category == "approval" {
		borderCol = p.Berry.Alpha(0.42)
	}
	myui.Column().
		Label("dashboard-decision-card").
		Style(style.Width(style.Percent(100)), style.Radius(12), style.Background(p.Elevated),
			style.BorderWidth(1), style.BorderColor(borderCol), style.Overflow(style.Clip)).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Padding(10, 16, 10, 16), style.Align(style.Center),
				style.Justify(style.SpaceBetween), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
					myui.Text(uxText(s, "此刻需要你决策", "Needs Your Decision Now")).Style(
						style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.FontWeight(600), style.TextColor(p.Ink), style.SingleLine(true))
					if len(items) > 0 {
						countPill(len(items), p)
					}
				})
				if len(items) > 0 {
					myui.ButtonBase().Label("Open Inbox From Decision").Style(style.Cursor(style.CursorPointer)).OnClick(func() {
						s.Navigate("/inbox")
					}).Children(func() {
						myui.Text(locales.InboxInbox()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted))
					})
				}
			})
			if len(items) == 0 {
				myui.Row().Style(style.Padding(16), style.Gap(10), style.Align(style.Center)).Children(func() {
					components.Icon("check", 16, p.Leaf)
					myui.Column().Style(style.Gap(2)).Children(func() {
						myui.Text(locales.DashboardAllClear()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(500), style.TextColor(p.Ink))
						myui.Text(locales.DashboardReviewsAlertsAndMentions()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
					})
				})
				return
			}
			for i, it := range items {
				cur := it
				if i > 0 {
					components.Divider(p)
				}
				dotColor := p.Wheat
				if cur.Item.Tone == "bad" {
					dotColor = p.Berry
				} else if cur.Item.Tone == "info" {
					dotColor = p.Water
				}
				catLabel, catTone := decisionCategoryLabel(s, cur.Category)
				myui.ButtonBase().
					Label("Attention "+cur.Item.Title).
					Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Padding(10, 16, 10, 16),
						style.Gap(10), style.Align(style.Center), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
					OnClick(func() { openDashboardDecisionTarget(w, s, cur.Item) }).
					Children(func() {
						components.StatusDot(7, dotColor)
						components.Tag(catLabel, catTone, p)
						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							myui.Text(cur.Item.Title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(500), style.TextColor(p.Ink), style.SingleLine(true))
							myui.Text(cur.Item.Subtitle).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.FontWeight(400), style.TextColor(p.Muted), style.SingleLine(true))
						})
						components.Icon("open", 13, p.Faint)
					})
			}
		})
}

// #022: Secondary metrics (KPI cards + Active Pulse) cleanly foldable so overview stays focused.
func renderDashboardSecondaryCollapsible(
	w *Workbench, s *shell.Shell, p components.Palette, st *dashboardViewState, ux *dashboardUXState,
	working []protocol.SessionView, board *protocol.BoardSlice, waitingCount, openIssues, reviewIssues int,
) {
	open := ux.secondaryOpen.Peek()
	summary := fmt.Sprintf("%s %d · %s %d · %s %d · %s %d",
		locales.DashboardRunningSessions(), len(working), locales.DashboardWaitingOnYou(), waitingCount,
		locales.DashboardTodoInProgress(), openIssues, locales.DashboardInReview(), reviewIssues,
	)
	myui.Column().Label("dashboard-secondary-metrics").Style(style.Width(style.Percent(100)), style.Gap(12)).Children(func() {
		myui.ButtonBase().
			Label("dashboard-toggle-metrics").
			Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Padding(8, 12, 8, 12),
				style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Radius(10),
				style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
			OnClick(func() {
				ux.secondaryOpen.Set(!open)
				s.Bump()
			}).
			Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(8), style.MinWidth(0), style.Grow(1)).Children(func() {
					toggleIcon := "expand"
					if open {
						toggleIcon = "collapse"
					}
					components.Icon(toggleIcon, 12, p.Muted)
					myui.Text(uxText(s, "运行态指标与脉冲", "Secondary Metrics & Pulse")).Style(
						style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink), style.SingleLine(true))
					if !open {
						components.EllipsisText(summary, style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted))
					}
				})
				toggleText := uxText(s, "展开", "Expand")
				if open {
					toggleText = uxText(s, "收起", "Collapse")
				}
				myui.Text(toggleText).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted), style.SingleLine(true))
			})
		if !open {
			return
		}
		myui.Row().Label("dashboard-kpi-row").Style(style.Width(style.Percent(100)), style.Gap(12)).Children(func() {
			renderDashboardKpiCard("dashboard-kpi-working", "log", locales.DashboardRunningSessions(), fmt.Sprintf("%d", len(working)), "", false, func() {
				dashboardStateMu.Lock()
				st.tab, st.runsFilter = "runs", "active"
				dashboardStateMu.Unlock()
				s.Bump()
			}, p)
			renderDashboardKpiCard("dashboard-kpi-waiting", "chat", locales.DashboardWaitingOnYou(), fmt.Sprintf("%d", waitingCount), "", waitingCount > 0, func() {
				if waitingCount > 0 {
					s.Navigate("/inbox")
				} else {
					s.Navigate("/channels")
				}
			}, p)
			renderDashboardKpiCard("dashboard-kpi-open", "issues", locales.DashboardTodoInProgress(), fmt.Sprintf("%d", openIssues), "", false, func() {
				w.mu.Lock()
				w.BoardScope = "active"
				w.mu.Unlock()
				s.Navigate("/board")
			}, p)
			reviewTone := ""
			if reviewIssues > 0 {
				reviewTone = "warn"
			}
			renderDashboardKpiCard("dashboard-kpi-review", "check", locales.DashboardInReview(), fmt.Sprintf("%d", reviewIssues), reviewTone, false, func() {
				w.mu.Lock()
				w.BoardScope = "active"
				w.mu.Unlock()
				s.Navigate("/board")
			}, p)
		})
		renderDashboardPulseCard(w, s, p, st, working, board)
	})
}
