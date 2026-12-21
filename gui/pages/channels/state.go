// Package channels implements the desktop Channels & Orchestrator route
// (channel sidebar, message timeline, composer with @/# autocomplete,
// history pagination, threads/pins/search/info drawers, reactions, and crons/issues tabs).
// All UI state lives on the MyGo main thread with zero mutexes.
package channels

import (
	"context"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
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

	// Channel resident agent & repository binding popover state
	bindPopoverSig   *myui.Signal[bool]
	createMembers    []string
	cachedAgents     []protocol.Agent
	cachedRepos      []protocol.RepoSummary
	resolvedPermMsgs map[protocol.MessageId]string
	tasks            *kitcore.TaskGroup
}

type channelComposerExtra struct {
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
	channelMessagesStamp   map[string]int64
	channelMessagesFetched map[string]bool
	channelLoadState       map[string]channelLoadPhase
	earlierInFlight        map[string]struct{}
	messagesReloadRev      *myui.Signal[uint64]
	bindingMetaReloadRev   *myui.Signal[uint64]
	channelVisibleLimit    map[string]int
	ux                     *channelUXState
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

	// Cross-page callbacks wired by Workbench (channels never imports sibling gui/pages/*).
	OnOpenShareCard        func(s *state.App, text, sourceLabel, authorLabel, timestamp string)
	OnOpenImageShare       func(s *state.App, raw []byte, alt, source, model string)
	OnOpenMarkdownLink     func(s *state.App, url string)
	HasConfiguredProvider  func(s *state.App) bool
	RenderNoProviderBanner func(s *state.App, p design.Palette)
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
		channelMessagesStamp:   make(map[string]int64),
		channelMessagesFetched: make(map[string]bool),
		channelLoadState:       make(map[string]channelLoadPhase),
		earlierInFlight:        make(map[string]struct{}),
		messagesReloadRev:      myui.NewSignal[uint64](0),
		bindingMetaReloadRev:   myui.NewSignal[uint64](0),
		channelVisibleLimit:    make(map[string]int),
	}
}

func (pg *Page) getExtra() *channelComposerExtra {
	if pg == nil {
		return newChannelExtra()
	}
	if pg.extra == nil {
		pg.extra = newChannelExtra()
	}
	return pg.extra
}

