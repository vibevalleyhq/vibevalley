package projects

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type chatFeedRowKind uint8

const (
	chatFeedRowLoadEarlier chatFeedRowKind = iota
	chatFeedRowStep
	chatFeedRowEditGroup
	chatFeedRowProcessHeader
	chatFeedRowNextSteps
	chatFeedRowOptimisticMsg
	chatFeedRowSubagentTranscript
	chatFeedRowWorking
)

// chatFeedRowItem is a strictly comparable value struct passed to myui.List so
// MyGo's sameItem comparison uses O(1) Go == and preserves unchanged mounted rows.
type chatFeedRowItem struct {
	Key             string
	SessionID       string
	Kind            chatFeedRowKind
	Seq             int64
	LocalID         string
	ContentSig      uint64
	Expanded        bool
	OutputExpanded  bool
	Copied          bool
	OutputCopied    bool
	Denied          bool
	DurationMs      int64
	Trailing        bool
	Streaming       bool
	Working         bool
	SpineEnabled    bool
	SpineAbove      bool
	SpineBelow      bool
	SpineActive     bool
	HasTaskHud      bool
	LoadingEarlier  bool
	Verbose         bool
	Zh              bool
	ActiveRuntime   string
	RepoID          string
	WorkSummaryText string
	WorkStartMs     int64
	HeaderIcon      string
	HeaderLabel     string
}

type chatFeedPayloadCache struct {
	opts            ChatFeedOptions
	entries         []ChatFeedEntry
	entryByKey      map[string]ChatFeedEntry
	editGroupsByKey map[string][]ChatFeedEntry
	lastUserBySeq   map[int64]*protocol.SessionEvent
	optByID         map[string]optimisticUserMsg
	rowIndexBySeq   map[int64]int
	rows            []chatFeedRowItem
}

type sessionScrollMemo struct {
	rowKey     string
	rowIndex   int
	followTail bool
	saved      bool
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
	chatList           *myui.ListElement[chatFeedRowItem, string]
	feedWidth          float32
	lastListSessionID  string
	lastListRows       []chatFeedRowItem
	payload            *chatFeedPayloadCache
	optimisticMsgs     map[string][]optimisticUserMsg
	optimisticPerms    map[string]optimisticPermNotice
	retryDeadlines     map[retryKey]time.Time
	selectionText      string
	selectionSource    string
	selectionSessionID string
	selectionShareReq  ShareCardRequest
	quoteText          string
	quoteSource        string
	quoteSessionID     string
}

func newChatUXState() *chatUXState {
	return &chatUXState{
		scrollBySession: make(map[string]sessionScrollMemo),
		optimisticMsgs:  make(map[string][]optimisticUserMsg),
		optimisticPerms: make(map[string]optimisticPermNotice),
		retryDeadlines:  make(map[retryKey]time.Time),
	}
}

func chatUXFor(pg *Page) *chatUXState {
	if pg == nil {
		return newChatUXState()
	}
	pg.mu.Lock()
	if pg.chatUX == nil {
		pg.chatUX = newChatUXState()
	}
	ux := pg.chatUX
	pg.mu.Unlock()
	return ux
}

func setChatFeedList(pg *Page, list *myui.ListElement[chatFeedRowItem, string]) {
	if pg == nil {
		return
	}
	ux := chatUXFor(pg)
	ux.mu.Lock()
	ux.chatList = list
	ux.mu.Unlock()
}

func clearChatFeedList(pg *Page, list *myui.ListElement[chatFeedRowItem, string]) {
	if pg == nil {
		return
	}
	ux := chatUXFor(pg)
	ux.mu.Lock()
	if ux.chatList == list {
		ux.chatList = nil
	}
	ux.mu.Unlock()
}

func setChatFeedWidth(pg *Page, w float32) {
	if pg == nil || w <= 0 {
		return
	}
	ux := chatUXFor(pg)
	ux.mu.Lock()
	ux.feedWidth = w
	ux.mu.Unlock()
}

