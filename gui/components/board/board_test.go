package board_test

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
)

func TestBoardChromeBannersAndFilters(t *testing.T) {
	var confirmed, dismissed, scope, toggledRepo string
	var selectedPulse bizboard.PulseFilter
	triageSuggested, cleared, canceled := false, false, false

	tester := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.TriagePanel(design.LightPalette, bizboard.TriagePanelProps{
				Items: []bizboard.TriageItem{
					{ID: "tr-1", IssueNumber: 42, IssueTitle: "Split board chrome", Summary: "Ready for active"},
				},
				ShowSuggestTriage: true,
				OnConfirm:         func(id string) { confirmed = id },
				OnDismiss:         func(id string) { dismissed = id },
				OnSuggestTriage:   func() { triageSuggested = true },
			})
			bizboard.FilterPanel(design.LightPalette, bizboard.FilterPanelProps{
				Scope:         "all",
				Pulse:         bizboard.PulseAll,
				PulseCounts:   bizboard.PulseCounts{All: 12, Active: 5, Blocked: 2, InReview: 1, Overdue: 1, Triage: 3},
				Repos:         []string{"vibevalley", "mygo"},
				HasActive:     true,
				OnChangeScope: func(next string) { scope = next },
				OnSelectPulse: func(next bizboard.PulseFilter) { selectedPulse = next },
				OnToggleRepo:  func(repo string) { toggledRepo = repo },
				OnClear:       func() { cleared = true },
			})
			bizboard.DragBanner(design.LightPalette, bizboard.DragBannerProps{
				PhaseText:       "Dragging",
				IssueID:         "ISS-42",
				FromStatusLabel: "Todo",
				OnCancelDrag:    func() { canceled = true },
			})
		})
	}, 960, 640)
	defer tester.Close()
	tester.Frame()

	for _, lbl := range []string{
		"board-triage-confirm-tr-1",
		"board-triage-dismiss-tr-1",
		"pulse-suggest-triage",
		"Scope Active",
		"pulse-pill-blocked",
		"repo-filter-vibevalley",
		"board-filter-clear",
		"board-cancel-drag",
	} {
		if err := tester.Click(lbl); err != nil {
			t.Fatalf("click %s: %v", lbl, err)
		}
	}
	if confirmed != "tr-1" || dismissed != "tr-1" || !triageSuggested || scope != "active" ||
		selectedPulse != bizboard.PulseBlocked || toggledRepo != "vibevalley" || !cleared || !canceled {
		t.Fatalf("unexpected callbacks: confirm=%q dismiss=%q suggest=%v scope=%q pulse=%q repo=%q clear=%v cancel=%v",
			confirmed, dismissed, triageSuggested, scope, selectedPulse, toggledRepo, cleared, canceled)
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func TestDropGhostAndIssueCardInteractions(t *testing.T) {
	clicked := false
	started := false

	tester := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.DropGhost(design.LightPalette, bizboard.DropGhostProps{
				StatusKey:   "in_progress",
				ColumnTitle: "In Progress",
				IssueNumber: 42,
				IssueTitle:  "Move me here",
			})
			bizboard.IssueCard(design.LightPalette, bizboard.IssueCardProps{
				ID:                  "iss-42",
				LaneStatus:          "todo",
				Number:              42,
				Title:               "Extract board card",
				Repo:                "vibevalley",
				Priority:            "high",
				LiveChip:            &bizboard.CardLiveChip{Label: "Running", Bg: design.LightPalette.OkSoft, Border: design.LightPalette.Accent, Fg: design.LightPalette.OkInk},
				HasProgress:         true,
				ProgressDone:        2,
				ProgressTotal:       3,
				DateLabel:           "Dec 9",
				ParentLabel:         "#10",
				BlockerLabel:        "#11",
				Tags:                []string{"ui", "perf", "arch"},
				ShowStartInProjects: true,
				StartTooltip:        "Start in Projects",
				StartLabel:          "Work",
				OwnerID:             "alice",
				OwnerKind:           "user",
				AssignedAgent:       "worker-1",
				PreviewLabel:        "Media preview",
				OnClick:             func() { clicked = true },
				OnStartInProjects:   func() { started = true },
			})
		})
	}, 360, 480)
	defer tester.Close()
	tester.Frame()

	if _, ok := tester.Find("drop-placeholder-in_progress"); !ok {
		t.Fatalf("expected drop-placeholder-in_progress")
	}
	if _, ok := tester.Find("Move me here"); !ok {
		t.Fatalf("expected ghost title")
	}
	if _, ok := tester.Find("+1"); !ok {
		t.Fatalf("expected +1 overflow tag chip")
	}
	if err := tester.Click("card-start-projects-iss-42"); err != nil {
		t.Fatalf("click start in projects: %v", err)
	}
	if !started {
		t.Fatalf("expected OnStartInProjects callback")
	}
	if err := tester.Click("#42 Extract board card"); err != nil {
		t.Fatalf("click issue card: %v", err)
	}
	if !clicked {
		t.Fatalf("expected OnClick callback")
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}
