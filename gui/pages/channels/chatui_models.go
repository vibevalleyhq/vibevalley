package channels

import (
	"fmt"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/pinyin"
)

// ParseTypedChannelTrigger detects an active @mention, #issue, or leading /command autocomplete token before caret.
func parseTypedChannelTriggerImpl(text string, caret int) (ChannelTriggerMatch, bool) {
	if caret < 0 || caret > len(text) {
		caret = len(text)
	}
	prefix := text[:caret]
	for i := len(prefix) - 1; i >= 0; i-- {
		ch := prefix[i]
		if ch == ' ' || ch == '\n' || ch == '\t' {
			return ChannelTriggerMatch{}, false
		}
		if ch == '/' && i == 0 {
			return ChannelTriggerMatch{
				Trigger: '/',
				Start:   0,
				Query:   prefix[1:],
			}, true
		}
		if ch == '@' || ch == '#' {
			if i > 0 && prefix[i-1] != ' ' && prefix[i-1] != '\n' && prefix[i-1] != '\t' {
				return ChannelTriggerMatch{}, false
			}
			return ChannelTriggerMatch{
				Trigger: ch,
				Start:   i,
				Query:   prefix[i+1:],
			}, true
		}
	}
	return ChannelTriggerMatch{}, false
}

// FilterChannelNameables filters autocomplete candidates by token/name prefix or substring (max 6 rows matching mentions.ts).
func filterChannelNameablesImpl(all []ChannelNameable, query string) []ChannelNameable {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]ChannelNameable, 0, 6)
	for _, item := range all {
		tok := strings.ToLower(strings.TrimLeft(item.Token, "@#/"))
		name := strings.ToLower(item.Name)
		if q == "" || strings.Contains(tok, q) || strings.Contains(name, q) {
			out = append(out, item)
			if len(out) >= 6 {
				break
			}
		}
	}
	return out
}

// InsertChannelToken replaces text[start:caret] with token + trailing space matching mentions.ts:insertName.
func insertChannelTokenImpl(text string, caret, start int, token string) (string, int) {
	if start < 0 {
		start = 0
	}
	if start > len(text) {
		start = len(text)
	}
	if caret < start {
		caret = start
	}
	if caret > len(text) {
		caret = len(text)
	}
	next := text[:start] + token + " " + text[caret:]
	return next, start + len(token) + 1
}

// SpellOutChannelMentions rewrites picked human labels (@沈括) to their canonical protocol tokens (@agent:ext-arch).
func spellOutChannelMentionsImpl(text string, picked []PickedChannelName) string {
	out := text
	for _, pk := range picked {
		if pk.Shown == "" || pk.Token == "" || pk.Shown == pk.Token {
			continue
		}
		out = strings.ReplaceAll(out, pk.Shown, pk.Token)
	}
	return out
}

// BuildChannelMentionCandidates collects live @orchestrator, @everyone, and active sessions.
func buildChannelMentionCandidatesImpl(sessions []protocol.SessionView) []ChannelNameable {
	return buildChannelAgentMentionCandidates(nil, sessions)
}

// BuildChannelAgentMentionCandidates merges enabled workspace agents (including idle teammates)
// with live sessions so multi-bot @mentions are always discoverable.
func buildChannelAgentMentionCandidates(agents []protocol.Agent, sessions []protocol.SessionView) []ChannelNameable {
	out := []ChannelNameable{
		{Token: "@orchestrator", Name: locales.ChannelsOrchestratorName(), Note: locales.ChannelsOrchestratorNote(), Shown: "@" + locales.ChannelsOrchestratorName(), IsAgent: true},
	}
	seen := map[string]bool{"orchestrator": true}
	for _, ag := range agents {
		if !ag.Enabled {
			continue
		}
		handle := strings.TrimSpace(ag.Code)
		if handle == "" {
			handle = ag.Id
		}
		key := strings.ToLower(handle)
		if seen[key] || seen[strings.ToLower(ag.Id)] {
			continue
		}
		seen[key] = true
		seen[strings.ToLower(ag.Id)] = true
		name := strings.TrimSpace(ag.Name)
		if name == "" {
			name = handle
		}
		seen[strings.ToLower(name)] = true
		out = append(out, ChannelNameable{
			Token:   "@" + handle,
			Name:    name,
			Note:    ag.Runtime,
			Shown:   "@" + handle,
			IsAgent: true,
		})
	}
	for _, sess := range sessions {
		name := strings.TrimSpace(sess.Name)
		if name == "" {
			name = string(sess.Id)
		}
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, ChannelNameable{
			Token:   "@" + string(sess.Id),
			Name:    name,
			Note:    sess.Runtime,
			Shown:   "@" + name,
			IsAgent: true,
		})
	}
	if len(sessions) > 1 || len(agents) > 1 {
		out = append(out, ChannelNameable{Token: "@everyone", Name: locales.ChannelsEveryoneName(), Note: locales.ChannelsEveryoneNote(), Shown: "@everyone"})
	}
	return out
}

