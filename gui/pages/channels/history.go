package channels

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

const (
	defaultChannelVisibleLimit = 30
	channelUndoDeleteDelay     = 5 * time.Second
)

// #044: record most-recently-visited channel for QuickSwitcher ranking.
func recordChannelVisitLocked(ex *channelComposerExtra, chID string) {
	if chID == "" {
		return
	}
	ux := getChannelUXLocked(ex)
	next := make([]string, 0, min(len(ux.recentChannels)+1, 32))
	next = append(next, chID)
	for _, id := range ux.recentChannels {
		if id == chID {
			continue
		}
		next = append(next, id)
		if len(next) >= 32 {
			break
		}
	}
	ux.recentChannels = next
}

func (pg *Page) ensureChannelMessagesLoaded(s *shell.Shell, activeID string, activeCh *protocol.Channel, collabSeq int64) {
	if s == nil || s.Bridge == nil || activeID == "" || activeCh == nil {
		return
	}
	ex := pg.getExtra()
	pg.extraMu.Lock()
	if ex.channelMessagesFetched == nil {
		ex.channelMessagesFetched = make(map[string]bool)
	}
	if ex.channelMessagesSeq == nil {
		ex.channelMessagesSeq = make(map[string]int64)
	}
	if ex.channelMessagesLoading == nil {
		ex.channelMessagesLoading = make(map[string]bool)
	}
	if ex.channelMessagesLoading[activeID] || (ex.channelMessagesFetched[activeID] && ex.channelMessagesSeq[activeID] == collabSeq) {
		pg.extraMu.Unlock()
		return
	}
	ex.channelMessagesLoading[activeID] = true
	pg.extraMu.Unlock()

	limit := int64(200)
	req := protocol.ChannelMessageListInput{
		Id:    activeID,
		Limit: &limit,
	}
	if activeCh.LastNumber != nil && *activeCh.LastNumber > 0 {
		before := *activeCh.LastNumber + 1
		req.Before = &before
	}
	shell.CallRPCAsync(s, "channel-msg-list-"+activeID, 5*time.Second, protocol.EndpointChannelMessageList, req, func(fetched []protocol.ChatMessage, err error) {
		if err != nil {
			fetched = nil
		}
		changed := false
		pg.extraMu.Lock()
		wasFetched := ex.channelMessagesFetched[activeID]
		delete(ex.channelMessagesLoading, activeID)
		ex.channelMessagesFetched[activeID] = true
		ex.channelMessagesSeq[activeID] = collabSeq
		if !wasFetched {
			changed = true
			ex.timelineCacheValid = false
		}
		if len(fetched) > 0 {
			if ex.channelMessages == nil {
				ex.channelMessages = make(map[string][]protocol.ChatMessage)
			}
			existing := ex.channelMessages[activeID]
			merged := mergeChannelMessages(existing, fetched)
			if len(merged) != len(existing) || (len(merged) > 0 && len(existing) > 0 && merged[len(merged)-1].Id != existing[len(existing)-1].Id) {
				changed = true
			}
			ex.channelMessages[activeID] = merged
			ex.timelineCacheValid = false
		}
		pg.extraMu.Unlock()

		if len(fetched) > 0 {
			// Display text may change when names expand into wire mentions.
			// Match the idempotency key, never another user's identical message.
			delivered := make(map[string]bool)
			for _, m := range fetched {
				if m.Channel == activeID && m.Actor.Kind == protocol.ActorKindUser && m.SendKey != nil && *m.SendKey != "" {
					delivered[*m.SendKey] = true
				}
			}
			pg.confirmDelivery(s, activeID, delivered)
			pg.mu.Lock()
			if locals := pg.LocalMessages[activeID]; len(locals) > 0 {
				kept := locals[:0]
				for _, lm := range locals {
					if lm.Optimistic && delivered[lm.ID] {
						changed = true
						continue
					}
					kept = append(kept, lm)
				}
				if len(kept) == 0 {
					delete(pg.LocalMessages, activeID)
				} else {
					pg.LocalMessages[activeID] = kept
				}
			}
			pg.mu.Unlock()
		}
		if changed {
			bumpIntSignal(ex.timelineRev)
		}
	})
}

