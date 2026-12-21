package board

import (
	"context"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/blockeditor"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
)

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
	pulseFilter   bizboard.PulseFilter
	calendarYear  int
	calendarMonth time.Month
	reopen        boardReopenState
	impactPreview boardImpactPreviewState
	lightbox      boardLightboxState
	richCreate    boardRichCreateState
	parity        *boardParityState
}

func ensureBoardExt(ex *boardExtraState) *boardExtState {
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
			pulseFilter:         bizboard.PulseAll,
			richCreate: boardRichCreateState{
				Priority: protocol.PriorityMedium,
				Status:   protocol.IssueStatusTodo,
			},
		}
	}
	return ex.ext
}

func (pg *Page) getExt() *boardExtState {
	return ensureBoardExt(pg.ensureExtra())
}

// DisplayConfig derives Board/List display preferences from the canonical BoardLook and HideClosed.
func (pg *Page) DisplayConfig() bizboard.DisplayConfig {
	look := ensureBoardParity(pg.ensureExtra()).look
	groupBy := "status"
	if look.GroupBy != "" && look.GroupBy != "none" {
		if look.GroupBy == "owner" || look.GroupBy == "agent" {
			groupBy = "assignee"
		} else {
			groupBy = look.GroupBy
		}
	}
	hierarchy := "all"
	if look.Hierarchy == "top_level" {
		hierarchy = "root"
	}
	return bizboard.DisplayConfig{
		GroupBy:    groupBy,
		Hierarchy:  hierarchy,
		ShowClosed: !pg.HideClosed,
	}
}

// SetDisplayConfig updates the canonical BoardLook and HideClosed from DisplayConfig preferences.
func (pg *Page) SetDisplayConfig(s *state.App, cfg bizboard.DisplayConfig) {
	ex := pg.ensureExtra()
	ps := ensureBoardParity(ex)
	switch cfg.GroupBy {
	case "", "status":
		ps.look.GroupBy = "none"
	case "assignee":
		ps.look.GroupBy = "agent"
	default:
		ps.look.GroupBy = cfg.GroupBy
	}
	if cfg.Hierarchy == "root" {
		ps.look.Hierarchy = "top_level"
	} else {
		ps.look.Hierarchy = "all"
	}
	pg.HideClosed = !cfg.ShowClosed
	ex.bumpChrome(s)
}

// PulseFilter returns the active PulseBar filter preset.
func (pg *Page) PulseFilter() bizboard.PulseFilter {
	return ensureBoardExt(pg.ensureExtra()).pulseFilter
}

// SetPulseFilter switches the active PulseBar filter preset.
func (pg *Page) SetPulseFilter(s *state.App, next bizboard.PulseFilter) {
	if next == "" {
		next = bizboard.PulseAll
	}
	ex := pg.ensureExtra()
	ensureBoardExt(ex).pulseFilter = next
	ex.bumpChrome(s)
}

type bodyDocFetchResult struct {
	hasBody    bool
	bodyFailed bool
	blocks     []protocol.DocBlock
	hash       string
	sugs       []protocol.Suggestion
	comments   []protocol.NoteCommentThread
	presences  []protocol.NotePresence

	hasAcc  bool
	baseDoc note.BaseDocument
	accRows []bizboard.AcceptanceRow
}

