package board

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/blockeditor"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func (pg *Page) shiftIssueScheduleDays(s *shell.Shell, iss protocol.Issue, deltaDays int64) {
	if s == nil || s.Bridge == nil || iss.Id == "" || deltaDays == 0 {
		return
	}
	const dayMs int64 = 86_400_000
	now := time.Now().UnixMilli()
	start := now
	if iss.StartAt != nil {
		start = int64(*iss.StartAt)
	} else if iss.CreatedAt > 0 {
		start = iss.CreatedAt
	}
	due := start + 2*dayMs
	if iss.DueAt != nil {
		due = int64(*iss.DueAt)
	}
	nextStart := protocol.JsNumber(start + deltaDays*dayMs)
	nextDue := protocol.JsNumber(due + deltaDays*dayMs)
	_, _ = s.Bridge.CallOptimistic(
		context.Background(),
		protocol.SliceKindBoard,
		fmt.Sprintf("board:sched:%s:%d", iss.Id, int64(nextStart)),
		fmt.Sprintf("Reschedule %s (%+dd)", iss.Id, deltaDays),
		protocol.EndpointIssueUpdate.Op(),
		protocol.IssueUpdateInput{
			Id:      string(iss.Id),
			StartAt: &nextStart,
			DueAt:   &nextDue,
		},
	)
	pg.boardState().bumpAll(s)
}

func (pg *Page) fetchIssueMeta(s *shell.Shell, issueID protocol.IssueId) (*protocol.IssueTimeline, *protocol.Changes) {
	var tlPtr *protocol.IssueTimeline
	if tl, err := shell.CallServer[protocol.IssueTimeline](context.Background(), s, protocol.EndpointIssueTimelineGet, protocol.IssueTimelineGetInput{Id: string(issueID)}); err == nil {
		tlPtr = &tl
	}
	var chPtr *protocol.Changes
	if ch, err := shell.CallServer[protocol.Changes](context.Background(), s, protocol.EndpointIssueDiffGet, protocol.IssueDiffGetInput{Id: string(issueID)}); err == nil {
		chPtr = &ch
	}
	return tlPtr, chPtr
}

func (pg *Page) ensureBoardCommentsLoaded(s *shell.Shell, issueID protocol.IssueId) {
	if s == nil || s.Bridge == nil || issueID == "" || !platform.IsAppRunning() {
		return
	}
	ex := pg.boardState()
	pg.extraMu.Lock()
	if ex.commentsLoaded[issueID] || ex.commentsLoading[issueID] {
		pg.extraMu.Unlock()
		return
	}
	if ex.tasks == nil {
		ex.tasks = kitcore.NewTaskGroup(context.Background())
	}
	ex.commentsLoading[issueID] = true
	tg := ex.tasks
	pg.extraMu.Unlock()

	tg.Go("board-comments-"+string(issueID), func(ctx context.Context) {
		callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		items, err := shell.CallServer[[]protocol.IssueComment](callCtx, s, protocol.EndpointIssueCommentList, protocol.IssueCommentListInput{Id: string(issueID)})
		pg.extraMu.Lock()
		delete(ex.commentsLoading, issueID)
		ex.commentsLoaded[issueID] = true
		if err == nil && len(items) > 0 {
			merged := make([]boardCommentItem, 0, len(items))
			for _, c := range items {
				author := strings.TrimSpace(c.Author.Id)
				if author == "" {
					author = "user"
				}
				merged = append(merged, boardCommentItem{
					Author: author,
					Text:   c.Body,
					At:     time.UnixMilli(c.CreatedAt),
				})
			}
			ex.localComments[issueID] = merged
		}
		pg.extraMu.Unlock()
		s.WakeFromBackground()
	})
}

