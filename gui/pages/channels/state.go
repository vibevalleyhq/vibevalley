package channels

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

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

type chanRowKind uint8

const (
	chanRowLoadEarlier chanRowKind = iota
	chanRowMessage
	chanRowLoading
	chanRowEmpty
)

type chanTimelineRow struct {
	key              string
	kind             chanRowKind
	activeID         string
	hasEarlierServer bool
	oldestNum        int64
	msg              *MessageView
	day              string
	firstUnread      bool
}

// TimelineSnapshot holds the memoized render snapshot for the active channel timeline.
type TimelineSnapshot struct {
	Collab                *protocol.CollabSlice
	ActiveID              string
	ActiveCh              *protocol.Channel
	ChTab                 string
	DisplayName           string
	Desc                  string
	RepoName              string
	AboutLine             string
	HasConfiguredProvider bool
	Unavailable           bool
	MessagesFetched       bool
	MessagesLoading       bool
	PendingNote           string
	PendingAttach         string
	PendingAttachImg      myui.ImageSource
	ChannelAgents         []protocol.Agent
	ChanMsgs              []protocol.ChatMessage
	LocalMsgs             []LocalChatMessage
}

type channelViewSnapshot struct {
	Collab                *protocol.CollabSlice
	Channels              []protocol.Channel
	Mentions              []protocol.UserMention
	MentionCountByChannel map[string]int
	ActiveID              string
	ActiveCh              *protocol.Channel
	ChFilter              string
	ChTab                 string
	Sessions              []protocol.SessionView
}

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
	cron      protocol.CronView
	cancelled bool
	cancel    func()
}

type channelUXState struct {
	// #026 scroll anchor compensation when prepending earlier messages
	scrollAnchorActive   bool
	scrollAnchorChannel  string
	scrollAnchorOldY     float32
	scrollAnchorOldMaxY  float32
	pendingAnchorKey     string
	pendingAnchorChannel string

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

	// Channel members, machine, and repository popover state
	bindPopoverSig            *myui.Signal[bool]
	createMembers             []string
	cachedAgents              []protocol.Agent
	cachedRepos               []protocol.RepoSummary
	bindingMetaLoaded         bool
	refreshedAgentIDs         map[string]bool
	resolvedPermMsgs          map[protocol.MessageId]string
	dismissedMentionHintMsgID protocol.MessageId
	tasks                     *kitcore.TaskGroup
}

type channelUIState struct {
	*channelDraft

	createOpenSig     *myui.Signal[bool]
	createName        *myui.Signal[string]
	createDesc        *myui.Signal[string]
	editChName        *myui.Signal[string]
	editChDesc        *myui.Signal[string]
	searchQuery       *myui.Signal[string]
	searchResults     []protocol.ChatMessage
	pinnedMessages    []protocol.ChatMessage
	activeMsgID       protocol.MessageId
	editMsgDraft      *myui.Signal[string]
	previewDeleteInfo string
	issueTitleDraft   *myui.Signal[string]

	confirmDeleteMsgID  protocol.MessageId
	confirmDeleteCronID string

	// Deep Channel ChatUI state (ChannelPanels, EmojiPicker, QuickSwitcher, Thread, Mentions, Shiki wrap)
	pageRev              *myui.Signal[uint64]
	rightPanel           ChannelPanelKind
	threadRootMsg        *protocol.ChatMessage
	threadDrafts         map[string]*threadDraft
	threadReplies        map[string][]LocalChatMessage
	emojiPickerSig       *myui.Signal[bool]
	emojiPickerMsgID     protocol.MessageId
	emojiSearchQuery     *myui.Signal[string]
	quickSwitcherOpenSig *myui.Signal[bool]
	quickSwitchQuery     *myui.Signal[string]

	codeWrapSigs map[string]*myui.Signal[bool]

	// Floating hover toolbar, inline edit, quote-reply & composer focus state (MessageParts.tsx / Composer.tsx)
	hoverRev, timelineRev *myui.Signal[int]
	hoveredMsgID          protocol.MessageId
	editingMsgID          protocol.MessageId
	quickReactMsgID       protocol.MessageId
	moreMenuMsgID         protocol.MessageId

	composerFocusedSig    *myui.Signal[bool]
	composerInput         *myui.TextAreaElement
	scrollState           *myui.ScrollState
	lastScrollChannel     string
	lastScrollSig         string
	draftByChannel        map[string]*channelDraft
	autocompleteIdx       int
	autocompleteDismissed string

	timelineCacheKey       string
	timelineCacheSnap      TimelineSnapshot
	timelineCacheValid     bool
	timelineSortCount      int64
	channelMessages        map[string][]protocol.ChatMessage
	channelMessagesSeq     map[string]int64
	channelMessagesFetched map[string]bool
	channelMessagesLoading map[string]bool
	channelVisibleLimit    map[string]int
	ux                     *channelUXState
}

