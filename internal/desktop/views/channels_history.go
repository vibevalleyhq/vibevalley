package views

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

const (
	defaultChannelVisibleLimit = 30
	channelUndoDeleteDelay     = 5 * time.Second
)

type channelMsgOptimistic struct {
	reactionsSet bool
	reactions    []protocol.Reaction
	pinnedSet    bool
	pinned       bool
	textSet      bool
	text         string
	edited       bool
	hidden       bool
}

type pendingUndoDelete struct {
	cancelled bool
	cancel    func()
	prevOpt   channelMsgOptimistic
	hadPrev   bool
}

type pendingUndoCron struct {
	cron      protocol.Cron
	index     int
	fromSlice bool
	cancelled bool
	cancel    func()
}

type channelUXState struct {
	// #026 scroll anchor compensation when prepending earlier messages
	scrollAnchorActive  bool
	scrollAnchorChannel string
	scrollAnchorOldY    float32
	scrollAnchorOldMaxY float32

	// #031 reactive right-panel state so reading column padding compresses without rebuilding rows
	rightPanelOpenSig *myui.Signal[bool]

	// #044 recently visited channels order (most-recent first)
	recentChannels []string

	// #050 / #051 / #061 optimistic message overlay & delayed undo-delete tokens
	optimisticMsgs    map[protocol.MessageId]channelMsgOptimistic
	optimisticRev     int64
	pendingDeleteMsgs map[protocol.MessageId]*pendingUndoDelete

	// #062 delayed undo-delete tokens for crons
	pendingDeleteCrons map[string]*pendingUndoCron

	// #099 editable Promote-to-Issue dialog state
	promoteIssueOpenSig *myui.Signal[bool]
	promoteIssueTitle   *myui.Signal[string]
	promoteIssueDesc    *myui.Signal[string]
	promoteIssueRepo    *myui.Signal[string]
	promoteIssueChannel string

	// #103 connector backlog alert banner dismissal / optimistic clear state
	dismissedBacklog map[string]int64
	clearedBacklog   map[string]int64
}

func getChannelUXLocked(ex *channelComposerExtra) *channelUXState {
	if ex.ux != nil {
		return ex.ux
	}
	ux := &channelUXState{
		rightPanelOpenSig:   myui.NewSignal(ex.rightPanel != ChannelPanelNone),
		optimisticMsgs:      make(map[protocol.MessageId]channelMsgOptimistic),
		pendingDeleteMsgs:   make(map[protocol.MessageId]*pendingUndoDelete),
		pendingDeleteCrons:  make(map[string]*pendingUndoCron),
		promoteIssueOpenSig: myui.NewSignal(false),
		promoteIssueTitle:   myui.NewSignal(""),
		promoteIssueDesc:    myui.NewSignal(""),
		promoteIssueRepo:    myui.NewSignal(""),
		dismissedBacklog:    make(map[string]int64),
		clearedBacklog:      make(map[string]int64),
	}
	ex.ux = ux
	return ux
}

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

func (w *Workbench) ensureChannelMessagesLoaded(s *shell.Shell, activeID string, activeCh *protocol.Channel, collabSeq int64) {
	if s == nil || s.Bridge == nil || activeID == "" || activeCh == nil {
		return
	}
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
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
		channelExtraMu.Unlock()
		return
	}
	ex.channelMessagesLoading[activeID] = true
	channelExtraMu.Unlock()

	limit := int64(200)
	req := protocol.ChannelMessageListInput{
		Id:    activeID,
		Limit: &limit,
	}
	if activeCh.LastNumber != nil && *activeCh.LastNumber > 0 {
		before := *activeCh.LastNumber + 1
		req.Before = &before
	}
	w.RunRPCAsync(s, "channel-msg-list-"+activeID, 5*time.Second, protocol.EndpointChannelMessageList.Op(), req, func(raw bridge.CallReply, err error) {
		var fetched []protocol.ChatMessage
		if err == nil && len(raw.Payload) > 0 {
			_ = json.Unmarshal(raw.Payload, &fetched)
		}
		changed := false
		channelExtraMu.Lock()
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
		channelExtraMu.Unlock()

		if len(fetched) > 0 {
			bodySet := make(map[string]bool, len(fetched))
			for _, m := range fetched {
				if trimmed := strings.TrimSpace(m.Text); trimmed != "" {
					bodySet[trimmed] = true
				}
			}
			w.mu.Lock()
			if locals := w.LocalMessages[activeID]; len(locals) > 0 {
				kept := locals[:0]
				for _, lm := range locals {
					if lm.Optimistic && bodySet[strings.TrimSpace(lm.Body)] {
						changed = true
						continue
					}
					kept = append(kept, lm)
				}
				if len(kept) == 0 {
					delete(w.LocalMessages, activeID)
				} else {
					w.LocalMessages[activeID] = kept
				}
			}
			w.mu.Unlock()
		}
		if changed {
			bumpIntSignal(ex.timelineRev)
		}
	})
}

