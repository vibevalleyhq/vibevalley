package channels

import (
	"fmt"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/pinyin"
)

// ChannelNameable represents an @mention or #reference autocomplete candidate matching mentions.ts.
type ChannelNameable struct {
	Token       string
	Name        string
	Note        string
	Shown       string
	IssueID     protocol.IssueId
	IssueStatus protocol.IssueStatus
	IsAgent     bool
}

// PickedChannelName pairs a human-readable draft label (@沈括) with its canonical server token (@agent:ext-arch).
type PickedChannelName struct {
	Shown string
	Token string
}

// ChannelTriggerMatch locates an active @, #, or / autocomplete token before the composer caret.
type ChannelTriggerMatch struct {
	Trigger byte // '@', '#', or '/'
	Start   int
	Query   string
}

// ParseTypedChannelTrigger detects an active @mention, #issue, or leading /command autocomplete token before caret.
func ParseTypedChannelTrigger(text string, caret int) (ChannelTriggerMatch, bool) {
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
func FilterChannelNameables(all []ChannelNameable, query string) []ChannelNameable {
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
func InsertChannelToken(text string, caret, start int, token string) (string, int) {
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
func SpellOutChannelMentions(text string, picked []PickedChannelName) string {
	out := text
	for _, pk := range picked {
		if pk.Shown == "" || pk.Token == "" || pk.Shown == pk.Token {
			continue
		}
		out = strings.ReplaceAll(out, pk.Shown, pk.Token)
	}
	return out
}

// BuildChannelMentionCandidates collects enabled teammate @mention candidates (plus @everyone when >1).
func BuildChannelMentionCandidates(agents []protocol.Agent) []ChannelNameable {
	return BuildChannelAgentMentionCandidates(agents, nil)
}

// BuildChannelAgentMentionCandidates collects enabled real workspace teammates (excluding raw workspace sessions
// and phantom orchestrator), ordering active channel members first so every @ candidate wakes a real agent on the server.
func BuildChannelAgentMentionCandidates(agents []protocol.Agent, memberIDs []string) []ChannelNameable {
	inChannel := make(map[string]bool, len(memberIDs))
	for _, raw := range memberIDs {
		id := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(raw, "agent:")))
		if id != "" {
			inChannel[id] = true
		}
	}

	var roomOut []ChannelNameable
	var otherOut []ChannelNameable
	seen := make(map[string]bool)
	for _, ag := range agents {
		if !ag.Enabled || strings.EqualFold(strings.TrimSpace(ag.Id), "orchestrator") {
			continue
		}
		handle := strings.TrimSpace(ag.Code)
		if handle == "" {
			handle = strings.TrimSpace(ag.Id)
		}
		if handle == "" {
			continue
		}
		key := strings.ToLower(handle)
		idLow := strings.ToLower(strings.TrimSpace(ag.Id))
		if seen[key] || seen[idLow] {
			continue
		}
		seen[key] = true
		seen[idLow] = true
		name := strings.TrimSpace(ag.Name)
		if name == "" {
			name = handle
		}
		shown := "@" + handle
		if !strings.ContainsAny(name, " \t\r\n") {
			shown = "@" + name
		}
		note := strings.TrimSpace(ag.Runtime)
		cand := ChannelNameable{
			Token:   "@" + handle,
			Name:    name,
			Note:    note,
			Shown:   shown,
			IsAgent: true,
		}
		if inChannel[idLow] || inChannel[key] {
			roomOut = append(roomOut, cand)
		} else {
			otherOut = append(otherOut, cand)
		}
	}
	for _, raw := range memberIDs {
		trimmed := strings.TrimSpace(raw)
		if !strings.HasPrefix(trimmed, "agent:") {
			continue
		}
		agID := strings.TrimSpace(strings.TrimPrefix(trimmed, "agent:"))
		low := strings.ToLower(agID)
		if agID == "" || low == "orchestrator" || seen[low] {
			continue
		}
		seen[low] = true
		roomOut = append(roomOut, ChannelNameable{
			Token:   "@" + agID,
			Name:    agID,
			Shown:   "@" + agID,
			IsAgent: true,
		})
	}
	out := make([]ChannelNameable, 0, len(roomOut)+len(otherOut)+1)
	out = append(out, roomOut...)
	out = append(out, otherOut...)
	if len(out) > 1 {
		out = append(out, ChannelNameable{Token: "@everyone", Name: "所有人", Note: "通知频道内全部成员", Shown: "@everyone"})
	}
	return out
}

// BuildChannelSlashCommandCandidates returns zero-token channel Bot slash commands for composer / autocomplete.
func BuildChannelSlashCommandCandidates(zh bool) []ChannelNameable {
	if zh {
		return []ChannelNameable{
			{Token: "/status", Name: "查看 Bot 状态、权限模式与排队数", Note: "零 Token"},
			{Token: "/machine", Name: "查看或切换频道执行机器 (/machine <id>)", Note: "零 Token"},
			{Token: "/bash ", Name: "在当前频道机器直接执行 bash 命令 (或 !cmd)", Note: "零 Token"},
			{Token: "/mode edits", Name: "切换到允许编辑模式 (acceptEdits)", Note: "权限"},
			{Token: "/mode plan", Name: "切换到只读规划模式 (plan)", Note: "权限"},
			{Token: "/mode ask", Name: "切换到逐次审批模式 (ask)", Note: "权限"},
			{Token: "/mode bypass", Name: "切换到全自动免审批模式 (bypass)", Note: "权限"},
			{Token: "/approve", Name: "允许当前待审批工具", Note: "审批"},
			{Token: "/approve always", Name: "始终允许此类工具", Note: "审批"},
			{Token: "/deny", Name: "拒绝当前待审批工具", Note: "审批"},
			{Token: "/stop", Name: "中断当前执行并清空等待队列", Note: "控制"},
			{Token: "/reset", Name: "重置当前频道或话题的会话上下文", Note: "控制"},
		}
	}
	return []ChannelNameable{
		{Token: "/status", Name: "Inspect Bot status, permission mode & queue", Note: "0-token"},
		{Token: "/machine", Name: "List or switch target machine (/machine <id>)", Note: "0-token"},
		{Token: "/bash ", Name: "Run bash directly on active machine (or !cmd)", Note: "0-token"},
		{Token: "/mode edits", Name: "Switch to acceptEdits mode", Note: "mode"},
		{Token: "/mode plan", Name: "Switch to read-only plan mode", Note: "mode"},
		{Token: "/mode ask", Name: "Switch to ask-before-tool mode", Note: "mode"},
		{Token: "/mode bypass", Name: "Switch to full bypass mode", Note: "mode"},
		{Token: "/approve", Name: "Approve pending tool request once", Note: "perm"},
		{Token: "/approve always", Name: "Always approve this tool", Note: "perm"},
		{Token: "/deny", Name: "Deny pending tool request", Note: "perm"},
		{Token: "/stop", Name: "Interrupt current turn & clear queue", Note: "ctrl"},
		{Token: "/reset", Name: "Reset channel/thread session context", Note: "ctrl"},
	}
}

// BuildChannelHashRefCandidates collects #N issues for composer # autocomplete.
func BuildChannelHashRefCandidates(issues []protocol.Issue) []ChannelNameable {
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

// QuickReactions mirrors apps/mac/ui/features/channel/views/EmojiPicker.tsx:16.
var QuickReactions = []string{"👍", "❤️", "😂", "🎉", "👀", "✅", "🙏", "🤔"} //ward:allow ui-glyph emoji reaction picker

// EmojiGroup groups emojis by category inside EmojiPicker.
type EmojiGroup struct {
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
var ChannelEmojiGroups = []EmojiGroup{
	{ID: "faces", Label: "faces", Items: []string{"😀", "😄", "😅", "😂", "🙂", "😉", "😊", "🥰", "🤔", "😎", "🥳", "🤯"}},
	{ID: "hands", Label: "hands", Items: []string{"👍", "👎", "👏", "🙌", "🤝", "🙏", "👌", "✌️", "💪", "🫡"}},
	{ID: "work", Label: "work", Items: []string{"🚀", "🔥", "⚡", "✨", "🐛", "🔧", "📌", "📝", "✅", "❌", "⚠️", "👀"}}, //ward:allow ui-glyph emoji reaction picker
	{ID: "celebrate", Label: "celebrate", Items: []string{"🎉", "🎊", "🏆", "🥇", "❤️", "💚", "🌟", "💡"}},
}

// FilterChannelEmojis searches emojis by group label or emoji glyph.
func FilterChannelEmojis(query string) []string {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return QuickReactions
	}
	var out []string
	for _, g := range ChannelEmojiGroups {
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
func ChannelReactionNextOn(reactions []protocol.Reaction, emoji, selfID string) bool {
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

// QuickSwitchTarget represents a channel, thread, or DM jump candidate for QuickSwitcher (⌘J).
type QuickSwitchTarget struct {
	Kind    string // "channel" | "thread" | "direct" | "profile"
	ID      string
	Label   string
	Detail  string
	Unread  int64
	AgentID string
}

// FilterQuickSwitchTargets fuzzy-matches channels, threads, DMs, and local teammate profiles for QuickSwitcher (⌘J).
func FilterQuickSwitchTargets(channels []protocol.Channel, sessions []protocol.SessionView, query string) []QuickSwitchTarget {
	return FilterQuickSwitchTargetsRanked(channels, sessions, query, nil)
}

// FilterQuickSwitchTargetsRanked matches by substring or Hanyu Pinyin (initials & full)
// and sorts by Unread > Recently Visited > Alphabetical (#044).
func FilterQuickSwitchTargetsRanked(channels []protocol.Channel, sessions []protocol.SessionView, query string, recentIDs []string) []QuickSwitchTarget {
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

// ChannelPresenceEntry represents a live working/typing participant in the channel presence strip.
type ChannelPresenceEntry struct {
	SessionID   string
	Name        string
	Status      string
	Action      protocol.SessionAction
	Since       int64
	Active      bool
	WaitingPerm bool
}

// FilterSessionsForChannel returns only sessions bound to channelID.
func FilterSessionsForChannel(sessions []protocol.SessionView, channelID string) []protocol.SessionView {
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
		return "正在输入 / 执行中...", "", false
	}
	action := w.Doing.Action
	label := strings.TrimSpace(w.Doing.Label)
	switch action {
	case protocol.SessionActionThinking:
		return "正在思考…", action, false
	case protocol.SessionActionReadFile:
		if label != "" {
			return "正在读取 " + label, action, false
		}
		return "正在读取文件…", action, false
	case protocol.SessionActionEditFile:
		if label != "" {
			return "正在编辑 " + label, action, false
		}
		return "正在修改文件…", action, false
	case protocol.SessionActionRunCommand:
		if label != "" {
			return "正在运行 " + label, action, false
		}
		return "正在运行命令…", action, false
	case protocol.SessionActionSearch:
		if label != "" {
			return "正在检索 " + label, action, false
		}
		return "正在检索代码…", action, false
	case protocol.SessionActionWeb:
		if label != "" {
			return "正在查阅 " + label, action, false
		}
		return "正在联网查询…", action, false
	case protocol.SessionActionMcp:
		if label != "" {
			return "正在调用 " + label, action, false
		}
		return "正在调用工具…", action, false
	case protocol.SessionActionSpeakingText:
		if label != "" && label != "responding" {
			return "正在回复：" + label, action, false
		}
		return "正在撰写回复…", action, false
	case protocol.SessionActionWait:
		if label != "" {
			return "等待审批：" + label, action, true
		}
		return "等待审批…", action, true
	default:
		if label != "" && label != "working" {
			return "执行中：" + label, action, false
		}
		return "正在输入 / 执行中...", action, false
	}
}

// ActiveChannelPresences derives live typing/working indicators from active sessions (matching presence.tsx).
func ActiveChannelPresences(sessions []protocol.SessionView) []ChannelPresenceEntry {
	var out []ChannelPresenceEntry
	for _, sess := range sessions {
		if sess.Phase.Tag == protocol.PhaseKindWorking || sess.Phase.Tag == protocol.PhaseKindFailed {
			status := "需要人工处理..."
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

// ChannelReactionPartition separates automated agent/session 👀 acks from human emoji reactions (MessageParts.tsx:363).
type ChannelReactionPartition struct {
	HandedBy []string
	Emojis   []protocol.Reaction
}

func isChannelHumanParticipant(id string) bool {
	low := strings.ToLower(strings.TrimSpace(id))
	return low == "user" || low == "human" || low == "owner" || low == "local" || low == "you" || low == "你"
}

// PartitionChannelReactions splits automated agent 👀 receipts into HandedBy while preserving human reactions.
func PartitionChannelReactions(reactions []protocol.Reaction) ChannelReactionPartition {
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
