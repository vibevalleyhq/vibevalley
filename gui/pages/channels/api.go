package channels

import (
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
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

// QuickReactions mirrors apps/mac/ui/features/channel/views/EmojiPicker.tsx:16.
var QuickReactions = []string{"👍", "❤️", "😂", "🎉", "👀", "✅", "🙏", "🤔"} //cse:allow ui-glyph emoji reaction picker

// QuickSwitchTarget represents a channel, thread, or DM jump candidate for QuickSwitcher (⌘J).
type QuickSwitchTarget struct {
	Kind    string // "channel" | "thread" | "direct" | "profile"
	ID      string
	Label   string
	Detail  string
	Unread  int64
	AgentID string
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

// ChannelReactionPartition separates automated agent/session 👀 acks from human emoji reactions (MessageParts.tsx:363).
type ChannelReactionPartition struct {
	HandedBy []string
	Emojis   []protocol.Reaction
}

// LocalChatMessage represents a pending or locally appended message in a channel timeline.
type LocalChatMessage struct {
	ID         string
	Author     string
	Body       string
	NoteCardID string
	Optimistic bool
}

// ChannelPanelKind identifies the active right-hand ChannelPanels drawer tab.
type ChannelPanelKind string

const (
	ChannelPanelNone   ChannelPanelKind = ""
	ChannelPanelThread ChannelPanelKind = "thread"
	ChannelPanelPins   ChannelPanelKind = "pins"
	ChannelPanelSearch ChannelPanelKind = "search"
	ChannelPanelInfo   ChannelPanelKind = "info"
)

// MessageView carries normalized rendering data for one channel timeline message row.
type MessageView struct {
	ID           protocol.MessageId
	Number       int64
	ChannelID    string
	Repo         string
	Author       string
	Agent        string
	Role         string
	Text         string
	At           int64
	Pinned       bool
	Edited       bool
	ReplyTo      *int64
	ReplyPreview string
	Reactions    []protocol.Reaction
	Attachments  []protocol.Attachment
	SendKey      string
	PermResolved bool
	Note         *protocol.NoteCard
	Optimistic   bool
}

// TimelineSnapshot holds the memoized render snapshot for the active channel timeline.
type TimelineSnapshot struct {
	Collab           *protocol.CollabSlice
	ActiveID         string
	ActiveCh         *protocol.Channel
	ChTab            string
	DisplayName      string
	Desc             string
	RepoName         string
	AboutLine        string
	Unavailable      bool
	MessagesFetched  bool
	PendingNote      string
	PendingAttach    string
	PendingAttachImg myui.ImageSource
	ChanMsgs         []protocol.ChatMessage
	LocalMsgs        []LocalChatMessage
}

// Page owns all reactive UI state, caches, optimistic overlays, and cross-page callbacks for `/channels`
// on the MyGo main UI thread with zero mutexes.
type Page struct {
	SelectedChannelID string
	ChannelSearch     *myui.Signal[string]
	ChannelFilter     string // "all" | "channel" | "direct"
	ChannelTab        string // "chat" | "issues" | "crons"
	ChannelDraft      *myui.Signal[string]
	LocalMessages     map[string][]LocalChatMessage

	extra *channelComposerExtra
}

// BuildComposerPlaceholder builds the context-aware composer placeholder showing bound repo & responder.
func BuildComposerPlaceholder(s *state.App, tl TimelineSnapshot) string {
	return buildComposerPlaceholderImpl(s, tl)
}

// ParseTypedChannelTrigger detects an active @mention, #issue, or leading /command autocomplete token before caret.
func ParseTypedChannelTrigger(text string, caret int) (ChannelTriggerMatch, bool) {
	return parseTypedChannelTriggerImpl(text, caret)
}

// FilterChannelNameables filters autocomplete candidates by token/name prefix or substring (max 6 rows matching mentions.ts).
func FilterChannelNameables(all []ChannelNameable, query string) []ChannelNameable {
	return filterChannelNameablesImpl(all, query)
}

// InsertChannelToken replaces text[start:caret] with token + trailing space matching mentions.ts:insertName.
func InsertChannelToken(text string, caret, start int, token string) (string, int) {
	return insertChannelTokenImpl(text, caret, start, token)
}

// SpellOutChannelMentions rewrites picked human labels (@沈括) to their canonical protocol tokens (@agent:ext-arch).
func SpellOutChannelMentions(text string, picked []PickedChannelName) string {
	return spellOutChannelMentionsImpl(text, picked)
}

// BuildChannelMentionCandidates collects active bot and session mention candidates.
func BuildChannelMentionCandidates(sessions []protocol.SessionView) []ChannelNameable {
	return buildChannelMentionCandidatesImpl(sessions)
}

// FilterChannelEmojis searches emojis by group label or emoji glyph.
func FilterChannelEmojis(query string) []string {
	return filterChannelEmojisImpl(query)
}

// ChannelReactionNextOn mirrors EmojiPicker.tsx:12 — toggles off if selfID already reacted, else on.
func ChannelReactionNextOn(reactions []protocol.Reaction, emoji, selfID string) bool {
	return channelReactionNextOnImpl(reactions, emoji, selfID)
}

// FilterQuickSwitchTargets fuzzy-matches channels, threads, DMs, and local teammate profiles for QuickSwitcher (⌘J).
func FilterQuickSwitchTargets(channels []protocol.Channel, sessions []protocol.SessionView, query string) []QuickSwitchTarget {
	return filterQuickSwitchTargetsImpl(channels, sessions, query)
}

// FilterQuickSwitchTargetsRanked matches by substring or Hanyu Pinyin (initials & full)
// and sorts by Unread > Recently Visited > Alphabetical (#044).
func FilterQuickSwitchTargetsRanked(channels []protocol.Channel, sessions []protocol.SessionView, query string, recentIDs []string) []QuickSwitchTarget {
	return filterQuickSwitchTargetsRankedImpl(channels, sessions, query, recentIDs)
}

// ActiveChannelPresences derives live typing/working indicators from active sessions (matching presence.tsx).
func ActiveChannelPresences(sessions []protocol.SessionView) []ChannelPresenceEntry {
	return activeChannelPresencesImpl(sessions)
}

// PartitionChannelReactions splits automated agent 👀 receipts into HandedBy while preserving human reactions.
func PartitionChannelReactions(reactions []protocol.Reaction) ChannelReactionPartition {
	return partitionChannelReactionsImpl(reactions)
}

// New constructs a Channels page initialized with default filters, signals, and isolated state.
func New() *Page {
	return newImpl()
}