func (w *Workbench) loadEarlierChannelMessages(s *shell.Shell, channelID string, beforeNumber int64) {
	if s == nil || s.Bridge == nil || channelID == "" || beforeNumber <= 1 {
		return
	}
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	if ex.channelMessagesLoading[channelID] {
		channelExtraMu.Unlock()
		return
	}
	if ex.channelMessagesLoading == nil {
		ex.channelMessagesLoading = make(map[string]bool)
	}
	ex.channelMessagesLoading[channelID] = true
	channelExtraMu.Unlock()

	limit := int64(200)
	before := beforeNumber
	req := protocol.ChannelMessageListInput{
		Id:     channelID,
		Before: &before,
		Limit:  &limit,
	}
	w.RunRPCAsync(s, "channel-msg-earlier-"+channelID, 5*time.Second, protocol.EndpointChannelMessageList.Op(), req, func(raw bridge.CallReply, err error) {
		var older []protocol.ChatMessage
		if err == nil && len(raw.Payload) > 0 {
			_ = json.Unmarshal(raw.Payload, &older)
		}
		channelExtraMu.Lock()
		delete(ex.channelMessagesLoading, channelID)
		if len(older) > 0 {
			if ex.channelMessages == nil {
				ex.channelMessages = make(map[string][]protocol.ChatMessage)
			}
			ex.channelMessages[channelID] = mergeChannelMessages(older, ex.channelMessages[channelID])
			ex.timelineCacheValid = false
		}
		channelExtraMu.Unlock()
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

func (w *Workbench) renderChannelLoadEarlierControl(
	s *shell.Shell,
	p components.Palette,
	ex *channelComposerExtra,
	activeID string,
	chanMsgs []protocol.ChatMessage,
) int {
	channelExtraMu.Lock()
	visibleLimit := ex.channelVisibleLimit[activeID]
	if visibleLimit <= 0 {
		visibleLimit = defaultChannelVisibleLimit
	}
	hasServerHistory := len(ex.channelMessages[activeID]) > 0
	channelExtraMu.Unlock()

	startIdx := max(0, len(chanMsgs)-visibleLimit)
	hasEarlierLocal := startIdx > 0
	hasEarlierServer := startIdx == 0 && hasServerHistory && len(chanMsgs) > 0 && chanMsgs[0].Number > 1
	if hasEarlierLocal || hasEarlierServer {
		oldestNum := int64(0)
		if len(chanMsgs) > 0 {
			oldestNum = chanMsgs[0].Number
		}
		myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.Center)).Children(func() {
			components.ActionButtonWithIcon("moveUp", locales.ChatLoadEarlierMessages(), components.ButtonSecondary, p).
				Label("channel-load-earlier").
				Style(style.Height(26), style.PaddingX(10)).
				OnClick(func() {
					w.armChannelScrollAnchor(ex, activeID)
					channelExtraMu.Lock()
					if ex.channelVisibleLimit == nil {
						ex.channelVisibleLimit = make(map[string]int)
					}
					cur := ex.channelVisibleLimit[activeID]
					if cur <= 0 {
						cur = defaultChannelVisibleLimit
					}
					ex.channelVisibleLimit[activeID] = cur + defaultChannelVisibleLimit
					channelExtraMu.Unlock()
					if hasEarlierServer && oldestNum > 1 {
						w.loadEarlierChannelMessages(s, activeID, oldestNum)
					}
					bumpIntSignal(ex.timelineRev)
				})
		})
	}
	return startIdx
}

// #026: arm scroll anchor right before expanding earlier channel messages.
func (w *Workbench) armChannelScrollAnchor(ex *channelComposerExtra, activeID string) {
	if ex == nil || ex.scrollState == nil {
		return
	}
	oldY := myui.Untrack(func() float32 { return ex.scrollState.Y() })
	oldMaxY := myui.Untrack(func() float32 { return ex.scrollState.MaxY() })
	channelExtraMu.Lock()
	ux := getChannelUXLocked(ex)
	ux.scrollAnchorActive = true
	ux.scrollAnchorChannel = activeID
	ux.scrollAnchorOldY = oldY
	ux.scrollAnchorOldMaxY = oldMaxY
	channelExtraMu.Unlock()
}

func clearChannelScrollAnchorLocked(ex *channelComposerExtra) {
	if ex != nil && ex.ux != nil {
		ex.ux.scrollAnchorActive = false
	}
}

// #026: compensate scroll Y by deltaH after prepended earlier messages finish layout.
func attachChannelScrollAnchorEffect(ex *channelComposerExtra) {
	if ex == nil || ex.scrollState == nil {
		return
	}
	myui.Effect(func() {
		newMaxY := ex.scrollState.MaxY()
		channelExtraMu.Lock()
		ux := getChannelUXLocked(ex)
		if ux.scrollAnchorActive && newMaxY > ux.scrollAnchorOldMaxY {
			targetY := ux.scrollAnchorOldY + (newMaxY - ux.scrollAnchorOldMaxY)
			ux.scrollAnchorActive = false
			channelExtraMu.Unlock()
			ex.scrollState.ScrollTo(0, targetY)
			return
		}
		channelExtraMu.Unlock()
	})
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

func (w *Workbench) findChannelMessageLocked(s *shell.Shell, ex *channelComposerExtra, msgID protocol.MessageId) (protocol.ChatMessage, bool) {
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
func (w *Workbench) toggleMessageReactionOptimistic(s *shell.Shell, msgID protocol.MessageId, emoji string, on bool) error {
	if s == nil || s.Bridge == nil || msgID == "" || emoji == "" {
		return nil
	}
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	ux := getChannelUXLocked(ex)
	prevOpt, hadPrev := ux.optimisticMsgs[msgID]
	var baseReactions []protocol.Reaction
	if prevOpt.reactionsSet {
		baseReactions = prevOpt.reactions
	} else if found, ok := w.findChannelMessageLocked(s, ex, msgID); ok {
		baseReactions = found.Reactions
	}
	nextOpt := prevOpt
	nextOpt.reactionsSet = true
	nextOpt.reactions = toggleReactionSlice(baseReactions, emoji, "user", on)
	ux.optimisticMsgs[msgID] = nextOpt
	ux.optimisticRev++
	ex.timelineCacheValid = false
	channelExtraMu.Unlock()
	bumpChannelUI(s, ex)

	var retErr error
	w.RunRPCAsync(s, "channel-reaction-"+string(msgID), 5*time.Second, protocol.EndpointChannelReactionSet.Op(), protocol.ReactionSet{
		Id: msgID, Emoji: emoji, On: on,
	}, func(_ bridge.CallReply, err error) {
		retErr = err
		if err != nil {
			channelExtraMu.Lock()
			rollbackOptimisticMsgLocked(ex, msgID, prevOpt, hadPrev)
			channelExtraMu.Unlock()
			s.NotifyError(locales.ChannelsError(), err)
			bumpChannelUI(s, ex)
			return
		}
		w.setChannelNotice(s, nil, locales.ChannelsNoticeReactionUpdated()+emoji)
	})
	return retErr
}

// #051: optimistic pin/unpin with automatic rollback + error toast on failure.
func (w *Workbench) setMessagePinnedOptimistic(s *shell.Shell, msgID protocol.MessageId, pinned bool) error {
	if s == nil || s.Bridge == nil || msgID == "" {
		return nil
	}
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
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
			if found, ok := w.findChannelMessageLocked(s, ex, msgID); ok {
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
	channelExtraMu.Unlock()
	bumpChannelUI(s, ex)

	var retErr error
	w.RunRPCAsync(s, "channel-pin-"+string(msgID), 5*time.Second, protocol.EndpointChannelPinSet.Op(), protocol.ChannelPinSetInput{
		Id: msgID, On: pinned,
	}, func(_ bridge.CallReply, err error) {
		retErr = err
		if err != nil {
			channelExtraMu.Lock()
			rollbackOptimisticMsgLocked(ex, msgID, prevOpt, hadPrev)
			ex.pinnedMessages = prevPins
			channelExtraMu.Unlock()
			s.NotifyError(locales.ChannelsError(), err)
			bumpChannelUI(s, ex)
			return
		}
		w.setChannelNotice(s, nil, locales.ChannelsNoticePinUpdated())
	})
	return retErr
}

// #051: optimistic message edit with automatic rollback + error toast on failure.
func (w *Workbench) updateChannelMessageOptimistic(s *shell.Shell, msgID protocol.MessageId, text string) error {
	trimmed := strings.TrimSpace(text)
	if s == nil || s.Bridge == nil || msgID == "" || trimmed == "" {
		return nil
	}
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	ux := getChannelUXLocked(ex)
	prevOpt, hadPrev := ux.optimisticMsgs[msgID]
	nextOpt := prevOpt
	nextOpt.textSet = true
	nextOpt.text = trimmed
	nextOpt.edited = true
	ux.optimisticMsgs[msgID] = nextOpt
	ux.optimisticRev++
	ex.timelineCacheValid = false
	channelExtraMu.Unlock()
	bumpChannelUI(s, ex)

	var retErr error
	w.RunRPCAsync(s, "channel-edit-"+string(msgID), 5*time.Second, protocol.EndpointChannelMessageUpdate.Op(), protocol.MessageEdit{
		Id: msgID, Text: trimmed,
	}, func(_ bridge.CallReply, err error) {
		retErr = err
		if err != nil {
			channelExtraMu.Lock()
			rollbackOptimisticMsgLocked(ex, msgID, prevOpt, hadPrev)
			channelExtraMu.Unlock()
			s.NotifyError(locales.ChannelsError(), err)
			bumpChannelUI(s, ex)
			return
		}
		w.setChannelNotice(s, nil, locales.ChannelsNoticeMessageEdited())
	})
	return retErr
}

// #051: optimistic immediate delete with automatic rollback + error toast on failure.
func (w *Workbench) deleteChannelMessageOptimistic(s *shell.Shell, msgID protocol.MessageId) error {
	if s == nil || s.Bridge == nil || msgID == "" {
		return nil
	}
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	ux := getChannelUXLocked(ex)
	prevOpt, hadPrev := ux.optimisticMsgs[msgID]
	nextOpt := prevOpt
	nextOpt.hidden = true
	ux.optimisticMsgs[msgID] = nextOpt
	ux.optimisticRev++
	ex.timelineCacheValid = false
	channelExtraMu.Unlock()
	bumpChannelUI(s, ex)

	var retErr error
	w.RunRPCAsync(s, "channel-del-"+string(msgID), 5*time.Second, protocol.EndpointChannelMessageDelete.Op(), protocol.ChannelMessageDeleteInput{
		Id: msgID,
	}, func(_ bridge.CallReply, err error) {
		retErr = err
		if err != nil {
			channelExtraMu.Lock()
			rollbackOptimisticMsgLocked(ex, msgID, prevOpt, hadPrev)
			channelExtraMu.Unlock()
			s.NotifyError(locales.ChannelsError(), err)
			bumpChannelUI(s, ex)
			return
		}
		w.setChannelNotice(s, nil, locales.ChannelsNoticeMessageDeleted())
	})
	return retErr
}

// #061: single-click soft-delete with 5-second Undo Toast; commits RPC when countdown ends.
func (w *Workbench) softDeleteChannelMessage(s *shell.Shell, msg channelMsgView) {
	if msg.ID == "" {
		return
	}
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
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
	channelExtraMu.Unlock()
	bumpChannelUI(s, ex)

	commit := func() {
		channelExtraMu.Lock()
		cur, ok := ux.pendingDeleteMsgs[msg.ID]
		if !ok || cur != token || token.cancelled {
			channelExtraMu.Unlock()
			return
		}
		delete(ux.pendingDeleteMsgs, msg.ID)
		channelExtraMu.Unlock()
		_ = w.DeleteChannelMessage(s, msg.ID)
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
		channelExtraMu.Lock()
		if token.cancelled {
			channelExtraMu.Unlock()
			return
		}
		token.cancelled = true
		cancelFn := token.cancel
		if ux.pendingDeleteMsgs[msg.ID] == token {
			delete(ux.pendingDeleteMsgs, msg.ID)
		}
		rollbackOptimisticMsgLocked(ex, msg.ID, token.prevOpt, token.hadPrev)
		channelExtraMu.Unlock()
		if cancelFn != nil {
			cancelFn()
		}
		bumpChannelUI(s, ex)
	})
}