// BuildChannelSlashCommandCandidates returns zero-token channel Bot slash commands for composer / autocomplete.
func buildChannelSlashCommandCandidates() []ChannelNameable {
	return []ChannelNameable{
		{Token: "/status", Name: locales.ChannelsSlashStatusName(), Note: locales.ChannelsSlashNoteZeroToken()},
		{Token: "/machine", Name: locales.ChannelsSlashMachineName(), Note: locales.ChannelsSlashNoteZeroToken()},
		{Token: "/bash ", Name: locales.ChannelsSlashBashName(), Note: locales.ChannelsSlashNoteZeroToken()},
		{Token: "/mode edits", Name: locales.ChannelsSlashModeEditsName(), Note: locales.ChannelsSlashNoteMode()},
		{Token: "/mode plan", Name: locales.ChannelsSlashModePlanName(), Note: locales.ChannelsSlashNoteMode()},
		{Token: "/mode ask", Name: locales.ChannelsSlashModeAskName(), Note: locales.ChannelsSlashNoteMode()},
		{Token: "/mode bypass", Name: locales.ChannelsSlashModeBypassName(), Note: locales.ChannelsSlashNoteMode()},
		{Token: "/approve", Name: locales.ChannelsSlashApproveName(), Note: locales.ChannelsSlashNotePerm()},
		{Token: "/approve always", Name: locales.ChannelsSlashApproveAlwaysName(), Note: locales.ChannelsSlashNotePerm()},
		{Token: "/deny", Name: locales.ChannelsSlashDenyName(), Note: locales.ChannelsSlashNotePerm()},
		{Token: "/stop", Name: locales.ChannelsSlashStopName(), Note: locales.ChannelsSlashNoteCtrl()},
		{Token: "/reset", Name: locales.ChannelsSlashResetName(), Note: locales.ChannelsSlashNoteCtrl()},
	}
}

// BuildChannelHashRefCandidates collects #N issues for composer # autocomplete.
func buildChannelHashRefCandidates(issues []protocol.Issue) []ChannelNameable {
	out := make([]ChannelNameable, 0, len(issues))
	for _, iss := range issues {
		out = append(out, ChannelNameable{
			Token:       fmt.Sprintf("#%d", iss.Number),
			Name:        iss.Title,
			Note:        string(iss.Status),
			IssueID:     iss.Id,
			IssueStatus: iss.Status,
		})
	}
	return out
}

// EmojiGroup groups emojis by category inside EmojiPicker.
type emojiGroup struct {
	ID    string
	Label string
	Items []string
}

func emojiGroupLabel(id string) string {
	switch id {
	case "faces":
		return locales.ChannelsEmojiGroupFaces()
	case "hands":
		return locales.ChannelsEmojiGroupHands()
	case "work":
		return locales.ChannelsEmojiGroupWork()
	case "celebrate":
		return locales.ChannelsEmojiGroupCelebrate()
	default:
		return id
	}
}

// ChannelEmojiGroups provides categorized emoji groups matching EmojiPicker.tsx.
var channelEmojiGroups = []emojiGroup{
	{ID: "faces", Label: "faces", Items: []string{"😀", "😄", "😅", "😂", "🙂", "😉", "😊", "🥰", "🤔", "😎", "🥳", "🤯"}},
	{ID: "hands", Label: "hands", Items: []string{"👍", "👎", "👏", "🙌", "🤝", "🙏", "👌", "✌️", "💪", "🫡"}},
	{ID: "work", Label: "work", Items: []string{"🚀", "🔥", "⚡", "✨", "🐛", "🔧", "📌", "📝", "✅", "❌", "⚠️", "👀"}}, //cse:allow ui-glyph emoji reaction picker
	{ID: "celebrate", Label: "celebrate", Items: []string{"🎉", "🎊", "🏆", "🥇", "❤️", "💚", "🌟", "💡"}},
}