func (pg *Page) ensureBoardIssueDetailsLoaded(s *shell.Shell, issueID protocol.IssueId) {
	if s == nil || s.Bridge == nil || issueID == "" || !platform.IsAppRunning() {
		return
	}
	ex := pg.boardState()
	pg.extraMu.Lock()
	if ex.loadingMeta[issueID] {
		pg.extraMu.Unlock()
		return
	}
	_, hasTL := ex.timelineByIssue[issueID]
	_, hasDiff := ex.diffByIssue[issueID]
	if hasTL && hasDiff {
		pg.extraMu.Unlock()
		return
	}
	if ex.tasks == nil {
		ex.tasks = kitcore.NewTaskGroup(context.Background())
	}
	ex.loadingMeta[issueID] = true
	tg := ex.tasks
	pg.extraMu.Unlock()

	tg.Go("board-issue-meta-"+string(issueID), func(_ context.Context) {
		tl, ch := pg.fetchIssueMeta(s, issueID)
		pg.extraMu.Lock()
		delete(ex.loadingMeta, issueID)
		if tl != nil {
			ex.timelineByIssue[issueID] = tl
		}
		if ch != nil {
			ex.diffByIssue[issueID] = ch
		}
		pg.extraMu.Unlock()
		if s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(func() { ex.bumpModalMeta(s) })
		} else {
			s.WakeFromBackground()
		}
	})
}

// LoadIssueDetails synchronously refreshes issue timeline and diff metadata for an issue.
func (pg *Page) LoadIssueDetails(s *shell.Shell, issueID protocol.IssueId) {
	if s == nil || s.Bridge == nil || issueID == "" {
		return
	}
	ex := pg.boardState()
	tl, ch := pg.fetchIssueMeta(s, issueID)
	pg.extraMu.Lock()
	if tl != nil {
		ex.timelineByIssue[issueID] = tl
	}
	if ch != nil {
		ex.diffByIssue[issueID] = ch
	}
	pg.extraMu.Unlock()
	ex.bumpModalMeta(s)
}

// LoadBoardTriage refreshes pending backlog triage suggestions via issue.triage.list.
func (pg *Page) LoadBoardTriage(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	ex := pg.boardState()
	if items, err := shell.CallServer[[]protocol.BacklogTriageSuggestion](context.Background(), s, protocol.EndpointIssueTriageList, struct{}{}); err == nil {
		pg.extraMu.Lock()
		ex.triageItems = items
		ex.triageLoaded = true
		pg.extraMu.Unlock()
		ex.bumpChrome(s)
	}
}

func (pg *Page) scheduleBoardTriageLoad(s *shell.Shell) {
	if s == nil || s.Bridge == nil || !platform.IsAppRunning() {
		return
	}
	ex := pg.boardState()
	pg.extraMu.Lock()
	if ex.triageLoaded || ex.triageLoading {
		pg.extraMu.Unlock()
		return
	}
	ex.triageLoading = true
	if ex.tasks == nil {
		ex.tasks = kitcore.NewTaskGroup(context.Background())
	}
	tg := ex.tasks
	pg.extraMu.Unlock()

	tg.Go("board-triage-list", func(_ context.Context) {
		items, err := shell.CallServer[[]protocol.BacklogTriageSuggestion](context.Background(), s, protocol.EndpointIssueTriageList, struct{}{})
		pg.extraMu.Lock()
		ex.triageLoading = false
		ex.triageLoaded = true
		if err == nil {
			ex.triageItems = items
		}
		pg.extraMu.Unlock()
		if s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(func() { ex.bumpChrome(s) })
		} else {
			s.WakeFromBackground()
		}
	})
}

// ConfirmBoardTriage applies a backlog triage suggestion via issue.triage.confirm.
func (pg *Page) ConfirmBoardTriage(s *shell.Shell, id string) {
	if s == nil || s.Bridge == nil || id == "" {
		return
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueTriageConfirm.Op(), protocol.BacklogTriageConfirmInput{Id: id})
	if err == nil {
		ex := pg.boardState()
		pg.extraMu.Lock()
		ex.triageItems = filterOutTriage(ex.triageItems, id)
		pg.extraMu.Unlock()
		ex.bumpChrome(s)
	}
}

