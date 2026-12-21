package projects

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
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
