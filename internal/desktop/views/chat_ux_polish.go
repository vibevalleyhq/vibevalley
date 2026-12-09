package views

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

type sessionScrollMemo struct {
	y          float32
	followTail bool
	saved      bool
}

type prependScrollAnchor struct {
	sessionID string
	oldY      float32
	oldMaxY   float32
	armed     bool
}

type optimisticUserMsg struct {
	localID     string
	sendKey     string
	sessionID   string
	text        string
	attachments []string
	sentAt      int64
	status      string // "sending" | "failed"
	errMsg      string
}

type optimisticPermNotice struct {
	requestID string
	sessionID string
	tool      string
	summary   string
	decision  protocol.SessionPermissionDecision
	at        int64
}

type chatUXState struct {
	mu                 sync.Mutex
	scrollBySession    map[string]sessionScrollMemo
	prependAnchor      *prependScrollAnchor
	turnElements       map[string]map[int64]myui.Element
	feedContentEl      myui.Element
	optimisticMsgs     map[string][]optimisticUserMsg
	optimisticPerms    map[string]optimisticPermNotice
	retryDeadlines     map[int64]time.Time
	retryTicking       map[int64]bool
	selectionText      string
	selectionSessionID string
	selectionShareCfg  ShareCardConfig
}

var (
	chatUXMu sync.Mutex
	chatUXBy = make(map[*projectsViewState]*chatUXState)
)

func chatUXFor(st *projectsViewState) *chatUXState {
	chatUXMu.Lock()
	defer chatUXMu.Unlock()
	if ux, ok := chatUXBy[st]; ok {
		return ux
	}
	ux := &chatUXState{
		scrollBySession: make(map[string]sessionScrollMemo),
		turnElements:    make(map[string]map[int64]myui.Element),
		optimisticMsgs:  make(map[string][]optimisticUserMsg),
		optimisticPerms: make(map[string]optimisticPermNotice),
		retryDeadlines:  make(map[int64]time.Time),
		retryTicking:    make(map[int64]bool),
	}
	chatUXBy[st] = ux
	return ux
}

// --- #027 Session scroll continuity ---

func saveSessionScrollMemo(st *projectsViewState, sessionID string) {
	if st == nil || sessionID == "" || st.ChatScroll == nil {
		return
	}
	y := myui.Untrack(func() float32 { return st.ChatScroll.Y() })
	st.mu.Lock()
	follow := st.ChatFollowTail
	st.mu.Unlock()
	ux := chatUXFor(st)
	ux.mu.Lock()
	ux.scrollBySession[sessionID] = sessionScrollMemo{y: y, followTail: follow, saved: true}
	ux.mu.Unlock()
}

func applySessionScrollTransition(st *projectsViewState, prevSessionID, nextSessionID string) (restored bool, targetY float32, followTail bool) {
	ux := chatUXFor(st)
	if prevSessionID != "" && st.ChatScroll != nil {
		prevY := myui.Untrack(func() float32 { return st.ChatScroll.Y() })
		st.mu.Lock()
		prevFollow := st.ChatFollowTail
		st.mu.Unlock()
		ux.mu.Lock()
		ux.scrollBySession[prevSessionID] = sessionScrollMemo{y: prevY, followTail: prevFollow, saved: true}
		ux.mu.Unlock()
	}
	ux.mu.Lock()
	memo, ok := ux.scrollBySession[nextSessionID]
	ux.mu.Unlock()
	if ok && memo.saved && !memo.followTail {
		return true, memo.y, false
	}
	return false, math.MaxFloat32, true
}

// --- #025 Load-earlier scroll anchor compensation ---

func armPrependScrollAnchor(st *projectsViewState, sessionID string) {
	if st == nil || sessionID == "" || st.ChatScroll == nil {
		return
	}
	oldY := myui.Untrack(func() float32 { return st.ChatScroll.Y() })
	oldMaxY := myui.Untrack(func() float32 { return st.ChatScroll.MaxY() })
	st.mu.Lock()
	st.ChatFollowTail = false
	st.mu.Unlock()
	ux := chatUXFor(st)
	ux.mu.Lock()
	ux.prependAnchor = &prependScrollAnchor{
		sessionID: sessionID,
		oldY:      oldY,
		oldMaxY:   oldMaxY,
		armed:     true,
	}
	ux.mu.Unlock()
}

