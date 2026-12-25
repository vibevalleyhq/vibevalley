package projects

import (
	"fmt"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"slices"
	"strconv"
	"strings"
	"time"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type chatFeedViewMode uint8

const (
	chatFeedModeLoading chatFeedViewMode = iota
	chatFeedModeEmpty
	chatFeedModeList
)

func fnvMix64(h, v uint64) uint64 {
	h ^= v
	return h * 1099511628211
}

func chatEventContentSig(ev protocol.SessionEvent) uint64 {
	var h uint64 = 14695981039346656037
	h = fnvMix64(h, uint64(ev.Seq))
	h = fnvMix64(h, uint64(ev.Revision))
	h = fnvMixStr(h, string(ev.Type))
	h = fnvMix64(h, uint64(len(ev.Text)))
	if len(ev.Text) > 0 {
		h = fnvMix64(h, uint64(ev.Text[0])|(uint64(ev.Text[len(ev.Text)-1])<<8))
	}
	if ev.Tool != nil {
		h = fnvMixStr(h, *ev.Tool)
	}
	if ev.Input != nil {
		h = fnvMix64(h, uint64(len(*ev.Input))+1)
	}
	if ev.Output != nil {
		h = fnvMix64(h, uint64(len(*ev.Output))+1)
	}
	if ev.Ok != nil {
		if *ev.Ok {
			h = fnvMix64(h, 2)
		} else {
			h = fnvMix64(h, 1)
		}
	}
	if ev.Attachments != nil {
		h = fnvMix64(h, uint64(len(*ev.Attachments)))
	}
	return h
}

func buildChatFeedRows(
	s *state.App,
	opts ChatFeedOptions,
	entries []ChatFeedEntry,
	optMsgs []optimisticUserMsg,
) ([]chatFeedRowItem, *chatFeedPayloadCache) {
	zh := s != nil && s.Locale == protocol.LocaleZh
	repoID := ""
	if opts.Repo != nil {
		repoID = opts.Repo.ID
	}
	sid := opts.SessionID
	capHint := len(entries) + len(optMsgs) + 4
	rows := make([]chatFeedRowItem, 0, capHint)
	payload := &chatFeedPayloadCache{
		opts:                    opts,
		entries:                 entries,
		entryByKey:              make(map[string]ChatFeedEntry, len(entries)),
		editGroupsByKey:         make(map[string][]ChatFeedEntry),
		lastUserBySeq:           make(map[int64]*protocol.SessionEvent),
		optByID:                 make(map[string]optimisticUserMsg, len(optMsgs)),
		rowIndexBySeq:           make(map[int64]int, len(entries)),
		assistantStreamingByKey: make(map[string]bool),
		assistantDurationByKey:  make(map[string]int64),
		assistantTimeByKey:      make(map[string]int64),
	}

	if opts.HasMore {
		rows = append(rows, chatFeedRowItem{
			Key:            sid + "|load-earlier",
			SessionID:      sid,
			Kind:           chatFeedRowLoadEarlier,
			HasTaskHud:     opts.HasTaskHud,
			LoadingEarlier: opts.LoadingEarlier,
			Zh:             zh,
		})
	}

	var lastTurnDuration int64
	var lastUserEv *protocol.SessionEvent
	for idx := 0; idx < len(entries); idx++ {
		entry := entries[idx]
		if entry.Step == nil {
			continue
		}
		// Group 2+ consecutive top-level file-edit steps into a 2-level Edit subtree branch.
		if isGroupableEditEntry(entry, opts) && idx+1 < len(entries) && isGroupableEditEntry(entries[idx+1], opts) {
			endIdx := idx + 1
			for endIdx+1 < len(entries) && isGroupableEditEntry(entries[endIdx+1], opts) {
				endIdx++
			}
			groupEntries := entries[idx : endIdx+1]
			isTrailing := endIdx == len(entries)-1
			rows = append(rows, buildChatEditGroupRowItem(sid, repoID, zh, opts, groupEntries, len(rows), payload, isTrailing))
			idx = endIdx
			continue
		}
		isTrailing := idx == len(entries)-1
		ev := *entry.Step
		if ev.Type == protocol.SessionEventTypeUserMessage {
			cp := ev
			lastUserEv = &cp
		}
		if d, ok := opts.TurnDurations[ev.Seq]; ok && d > 0 {
			lastTurnDuration = d
		}
		key := sid + "|step:" + strconv.FormatInt(ev.Seq, 10)
		payload.entryByKey[key] = entry
		if lastUserEv != nil {
			payload.lastUserBySeq[ev.Seq] = lastUserEv
		}
		payload.rowIndexBySeq[ev.Seq] = len(rows)

		var expanded, outExpanded, copied, outCopied, denied bool
		var dur int64
		var streaming, rowWorking bool
		switch ev.Type {
		case protocol.SessionEventTypeUserMessage:
			expanded = opts.ExpandedKeys[fmt.Sprintf("user-fold:%d", ev.Seq)]
			copied = opts.CopiedKeys[fmt.Sprintf("msg-copy:%d", ev.Seq)]
			if ev.Attachments != nil {
				for aIdx := range *ev.Attachments {
					if opts.CopiedKeys[fmt.Sprintf("att-copy:%d:%d", ev.Seq, aIdx)] {
						copied = true
					}
				}
			}
		case protocol.SessionEventTypeAssistantMessage:
			copied = opts.CopiedKeys[fmt.Sprintf("msg-copy:%d", ev.Seq)]
			payload.assistantStreamingByKey[key] = isTrailing && opts.Working
			payload.assistantDurationByKey[key] = lastTurnDuration
			payload.assistantTimeByKey[key] = ev.Time
		case protocol.SessionEventTypeAssistantThinking:
			tk := fmt.Sprintf("think:%d", ev.Seq)
			open, hasManual := opts.ExpandedKeys[tk]
			streaming = isTrailing && opts.Working
			if !hasManual {
				open = opts.VerboseProcess
			}
			expanded = open
			copied = opts.CopiedKeys[fmt.Sprintf("think-copy:%d", ev.Seq)]
			dur = opts.StepDurations[ev.Seq]
			rowWorking = streaming
		case protocol.SessionEventTypeToolCall:
			tk := fmt.Sprintf("tool:%d", ev.Seq)
			open, hasManual := opts.ExpandedKeys[tk]
			if !hasManual {
				open = opts.VerboseProcess
			}
			expanded = open
			outExpanded = opts.ExpandedKeys[fmt.Sprintf("tool-out:%d", ev.Seq)]
			denied = opts.DeniedToolSeqs[ev.Seq]
			copied = opts.CopiedKeys[fmt.Sprintf("tool-copy:%d", ev.Seq)]
			outCopied = opts.CopiedKeys[fmt.Sprintf("tool-out-copy:%d", ev.Seq)]
			dur = opts.StepDurations[ev.Seq]
			rowWorking = ev.Ok == nil && opts.Working
		case protocol.SessionEventTypeRunError, protocol.SessionEventTypeRunEnd:
			expanded = opts.ExpandedKeys[fmt.Sprintf("err-detail:%d", ev.Seq)]
			dur = opts.StepDurations[ev.Seq]
		default:
			dur = opts.StepDurations[ev.Seq]
		}

		contentSig := chatEventContentSig(ev)
		rowTrailing := isTrailing
		if ev.Type == protocol.SessionEventTypeAssistantMessage {
			// Assistant rows pull live text/streaming/duration reactively via VvStreamingMarkdownFunc
			// so myui.List keeps the row mounted across streaming deltas and turn completion.
			contentSig = uint64(ev.Seq)
			if ev.Run != nil {
				contentSig = fnvMixStr(contentSig, *ev.Run)
			}
			rowTrailing = false
		}
		rows = append(rows, chatFeedRowItem{
			Key:            key,
			SessionID:      sid,
			Kind:           chatFeedRowStep,
			Seq:            ev.Seq,
			ContentSig:     contentSig,
			Expanded:       expanded,
			OutputExpanded: outExpanded,
			Copied:         copied,
			OutputCopied:   outCopied,
			Denied:         denied,
			DurationMs:     dur,
			Trailing:       rowTrailing,
			Streaming:      streaming,
			Working:        rowWorking,
			HasTaskHud:     opts.HasTaskHud,
			Verbose:        opts.VerboseProcess,
			Zh:             zh,
			ActiveRuntime:  opts.ActiveRuntime,
			RepoID:         repoID,
		})

		if isTrailing && !opts.Working && ev.Type == protocol.SessionEventTypeAssistantMessage {
			nextKey := sid + "|next:" + strconv.FormatInt(ev.Seq, 10)
			payload.entryByKey[nextKey] = entry
			var changeCount uint64
			if opts.Repo != nil {
				changeCount = uint64(len(opts.Repo.Changes))
			}
			rows = append(rows, chatFeedRowItem{
				Key:        nextKey,
				SessionID:  sid,
				Kind:       chatFeedRowNextSteps,
				Seq:        ev.Seq,
				ContentSig: fnvMix64(chatEventContentSig(ev), changeCount),
				HasTaskHud: opts.HasTaskHud,
				Zh:         zh,
				RepoID:     repoID,
			})
		}
	}

	for _, m := range optMsgs {
		payload.optByID[m.localID] = m
		var h uint64 = 14695981039346656037
		h = fnvMixStr(h, m.text)
		h = fnvMixStr(h, m.status)
		h = fnvMixStr(h, m.errMsg)
		rows = append(rows, chatFeedRowItem{
			Key:        sid + "|opt:" + m.localID,
			SessionID:  sid,
			Kind:       chatFeedRowOptimisticMsg,
			LocalID:    m.localID,
			ContentSig: h,
			HasTaskHud: opts.HasTaskHud,
			Zh:         zh,
			RepoID:     repoID,
		})
	}

	if opts.ActiveChildConvID != "" && len(opts.ChildSteps) > 0 {
		var h uint64 = 14695981039346656037
		h = fnvMixStr(h, opts.ActiveChildConvID)
		h = fnvMix64(h, uint64(len(opts.ChildSteps)))
		for _, cs := range opts.ChildSteps {
			h = fnvMix64(h, uint64(cs.StepIndex))
			h = fnvMixStr(h, string(cs.Kind))
			h = fnvMix64(h, uint64(len(cs.ToolCalls)))
			if cs.Content != nil {
				h = fnvMixStr(h, *cs.Content)
			}
		}
		rows = append(rows, chatFeedRowItem{
			Key:        sid + "|subagent:" + opts.ActiveChildConvID,
			SessionID:  sid,
			Kind:       chatFeedRowSubagentTranscript,
			LocalID:    opts.ActiveChildConvID,
			ContentSig: h,
			HasTaskHud: opts.HasTaskHud,
			Zh:         zh,
			RepoID:     repoID,
		})
	}

	if opts.Working && len(opts.Events) > 0 {
		workSummary := SummarizeActiveWork(opts.Events, zh, 0)
		if workSummary == "" {
			workSummary = locales.ChatThinkingStreamingResponse()
		}
		var turnStartMs int64
		for _, ev := range slices.Backward(opts.Events) {
			if ev.Time > 0 && (turnStartMs == 0 || ev.Time < turnStartMs) {
				turnStartMs = ev.Time
			}
			if ev.Type == protocol.SessionEventTypeUserMessage {
				if ev.Time > 0 {
					turnStartMs = ev.Time
				}
				break
			}
		}
		if turnStartMs <= 0 {
			turnStartMs = time.Now().UnixMilli()
		}
		rows = append(rows, chatFeedRowItem{
			Key:             sid + "|working",
			SessionID:       sid,
			Kind:            chatFeedRowWorking,
			Working:         true,
			HasTaskHud:      opts.HasTaskHud,
			Zh:              zh,
			WorkSummaryText: workSummary,
			WorkStartMs:     turnStartMs,
		})
	}

	rows = assignChatFeedSpineLinks(rows, payload, sid, zh, repoID)
	payload.rows = rows
	return rows, payload
}

func renderChatFeedRow(p design.Palette, s *state.App, pg *Page, item chatFeedRowItem, feedSnap *myui.Memo[*chatFeedPayloadCache]) {
	payload := getChatFeedPayload(pg)
	padTop, padBottom := float32(5), float32(5)
	if item.SpineEnabled {
		if item.SpineAbove {
			padTop = 0
		} else {
			padTop = 6
		}
		if item.SpineBelow {
			padBottom = 0
		} else {
			padBottom = 8
		}
	} else if item.Kind == chatFeedRowStep && payload != nil {
		if entry, ok := payload.entryByKey[item.Key]; ok && entry.Step != nil {
			switch entry.Step.Type {
			case protocol.SessionEventTypeToolCall:
				padTop, padBottom = 0, 1
			case protocol.SessionEventTypeAssistantThinking:
				padTop, padBottom = 2, 2
			}
		}
	}
	myui.Column().
		Style(style.Width(style.Percent(100)), style.Align(style.Center)).
		Children(func() {
			myui.Column().
				Style(style.Padding(padTop, 20, padBottom, 20), style.Width(style.Percent(100)), style.MaxWidth(840)).
				Children(func() {
					switch item.Kind {
					case chatFeedRowLoadEarlier:
						// Virtualized myui.List only mounts row 0 when the user scrolls within overscan
						// of the top of the feed; auto-load earlier history seamlessly while holding scroll place.
						myui.Effect(func() {
							sid := item.SessionID
							if sid == "" || pg.isSessionLoadingEarlier(sid) {
								return
							}
							ux := chatUXFor(pg)
							list := ux.chatList
							rowCount := 0
							if ux.payload != nil {
								rowCount = len(ux.payload.rows)
							}
							if list != nil && list.Valid() {
								if !list.AtEnd() || rowCount <= 16 {
									holdChatFeedPlace(pg)
									pg.loadEarlierSessionEventsAsync(s, sid)
								}
							}
						})
						myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.Center)).Children(func() {
							labelText := locales.ChatLoadEarlierMessages()
							if item.LoadingEarlier {
								labelText = design.PickLocale(item.Zh, "正在加载更早消息…", "Loading earlier messages…")
							}
							design.ActionButtonWithIcon("moveUp", labelText, design.ButtonGhost, p).
								Label("chat-load-earlier").
								Disabled(item.LoadingEarlier).
								Style(style.Height(24), style.PaddingX(10)).
								OnClick(func() {
									holdChatFeedPlace(pg)
									pg.loadEarlierSessionEventsAsync(s, item.SessionID)
								})
						})

					case chatFeedRowStep:
						if payload == nil {
							return
						}
						entry, ok := payload.entryByKey[item.Key]
						if !ok || entry.Step == nil {
							return
						}
						ev := *entry.Step
						lastUserEv := payload.lastUserBySeq[ev.Seq]
						spine := chat.TreeSpineProps{
							Enabled:      item.SpineEnabled,
							ConnectAbove: item.SpineAbove,
							ConnectBelow: item.SpineBelow,
							ActiveBranch: item.SpineActive,
						}
						renderChatFeedStep(p, s, pg, payload.opts, ev, lastUserEv, item.Key, item.DurationMs, item.Trailing, spine, feedSnap)

					case chatFeedRowEditGroup:
						if payload == nil {
							return
						}
						groupEntries := payload.editGroupsByKey[item.Key]
						if len(groupEntries) == 0 {
							return
						}
						renderChatEditGroupRow(p, s, pg, payload.opts, item, groupEntries)

					case chatFeedRowProcessHeader:
						chat.ProcessStepHeader(p, chat.ProcessStepHeaderProps{
							Seq:     item.Seq,
							Icon:    item.HeaderIcon,
							Heading: item.HeaderLabel,
							Working: item.Working,
							Spine: chat.TreeSpineProps{
								Enabled:      item.SpineEnabled,
								ConnectAbove: item.SpineAbove,
								ConnectBelow: item.SpineBelow,
								ActiveBranch: item.SpineActive,
							},
						})

					case chatFeedRowNextSteps:
						if payload == nil {
							return
						}
						entry, ok := payload.entryByKey[item.Key]
						if !ok || entry.Step == nil {
							return
						}
						opts := payload.opts
						zh := s != nil && s.Locale == protocol.LocaleZh
						chips := SuggestNextStepActions(payload.entries, *entry.Step, opts.Repo, zh)
						chat.FollowUpList(p, chat.FollowUpListProps{
							Items: chips,
							OnSelect: func(c chat.NextStepSuggestion) {
								switch c.Action {
								case "diff":
									if opts.Repo != nil {
										pg.switchRightHubTab(s, RightTabChanges, false)
										pg.scheduleRepoDiskRefresh(s, opts.Repo)
									}
								case "draft":
									pg.appendDraft(c.Prompt)
									pg.bumpDomains(s, DomainComposer)
								default:
									pg.sendSessionPromptToSessionRPC(s, opts.Repo, opts.SessionID, c.Prompt, nil, false)
								}
							},
						})

					case chatFeedRowOptimisticMsg:
						if payload == nil {
							return
						}
						if m, ok := payload.optByID[item.LocalID]; ok {
							renderOptimisticUserBubble(p, s, pg, payload.opts, m)
						}

					case chatFeedRowSubagentTranscript:
						if payload == nil || len(payload.opts.ChildSteps) == 0 {
							return
						}
						renderSubagentTranscriptCard(p, s, pg, item.LocalID, payload.opts.ChildSteps)

					case chatFeedRowWorking:
						chat.WorkingIndicator(p, item.WorkStartMs)
					}
				})
		})
}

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
	HeaderIcon      string
	HeaderLabel     string
	WorkSummaryText string
	WorkStartMs     int64
}

