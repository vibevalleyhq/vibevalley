// Package board implements the desktop Board & Issues page (Kanban, List,
// Schedule, and Calendar modes, pointer & keyboard drag-and-drop, optimistic
// mutations with undo, backlog triage, and the centered issue detail modal).
// All UI state lives on the MyGo main thread using Solid-2 Stores, Signals, and Memos
// with zero mutexes.
package board

import (
	"fmt"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"slices"
	"strings"
	"time"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// DragPhase models the explicit finite-state machine for Kanban card drag-and-drop.
type DragPhase uint8

const (
	DragIdle DragPhase = iota
	DragDragging
	DragDropTarget
)

// BoardDragState is the single canonical Kanban drag state machine (covering both keyboard and pointer drag).
type BoardDragState struct {
	Phase         DragPhase
	Pointer       bool
	IssueID       protocol.IssueId
	FromStatus    protocol.IssueStatus
	HoverStatus   protocol.IssueStatus
	HoverBeforeID protocol.IssueId
}

type boardStatusColumn struct {
	Status  protocol.IssueStatus
	EnLabel string
	TitleFn func() string
	Tone    design.TagTone
}

var boardColumns = []boardStatusColumn{
	{Status: protocol.IssueStatusBacklog, EnLabel: "Backlog", TitleFn: locales.SharedStatusBacklog, Tone: design.TagToneNeutral},
	{Status: protocol.IssueStatusTodo, EnLabel: "Todo", TitleFn: locales.SharedStatusTodo, Tone: design.TagToneNeutral},
	{Status: protocol.IssueStatusInProgress, EnLabel: "In Progress", TitleFn: locales.SharedStatusInProgress, Tone: design.TagToneInfo},
	{Status: protocol.IssueStatusInReview, EnLabel: "In Review", TitleFn: locales.SharedStatusInReview, Tone: design.TagToneWait},
	{Status: protocol.IssueStatusDone, EnLabel: "Done", TitleFn: locales.SharedStatusDone, Tone: design.TagToneOk},
	{Status: protocol.IssueStatusCanceled, EnLabel: "Canceled", TitleFn: locales.SharedStatusCanceled, Tone: design.TagToneBad},
}

func boardColumnTitle(_ *state.App, col boardStatusColumn) string {
	if col.TitleFn != nil {
		return col.TitleFn()
	}
	return string(col.Status)
}

func issueStatusLabel(s *state.App, st protocol.IssueStatus) string {
	for _, c := range boardColumns {
		if c.Status == st {
			return boardColumnTitle(s, c)
		}
	}
	return string(st)
}

type boardCommentItem struct {
	Author string
	Text   string
	At     time.Time
}

type boardAttachmentItem struct {
	ID   string
	Name string
	Mime string
}

type boardOptimisticMove struct {
	FromStatus protocol.IssueStatus
	ToStatus   protocol.IssueStatus
	BeforeID   protocol.IssueId
	BaseSeq    int64
	ReqKey     string
}

type boardOptimisticPatch struct {
	Title       *string
	Description *string
	Priority    *protocol.Priority
	BaseSeq     int64
}

type boardUndoKind string

const (
	boardUndoMove   boardUndoKind = "move"
	boardUndoDelete boardUndoKind = "delete"
)

type boardUndoEntry struct {
	ID           int64
	Kind         boardUndoKind
	IssueID      protocol.IssueId
	IssueNumber  int64
	IssueTitle   string
	FromStatus   protocol.IssueStatus
	ToStatus     protocol.IssueStatus
	PrevBeforeID protocol.IssueId
	Snapshot     *protocol.Issue
	Undone       bool
}

type boardUXState struct {
	optimisticMoves   map[protocol.IssueId]boardOptimisticMove
	optimisticEdits   map[protocol.IssueId]boardOptimisticPatch
	optimisticDeleted map[protocol.IssueId]bool
	undoStack         []boardUndoEntry
	nextUndoID        int64
	lastActiveIssueID protocol.IssueId
	createStatus      protocol.IssueStatus
	evidenceOpen      *myui.Signal[bool]
	depsSignals       map[protocol.IssueId]*myui.Signal[bool]
	activityOpen      *myui.Signal[bool]
}

type boardExtraState struct {
	chromeRev         *myui.Signal[uint64]
	modalRev          *myui.Signal[uint64]
	modalMetaRev      *myui.Signal[uint64]
	helpOpenSig       *myui.Signal[bool]
	filterOpenSig     *myui.Signal[bool]
	triageOpenSig     *myui.Signal[bool]
	lookOpenSig       *myui.Signal[bool]
	statusMenuOpenSig *myui.Signal[bool]
	createOpenSig     *myui.Signal[bool]
	createTitle       *myui.Signal[string]
	createDesc        *myui.Signal[string]
	editIssueID       protocol.IssueId
	editTitle         *myui.Signal[string]
	editDesc          *myui.Signal[string]
	bodyPreviewMode   bool
	splitOpenSig      *myui.Signal[bool]
	splitDraft        *myui.Signal[string]
	commentPending    map[protocol.IssueId]pendingComment
	commentDrafts     map[protocol.IssueId]*bizboard.CommentDraft
	confirmDeleteID   protocol.IssueId
	statusNotice      string
	reviews           map[protocol.IssueId]*reviewSubmission
	kb                BoardKeyboardState
	commentsLoaded    map[protocol.IssueId]bool
	commentsLoading   map[protocol.IssueId]bool
	localComments     map[protocol.IssueId][]boardCommentItem
	localAttachments  map[protocol.IssueId][]boardAttachmentItem
	timelineByIssue   map[protocol.IssueId]*protocol.IssueTimeline
	diffByIssue       map[protocol.IssueId]*protocol.Changes
	loadingMeta       map[protocol.IssueId]bool
	triageItems       []protocol.BacklogTriageSuggestion
	triageReloadRev   *myui.Signal[uint64]
	ux                *boardUXState
	ext               *boardExtState
}

// Page owns all desktop Board & Issues UI state, optimistic caches, and async RPC tasks
// on the MyGo main thread with zero mutexes.
type Page struct {
	Filter          *myui.Signal[string]
	Mode            string // "kanban" | "list" | "schedule" | "calendar"
	Scope           string // "all" | "active" | "backlog" | "closed"
	RepoFilter      string
	HideClosed      bool
	SelectedIssueID protocol.IssueId
	Drag            BoardDragState

	nextOpSeq int64
	extra     *boardExtraState
}

func (pg *Page) openSession(s *state.App, sessionID string) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" || s == nil {
		return
	}
	s.OpenSession(sid)
}