func chatFeedMarkdownWidth(pg *Page) float32 {
	if pg == nil {
		return 760
	}
	ux := chatUXFor(pg)
	ux.mu.Lock()
	w := ux.feedWidth
	ux.mu.Unlock()
	if w <= 0 {
		return 760
	}
	return min(float32(760), max(float32(200), w-48))
}

func setChatFeedPayload(pg *Page, payload *chatFeedPayloadCache) {
	if pg == nil {
		return
	}
	ux := chatUXFor(pg)
	ux.mu.Lock()
	ux.payload = payload
	ux.mu.Unlock()
}

func getChatFeedPayload(pg *Page) *chatFeedPayloadCache {
	if pg == nil {
		return nil
	}
	ux := chatUXFor(pg)
	ux.mu.Lock()
	p := ux.payload
	ux.mu.Unlock()
	return p
}

func saveSessionScrollMemo(pg *Page, sessionID string) {
	if pg == nil || sessionID == "" {
		return
	}
	ux := chatUXFor(pg)
	ux.mu.Lock()
	list := ux.chatList
	var rows []chatFeedRowItem
	if ux.payload != nil && ux.payload.opts.SessionID == sessionID {
		rows = ux.payload.rows
	}
	ux.mu.Unlock()
	if list == nil || !list.Valid() {
		return
	}
	atEnd := myui.Untrack(func() bool { return list.AtEnd() })
	first, _ := list.Visible()
	memo := sessionScrollMemo{
		rowIndex:   first,
		followTail: atEnd,
		saved:      true,
	}
	if first >= 0 && first < len(rows) {
		memo.rowKey = rows[first].Key
	}
	ux.mu.Lock()
	ux.scrollBySession[sessionID] = memo
	ux.mu.Unlock()
}

func applyChatListSessionTransition(
	pg *Page,
	list *myui.ListElement[chatFeedRowItem, string],
	rows []chatFeedRowItem,
) {
	if pg == nil || list == nil || !list.Valid() || len(rows) == 0 {
		return
	}
	nextSess := rows[0].SessionID
	ux := chatUXFor(pg)
	ux.mu.Lock()
	prevSess := ux.lastListSessionID
	prevRows := ux.lastListRows
	ux.lastListRows = rows
	if prevSess == nextSess {
		ux.mu.Unlock()
		return
	}
	_, prevAlreadySaved := ux.scrollBySession[prevSess]
	ux.lastListSessionID = nextSess
	memo, hasMemo := ux.scrollBySession[nextSess]
	ux.mu.Unlock()

	if prevSess != "" && !prevAlreadySaved && len(prevRows) > 0 {
		atEnd := myui.Untrack(func() bool { return list.AtEnd() })
		first, _ := list.Visible()
		m := sessionScrollMemo{rowIndex: first, followTail: atEnd, saved: true}
		if first >= 0 && first < len(prevRows) {
			m.rowKey = prevRows[first].Key
		}
		ux.mu.Lock()
		ux.scrollBySession[prevSess] = m
		ux.mu.Unlock()
	}

	pg.mu.Lock()
	pg.lastFeedScrollSession = nextSess
	pg.ChatFollowTail = !hasMemo || !memo.saved || memo.followTail
	pg.mu.Unlock()

	if hasMemo && memo.saved && !memo.followTail {
		targetIdx := min(max(0, memo.rowIndex), len(rows)-1)
		if memo.rowKey != "" {
			for i := range rows {
				if rows[i].Key == memo.rowKey {
					targetIdx = i
					break
				}
			}
		}
		list.HoldPlace()
		list.ScrollTo(targetIdx, style.Start)
		return
	}
	list.ScrollToEnd()
}

func scrollChatListToEnd(pg *Page) {
	if pg == nil {
		return
	}
	ux := chatUXFor(pg)
	ux.mu.Lock()
	list := ux.chatList
	ux.mu.Unlock()
	if list != nil && list.Valid() {
		list.ScrollToEnd()
	}
}

