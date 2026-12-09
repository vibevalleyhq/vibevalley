package board_test

import (
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func strPtr(s string) *string                                       { return &s }
func int64Ptr(v int64) *int64                                       { return &v }
func ghStatePtr(s protocol.GitHubRefState) *protocol.GitHubRefState { return &s }

func assertCleanTester(t *testing.T, tt *myui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked signal reads: %v", u)
	}
	if s := tt.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func TestAcceptanceProgressMarkAndTable(t *testing.T) {
	pW, nW, fW := bizboard.ComputeAcceptanceBarWidths(protocol.AcceptanceProgress{
		Passed: 2, NotApplicable: 1, Failed: 1, Total: 4,
	}, 96)
	if pW != 48 || nW != 24 || fW != 24 {
		t.Fatalf("unexpected bar widths: passed=%v na=%v failed=%v", pW, nW, fW)
	}

	var gotFilter, gotRow string
	var gotResult protocol.AcceptanceResult
	reviewStarted := false

	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.AcceptanceTable(design.LightPalette, bizboard.AcceptanceTableProps{
				Title:  "Acceptance Criteria",
				Filter: "all",
				Rows: []bizboard.AcceptanceRow{
					{ID: "r1", Title: "Unit tests pass", Result: protocol.AcceptanceResultPass, Proof: "go test ./...", Reviewer: "qa"},
					{ID: "r2", Title: "Zero regressions", Result: protocol.AcceptanceResultFail, Proof: "pending fix"},
					{ID: "r3", Title: "Docs updated", Result: protocol.AcceptanceResultNotApplicable},
					{ID: "r4", Title: "Manual check", Result: protocol.AcceptanceResultPending},
				},
				OnChangeFilter: func(next string) { gotFilter = next },
				OnSetResult:    func(rowID string, next protocol.AcceptanceResult) { gotRow = rowID; gotResult = next },
				OnStartReview:  func() { reviewStarted = true },
			})
		})
	}, 960, 480)
	defer tt.Close()
	tt.Frame()

	for _, id := range []string{"acceptance-progress", "acceptance-seg-passed", "acceptance-seg-na", "acceptance-seg-failed"} {
		if _, ok := tt.Find(id); !ok {
			t.Fatalf("expected element %q", id)
		}
	}
	if err := tt.Click("acceptance-filter-fail"); err != nil {
		t.Fatalf("click filter: %v", err)
	}
	if gotFilter != "fail" {
		t.Fatalf("expected filter fail, got %q", gotFilter)
	}
	if err := tt.Click("acceptance-row-r4-pass"); err != nil {
		t.Fatalf("click row result: %v", err)
	}
	if gotRow != "r4" || gotResult != protocol.AcceptanceResultPass {
		t.Fatalf("expected r4/pass, got %q/%q", gotRow, gotResult)
	}
	if err := tt.Click("issue-acceptance-review"); err != nil {
		t.Fatalf("click start review: %v", err)
	}
	if !reviewStarted {
		t.Fatalf("expected OnStartReview callback")
	}
	assertCleanTester(t, tt)
}

func TestGitHubCardStatesAndOpenURL(t *testing.T) {
	states := []protocol.GitHubRefState{
		protocol.GitHubRefStateDraft,
		protocol.GitHubRefStateOpen,
		protocol.GitHubRefStateMerged,
		protocol.GitHubRefStateCompleted,
		protocol.GitHubRefStateClosed,
	}
	for _, st := range states {
		s := st
		if bizboard.GitHubStateTint(&s, design.LightPalette) == (design.LightPalette.Page) {
			t.Fatalf("unexpected page tint for state %s", st)
		}
	}

	var openedURL string
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.GitHubCard(design.LightPalette, bizboard.GitHubCardProps{
				TestID: "gh-pr-1",
				Item: protocol.GitHubRef{
					Kind:      protocol.GitHubRefKindPullRequest,
					Origin:    protocol.GitHubRefOriginMention,
					Url:       "https://github.com/acme/vv/pull/123",
					Repo:      "acme/vv",
					Number:    123,
					Title:     strPtr("Port board business components"),
					State:     ghStatePtr(protocol.GitHubRefStateOpen),
					Head:      strPtr("feat/board-biz"),
					Base:      strPtr("main"),
					Additions: int64Ptr(420),
					Deletions: int64Ptr(35),
					Checks:    &protocol.GitHubChecks{Passed: 5, Failed: 1, Pending: 2},
				},
				OnOpenURL: func(u string) { openedURL = u },
			})
		})
	}, 720, 160)
	defer tt.Close()
	tt.Frame()

	for _, id := range []string{"gh-pr-1-title", "gh-pr-1-state", "gh-pr-1-branches", "gh-pr-1-diff", "gh-pr-1-checks"} {
		if _, ok := tt.Find(id); !ok {
			t.Fatalf("expected element %q", id)
		}
	}
	if err := tt.Click("gh-pr-1"); err != nil {
		t.Fatalf("click github card: %v", err)
	}
	if openedURL != "https://github.com/acme/vv/pull/123" {
		t.Fatalf("unexpected opened URL: %q", openedURL)
	}
	assertCleanTester(t, tt)
}