// Page owns all reactive UI state, caches, optimistic overlays, and cross-page callbacks for `/channels`.
type Page struct {
	mu sync.RWMutex

	SelectedChannelID string
	ChannelSearch     *myui.Signal[string]
	ChannelFilter     string // "all" | "channel" | "direct"
	ChannelTab        string // "chat" | "issues" | "crons"
	ChannelDraft      *myui.Signal[string]
	LocalMessages     map[string][]LocalChatMessage

	extraMu sync.Mutex
	extra   *channelUIState

	// Cross-page callbacks wired by Workbench (channels never imports sibling gui/pages/*).

	OnContinueSession      func(s *shell.Shell, id string) bool
	OnOpenShareCard        func(s *shell.Shell, text, sourceLabel, authorLabel, timestamp string)
	OnOpenImageShare       func(s *shell.Shell, raw []byte, alt, source, model string)
	OnOpenMarkdownLink     func(s *shell.Shell, url string)
	OnOpenProjectPrompt    func(s *shell.Shell, prompt, repo string)
	HasConfiguredProvider  func(s *shell.Shell) bool
	RenderNoProviderBanner func(s *shell.Shell, p design.Palette)

	OnUpdateConnectorOutbox func(s *shell.Shell, cfg protocol.ConnectorOutboxSettings)
}

// New constructs a Channels page initialized with default filters, signals, and isolated state.
func New() *Page {
	return &Page{
		ChannelSearch: myui.NewSignal(""),
		ChannelFilter: "all",
		ChannelTab:    "chat",
		ChannelDraft:  myui.NewSignal(""),
		LocalMessages: make(map[string][]LocalChatMessage),
		extra:         newChannelUIState(),
	}
}

func newChannelUIState() *channelUIState {
	return &channelUIState{
		createOpenSig:          myui.NewSignal(false),
		createName:             myui.NewSignal(""),
		createDesc:             myui.NewSignal(""),
		editChName:             myui.NewSignal(""),
		editChDesc:             myui.NewSignal(""),
		searchQuery:            myui.NewSignal(""),
		editMsgDraft:           myui.NewSignal(""),
		issueTitleDraft:        myui.NewSignal(""),
		pageRev:                myui.NewSignal(uint64(0)),
		threadDrafts:           make(map[string]*threadDraft),
		threadReplies:          make(map[string][]LocalChatMessage),
		emojiPickerSig:         myui.NewSignal(false),
		emojiSearchQuery:       myui.NewSignal(""),
		quickSwitcherOpenSig:   myui.NewSignal(false),
		quickSwitchQuery:       myui.NewSignal(""),
		codeWrapSigs:           make(map[string]*myui.Signal[bool]),
		hoverRev:               myui.NewSignal(0),
		timelineRev:            myui.NewSignal(0),
		composerFocusedSig:     myui.NewSignal(false),
		scrollState:            myui.NewScrollState(),
		channelDraft:           &channelDraft{},
		draftByChannel:         make(map[string]*channelDraft),
		channelMessages:        make(map[string][]protocol.ChatMessage),
		channelMessagesSeq:     make(map[string]int64),
		channelMessagesFetched: make(map[string]bool),
		channelMessagesLoading: make(map[string]bool),
		channelVisibleLimit:    make(map[string]int),
	}
}

