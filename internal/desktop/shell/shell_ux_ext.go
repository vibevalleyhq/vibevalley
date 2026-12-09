package shell

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/platform/updater"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

const (
	// Responsive breakpoints (#084): preserve main reading width >= 520px on narrow windows.
	ResponsiveCollapseRightPaneWidth = float32(1080)
	ResponsiveCompactRailWidth       = float32(860)
	ResponsiveMinMainReadingWidth    = float32(520)
	fullRailWidth                    = float32(76)
	compactRailWidth                 = float32(52)
)

// ResponsiveLayout describes adaptive window layout flags derived from the current viewport width.
type ResponsiveLayout struct {
	WindowWidth           float32
	AutoCollapseRightPane bool
	CompactRail           bool
	RailWidth             float32
}

// ResponsiveLayoutForWidth computes responsive layout decisions for a given viewport width in DIPs.
func ResponsiveLayoutForWidth(windowW float32) ResponsiveLayout {
	compact := isCompactRailWidth(windowW)
	railW := fullRailWidth
	if compact {
		railW = compactRailWidth
	}
	return ResponsiveLayout{
		WindowWidth:           windowW,
		AutoCollapseRightPane: shouldAutoCollapseRightPane(windowW),
		CompactRail:           compact,
		RailWidth:             railW,
	}
}

func shouldAutoCollapseRightPane(windowW float32) bool {
	return windowW > 0 && windowW < ResponsiveCollapseRightPaneWidth
}
func isCompactRailWidth(windowW float32) bool {
	return windowW > 0 && windowW < ResponsiveCompactRailWidth
}
func readWindowWidth(sz myui.Reader[myui.Size]) float32 {
	if sz == nil {
		return 0
	}
	return sz.Get().Width
}

// NotifyUndo pushes an actionable toast with an Undo button to the shell's ToastStack
// and triggers a chrome refresh. Clicking the undo button dismisses the toast and invokes
// onUndo at most once.
func (s *Shell) NotifyUndo(title, body, undoLabel string, ttl time.Duration, onUndo func()) {
	if s == nil || s.Toasts == nil {
		return
	}
	title, body, undoLabel = strings.TrimSpace(title), strings.TrimSpace(body), strings.TrimSpace(undoLabel)
	if undoLabel == "" {
		if s.LocaleCode() == "en" {
			undoLabel = "Undo"
		} else {
			undoLabel = "撤销"
		}
	}
	if ttl <= 0 {
		ttl = 5 * time.Second
	}
	s.Toasts.PushWithAction(time.Now(), title, body, components.TagToneNeutral, ttl, undoLabel, onUndo)
	s.BumpChrome()
}

func (s *Shell) initUXState(loaded shellLayoutPrefs, ok bool) {
	sw, rw := defaultSidebarWidth, defaultRightPaneWidth
	if ok {
		sw, rw = clampSidebarWidth(loaded.SidebarWidth), clampRightPaneWidth(loaded.RightPaneWidth)
	}
	s.sidebarWidth, s.rightPaneWidth = sw, rw
	s.SidebarWidthSig = myui.NewSignal[float32](sw)
	s.RightPaneWidthSig = myui.NewSignal[float32](rw)
	s.FocusTargetSig = myui.NewSignal[string]("")
	s.ReconnectCountdownSig = myui.NewSignal[int](0)
	s.lastFocusByRoute = map[RouteID]string{
		RouteProjects: "chat-composer-input",
		RouteChannels: "channel-composer-input",
	}
}

func (s *Shell) scheduleLayoutPrefsSaveLocked() {
	if strings.TrimSpace(s.prefsDir) == "" {
		return
	}
	if s.prefsSaveTimer != nil {
		s.prefsSaveTimer.Stop()
	}
	s.prefsSaveTimer = time.AfterFunc(250*time.Millisecond, func() { s.saveLayoutPrefs() })
}