func consumePrependScrollAnchor(st *projectsViewState, newMaxY float32) (float32, bool) {
	ux := chatUXFor(st)
	ux.mu.Lock()
	defer ux.mu.Unlock()
	a := ux.prependAnchor
	if a == nil || !a.armed {
		return 0, false
	}
	delta := newMaxY - a.oldMaxY
	if delta <= 0 {
		return 0, false
	}
	ux.prependAnchor = nil
	return a.oldY + delta, true
}

// --- #032 Exact TurnNavigator Y anchor tracking ---

func recordFeedContentElement(st *projectsViewState, el myui.Element) {
	ux := chatUXFor(st)
	ux.mu.Lock()
	ux.feedContentEl = el
	ux.mu.Unlock()
}

func recordTurnElement(st *projectsViewState, sessionID string, seq int64, el myui.Element) {
	if st == nil || sessionID == "" || seq <= 0 {
		return
	}
	ux := chatUXFor(st)
	ux.mu.Lock()
	m := ux.turnElements[sessionID]
	if m == nil {
		m = make(map[int64]myui.Element)
		ux.turnElements[sessionID] = m
	}
	m[seq] = el
	ux.mu.Unlock()
}

func resolveTurnTargetY(st *projectsViewState, sessionID string, seq int64, fallbackRatio float32) float32 {
	maxY := myui.Untrack(func() float32 { return st.ChatScroll.MaxY() })
	ux := chatUXFor(st)
	ux.mu.Lock()
	el := ux.turnElements[sessionID][seq]
	host := ux.feedContentEl
	ux.mu.Unlock()
	if el.Valid() && host.Valid() {
		relY := el.Bounds().Y - host.Bounds().Y - 16
		if relY < 0 {
			relY = 0
		}
		if maxY > 0 && relY > maxY {
			relY = maxY
		}
		return relY
	}
	return maxY * fallbackRatio
}

// --- #049 Optimistic User Message tracking & rendering ---

func pushOptimisticUserMessage(st *projectsViewState, sessionID, sendKey, text string, attachments []string) string {
	if st == nil || sessionID == "" {
		return ""
	}
	localID := fmt.Sprintf("opt-%d", time.Now().UnixNano())
	ux := chatUXFor(st)
	ux.mu.Lock()
	ux.optimisticMsgs[sessionID] = append(ux.optimisticMsgs[sessionID], optimisticUserMsg{
		localID:     localID,
		sendKey:     sendKey,
		sessionID:   sessionID,
		text:        text,
		attachments: append([]string(nil), attachments...),
		sentAt:      time.Now().UnixMilli(),
		status:      "sending",
	})
	ux.mu.Unlock()
	return localID
}

func markOptimisticUserMessageFailed(st *projectsViewState, sessionID, localID, errMsg string) {
	if st == nil || sessionID == "" || localID == "" {
		return
	}
	ux := chatUXFor(st)
	ux.mu.Lock()
	list := ux.optimisticMsgs[sessionID]
	for i := range list {
		if list[i].localID == localID {
			list[i].status = "failed"
			list[i].errMsg = errMsg
			break
		}
	}
	ux.optimisticMsgs[sessionID] = list
	ux.mu.Unlock()
}

func removeOptimisticUserMessage(st *projectsViewState, sessionID, localID string) {
	if st == nil || sessionID == "" || localID == "" {
		return
	}
	ux := chatUXFor(st)
	ux.mu.Lock()
	list := ux.optimisticMsgs[sessionID]
	out := list[:0]
	for _, m := range list {
		if m.localID != localID {
			out = append(out, m)
		}
	}
	if len(out) == 0 {
		delete(ux.optimisticMsgs, sessionID)
	} else {
		ux.optimisticMsgs[sessionID] = out
	}
	ux.mu.Unlock()
}

func reconcileOptimisticMessages(st *projectsViewState, sessionID string, events []protocol.SessionEvent) {
	if st == nil || sessionID == "" || len(events) == 0 {
		return
	}
	ux := chatUXFor(st)
	ux.mu.Lock()
	list := ux.optimisticMsgs[sessionID]
	if len(list) == 0 {
		ux.mu.Unlock()
		return
	}
	kept := make([]optimisticUserMsg, 0, len(list))
	for _, m := range list {
		if m.status == "failed" {
			kept = append(kept, m)
			continue
		}
		matched := false
		for _, ev := range slices.Backward(events) {
			if ev.Type != protocol.SessionEventTypeUserMessage {
				continue
			}
			if strings.TrimSpace(ev.Text) == strings.TrimSpace(m.text) && (ev.Time == 0 || ev.Time >= m.sentAt-15_000) {
				matched = true
				break
			}
		}
		if !matched {
			kept = append(kept, m)
		}
	}
	if len(kept) == 0 {
		delete(ux.optimisticMsgs, sessionID)
	} else {
		ux.optimisticMsgs[sessionID] = kept
	}
	ux.mu.Unlock()
}