func (pg *Page) channelState() *channelUIState {
	if pg == nil {
		return newChannelUIState()
	}
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	if pg.extra == nil {
		pg.extra = newChannelUIState()
	}
	return pg.extra
}

func getChannelUXLocked(ex *channelUIState) *channelUXState {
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
		bindPopoverSig:      myui.NewSignal(false),
		tasks:               kitcore.NewTaskGroup(context.Background()),
	}
	ex.ux = ux
	return ux
}

// Close cancels pending delayed undo-delete timers owned by this Channels page.
func (pg *Page) Close() {
	if pg == nil {
		return
	}
	pg.extraMu.Lock()
	var cancels []func()
	var tg *kitcore.TaskGroup
	if pg.extra != nil && pg.extra.ux != nil {
		ux := pg.extra.ux
		tg = ux.tasks
		ux.tasks = nil
		for id, tok := range ux.pendingDeleteMsgs {
			if !tok.cancelled {
				tok.cancelled = true
				if tok.cancel != nil {
					cancels = append(cancels, tok.cancel)
				}
			}
			delete(ux.pendingDeleteMsgs, id)
		}
		for id, tok := range ux.pendingDeleteCrons {
			if !tok.cancelled {
				tok.cancelled = true
				if tok.cancel != nil {
					cancels = append(cancels, tok.cancel)
				}
			}
			delete(ux.pendingDeleteCrons, id)
		}
	}
	pg.extraMu.Unlock()
	for _, fn := range cancels {
		fn()
	}
	if tg != nil {
		_ = tg.Shutdown(time.Second)
	}
}

// SelectedChannel returns the currently selected channel ID.
func (pg *Page) SelectedChannel() string {
	if pg == nil {
		return ""
	}
	pg.mu.RLock()
	defer pg.mu.RUnlock()
	return pg.SelectedChannelID
}

// SetSelectedChannel updates the selected channel ID without resetting composer drafts.
func (pg *Page) SetSelectedChannel(channelID string) {
	if pg == nil {
		return
	}
	pg.switchSelectedChannel(nil, channelID)
}

// Tab returns the active sub-tab ("chat" | "issues" | "crons").
func (pg *Page) Tab() string {
	if pg == nil {
		return "chat"
	}
	pg.mu.RLock()
	t := pg.ChannelTab
	pg.mu.RUnlock()
	if t == "" {
		return "chat"
	}
	return t
}

// SetTab updates the active sub-tab ("chat" | "issues" | "crons").
func (pg *Page) SetTab(tab string) {
	if pg == nil {
		return
	}
	pg.mu.Lock()
	pg.ChannelTab = tab
	pg.mu.Unlock()
}

// Filter returns the sidebar channel filter ("all" | "channel" | "direct").
func (pg *Page) Filter() string {
	if pg == nil {
		return "all"
	}
	pg.mu.RLock()
	f := pg.ChannelFilter
	pg.mu.RUnlock()
	if f == "" {
		return "all"
	}
	return f
}

// SetFilter updates the sidebar channel filter ("all" | "channel" | "direct").
func (pg *Page) SetFilter(filter string) {
	if pg == nil {
		return
	}
	pg.mu.Lock()
	pg.ChannelFilter = filter
	pg.mu.Unlock()
}

// LocalMessagesFor returns a copy of optimistic/local messages appended to channelID.
func (pg *Page) LocalMessagesFor(channelID string) []LocalChatMessage {
	if pg == nil {
		return nil
	}
	pg.mu.RLock()
	defer pg.mu.RUnlock()
	return append([]LocalChatMessage(nil), pg.LocalMessages[channelID]...)
}