func (pg *Page) loadEarlierChannelMessages(s *shell.Shell, channelID string, beforeNumber int64) {
	if s == nil || s.Bridge == nil || channelID == "" || beforeNumber <= 1 {
		return
	}
	ex := pg.getExtra()
	pg.extraMu.Lock()
	if ex.channelMessagesLoading[channelID] {
		pg.extraMu.Unlock()
		return
	}
	if ex.channelMessagesLoading == nil {
		ex.channelMessagesLoading = make(map[string]bool)
	}
	ex.channelMessagesLoading[channelID] = true
	pg.extraMu.Unlock()

	limit := int64(200)
	before := beforeNumber
	req := protocol.ChannelMessageListInput{
		Id:     channelID,
		Before: &before,
		Limit:  &limit,
	}
	shell.CallRPCAsync(s, "channel-msg-earlier-"+channelID, 5*time.Second, protocol.EndpointChannelMessageList, req, func(older []protocol.ChatMessage, err error) {
		if err != nil {
			older = nil
		}
		pg.extraMu.Lock()
		delete(ex.channelMessagesLoading, channelID)
		if len(older) > 0 {
			if ex.channelMessages == nil {
				ex.channelMessages = make(map[string][]protocol.ChatMessage)
			}
			ex.channelMessages[channelID] = mergeChannelMessages(older, ex.channelMessages[channelID])
			ex.timelineCacheValid = false
		}
		pg.extraMu.Unlock()
		if len(older) > 0 {
			bumpIntSignal(ex.timelineRev)
		}
	})
}

func mergeChannelMessages(a, b []protocol.ChatMessage) []protocol.ChatMessage {
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	byID := make(map[protocol.MessageId]protocol.ChatMessage, len(a)+len(b))
	var noID []protocol.ChatMessage
	add := func(list []protocol.ChatMessage) {
		for _, m := range list {
			if m.Id == "" {
				noID = append(noID, m)
				continue
			}
			byID[m.Id] = m
		}
	}
	add(a)
	add(b)
	out := make([]protocol.ChatMessage, 0, len(byID)+len(noID))
	for _, m := range byID {
		out = append(out, m)
	}
	out = append(out, noID...)
	slices.SortStableFunc(out, func(x, y protocol.ChatMessage) int {
		if x.Number != y.Number {
			if x.Number < y.Number {
				return -1
			}
			return 1
		}
		if x.At < y.At {
			return -1
		}
		if x.At > y.At {
			return 1
		}
		return strings.Compare(string(x.Id), string(y.Id))
	})
	return out
}

func (pg *Page) renderChannelLoadEarlierControl(
	s *shell.Shell,
	p design.Palette,
	ex *channelComposerExtra,
	activeID string,
	chanMsgs []protocol.ChatMessage,
) int {
	pg.extraMu.Lock()
	visibleLimit := ex.channelVisibleLimit[activeID]
	if visibleLimit <= 0 {
		visibleLimit = defaultChannelVisibleLimit
	}
	hasServerHistory := len(ex.channelMessages[activeID]) > 0
	loading := ex.channelMessagesLoading[activeID]
	pg.extraMu.Unlock()

	startIdx := max(0, len(chanMsgs)-visibleLimit)
	hasEarlierLocal := startIdx > 0
	hasEarlierServer := startIdx == 0 && hasServerHistory && len(chanMsgs) > 0 && chanMsgs[0].Number > 1
	if hasEarlierLocal || hasEarlierServer {
		oldestNum := int64(0)
		if len(chanMsgs) > 0 {
			oldestNum = chanMsgs[0].Number
		}
		expandEarlier := func() {
			pg.armChannelScrollAnchor(ex, activeID)
			pg.extraMu.Lock()
			if ex.channelVisibleLimit == nil {
				ex.channelVisibleLimit = make(map[string]int)
			}
			cur := ex.channelVisibleLimit[activeID]
			if cur <= 0 {
				cur = defaultChannelVisibleLimit
			}
			ex.channelVisibleLimit[activeID] = cur + defaultChannelVisibleLimit
			pg.extraMu.Unlock()
			if (hasEarlierServer || startIdx <= defaultChannelVisibleLimit) && hasServerHistory && oldestNum > 1 {
				pg.loadEarlierChannelMessages(s, activeID, oldestNum)
			}
			bumpIntSignal(ex.timelineRev)
		}
		if ex != nil && ex.scrollState != nil {
			myui.Effect(func() {
				y := ex.scrollState.Y()
				maxY := ex.scrollState.MaxY()
				// Only auto-expand once the user has scrolled away from the bottom and near the top.
				if maxY <= 0 || y > 120 || (maxY-y) <= 16 {
					return
				}
				pg.extraMu.Lock()
				anchorBusy := getChannelUXLocked(ex).scrollAnchorActive
				rpcBusy := hasEarlierServer && ex.channelMessagesLoading[activeID]
				pg.extraMu.Unlock()
				if anchorBusy || rpcBusy {
					return
				}
				expandEarlier()
			})
		}
		myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.Center)).Children(func() {
			design.ActionButtonWithIcon("moveUp", locales.ChatLoadEarlierMessages(), design.ButtonGhost, p).
				Label("channel-load-earlier").
				Disabled(loading).
				Style(style.Height(24), style.PaddingX(10)).
				OnClick(expandEarlier)
		})
	}
	return startIdx
}