func holdChatFeedPlace(pg *Page) {
	if pg == nil {
		return
	}
	ux := chatUXFor(pg)
	ux.mu.Lock()
	list := ux.chatList
	ux.mu.Unlock()
	if list != nil && list.Valid() {
		list.HoldPlace()
	}
}

func scrollChatFeedToTurn(pg *Page, sessionID string, seq int64, fallbackEntryIndex int) {
	if pg == nil {
		return
	}
	ux := chatUXFor(pg)
	ux.mu.Lock()
	list := ux.chatList
	payload := ux.payload
	ux.mu.Unlock()
	if list == nil || !list.Valid() || payload == nil || len(payload.rows) == 0 {
		return
	}
	targetIdx, ok := payload.rowIndexBySeq[seq]
	if !ok {
		targetIdx = min(max(0, fallbackEntryIndex), len(payload.rows)-1)
	}
	pg.mu.Lock()
	pg.ChatFollowTail = false
	pg.mu.Unlock()
	list.HoldPlace()
	list.ScrollTo(targetIdx, style.Start)
	_ = sessionID
}

func pushOptimisticUserMessage(pg *Page, sessionID, sendKey, text string, attachments []string) string {
	if pg == nil || sessionID == "" {
		return ""
	}
	localID := fmt.Sprintf("opt-%d", time.Now().UnixNano())
	ux := chatUXFor(pg)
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

func markOptimisticUserMessageFailed(pg *Page, sessionID, localID, errMsg string) {
	if pg == nil || sessionID == "" || localID == "" {
		return
	}
	ux := chatUXFor(pg)
	ux.mu.Lock()
	list := ux.optimisticMsgs[sessionID]
	for i := range list {
		if list[i].localID == localID {
			list[i].status = "failed"
			if errMsg == locales.ProjectUnconfirmed() {
				list[i].status = "unconfirmed"
			}
			list[i].errMsg = errMsg
			break
		}
	}
	ux.optimisticMsgs[sessionID] = list
	ux.mu.Unlock()
}

func removeOptimisticUserMessage(pg *Page, sessionID, localID string) {
	if pg == nil || sessionID == "" || localID == "" {
		return
	}
	ux := chatUXFor(pg)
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

func reconcileOptimisticMessages(pg *Page, sessionID string, events []protocol.SessionEvent) {
	if pg == nil || sessionID == "" || len(events) == 0 {
		return
	}
	ux := chatUXFor(pg)
	ux.mu.Lock()
	list := ux.optimisticMsgs[sessionID]
	if len(list) == 0 {
		ux.mu.Unlock()
		return
	}
	kept := make([]optimisticUserMsg, 0, len(list))
	for _, m := range list {

		matched := false
		for _, ev := range slices.Backward(events) {
			if ev.Type != protocol.SessionEventTypeUserMessage {
				continue
			}
			if ev.SendKey != nil && *ev.SendKey == m.sendKey {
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

func optimisticMessagesSnapshot(pg *Page, sessionID string) []optimisticUserMsg {
	if pg == nil || sessionID == "" {
		return nil
	}
	ux := chatUXFor(pg)
	ux.mu.Lock()
	defer ux.mu.Unlock()
	src := ux.optimisticMsgs[sessionID]
	if len(src) == 0 {
		return nil
	}
	return append([]optimisticUserMsg(nil), src...)
}

func renderOptimisticUserBubble(p design.Palette, s *shell.Shell, pg *Page, opts ChatFeedOptions, m optimisticUserMsg) {
	zh := s != nil && s.Locale == protocol.LocaleZh
	item := chat.OptimisticMessage{
		LocalID:     m.localID,
		SessionID:   m.sessionID,
		Text:        m.text,
		Attachments: m.attachments,
		Failed:      m.status == "failed", Unconfirmed: m.status == "unconfirmed",
		ErrMsg: m.errMsg,
	}
	chat.OptimisticUserBubbles(p, []chat.OptimisticMessage{item}, zh, func(cur chat.OptimisticMessage) {
		if cur.Unconfirmed {
			pg.checkDelivery(s, cur.SessionID, cur.LocalID)
			return
		}
		pg.retryDelivery(s, opts.Repo, m)
	}, func(cur chat.OptimisticMessage) {
		removeOptimisticUserMessage(pg, cur.SessionID, cur.LocalID)
		pg.bumpDomains(s, DomainFeed)
	})
}

func recordOptimisticPermission(pg *Page, sessionID string, req protocol.SessionPermissionRequest, decision protocol.SessionPermissionDecision) {
	if pg == nil || req.RequestId == "" {
		return
	}
	ux := chatUXFor(pg)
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

func clearOptimisticPermission(pg *Page, requestID string) {
	if pg == nil || requestID == "" {
		return
	}
	ux := chatUXFor(pg)
	ux.mu.Lock()
	delete(ux.optimisticPerms, requestID)
	ux.mu.Unlock()
}

func collectOptimisticPermNotices(pg *Page, opts ChatFeedOptions) []chat.OptimisticPermNotice {
	ux := chatUXFor(pg)
	ux.mu.Lock()
	defer ux.mu.Unlock()
	var out []chat.OptimisticPermNotice
	now := time.Now().UnixMilli()
	for id, notice := range ux.optimisticPerms {
		if notice.sessionID != opts.SessionID {
			continue
		}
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
		out = append(out, chat.OptimisticPermNotice{
			RequestID: notice.requestID,
			Tool:      notice.tool,
			Decision:  fromProtocolPermissionDecision(notice.decision),
		})
	}
	return out
}

func setComposerQuote(pg *Page, sessionID, text, source string) {
	if pg == nil {
		return
	}
	ux := chatUXFor(pg)
	ux.mu.Lock()
	ux.quoteSessionID = sessionID
	ux.quoteText = strings.TrimSpace(text)
	ux.quoteSource = strings.TrimSpace(source)
	ux.mu.Unlock()
}

func getComposerQuote(pg *Page, sessionID string) (string, string) {
	if pg == nil {
		return "", ""
	}
	ux := chatUXFor(pg)
	ux.mu.Lock()
	defer ux.mu.Unlock()
	if ux.quoteText == "" {
		return "", ""
	}
	if ux.quoteSessionID != "" && sessionID != "" && ux.quoteSessionID != sessionID {
		return "", ""
	}
	return ux.quoteText, ux.quoteSource
}

func clearComposerQuote(pg *Page) {
	if pg == nil {
		return
	}
	ux := chatUXFor(pg)
	ux.mu.Lock()
	ux.quoteText = ""
	ux.quoteSource = ""
	ux.quoteSessionID = ""
	ux.mu.Unlock()
}

func consumeComposerQuote(pg *Page, sessionID string) (string, string) {
	if pg == nil {
		return "", ""
	}
	ux := chatUXFor(pg)
	ux.mu.Lock()
	defer ux.mu.Unlock()
	if ux.quoteText == "" {
		return "", ""
	}
	if ux.quoteSessionID != "" && sessionID != "" && ux.quoteSessionID != sessionID {
		return "", ""
	}
	txt, src := ux.quoteText, ux.quoteSource
	ux.quoteText = ""
	ux.quoteSource = ""
	ux.quoteSessionID = ""
	return txt, src
}

func toProtocolPermissionDecision(d chat.PermissionDecision) protocol.SessionPermissionDecision {
	switch d {
	case chat.PermissionAllowAlways:
		return protocol.SessionPermissionDecisionAllowAlways
	case chat.PermissionDeny:
		return protocol.SessionPermissionDecisionDeny
	default:
		return protocol.SessionPermissionDecisionAllowOnce
	}
}

func fromProtocolPermissionDecision(d protocol.SessionPermissionDecision) chat.PermissionDecision {
	switch d {
	case protocol.SessionPermissionDecisionAllowAlways:
		return chat.PermissionAllowAlways
	case protocol.SessionPermissionDecisionDeny:
		return chat.PermissionDeny
	default:
		return chat.PermissionAllowOnce
	}
}

func toProtocolPermissionMode(m chat.SessionPermMode) protocol.SessionPermissionMode {
	switch m {
	case chat.SessionPermModeAcceptEdits:
		return protocol.SessionPermissionModeAcceptEdits
	case chat.SessionPermModePlan:
		return protocol.SessionPermissionModePlan
	case chat.SessionPermModeAsk:
		return protocol.SessionPermissionModeAsk
	default:
		return protocol.SessionPermissionModeBypass
	}
}

func renderChatContextTelemetryDock(p design.Palette, s *shell.Shell, pg *Page) {
	myui.Dynamic(func() {
		if s != nil {
			shell.TrackSeqSig(s.SessionsSeq)
		}
		if pg.domains != nil && pg.domains.FeedRev != nil {
			_ = pg.domains.FeedRev.Get()
		}
		snap := pg.snapshotSessionPane(s)
		zh := s != nil && s.Locale == protocol.LocaleZh
		sid := snap.ActiveSessionID
		chat.ContextUsageBar(p, chat.ContextUsageBarProps{
			Mode:       chat.ContextUsageBanner,
			Telemetry:  snap.ComposerOpts.Telemetry,
			CanCompact: sid != "",
			Zh:         zh,
			OnCompact: func() {
				pg.compactSession(s, sid)
			},
		})
	})
}

func (pg *Page) respondPermissionOptimistic(s *shell.Shell, sessionID string, req protocol.SessionPermissionRequest, decision protocol.SessionPermissionDecision, reason string) bool {
	recordOptimisticPermission(pg, sessionID, req, decision)
	ok := pg.respondPermission(s, sessionID, req.RequestId, decision, reason)
	if !ok {
		clearOptimisticPermission(pg, req.RequestId)
		pg.bumpDomains(s, DomainFeed)
	}
	return ok
}

func attachChatSelectionCapture(el myui.Element, s *shell.Shell, pg *Page, opts ChatFeedOptions, ev protocol.SessionEvent) {
	el.OnPointer(func(pev myui.PointerEvent) {
		if pev.Kind != myui.PointerRelease {
			return
		}
		sel := shell.ExtractSelectedText(el)
		ux := chatUXFor(pg)
		ux.mu.Lock()
		changed := ux.selectionText != sel || ux.selectionSessionID != opts.SessionID
		ux.selectionText = sel
		ux.selectionSessionID = opts.SessionID
		if sel != "" {
			if ev.Type == protocol.SessionEventTypeUserMessage {
				ux.selectionSource = fmt.Sprintf("User · #%d", ev.Seq)
			} else {
				ux.selectionSource = fmt.Sprintf("Assistant · #%d", ev.Seq)
			}
			ux.selectionShareReq = buildChatMessageShareRequest(opts, ev, sel, nil, "")
		} else {
			ux.selectionSource = ""
		}
		ux.mu.Unlock()
		if changed {
			pg.bumpDomains(s, DomainFeed)
		}
	})
}

func renderChatSelectionToolbar(p design.Palette, s *shell.Shell, pg *Page) {
	ux := chatUXFor(pg)
	ux.mu.Lock()
	sel := ux.selectionText
	selSource := ux.selectionSource
	selSessionID := ux.selectionSessionID
	shareReq := ux.selectionShareReq
	ux.mu.Unlock()
	if sel == "" {
		return
	}
	zh := s != nil && s.Locale == protocol.LocaleZh
	clearSel := func() {
		ux.mu.Lock()
		ux.selectionText = ""
		ux.selectionSource = ""
		ux.mu.Unlock()
		pg.bumpDomains(s, DomainFeed)
	}
	chat.SelectionToolbar(p, sel, zh, func() {
		setComposerQuote(pg, selSessionID, sel, selSource)
		ux.mu.Lock()
		ux.selectionText = ""
		ux.selectionSource = ""
		ux.mu.Unlock()
		pg.bumpDomains(s, DomainComposer|DomainFeed)
		pg.focusComposerInput()
	}, func() {
		req := shareReq
		req.Text = sel
		clearSel()
		pg.openShareCard(s, req)
	}, func() {
		platform.ClipboardWrite(sel)
		clearSel()
	}, clearSel)
}

type retryKey struct {
	sessionID string
	seq       int64
}

// Keep the deadline across virtual list remounts. Only mounted rows need a timer.
func rateLimitCountdown(pg *Page, key retryKey, secs int) *myui.Signal[int] {
	c := myui.Current()
	ux := chatUXFor(pg)
	ux.mu.Lock()
	deadline, ok := ux.retryDeadlines[key]
	if !ok {
		deadline = c.Now().Add(time.Duration(secs) * time.Second)
		ux.retryDeadlines[key] = deadline
	}
	ux.mu.Unlock()
	remaining := func() int { return max(0, int(math.Ceil(deadline.Sub(c.Now()).Seconds()))) }
	sig := myui.NewSignal(remaining())
	var cancel func()
	var tick func()
	tick = func() {
		sig.Set(remaining())
		if sig.Peek() > 0 {
			cancel = c.After(min(time.Second, deadline.Sub(c.Now())), tick)
		}
	}
	if sig.Peek() > 0 {
		cancel = c.After(min(time.Second, deadline.Sub(c.Now())), tick)
		myui.OnCleanup(func() { cancel() })
	}
	return sig
}

func renderEnhancedChatErrorBanner(p design.Palette, s *shell.Shell, pg *Page, repo *RepoEntry, sessionID string, ev protocol.SessionEvent, lastUserEv *protocol.SessionEvent) {
	zh := s != nil && s.Locale == protocol.LocaleZh
	kind := chat.ClassifyError(ev.Text)
	var cooldown *myui.Signal[int]
	if secs, ok := chat.ParseRetryAfterSeconds(ev.Text); ok {
		cooldown = rateLimitCountdown(pg, retryKey{sessionID, ev.Seq}, secs)
	}
	connText := ""
	if ev.Connection != nil && ev.Connection.Server != "" {
		connText = fmt.Sprintf("%s (%s)", ev.Connection.Server, string(ev.Connection.Status))
		if ev.Connection.Reason != nil && strings.TrimSpace(*ev.Connection.Reason) != "" {
			connText += " · " + strings.TrimSpace(*ev.Connection.Reason)
		}
	}
	showSettings := (ev.Fix != nil || kind == chat.ErrorQuota) && s != nil
	fixLbl := design.PickLocale(zh, "前往配置", "Settings")
	if kind == chat.ErrorQuota {
		fixLbl = design.PickLocale(zh, "供应商配置", "Providers")
	}
	var onRetry func()
	retryLbl := locales.ChatRetry()
	if lastUserEv != nil {
		retryEv := *lastUserEv
		onRetry = func() {
			var atts []string
			if retryEv.Attachments != nil {
				atts = append(atts, (*retryEv.Attachments)...)
			}
			pg.sendSessionPromptToSession(s, repo, sessionID, retryEv.Text, atts, false)
		}
	}
	summary, rawDetail := chat.HumanizeRuntimeError(kind, ev.Summary(), zh)
	detailKey := fmt.Sprintf("err-detail:%d", ev.Seq)
	pg.mu.Lock()
	detailOpen := pg.ChatExpandedKeys[detailKey]
	pg.mu.Unlock()

	chat.RunStatusAlert(p, chat.RunStatusAlertProps{
		Seq:            ev.Seq,
		Kind:           kind,
		Summary:        summary,
		Detail:         rawDetail,
		ConnectionInfo: connText,
		RetryAfterSig:  cooldown,
		DetailOpen:     detailOpen,
		OnToggleDetail: func() {
			pg.toggleChatExpandedKey(s, detailKey)
		},
		ShowSettings:  showSettings,
		SettingsLabel: fixLbl,
		CanRetry:      lastUserEv != nil,
		RetryLabel:    retryLbl,
		Zh:            zh,
		OnOpenSettings: func() {
			if s != nil {
				s.Navigate(string(shell.RouteSettings))
			}
		},
		OnRetry: onRetry,
	})
}