// PendingNoteCardID returns the currently attached NoteCard ID on the composer.
func (pg *Page) PendingNoteCardID() string {
	ex := pg.channelState()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return ex.pendingNoteCardID
}

// QuickSwitcherOpen reports whether the QuickSwitcher modal is open.
func (pg *Page) QuickSwitcherOpen() bool {
	sig := pg.channelState().quickSwitcherOpenSig
	return sig != nil && sig.Peek()
}

// QuickSwitcherOpenSig returns the reactive signal controlling QuickSwitcher visibility.
func (pg *Page) QuickSwitcherOpenSig() *myui.Signal[bool] {
	return pg.channelState().quickSwitcherOpenSig
}

// RightPanel returns the active right-hand ChannelPanels drawer tab.
func (pg *Page) RightPanel() ChannelPanelKind {
	ex := pg.channelState()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return ex.rightPanel
}

// RightPanelOpenSig returns the reactive signal tracking whether any right panel is open.
func (pg *Page) RightPanelOpenSig() *myui.Signal[bool] {
	ex := pg.channelState()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return getChannelUXLocked(ex).rightPanelOpenSig
}

// ReplyingMessage returns a copy of the active quote-reply target message, or nil.
func (pg *Page) ReplyingMessage() *protocol.ChatMessage {
	ex := pg.channelState()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	if ex.replyingMsg == nil {
		return nil
	}
	cp := *ex.replyingMsg
	return &cp
}

// SetActiveMessage highlights msgID and reveals its floating message toolbar.
func (pg *Page) SetActiveMessage(s *shell.Shell, msgID protocol.MessageId) {
	ex := pg.channelState()
	pg.extraMu.Lock()
	ex.activeMsgID = msgID
	pg.extraMu.Unlock()
	bumpChannelUI(s, ex)
}

// EditMessageDraft returns the inline message edit draft signal.
func (pg *Page) EditMessageDraft() *myui.Signal[string] {
	return pg.channelState().editMsgDraft
}

// SearchQuery returns the channel message search query signal.
func (pg *Page) SearchQuery() *myui.Signal[string] {
	return pg.channelState().searchQuery
}

// ThreadReplyDraft returns the Thread right-panel reply draft signal.
func (pg *Page) ThreadReplyDraft() *myui.Signal[string] {
	ex := pg.channelState()
	id := pg.SelectedChannel()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	if ex.threadRootMsg != nil {
		id = string(ex.threadRootMsg.Id)
	}
	return ex.draftForThread(id).text
}

// StatusNotice returns the latest channel status notice text and whether it is an error.
func (pg *Page) StatusNotice() (string, bool) {
	ex := pg.channelState()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return ex.statusNotice, ex.statusNoticeIsErr
}

// ScrollState returns the persistent ScrollState for the channel message timeline.
func (pg *Page) ScrollState() *myui.ScrollState {
	return pg.channelState().scrollState
}

func (pg *Page) codeWrapSignal(blockKey string) *myui.Signal[bool] {
	ex := pg.channelState()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	if ex.codeWrapSigs == nil {
		ex.codeWrapSigs = make(map[string]*myui.Signal[bool])
	}
	sig, ok := ex.codeWrapSigs[blockKey]
	if !ok {
		sig = myui.NewSignal(false)
		ex.codeWrapSigs[blockKey] = sig
	}
	return sig
}

func (pg *Page) track(s *shell.Shell) {
	if s != nil {
		s.TrackRev()
		shell.TrackSeqSig(s.CollabSeq)
		shell.TrackSeqSig(s.SessionsSeq)
	}
	shell.TrackLocal(pg.channelState().pageRev)
}

func (pg *Page) markViewDirty(s *shell.Shell) {
	s.BumpLocal(pg.channelState().pageRev)
}