// ActiveSessionIDForIssue returns the active working session ID for an issue when one exists.
func (pg *Page) ActiveSessionIDForIssue(s *state.App, issueID protocol.IssueId) string {
	if pg == nil || s == nil || issueID == "" {
		return ""
	}
	if sess := pg.activeSessionForIssue(s, issueID); sess != nil {
		return strings.TrimSpace(string(sess.Id))
	}
	return ""
}

// New constructs a Board page initialized with Kanban mode and "all" scope.
func New() *Page {
	return &Page{
		Filter: myui.NewSignal(""),
		Mode:   "kanban",
		Scope:  "all",
		extra:  newBoardExtraState(),
	}
}

func newBoardExtraState() *boardExtraState {
	return &boardExtraState{
		chromeRev:         myui.NewSignal[uint64](1),
		reviews:           make(map[protocol.IssueId]*reviewSubmission),
		modalRev:          myui.NewSignal[uint64](1),
		modalMetaRev:      myui.NewSignal[uint64](1),
		helpOpenSig:       myui.NewSignal(false),
		filterOpenSig:     myui.NewSignal(false),
		triageOpenSig:     myui.NewSignal(false),
		lookOpenSig:       myui.NewSignal(false),
		statusMenuOpenSig: myui.NewSignal(false),
		createOpenSig:     myui.NewSignal(false),
		createTitle:       myui.NewSignal(""),
		createDesc:        myui.NewSignal(""),
		editTitle:         myui.NewSignal(""),
		editDesc:          myui.NewSignal(""),
		splitOpenSig:      myui.NewSignal(false),
		splitDraft:        myui.NewSignal(""),
		commentPending:    make(map[protocol.IssueId]pendingComment),
		commentDrafts:     make(map[protocol.IssueId]*bizboard.CommentDraft),
		kb:                BoardKeyboardState{Overlay: InitialIssueOverlay()},
		commentsLoaded:    make(map[protocol.IssueId]bool),
		commentsLoading:   make(map[protocol.IssueId]bool),
		localComments:     make(map[protocol.IssueId][]boardCommentItem),
		localAttachments:  make(map[protocol.IssueId][]boardAttachmentItem),
		timelineByIssue:   make(map[protocol.IssueId]*protocol.IssueTimeline),
		diffByIssue:       make(map[protocol.IssueId]*protocol.Changes),
		loadingMeta:       make(map[protocol.IssueId]bool),
		triageReloadRev:   myui.NewSignal[uint64](0),
	}
}