func TestMetaControlsPickersAndAttachments(t *testing.T) {
	nowMs := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC).UnixMilli()
	initialDue := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC).UnixMilli()

	var pickedOwner *protocol.ActorRef
	var addedTag, removedTag string
	var changedDate *int64
	dateCleared := false
	var clearedParent, toggledBlocked, addedRelKind, addedRelIssue, removedRelKind, removedRelIssue, openedIssue string
	var previewedImg, removedAtt string
	attachClicked := false

	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.OwnerPicker(design.LightPalette, bizboard.OwnerPickerProps{
				Current: &protocol.ActorRef{Kind: protocol.ActorRefKindUser, Id: "alice"},
				Options: []bizboard.OwnerOption{
					{Ref: protocol.ActorRefUser("alice"), Name: "Alice"},
					{Ref: protocol.ActorRefAgent("coder-1"), Name: "Coder", RuntimeLabel: "codex", Ready: true},
				},
				OnSelect: func(next *protocol.ActorRef) { pickedOwner = next },
			})
			bizboard.TagEditor(design.LightPalette, bizboard.TagEditorProps{
				Tags:     []string{"ui", "board"},
				OnAdd:    func(tag string) { addedTag = tag },
				OnRemove: func(tag string) { removedTag = tag },
			})
			bizboard.DatePropertyEditor(design.LightPalette, bizboard.DatePropertyEditorProps{
				Label:        "Due date",
				Value:        &initialDue,
				NowMs:        nowMs,
				TestIDPrefix: "due-date",
				OnChange: func(next *int64) {
					changedDate = next
					if next == nil {
						dateCleared = true
					}
				},
			})
			bizboard.RelationPicker(design.LightPalette, bizboard.RelationPickerProps{
				Parent: &bizboard.RelationOption{ID: "iss-1", Number: 1, Title: "Epic"},
				BlockedBy: []bizboard.RelationOption{
					{ID: "iss-2", Number: 2, Title: "Schema"},
				},
				Relations: []bizboard.RelationItem{
					{Kind: "relates_to", IssueID: "iss-3", Number: 3, Title: "Calendar"},
				},
				Candidates: []bizboard.RelationOption{
					{ID: "iss-4", Number: 4, Title: "Activity"},
				},
				OnSetParent:       func(id string) { clearedParent = id + "cleared" },
				OnToggleBlockedBy: func(id string) { toggledBlocked = id },
				OnAddRelation:     func(kind, id string) { addedRelKind = kind; addedRelIssue = id },
				OnRemoveRelation:  func(kind, id string) { removedRelKind = kind; removedRelIssue = id },
				OnOpenIssue:       func(id string) { openedIssue = id },
			})
			bizboard.AttachmentStrip(design.LightPalette, bizboard.AttachmentStripProps{
				Files: []protocol.Attachment{
					{Id: "att-1", Name: "screenshot.png", Type: "image/png", Size: 2048},
				},
				Uploading: []bizboard.PendingAttachmentUpload{
					{Key: "up-1", Name: "spec.pdf", Progress: 0.6},
				},
				OnPreviewImage: func(att protocol.Attachment) { previewedImg = att.Id },
				OnRemove:       func(id string) { removedAtt = id },
				OnAttach:       func() { attachClicked = true },
			})
		})
	}, 960, 820)
	defer tt.Close()
	tt.Frame()

	if err := tt.Click("owner-option-coder-1"); err != nil {
		t.Fatalf("click owner: %v", err)
	}
	if pickedOwner == nil || pickedOwner.Id != "coder-1" {
		t.Fatalf("expected coder-1 owner, got %+v", pickedOwner)
	}

	if err := tt.Click("tag-remove-ui"); err != nil {
		t.Fatalf("click tag remove: %v", err)
	}
	if removedTag != "ui" {
		t.Fatalf("expected removed tag ui, got %q", removedTag)
	}
	if err := tt.Click("tag-add-input"); err != nil {
		t.Fatalf("focus tag input: %v", err)
	}
	tt.Type("perf")
	if err := tt.Click("tag-add-submit"); err != nil {
		t.Fatalf("click tag add: %v", err)
	}
	if addedTag != "perf" {
		t.Fatalf("expected added tag perf, got %q", addedTag)
	}

	if err := tt.Click("due-date-plus7d"); err != nil {
		t.Fatalf("click +7d: %v", err)
	}
	if changedDate == nil || bizboard.FormatISODate(*changedDate) != "2026-12-16" {
		t.Fatalf("expected 2026-12-16, got %v", changedDate)
	}
	if err := tt.Click("due-date-clear"); err != nil {
		t.Fatalf("click clear date: %v", err)
	}
	if !dateCleared {
		t.Fatalf("expected date cleared")
	}

	if err := tt.Click("relation-parent-iss-1-open"); err != nil {
		t.Fatalf("click open parent: %v", err)
	}
	if openedIssue != "iss-1" {
		t.Fatalf("expected opened iss-1, got %q", openedIssue)
	}
	if err := tt.Click("relation-parent-iss-1-remove"); err != nil {
		t.Fatalf("click remove parent: %v", err)
	}
	if clearedParent != "cleared" {
		t.Fatalf("expected parent cleared")
	}
	if err := tt.Click("relation-blockedby-iss-2-remove"); err != nil {
		t.Fatalf("click remove blockedby: %v", err)
	}
	if toggledBlocked != "iss-2" {
		t.Fatalf("expected toggledBlocked iss-2, got %q", toggledBlocked)
	}
	if err := tt.Click("relation-item-relates_to-iss-3-remove"); err != nil {
		t.Fatalf("click remove relation: %v", err)
	}
	if removedRelKind != "relates_to" || removedRelIssue != "iss-3" {
		t.Fatalf("expected removed relates_to/iss-3, got %q/%q", removedRelKind, removedRelIssue)
	}
	if err := tt.Click("relation-kind-blocks"); err != nil {
		t.Fatalf("click relation kind blocks: %v", err)
	}
	if err := tt.Click("relation-add-iss-4"); err != nil {
		t.Fatalf("click add relation: %v", err)
	}
	if addedRelKind != "blocks" || addedRelIssue != "iss-4" {
		t.Fatalf("expected added blocks/iss-4, got %q/%q", addedRelKind, addedRelIssue)
	}

	if _, ok := tt.Find("attachment-uploading-up-1"); !ok {
		t.Fatalf("expected pending upload indicator")
	}
	if err := tt.Click("attachment-open-att-1"); err != nil {
		t.Fatalf("click preview image: %v", err)
	}
	if previewedImg != "att-1" {
		t.Fatalf("expected previewed att-1, got %q", previewedImg)
	}
	if err := tt.Click("attachment-remove-att-1"); err != nil {
		t.Fatalf("click remove attachment: %v", err)
	}
	if removedAtt != "att-1" {
		t.Fatalf("expected removed att-1, got %q", removedAtt)
	}
	if err := tt.Click("attachment-add"); err != nil {
		t.Fatalf("click attach: %v", err)
	}
	if !attachClicked {
		t.Fatalf("expected OnAttach callback")
	}
	assertCleanTester(t, tt)
}