// CodeWrapped reports whether soft-wrap is toggled on for blockKey in RenderShikiCodeCard.
func (pg *Page) CodeWrapped(blockKey string) bool {
	return pg.codeWrapSignal(blockKey).Peek()
}

// SetChannelMessagesLoading overrides the loading/fetched flags for channelID (used in tests).
func (pg *Page) SetChannelMessagesLoading(channelID string, loading, fetched bool) {
	ex := pg.channelState()
	pg.extraMu.Lock()
	if ex.channelMessagesLoading == nil {
		ex.channelMessagesLoading = make(map[string]bool)
	}
	if ex.channelMessagesFetched == nil {
		ex.channelMessagesFetched = make(map[string]bool)
	}
	ex.channelMessagesLoading[channelID] = loading
	ex.channelMessagesFetched[channelID] = fetched
	ex.timelineCacheValid = false
	pg.extraMu.Unlock()
}

// SetThreadReplies sets local thread replies for threadKey.
func (pg *Page) SetThreadReplies(threadKey string, replies []LocalChatMessage) {
	ex := pg.channelState()
	pg.extraMu.Lock()
	if ex.threadReplies == nil {
		ex.threadReplies = make(map[string][]LocalChatMessage)
	}
	ex.threadReplies[threadKey] = append([]LocalChatMessage(nil), replies...)
	pg.extraMu.Unlock()
}

// TimelineSortCount returns how many times SnapshotTimeline recomputed & sorted messages.
func (pg *Page) TimelineSortCount() int64 {
	ex := pg.channelState()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return ex.timelineSortCount
}

// ResetTimelineCache invalidates the memoized timeline snapshot and resets the sort counter.
func (pg *Page) ResetTimelineCache() {
	ex := pg.channelState()
	pg.extraMu.Lock()
	ex.timelineSortCount = 0
	ex.timelineCacheValid = false
	pg.extraMu.Unlock()
}

// SnapshotTimeline returns the memoized channel timeline render snapshot.
func (pg *Page) SnapshotTimeline(s *shell.Shell) TimelineSnapshot {
	return pg.snapshotChannelTimeline(s)
}

func (pg *Page) hasConfiguredAIProvider(s *shell.Shell) bool {
	if pg != nil && pg.HasConfiguredProvider != nil {
		return pg.HasConfiguredProvider(s)
	}
	return true
}

func trackChannelTimeline(s *shell.Shell, local *myui.Signal[int]) {
	if s != nil {
		shell.TrackSeqSig(s.CollabSeq)
	}
	if local != nil {
		_ = local.Get()
	}
}

func bumpIntSignal(sig *myui.Signal[int]) {
	if sig != nil {
		sig.Set(sig.Peek() + 1)
	}
}

func bumpChannelUI(s *shell.Shell, ex *channelUIState) {
	if ex != nil {
		bumpIntSignal(ex.hoverRev)
		bumpIntSignal(ex.timelineRev)
		s.BumpLocal(ex.pageRev)
		return
	}
	s.BumpLocal()
}

func isChannelZh(s *shell.Shell) bool {
	return s == nil || s.Locale != protocol.LocaleEn
}

func channelMark(size float32, active bool, p design.Palette) {
	channelMarkWithHover(size, active, p, nil)
}

func channelMarkWithHover(size float32, active bool, p design.Palette, hg *design.HoverGroup) {
	bg, ink := style.Transparent, p.Faint
	if active {
		bg, ink = p.Hover, p.Ink
	}
	iconSz := max(size*0.54, 12)
	box := myui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true), style.Radius(9),
		style.Background(bg), style.Align(style.Center), style.Justify(style.Center))
	if hg == nil {
		hg = design.NewHoverGroup()
		box = hg.Attach(box)
	}
	box.Children(func() {
		hg.Icon("hash", iconSz, ink)
	})
}