func optimisticMessagesSnapshot(st *projectsViewState, sessionID string) []optimisticUserMsg {
	if st == nil || sessionID == "" {
		return nil
	}
	ux := chatUXFor(st)
	ux.mu.Lock()
	defer ux.mu.Unlock()
	src := ux.optimisticMsgs[sessionID]
	if len(src) == 0 {
		return nil
	}
	return append([]optimisticUserMsg(nil), src...)
}

func renderOptimisticUserBubbles(p components.Palette, s *shell.Shell, st *projectsViewState, opts ChatFeedOptions) {
	msgs := optimisticMessagesSnapshot(st, opts.SessionID)
	if len(msgs) == 0 {
		return
	}
	zh := s != nil && s.Locale == protocol.LocaleZh
	for _, msg := range msgs {
		m := msg
		failed := m.status == "failed"
		borderCol := p.Line
		bgCol := p.Side
		if failed {
			borderCol = p.Berry
			bgCol = p.BadSoft
		}
		myui.Column().
			Label("chat-optimistic-msg-"+m.localID).
			Style(style.Width(style.Percent(100)), style.Align(style.End), style.Gap(4)).
			Children(func() {
				myui.Column().
					Style(
						style.MaxWidth(580),
						style.Padding(8, 12, 8, 12),
						style.Gap(5),
						style.Radius(12),
						style.Background(bgCol),
						style.BorderWidth(1),
						style.BorderColor(borderCol),
					).
					Children(func() {
						if strings.TrimSpace(m.text) != "" {
							myui.Text(m.text).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(14),
								style.LineHeight(1.5),
								style.TextColor(p.Ink),
							)
						}
						myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
							if failed {
								components.Icon("warn", 11, p.Berry)
								errLabel := chatPickLoc(zh, "发送失败", "Send failed")
								if m.errMsg != "" {
									errLabel += " · " + projectsTruncateRunes(m.errMsg, 40)
								}
								myui.Text(errLabel).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11),
									style.TextColor(p.Berry),
								)
								components.ActionButtonWithIcon("retry", chatPickLoc(zh, "重发", "Retry"), components.ButtonSecondary, p).
									Label("chat-optimistic-retry-"+m.localID).
									Style(style.Height(22), style.PaddingX(8)).
									OnClick(func() {
										removeOptimisticUserMessage(st, m.sessionID, m.localID)
										st.sendSessionPromptToSessionRPC(s, opts.Repo, m.sessionID, m.text, m.attachments, false)
									})
								components.CompactIconButton("close", locales.CommonDismiss(), components.CompactToneDefault, p).
									Label("chat-optimistic-dismiss-" + m.localID).
									OnClick(func() {
										removeOptimisticUserMessage(st, m.sessionID, m.localID)
										st.bump(s)
									})
							} else {
								components.Icon("clock", 11, p.Faint)
								myui.Text(chatPickLoc(zh, "发送中…", "Sending…")).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11),
									style.TextColor(p.Faint),
								)
							}
						})
					})
			})
	}
}

// --- #059 Optimistic Permission Resolution ---

func recordOptimisticPermission(st *projectsViewState, sessionID string, req protocol.SessionPermissionRequest, decision protocol.SessionPermissionDecision) {
	if st == nil || req.RequestId == "" {
		return
	}
	ux := chatUXFor(st)
	ux.mu.Lock()
	ux.optimisticPerms[req.RequestId] = optimisticPermNotice{
		requestID: req.RequestId,
		sessionID: sessionID,
		tool:      req.Tool,
		summary:   req.Summary,
		decision:  decision,
		at:        time.Now().UnixMilli(),
	}
	ux.mu.Unlock()
}

func clearOptimisticPermission(st *projectsViewState, requestID string) {
	if st == nil || requestID == "" {
		return
	}
	ux := chatUXFor(st)
	ux.mu.Lock()
	delete(ux.optimisticPerms, requestID)
	ux.mu.Unlock()
}