type chatFeedPayloadCache struct {
	opts                    ChatFeedOptions
	entries                 []ChatFeedEntry
	entryByKey              map[string]ChatFeedEntry
	editGroupsByKey         map[string][]ChatFeedEntry
	lastUserBySeq           map[int64]*protocol.SessionEvent
	optByID                 map[string]optimisticUserMsg
	rowIndexBySeq           map[int64]int
	assistantStreamingByKey map[string]bool
	assistantDurationByKey  map[string]int64
	assistantTimeByKey      map[string]int64
	rows                    []chatFeedRowItem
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
	scrollBySession    map[string]sessionScrollMemo
	chatList           *myui.ListElement[chatFeedRowItem, string]
	feedWidth          float32
	lastListSessionID  string
	lastListRows       []chatFeedRowItem
	payload            *chatFeedPayloadCache
	composerReserveSig *myui.Signal[float32]
	optimisticMsgs     map[string][]optimisticUserMsg
	optimisticPerms    map[string]optimisticPermNotice
	retryDeadlines     map[retryKey]time.Time
	selectionText      string
	selectionSource    string
	selectionSessionID string
	selectionShareReq  state.ShareCardRequest
	quoteText          string
	quoteSource        string
	quoteSessionID     string
}

func newChatUXState() *chatUXState {
	return &chatUXState{
		scrollBySession:    make(map[string]sessionScrollMemo),
		composerReserveSig: myui.NewSignal[float32](136),
		optimisticMsgs:     make(map[string][]optimisticUserMsg),
		optimisticPerms:    make(map[string]optimisticPermNotice),
		retryDeadlines:     make(map[retryKey]time.Time),
	}
}