// #026: arm scroll anchor right before expanding earlier channel messages.
func (pg *Page) armChannelScrollAnchor(ex *channelComposerExtra, activeID string) {
	if ex == nil || ex.scrollState == nil {
		return
	}
	oldY := myui.Untrack(func() float32 { return ex.scrollState.Y() })
	oldMaxY := myui.Untrack(func() float32 { return ex.scrollState.MaxY() })
	pg.extraMu.Lock()
	ux := getChannelUXLocked(ex)
	ux.scrollAnchorActive = true
	ux.scrollAnchorChannel = activeID
	ux.scrollAnchorOldY = oldY
	ux.scrollAnchorOldMaxY = oldMaxY
	pg.extraMu.Unlock()
}

func clearChannelScrollAnchorLocked(ex *channelComposerExtra) {
	if ex != nil && ex.ux != nil {
		ex.ux.scrollAnchorActive = false
	}
}

// #026: compensate scroll Y by deltaH after prepended earlier messages finish layout.
func (pg *Page) attachChannelScrollAnchorEffect(ex *channelComposerExtra) {
	if ex == nil || ex.scrollState == nil {
		return
	}
	myui.Effect(func() {
		newMaxY := ex.scrollState.MaxY()
		pg.extraMu.Lock()
		ux := getChannelUXLocked(ex)
		if ux.scrollAnchorActive && newMaxY > ux.scrollAnchorOldMaxY {
			targetY := ux.scrollAnchorOldY + (newMaxY - ux.scrollAnchorOldMaxY)
			ux.scrollAnchorActive = false
			pg.extraMu.Unlock()
			ex.scrollState.ScrollTo(0, targetY)
			return
		}
		pg.extraMu.Unlock()
	})
}

func (pg *Page) expandEarlierChannelTimeline(
	s *shell.Shell,
	ex *channelComposerExtra,
	list *myui.ListElement[chanTimelineRow, string],
	rowsMemo *myui.Memo[[]chanTimelineRow],
	r chanTimelineRow,
) {
	curRows := rowsMemo.Peek()
	anchorKey := ""
	for _, cr := range curRows {
		if cr.kind == chanRowMessage {
			anchorKey = cr.key
			break
		}
	}
	pg.extraMu.Lock()
	ux := getChannelUXLocked(ex)
	ux.pendingAnchorKey = anchorKey
	ux.pendingAnchorChannel = r.activeID
	if ex.channelVisibleLimit == nil {
		ex.channelVisibleLimit = make(map[string]int)
	}
	cur := ex.channelVisibleLimit[r.activeID]
	if cur <= 0 {
		cur = defaultChannelVisibleLimit
	}
	ex.channelVisibleLimit[r.activeID] = cur + defaultChannelVisibleLimit
	pg.extraMu.Unlock()
	if list != nil {
		list.HoldPlace()
	}
	if r.hasEarlierServer && r.oldestNum > 1 {
		pg.loadEarlierChannelMessages(s, r.activeID, r.oldestNum)
	}
	bumpIntSignal(ex.timelineRev)
	pg.applyPendingTimelineAnchor(ex, list, rowsMemo.Peek())
}