func renderOptimisticPermStrip(p components.Palette, s *shell.Shell, st *projectsViewState, opts ChatFeedOptions) {
	ux := chatUXFor(st)
	ux.mu.Lock()
	var items []optimisticPermNotice
	now := time.Now().UnixMilli()
	for id, notice := range ux.optimisticPerms {
		if notice.sessionID != opts.SessionID {
			continue
		}
		// Auto-expire once server echoes permission/resolved or after 15s.
		if now-notice.at > 15_000 {
			delete(ux.optimisticPerms, id)
			continue
		}
		echoed := false
		for _, ev := range opts.Events {
			if ev.Type == protocol.SessionEventTypePermissionResolved && ev.Permission != nil && ev.Permission.RequestId == id {
				echoed = true
				break
			}
		}
		if echoed {
			delete(ux.optimisticPerms, id)
			continue
		}
		items = append(items, notice)
	}
	ux.mu.Unlock()
	if len(items) == 0 {
		return
	}
	zh := s != nil && s.Locale == protocol.LocaleZh
	for _, it := range items {
		icon := "ticked"
		col := p.OkInk
		lbl := chatPickLoc(zh, "已允许 · 等待执行", "Allowed · waiting to execute")
		if it.decision == protocol.SessionPermissionDecisionAllowAlways {
			lbl = chatPickLoc(zh, "已总是允许 · 等待执行", "Always allowed · waiting to execute")
		} else if it.decision == protocol.SessionPermissionDecisionDeny {
			icon = "cross"
			col = p.WarnInk
			lbl = chatPickLoc(zh, "已拒绝 · 等待继续", "Denied · waiting to continue")
		}
		if it.tool != "" {
			lbl += " · " + it.tool
		}
		myui.Row().
			Label("chat-perm-optimistic-"+it.requestID).
			Style(
				style.Width(style.Percent(100)),
				style.Padding(5, 10, 5, 10),
				style.Gap(6),
				style.Align(style.Center),
				style.Radius(7),
				style.Background(p.Side),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
			).
			Children(func() {
				components.Icon(icon, 12, col)
				myui.Text(lbl).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11.5),
					style.FontWeight(500),
					style.TextColor(p.Muted),
					style.SingleLine(true),
				)
			})
	}
}

// --- #003 Top Bar Branch + Staged/Unstaged Diff Pill ---

func computeRepoDiffBreakdown(repo *projectRepoEntry) (stagedAdd, stagedDel, unstagedAdd, unstagedDel, stagedCount, unstagedCount int) {
	if repo == nil {
		return
	}
	for _, ch := range repo.Changes {
		if ch.Staged {
			stagedCount++
			stagedAdd += ch.Added
			stagedDel += ch.Removed
		} else {
			unstagedCount++
			unstagedAdd += ch.Added
			unstagedDel += ch.Removed
		}
	}
	return
}

func renderTopBarDiffStatPill(p components.Palette, s *shell.Shell, st *projectsViewState, repo *projectRepoEntry) {
	if repo == nil || len(repo.Changes) == 0 {
		return
	}
	sAdd, sDel, uAdd, uDel, sCnt, uCnt := computeRepoDiffBreakdown(repo)
	totAdd := sAdd + uAdd
	totDel := sDel + uDel
	zh := s != nil && s.Locale == protocol.LocaleZh
	var tip string
	if zh {
		tip = fmt.Sprintf("已暂存 %d 文件 (+%d -%d) / 未暂存 %d 文件 (+%d -%d) · 点击查看变更", sCnt, sAdd, sDel, uCnt, uAdd, uDel)
	} else {
		tip = fmt.Sprintf("Staged %d (+%d -%d) / Unstaged %d (+%d -%d) · Click to inspect", sCnt, sAdd, sDel, uCnt, uAdd, uDel)
	}
	myui.ButtonBase().
		Label("header-diff-stat-pill").
		Tooltip(tip).
		Style(
			style.Direction(style.Horizontal),
			style.Height(22),
			style.PaddingX(7),
			style.Gap(4),
			style.Align(style.Center),
			style.Radius(6),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Cursor(style.CursorPointer),
			style.NoShrink(true),
			style.Hover(style.Background(p.Hover)),
		).
		OnClick(func() {
			st.refreshRepoDiskState(repo)
			st.switchRightHubTab(s, rightTabChanges, false)
		}).
		Children(func() {
			if totAdd > 0 || totDel > 0 {
				if totAdd > 0 {
					myui.Textf("+%d", totAdd).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.FontWeight(500), style.TextColor(p.OkInk), style.SingleLine(true))
				}
				if totDel > 0 {
					myui.Textf("-%d", totDel).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.FontWeight(500), style.TextColor(p.Berry), style.SingleLine(true))
				}
			} else {
				myui.Textf("%d", len(repo.Changes)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Muted), style.SingleLine(true))
			}
		})
}