func chatUXFor(pg *Page) *chatUXState {
	if pg == nil {
		return newChatUXState()
	}
	if pg.chatUX == nil {
		pg.chatUX = newChatUXState()
	}
	return pg.chatUX
}

func setChatFeedList(pg *Page, list *myui.ListElement[chatFeedRowItem, string]) {
	if pg == nil {
		return
	}
	chatUXFor(pg).chatList = list
}

func clearChatFeedList(pg *Page, list *myui.ListElement[chatFeedRowItem, string]) {
	if pg == nil {
		return
	}
	ux := chatUXFor(pg)
	if ux.chatList == list {
		ux.chatList = nil
	}
}

func setChatFeedWidth(pg *Page, w float32) {
	if pg == nil || w <= 0 {
		return
	}
	chatUXFor(pg).feedWidth = w
}

func chatFeedMarkdownWidth(pg *Page) float32 {
	if pg == nil {
		return 760
	}
	w := chatUXFor(pg).feedWidth
	if w <= 0 {
		return 760
	}
	return min(float32(760), max(float32(200), w-48))
}

func setChatFeedPayload(pg *Page, payload *chatFeedPayloadCache) {
	if pg == nil {
		return
	}
	chatUXFor(pg).payload = payload
}

func getChatFeedPayload(pg *Page) *chatFeedPayloadCache {
	if pg == nil {
		return nil
	}
	return chatUXFor(pg).payload
}