func (s *Shell) syncSidebarWidth(width float32) {
	s.syncWidthField(&s.sidebarWidth, clampSidebarWidth(width))
}
func (s *Shell) syncRightPaneWidth(width float32) {
	s.syncWidthField(&s.rightPaneWidth, clampRightPaneWidth(width))
}
func (s *Shell) syncWidthField(dst *float32, w float32) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if *dst != w {
		*dst = w
		s.scheduleLayoutPrefsSaveLocked()
	}
	s.mu.Unlock()
}

func (s *Shell) flushLayoutPrefs() {
	if s == nil {
		return
	}
	s.mu.Lock()
	pending := s.prefsSaveTimer != nil
	if s.prefsSaveTimer != nil {
		s.prefsSaveTimer.Stop()
		s.prefsSaveTimer = nil
	}
	s.mu.Unlock()
	if pending {
		s.saveLayoutPrefs()
	}
}

// --- #036: Route focus tracking & restoration ---

func defaultFocusControlForRoute(route RouteID) string {
	switch route {
	case RouteProjects:
		return "chat-composer-input"
	case RouteChannels:
		return "channel-composer-input"
	default:
		return ""
	}
}

// RecordRouteFocus records the last focused control label for a top-level route.
func (s *Shell) RecordRouteFocus(route RouteID, controlID string) {
	controlID = strings.TrimSpace(controlID)
	if s == nil || controlID == "" {
		return
	}
	s.mu.Lock()
	if s.lastFocusByRoute == nil {
		s.lastFocusByRoute = make(map[RouteID]string)
	}
	s.lastFocusByRoute[route] = controlID
	s.mu.Unlock()
}

// LastRouteFocus returns the remembered control label for route (falling back to the route's default composer).
func (s *Shell) LastRouteFocus(route RouteID) string {
	if s == nil {
		return defaultFocusControlForRoute(route)
	}
	s.mu.RLock()
	lbl := s.lastFocusByRoute[route]
	s.mu.RUnlock()
	if lbl == "" {
		return defaultFocusControlForRoute(route)
	}
	return lbl
}

// BindRouteFocus binds an input/control element to the shell's route-focus restoration signal
// and records its controlID whenever it gains focus.
func (s *Shell) BindRouteFocus(route RouteID, controlID string, el myui.Element) myui.Element {
	if s == nil || s.FocusTargetSig == nil || controlID == "" {
		return el
	}
	return el.FocusBind(s.FocusTargetSig, controlID).OnFocus(func(focused bool) {
		if focused {
			s.RecordRouteFocus(route, controlID)
		}
	})
}

// PendingFocusRestore reports whether a focus restore target is waiting for route.
func (s *Shell) PendingFocusRestore(route RouteID) (string, bool) {
	if s == nil {
		return "", false
	}
	s.mu.RLock()
	ok := s.pendingFocusRoute == route && s.pendingFocusTarget != ""
	target := s.pendingFocusTarget
	s.mu.RUnlock()
	return target, ok
}

// ConsumeFocusRestore reads and clears the pending focus restore target for route.
func (s *Shell) ConsumeFocusRestore(route RouteID) string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	target := ""
	if s.pendingFocusRoute == route && s.pendingFocusTarget != "" {
		target = s.pendingFocusTarget
		s.pendingFocusRoute, s.pendingFocusTarget = "", ""
	}
	s.mu.Unlock()
	return target
}

func (s *Shell) onRouteNavigated(prevRoute, nextRoute RouteID) {
	if s == nil || prevRoute == nextRoute {
		return
	}
	s.mu.Lock()
	if s.lastFocusByRoute == nil {
		s.lastFocusByRoute = make(map[RouteID]string)
	}
	if prevDef := defaultFocusControlForRoute(prevRoute); prevDef != "" && s.lastFocusByRoute[prevRoute] == "" {
		s.lastFocusByRoute[prevRoute] = prevDef
	}
	target := ""
	if nextRoute == RouteProjects || nextRoute == RouteChannels {
		target = s.lastFocusByRoute[nextRoute]
		if target == "" {
			target = defaultFocusControlForRoute(nextRoute)
		}
		s.pendingFocusRoute, s.pendingFocusTarget = nextRoute, target
	} else {
		s.pendingFocusRoute, s.pendingFocusTarget = "", ""
	}
	hook := s.OnRouteFocusRestore
	focusSig := s.FocusTargetSig
	s.mu.Unlock()

	if focusSig != nil {
		focusSig.Set(target)
	}
	if target != "" && hook != nil {
		hook(nextRoute, target)
	}
}