// DismissBoardTriage dismisses a backlog triage suggestion via issue.triage.dismiss.
func (pg *Page) DismissBoardTriage(s *shell.Shell, id string) {
	if s == nil || s.Bridge == nil || id == "" {
		return
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueTriageDismiss.Op(), protocol.BacklogTriageDismissInput{Id: id})
	if err == nil {
		ex := pg.boardState()
		pg.extraMu.Lock()
		ex.triageItems = filterOutTriage(ex.triageItems, id)
		pg.extraMu.Unlock()
		ex.bumpChrome(s)
	}
}

// SwitchBoardMode preserves the selected/focused issue across Kanban/List/Schedule/Calendar switches & auto-scrolls (#028).
func (pg *Page) SwitchBoardMode(s *shell.Shell, nextMode string) {
	if nextMode == "" {
		nextMode = "kanban"
	}
	ex := pg.boardState()
	pg.mu.Lock()
	pg.Mode = nextMode
	sel := pg.SelectedIssueID
	pg.mu.Unlock()

	pg.extraMu.Lock()
	ux := ensureBoardUXLocked(ex)
	targetID := sel
	if targetID == "" {
		targetID = ex.kb.FocusedID
	}
	if targetID == "" {
		targetID = ux.lastActiveIssueID
	}
	if targetID != "" {
		ex.kb.FocusedID = targetID
		ux.lastActiveIssueID = targetID
	}
	pg.extraMu.Unlock()

	if s != nil && targetID != "" && s.Bridge != nil {
		if board := s.Bridge.Board(); board != nil {
			filtered, _ := pg.effectiveBoardSnap(s, board)
			pg.scrollBoardModeToIssue(s, nextMode, board, filtered, targetID)
		}
	}
	ex.bumpChrome(s)
}

func (pg *Page) scrollBoardModeToIssue(s *shell.Shell, mode string, board *protocol.BoardSlice, filtered []protocol.Issue, targetID protocol.IssueId) {
	if s == nil || targetID == "" || len(filtered) == 0 {
		return
	}
	switch mode {
	case "kanban":
		var targetLane protocol.IssueStatus
		for _, iss := range filtered {
			if iss.Id == targetID {
				targetLane = normalizeBoardStatus(iss.Status)
				break
			}
		}
		if targetLane == "" {
			return
		}
		laneIdx := 0
		for _, iss := range filtered {
			if normalizeBoardStatus(iss.Status) != targetLane {
				continue
			}
			if iss.Id == targetID {
				s.ScrollState("board:lane:"+string(targetLane)).ScrollTo(0, float32(laneIdx)*108)
				return
			}
			laneIdx++
		}
	case "list":
		grouped := make(map[protocol.IssueStatus][]protocol.Issue, len(boardColumns))
		for _, iss := range filtered {
			grouped[normalizeBoardStatus(iss.Status)] = append(grouped[normalizeBoardStatus(iss.Status)], iss)
		}
		y := float32(0)
		for _, col := range boardColumns {
			colIssues := grouped[col.Status]
			if len(colIssues) == 0 {
				continue
			}
			y += 28
			for _, iss := range colIssues {
				if iss.Id == targetID {
					s.ScrollState("board:list").ScrollTo(0, max(0, y-40))
					return
				}
				y += 40
			}
			y += 14
		}
	case "schedule":
		for i, iss := range filtered {
			if iss.Id == targetID {
				s.ScrollState("board:schedule").ScrollTo(0, float32(i)*56)
				return
			}
		}
	case "calendar":
		byDay := make(map[string][]protocol.Issue)
		var dayKeys []string
		for _, iss := range filtered {
			if d := issueCompactDate(iss, board); d != "" {
				if _, ok := byDay[d]; !ok {
					dayKeys = append(dayKeys, d)
				}
				byDay[d] = append(byDay[d], iss)
			}
		}
		slices.Sort(dayKeys)
		y := float32(0)
		for _, dk := range dayKeys {
			y += 32
			for _, iss := range byDay[dk] {
				if iss.Id == targetID {
					s.ScrollState("board:calendar").ScrollTo(0, max(0, y-32))
					return
				}
				y += 44
			}
			y += 16
		}
	}
}

