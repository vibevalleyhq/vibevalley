package core

import (
	"cmp"
	"reflect"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// KeepChannels is the maximum number of channels retained in live SpaceState; the DB keeps all.
const KeepChannels = 100

// feedRunMs is the maximum gap between messages by the same sender that share one header.
const feedRunMs int64 = 5 * 60_000

func emptyChat() protocol.Chat {
	return protocol.Chat{
		Channels:     []protocol.Channel{},
		UserMentions: []protocol.UserMention{},
	}
}

func trimChannelSlice(channels []protocol.Channel) []protocol.Channel {
	if len(channels) <= KeepChannels {
		return channels
	}
	ranked := make([]int, len(channels))
	for i := range ranked {
		ranked[i] = i
	}
	top := func(c protocol.Channel) int {
		if c.Type != protocol.ChannelTypeThread {
			return 1
		}
		return 0
	}
	lastNum := func(c protocol.Channel) int64 {
		if c.LastNumber != nil {
			return *c.LastNumber
		}
		return 0
	}
	slices.SortStableFunc(ranked, func(ai, bi int) int {
		a, b := channels[ai], channels[bi]
		if c := cmp.Compare(top(b), top(a)); c != 0 {
			return c
		}
		return cmp.Compare(lastNum(b), lastNum(a))
	})
	keep := make(map[string]struct{}, KeepChannels)
	for _, idx := range ranked[:KeepChannels] {
		keep[channels[idx].Id] = struct{}{}
	}
	out := make([]protocol.Channel, 0, KeepChannels)
	for _, ch := range channels {
		if _, ok := keep[ch.Id]; ok {
			out = append(out, ch)
		}
	}
	return out
}

// TrimChannels keeps at most KeepChannels channels, dropping the quietest threads.
func TrimChannels(chat protocol.Chat) protocol.Chat {
	cp := make([]protocol.Channel, len(chat.Channels))
	copy(cp, chat.Channels)
	chat.Channels = trimChannelSlice(cp)
	if chat.UserMentions == nil {
		chat.UserMentions = []protocol.UserMention{}
	}
	return chat
}

func trimAndSortChannels(channels []protocol.Channel) []protocol.Channel {
	channels = trimChannelSlice(channels)
	slices.SortFunc(channels, func(a, b protocol.Channel) int {
		return strings.Compare(a.Id, b.Id)
	})
	return channels
}

// WithUserMentions replaces state.Chat.UserMentions and reports whether it changed.
func WithUserMentions(state *protocol.SpaceState, mentions []protocol.UserMention) bool {
	if state == nil {
		return false
	}
	if state.Chat != nil {
		if len(state.Chat.UserMentions) == 0 && len(mentions) == 0 {
			return false
		}
		if reflect.DeepEqual(state.Chat.UserMentions, mentions) {
			return false
		}
	}
	if state.Chat == nil {
		empty := emptyChat()
		state.Chat = &empty
	}
	cp := make([]protocol.UserMention, len(mentions))
	copy(cp, mentions)
	state.Chat.UserMentions = cp
	return true
}

// WithMessage advances the channel's lastNumber in state when msg.Number is newer.
// Returns true when the message is news (newer than lastNumber, or channel not in state).
func WithMessage(state *protocol.SpaceState, msg protocol.ChatMessage, at int64) bool {
	_ = at
	if state == nil || state.Chat == nil {
		return true
	}
	for i := range state.Chat.Channels {
		c := &state.Chat.Channels[i]
		if c.Id != msg.Channel {
			continue
		}
		var prev int64
		if c.LastNumber != nil {
			prev = *c.LastNumber
		}
		if msg.Number <= prev {
			return false
		}
		n := msg.Number
		c.LastNumber = &n
		return true
	}
	return true
}

// WithChannel upserts ch into state.Chat, trimming to KeepChannels and sorting by Id.
// Returns false if an identical channel is already present.
func WithChannel(state *protocol.SpaceState, ch protocol.Channel) bool {
	if state == nil {
		return false
	}
	if state.Chat != nil {
		for _, existing := range state.Chat.Channels {
			if existing.Id == ch.Id && reflect.DeepEqual(existing, ch) {
				return false
			}
		}
	} else {
		empty := emptyChat()
		state.Chat = &empty
	}
	kept := make([]protocol.Channel, 0, len(state.Chat.Channels)+1)
	for _, existing := range state.Chat.Channels {
		if existing.Id != ch.Id {
			kept = append(kept, existing)
		}
	}
	kept = append(kept, ch)
	state.Chat.Channels = trimAndSortChannels(kept)
	return true
}

// ChannelSummaryOf computes total unread count across all channels plus per-channel
// unread rolled up with direct child threads.
func ChannelSummaryOf(chat *protocol.Chat) protocol.ChannelSummary {
	var channels []protocol.Channel
	if chat != nil {
		channels = chat.Channels
	}
	var unreadTotal int64
	childrenUnread := make(map[string]int64)
	for i := range channels {
		c := &channels[i]
		var n int64
		if c.Unread != nil {
			n = *c.Unread
		}
		unreadTotal += n
		if c.Parent != nil && *c.Parent != c.Id {
			childrenUnread[*c.Parent] += n
		}
	}
	unreadUnder := make(map[string]int64, len(channels))
	for i := range channels {
		c := &channels[i]
		var own int64
		if c.Unread != nil {
			own = *c.Unread
		}
		unreadUnder[c.Id] = own + childrenUnread[c.Id]
	}
	return protocol.ChannelSummary{
		UnreadTotal: unreadTotal,
		UnreadUnder: unreadUnder,
	}
}

// SortChannelsForSidebar orders channels in place for sidebar display:
// default first; open before archived; open placed (position) ascending, then by latest
// activity newest first; archived newest first; ties by id.
func SortChannelsForSidebar(channels []protocol.Channel) {
	activity := func(c protocol.Channel) int64 {
		if c.Last != nil {
			return c.Last.At
		}
		return c.At
	}
	slices.SortStableFunc(channels, func(a, b protocol.Channel) int {
		if a.Default != b.Default {
			if a.Default {
				return -1
			}
			return 1
		}
		aArch := a.Archived != nil
		bArch := b.Archived != nil
		if aArch != bArch {
			if !aArch {
				return -1
			}
			return 1
		}
		if aArch && bArch {
			if c := cmp.Compare(*b.Archived, *a.Archived); c != 0 {
				return c
			}
		}
		aNoPos := a.Position == nil
		bNoPos := b.Position == nil
		if aNoPos != bNoPos {
			if !aNoPos {
				return -1
			}
			return 1
		}
		if !aNoPos && !bNoPos {
			if c := cmp.Compare(*a.Position, *b.Position); c != 0 {
				return c
			}
		}
		if c := cmp.Compare(activity(b), activity(a)); c != 0 {
			return c
		}
		return strings.Compare(a.Id, b.Id)
	})
}

// MergeChannelMessages merges incoming messages into held in ascending message number order,
// replacing an existing copy unless the incoming revision is older.
func MergeChannelMessages(held *[]protocol.ChatMessage, more []protocol.ChatMessage) {
	if held == nil {
		return
	}
	for _, m := range more {
		idx, found := slices.BinarySearchFunc(*held, m.Number, func(h protocol.ChatMessage, target int64) int {
			return cmp.Compare(h.Number, target)
		})
		if found {
			if m.Revision >= (*held)[idx].Revision {
				(*held)[idx] = m
			}
		} else {
			*held = slices.Insert(*held, idx, m)
		}
	}
}

// ForUser reports whether message m should notify the user under notify setting.
func ForUser(m protocol.ChatMessage, notify protocol.Notify) bool {
	mentionsUser := false
	for _, x := range m.Mentions {
		if x == protocol.Everyone {
			mentionsUser = true
			break
		}
		if p, ok := protocol.ParseParticipantId(x); ok && p.IsHuman() {
			mentionsUser = true
			break
		}
	}
	if m.Actor.IsHuman() || notify == protocol.NotifyNone {
		return false
	}
	if notify == protocol.NotifyMentions {
		return mentionsUser
	}
	switch m.Kind {
	case protocol.MessageKindReport, protocol.MessageKindDispatch:
		return true
	case protocol.MessageKindChat:
		isOrch := m.Actor.Kind == protocol.ActorKindAgent &&
			m.Actor.Role != nil &&
			*m.Actor.Role == protocol.AgentRoleOrchestrator
		return isOrch || mentionsUser
	case protocol.MessageKindNotice:
		return false
	default:
		return false
	}
}

// FoldFeed computes which feed entries continue the previous sender run and which start a new day.
func FoldFeed(entries []protocol.FeedFoldEntry) []protocol.FeedFoldRow {
	rows := make([]protocol.FeedFoldRow, len(entries))
	hasDay := false
	day := ""
	for i, e := range entries {
		newDay := !hasDay || day != e.DayKey
		hasDay = true
		day = e.DayKey
		continues := false
		if !newDay && i > 0 {
			before := entries[i-1]
			continues = !e.IsReply &&
				!before.HasReactions &&
				!before.StartsThread &&
				e.Sender != "" &&
				before.Sender == e.Sender &&
				e.At-before.At < feedRunMs &&
				before.DayKey == e.DayKey
		}
		rows[i] = protocol.FeedFoldRow{
			Continues: continues,
			NewDay:    newDay,
		}
	}
	return rows
}

// RankSwitchTargets ranks quick-switcher target indices for query, best first, truncated to max.
func RankSwitchTargets(targets []protocol.SwitchTarget, query string, maxResults int, spelled func(text, q string) bool) []uint32 {
	typed := strings.ToLower(strings.TrimSpace(query))
	if rest, ok := strings.CutPrefix(typed, "＃"); ok {
		typed = "#" + rest
	}
	if rest, ok := strings.CutPrefix(typed, "＠"); ok {
		typed = "@" + rest
	}
	var only byte
	words := typed
	if len(typed) > 0 && (typed[0] == '#' || typed[0] == '@') {
		only = typed[0]
		words = typed[1:]
	}
	startsRank := func(t protocol.SwitchTarget) uint8 {
		label := strings.ToLower(t.Label)
		bare := label
		if rest, ok := strings.CutPrefix(label, "#"); ok {
			bare = rest
		} else if rest, ok := strings.CutPrefix(label, "@"); ok {
			bare = rest
		}
		if words == "" || !strings.HasPrefix(bare, words) {
			return 1
		}
		return 0
	}

	kept := make([]uint32, 0, len(targets))
	for i, t := range targets {
		kindOK := true
		switch only {
		case '#':
			kindOK = t.Kind == protocol.SwitchTargetKindChannel || t.Kind == protocol.SwitchTargetKindThread
		case '@':
			kindOK = t.Kind == protocol.SwitchTargetKindDirect || t.Kind == protocol.SwitchTargetKindProfile
		}
		if kindOK && spelled(t.Label, words) {
			kept = append(kept, uint32(i))
		}
	}
	slices.SortStableFunc(kept, func(ai, bi uint32) int {
		a, b := targets[ai], targets[bi]
		if c := cmp.Compare(startsRank(a), startsRank(b)); c != 0 {
			return c
		}
		if c := cmp.Compare(b.Unread, a.Unread); c != 0 {
			return c
		}
		if c := cmp.Compare(b.At, a.At); c != 0 {
			return c
		}
		return strings.Compare(a.Id, b.Id)
	})
	if maxResults >= 0 && len(kept) > maxResults {
		kept = kept[:maxResults]
	}
	return kept
}
