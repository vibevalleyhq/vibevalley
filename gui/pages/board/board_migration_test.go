package board

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func TestI1BodyEditorSuggestionsAcceptanceAndUnmaterialized(t *testing.T) {
	pg, s, tr := newTestBoardHarness(t)
	defer pg.Close()

	// Prepare materialized body note + acceptance base note on iss-1
	accNoteID := protocol.NoteId("note-acc-1")
	tr.mu.Lock()
	tr.bundle.Board.Issues[0].BodyNoteId = protocol.NoteId("note-body-1")
	tr.bundle.Board.Issues[0].AcceptanceNoteId = &accNoteID
	tr.mu.Unlock()
	s.Bridge.ApplyBundle(protocol.SliceMaskAll, tr.SnapshotBundle())

	docJSON, err := json.Marshal(note.DocDocument{
		Version: note.DocSchemaVersion,
		Blocks: []protocol.DocBlock{
			{ID: "blk-1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "Implementation spec"}}},
			{ID: "blk-2", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeBaseEmbed, BaseEmbed: &protocol.BlockBaseEmbed{NoteId: accNoteID}}},
		},
	})
	if err != nil {
		t.Fatalf("marshal doc: %v", err)
	}
	baseDoc := note.AcceptanceBaseDocument(protocol.AcceptancePresetGeneral, []string{"Zero untracked signals", "Calendar renders 7 cols"}, nil, 1_700_000_000_000)
	baseJSON, err := json.Marshal(baseDoc)
	if err != nil {
		t.Fatalf("marshal base: %v", err)
	}

	tr.callFn = func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.EndpointNoteFileGet.Op():
			var req protocol.NoteFileGetRequest
			_ = json.Unmarshal(payload, &req)
			content := string(docJSON)
			if req.Path == note.BaseFilePath {
				content = string(baseJSON)
			}
			raw, _ := json.Marshal(protocol.NoteFileContent{
				NoteId:   req.ID,
				Path:     req.Path,
				Encoding: protocol.NoteFileEncodingUtf8,
				Content:  content,
				Hash:     "h1",
			})
			return bridge.CallReply{Payload: raw}, nil
		case protocol.EndpointNoteSuggestionList.Op():
			raw, _ := json.Marshal([]protocol.Suggestion{{
				ID:     "sug-1",
				NoteId: "note-body-1",
				Path:   note.DocFilePath,
				Author: "reviewer",
				Status: protocol.SuggestionStatusOpen,
			}})
			return bridge.CallReply{Payload: raw}, nil
		case protocol.EndpointNoteCreate.Op():
			raw, _ := json.Marshal(protocol.Note{ID: "note-mat-2", Title: "Materialized", NoteType: protocol.NoteTypeDoc})
			return bridge.CallReply{Payload: raw}, nil
		}
		return bridge.CallReply{}, nil
	}

	iss1 := s.Bridge.Board().Issues[0]
	pg.SelectIssue(s, iss1.Id)
	pg.LoadIssueBodyDoc(s, iss1)

	tt := myui.NewTester(func() { pg.Render(s) }, 1400, 900)
	tt.Frame()
	if _, ok := tt.Find("issue-body-block-editor"); !ok {
		t.Fatal("expected materialized blockeditor to render")
	}
	if _, ok := tt.Find("issue-body-suggestions"); !ok {
		t.Fatal("expected open suggestions banner to render")
	}
	if _, ok := tt.Find("issue-acceptance-table-wrap"); !ok {
		rows := pg.getExt().acceptanceRows[accNoteID]
		blks := pg.getExt().bodyDocBlocks[iss1.BodyNoteId]
		t.Fatalf("expected AcceptanceTable embed to render (rows=%d, blocks=%d)", len(rows), len(blks))
	}

	// Accept & reject suggestions, save blocks, apply ops, update acceptance row
	if err := pg.AcceptBodySuggestion(s, iss1, "sug-1"); err != nil {
		t.Fatalf("AcceptBodySuggestion: %v", err)
	}
	if err := pg.RejectBodySuggestion(s, iss1.BodyNoteId, "sug-1"); err != nil {
		t.Fatalf("RejectBodySuggestion: %v", err)
	}
	if err := pg.SaveIssueBodyBlocks(s, iss1.BodyNoteId, []protocol.DocBlock{
		{ID: "blk-1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "Updated"}}},
	}); err != nil {
		t.Fatalf("SaveIssueBodyBlocks: %v", err)
	}
	if err := pg.ApplyIssueBodyOps(s, iss1.BodyNoteId, []protocol.DocMutationOp{{
		Op:          protocol.DocMutationOpDeleteBlock,
		DeleteBlock: &protocol.DocMutationDeleteBlock{BlockId: "blk-2"},
	}}); err != nil {
		t.Fatalf("ApplyIssueBodyOps: %v", err)
	}
	if err := pg.UpdateAcceptanceRowResult(s, iss1, "row-2", protocol.AcceptanceResultPass); err != nil {
		t.Fatalf("UpdateAcceptanceRowResult: %v", err)
	}

	// Switch to unmaterialized iss-2 with wikilink markdown & test preview + materialize
	tr.mu.Lock()
	tr.bundle.Board.Issues[1].Description = "See [[note:doc-9|Design Doc]] and #101"
	tr.mu.Unlock()
	s.Bridge.ApplyBundle(protocol.SliceMaskAll, tr.SnapshotBundle())

	iss2 := s.Bridge.Board().Issues[1]
	pg.SelectIssue(s, iss2.Id)
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ex.bodyPreviewMode = true
	pg.extraMu.Unlock()
	ex.bumpModalMeta(s)
	tt.Frame()

	if _, ok := tt.Find("issue-body-preview"); !ok {
		t.Fatal("expected unmaterialized markdown preview")
	}
	if _, ok := tt.Find("issue-note-link-pills"); !ok {
		t.Fatal("expected clickable NoteLinkPills")
	}
	if _, ok := tt.Find("issue-materialize-body-note"); !ok {
		t.Fatal("expected one-click materialize button")
	}
	matID, err := pg.MaterializeIssueBodyNote(s, iss2)
	if err != nil || matID != "note-mat-2" {
		t.Fatalf("MaterializeIssueBodyNote = (%q, %v), want note-mat-2", matID, err)
	}

	assertOpsContain(t, tr.CallOps(),
		protocol.EndpointNoteFileGet,
		protocol.EndpointNoteSuggestionList,
		protocol.EndpointNoteSuggestionAccept,
		protocol.EndpointNoteSuggestionReject,
		protocol.EndpointNoteFileWrite,
		protocol.EndpointNoteDocApplyOps,
		protocol.EndpointNoteCreate,
	)
	if len(tt.Untracked()) != 0 {
		t.Fatalf("expected zero untracked reads, got %v", tt.Untracked())
	}
	if len(tt.StaticEffects()) != 0 {
		t.Fatalf("expected zero static effects, got %v", tt.StaticEffects())
	}
}