func (pg *Page) activeBoardFilterTags(s *shell.Shell) []string {
	var tags []string
	if pg.Filter != nil {
		if q := strings.TrimSpace(pg.Filter.Peek()); q != "" {
			tags = append(tags, s.Text("搜索: "+q, "Search: "+q))
		}
	}
	pg.mu.RLock()
	scope, repo := pg.Scope, pg.RepoFilter
	pg.mu.RUnlock()
	switch scope {
	case "active":
		tags = append(tags, locales.BoardActive())
	case "backlog":
		tags = append(tags, locales.BoardBacklog())
	case "closed":
		tags = append(tags, locales.BoardClosed())
	}
	if pulse := pg.PulseFilter(); pulse != "" && pulse != bizboard.PulseAll {
		tags = append(tags, bizboard.PulseLabel(pulse))
	}
	if repo != "" {
		tags = append(tags, s.Text("仓库: "+repo, "Repo: "+repo))
	}
	return tags
}

// ClearBoardFilters resets search query, scope, pulse, and repository filter in one click (#079).
func (pg *Page) ClearBoardFilters(s *shell.Shell) {
	if pg.Filter != nil {
		pg.Filter.Set("")
	}
	pg.mu.Lock()
	pg.Scope = "all"
	pg.RepoFilter = ""
	pg.mu.Unlock()
	ex := pg.boardState()
	pg.extraMu.Lock()
	ensureBoardExtLocked(ex).pulseFilter = bizboard.PulseAll
	pg.extraMu.Unlock()
	ex.bumpChrome(s)
}

// StartIssueInProjects opens a preview. Only execution can change an issue's stage.
func (pg *Page) StartIssueInProjects(s *shell.Shell, iss protocol.Issue) {
	if s == nil || iss.Id == "" {
		return
	}
	if pg.OnStartIssueInProjects != nil {
		pg.OnStartIssueInProjects(s, iss)
		return
	}
	s.Navigate(string(shell.RouteProjects))
}

type boardLightboxState struct {
	Open    bool
	BlockID string
	Src     string
	Caption string
}

type boardReopenState struct {
	Open         bool
	IssueID      protocol.IssueId
	IssueTitle   string
	TargetStatus protocol.IssueStatus
}

type boardImpactPreviewState struct {
	Open         bool
	Title        string
	Danger       bool
	ConfirmLabel string
	Preview      protocol.Preview
	OnConfirm    func()
}

type boardRichCreateState struct {
	Priority         protocol.Priority
	Status           protocol.IssueStatus
	Repo             string
	Owner            *protocol.ActorRef
	Parent           protocol.IssueId
	Tags             []string
	StartAt          *int64
	DueAt            *int64
	AcceptancePreset protocol.AcceptancePreset
	AttachmentIDs    []string
	AttachmentNames  []string
	Expanded         bool
}