func (pg *Page) ensureExtra() *boardExtraState {
	if pg.extra == nil {
		pg.extra = newBoardExtraState()
	}
	return pg.extra
}

func boardSliceGet(s *state.App) *protocol.BoardSlice {
	if s != nil && s.Store != nil && s.Store.Board != nil {
		snap := s.Store.Board.Get()
		return &snap
	}
	return &protocol.BoardSlice{}
}

func boardSlicePeek(s *state.App) *protocol.BoardSlice {
	if s != nil && s.Store != nil && s.Store.Board != nil {
		snap := s.Store.Board.Peek()
		return &snap
	}
	return &protocol.BoardSlice{}
}

func sessionsSlicePeek(s *state.App) *protocol.SessionsSlice {
	if s != nil && s.Store != nil && s.Store.Sessions != nil {
		snap := s.Store.Sessions.Peek()
		return &snap
	}
	return nil
}

func ensureBoardUX(ex *boardExtraState) *boardUXState {
	if ex.ux == nil {
		ex.ux = &boardUXState{
			optimisticMoves:   make(map[protocol.IssueId]boardOptimisticMove),
			optimisticEdits:   make(map[protocol.IssueId]boardOptimisticPatch),
			optimisticDeleted: make(map[protocol.IssueId]bool),
			evidenceOpen:      myui.NewSignal(false),
			depsSignals:       make(map[protocol.IssueId]*myui.Signal[bool]),
			activityOpen:      myui.NewSignal(false),
		}
	}
	return ex.ux
}

func (pg *Page) getUX() *boardUXState {
	return ensureBoardUX(pg.ensureExtra())
}

func (pg *Page) nextSeq() int64 {
	pg.nextOpSeq++
	return pg.nextOpSeq
}

// SelectedIssue returns the currently selected issue ID.
func (pg *Page) SelectedIssue() protocol.IssueId {
	if pg == nil {
		return ""
	}
	return pg.SelectedIssueID
}

// SetSelectedIssue updates the selected issue ID and bumps modal signals so mounted Board views react immediately.
func (pg *Page) SetSelectedIssue(id protocol.IssueId) {
	if pg == nil {
		return
	}
	changed := pg.SelectedIssueID != id
	pg.SelectedIssueID = id
	if changed {
		pg.ensureExtra().bumpModal(nil)
	}
}

// SetRepoFilter updates the active repository filter on the Board.
func (pg *Page) SetRepoFilter(repo string) {
	if pg == nil {
		return
	}
	if pg.RepoFilter != repo {
		pg.RepoFilter = repo
		pg.ensureExtra().bumpChrome(nil)
	}
}

// SetScope opens a dashboard queue independently of earlier board filters.
func (pg *Page) SetScope(scope string) {
	if pg == nil {
		return
	}
	pg.ClearBoardFilters(nil)
	if scope == "review" {
		// Match the KPI count even if the board previously hid child issues.
		if look := pg.BoardLook(); look.Hierarchy != "all" {
			look.Hierarchy = "all"
			pg.SetBoardLook(nil, look)
		}
		pg.SetPulseFilter(nil, bizboard.PulseInReview)
		return
	}
	pg.Scope = scope
	pg.ensureExtra().bumpChrome(nil)
}

// SetDisplayOptions updates the filter popover and hide-closed toggles.
func (pg *Page) SetDisplayOptions(filterOpen, hideClosed bool) {
	if pg == nil {
		return
	}
	changed := pg.HideClosed != hideClosed
	pg.HideClosed = hideClosed
	ex := pg.ensureExtra()
	if ex.filterOpenSig != nil {
		ex.filterOpenSig.Set(filterOpen)
	}
	if changed {
		ex.bumpChrome(nil)
	}
}