func getChannelUX(ex *channelComposerExtra) *channelUXState {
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

func (pg *Page) ensureTasks() *kitcore.TaskGroup {
	ux := getChannelUX(pg.getExtra())
	if ux.tasks == nil {
		ux.tasks = kitcore.NewTaskGroup(context.Background())
	}
	return ux.tasks
}

// callRPC executes a compile-time typed protocol.Descriptor[Req, Resp] over s.Bridge.
// In native app mode it runs off-thread on the page's TaskGroup and always delivers onDone
// on the MyGo UI main thread via s.UpdateOnMain. In headless tests it runs synchronously.
func (pg *Page) callRPC[Req, Resp any](
	s *state.App,
	name string,
	timeout time.Duration,
	op protocol.Descriptor[Req, Resp],
	req Req,
	onDone func(Resp, error),
) {
	if s == nil || s.Bridge == nil {
		return
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	if !s.IsAppRunning() || !s.HasLiveWindow() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		resp, err := s.Bridge.Call(ctx, op, req)
		cancel()
		if onDone != nil {
			onDone(resp, err)
		}
		return
	}
	pg.ensureTasks().Go("channels-"+name, func(parentCtx context.Context) {
		ctx, cancel := context.WithTimeout(parentCtx, timeout)
		resp, err := s.Bridge.Call(ctx, op, req)
		cancel()
		if onDone != nil {
			s.UpdateOnMain(func() {
				onDone(resp, err)
			})
		}
	})
}

// callRPCVoid executes a compile-time typed void protocol.Descriptor[Req, protocol.NoOutput].
func (pg *Page) callRPCVoid[Req any](
	s *state.App,
	name string,
	timeout time.Duration,
	op protocol.Descriptor[Req, protocol.NoOutput],
	req Req,
	onDone func(error),
) {
	pg.callRPC(s, name, timeout, op, req, func(_ protocol.NoOutput, err error) {
		if onDone != nil {
			onDone(err)
		}
	})
}

// Close cancels pending delayed undo-delete timers owned by this Channels page.
func (pg *Page) Close() {
	if pg == nil {
		return
	}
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
	if pg.ChannelTab == "" {
		return "chat"
	}
	return pg.ChannelTab
}

// SetTab updates the active sub-tab ("chat" | "issues" | "crons").
func (pg *Page) SetTab(tab string) {
	if pg == nil {
		return
	}
	pg.ChannelTab = tab
}

// Filter returns the sidebar channel filter ("all" | "channel" | "direct").
func (pg *Page) Filter() string {
	if pg == nil {
		return "all"
	}
	if pg.ChannelFilter == "" {
		return "all"
	}
	return pg.ChannelFilter
}

// SetFilter updates the sidebar channel filter ("all" | "channel" | "direct").
func (pg *Page) SetFilter(filter string) {
	if pg == nil {
		return
	}
	pg.ChannelFilter = filter
}

// LocalMessagesFor returns a copy of optimistic/local messages appended to channelID.
func (pg *Page) LocalMessagesFor(channelID string) []LocalChatMessage {
	if pg == nil {
		return nil
	}
	return append([]LocalChatMessage(nil), pg.LocalMessages[channelID]...)
}

// PendingNoteCardID returns the currently attached NoteCard ID on the composer.
func (pg *Page) PendingNoteCardID() string {
	return pg.getExtra().pendingNoteCardID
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
	return pg.getExtra().rightPanel
}

// RightPanelOpenSig returns the reactive signal tracking whether any right panel is open.
func (pg *Page) RightPanelOpenSig() *myui.Signal[bool] {
	return getChannelUX(pg.getExtra()).rightPanelOpenSig
}

// ReplyingMessage returns a copy of the active quote-reply target message, or nil.
func (pg *Page) ReplyingMessage() *protocol.ChatMessage {
	ex := pg.getExtra()
	if ex.replyingMsg == nil {
		return nil
	}
	cp := *ex.replyingMsg
	return &cp
}

// SetActiveMessage highlights msgID and reveals its floating message toolbar.
func (pg *Page) SetActiveMessage(s *state.App, msgID protocol.MessageId) {
	ex := pg.getExtra()
	ex.activeMsgID = msgID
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
	if ex.threadRootMsg != nil {
		id = string(ex.threadRootMsg.Id)
	}
	return ex.draftForThread(id).text
}

// StatusNotice returns the latest channel status notice text and whether it is an error.
func (pg *Page) StatusNotice() (string, bool) {
	ex := pg.getExtra()
	return ex.statusNotice, ex.statusNoticeIsErr
}

// ScrollState returns the persistent ScrollState for the channel message timeline.
func (pg *Page) ScrollState() *myui.ScrollState {
	return pg.getExtra().scrollState
}

func (pg *Page) codeWrapSignal(blockKey string) *myui.Signal[bool] {
	ex := pg.getExtra()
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

func (pg *Page) track(s *state.App) {
	if s != nil {
		s.TrackRev()
	}
	state.TrackLocal(pg.getExtra().pageRev)
}

func (pg *Page) bump(s *state.App) {
	s.BumpLocal(pg.getExtra().pageRev)
}

// CodeWrapped reports whether soft-wrap is toggled on for blockKey in RenderShikiCodeCard.
func (pg *Page) CodeWrapped(blockKey string) bool {
	return pg.codeWrapSignal(blockKey).Peek()
}

func collabSlicePeek(s *state.App) *protocol.CollabSlice {
	if s != nil && s.Store != nil && s.Store.Collab != nil {
		snap := s.Store.Collab.Peek()
		return &snap
	}
	return &protocol.CollabSlice{}
}

func sessionsSliceGet(s *state.App) *protocol.SessionsSlice {
	if s != nil && s.Store != nil && s.Store.Sessions != nil {
		snap := s.Store.Sessions.Get()
		return &snap
	}
	return nil
}

func sessionsSlicePeek(s *state.App) *protocol.SessionsSlice {
	if s != nil && s.Store != nil && s.Store.Sessions != nil {
		snap := s.Store.Sessions.Peek()
		return &snap
	}
	return nil
}

func boardSliceGet(s *state.App) *protocol.BoardSlice {
	if s != nil && s.Store != nil && s.Store.Board != nil {
		snap := s.Store.Board.Get()
		return &snap
	}
	return nil
}

func boardSlicePeek(s *state.App) *protocol.BoardSlice {
	if s != nil && s.Store != nil && s.Store.Board != nil {
		snap := s.Store.Board.Peek()
		return &snap
	}
	return nil
}

func opsSliceGet(s *state.App) *protocol.OpsSlice {
	if s != nil && s.Store != nil && s.Store.Ops != nil {
		snap := s.Store.Ops.Get()
		return &snap
	}
	return nil
}

// SetChannelMessagesLoading overrides the loading/fetched phase for channelID (used in tests).
func (pg *Page) SetChannelMessagesLoading(channelID string, loading, fetched bool) {
	ex := pg.getExtra()
	if ex.channelLoadState == nil {
		ex.channelLoadState = make(map[string]channelLoadPhase)
	}
	if ex.channelMessagesFetched == nil {
		ex.channelMessagesFetched = make(map[string]bool)
	}
	switch {
	case loading:
		ex.channelLoadState[channelID] = channelLoadInFlight
	case fetched:
		ex.channelLoadState[channelID] = channelLoadReady
	default:
		delete(ex.channelLoadState, channelID)
	}
	ex.channelMessagesFetched[channelID] = fetched
	ex.timelineCacheValid = false
}

// SetThreadReplies sets local thread replies for threadKey.
func (pg *Page) SetThreadReplies(threadKey string, replies []LocalChatMessage) {
	ex := pg.getExtra()
	if ex.threadReplies == nil {
		ex.threadReplies = make(map[string][]LocalChatMessage)
	}
	ex.threadReplies[threadKey] = append([]LocalChatMessage(nil), replies...)
}

// TimelineSortCount returns how many times SnapshotTimeline recomputed & sorted messages.
func (pg *Page) TimelineSortCount() int64 {
	return pg.getExtra().timelineSortCount
}

// ResetTimelineCache invalidates the memoized timeline snapshot and resets the sort counter.
func (pg *Page) ResetTimelineCache() {
	ex := pg.getExtra()
	ex.timelineSortCount = 0
	ex.timelineCacheValid = false
}

// SnapshotTimeline returns the memoized channel timeline render snapshot.
func (pg *Page) SnapshotTimeline(s *state.App) TimelineSnapshot {
	return pg.snapshotChannelTimeline(s)
}

func (pg *Page) hasConfiguredAIProvider(s *state.App) bool {
	if pg != nil && pg.HasConfiguredProvider != nil {
		return pg.HasConfiguredProvider(s)
	}
	return true
}