func TestI2MetaControlsAndRichNewIssue(t *testing.T) {
	pg, s, tr := newTestBoardHarness(t)
	defer pg.Close()

	iss1 := s.Bridge.Board().Issues[0]
	pg.SelectIssue(s, iss1.Id)

	// Exercise all I2 meta control mutations
	owner := &protocol.ActorRef{Kind: protocol.ActorRefKindAgent, Id: "codex"}
	_ = pg.UpdateIssueOwner(s, iss1.Id, owner)
	_ = pg.AddIssueTag(s, iss1, "migration")
	_ = pg.RemoveIssueTag(s, iss1, "ui")
	startMs := time.Date(2026, time.May, 10, 0, 0, 0, 0, time.UTC).UnixMilli()
	dueMs := time.Date(2026, time.May, 15, 0, 0, 0, 0, time.UTC).UnixMilli()
	_ = pg.UpdateIssueDates(s, iss1.Id, &startMs, &dueMs, true, true)
	_ = pg.SetIssueParent(s, iss1.Id, "iss-2")
	_ = pg.ToggleIssueBlockedBy(s, iss1, "iss-2")
	_ = pg.AddIssueRelation(s, iss1, "related", "iss-2")
	_ = pg.RemoveIssueRelation(s, iss1, "related", "iss-2")
	_ = pg.RemoveIssueAttachment(s, iss1, "att-1")

	// Render expanded rich NewIssue composer and create rich issue
	pg.SetSelectedIssue("")
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ensureBoardExtLocked(ex).richCreate.Expanded = true
	pg.extraMu.Unlock()
	ex.createOpenSig.Set(true)
	ex.bumpChrome(s)

	tt := myui.NewTester(func() { pg.Render(s) }, 1400, 900)
	tt.Frame()
	if _, ok := tt.Find("board-create-bar"); !ok {
		t.Fatal("expected board-create-bar")
	}
	if _, ok := tt.Find("board-create-expanded"); !ok {
		t.Fatal("expected expanded rich create controls")
	}

	tr.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.EndpointIssueCreate.Op() {
			return bridge.CallReply{Payload: json.RawMessage(`{"id":"created","status":"in_progress"}`)}, nil
		}
		return bridge.CallReply{}, nil
	}
	if err := pg.CreateRichBoardIssue(s, RichIssueDraft{
		Title:            "Rich Issue With All Fields",
		Description:      "Full metadata test",
		Priority:         protocol.PriorityUrgent,
		Status:           protocol.IssueStatusInProgress,
		Repo:             "vibevalley",
		Owner:            owner,
		Parent:           "iss-1",
		Tags:             []string{"v2", "board"},
		StartAt:          &startMs,
		DueAt:            &dueMs,
		AcceptancePreset: protocol.AcceptancePresetUiReview,
		AttachmentIDs:    []string{"att-99"},
	}); err != nil {
		t.Fatalf("CreateRichBoardIssue: %v", err)
	}

	assertOpsContain(t, tr.CallOps(), protocol.EndpointIssueUpdate, protocol.EndpointIssueCreate)
	if len(tt.Untracked()) != 0 {
		t.Fatalf("expected zero untracked reads, got %v", tt.Untracked())
	}
	if len(tt.StaticEffects()) != 0 {
		t.Fatalf("expected zero static effects, got %v", tt.StaticEffects())
	}
}