func greenUnreadPill(n int, p design.Palette) myui.Element {
	return myui.Box().Style(
		style.Height(18),
		style.MinWidth(18),
		style.PaddingX(5),
		style.NoShrink(true),
		style.Radius(9),
		style.Background(p.Accent),
		style.Align(style.Center),
		style.Justify(style.Center),
	).Children(func() {
		myui.Textf("%d", n).Style(
			design.FontSans(),
			style.FontSize(10.5),
			style.FontWeight(design.FontWeightRegular),
			style.TextColor(p.OnAccent),
			style.SingleLine(true),
		)
	})
}

func channelDisplayName(ch protocol.Channel) string {
	return channelDisplayNameWithAgents(ch, nil)
}

func channelDisplayNameWithAgents(ch protocol.Channel, agents []protocol.Agent) string {
	if ch.Title != "" && !looksLikeRawUUID(ch.Title) && (ch.Type != protocol.ChannelTypeDirect || ch.Title != ch.Id) {
		return ch.Title
	}
	if ch.Name != nil && *ch.Name != "" && !looksLikeRawUUID(*ch.Name) && (ch.Type != protocol.ChannelTypeDirect || *ch.Name != ch.Id) {
		return *ch.Name
	}
	if ch.Type == protocol.ChannelTypeDirect {
		lookup := func(raw *string) string {
			if raw == nil {
				return ""
			}
			id := strings.TrimSpace(*raw)
			id = strings.TrimPrefix(id, "agent:")
			id = strings.TrimPrefix(id, "user:")
			if id == "" {
				return ""
			}
			for _, ag := range agents {
				if strings.EqualFold(ag.Id, id) && strings.TrimSpace(ag.Name) != "" {
					return strings.TrimSpace(ag.Name)
				}
			}
			if !looksLikeRawUUID(id) {
				return id
			}
			return ""
		}
		if name := lookup(ch.Peer); name != "" {
			return name
		}
		if rest, ok := strings.CutPrefix(ch.Id, "dm_u_"); ok {
			if _, agID, ok := strings.Cut(rest, "__a_"); ok && strings.TrimSpace(agID) != "" {
				p := strings.TrimSpace(agID)
				if name := lookup(&p); name != "" {
					return name
				}
			}
		} else if agID, ok := strings.CutPrefix(ch.Id, "dm_"); ok && strings.TrimSpace(agID) != "" {
			p := strings.TrimSpace(agID)
			if name := lookup(&p); name != "" {
				return name
			}
		}
	}
	if ch.Title != "" {
		return ch.Title
	}
	if ch.Name != nil && *ch.Name != "" {
		return *ch.Name
	}
	return ch.Id
}

func channelSortTime(ch protocol.Channel) int64 {
	if ch.Last != nil && ch.Last.At > 0 {
		return ch.Last.At
	}
	return ch.At
}

func looksLikeRawUUID(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) != 36 {
		return false
	}
	for i, r := range s {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if r != '-' {
				return false
			}
			continue
		}
		isHex := (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')
		if !isHex {
			return false
		}
	}
	return true
}

func isOrphanRawUUIDDirect(ch protocol.Channel, displayName, activeID string) bool {
	if ch.Type != protocol.ChannelTypeDirect || ch.Id == activeID {
		return false
	}
	if ch.Last != nil || (ch.Unread != nil && *ch.Unread > 0) {
		return false
	}
	return looksLikeRawUUID(displayName)
}

func channelPreviewTime(ms int64) string {
	t := time.UnixMilli(ms).Local()
	now := time.Now()
	if t.Year() != now.Year() || t.YearDay() != now.YearDay() {
		return t.Format("01/02")
	}
	return t.Format("15:04")
}