// --- #037: Expanded Cmd+K Command Palette workbench actions ---

func (s *Shell) workbenchActionCommands() []widgets.CommandItem {
	isEn := s.LocaleCode() == "en"
	pick := func(zh, en string) string {
		if isEn {
			return en
		}
		return zh
	}
	catAction, catApp := pick("动作", "Actions"), pick("应用", "App")
	return []widgets.CommandItem{
		{
			ID: "action-new-chat", Title: pick("新建对话", "New Chat"), Category: catAction, Icon: "add",
			Shortcut: FormatShortcut("Cmd+N"),
			Keywords: []string{"new", "chat", "session", "conversation", "新建", "对话", "会话"},
			Action: func() {
				s.invokeHook(func() func() { return s.OnNewChat }, func() { s.Navigate(string(RouteProjects)) })
			},
		},
		{
			ID: "action-share-card", Title: pick("生成当前回复分享卡片", "Create Share Card"), Category: catAction, Icon: "image",
			Keywords: []string{"share", "card", "watermark", "export", "png", "分享", "卡片", "水印"},
			Action:   func() { s.invokeHook(func() func() { return s.OnCreateShareCard }, nil) },
		},
		{
			ID: "action-clear-outbox", Title: pick("清理渠道未投递消息", "Clear Connector Outbox"), Category: catAction, Icon: "delete",
			Keywords: []string{"clear", "outbox", "connector", "queue", "wechat", "feishu", "清理", "待发", "未投递", "渠道"},
			Action: func() {
				s.invokeHook(func() func() { return s.OnClearOutbox }, func() { s.Navigate(string(RouteSettings) + "/connectors") })
			},
		},
		{
			ID: "action-compact-context", Title: pick("压缩当前上下文", "Compact Context"), Category: catAction, Icon: "collapse",
			Keywords: []string{"compact", "context", "token", "memory", "压缩", "上下文"},
			Action:   func() { s.invokeHook(func() func() { return s.OnCompactContext }, nil) },
		},
		{
			ID: "action-check-updates", Title: pick("检查更新", "Check for Updates"), Category: catApp, Icon: "update",
			Keywords: []string{"update", "upgrade", "version", "release", "检查", "更新", "版本"},
			Action: func() {
				snap := s.CheckForUpdates()
				switch snap.Phase {
				case updater.UpdateReady:
					s.NotifyInfo(pick("新版本已就绪", "Update ready"), fmt.Sprintf(pick("v%s 已下载，可随时重启安装", "v%s is ready to install"), snap.NextVersion))
				case updater.UpdateDisabled:
					s.NotifyInfo(pick("检查更新", "Updates"), pick("当前未配置更新源", "No update feed configured"))
				default:
					s.NotifyInfo(pick("正在检查更新", "Checking for updates"), fmt.Sprintf(pick("当前版本 v%s", "Current version v%s"), snap.CurrentVersion))
				}
			},
		},
	}
}

// --- #009 & #092: NavRail unread mention/approval badges, top-3 tooltips & background session indicator ---

type navBadgeInfo struct {
	Count        int
	Urgent       bool
	AmberBadge   bool
	WorkingDot   bool
	BadgeLabel   string
	TooltipLines []string
}

func truncateRunes(s string, maxLen int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	if maxLen <= 1 {
		return string(runes[:maxLen])
	}
	return string(runes[:maxLen-1]) + "..."
}

func isUrgentInboxKind(k protocol.InboxKind) bool {
	switch k {
	case protocol.InboxKindMention, protocol.InboxKindAsk, protocol.InboxKindCronAsk,
		protocol.InboxKindReview, protocol.InboxKindConflict:
		return true
	default:
		return false
	}
}