func saveSessionScrollMemo(pg *Page, sessionID string) {
	if pg == nil || sessionID == "" {
		return
	}
	ux := chatUXFor(pg)
	list := ux.chatList
	var rows []chatFeedRowItem
	if ux.payload != nil && ux.payload.opts.SessionID == sessionID {
		rows = ux.payload.rows
	}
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
	ux.scrollBySession[sessionID] = memo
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
	prevSess := ux.lastListSessionID
	prevRows := ux.lastListRows
	ux.lastListRows = rows
	if prevSess == nextSess {
		return
	}
	_, prevAlreadySaved := ux.scrollBySession[prevSess]
	ux.lastListSessionID = nextSess
	memo, hasMemo := ux.scrollBySession[nextSess]

	if prevSess != "" && !prevAlreadySaved && len(prevRows) > 0 {
		atEnd := myui.Untrack(func() bool { return list.AtEnd() })
		first, _ := list.Visible()
		m := sessionScrollMemo{rowIndex: first, followTail: atEnd, saved: true}
		if first >= 0 && first < len(prevRows) {
			m.rowKey = prevRows[first].Key
		}
		ux.scrollBySession[prevSess] = m
	}

	pg.lastFeedScrollSession = nextSess
	pg.ChatFollowTail = !hasMemo || !memo.saved || memo.followTail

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
	list := chatUXFor(pg).chatList
	if list != nil && list.Valid() {
		list.ScrollToEnd()
	}
}