func formatChannelClock(s *shell.Shell, ms int64) string {
	t := time.UnixMilli(ms).Local()
	if s != nil && s.LocaleCode() == "en" {
		return t.Format("03:04 PM")
	}
	prefix := "上午"
	hour := t.Hour()
	if hour >= 12 {
		prefix = "下午"
	}
	h12 := hour % 12
	if h12 == 0 {
		h12 = 12
	}
	return fmt.Sprintf("%s %d:%02d", prefix, h12, t.Minute())
}

func truncateDisplayCols(s string, maxCols int) string {
	if maxCols <= 2 {
		return s
	}
	cols := 0
	var b strings.Builder
	for _, r := range s {
		w := 1
		if r > 0x7f {
			w = 2
		}
		if cols+w > maxCols-1 {
			b.WriteRune('…')
			return b.String()
		}
		b.WriteRune(r)
		cols += w
	}
	return s
}

// Each channel owns a draft. Only the active draft's text is bound to the shared
// editor. Async completions retain the original draft even while it is parked.
type channelDraft struct {
	text              string
	composerCaret     int
	pendingNoteCardID string
	pendingAttachment string
	pendingAttachID   string
	pendingAttachImg  myui.ImageSource
	pickedNames       []PickedChannelName
	replyingMsg       *protocol.ChatMessage
	statusNotice      string
	statusNoticeIsErr bool
	uploadGeneration  uint64
	uploading         bool
	retry             channelIntent
	sendKey           string
	sending           bool
	deliveryError     string
}

// draftFor is called with extraMu held, including when a file picker returns late.
func (ex *channelUIState) draftFor(activeID, targetID string) *channelDraft {
	if activeID == targetID {
		return ex.channelDraft
	}
	d := ex.draftByChannel[targetID]
	if d == nil {
		d = &channelDraft{}
		ex.draftByChannel[targetID] = d
	}
	return d
}

type channelIntent struct {
	wireText, noteID, attachmentID string
	reply                          int64
}

func (d *channelDraft) intent(text, note string) channelIntent {
	i := channelIntent{wireText: SpellOutChannelMentions(strings.TrimSpace(text), d.pickedNames), noteID: note, attachmentID: d.pendingAttachID}
	if d.replyingMsg != nil {
		i.reply = d.replyingMsg.Number
	}
	return i
}