func formatInboxPreviewLine(it protocol.InboxItem, isEn bool) string {
	tag := ""
	switch it.Kind {
	case protocol.InboxKindMention:
		tag = "@"
	case protocol.InboxKindAsk, protocol.InboxKindCronAsk:
		tag = "[审批] "
		if isEn {
			tag = "[Approve] "
		}
	case protocol.InboxKindReview:
		tag = "[审查] "
		if isEn {
			tag = "[Review] "
		}
	}
	who := strings.TrimSpace(it.Who)
	text := strings.TrimSpace(it.Words.Title)
	if text == "" {
		text = strings.TrimSpace(it.Text)
	}
	if who != "" && text != "" {
		return truncateRunes(fmt.Sprintf("%s%s: %s", tag, who, text), 48)
	}
	if text != "" {
		return truncateRunes(tag+text, 48)
	}
	return truncateRunes(tag+who, 48)
}

func formatChannelUnreadLines(collab *protocol.CollabSlice, limit int) []string {
	if limit <= 0 || collab == nil || len(collab.ChannelSummary.UnreadUnder) == 0 {
		return nil
	}
	chTitles := map[string]string{}
	if collab.Chat != nil {
		for _, ch := range collab.Chat.Channels {
			lbl := strings.TrimSpace(ch.Title)
			if lbl == "" && ch.Name != nil {
				lbl = strings.TrimSpace(*ch.Name)
			}
			if lbl != "" {
				chTitles[ch.Id] = lbl
			}
		}
	}
	type chUnread struct {
		id    string
		count int64
	}
	var unreadList []chUnread
	for id, n := range collab.ChannelSummary.UnreadUnder {
		if n > 0 {
			unreadList = append(unreadList, chUnread{id: id, count: n})
		}
	}
	sort.Slice(unreadList, func(i, j int) bool {
		if unreadList[i].count != unreadList[j].count {
			return unreadList[i].count > unreadList[j].count
		}
		return unreadList[i].id < unreadList[j].id
	})
	var lines []string
	for _, u := range unreadList {
		if len(lines) >= limit {
			break
		}
		name := chTitles[u.id]
		if name == "" {
			name = u.id
		}
		lines = append(lines, fmt.Sprintf("#%s (%d)", truncateRunes(name, 28), u.count))
	}
	return lines
}

func (s *Shell) navBadgeForRoute(route RouteID) navBadgeInfo {
	if s == nil || s.Bridge == nil {
		return navBadgeInfo{}
	}
	isEn := s.LocaleCode() == "en"
	inbox, collab, sessions := s.Bridge.Inbox(), s.Bridge.Collab(), s.Bridge.Sessions()

	switch route {
	case RouteChannels:
		unreadChat := 0
		if collab != nil && collab.ChannelSummary.UnreadTotal > 0 {
			unreadChat = int(collab.ChannelSummary.UnreadTotal)
		}
		var lines []string
		urgent, mentionCount := false, 0
		if inbox != nil {
			for _, it := range inbox.Items {
				if it.Kind == protocol.InboxKindMention || it.Target.Kind == protocol.InboxTargetKindChat {
					urgent = true
					mentionCount++
					if len(lines) < 3 {
						lines = append(lines, formatInboxPreviewLine(it, isEn))
					}
				}
			}
		}
		lines = append(lines, formatChannelUnreadLines(collab, 3-len(lines))...)
		count := unreadChat
		if count == 0 && mentionCount > 0 {
			count = mentionCount
		}
		return navBadgeInfo{Count: count, Urgent: urgent, BadgeLabel: "nav-badge-channels", TooltipLines: lines}

	case RouteBoard:
		if inbox == nil || len(inbox.Items) == 0 {
			return navBadgeInfo{}
		}
		urgent := false
		var urgentItems, normalItems []protocol.InboxItem
		for _, it := range inbox.Items {
			if isUrgentInboxKind(it.Kind) {
				urgent = true
				urgentItems = append(urgentItems, it)
			} else {
				normalItems = append(normalItems, it)
			}
		}
		ordered := append(urgentItems, normalItems...)
		var lines []string
		for i := 0; i < len(ordered) && i < 3; i++ {
			if ln := formatInboxPreviewLine(ordered[i], isEn); ln != "" {
				lines = append(lines, ln)
			}
		}
		return navBadgeInfo{Count: len(inbox.Items), Urgent: urgent, BadgeLabel: "nav-badge-inbox", TooltipLines: lines}

	case RouteProjects:
		return s.projectsRailBadge(sessions, inbox, isEn)
	default:
		return navBadgeInfo{}
	}
}