// #050 / #051 / #061: apply optimistic message overlays (reactions, pin, edit, hide-on-delete).
func applyChannelMsgOptimisticOverlay(msgs []protocol.ChatMessage, overlays map[protocol.MessageId]channelMsgOptimistic) []protocol.ChatMessage {
	if len(msgs) == 0 || len(overlays) == 0 {
		return msgs
	}
	out := make([]protocol.ChatMessage, 0, len(msgs))
	for _, m := range msgs {
		ov, ok := overlays[m.Id]
		if !ok {
			out = append(out, m)
			continue
		}
		if ov.hidden {
			continue
		}
		if ov.reactionsSet {
			m.Reactions = cloneChannelReactions(ov.reactions)
		}
		if ov.pinnedSet {
			if ov.pinned {
				ts := time.Now().UnixMilli()
				m.Pinned = &ts
			} else {
				m.Pinned = nil
			}
		}
		if ov.textSet {
			m.Text = ov.text
		}
		if ov.edited {
			ts := time.Now().UnixMilli()
			m.Edited = &ts
		}
		out = append(out, m)
	}
	return out
}

func cloneChannelReactions(in []protocol.Reaction) []protocol.Reaction {
	if len(in) == 0 {
		return nil
	}
	out := make([]protocol.Reaction, len(in))
	for i, r := range in {
		out[i] = protocol.Reaction{Emoji: r.Emoji, By: append([]string(nil), r.By...)}
	}
	return out
}

func toggleReactionSlice(cur []protocol.Reaction, emoji, selfID string, on bool) []protocol.Reaction {
	if selfID == "" {
		selfID = "user"
	}
	next := cloneChannelReactions(cur)
	found := false
	for i := range next {
		if next[i].Emoji != emoji {
			continue
		}
		found = true
		if on {
			if !slices.Contains(next[i].By, selfID) {
				next[i].By = append(next[i].By, selfID)
			}
		} else {
			filtered := next[i].By[:0]
			for _, who := range next[i].By {
				if who != selfID {
					filtered = append(filtered, who)
				}
			}
			next[i].By = filtered
		}
		break
	}
	if on && !found {
		next = append(next, protocol.Reaction{Emoji: emoji, By: []string{selfID}})
	}
	cleaned := next[:0]
	for _, r := range next {
		if len(r.By) > 0 {
			cleaned = append(cleaned, r)
		}
	}
	return cleaned
}

func (pg *Page) findChannelMessageLocked(s *shell.Shell, ex *channelComposerExtra, msgID protocol.MessageId) (protocol.ChatMessage, bool) {
	for _, list := range ex.channelMessages {
		for _, m := range list {
			if m.Id == msgID {
				return m, true
			}
		}
	}
	if s != nil && s.Bridge != nil {
		if col := s.Bridge.Collab(); col != nil && col.Chat != nil {
			for _, um := range col.Chat.UserMentions {
				if um.Message.Id == msgID {
					return um.Message, true
				}
			}
		}
	}
	return protocol.ChatMessage{}, false
}

func rollbackOptimisticMsgLocked(ex *channelComposerExtra, msgID protocol.MessageId, prev channelMsgOptimistic, hadPrev bool) {
	ux := getChannelUXLocked(ex)
	if hadPrev {
		ux.optimisticMsgs[msgID] = prev
	} else {
		delete(ux.optimisticMsgs, msgID)
	}
	ux.optimisticRev++
	ex.timelineCacheValid = false
}

// #050: optimistic toggle reaction with automatic rollback + error toast on RPC failure.
func (pg *Page) toggleMessageReactionOptimistic(s *shell.Shell, msgID protocol.MessageId, emoji string, on bool) error {
	if s == nil || s.Bridge == nil || msgID == "" || emoji == "" {
		return nil
	}
	ex := pg.getExtra()
	pg.extraMu.Lock()
	ux := getChannelUXLocked(ex)
	prevOpt, hadPrev := ux.optimisticMsgs[msgID]
	var baseReactions []protocol.Reaction
	if prevOpt.reactionsSet {
		baseReactions = prevOpt.reactions
	} else if found, ok := pg.findChannelMessageLocked(s, ex, msgID); ok {
		baseReactions = found.Reactions
	}
	nextOpt := prevOpt
	nextOpt.reactionsSet = true
	nextOpt.reactions = toggleReactionSlice(baseReactions, emoji, "user", on)
	ux.optimisticMsgs[msgID] = nextOpt
	ux.optimisticRev++
	ex.timelineCacheValid = false
	pg.extraMu.Unlock()
	bumpChannelUI(s, ex)

	var retErr error
	s.RunRPCAsync("channel-reaction-"+string(msgID), 5*time.Second, protocol.EndpointChannelReactionSet.Op(), protocol.ReactionSet{
		Id: msgID, Emoji: emoji, On: on,
	}, func(_ bridge.CallReply, err error) {
		retErr = err
		if err != nil {
			pg.extraMu.Lock()
			rollbackOptimisticMsgLocked(ex, msgID, prevOpt, hadPrev)
			pg.extraMu.Unlock()
			s.NotifyError(locales.ChannelsError(), err)
			bumpChannelUI(s, ex)
			return
		}
		pg.setChannelNotice(s, nil, locales.ChannelsNoticeReactionUpdated()+emoji)
	})
	return retErr
}