func TestPulseBarAndDisplayMenu(t *testing.T) {
	var selectedPulse bizboard.PulseFilter
	triageSuggested := false
	var lastCfg bizboard.DisplayConfig

	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.PulseBar(design.LightPalette, bizboard.PulseBarProps{
				Active: bizboard.PulseAll,
				Counts: bizboard.PulseCounts{All: 12, Active: 5, Blocked: 2, InReview: 1, Overdue: 1, Triage: 3},
				OnSelect: func(next bizboard.PulseFilter) {
					selectedPulse = next
				},
				OnSuggestTriage: func() { triageSuggested = true },
			})
			bizboard.DisplayMenu(design.LightPalette, bizboard.DisplayMenuProps{
				Config: bizboard.DisplayConfig{GroupBy: "status", Hierarchy: "all", ShowClosed: false},
				OnChange: func(next bizboard.DisplayConfig) {
					lastCfg = next
				},
			})
		})
	}, 960, 400)
	defer tt.Close()
	tt.Frame()

	if err := tt.Click("pulse-pill-blocked"); err != nil {
		t.Fatalf("click pulse blocked: %v", err)
	}
	if selectedPulse != bizboard.PulseBlocked {
		t.Fatalf("expected blocked pulse, got %q", selectedPulse)
	}
	if err := tt.Click("pulse-suggest-triage"); err != nil {
		t.Fatalf("click suggest triage: %v", err)
	}
	if !triageSuggested {
		t.Fatalf("expected OnSuggestTriage callback")
	}

	if err := tt.Click("display-groupby-priority"); err != nil {
		t.Fatalf("click groupby priority: %v", err)
	}
	if lastCfg.GroupBy != "priority" {
		t.Fatalf("expected groupby priority, got %+v", lastCfg)
	}
	if err := tt.Click("display-hierarchy-root"); err != nil {
		t.Fatalf("click hierarchy root: %v", err)
	}
	if lastCfg.Hierarchy != "root" {
		t.Fatalf("expected hierarchy root, got %+v", lastCfg)
	}
	if err := tt.Click("display-show-closed"); err != nil {
		t.Fatalf("click show closed: %v", err)
	}
	if !lastCfg.ShowClosed {
		t.Fatalf("expected ShowClosed=true, got %+v", lastCfg)
	}
	assertCleanTester(t, tt)
}