func (s *Shell) projectsRailBadge(sessions *protocol.SessionsSlice, inbox *protocol.InboxSlice, isEn bool) navBadgeInfo {
	approvalIDs := map[string]bool{}
	var approvalLines, workingLines []string
	workingCount := 0

	if sessions != nil {
		for _, sess := range sessions.Sessions {
			name := strings.TrimSpace(sess.Name)
			if name == "" {
				name = string(sess.Id)
			}
			isWait := sess.Phase.Tag == protocol.PhaseKindWorking &&
				sess.Phase.Working != nil &&
				sess.Phase.Working.Doing.Action == protocol.SessionActionWait
			if isWait {
				approvalIDs[string(sess.Id)] = true
				if len(approvalLines) < 3 {
					prefix := "[待审批] "
					if isEn {
						prefix = "[Approve] "
					}
					approvalLines = append(approvalLines, prefix+truncateRunes(name, 34))
				}
				continue
			}
			if sess.Phase.Tag == protocol.PhaseKindWorking {
				workingCount++
				if len(workingLines) < 3 {
					detail := strings.TrimSpace(sess.PhaseText)
					if detail == "" && sess.Phase.Working != nil {
						detail = strings.TrimSpace(sess.Phase.Working.Doing.Label)
					}
					if detail != "" {
						workingLines = append(workingLines, truncateRunes(fmt.Sprintf("%s: %s", name, detail), 48))
					} else if isEn {
						workingLines = append(workingLines, fmt.Sprintf("%s (working)", truncateRunes(name, 34)))
					} else {
						workingLines = append(workingLines, fmt.Sprintf("%s（运行中）", truncateRunes(name, 34)))
					}
				}
			}
		}
	}
	if inbox != nil {
		for _, it := range inbox.Items {
			if (it.Kind == protocol.InboxKindAsk || it.Kind == protocol.InboxKindCronAsk) &&
				it.Target.Kind == protocol.InboxTargetKindSession && it.Target.Session != nil {
				sid := string(it.Target.Session.Id)
				if !approvalIDs[sid] {
					approvalIDs[sid] = true
					if len(approvalLines) < 3 {
						approvalLines = append(approvalLines, formatInboxPreviewLine(it, isEn))
					}
				}
			}
		}
	}
	if len(approvalIDs) > 0 {
		return navBadgeInfo{Count: len(approvalIDs), AmberBadge: true, BadgeLabel: "nav-projects-approval-badge", TooltipLines: approvalLines}
	}
	if workingCount > 0 {
		return navBadgeInfo{WorkingDot: true, BadgeLabel: "nav-projects-working-dot", TooltipLines: workingLines}
	}
	return navBadgeInfo{}
}

func buildNavTooltip(baseTitle string, info navBadgeInfo) string {
	if len(info.TooltipLines) == 0 {
		return baseTitle
	}
	return baseTitle + "\n" + strings.Join(info.TooltipLines, "\n")
}

func (s *Shell) heroTooltip(baseTitle string) string {
	return buildNavTooltip(baseTitle, s.navBadgeForRoute(RouteBoard))
}