// FilterChannelEmojis searches emojis by group label or emoji glyph.
func filterChannelEmojisImpl(query string) []string {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return QuickReactions
	}
	var out []string
	for _, g := range channelEmojiGroups {
		if strings.Contains(strings.ToLower(g.ID), q) || strings.Contains(strings.ToLower(g.Label), q) || strings.Contains(strings.ToLower(emojiGroupLabel(g.ID)), q) {
			out = append(out, g.Items...)
			continue
		}
		for _, em := range g.Items {
			if strings.Contains(em, q) {
				out = append(out, em)
			}
		}
	}
	return out
}

// ChannelReactionNextOn mirrors EmojiPicker.tsx:12 — toggles off if selfID already reacted, else on.
func channelReactionNextOnImpl(reactions []protocol.Reaction, emoji, selfID string) bool {
	if selfID == "" {
		selfID = "user"
	}
	for _, rx := range reactions {
		if rx.Emoji != emoji {
			continue
		}
		if slices.Contains(rx.By, selfID) {
			return false
		}
	}
	return true
}

// FilterQuickSwitchTargets fuzzy-matches channels, threads, DMs, and local teammate profiles for QuickSwitcher (⌘J).
func filterQuickSwitchTargetsImpl(channels []protocol.Channel, sessions []protocol.SessionView, query string) []QuickSwitchTarget {
	return FilterQuickSwitchTargetsRanked(channels, sessions, query, nil)
}

// FilterQuickSwitchTargetsRanked matches by substring or Hanyu Pinyin (initials & full)
// and sorts by Unread > Recently Visited > Alphabetical (#044).
func filterQuickSwitchTargetsRankedImpl(channels []protocol.Channel, sessions []protocol.SessionView, query string, recentIDs []string) []QuickSwitchTarget {
	q := strings.TrimSpace(query)
	qLow := strings.ToLower(q)
	recentRank := make(map[string]int, len(recentIDs))
	for i, id := range recentIDs {
		if _, ok := recentRank[id]; !ok {
			recentRank[id] = i
		}
	}
	matchAny := func(vals ...string) bool {
		if q == "" {
			return true
		}
		for _, v := range vals {
			if v != "" && (strings.Contains(strings.ToLower(v), qLow) || pinyin.Match(v, q)) {
				return true
			}
		}
		return false
	}

	var out []QuickSwitchTarget
	seen := make(map[string]bool)
	for _, ch := range channels {
		if ch.Archived != nil {
			continue
		}
		name := channelDisplayName(ch)
		kind := "channel"
		if ch.Type == protocol.ChannelTypeDirect {
			kind = "direct"
		} else if ch.Type == protocol.ChannelTypeThread {
			kind = "thread"
		}
		peer := ""
		if ch.Peer != nil {
			peer = strings.TrimPrefix(*ch.Peer, "agent:")
			seen[peer] = true
		}
		if !matchAny(name, ch.Description, ch.Id, peer) {
			continue
		}
		var unread int64
		if ch.Unread != nil {
			unread = *ch.Unread
		}
		out = append(out, QuickSwitchTarget{Kind: kind, ID: ch.Id, Label: name, Detail: ch.Description, Unread: unread})
	}

	for _, sess := range sessions {
		name := strings.TrimSpace(sess.Name)
		if name == "" {
			name = string(sess.Id)
		}
		agent := ""
		if sess.Profile != nil {
			agent = strings.TrimSpace(*sess.Profile)
		}
		if !matchAny(name, sess.Runtime, string(sess.Id), agent) {
			continue
		}
		kind := "session"
		if sess.FreeUser || sess.Controller == protocol.SessionControllerUser {
			kind = "workspace"
		}
		out = append(out, QuickSwitchTarget{Kind: kind, ID: sess.Id, Label: name, Detail: sess.Runtime})
		if agent != "" && !seen[agent] {
			seen[agent] = true
			out = append(out, QuickSwitchTarget{Kind: "profile", ID: agent, Label: name, Detail: agent, AgentID: agent})
		}
	}

	slices.SortStableFunc(out, func(a, b QuickSwitchTarget) int {
		aU, bU := a.Unread > 0, b.Unread > 0
		if aU != bU {
			if aU {
				return -1
			}
			return 1
		}
		if aU && bU && a.Unread != b.Unread {
			if a.Unread > b.Unread {
				return -1
			}
			return 1
		}
		aR, aHas := recentRank[a.ID]
		bR, bHas := recentRank[b.ID]
		if aHas != bHas {
			if aHas {
				return -1
			}
			return 1
		}
		if aHas && bHas && aR != bR {
			if aR < bR {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label))
	})
	return out
}