func TestIssueCalendarGridLayoutAndClicks(t *testing.T) {
	todayMs := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC).UnixMilli()
	s1 := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC).UnixMilli()
	d1 := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC).UnixMilli()

	issues := []bizboard.CalendarIssue{
		{ID: "iss-10", Number: 10, Title: "Multi-day span", Status: "in_progress", StartMs: &s1, DueMs: &d1},
		{ID: "iss-11", Number: 11, Title: "Unscheduled task", Status: "backlog"},
	}

	grid := bizboard.ComputeCalendarMonthGrid(2026, time.December, todayMs, issues)
	if len(grid.Weeks) < 4 || len(grid.Weeks) > 6 {
		t.Fatalf("expected 4..6 calendar weeks, got %d", len(grid.Weeks))
	}
	// Verify Mon..Sun ordering: 2026-12-01 is Tuesday, so grid starts on Monday 2026-11-30
	if grid.Weeks[0].Days[0].DateKey != "2026-11-30" {
		t.Fatalf("expected Monday 2026-11-30 start, got %s", grid.Weeks[0].Days[0].DateKey)
	}
	if len(grid.Unscheduled) != 1 || grid.Unscheduled[0].ID != "iss-11" {
		t.Fatalf("expected 1 unscheduled issue, got %+v", grid.Unscheduled)
	}

	var prevClicked, todayClicked, nextClicked bool
	var openedID string

	tt := myui.NewTester(func() {
		bizboard.IssueCalendarGrid(design.LightPalette, bizboard.IssueCalendarGridProps{
			Year:        2026,
			Month:       time.December,
			TodayMs:     todayMs,
			Issues:      issues,
			OnPrevMonth: func() { prevClicked = true },
			OnToday:     func() { todayClicked = true },
			OnNextMonth: func() { nextClicked = true },
			OnOpenIssue: func(id string) { openedID = id },
		})
	}, 960, 720)
	defer tt.Close()
	tt.Frame()

	for _, id := range []string{"calendar-wd-mon", "calendar-wd-sun", "calendar-today-badge", "calendar-unscheduled-tray"} {
		if _, ok := tt.Find(id); !ok {
			t.Fatalf("expected element %q", id)
		}
	}
	if err := tt.Click("calendar-prev"); err != nil {
		t.Fatalf("click prev: %v", err)
	}
	if err := tt.Click("calendar-today"); err != nil {
		t.Fatalf("click today: %v", err)
	}
	if err := tt.Click("calendar-next"); err != nil {
		t.Fatalf("click next: %v", err)
	}
	if !prevClicked || !todayClicked || !nextClicked {
		t.Fatalf("expected nav callbacks: prev=%v today=%v next=%v", prevClicked, todayClicked, nextClicked)
	}
	if err := tt.Click("calendar-issue-iss-10"); err != nil {
		t.Fatalf("click scheduled issue: %v", err)
	}
	if openedID != "iss-10" {
		t.Fatalf("expected opened iss-10, got %q", openedID)
	}
	if err := tt.Click("calendar-unscheduled-iss-11"); err != nil {
		t.Fatalf("click unscheduled issue: %v", err)
	}
	if openedID != "iss-11" {
		t.Fatalf("expected opened iss-11, got %q", openedID)
	}
	assertCleanTester(t, tt)
}