type boardExtState struct {
	// I1: Materialized body note doc blocks, suggestions & acceptance rows.
	bodyDocBlocks       map[protocol.NoteId][]protocol.DocBlock
	bodyDocHash         map[protocol.NoteId]string
	bodyDocLoaded       map[protocol.NoteId]bool
	bodyDocLoading      map[protocol.NoteId]bool
	bodySuggestions     map[protocol.NoteId][]protocol.Suggestion
	bodyComments        map[protocol.NoteId][]protocol.NoteCommentThread
	bodyPresences       map[protocol.NoteId][]protocol.NotePresence
	bodyCommentRailOpen bool
	bodyCommentRailTab  blockeditor.CommentRailTab
	bodyActiveCommentID string
	bodyCommentDraft    *blockeditor.PendingCommentDraft
	bodyCommentDraftSig *myui.Signal[string]
	bodyCommentReplySig *myui.Signal[string]
	bodyBlockBounds     *blockeditor.BlockBoundsRegistry
	bodyPendingCaret    int
	bodyEditBlockID     string
	bodyVisibleNote     protocol.NoteId
	bodyEditNoteID      protocol.NoteId
	bodyCancelSave      func()
	bodyFailed          map[protocol.NoteId]bool
	bodyLoadFailed      map[protocol.NoteId]bool
	bodySlash           *bodyCommand
	bodyEditDraft       *myui.Signal[string]
	bodySelectedIDs     map[string]bool
	acceptanceRows      map[protocol.NoteId][]bizboard.AcceptanceRow
	acceptanceFilter    string
	acceptanceDocRaw    map[protocol.NoteId]note.BaseDocument

	// I3: Extra backend endpoints data per issue.
	githubByIssue       map[protocol.IssueId][]protocol.GitHubRef
	historyByIssue      map[protocol.IssueId]*protocol.IssueHistory
	runsByIssue         map[protocol.IssueId][]protocol.Run
	conversationByIssue map[protocol.IssueId]string
	rawCommentsByIssue  map[protocol.IssueId][]protocol.IssueComment
	extraLoaded         map[protocol.IssueId]bool
	extraLoading        map[protocol.IssueId]bool

	// I2 / I4: UI chrome & dialog state.
	displayConfig bizboard.DisplayConfig
	pulseFilter   bizboard.PulseFilter
	calendarYear  int
	calendarMonth time.Month
	reopen        boardReopenState
	impactPreview boardImpactPreviewState
	lightbox      boardLightboxState
	richCreate    boardRichCreateState
	parity        *boardParityState
}

func ensureBoardExtLocked(ex *boardUIState) *boardExtState {
	if ex.ext == nil {
		ex.ext = &boardExtState{
			bodyDocBlocks:       make(map[protocol.NoteId][]protocol.DocBlock),
			bodyDocHash:         make(map[protocol.NoteId]string),
			bodyDocLoaded:       make(map[protocol.NoteId]bool),
			bodyDocLoading:      make(map[protocol.NoteId]bool),
			bodySuggestions:     make(map[protocol.NoteId][]protocol.Suggestion),
			bodyComments:        make(map[protocol.NoteId][]protocol.NoteCommentThread),
			bodyPresences:       make(map[protocol.NoteId][]protocol.NotePresence),
			bodyCommentDraftSig: myui.NewSignal(""),
			bodyCommentReplySig: myui.NewSignal(""),
			bodyBlockBounds:     blockeditor.NewBlockBoundsRegistry(),
			bodyPendingCaret:    -1,
			bodyFailed:          make(map[protocol.NoteId]bool),
			bodyLoadFailed:      make(map[protocol.NoteId]bool),
			bodyEditDraft:       myui.NewSignal(""),
			bodySelectedIDs:     make(map[string]bool),
			acceptanceRows:      make(map[protocol.NoteId][]bizboard.AcceptanceRow),
			acceptanceFilter:    "all",
			acceptanceDocRaw:    make(map[protocol.NoteId]note.BaseDocument),
			githubByIssue:       make(map[protocol.IssueId][]protocol.GitHubRef),
			historyByIssue:      make(map[protocol.IssueId]*protocol.IssueHistory),
			runsByIssue:         make(map[protocol.IssueId][]protocol.Run),
			conversationByIssue: make(map[protocol.IssueId]string),
			rawCommentsByIssue:  make(map[protocol.IssueId][]protocol.IssueComment),
			extraLoaded:         make(map[protocol.IssueId]bool),
			extraLoading:        make(map[protocol.IssueId]bool),
			displayConfig: bizboard.DisplayConfig{
				GroupBy:    "status",
				Hierarchy:  "all",
				ShowClosed: true,
			},
			pulseFilter: bizboard.PulseAll,
			richCreate: boardRichCreateState{
				Priority: protocol.PriorityMedium,
				Status:   protocol.IssueStatusTodo,
			},
		}
	}
	return ex.ext
}

