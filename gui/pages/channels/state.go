// Package channels implements the desktop Channels & Orchestrator route
// (channel sidebar, message timeline, composer with @/# autocomplete,
// history pagination, threads/pins/search/info drawers, reactions, and crons/issues tabs).
package channels

import (
	"context"
	"sync"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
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
	cron      protocol.Cron
	index     int
	fromSlice bool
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

	// Channel resident agent & repository binding popover state
	bindPopoverSig    *myui.Signal[bool]
	cachedAgents      []protocol.Agent
	cachedRepos       []protocol.RepoSummary
	bindingMetaLoaded bool
	tasks             *kitcore.TaskGroup
}

type channelComposerExtra struct {
	*channelDraft

	teammatesOpen     bool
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
	crons             []protocol.Cron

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
	extra   *channelComposerExtra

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
		extra:         newChannelExtra(),
	}
}

func newChannelExtra() *channelComposerExtra {
	return &channelComposerExtra{
		teammatesOpen:          true,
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

func (pg *Page) getExtra() *channelComposerExtra {
	if pg == nil {
		return newChannelExtra()
	}
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	if pg.extra == nil {
		pg.extra = newChannelExtra()
	}
	return pg.extra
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
	ex := pg.getExtra()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return ex.pendingNoteCardID
}

// QuickSwitcherOpen reports whether the QuickSwitcher modal is open.
func (pg *Page) QuickSwitcherOpen() bool {
	sig := pg.getExtra().quickSwitcherOpenSig
	return sig != nil && sig.Peek()
}

// QuickSwitcherOpenSig returns the reactive signal controlling QuickSwitcher visibility.
func (pg *Page) QuickSwitcherOpenSig() *myui.Signal[bool] {
	return pg.getExtra().quickSwitcherOpenSig
}

// RightPanel returns the active right-hand ChannelPanels drawer tab.
func (pg *Page) RightPanel() ChannelPanelKind {
	ex := pg.getExtra()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return ex.rightPanel
}

// RightPanelOpenSig returns the reactive signal tracking whether any right panel is open.
func (pg *Page) RightPanelOpenSig() *myui.Signal[bool] {
	ex := pg.getExtra()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return getChannelUXLocked(ex).rightPanelOpenSig
}

// ReplyingMessage returns a copy of the active quote-reply target message, or nil.
func (pg *Page) ReplyingMessage() *protocol.ChatMessage {
	ex := pg.getExtra()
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
	ex := pg.getExtra()
	pg.extraMu.Lock()
	ex.activeMsgID = msgID
	pg.extraMu.Unlock()
	bumpChannelUI(s, ex)
}

// EditMessageDraft returns the inline message edit draft signal.
func (pg *Page) EditMessageDraft() *myui.Signal[string] {
	return pg.getExtra().editMsgDraft
}

// SearchQuery returns the channel message search query signal.
func (pg *Page) SearchQuery() *myui.Signal[string] {
	return pg.getExtra().searchQuery
}

// ThreadReplyDraft returns the Thread right-panel reply draft signal.
func (pg *Page) ThreadReplyDraft() *myui.Signal[string] {
	ex := pg.getExtra()
	id := pg.SelectedChannel()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	if ex.threadRootMsg != nil {
		id = string(ex.threadRootMsg.Id)
	}
	return ex.draftForThread(id).text
}

// SetCrons replaces the cached crons list for the Crons tab.
func (pg *Page) SetCrons(crons []protocol.Cron) {
	ex := pg.getExtra()
	pg.extraMu.Lock()
	ex.crons = append([]protocol.Cron(nil), crons...)
	pg.extraMu.Unlock()
}

// Crons returns a snapshot copy of the Crons tab list.
func (pg *Page) Crons() []protocol.Cron {
	ex := pg.getExtra()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return append([]protocol.Cron(nil), ex.crons...)
}

// StatusNotice returns the latest channel status notice text and whether it is an error.
func (pg *Page) StatusNotice() (string, bool) {
	ex := pg.getExtra()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return ex.statusNotice, ex.statusNoticeIsErr
}

// ScrollState returns the persistent ScrollState for the channel message timeline.
func (pg *Page) ScrollState() *myui.ScrollState {
	return pg.getExtra().scrollState
}

func (pg *Page) codeWrapSignal(blockKey string) *myui.Signal[bool] {
	ex := pg.getExtra()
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
	}
	shell.TrackLocal(pg.getExtra().pageRev)
}

func (pg *Page) bump(s *shell.Shell) {
	s.BumpLocal(pg.getExtra().pageRev)
}

// CodeWrapped reports whether soft-wrap is toggled on for blockKey in RenderShikiCodeCard.
func (pg *Page) CodeWrapped(blockKey string) bool {
	return pg.codeWrapSignal(blockKey).Peek()
}

// SetChannelMessagesLoading overrides the loading/fetched flags for channelID (used in tests).
func (pg *Page) SetChannelMessagesLoading(channelID string, loading, fetched bool) {
	ex := pg.getExtra()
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
	ex := pg.getExtra()
	pg.extraMu.Lock()
	if ex.threadReplies == nil {
		ex.threadReplies = make(map[string][]LocalChatMessage)
	}
	ex.threadReplies[threadKey] = append([]LocalChatMessage(nil), replies...)
	pg.extraMu.Unlock()
}

// TimelineSortCount returns how many times SnapshotTimeline recomputed & sorted messages.
func (pg *Page) TimelineSortCount() int64 {
	ex := pg.getExtra()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return ex.timelineSortCount
}

// ResetTimelineCache invalidates the memoized timeline snapshot and resets the sort counter.
func (pg *Page) ResetTimelineCache() {
	ex := pg.getExtra()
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