func renderRailBadge(info navBadgeInfo, compact bool, p components.Palette) {
	topOff, rightOff := float32(2), float32(4)
	if compact {
		topOff, rightOff = 1, 1
	}
	if info.Count > 0 {
		badgeText := fmt.Sprintf("%d", info.Count)
		if info.Count > 99 {
			badgeText = "99+"
		}
		bg, fg := p.Wheat, p.BarkDark
		if info.Urgent {
			bg, fg = p.Accent, p.OnAccent
		} else if info.AmberBadge {
			bg, fg = p.Wheat, p.WarnInk
		}
		myui.Box().Label(info.BadgeLabel).Style(
			style.Position(style.Absolute), style.Top(topOff), style.Right(rightOff),
			style.Height(16), style.MinWidth(16), style.PaddingX(4), style.Radius(8),
			style.Align(style.Center), style.Justify(style.Center),
			style.Background(bg), style.BorderWidth(1), style.BorderColor(p.Rail),
		).Children(func() {
			myui.Text(badgeText).Style(
				style.Font(components.DefaultTypography.Sans), style.FontSize(components.DefaultTypography.Size2XS.Size),
				style.FontWeight(500), style.FontFeatures("tnum"), style.TextColor(fg), style.SingleLine(true),
			)
		})
		return
	}
	if info.WorkingDot {
		myui.Box().Label(info.BadgeLabel).Style(
			style.Position(style.Absolute), style.Top(topOff+2), style.Right(rightOff+2),
			style.Width(9), style.Height(9), style.Radius(5),
			style.Background(p.Leaf), style.BorderWidth(1.5), style.BorderColor(p.Rail),
		)
	}
}

// --- #076: Graceful disconnect/reconnect bottom banner with countdown & Retry Now ---

func reconnectBackoffSeconds(attempt int) int {
	steps := []int{5, 10, 15, 30}
	if attempt <= 1 {
		return steps[0]
	}
	if attempt-1 >= len(steps) {
		return steps[len(steps)-1]
	}
	return steps[attempt-1]
}

// ReconnectCountdownSeconds returns the remaining seconds before the next automatic reconnect attempt.
func (s *Shell) ReconnectCountdownSeconds() int {
	if s == nil || s.ReconnectCountdownSig == nil {
		return 0
	}
	return s.ReconnectCountdownSig.Peek()
}

func (s *Shell) invokeHook(get func() func(), fallback func()) {
	s.mu.RLock()
	fn := get()
	s.mu.RUnlock()
	if fn != nil {
		fn()
	} else if fallback != nil {
		fallback()
	}
}

func (s *Shell) onConnStatusChanged(status bridge.ConnectionStatus) {
	if s == nil {
		return
	}
	switch status {
	case bridge.ConnReady:
		s.mu.Lock()
		s.reconnectAttempt = 0
		s.reconnectNextAt = time.Time{}
		s.mu.Unlock()
		if s.ReconnectCountdownSig != nil && s.ReconnectCountdownSig.Peek() != 0 {
			s.ReconnectCountdownSig.Set(0)
		}
	case bridge.ConnFailed:
		s.mu.Lock()
		secs := 0
		if s.reconnectNextAt.IsZero() || !time.Now().Before(s.reconnectNextAt) {
			s.reconnectAttempt++
			secs = reconnectBackoffSeconds(s.reconnectAttempt)
			s.reconnectNextAt = time.Now().Add(time.Duration(secs) * time.Second)
		} else {
			secs = max(1, int(time.Until(s.reconnectNextAt).Seconds()+0.5))
		}
		startLoop := !s.reconnectLoopActive && platform.IsAppRunning() && s.Host != nil && s.Host.MainWindow() != nil
		if startLoop {
			s.reconnectLoopActive = true
			if s.tasks == nil {
				s.tasks = kitcore.NewTaskGroup(context.Background())
			}
		}
		tg := s.tasks
		s.mu.Unlock()

		if s.ReconnectCountdownSig != nil {
			s.ReconnectCountdownSig.Set(secs)
		}
		if startLoop && tg != nil {
			tg.Go("shell-reconnect-countdown", s.runReconnectCountdownLoop)
		}
	case bridge.ConnReconnecting:
		if s.ReconnectCountdownSig != nil && s.ReconnectCountdownSig.Peek() != 0 {
			s.ReconnectCountdownSig.Set(0)
		}
	}
}