func (pg *Page) getExt() *boardExtState {
	ex := pg.boardState()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return ensureBoardExtLocked(ex)
}

// DisplayConfig returns the current Board/List display preferences.
func (pg *Page) DisplayConfig() bizboard.DisplayConfig {
	ex := pg.boardState()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return ensureBoardExtLocked(ex).displayConfig
}

// SetDisplayConfig updates Board/List display preferences (GroupBy, Hierarchy, ShowClosed).
func (pg *Page) SetDisplayConfig(s *shell.Shell, cfg bizboard.DisplayConfig) {
	if cfg.GroupBy == "" {
		cfg.GroupBy = "status"
	}
	if cfg.Hierarchy == "" {
		cfg.Hierarchy = "all"
	}
	ex := pg.boardState()
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	ext.displayConfig = cfg
	pg.extraMu.Unlock()
	pg.mu.Lock()
	pg.HideClosed = !cfg.ShowClosed
	pg.mu.Unlock()
	ex.bumpChrome(s)
}

// PulseFilter returns the active PulseBar filter preset.
func (pg *Page) PulseFilter() bizboard.PulseFilter {
	ex := pg.boardState()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return ensureBoardExtLocked(ex).pulseFilter
}

// SetPulseFilter switches the active PulseBar filter preset.
func (pg *Page) SetPulseFilter(s *shell.Shell, next bizboard.PulseFilter) {
	if next == "" {
		next = bizboard.PulseAll
	}
	ex := pg.boardState()
	pg.extraMu.Lock()
	ensureBoardExtLocked(ex).pulseFilter = next
	pg.extraMu.Unlock()
	ex.bumpChrome(s)
}

// LoadIssueBodyDoc synchronously fetches structure/doc.json, open suggestions, and acceptance rows for iss.
func (pg *Page) LoadIssueBodyDoc(s *shell.Shell, iss protocol.Issue) {
	if s == nil || s.Bridge == nil || iss.Id == "" {
		return
	}
	pg.fetchIssueBodyDoc(s, iss)
	pg.boardState().bumpModalMeta(s)
}

func (pg *Page) fetchIssueBodyDoc(s *shell.Shell, iss protocol.Issue) {
	ex := pg.boardState()
	bodyID := iss.BodyNoteId
	if !isSyntheticBodyNoteID(iss.Id, bodyID) {
		fc, err := shell.CallServer[protocol.NoteFileContent](context.Background(), s, protocol.EndpointNoteFileGet, protocol.NoteFileGetRequest{ID: bodyID, Path: note.DocFilePath})
		doc, parseErr := note.ParseDocDocument(fc.Content)
		if err != nil || parseErr != nil {
			pg.extraMu.Lock()
			ensureBoardExtLocked(ex).bodyLoadFailed[bodyID] = true
			pg.extraMu.Unlock()
			return
		}
		var sugs []protocol.Suggestion
		if all, err := shell.CallServer[[]protocol.Suggestion](context.Background(), s, protocol.EndpointNoteSuggestionList, protocol.NoteSuggestionListInput{
			ID: bodyID,
		}); err == nil {
			for _, sg := range all {
				if sg.Status == protocol.SuggestionStatusOpen {
					sugs = append(sugs, sg)
				}
			}
		}
		var comments []protocol.NoteCommentThread
		if list, err := shell.CallServer[[]protocol.NoteCommentThread](context.Background(), s, protocol.EndpointNoteCommentList, protocol.NoteCommentListInput{
			ID: bodyID,
		}); err == nil {
			comments = list
		}
		var presences []protocol.NotePresence
		if peers, err := shell.CallServer[[]protocol.NotePresence](context.Background(), s, protocol.EndpointNotePresenceList, protocol.NotePresenceFollowRequest{
			ID: bodyID,
		}); err == nil {
			presences = peers
		}
		pg.extraMu.Lock()
		ext := ensureBoardExtLocked(ex)
		delete(ext.bodyLoadFailed, bodyID)
		if !ext.bodyFailed[bodyID] {
			ext.bodyDocBlocks[bodyID] = doc.Blocks
			ext.bodyDocHash[bodyID] = fc.Hash
			ext.bodyDocLoaded[bodyID] = true
		}
		ext.bodySuggestions[bodyID] = sugs
		ext.bodyComments[bodyID] = comments
		ext.bodyPresences[bodyID] = presences
		pg.extraMu.Unlock()
	}

	if iss.AcceptanceNoteId != nil && *iss.AcceptanceNoteId != "" {
		accID := *iss.AcceptanceNoteId
		if fc, err := shell.CallServer[protocol.NoteFileContent](context.Background(), s, protocol.EndpointNoteFileGet, protocol.NoteFileGetRequest{
			ID:   accID,
			Path: note.BaseFilePath,
		}); err == nil {
			if baseDoc, parseErr := note.ParseBaseDocument(fc.Content); parseErr == nil {
				rows := extractAcceptanceRowsFromBase(baseDoc)
				pg.extraMu.Lock()
				ext := ensureBoardExtLocked(ex)
				ext.acceptanceDocRaw[accID] = baseDoc
				ext.acceptanceRows[accID] = rows
				pg.extraMu.Unlock()
			}
		}
	}
}