func fetchIssueBodyDocData(ctx context.Context, s *state.App, iss protocol.Issue) bodyDocFetchResult {
	var res bodyDocFetchResult
	bodyID := iss.BodyNoteId
	if !isSyntheticBodyNoteID(iss.Id, bodyID) {
		res.hasBody = true
		fc, err := s.Bridge.Call(ctx, protocol.OpNoteFileGet, protocol.NoteFileGetRequest{ID: bodyID, Path: note.DocFilePath})
		doc, parseErr := note.ParseDocDocument(fc.Content)
		if err != nil || parseErr != nil {
			res.bodyFailed = true
			return res
		}
		res.blocks = doc.Blocks
		res.hash = fc.Hash
		if all, err := s.Bridge.Call(ctx, protocol.OpNoteSuggestionList, protocol.NoteSuggestionListInput{
			ID: bodyID,
		}); err == nil {
			for _, sg := range all {
				if sg.Status == protocol.SuggestionStatusOpen {
					res.sugs = append(res.sugs, sg)
				}
			}
		}
		if list, err := s.Bridge.Call(ctx, protocol.OpNoteCommentList, protocol.NoteCommentListInput{
			ID: bodyID,
		}); err == nil {
			res.comments = list
		}
		if peers, err := s.Bridge.Call(ctx, protocol.OpNotePresenceList, protocol.NotePresenceFollowRequest{
			ID: bodyID,
		}); err == nil {
			res.presences = peers
		}
	}

	if iss.AcceptanceNoteId != nil && *iss.AcceptanceNoteId != "" {
		accID := *iss.AcceptanceNoteId
		if fc, err := s.Bridge.Call(ctx, protocol.OpNoteFileGet, protocol.NoteFileGetRequest{
			ID:   accID,
			Path: note.BaseFilePath,
		}); err == nil {
			if baseDoc, parseErr := note.ParseBaseDocument(fc.Content); parseErr == nil {
				res.hasAcc = true
				res.baseDoc = baseDoc
				res.accRows = extractAcceptanceRowsFromBase(baseDoc)
			}
		}
	}
	return res
}

func applyIssueBodyDocResult(ex *boardExtraState, iss protocol.Issue, res bodyDocFetchResult) {
	ext := ensureBoardExt(ex)
	if res.hasBody {
		bodyID := iss.BodyNoteId
		if res.bodyFailed {
			ext.bodyLoadFailed[bodyID] = true
			return
		}
		delete(ext.bodyLoadFailed, bodyID)
		if !ext.bodyFailed[bodyID] {
			ext.bodyDocBlocks[bodyID] = res.blocks
			ext.bodyDocHash[bodyID] = res.hash
			ext.bodyDocLoaded[bodyID] = true
		}
		ext.bodySuggestions[bodyID] = res.sugs
		ext.bodyComments[bodyID] = res.comments
		ext.bodyPresences[bodyID] = res.presences
	}
	if res.hasAcc && iss.AcceptanceNoteId != nil && *iss.AcceptanceNoteId != "" {
		accID := *iss.AcceptanceNoteId
		ext.acceptanceDocRaw[accID] = res.baseDoc
		ext.acceptanceRows[accID] = res.accRows
	}
}

func (pg *Page) loadIssueBodyDoc(s *state.App, iss protocol.Issue) {
	if s == nil || s.Bridge == nil || iss.Id == "" {
		return
	}
	ex := pg.ensureExtra()
	bodyID := iss.BodyNoteId
	hasBody := !isSyntheticBodyNoteID(iss.Id, bodyID)
	if !s.IsLiveUI() {
		res := fetchIssueBodyDocData(context.Background(), s, iss)
		applyIssueBodyDocResult(ex, iss, res)
		ex.bumpModalMeta(s)
		return
	}
	ext := ensureBoardExt(ex)
	if hasBody {
		if ext.bodyDocLoading[bodyID] {
			return
		}
		delete(ext.bodyLoadFailed, bodyID)
		ext.bodyDocLoading[bodyID] = true
	}
	issCopy := iss
	pg.ensureTasks().Go("board-body-doc-"+string(iss.Id), func(ctx context.Context) {
		callCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		res := fetchIssueBodyDocData(callCtx, s, issCopy)
		cancel()
		s.UpdateOnMain(func() {
			applyIssueBodyDocResult(ex, issCopy, res)
			if hasBody {
				delete(ensureBoardExt(ex).bodyDocLoading, bodyID)
			}
			ex.bumpModalMeta(s)
		})
	})
}