func holdChatFeedPlace(pg *Page) {
	if pg == nil {
		return
	}
	list := chatUXFor(pg).chatList
	if list != nil && list.Valid() {
		list.HoldPlace()
	}
}

func scrollChatFeedToTurn(pg *Page, sessionID string, seq int64, fallbackEntryIndex int) {
	if pg == nil {
		return
	}
	ux := chatUXFor(pg)
	list := ux.chatList
	payload := ux.payload
	if list == nil || !list.Valid() || payload == nil || len(payload.rows) == 0 {
		return
	}
	targetIdx, ok := payload.rowIndexBySeq[seq]
	if !ok {
		targetIdx = min(max(0, fallbackEntryIndex), len(payload.rows)-1)
	}
	pg.ChatFollowTail = false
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
	ux.optimisticMsgs[sessionID] = append(ux.optimisticMsgs[sessionID], optimisticUserMsg{
		localID:     localID,
		sendKey:     sendKey,
		sessionID:   sessionID,
		text:        text,
		attachments: append([]string(nil), attachments...),
		sentAt:      time.Now().UnixMilli(),
		status:      "sending",
	})
	return localID
}

func markOptimisticUserMessageFailed(pg *Page, sessionID, localID, errMsg string) {
	if pg == nil || sessionID == "" || localID == "" {
		return
	}
	ux := chatUXFor(pg)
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
}

