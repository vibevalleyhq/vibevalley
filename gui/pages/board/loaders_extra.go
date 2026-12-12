package board

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/blockeditor"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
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
	bodyDocBlocks     map[protocol.NoteId][]protocol.DocBlock
	bodyDocHash       map[protocol.NoteId]string
	bodyDocLoaded     map[protocol.NoteId]bool
	bodyDocLoading    map[protocol.NoteId]bool
	bodySuggestions     map[protocol.NoteId][]protocol.Suggestion
	bodyComments        map[protocol.NoteId][]protocol.NoteCommentThread
	bodyPresences       map[protocol.NoteId][]protocol.NotePresence
	bodyCommentRailOpen bool
	bodyCommentRailTab  blockeditor.CommentRailTab
	bodyActiveCommentID string
	bodyCommentDraft    *blockeditor.PendingCommentDraft
	bodyCommentDraftSig *myui.Signal[string]
	bodyCommentReplySig *myui.Signal[string]
	bodyNextCommentSeq  int
	bodyBlockBounds     *blockeditor.BlockBoundsRegistry
	bodyPendingCaret    int
	bodyEditBlockID     string
	bodyEditDraft     *myui.Signal[string]
	bodySelectedIDs   map[string]bool
	acceptanceRows    map[protocol.NoteId][]bizboard.AcceptanceRow
	acceptanceFilter  string
	acceptanceDocRaw  map[protocol.NoteId]note.BaseDocument
	evidenceRowDraft  *myui.Signal[string]
	evidenceSide      protocol.EvidenceSide
	evidencePathDraft *myui.Signal[string]

	// I3: Extra backend endpoints data per issue.
	githubByIssue       map[protocol.IssueId][]protocol.GitHubRef
	historyByIssue      map[protocol.IssueId]*protocol.IssueHistory
	runsByIssue         map[protocol.IssueId][]protocol.Run
	conversationByIssue map[protocol.IssueId]string
	rawCommentsByIssue  map[protocol.IssueId][]protocol.IssueComment
	extraLoaded         map[protocol.IssueId]bool
	extraLoading        map[protocol.IssueId]bool

	// I2 / I4: UI chrome & dialog state.
	displayConfig   bizboard.DisplayConfig
	pulseFilter     bizboard.PulseFilter
	calendarYear    int
	calendarMonth   time.Month
	reopen          boardReopenState
	impactPreview   boardImpactPreviewState
	lightbox        boardLightboxState
	richCreate      boardRichCreateState
	parity          *boardParityState
}

func ensureBoardExtLocked(ex *boardExtraState) *boardExtState {
	if ex.ext == nil {
		now := time.Now().UTC()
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
			bodyEditDraft:       myui.NewSignal(""),
			bodySelectedIDs:     make(map[string]bool),
			acceptanceRows:      make(map[protocol.NoteId][]bizboard.AcceptanceRow),
			acceptanceFilter:    "all",
			acceptanceDocRaw:    make(map[protocol.NoteId]note.BaseDocument),
			evidenceRowDraft:    myui.NewSignal(""),
			evidenceSide:        protocol.EvidenceSideAfter,
			evidencePathDraft:   myui.NewSignal(""),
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
			pulseFilter:   bizboard.PulseAll,
			calendarYear:  now.Year(),
			calendarMonth: now.Month(),
			richCreate: boardRichCreateState{
				Priority: protocol.PriorityMedium,
				Status:   protocol.IssueStatusTodo,
			},
		}
	}
	return ex.ext
}

func (pg *Page) getExt() *boardExtState {
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return ensureBoardExtLocked(ex)
}

// DisplayConfig returns the current Board/List display preferences.
func (pg *Page) DisplayConfig() bizboard.DisplayConfig {
	ex := pg.ensureExtra()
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
	ex := pg.ensureExtra()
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
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return ensureBoardExtLocked(ex).pulseFilter
}

// SetPulseFilter switches the active PulseBar filter preset.
func (pg *Page) SetPulseFilter(s *shell.Shell, next bizboard.PulseFilter) {
	if next == "" {
		next = bizboard.PulseAll
	}
	ex := pg.ensureExtra()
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
	pg.ensureExtra().bumpModalMeta(s)
}