// LoadIssueBodyDoc fetches structure/doc.json, open suggestions, and acceptance rows via the shared loader.
func (pg *Page) LoadIssueBodyDoc(s *state.App, iss protocol.Issue) {
	pg.loadIssueBodyDoc(s, iss)
}

func (pg *Page) ensureIssueBodyDocLoaded(s *state.App, iss protocol.Issue) {
	if s == nil || s.Bridge == nil || iss.Id == "" || !s.IsLiveUI() {
		return
	}
	bodyID := iss.BodyNoteId
	hasBody := !isSyntheticBodyNoteID(iss.Id, bodyID)
	hasAcc := iss.AcceptanceNoteId != nil && *iss.AcceptanceNoteId != ""
	if !hasBody && !hasAcc {
		return
	}
	ext := ensureBoardExt(pg.ensureExtra())
	if hasBody {
		ext.bodyVisibleNote = bodyID
		if ext.bodyDocLoaded[bodyID] || ext.bodyDocLoading[bodyID] {
			return
		}
	}
	pg.loadIssueBodyDoc(s, iss)
}

type issueExtraFetchResult struct {
	history     *protocol.IssueHistory
	rawComments []protocol.IssueComment
}

func fetchIssueExtraData(ctx context.Context, s *state.App, issueID protocol.IssueId) issueExtraFetchResult {
	var res issueExtraFetchResult
	if list, err := s.Bridge.Call(ctx, protocol.OpIssueHistoryList, protocol.NoInput{}); err == nil {
		for i := range list {
			if list[i].Issue.Id == issueID {
				h := list[i]
				res.history = &h
				break
			}
		}
	}
	if comments, err := s.Bridge.Call(ctx, protocol.OpIssueCommentList, protocol.IssueCommentListInput{Id: string(issueID)}); err == nil {
		res.rawComments = comments
	}
	return res
}

func applyIssueExtraResult(ex *boardExtraState, issueID protocol.IssueId, res issueExtraFetchResult) {
	ext := ensureBoardExt(ex)
	if res.history != nil {
		ext.historyByIssue[issueID] = res.history
	}
	if len(res.rawComments) > 0 {
		ext.rawCommentsByIssue[issueID] = res.rawComments
	}
	ext.extraLoaded[issueID] = true
}

func (pg *Page) loadIssueExtra(s *state.App, issueID protocol.IssueId) {
	if s == nil || s.Bridge == nil || issueID == "" {
		return
	}
	ex := pg.ensureExtra()
	if !s.IsLiveUI() {
		res := fetchIssueExtraData(context.Background(), s, issueID)
		applyIssueExtraResult(ex, issueID, res)
		ex.bumpModalMeta(s)
		return
	}
	ext := ensureBoardExt(ex)
	if ext.extraLoading[issueID] {
		return
	}
	ext.extraLoading[issueID] = true
	pg.ensureTasks().Go("board-issue-extra-"+string(issueID), func(ctx context.Context) {
		callCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		res := fetchIssueExtraData(callCtx, s, issueID)
		cancel()
		s.UpdateOnMain(func() {
			applyIssueExtraResult(ex, issueID, res)
			delete(ensureBoardExt(ex).extraLoading, issueID)
			ex.bumpModalMeta(s)
		})
	})
}

// LoadIssueExtra loads GitHub refs, history, runs, linked conversation, and raw comments via the shared loader.
func (pg *Page) LoadIssueExtra(s *state.App, issueID protocol.IssueId) {
	pg.loadIssueExtra(s, issueID)
}

func (pg *Page) ensureIssueExtraLoaded(s *state.App, issueID protocol.IssueId) {
	if s == nil || s.Bridge == nil || issueID == "" || !s.IsLiveUI() {
		return
	}
	ext := ensureBoardExt(pg.ensureExtra())
	if ext.extraLoaded[issueID] || ext.extraLoading[issueID] {
		return
	}
	pg.loadIssueExtra(s, issueID)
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