func removeOptimisticUserMessage(pg *Page, sessionID, localID string) {
	if pg == nil || sessionID == "" || localID == "" {
		return
	}
	ux := chatUXFor(pg)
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
}

func reconcileOptimisticMessages(pg *Page, sessionID string, events []protocol.SessionEvent) {
	if pg == nil || sessionID == "" || len(events) == 0 {
		return
	}
	ux := chatUXFor(pg)
	list := ux.optimisticMsgs[sessionID]
	if len(list) == 0 {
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
}

func optimisticMessagesSnapshot(pg *Page, sessionID string) []optimisticUserMsg {
	if pg == nil || sessionID == "" {
		return nil
	}
	src := chatUXFor(pg).optimisticMsgs[sessionID]
	if len(src) == 0 {
		return nil
	}
	return append([]optimisticUserMsg(nil), src...)
}

func renderOptimisticUserBubble(p design.Palette, s *state.App, pg *Page, opts ChatFeedOptions, m optimisticUserMsg) {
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
	chatUXFor(pg).optimisticPerms[req.RequestId] = optimisticPermNotice{
		requestID: req.RequestId,
		sessionID: sessionID,
		tool:      req.Tool,
		summary:   req.Summary,
		decision:  decision,
		at:        time.Now().UnixMilli(),
	}
}

func clearOptimisticPermission(pg *Page, requestID string) {
	if pg == nil || requestID == "" {
		return
	}
	delete(chatUXFor(pg).optimisticPerms, requestID)
}

func collectOptimisticPermNotices(pg *Page, opts ChatFeedOptions) []chat.OptimisticPermNotice {
	ux := chatUXFor(pg)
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
	ux.quoteSessionID = sessionID
	ux.quoteText = strings.TrimSpace(text)
	ux.quoteSource = strings.TrimSpace(source)
}

func getComposerQuote(pg *Page, sessionID string) (string, string) {
	if pg == nil {
		return "", ""
	}
	ux := chatUXFor(pg)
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
	ux.quoteText = ""
	ux.quoteSource = ""
	ux.quoteSessionID = ""
}

func consumeComposerQuote(pg *Page, sessionID string) (string, string) {
	if pg == nil {
		return "", ""
	}
	ux := chatUXFor(pg)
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