// FilterSessionsForChannel returns only sessions bound to channelID.
func filterSessionsForChannel(sessions []protocol.SessionView, channelID string) []protocol.SessionView {
	if channelID == "" {
		return nil
	}
	var out []protocol.SessionView
	for _, sess := range sessions {
		if cid, ok := sess.ChannelId(); ok && cid == channelID {
			out = append(out, sess)
		}
	}
	return out
}

func formatSessionWorkingStatus(w *protocol.PhaseWorkingView) (string, protocol.SessionAction, bool) {
	if w == nil {
		return locales.ChannelsPresenceTyping(), "", false
	}
	action := w.Doing.Action
	label := strings.TrimSpace(w.Doing.Label)
	switch action {
	case protocol.SessionActionThinking:
		return locales.ChannelsPresenceThinking(), action, false
	case protocol.SessionActionReadFile:
		if label != "" {
			return locales.ChannelsPresenceReadingFile(label), action, false
		}
		return locales.ChannelsPresenceReading(), action, false
	case protocol.SessionActionEditFile:
		if label != "" {
			return locales.ChannelsPresenceEditingFile(label), action, false
		}
		return locales.ChannelsPresenceEditing(), action, false
	case protocol.SessionActionRunCommand:
		if label != "" {
			return locales.ChannelsPresenceRunningCommand(label), action, false
		}
		return locales.ChannelsPresenceRunningCmdPlain(), action, false
	case protocol.SessionActionSearch:
		if label != "" {
			return locales.ChannelsPresenceSearchingLabel(label), action, false
		}
		return locales.ChannelsPresenceSearching(), action, false
	case protocol.SessionActionWeb:
		if label != "" {
			return locales.ChannelsPresenceWebLabel(label), action, false
		}
		return locales.ChannelsPresenceWebPlain(), action, false
	case protocol.SessionActionMcp:
		if label != "" {
			return locales.ChannelsPresenceMcpLabel(label), action, false
		}
		return locales.ChannelsPresenceCallingTool(), action, false
	case protocol.SessionActionSpeakingText:
		if label != "" && label != "responding" {
			return locales.ChannelsPresenceReplyingLabel(label), action, false
		}
		return locales.ChannelsPresenceReplying(), action, false
	case protocol.SessionActionWait:
		if label != "" {
			return locales.ChannelsPresenceWaitingLabel(label), action, true
		}
		return locales.ChannelsPresenceWaiting(), action, true
	default:
		if label != "" && label != "working" {
			return locales.ChannelsPresenceWorkingLabel(label), action, false
		}
		return locales.ChannelsPresenceTyping(), action, false
	}
}

// ActiveChannelPresences derives live typing/working indicators from active sessions (matching presence.tsx).
func activeChannelPresencesImpl(sessions []protocol.SessionView) []ChannelPresenceEntry {
	var out []ChannelPresenceEntry
	for _, sess := range sessions {
		if sess.Phase.Tag == protocol.PhaseKindWorking || sess.Phase.Tag == protocol.PhaseKindFailed {
			status := locales.ChannelsPresenceNeedsHuman()
			var action protocol.SessionAction
			var since int64
			waitingPerm := false
			if sess.Phase.Tag == protocol.PhaseKindWorking {
				status, action, waitingPerm = formatSessionWorkingStatus(sess.Phase.Working)
				if sess.Phase.Working != nil {
					since = sess.Phase.Working.Since
				}
			}
			out = append(out, ChannelPresenceEntry{
				SessionID:   string(sess.Id),
				Name:        sess.Name,
				Status:      status,
				Action:      action,
				Since:       since,
				Active:      sess.Phase.Tag == protocol.PhaseKindWorking,
				WaitingPerm: waitingPerm,
			})
		}
	}
	return out
}

func isChannelHumanParticipant(id string) bool {
	low := strings.ToLower(strings.TrimSpace(id))
	return low == "user" || low == "human" || low == "owner" || low == "local" || low == "you" || low == "你"
}

// PartitionChannelReactions splits automated agent 👀 receipts into HandedBy while preserving human reactions.
func partitionChannelReactionsImpl(reactions []protocol.Reaction) ChannelReactionPartition {
	var out ChannelReactionPartition
	for _, r := range reactions {
		if r.Emoji == "👀" {
			var humans []string
			for _, by := range r.By {
				if isChannelHumanParticipant(by) {
					humans = append(humans, by)
				} else {
					out.HandedBy = append(out.HandedBy, by)
				}
			}
			if len(humans) > 0 {
				out.Emojis = append(out.Emojis, protocol.Reaction{Emoji: r.Emoji, By: humans})
			}
			continue
		}
		if len(r.By) > 0 {
			out.Emojis = append(out.Emojis, r)
		}
	}
	return out
}