func TestI3SixMissingIssueEndpointsAndWidgets(t *testing.T) {
	pg, s, tr := newTestBoardHarness(t)
	defer pg.Close()

	stateOpen := protocol.GitHubRefStateOpen
	tr.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.EndpointIssueGithubList.Op():
			title := "feat: wire board migration"
			raw, _ := json.Marshal([]protocol.GitHubRef{{
				Kind:   protocol.GitHubRefKindPullRequest,
				Repo:   "vibevalley/vibevalley",
				Number: 42,
				Url:    "https://github.com/vibevalley/vibevalley/pull/42",
				Title:  &title,
				State:  &stateOpen,
			}})
			return bridge.CallReply{Payload: raw}, nil
		case protocol.EndpointIssueHistoryList.Op():
			raw, _ := json.Marshal([]protocol.IssueHistory{{
				Issue: s.Bridge.Board().Issues[0],
				Sessions: []protocol.Session{{
					Id:      "sess-hist-1",
					Name:    "laozhou-run",
					Runtime: "codex",
				}},
			}})
			return bridge.CallReply{Payload: raw}, nil
		case protocol.EndpointIssueRunList.Op():
			raw, _ := json.Marshal([]protocol.Run{{
				Id:        "run-1",
				Session:   "sess-run-1",
				StartedAt: 1_700_000_000_000,
				Summary:   "Executed unit tests",
			}})
			return bridge.CallReply{Payload: raw}, nil
		case protocol.EndpointIssueConversationGet.Op():
			ch := "chan-iss-1"
			raw, _ := json.Marshal(&ch)
			return bridge.CallReply{Payload: raw}, nil
		case protocol.EndpointIssueCommentList.Op():
			raw, _ := json.Marshal([]protocol.IssueComment{{
				Id:        "cmt-1",
				IssueId:   "iss-1",
				Author:    protocol.ActorRef{Kind: protocol.ActorRefKindUser, Id: "lucas"},
				Body:      "Looks solid!",
				CreatedAt: 1_700_000_005_000,
			}})
			return bridge.CallReply{Payload: raw}, nil
		}
		return bridge.CallReply{}, nil
	}

	// Ensure delivery evidence section renders so manual evidence attach form is mounted
	tr.mu.Lock()
	commit := "abc1234"
	tr.bundle.Board.Issues[0].DeliveryEvidence = &protocol.DeliveryEvidence{MergedCommit: &commit}
	tr.mu.Unlock()
	s.Bridge.ApplyBundle(protocol.SliceMaskAll, tr.SnapshotBundle())

	pg.SelectIssue(s, "iss-1")
	pg.LoadIssueExtra(s, "iss-1")
	pg.getUX().evidenceOpen.Set(true)
	pg.getUX().activityOpen.Set(true)

	tt := myui.NewTester(func() { pg.Render(s) }, 1400, 900)
	tt.Frame()

	if _, ok := tt.Find("issue-github-cards"); !ok {
		t.Fatal("expected GitHubCard list to render")
	}
	if _, ok := tt.Find("issue-act-lines"); !ok {
		t.Fatal("expected ActLines runs strip to render")
	}
	if _, ok := tt.Find("issue-evidence-attach-form"); !ok {
		t.Fatal("expected manual evidence attach form to render")
	}

	if err := pg.DeleteIssueComment(s, "iss-1", "cmt-1"); err != nil {
		t.Fatalf("DeleteIssueComment: %v", err)
	}
	if err := pg.AttachIssueEvidence(s, "iss-1", "row-1", protocol.EvidenceSideAfter, "after shot", "/tmp/after.png", ""); err != nil {
		t.Fatalf("AttachIssueEvidence: %v", err)
	}

	assertOpsContain(t, tr.CallOps(),
		protocol.EndpointIssueGithubList,
		protocol.EndpointIssueHistoryList,
		protocol.EndpointIssueRunList,
		protocol.EndpointIssueConversationGet,
		protocol.EndpointIssueCommentDelete,
		protocol.EndpointIssueEvidenceAttach,
	)
	if len(tt.Untracked()) != 0 {
		t.Fatalf("expected zero untracked reads, got %v", tt.Untracked())
	}
	if len(tt.StaticEffects()) != 0 {
		t.Fatalf("expected zero static effects, got %v", tt.StaticEffects())
	}
}