func (pg *Page) fetchIssueBodyDoc(s *shell.Shell, iss protocol.Issue) {
	ex := pg.ensureExtra()
	bodyID := iss.BodyNoteId
	if !isSyntheticBodyNoteID(iss.Id, bodyID) {
		var blocks []protocol.DocBlock
		var hash string
		if fc, err := shell.CallRPC[protocol.NoteFileContent](context.Background(), s, protocol.EndpointNoteFileGet, protocol.NoteFileGetRequest{
			ID:   bodyID,
			Path: note.DocFilePath,
		}); err == nil {
			doc := note.DocFromRaw(fc.Content)
			blocks = doc.Blocks
			hash = fc.Hash
		}
		var sugs []protocol.Suggestion
		if all, err := shell.CallRPC[[]protocol.Suggestion](context.Background(), s, protocol.EndpointNoteSuggestionList, protocol.NoteSuggestionListInput{
			ID: bodyID,
		}); err == nil {
			for _, sg := range all {
				if sg.Status == protocol.SuggestionStatusOpen {
					sugs = append(sugs, sg)
				}
			}
		}
		var comments []protocol.NoteCommentThread
		if list, err := shell.CallRPC[[]protocol.NoteCommentThread](context.Background(), s, protocol.EndpointNoteCommentList, protocol.NoteCommentListInput{
			ID: bodyID,
		}); err == nil {
			comments = list
		}
		var presences []protocol.NotePresence
		if peers, err := shell.CallRPC[[]protocol.NotePresence](context.Background(), s, protocol.EndpointNotePresenceList, protocol.NotePresenceFollowRequest{
			ID: bodyID,
		}); err == nil {
			presences = peers
		}
		pg.extraMu.Lock()
		ext := ensureBoardExtLocked(ex)
		ext.bodyDocBlocks[bodyID] = blocks
		ext.bodyDocHash[bodyID] = hash
		ext.bodyDocLoaded[bodyID] = true
		ext.bodySuggestions[bodyID] = sugs
		ext.bodyComments[bodyID] = comments
		ext.bodyPresences[bodyID] = presences
		pg.extraMu.Unlock()
	}

	if iss.AcceptanceNoteId != nil && *iss.AcceptanceNoteId != "" {
		accID := *iss.AcceptanceNoteId
		if fc, err := shell.CallRPC[protocol.NoteFileContent](context.Background(), s, protocol.EndpointNoteFileGet, protocol.NoteFileGetRequest{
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
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	if hasBody && (ext.bodyDocLoaded[bodyID] || ext.bodyDocLoading[bodyID]) {
		pg.extraMu.Unlock()
		return
	}
	if hasBody {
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

// LoadIssueExtra synchronously loads GitHub refs, history, runs, linked conversation, and raw comments for issueID.
func (pg *Page) LoadIssueExtra(s *shell.Shell, issueID protocol.IssueId) {
	if s == nil || s.Bridge == nil || issueID == "" {
		return
	}
	pg.fetchIssueExtra(s, issueID)
	pg.ensureExtra().bumpModalMeta(s)
}

func (pg *Page) fetchIssueExtra(s *shell.Shell, issueID protocol.IssueId) {
	ex := pg.ensureExtra()

	var ghRefs []protocol.GitHubRef
	if raw, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueGithubList.Op(), protocol.IssueGithubListInput{Id: string(issueID)}); err == nil && len(raw.Payload) > 0 {
		_ = json.Unmarshal(raw.Payload, &ghRefs)
	}

	var matchedHistory *protocol.IssueHistory
	if list, err := shell.CallRPC[[]protocol.IssueHistory](context.Background(), s, protocol.EndpointIssueHistoryList, struct{}{}); err == nil {
		for i := range list {
			if list[i].Issue.Id == issueID {
				h := list[i]
				matchedHistory = &h
				break
			}
		}
	}

	var runs []protocol.Run
	if raw, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueRunList.Op(), protocol.IssueRunListInput{Id: string(issueID)}); err == nil && len(raw.Payload) > 0 {
		_ = json.Unmarshal(raw.Payload, &runs)
	}

	var convID string
	if opt, err := shell.CallRPC[*string](context.Background(), s, protocol.EndpointIssueConversationGet, protocol.IssueConversationGetInput{Id: string(issueID)}); err == nil && opt != nil {
		convID = strings.TrimSpace(*opt)
	}

	rawComments, _ := shell.CallRPC[[]protocol.IssueComment](context.Background(), s, protocol.EndpointIssueCommentList, protocol.IssueCommentListInput{Id: string(issueID)})

	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	ext.githubByIssue[issueID] = ghRefs
	if matchedHistory != nil {
		ext.historyByIssue[issueID] = matchedHistory
	}
	ext.runsByIssue[issueID] = runs
	ext.conversationByIssue[issueID] = convID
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
	ex := pg.ensureExtra()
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
		pg.fetchIssueExtra(s, issueID)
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