// SendChannelMessage keeps the editable input until the server acknowledges
// this particular intent. A retry of a failed intent reuses only its own key.
func (pg *Page) SendChannelMessage(s *shell.Shell, channelID, body, noteCardID string) {
	channelID = strings.TrimSpace(channelID)
	if s == nil || s.Bridge == nil || channelID == "" {
		return
	}
	ex := pg.channelState()
	active := pg.SelectedChannel()
	text := strings.TrimSpace(body)
	if text == "/" && s.Route != shell.RouteInbox {
		return
	}
	note := strings.TrimSpace(noteCardID)
	pg.extraMu.Lock()
	// Inbox replies have a separate editor. They must not borrow an open channel's context.
	fromComposer := active == channelID && s.Route != shell.RouteInbox
	d := &channelDraft{}
	if fromComposer {
		d = ex.channelDraft
		if note == "" {
			note = d.pendingNoteCardID
		}
	}
	if d.uploading || d.sending || text == "" && note == "" && d.pendingAttachID == "" {
		pg.extraMu.Unlock()
		return
	}
	intent := d.intent(text, note)
	if d.sendKey == "" || d.retry != intent {
		d.sendKey = kitcore.NewToken()
		d.retry = intent
	}
	key := d.sendKey
	d.sending = true
	d.deliveryError = ""
	d.statusNotice, d.statusNoticeIsErr = locales.ChannelsSending(), false
	if fromComposer {
		clearChannelScrollAnchorLocked(ex)
	}
	pg.extraMu.Unlock()
	req := protocol.SayRequest{Id: channelID, Text: intent.wireText, SendKey: &key}
	if intent.reply > 0 {
		req.ReplyTo = &intent.reply
	}
	if intent.attachmentID != "" {
		req.Attachments = &[]string{intent.attachmentID}
	}
	if note != "" {
		req.ViewContext = &protocol.NoteViewContext{NoteId: note, NoteType: protocol.NoteTypeDoc, Title: note}
	}
	pg.mu.Lock()
	pg.LocalMessages[channelID] = append(pg.LocalMessages[channelID], LocalChatMessage{ID: key, Author: locales.CommonYou(), Body: text, NoteCardID: note, Optimistic: true})
	pg.mu.Unlock()
	if fromComposer && ex.scrollState != nil {
		ex.scrollState.ScrollTo(0, math.MaxFloat32)
	}
	bumpIntSignal(ex.timelineRev)
	pg.markViewDirty(s)
	s.RunServerAction("send-channel-message", 15*time.Second, protocol.EndpointChannelMessageSend.Op(), req, func(_ bridge.CallReply, err error) {
		if err != nil {
			pg.mu.Lock()
			pg.LocalMessages[channelID] = slices.DeleteFunc(pg.LocalMessages[channelID], func(m LocalChatMessage) bool { return m.ID == key })
			pg.mu.Unlock()
		}
		pg.extraMu.Lock()
		activeNow := ex.channelDraft == d
		d.sending = false
		if activeNow {
			d.text = pg.ChannelDraft.Peek()
		}
		clearText := false
		if err != nil {
			d.statusNotice, d.statusNoticeIsErr = locales.MobileMessageFailed(), true
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				d.statusNotice = locales.ChannelsCheckDelivery()
			}
			d.deliveryError = d.statusNotice
		} else {
			d.statusNotice, d.statusNoticeIsErr = "", false
			clearText = d.acknowledge(body) && activeNow
		}
		message := d.statusNotice
		ex.timelineCacheValid = false
		pg.extraMu.Unlock()
		if clearText {
			pg.ChannelDraft.Set("")
		}
		if err != nil && !activeNow {
			s.NotifyError(channelID+" · "+message, nil)
		}
		bumpIntSignal(ex.timelineRev)
		pg.markViewDirty(s)
	})
}

// acknowledge settles the originally submitted intent. Later edits belong to a new message.
func (d *channelDraft) acknowledge(body string) bool {
	intent := d.retry
	clearText := false
	d.deliveryError = ""
	d.retry, d.sendKey = channelIntent{}, ""
	// Settle the pieces that were sent without discarding newer edits
	// or carrying an already-sent attachment into the next message.
	current := d.intent(d.text, d.pendingNoteCardID)
	if d.text == body && current.wireText == intent.wireText {
		d.text, d.pickedNames = "", nil
		d.composerCaret = 0
		clearText = true
	}
	if current.noteID == intent.noteID {
		d.pendingNoteCardID = ""
	}
	if current.attachmentID == intent.attachmentID {
		d.pendingAttachment, d.pendingAttachID, d.pendingAttachImg = "", "", nil
	}
	if current.reply == intent.reply {
		d.replyingMsg = nil
	}
	return clearText
}

func (pg *Page) confirmDelivery(s *shell.Shell, channelID string, delivered map[string]bool) {
	if len(delivered) == 0 {
		return
	}
	ex := pg.channelState()
	selected := pg.SelectedChannel()
	pg.extraMu.Lock()
	d := ex.channelDraft
	if selected != channelID {
		d = ex.draftByChannel[channelID]
	}
	if d == nil || d.deliveryError == "" || !delivered[d.sendKey] {
		pg.extraMu.Unlock()
		return
	}
	if selected == channelID {
		d.text = pg.ChannelDraft.Peek()
	}
	if d.statusNotice == d.deliveryError {
		d.statusNotice, d.statusNoticeIsErr = "", false
	}
	clearText := d.acknowledge(d.text) && selected == channelID
	pg.extraMu.Unlock()
	if clearText {
		pg.ChannelDraft.Set("")
	}
	pg.markViewDirty(s)
}