func TestI4PulseDisplayCalendarReopenAndPreviewGuards(t *testing.T) {
	pg, s, tr := newTestBoardHarness(t)
	defer pg.Close()

	// Add a backlog issue (for triage suggest) and a done issue (for ReopenDialog)
	issBacklog := protocol.NewIssue("iss-3", 103, "Backlog candidate", 1_700_000_020_000)
	issBacklog.Status = protocol.IssueStatusBacklog
	issDone := protocol.NewIssue("iss-4", 104, "Shipped task", 1_700_000_030_000)
	issDone.Status = protocol.IssueStatusDone
	tr.mu.Lock()
	tr.bundle.Board.Issues = append(tr.bundle.Board.Issues, issBacklog, issDone)
	tr.mu.Unlock()
	s.Bridge.ApplyBundle(protocol.SliceMaskAll, tr.SnapshotBundle())

	tr.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.EndpointIssueTriageSuggest.Op():
			raw, _ := json.Marshal(protocol.BacklogTriageSuggestion{
				Id:          "tri-1",
				IssueId:     "iss-3",
				IssueNumber: 103,
				IssueTitle:  "Backlog candidate",
				Summary:     "Move to Todo",
			})
			return bridge.CallReply{Payload: raw}, nil
		case protocol.EndpointIssuePreviewDelete.Op():
			raw, _ := json.Marshal(protocol.Preview{Does: []string{"Deletes issue #101 and unlinks 1 sub-issue"}})
			return bridge.CallReply{Payload: raw}, nil
		case protocol.EndpointIssueStatusPreviewUpdate.Op():
			raw, _ := json.Marshal(protocol.Preview{Does: []string{"Cancels active agent run"}})
			return bridge.CallReply{Payload: raw}, nil
		}
		return bridge.CallReply{}, nil
	}

	tt := myui.NewTester(func() { pg.Render(s) }, 1400, 900)
	tt.Frame()

	// 1. Filter Popover (Pulse) & Triage Suggest Popover
	if err := tt.Click(locales.BoardFilter()); err != nil {
		t.Fatalf("click Filter: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("board-filter-panel"); !ok {
		t.Fatal("expected board-filter-panel inside Filter popover")
	}
	if err := tt.Click("pulse-pill-triage"); err != nil {
		t.Fatalf("click pulse-pill-triage: %v", err)
	}
	if err := pg.SuggestBoardTriage(s, "iss-3"); err != nil {
		t.Fatalf("SuggestBoardTriage: %v", err)
	}
	pg.SetPulseFilter(s, bizboard.PulseAll)
	tt.Frame()
	if err := tt.Click(locales.BoardTriageSuggestions()); err != nil {
		t.Fatalf("click board-triage-trigger: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("board-triage-panel"); !ok {
		t.Fatal("expected board-triage-panel inside Triage popover")
	}

	// 2. Display Popover & GroupBy priority in Kanban & List, Hierarchy=root, ShowClosed=false
	ex := pg.ensureExtra()
	if err := tt.Click(locales.BoardDisplay()); err != nil {
		t.Fatalf("click Display: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("look-menu"); !ok {
		t.Fatal("expected look-menu inside Display popover")
	}
	pg.SetDisplayConfig(s, bizboard.DisplayConfig{GroupBy: "priority", Hierarchy: "root", ShowClosed: false})
	tt.Frame()
	if _, ok := tt.Find("board-kanban-grouped"); !ok {
		t.Fatal("expected grouped kanban view when GroupBy=priority")
	}

	pg.SwitchBoardMode(s, "list")
	tt.Frame()
	if _, ok := tt.Find("list-group-high"); !ok {
		t.Fatal("expected list grouped by priority")
	}

	// 3. 7-column Mon-Sun Calendar Grid
	pg.SetDisplayConfig(s, bizboard.DisplayConfig{GroupBy: "status", Hierarchy: "all", ShowClosed: true})
	pg.SwitchBoardMode(s, "calendar")
	tt.Frame()
	if _, ok := tt.Find("board-calendar"); !ok {
		t.Fatal("expected board-calendar container")
	}
	pg.shiftCalendarMonth(s, 1)
	tt.Frame()

	// 4. ReopenDialog when moving closed issue -> active
	pg.RequestMoveIssueStatus(s, issDone, protocol.IssueStatusTodo)
	tt.Frame()
	if _, ok := tt.Find("board-reopen-dialog"); !ok {
		t.Fatal("expected board-reopen-dialog when reopening done issue")
	}
	pg.ConfirmReopenIssue(s, "Regression found")
	tt.Frame()

	// 5. PreviewDelete & StatusPreviewUpdate impact guard dialogs
	_ = pg.PreviewDeleteIssue(s, s.Bridge.Board().Issues[0])
	tt.Frame()
	if _, ok := tt.Find("board-impact-preview-dialog"); !ok {
		t.Fatal("expected impact preview dialog on PreviewDeleteIssue")
	}
	// Dismiss and trigger status preview update
	pg.extraMu.Lock()
	ensureBoardExtLocked(ex).impactPreview = boardImpactPreviewState{}
	pg.extraMu.Unlock()
	pg.RequestMoveIssueStatus(s, s.Bridge.Board().Issues[0], protocol.IssueStatusCanceled)
	tt.Frame()
	if _, ok := tt.Find("board-impact-preview-dialog"); !ok {
		t.Fatal("expected impact preview dialog on RequestMoveIssueStatus")
	}

	ops := tr.CallOps()
	assertOpsContain(t, ops,
		protocol.EndpointIssueTriageSuggest,
		protocol.EndpointIssueStatusUpdate,
		protocol.EndpointIssuePreviewDelete,
		protocol.EndpointIssueStatusPreviewUpdate,
	)
	if !strings.Contains(strings.Join(ops, ","), protocol.EndpointIssueTriageSuggest.Op()) {
		t.Fatalf("expected triage suggest op in %v", ops)
	}
	if len(tt.Untracked()) != 0 {
		t.Fatalf("expected zero untracked reads, got %v", tt.Untracked())
	}
	if len(tt.StaticEffects()) != 0 {
		t.Fatalf("expected zero static effects, got %v", tt.StaticEffects())
	}
}