// #051: optimistic pin/unpin with automatic rollback + error toast on failure.
func (pg *Page) setMessagePinnedOptimistic(s *shell.Shell, msgID protocol.MessageId, pinned bool) error {
	if s == nil || s.Bridge == nil || msgID == "" {
		return nil
	}
	ex := pg.getExtra()
	pg.extraMu.Lock()
	ux := getChannelUXLocked(ex)
	prevOpt, hadPrev := ux.optimisticMsgs[msgID]
	prevPins := append([]protocol.ChatMessage(nil), ex.pinnedMessages...)
	nextOpt := prevOpt
	nextOpt.pinnedSet = true
	nextOpt.pinned = pinned
	ux.optimisticMsgs[msgID] = nextOpt
	if pinned {
		exists := false
		for _, pm := range ex.pinnedMessages {
			if pm.Id == msgID {
				exists = true
				break
			}
		}
		if !exists {
			if found, ok := pg.findChannelMessageLocked(s, ex, msgID); ok {
				ts := time.Now().UnixMilli()
				found.Pinned = &ts
				ex.pinnedMessages = append([]protocol.ChatMessage{found}, ex.pinnedMessages...)
			}
		}
	} else {
		kept := ex.pinnedMessages[:0]
		for _, pm := range ex.pinnedMessages {
			if pm.Id != msgID {
				kept = append(kept, pm)
			}
		}
		ex.pinnedMessages = kept
	}
	ux.optimisticRev++
	ex.timelineCacheValid = false
	pg.extraMu.Unlock()
	bumpChannelUI(s, ex)

	var retErr error
	s.RunRPCAsync("channel-pin-"+string(msgID), 5*time.Second, protocol.EndpointChannelPinSet.Op(), protocol.ChannelPinSetInput{
		Id: msgID, On: pinned,
	}, func(_ bridge.CallReply, err error) {
		retErr = err
		if err != nil {
			pg.extraMu.Lock()
			rollbackOptimisticMsgLocked(ex, msgID, prevOpt, hadPrev)
			ex.pinnedMessages = prevPins
			pg.extraMu.Unlock()
			s.NotifyError(locales.ChannelsError(), err)
			bumpChannelUI(s, ex)
			return
		}
		pg.setChannelNotice(s, nil, locales.ChannelsNoticePinUpdated())
	})
	return retErr
}

// #051: optimistic message edit with automatic rollback + error toast on failure.
func (pg *Page) updateChannelMessageOptimistic(s *shell.Shell, msgID protocol.MessageId, text string) error {
	trimmed := strings.TrimSpace(text)
	if s == nil || s.Bridge == nil || msgID == "" || trimmed == "" {
		return nil
	}
	ex := pg.getExtra()
	pg.extraMu.Lock()
	ux := getChannelUXLocked(ex)
	prevOpt, hadPrev := ux.optimisticMsgs[msgID]
	nextOpt := prevOpt
	nextOpt.textSet = true
	nextOpt.text = trimmed
	nextOpt.edited = true
	ux.optimisticMsgs[msgID] = nextOpt
	ux.optimisticRev++
	ex.timelineCacheValid = false
	pg.extraMu.Unlock()
	bumpChannelUI(s, ex)

	var retErr error
	s.RunRPCAsync("channel-edit-"+string(msgID), 5*time.Second, protocol.EndpointChannelMessageUpdate.Op(), protocol.MessageEdit{
		Id: msgID, Text: trimmed,
	}, func(_ bridge.CallReply, err error) {
		retErr = err
		if err != nil {
			pg.extraMu.Lock()
			rollbackOptimisticMsgLocked(ex, msgID, prevOpt, hadPrev)
			pg.extraMu.Unlock()
			s.NotifyError(locales.ChannelsError(), err)
			bumpChannelUI(s, ex)
			return
		}
		pg.setChannelNotice(s, nil, locales.ChannelsNoticeMessageEdited())
	})
	return retErr
}