// KeyboardState returns a snapshot of the board keyboard FSM state.
func (pg *Page) KeyboardState() BoardKeyboardState {
	return pg.ensureExtra().kb
}

// FocusedIssue returns the currently keyboard-focused issue ID.
func (pg *Page) FocusedIssue() protocol.IssueId {
	return pg.KeyboardState().FocusedID
}

// CreateOpen reports whether the inline new-issue create bar is open.
func (pg *Page) CreateOpen() bool {
	return pg.ensureExtra().createOpenSig.Peek()
}

// BodyPreviewMode reports whether the issue detail modal body is in Markdown preview mode.
func (pg *Page) BodyPreviewMode() bool {
	return pg.ensureExtra().bodyPreviewMode
}

// LocalAttachmentCount returns the number of locally recorded attachments for issueID.
func (pg *Page) LocalAttachmentCount(issueID protocol.IssueId) int {
	return len(pg.ensureExtra().localAttachments[issueID])
}

// SetSplitDraft sets the sub-issue split composer draft text.
func (pg *Page) SetSplitDraft(text string) {
	pg.ensureExtra().splitDraft.Set(text)
}

// EvidenceOpen reports whether the Delivery Evidence collapsible section is expanded.
func (pg *Page) EvidenceOpen() bool {
	return pg.getUX().evidenceOpen.Peek()
}

// ActivityOpen reports whether the Activity & Timeline collapsible section is expanded.
func (pg *Page) ActivityOpen() bool {
	return pg.getUX().activityOpen.Peek()
}

// DepsOpen reports whether the Dependencies collapsible section is expanded for id.
func (pg *Page) DepsOpen(id protocol.IssueId, defaultOpen bool) bool {
	return pg.issueDepsSignal(id, defaultOpen).Peek()
}

// SetHelpOpen opens or closes the Board shortcuts dialog via its canonical reactive signal.
func (pg *Page) SetHelpOpen(open bool) {
	ex := pg.ensureExtra()
	if ex.helpOpenSig != nil {
		ex.helpOpenSig.Set(open)
	}
}

// HelpOpen reports whether the Board shortcuts dialog is currently open.
func (pg *Page) HelpOpen() bool {
	return pg.ensureExtra().helpOpenSig.Peek()
}

// HelpOpenSignal returns the reactive signal backing the Board shortcuts dialog.
func (pg *Page) HelpOpenSignal() *myui.Signal[bool] {
	return pg.ensureExtra().helpOpenSig
}

// EffectiveIssues projects pending optimistic moves, edits, and deletes onto board.
func (pg *Page) EffectiveIssues(board *protocol.BoardSlice) []protocol.Issue {
	return pg.effectiveBoardIssues(board)
}

// CurrentCreateStatus returns the target lane status for the next created issue.
func (pg *Page) CurrentCreateStatus() protocol.IssueStatus {
	return pg.currentCreateStatus()
}

func (ex *boardExtraState) bumpChrome(s *state.App) {
	s.BumpLocal(ex.chromeRev)
}

func (ex *boardExtraState) bumpModal(s *state.App) {
	s.BumpLocal(ex.modalRev, ex.modalMetaRev)
}

func (ex *boardExtraState) bumpModalMeta(s *state.App) {
	s.BumpLocal(ex.modalMetaRev)
}

func (ex *boardExtraState) bumpAll(s *state.App) {
	s.BumpLocal(ex.chromeRev, ex.modalRev, ex.modalMetaRev)
}

func uxText(s *state.App, zh, en string) string { return s.Text(zh, en) }