func (s *Shell) runReconnectCountdownLoop(ctx context.Context) {
	defer func() {
		s.mu.Lock()
		s.reconnectLoopActive = false
		s.mu.Unlock()
	}()
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if s.Bridge == nil {
				return
			}
			st, _ := s.Bridge.Status()
			if st == bridge.ConnReady {
				s.Host.Update(func() {
					if s.ReconnectCountdownSig != nil {
						s.ReconnectCountdownSig.Set(0)
					}
				})
				return
			}
			if st != bridge.ConnFailed {
				continue
			}
			s.mu.RLock()
			nextAt := s.reconnectNextAt
			s.mu.RUnlock()
			rem := int(time.Until(nextAt).Seconds() + 0.5)
			s.Host.Update(func() {
				if s.ReconnectCountdownSig != nil {
					s.ReconnectCountdownSig.Set(max(0, rem))
				}
				if rem <= 0 {
					s.Reconnect()
				}
			})
		}
	}
}

func (s *Shell) renderReconnectBanner(p components.Palette) {
	connStatus := s.ConnSig.Get()
	if connStatus != bridge.ConnFailed && connStatus != bridge.ConnReconnecting {
		return
	}
	countdown := 0
	if s.ReconnectCountdownSig != nil {
		countdown = s.ReconnectCountdownSig.Get()
	}
	_, connErr := s.Bridge.Status()
	isEn := s.LocaleCode() == "en"
	headline := s.formatReconnectHeadline(connStatus, connErr, countdown, isEn)
	retryNowLabel, bg, fg, iconName := "立即重试", p.BadSoft, p.Berry, "warn"
	if isEn {
		retryNowLabel = "Retry Now"
	}
	if connStatus == bridge.ConnReconnecting {
		bg, fg, iconName = p.WarnSoft, p.WarnInk, "refresh"
	}

	myui.Row().Label("connection-lost-banner").Style(
		style.Width(style.Percent(100)), style.MinWidth(0), style.NoShrink(true),
		style.Align(style.Center), style.Gap(10), style.Padding(8, 14),
		style.Background(bg), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line),
		components.DefaultMotion.Transition(components.MotionFast, components.DefaultMotion.Out, func(tr *myui.Transition) {
			tr.Opacity, tr.Position = true, true
		}),
	).Children(func() {
		components.Icon(iconName, 14, fg)
		components.EllipsisText(
			headline, style.Grow(1), style.MinWidth(0),
			style.Font(components.DefaultTypography.Sans), style.FontSize(components.DefaultTypography.SizeXS.Size),
			style.FontWeight(components.FontWeightMedium), style.TextColor(fg),
		)
		components.ActionButtonWithIcon("retry", retryNowLabel, components.ButtonSecondary, p).
			Label("reconnect-retry-now").OnClick(func() { s.Reconnect() })
		components.ActionButton(locales.WebBasePlaceSettingsLabel(), components.ButtonGhost, p).
			OnClick(func() { s.Navigate(string(RouteSettings) + "/remote") })
	})
}

func (s *Shell) formatReconnectHeadline(st bridge.ConnectionStatus, connErr string, countdown int, isEn bool) string {
	if st == bridge.ConnReconnecting {
		if isEn {
			return "Reconnecting to local service... Draft preserved locally"
		}
		return "正在重新连接本地服务…草稿已本地保留"
	}
	base := formatConnLostMessage(s.Locale, connErr)
	if isEn {
		if countdown > 0 {
			return fmt.Sprintf("%s · Retrying in %ds · Draft preserved", base, countdown)
		}
		return base + " · Draft preserved"
	}
	if countdown > 0 {
		return fmt.Sprintf("%s · %ds 后自动重试 · 草稿已本地保留", base, countdown)
	}
	return base + " · 草稿已本地保留"
}