func (pg *Page) ensureIssueBodyDocLoaded(s *shell.Shell, iss protocol.Issue) {
	if s == nil || s.Bridge == nil || iss.Id == "" || !platform.IsAppRunning() {
		return
	}
	bodyID := iss.BodyNoteId
	hasBody := !isSyntheticBodyNoteID(iss.Id, bodyID)
	hasAcc := iss.AcceptanceNoteId != nil && *iss.AcceptanceNoteId != ""
	if !hasBody && !hasAcc {
		return
	}
	ex := pg.boardState()
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	if hasBody {
		ext.bodyVisibleNote = bodyID
	}
	if hasBody && (ext.bodyDocLoaded[bodyID] || ext.bodyDocLoading[bodyID]) {
		pg.extraMu.Unlock()
		return
	}
	if hasBody {
		delete(ext.bodyLoadFailed, bodyID)
		ext.bodyDocLoading[bodyID] = true
	}
	if ex.tasks == nil {
		ex.tasks = kitcore.NewTaskGroup(context.Background())
	}
	tg := ex.tasks
	pg.extraMu.Unlock()

	issCopy := iss
	tg.Go("board-body-doc-"+string(iss.Id), func(_ context.Context) {
		pg.fetchIssueBodyDoc(s, issCopy)
		pg.extraMu.Lock()
		if hasBody {
			delete(ensureBoardExtLocked(ex).bodyDocLoading, bodyID)
		}
		pg.extraMu.Unlock()
		if s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(func() { ex.bumpModalMeta(s) })
		} else {
			s.WakeFromBackground()
		}
	})
}

// LoadIssueDetail synchronously loads GitHub refs, history, runs, linked conversation, and raw comments for issueID.
func (pg *Page) LoadIssueDetail(s *shell.Shell, issueID protocol.IssueId) {
	if s == nil || s.Bridge == nil || issueID == "" {
		return
	}
	pg.fetchIssueDetail(s, issueID)
	pg.boardState().bumpModalMeta(s)
}