func TestActivityFeedActLinesReopenAndImpactPreview(t *testing.T) {
	nowMs := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC).UnixMilli()
	ownerTo := protocol.ActorRefAgent("coder-1")
	outcome := protocol.OutcomeCompleted

	records := []protocol.IssueActivityRecord{
		{Id: "a1", Actor: protocol.ActorRefUser("alice"), CreatedAt: nowMs, Payload: protocol.IssueActivityPayload{
			Kind: protocol.IssueActivityPayloadKindStatusChanged,
			StatusChanged: &protocol.IssueActivityStatusChanged{
				From: protocol.IssueStatusTodo, To: protocol.IssueStatusDone,
			},
		}},
		{Id: "a2", Actor: protocol.ActorRefUser("alice"), CreatedAt: nowMs, Payload: protocol.IssueActivityPayload{
			Kind:         protocol.IssueActivityPayloadKindDueAtChanged,
			DueAtChanged: &protocol.IssueActivityTimestampChanged{To: int64Ptr(nowMs)},
		}},
		{Id: "a3", Actor: protocol.ActorRefUser("alice"), CreatedAt: nowMs, Payload: protocol.IssueActivityPayload{
			Kind:         protocol.IssueActivityPayloadKindOwnerChanged,
			OwnerChanged: &protocol.IssueActivityOwnerChanged{To: &ownerTo},
		}},
		{Id: "a4", Actor: protocol.ActorRefUser("alice"), CreatedAt: nowMs, Payload: protocol.IssueActivityPayload{
			Kind: protocol.IssueActivityPayloadKindPriorityChanged,
			PriorityChanged: &protocol.IssueActivityPriorityChanged{
				From: protocol.PriorityMedium, To: protocol.PriorityUrgent,
			},
		}},
		{Id: "a5", Actor: protocol.ActorRefUser("alice"), CreatedAt: nowMs, Payload: protocol.IssueActivityPayload{
			Kind:        protocol.IssueActivityPayloadKindTagsChanged,
			TagsChanged: &protocol.IssueActivityStringListChanged{Added: []string{"ui"}, Removed: []string{"old"}},
		}},
		{Id: "a6", Actor: protocol.ActorRefUser("alice"), CreatedAt: nowMs, Payload: protocol.IssueActivityPayload{
			Kind: protocol.IssueActivityPayloadKindRelationsChanged,
			RelationsChanged: &protocol.IssueActivityRelationsChanged{
				Added: []protocol.IssueRelation{{Kind: protocol.IssueRelationKindRelated, Issue: "iss-9"}},
			},
		}},
		{Id: "a7", Actor: protocol.ActorRefUser("alice"), CreatedAt: nowMs, Payload: protocol.IssueActivityPayload{
			Kind:         protocol.IssueActivityPayloadKindTitleChanged,
			TitleChanged: &protocol.IssueActivityTitleChanged{From: "Old", To: "New"},
		}},
		{Id: "a8", Actor: protocol.ActorRefUser("alice"), CreatedAt: nowMs, Payload: protocol.IssueActivityPayload{
			Kind: protocol.IssueActivityPayloadKindMentionDispatched,
			MentionDispatched: &protocol.IssueActivityMentionDispatched{
				CommentId: "c1", Target: ownerTo, Mode: "reply",
			},
		}},
	}

	var deletedComment, openedSession, openedChannel, reopenReason string
	reopenRequested, impactConfirmed, impactCanceled := false, false, false

	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.IssueActivityFeed(design.LightPalette, bizboard.IssueActivityFeedProps{
				Records: records,
				Comments: []protocol.IssueComment{
					{Id: "c1", Author: protocol.ActorRefUser("alice"), Body: "Looks good!", CreatedAt: nowMs},
				},
				ActorNames:      map[string]string{"alice": "Alice"},
				NowMs:           nowMs,
				OnDeleteComment: func(id string) { deletedComment = id },
			})
			bizboard.ActLines(design.LightPalette, bizboard.ActLinesProps{
				Runs: []bizboard.ActRunRow{
					{
						Session:   &protocol.Session{Id: "sess-1", Name: "Worker #1", Runtime: "codex", Phase: protocol.Phase{Tag: protocol.PhaseKindWorking}},
						LastRun:   &protocol.IssueLastRun{StartedAt: nowMs, Outcome: &outcome},
						ChannelID: "chan-9",
						Live:      true,
					},
				},
				OnOpenSession: func(id string) { openedSession = id },
				OnOpenChannel: func(id string) { openedChannel = id },
			})
			bizboard.ReopenBanner(design.LightPalette, bizboard.ReopenBannerProps{
				IssueTitle:      "#42 Closed issue",
				OnRequestReopen: func() { reopenRequested = true },
			})
			bizboard.ReopenDialogBody(design.LightPalette, bizboard.ReopenDialogBodyProps{
				IssueTitle: "#42 Closed issue",
				OnConfirm:  func(r string) { reopenReason = r },
			})
			bizboard.ImpactPreviewCard(design.LightPalette, bizboard.ImpactPreviewCardProps{
				Title:     "Delete issue?",
				Preview:   protocol.Preview{Does: []string{"Stops active session", "Removes 2 sub-issues"}},
				Danger:    true,
				OnConfirm: func() { impactConfirmed = true },
				OnCancel:  func() { impactCanceled = true },
			})
		})
	}, 960, 1200)
	defer tt.Close()
	tt.Frame()

	for _, id := range []string{"activity-record-a1", "activity-record-a8", "comment-card-c1", "impact-preview-item-0"} {
		if _, ok := tt.Find(id); !ok {
			t.Fatalf("expected element %q", id)
		}
	}
	if err := tt.Click("comment-delete-c1"); err != nil {
		t.Fatalf("click delete comment: %v", err)
	}
	if deletedComment != "c1" {
		t.Fatalf("expected deletedComment c1, got %q", deletedComment)
	}
	if err := tt.Click("act-open-session-sess-1"); err != nil {
		t.Fatalf("click open session: %v", err)
	}
	if openedSession != "sess-1" {
		t.Fatalf("expected openedSession sess-1, got %q", openedSession)
	}
	if err := tt.Click("act-open-channel-chan-9"); err != nil {
		t.Fatalf("click open channel: %v", err)
	}
	if openedChannel != "chan-9" {
		t.Fatalf("expected openedChannel chan-9, got %q", openedChannel)
	}
	if err := tt.Click("reopen-banner-action"); err != nil {
		t.Fatalf("click reopen banner: %v", err)
	}
	if !reopenRequested {
		t.Fatalf("expected reopenRequested")
	}
	if err := tt.Click("reopen-reason-input"); err != nil {
		t.Fatalf("focus reopen input: %v", err)
	}
	tt.Type("Regression found")
	if err := tt.Click("reopen-confirm"); err != nil {
		t.Fatalf("click reopen confirm: %v", err)
	}
	if reopenReason != "Regression found" {
		t.Fatalf("expected reopen reason, got %q", reopenReason)
	}
	if err := tt.Click("impact-preview-confirm"); err != nil {
		t.Fatalf("click impact confirm: %v", err)
	}
	if err := tt.Click("impact-preview-cancel"); err != nil {
		t.Fatalf("click impact cancel: %v", err)
	}
	if !impactConfirmed || !impactCanceled {
		t.Fatalf("expected impact preview callbacks")
	}
	assertCleanTester(t, tt)
}