// #051: optimistic immediate delete with automatic rollback + error toast on failure.
func (pg *Page) deleteChannelMessageOptimistic(s *shell.Shell, msgID protocol.MessageId) error {
	if s == nil || s.Bridge == nil || msgID == "" {
		return nil
	}
	ex := pg.getExtra()
	pg.extraMu.Lock()
	ux := getChannelUXLocked(ex)
	prevOpt, hadPrev := ux.optimisticMsgs[msgID]
	nextOpt := prevOpt
	nextOpt.hidden = true
	ux.optimisticMsgs[msgID] = nextOpt
	ux.optimisticRev++
	ex.timelineCacheValid = false
	pg.extraMu.Unlock()
	bumpChannelUI(s, ex)

	var retErr error
	s.RunRPCAsync("channel-del-"+string(msgID), 5*time.Second, protocol.EndpointChannelMessageDelete.Op(), protocol.ChannelMessageDeleteInput{
		Id: msgID,
	}, func(_ bridge.CallReply, err error) {
		retErr = err
		if err != nil {
			pg.extraMu.Lock()
			rollbackOptimisticMsgLocked(ex, msgID, prevOpt, hadPrev)
			pg.extraMu.Unlock()
			s.NotifyError(locales.ChannelsError(), err)
			bumpChannelUI(s, ex)
			return
		}
		pg.setChannelNotice(s, nil, locales.ChannelsNoticeMessageDeleted())
	})
	return retErr
}

// #061: single-click soft-delete with 5-second Undo Toast; commits RPC when countdown ends.
func (pg *Page) softDeleteChannelMessage(s *shell.Shell, msg MessageView) {
	if msg.ID == "" {
		return
	}
	ex := pg.getExtra()
	pg.extraMu.Lock()
	ux := getChannelUXLocked(ex)
	if old, ok := ux.pendingDeleteMsgs[msg.ID]; ok && old.cancel != nil {
		old.cancelled = true
		old.cancel()
	}
	prevOpt, hadPrev := ux.optimisticMsgs[msg.ID]
	nextOpt := prevOpt
	nextOpt.hidden = true
	ux.optimisticMsgs[msg.ID] = nextOpt
	ux.optimisticRev++
	ex.timelineCacheValid = false
	if ex.activeMsgID == msg.ID {
		ex.activeMsgID = ""
	}
	if ex.hoveredMsgID == msg.ID {
		ex.hoveredMsgID = ""
	}
	ex.moreMenuMsgID = ""
	ex.quickReactMsgID = ""
	ex.confirmDeleteMsgID = ""
	token := &pendingUndoDelete{prevOpt: prevOpt, hadPrev: hadPrev}
	ux.pendingDeleteMsgs[msg.ID] = token
	pg.extraMu.Unlock()
	bumpChannelUI(s, ex)

	commit := func() {
		pg.extraMu.Lock()
		cur, ok := ux.pendingDeleteMsgs[msg.ID]
		if !ok || cur != token || token.cancelled {
			pg.extraMu.Unlock()
			return
		}
		delete(ux.pendingDeleteMsgs, msg.ID)
		pg.extraMu.Unlock()
		_ = pg.DeleteChannelMessage(s, msg.ID)
	}

	if c := myui.Current(); c != nil {
		token.cancel = c.After(channelUndoDeleteDelay, commit)
	} else {
		commit()
		return
	}

	title, undoLabel := "已删除消息", "撤销"
	if !isChannelZh(s) {
		title, undoLabel = "Message deleted", "Undo"
	}
	s.NotifyUndo(title, truncateDisplayCols(strings.TrimSpace(msg.Text), 48), undoLabel, channelUndoDeleteDelay, func() {
		pg.extraMu.Lock()
		if token.cancelled {
			pg.extraMu.Unlock()
			return
		}
		token.cancelled = true
		cancelFn := token.cancel
		if ux.pendingDeleteMsgs[msg.ID] == token {
			delete(ux.pendingDeleteMsgs, msg.ID)
		}
		rollbackOptimisticMsgLocked(ex, msg.ID, token.prevOpt, token.hadPrev)
		pg.extraMu.Unlock()
		if cancelFn != nil {
			cancelFn()
		}
		bumpChannelUI(s, ex)
	})
}