func (pg *Page) fetchIssueDetail(s *shell.Shell, issueID protocol.IssueId) {
	ex := pg.boardState()

	var matchedHistory *protocol.IssueHistory
	if list, err := shell.CallServer[[]protocol.IssueHistory](context.Background(), s, protocol.EndpointIssueHistoryList, struct{}{}); err == nil {
		for i := range list {
			if list[i].Issue.Id == issueID {
				h := list[i]
				matchedHistory = &h
				break
			}
		}
	}

	rawComments, _ := shell.CallServer[[]protocol.IssueComment](context.Background(), s, protocol.EndpointIssueCommentList, protocol.IssueCommentListInput{Id: string(issueID)})

	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	if matchedHistory != nil {
		ext.historyByIssue[issueID] = matchedHistory
	}
	if len(rawComments) > 0 {
		ext.rawCommentsByIssue[issueID] = rawComments
	}
	ext.extraLoaded[issueID] = true
	pg.extraMu.Unlock()
}

func (pg *Page) ensureIssueExtraLoaded(s *shell.Shell, issueID protocol.IssueId) {
	if s == nil || s.Bridge == nil || issueID == "" || !platform.IsAppRunning() {
		return
	}
	ex := pg.boardState()
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	if ext.extraLoaded[issueID] || ext.extraLoading[issueID] {
		pg.extraMu.Unlock()
		return
	}
	ext.extraLoading[issueID] = true
	if ex.tasks == nil {
		ex.tasks = kitcore.NewTaskGroup(context.Background())
	}
	tg := ex.tasks
	pg.extraMu.Unlock()

	tg.Go("board-issue-extra-"+string(issueID), func(_ context.Context) {
		pg.fetchIssueDetail(s, issueID)
		pg.extraMu.Lock()
		delete(ensureBoardExtLocked(ex).extraLoading, issueID)
		pg.extraMu.Unlock()
		if s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(func() { ex.bumpModalMeta(s) })
		} else {
			s.WakeFromBackground()
		}
	})
}

func extractAcceptanceRowsFromBase(doc note.BaseDocument) []bizboard.AcceptanceRow {
	if len(doc.Sheets) == 0 {
		return nil
	}
	sheet := doc.Sheets[0]
	var titleCol, resultCol, proofCol, reviewerCol string
	for _, col := range sheet.Columns {
		low := strings.ToLower(col.ID + " " + col.Name)
		switch {
		case titleCol == "" && (strings.Contains(low, "criterion") || strings.Contains(low, "title") || strings.Contains(low, "name") || strings.Contains(low, "standard")):
			titleCol = col.ID
		case resultCol == "" && (strings.Contains(low, "result") || strings.Contains(low, "status") || strings.Contains(low, "pass")):
			resultCol = col.ID
		case proofCol == "" && (strings.Contains(low, "proof") || strings.Contains(low, "evidence") || strings.Contains(low, "note")):
			proofCol = col.ID
		case reviewerCol == "" && (strings.Contains(low, "reviewer") || strings.Contains(low, "owner") || strings.Contains(low, "agent")):
			reviewerCol = col.ID
		}
	}
	rows := make([]bizboard.AcceptanceRow, 0, len(sheet.Rows))
	for _, r := range sheet.Rows {
		row := bizboard.AcceptanceRow{
			ID:     r.ID,
			Title:  baseCellString(r.Cells[titleCol]),
			Result: protocol.AcceptanceResultPending,
		}
		if row.Title == "" {
			for _, v := range r.Cells {
				if s := baseCellString(v); s != "" {
					row.Title = s
					break
				}
			}
		}
		if resStr := baseCellString(r.Cells[resultCol]); resStr != "" {
			if parsed, ok := protocol.ParseAcceptanceResult(strings.ToLower(strings.TrimSpace(resStr))); ok {
				row.Result = parsed
			}
		}
		if proofCol != "" {
			row.Proof = baseCellString(r.Cells[proofCol])
		}
		if reviewerCol != "" {
			row.Reviewer = baseCellString(r.Cells[reviewerCol])
		}
		rows = append(rows, row)
	}
	return rows
}

func baseCellString(cell protocol.BaseCellValue) string {
	if cell.Text != "" {
		return cell.Text
	}
	if len(cell.Strings) > 0 {
		return strings.Join(cell.Strings, ", ")
	}
	if cell.AgentId != "" {
		return cell.AgentId
	}
	return ""
}