// BuildStartInProjectsPrompt formats the prefilled prompt passed to Projects when starting an issue.
func BuildStartInProjectsPrompt(s *state.App, iss protocol.Issue) string {
	repoName := ""
	if iss.Repo != nil {
		repoName = strings.TrimSpace(*iss.Repo)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s #%d %s", uxText(s, "请协助完成工单", "Please work on issue"), iss.Number, iss.Title)
	if repoName != "" {
		fmt.Fprintf(&b, "\n%s: %s", uxText(s, "仓库", "Repo"), repoName)
	}
	if d := strings.TrimSpace(iss.Description); d != "" {
		fmt.Fprintf(&b, "\n\n%s", d)
	}
	return b.String()
}

func isSyntheticBodyNoteID(issID protocol.IssueId, bodyNoteID protocol.NoteId) bool {
	s := string(bodyNoteID)
	return s == "" || s == "issue-"+string(issID) || s == "note_iss_"+string(issID)
}

func filterOutTriage(items []protocol.BacklogTriageSuggestion, id string) []protocol.BacklogTriageSuggestion {
	out := make([]protocol.BacklogTriageSuggestion, 0, len(items))
	for _, it := range items {
		if it.Id != id {
			out = append(out, it)
		}
	}
	return out
}

func issueLiveStatusChip(_ *state.App, iss protocol.Issue, p design.Palette) (string, style.Color, style.Color, style.Color) {
	switch iss.Stage.State {
	case protocol.IssueStageKindWorking:
		return locales.CommonWorking(), p.InfoSoft, p.Water.Alpha(0.24), p.InfoInk
	case protocol.IssueStageKindAsking:
		return locales.CommonAsking(), p.WarnSoft, p.Wheat.Alpha(0.35), p.WarnInk
	case protocol.IssueStageKindReviewing:
		return locales.SharedStatusInReview(), p.WarnSoft, p.Wheat.Alpha(0.35), p.WarnInk
	case protocol.IssueStageKindStuck:
		return locales.BoardStuck(), p.BadSoft, p.Berry.Alpha(0.3), p.Berry
	default:
		return "", style.Transparent, style.Transparent, style.Transparent
	}
}

func issueCompactDate(iss protocol.Issue, board *protocol.BoardSlice) string {
	if iss.DueAt != nil && int64(*iss.DueAt) > 0 {
		return formatShortDay(int64(*iss.DueAt))
	}
	if iss.StartAt != nil && int64(*iss.StartAt) > 0 {
		return formatShortDay(int64(*iss.StartAt))
	}
	if board != nil {
		if summary, ok := board.BoardSummary.ByIssue[iss.Id]; ok && summary.Schedule != nil && summary.Schedule.EndMs > 0 {
			return formatShortDay(summary.Schedule.EndMs)
		}
	}
	return ""
}

func collectBoardRepos(issues []protocol.Issue) []string {
	seen := make(map[string]struct{})
	var out []string
	for _, iss := range issues {
		if iss.Repo == nil || *iss.Repo == "" {
			continue
		}
		if _, ok := seen[*iss.Repo]; !ok {
			seen[*iss.Repo] = struct{}{}
			out = append(out, *iss.Repo)
		}
	}
	slices.Sort(out)
	return out
}

func filterBoardIssuesScoped(issues []protocol.Issue, query, scope, repoFilter string) []protocol.Issue {
	out := make([]protocol.Issue, 0, len(issues))
	for _, iss := range issues {
		if repoFilter != "" && (iss.Repo == nil || *iss.Repo != repoFilter) {
			continue
		}
		st := normalizeBoardStatus(iss.Status)
		switch scope {
		case "active":
			if st != protocol.IssueStatusTodo && st != protocol.IssueStatusInProgress && st != protocol.IssueStatusInReview {
				continue
			}
		case "backlog":
			if st != protocol.IssueStatusBacklog {
				continue
			}
		case "closed":
			if st != protocol.IssueStatusDone && st != protocol.IssueStatusCanceled {
				continue
			}
		}
		if query != "" {
			matches := strings.Contains(strings.ToLower(iss.Title), query) ||
				strings.Contains(strings.ToLower(iss.Description), query) ||
				strings.Contains(strings.ToLower(iss.Id), query) ||
				strings.Contains(fmt.Sprintf("#%d", iss.Number), query) ||
				(iss.Repo != nil && strings.Contains(strings.ToLower(*iss.Repo), query)) ||
				(iss.Owner != nil && strings.Contains(strings.ToLower(iss.Owner.Id), query))
			if !matches {
				for _, tg := range iss.Tags {
					if strings.Contains(strings.ToLower(tg), query) {
						matches = true
						break
					}
				}
			}
			if !matches {
				continue
			}
		}
		out = append(out, iss)
	}
	return out
}

// FindIssueByID returns a pointer to the issue matching id inside issues, or nil.
func FindIssueByID(issues []protocol.Issue, id protocol.IssueId) *protocol.Issue {
	for i := range issues {
		if issues[i].Id == id {
			return &issues[i]
		}
	}
	return nil
}

func formatShortDay(ms int64) string {
	return time.UnixMilli(ms).UTC().Format("01-02")
}

func checkTone(st protocol.ProjectCheckStatus) design.TagTone {
	switch st {
	case protocol.ProjectCheckStatusPassed:
		return design.TagToneOk
	case protocol.ProjectCheckStatusFailed:
		return design.TagToneBad
	default:
		return design.TagToneWait
	}
}

func normalizeBoardStatus(st protocol.IssueStatus) protocol.IssueStatus {
	switch st {
	case protocol.IssueStatusBacklog, protocol.IssueStatusTodo, protocol.IssueStatusInProgress,
		protocol.IssueStatusInReview, protocol.IssueStatusDone, protocol.IssueStatusCanceled:
		return st
	case protocol.IssueStatus("queued"):
		return protocol.IssueStatusTodo
	default:
		return protocol.IssueStatusBacklog
	}
}

const olderClosedVisibleLimit = 5

type boardParityState struct {
	// Full-page IssueView & IssueSheet inspector layout.
	fullPageIssueID     protocol.IssueId
	inspectorOpen       bool
	inspectorDrawerOpen bool
	sheetWide           bool

	// BoardLook & closed-lane OlderLink folding.
	look            bizboard.BoardLook
	showOlderClosed map[protocol.IssueStatus]bool

	// 2-pane interactive Gantt Timeline state.
	timelineScale           bizboard.TimelineScale
	timelineShowUnscheduled bool
	timelineCollapsed       map[string]bool
	timelineScroll          *myui.ScrollState

	// Active issue stage ask/tell/reject & optimistic pending acts.
	askBox       string // "" | "tell" | "reject"
	askText      *myui.Signal[string]
	askBusy      bool
	pendingMove  *bizboard.PendingMove
	pendingWords []bizboard.PendingWord

	// Draft/Backlog TodoTalk & SaveBar state.
	refineOpen bool
	refineText *myui.Signal[string]

	// UnifiedIssueActivity filter & per-run steps cache.
	activityFilter string
	runEventsByKey map[string][]protocol.SessionEvent
	subagentOpened map[string]bool

	// Right-side Chat with Orchestrator drawer (chatOpenSig is the single canonical open signal).
	chatOpenSig    *myui.Signal[bool]
	chatChannelSig *myui.Signal[string]
	chatReloadRev  *myui.Signal[uint64]
	chatAsync      *myui.Async[boardChatAsyncResult]
	chatMessages   map[string][]protocol.ChatMessage
	chatDraft      *myui.Signal[string]
	chatSending    bool

	// Inspector extra data: repos list & channel/note backlinks.
	repos            []protocol.RepoSummary
	reposReloadRev   *myui.Signal[uint64]
	backlinksByIssue map[protocol.IssueId][]protocol.EntityLink
}

func newBoardParityState() *boardParityState {
	return &boardParityState{
		inspectorOpen:     true,
		sheetWide:         true,
		look:              bizboard.DefaultBoardLook(),
		showOlderClosed:   make(map[protocol.IssueStatus]bool),
		timelineScale:     bizboard.TimelineScaleMonth,
		timelineCollapsed: make(map[string]bool),
		timelineScroll:    myui.NewScrollState(),
		askText:           myui.NewSignal(""),
		refineText:        myui.NewSignal(""),
		activityFilter:    bizboard.UnifiedFilterAll,
		runEventsByKey:    make(map[string][]protocol.SessionEvent),
		subagentOpened:    make(map[string]bool),
		chatOpenSig:       myui.NewSignal(false),
		chatChannelSig:    myui.NewSignal(""),
		chatReloadRev:     myui.NewSignal[uint64](0),
		chatMessages:      make(map[string][]protocol.ChatMessage),
		chatDraft:         myui.NewSignal(""),
		reposReloadRev:    myui.NewSignal[uint64](0),
		backlinksByIssue:  make(map[protocol.IssueId][]protocol.EntityLink),
	}
}

func ensureBoardParity(ex *boardExtraState) *boardParityState {
	ext := ensureBoardExt(ex)
	if ext.parity == nil {
		ext.parity = newBoardParityState()
	}
	return ext.parity
}

// FullPageIssue returns the issue ID currently open in Full-Page IssueView, or "".
func (pg *Page) FullPageIssue() protocol.IssueId {
	if pg == nil {
		return ""
	}
	return ensureBoardParity(pg.ensureExtra()).fullPageIssueID
}

// ExpandIssueToFullPage switches the Board into Full-Page IssueView for id.
func (pg *Page) ExpandIssueToFullPage(s *state.App, id protocol.IssueId) {
	if pg == nil || id == "" {
		return
	}
	pg.SelectIssue(s, id)
	ex := pg.ensureExtra()
	ensureBoardParity(ex).fullPageIssueID = id
	ex.kb.Overlay = InitialIssueOverlay()
	if s != nil && s.Env != nil && s.Env.Layers != nil {
		s.Env.Layers.Remove("board-issue-detail")
		s.Env.Layers.Remove("board-issue-peek")
	}
	ex.bumpChrome(s)
	ex.bumpModal(s)
}

// ExitFullPageIssue returns from Full-Page IssueView back to the Board view.
func (pg *Page) ExitFullPageIssue(s *state.App) {
	if pg == nil {
		return
	}
	pg.leaveBody(s)
	ex := pg.ensureExtra()
	ps := ensureBoardParity(ex)
	ps.fullPageIssueID = ""
	if ps.chatOpenSig != nil {
		ps.chatOpenSig.Set(false)
	}
	pg.SelectedIssueID = ""
	ex.bumpChrome(s)
	ex.bumpModal(s)
}

// BoardLook returns the current BoardLook presentation settings.
func (pg *Page) BoardLook() bizboard.BoardLook {
	return ensureBoardParity(pg.ensureExtra()).look
}

// SetBoardLook updates the canonical BoardLook presentation settings.
func (pg *Page) SetBoardLook(s *state.App, next bizboard.BoardLook) {
	ex := pg.ensureExtra()
	ensureBoardParity(ex).look = next
	ex.bumpChrome(s)
}

// InspectorOpen reports whether the IssueSheet right inspector is open.
func (pg *Page) InspectorOpen() bool {
	ps := ensureBoardParity(pg.ensureExtra())
	if ps.sheetWide {
		return ps.inspectorOpen
	}
	return ps.inspectorDrawerOpen
}

// ToggleInspector toggles the IssueSheet right inspector (or drawer when narrow).
func (pg *Page) ToggleInspector(s *state.App) {
	ex := pg.ensureExtra()
	ps := ensureBoardParity(ex)
	if ps.sheetWide {
		ps.inspectorOpen = !ps.inspectorOpen
	} else {
		ps.inspectorDrawerOpen = !ps.inspectorDrawerOpen
	}
	ex.bumpModalMeta(s)
}

// ToggleChatDrawer toggles the right-side Orchestrator chat drawer (Cmd+.).
func (pg *Page) ToggleChatDrawer(s *state.App) {
	ex := pg.ensureExtra()
	ps := ensureBoardParity(ex)
	next := !(ps.chatOpenSig != nil && ps.chatOpenSig.Peek())
	if ps.chatOpenSig != nil {
		ps.chatOpenSig.Set(next)
	}
	if next {
		if issID := pg.activeDetailIssueID(); issID != "" {
			chID := pg.issueChannelID(issID)
			if ps.chatChannelSig != nil {
				ps.chatChannelSig.Set(chID)
			}
			bumpBoardSignal(ps.chatReloadRev)
		}
	}
	ex.bumpModalMeta(s)
}

// TimelineScale returns the current Gantt timeline zoom scale.
func (pg *Page) TimelineScale() bizboard.TimelineScale {
	return ensureBoardParity(pg.ensureExtra()).timelineScale
}

// SetTimelineScale changes the Gantt timeline zoom scale.
func (pg *Page) SetTimelineScale(s *state.App, next bizboard.TimelineScale) {
	ex := pg.ensureExtra()
	ensureBoardParity(ex).timelineScale = bizboard.NormalizeTimelineScale(next)
	ex.bumpChrome(s)
}

// SetTimelineShowUnscheduled toggles the Gantt unscheduled drawer.
func (pg *Page) SetTimelineShowUnscheduled(s *state.App, show bool) {
	ex := pg.ensureExtra()
	ensureBoardParity(ex).timelineShowUnscheduled = show
	ex.bumpChrome(s)
}

// ToggleTimelineCollapse toggles a parent row's collapsed state in the Gantt tree.
func (pg *Page) ToggleTimelineCollapse(s *state.App, id string) {
	ex := pg.ensureExtra()
	ps := ensureBoardParity(ex)
	if ps.timelineCollapsed[id] {
		delete(ps.timelineCollapsed, id)
	} else {
		ps.timelineCollapsed[id] = true
	}
	ex.bumpChrome(s)
}

// SetActivityFilter switches the UnifiedIssueActivity filter.
func (pg *Page) SetActivityFilter(s *state.App, next string) {
	if next != bizboard.UnifiedFilterComments {
		next = bizboard.UnifiedFilterAll
	}
	ex := pg.ensureExtra()
	ensureBoardParity(ex).activityFilter = next
	ex.bumpModalMeta(s)
}

func (pg *Page) activeDetailIssueID() protocol.IssueId {
	if id := pg.FullPageIssue(); id != "" {
		return id
	}
	return pg.SelectedIssue()
}

func (pg *Page) issueChannelID(issueID protocol.IssueId) string {
	convID := ensureBoardExt(pg.ensureExtra()).conversationByIssue[issueID]
	if strings.TrimSpace(convID) != "" {
		return strings.TrimSpace(convID)
	}
	return "issue-" + string(issueID)
}

// applyBoardLookFiltersAndOrder applies BoardLook Hierarchy & Ordering on top of display filters.
func applyBoardLookFiltersAndOrder(issues []protocol.Issue, look bizboard.BoardLook) []protocol.Issue {
	out := make([]protocol.Issue, 0, len(issues))
	hasChildren := make(map[protocol.IssueId]bool)
	for _, iss := range issues {
		if iss.Parent != nil && *iss.Parent != "" {
			hasChildren[*iss.Parent] = true
		}
	}
	for _, iss := range issues {
		switch look.Hierarchy {
		case "top_level":
			if iss.Parent != nil && *iss.Parent != "" {
				continue
			}
		case "parents_only":
			if !hasChildren[iss.Id] {
				continue
			}
		}
		out = append(out, iss)
	}
	switch look.Ordering {
	case "priority":
		slices.SortStableFunc(out, func(a, b protocol.Issue) int {
			return priorityRank(a.Priority) - priorityRank(b.Priority)
		})
	case "updated":
		slices.SortStableFunc(out, func(a, b protocol.Issue) int {
			return cmpDescInt64(issueUpdatedAt(a), issueUpdatedAt(b))
		})
	case "created":
		slices.SortStableFunc(out, func(a, b protocol.Issue) int {
			return cmpDescInt64(a.CreatedAt, b.CreatedAt)
		})
	}
	return out
}

func priorityRank(pr protocol.Priority) int {
	switch pr {
	case protocol.PriorityUrgent:
		return 0
	case protocol.PriorityHigh:
		return 1
	case protocol.PriorityMedium:
		return 2
	case protocol.PriorityLow:
		return 3
	default:
		return 4
	}
}

func issueUpdatedAt(iss protocol.Issue) int64 {
	best := iss.CreatedAt
	if iss.LastRun != nil {
		if iss.LastRun.EndedAt != nil && *iss.LastRun.EndedAt > best {
			best = *iss.LastRun.EndedAt
		} else if iss.LastRun.StartedAt > best {
			best = iss.LastRun.StartedAt
		}
	}
	if iss.ReviewedAt != nil && *iss.ReviewedAt > best {
		best = *iss.ReviewedAt
	}
	if iss.ClosedAt != nil && *iss.ClosedAt > best {
		best = *iss.ClosedAt
	}
	return best
}

func cmpDescInt64(a, b int64) int {
	if a > b {
		return -1
	}
	if a < b {
		return 1
	}
	return 0
}
