// Package board implements the desktop Board & Issues page (Kanban, List,
// Schedule, and Calendar modes, pointer & keyboard drag-and-drop, optimistic
// mutations with undo, backlog triage, and the centered issue detail modal).
// All UI state lives on the MyGo main thread using Solid-2 Stores, Signals, and Memos
// with zero mutexes.
package board

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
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
	tasks             *kitcore.TaskGroup
	commentsLoaded    map[protocol.IssueId]bool
	commentsLoading   map[protocol.IssueId]bool
	localComments     map[protocol.IssueId][]boardCommentItem
	localAttachments  map[protocol.IssueId][]boardAttachmentItem
	timelineByIssue   map[protocol.IssueId]*protocol.IssueTimeline
	diffByIssue       map[protocol.IssueId]*protocol.Changes
	loadingMeta       map[protocol.IssueId]bool
	triageItems       []protocol.BacklogTriageSuggestion
	triageLoaded      bool
	triageLoading     bool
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

	// Cross-page callbacks wired by Workbench.
	OnOpenProject      func(*state.App)
	OnOpenMarkdownLink func(s *state.App, url string)
}

func (pg *Page) openSession(s *state.App, sessionID string) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" || s == nil {
		return
	}
	s.NavigateFrom("/projects?session=" + url.QueryEscape(sid))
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
		tasks:             kitcore.NewTaskGroup(context.Background()),
		commentsLoaded:    make(map[protocol.IssueId]bool),
		commentsLoading:   make(map[protocol.IssueId]bool),
		localComments:     make(map[protocol.IssueId][]boardCommentItem),
		localAttachments:  make(map[protocol.IssueId][]boardAttachmentItem),
		timelineByIssue:   make(map[protocol.IssueId]*protocol.IssueTimeline),
		diffByIssue:       make(map[protocol.IssueId]*protocol.Changes),
		loadingMeta:       make(map[protocol.IssueId]bool),
	}
}

// Close shuts down background RPC tasks owned by the Board page.
func (pg *Page) Close() {
	if pg == nil || pg.extra == nil {
		return
	}
	tg := pg.extra.tasks
	pg.extra.tasks = nil
	if tg != nil {
		_ = tg.Shutdown(time.Second)
	}
}

func (pg *Page) ensureExtra() *boardExtraState {
	if pg.extra == nil {
		pg.extra = newBoardExtraState()
	}
	return pg.extra
}

func (pg *Page) ensureTasks() *kitcore.TaskGroup {
	ex := pg.ensureExtra()
	if ex.tasks == nil {
		ex.tasks = kitcore.NewTaskGroup(context.Background())
	}
	return ex.tasks
}

func (pg *Page) callAsync[Req, Resp any](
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
	pg.ensureTasks().Go("board-"+name, func(parentCtx context.Context) {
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

func boardSliceGet(s *state.App) *protocol.BoardSlice {
	if s == nil {
		return &protocol.BoardSlice{}
	}
	if s.Store != nil && s.Store.Board != nil {
		snap := s.Store.Board.Get()
		if s.Bridge != nil {
			if fresh := s.Bridge.Board(); fresh != nil && fresh.Seq >= snap.Seq {
				return fresh
			}
		}
		return &snap
	}
	if s.Bridge != nil {
		if b := s.Bridge.Board(); b != nil {
			return b
		}
	}
	return &protocol.BoardSlice{}
}

func boardSlicePeek(s *state.App) *protocol.BoardSlice {
	if s == nil {
		return &protocol.BoardSlice{}
	}
	if s.Store != nil && s.Store.Board != nil {
		snap := s.Store.Board.Peek()
		if s.Bridge != nil {
			if fresh := s.Bridge.Board(); fresh != nil && fresh.Seq >= snap.Seq {
				return fresh
			}
		}
		return &snap
	}
	if s.Bridge != nil {
		if b := s.Bridge.Board(); b != nil {
			return b
		}
	}
	return &protocol.BoardSlice{}
}

func sessionsSliceGet(s *state.App) *protocol.SessionsSlice {
	if s == nil {
		return nil
	}
	if s.Store != nil && s.Store.Sessions != nil {
		snap := s.Store.Sessions.Get()
		if s.Bridge != nil {
			if fresh := s.Bridge.Sessions(); fresh != nil && fresh.Seq >= snap.Seq {
				return fresh
			}
		}
		return &snap
	}
	if s.Bridge != nil {
		return s.Bridge.Sessions()
	}
	return nil
}

func sessionsSlicePeek(s *state.App) *protocol.SessionsSlice {
	if s == nil {
		return nil
	}
	if s.Store != nil && s.Store.Sessions != nil {
		snap := s.Store.Sessions.Peek()
		if s.Bridge != nil {
			if fresh := s.Bridge.Sessions(); fresh != nil && fresh.Seq >= snap.Seq {
				return fresh
			}
		}
		return &snap
	}
	if s.Bridge != nil {
		return s.Bridge.Sessions()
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
	pg.RepoFilter = repo
}

// SetScope opens a dashboard queue independently of earlier board filters.
func (pg *Page) SetScope(scope string) {
	if pg == nil {
		return
	}
	pg.ClearBoardFilters(nil)
	if scope == "review" {
		// Match the KPI count even if the board previously hid child issues.
		if look := pg.BoardLook(); look.Hierarchy != "all" || pg.DisplayConfig().Hierarchy == "root" {
			look.Hierarchy = "all"
			pg.SetBoardLook(nil, look)
		}
		pg.SetPulseFilter(nil, bizboard.PulseInReview)
		return
	}
	pg.Scope = scope
}

// SetDisplayOptions updates the filter popover and hide-closed toggles.
func (pg *Page) SetDisplayOptions(filterOpen, hideClosed bool) {
	if pg == nil {
		return
	}
	pg.HideClosed = hideClosed
	if ex := pg.ensureExtra(); ex.filterOpenSig != nil {
		ex.filterOpenSig.Set(filterOpen)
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

// SetHelpOpen opens or closes the Board shortcuts dialog and syncs its reactive signal.
func (pg *Page) SetHelpOpen(open bool) {
	ex := pg.ensureExtra()
	ex.kb.HelpOpen = open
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

func bumpSignal(sig *myui.Signal[uint64]) {
	if sig != nil {
		sig.Set(sig.Peek() + 1)
	}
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

func statusTone(st protocol.IssueStatus) design.TagTone {
	switch st {
	case protocol.IssueStatusDone:
		return design.TagToneOk
	case protocol.IssueStatusCanceled:
		return design.TagToneBad
	case protocol.IssueStatusInReview:
		return design.TagToneWait
	case protocol.IssueStatusInProgress, protocol.IssueStatusTodo:
		return design.TagToneInfo
	default:
		return design.TagToneNeutral
	}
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

func boolLabel(v bool, t, f string) string {
	if v {
		return t
	}
	return f
}
