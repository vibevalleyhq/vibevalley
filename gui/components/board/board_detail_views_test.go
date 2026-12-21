package board_test

import (
	"strings"
	"testing"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func bdMust(t *testing.T, tt *myui.Tester, id string) {
	t.Helper()
	if _, ok := tt.Find(id); !ok {
		t.Fatalf("expected element %q", id)
	}
}

func bdAbsent(t *testing.T, tt *myui.Tester, id string) {
	t.Helper()
	if _, ok := tt.Find(id); ok {
		t.Fatalf("did not expect element %q", id)
	}
}

func bdClick(t *testing.T, tt *myui.Tester, id string) {
	t.Helper()
	if err := tt.Click(id); err != nil {
		t.Fatalf("click %q: %v", id, err)
	}
}

func bdAct(a protocol.IssueAct) protocol.IssueAction { return protocol.IssueActionSay(a) }

func bdActPtr(a protocol.IssueAct) *protocol.IssueAct { return &a }

// ---- display_look.go ----

func TestBoardLookModel(t *testing.T) {
	l := bizboard.DefaultBoardLook()
	if bizboard.IsLookCustomized(l) {
		t.Fatal("default look must not read as customised")
	}
	l = bizboard.ToggleBoardField(l, "tags")
	if !bizboard.IsLookCustomized(l) || l.Fields.Shown("tags") || !l.Fields.Shown("repo") {
		t.Fatalf("toggle tags: %+v", l.Fields)
	}
	l.View = "list"
	l.Density = "compact"
	r := bizboard.ResetBoardLook(l)
	if r.View != "list" || r.Density != "comfortable" || !r.Fields.Shown("tags") {
		t.Fatalf("reset must keep the view tab only: %+v", r)
	}
}

func TestBoardLookPanelInteractions(t *testing.T) {
	look := bizboard.DefaultBoardLook()
	var got bizboard.BoardLook
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.BoardLookPanel(design.LightPalette, bizboard.BoardLookMenuProps{
				Look:     look,
				OnChange: func(next bizboard.BoardLook) { got = next },
			})
		})
	}, 960, 640)
	defer tt.Close()
	tt.Frame()
	for _, id := range []string{"look-menu", "look-groupby-repo", "look-hierarchy-top_level", "look-ordering-priority", "look-density-compact", "look-field-owner", "look-keys", "look-notes"} {
		bdMust(t, tt, id)
	}
	bdAbsent(t, tt, "look-reset")
	bdClick(t, tt, "look-groupby-repo")
	if got.GroupBy != "repo" {
		t.Fatalf("group by: %+v", got)
	}
	bdClick(t, tt, "look-field-owner")
	if got.Fields.Shown("owner") {
		t.Fatalf("owner should be hidden: %+v", got.Fields)
	}
	bdClick(t, tt, "look-density-compact")
	if got.Density != "compact" {
		t.Fatalf("density: %+v", got)
	}
	assertCleanTester(t, tt)
}

func TestBoardLookPanelCustomizedShowsResetAndMenuTrigger(t *testing.T) {
	look := bizboard.ToggleBoardField(bizboard.DefaultBoardLook(), "dates")
	var got bizboard.BoardLook
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.BoardLookMenu(design.LightPalette, bizboard.BoardLookMenuProps{
				Look:     look,
				OnChange: func(next bizboard.BoardLook) { got = next },
			})
		})
	}, 960, 640)
	defer tt.Close()
	tt.Frame()
	bdMust(t, tt, "look-display")
	bdMust(t, tt, "look-active-dot")
	bdClick(t, tt, "look-display")
	bdMust(t, tt, "look-reset")
	bdClick(t, tt, "look-reset")
	if bizboard.IsLookCustomized(got) {
		t.Fatalf("reset should return default look: %+v", got)
	}
	assertCleanTester(t, tt)
}

func TestOlderLink(t *testing.T) {
	clicks := 0
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.OlderLink(design.LightPalette, bizboard.OlderLinkProps{Hidden: 7, OnClick: func() { clicks++ }})
		})
	}, 400, 200)
	defer tt.Close()
	tt.Frame()
	bdClick(t, tt, "board-older-link")
	if clicks != 1 {
		t.Fatalf("clicks=%d", clicks)
	}
	assertCleanTester(t, tt)
}

// ---- sheet_chrome.go ----

func TestIssueSheetWideAndNarrow(t *testing.T) {
	for _, tc := range []struct {
		name        string
		width       float32
		wantSide    bool
		wantDrawer  bool
		wantBackdrp bool
	}{
		{"wide desktop open", 1000, true, false, false},
		{"narrow drawer open", 600, false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var wide *bool
			closed := false
			tt := myui.NewTester(func() {
				myui.Column().Style(style.Width(style.Percent(100)), style.Height(style.Percent(100))).Children(func() {
					bizboard.IssueSheet(design.LightPalette, bizboard.IssueSheetProps{
						Heading:       func() { myui.Text("Heading") },
						Main:          func() { myui.Text("Main body") },
						Side:          func() { myui.Text("Side facts") },
						DesktopOpen:   true,
						DrawerOpen:    true,
						OnWideChange:  func(w bool) { wide = &w },
						OnCloseDrawer: func() { closed = true },
					})
				})
			}, tc.width, 600)
			defer tt.Close()
			tt.Frame()
			tt.Frame()
			bdMust(t, tt, "issue-scroll")
			_, hasSide := tt.Find("issue-inspector")
			if hasSide != (tc.wantSide || tc.wantDrawer) {
				t.Fatalf("inspector present=%v", hasSide)
			}
			_, hasBackdrop := tt.Find("issue-inspector-backdrop")
			if hasBackdrop != tc.wantBackdrp {
				t.Fatalf("backdrop present=%v", hasBackdrop)
			}
			if wide == nil || *wide != tc.wantSide {
				t.Fatalf("OnWideChange=%v want %v", wide, tc.wantSide)
			}
			if tc.wantBackdrp {
				bdClick(t, tt, "issue-inspector-close")
				if !closed {
					t.Fatal("close drawer callback not called")
				}
			}
			assertCleanTester(t, tt)
		})
	}
}

func TestIssueTopBarControls(t *testing.T) {
	var copied, opened string
	var prev, next, expand, toggle, back int
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.IssueTopBar(design.LightPalette, bizboard.IssueTopBarProps{
				Number: 42, StatusKey: "in_progress", StatusLabel: "In progress",
				Parent:   &bizboard.IssueParentCrumb{ID: "p1", Number: 7, Title: "Epic"},
				Position: "3 / 12", HasPrev: true, HasNext: true,
				ShowInspectorToggle: true, InspectorVisible: true,
				OnBack:            func() { back++ },
				OnOpenParent:      func(id string) { opened = id },
				OnCopyNumber:      func(s string) { copied = s },
				OnPrev:            func() { prev++ },
				OnNext:            func() { next++ },
				OnExpand:          func() { expand++ },
				OnToggleInspector: func() { toggle++ },
			})
		})
	}, 960, 200)
	defer tt.Close()
	tt.Frame()
	for _, id := range []string{"issue-top-bar", "issue-trail", "issue-status-pill", "issue-stepper", "issue-more-menu"} {
		bdMust(t, tt, id)
	}
	bdClick(t, tt, "issue-copy-id")
	if copied != "#42" {
		t.Fatalf("copied=%q", copied)
	}
	bdMust(t, tt, "issue-copy-check")
	bdClick(t, tt, "parent-issue")
	if opened != "p1" {
		t.Fatalf("opened=%q", opened)
	}
	bdClick(t, tt, "issue-step-prev")
	bdClick(t, tt, "issue-step-next")
	bdClick(t, tt, "issue-expand")
	bdClick(t, tt, "issue-inspector-toggle")
	bdClick(t, tt, locales.BoardCloseIssueDetail())
	if prev != 1 || next != 1 || expand != 1 || toggle != 1 || back != 1 {
		t.Fatalf("prev=%d next=%d expand=%d toggle=%d back=%d", prev, next, expand, toggle, back)
	}
	assertCleanTester(t, tt)
}

func TestIssueParentCrumbLabel(t *testing.T) {
	if got := (bizboard.IssueParentCrumb{Number: 7, Title: "Epic"}).Label(); got != "#7 Epic" {
		t.Fatalf("label=%q", got)
	}
	if got := (bizboard.IssueParentCrumb{ID: "x"}).Label(); got != locales.BoardParentIssue() {
		t.Fatalf("label=%q", got)
	}
}

func TestIssueMoreMenuActionsAndDangerConfirm(t *testing.T) {
	var traj, note, copied, ran int
	var ref string
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.IssueMoreMenu(design.LightPalette, bizboard.IssueMoreMenuProps{
				IssueNumber:      9,
				OnOpenBodyNote:   func() { note++ },
				OnOpenTrajectory: func() { traj++ },
				OnCopyRef:        func(s string) { copied++; ref = s },
				Danger: &bizboard.IssueDangerAction{
					Label: "Delete issue", TestID: "issue-delete", Question: "Delete #9?",
					Consequences: []string{"Its body note stays", "Runs are kept"},
					Run:          func() { ran++ },
				},
			})
		})
	}, 960, 480)
	defer tt.Close()
	tt.Frame()
	bdClick(t, tt, "issue-more-menu")
	bdMust(t, tt, "issue-open-body-note")
	bdMust(t, tt, "issue-open-trajectory")
	bdAbsent(t, tt, "issue-peek-expand")
	bdClick(t, tt, "issue-open-trajectory")
	if traj != 1 {
		t.Fatalf("trajectory=%d", traj)
	}
	bdClick(t, tt, "issue-more-menu")
	bdClick(t, tt, "issue-copy-ref")
	if copied != 1 || ref != "#9" {
		t.Fatalf("copied=%d ref=%q", copied, ref)
	}
	bdClick(t, tt, "issue-more-menu")
	bdClick(t, tt, "issue-more-issue-delete")
	if ran != 0 {
		t.Fatal("danger must ask first")
	}
	bdMust(t, tt, "issue-delete-consequences")
	bdClick(t, tt, "issue-delete")
	if ran != 1 {
		t.Fatalf("ran=%d", ran)
	}
	assertCleanTester(t, tt)
}

func TestIssueMoreMenuEmptyRendersNothing(t *testing.T) {
	tt := myui.NewTester(func() {
		myui.Column().Children(func() { bizboard.IssueMoreMenu(design.LightPalette, bizboard.IssueMoreMenuProps{}) })
	}, 400, 200)
	defer tt.Close()
	tt.Frame()
	bdAbsent(t, tt, "issue-more-menu")
	assertCleanTester(t, tt)
}

func TestClosedBannerReopenControlAndProperty(t *testing.T) {
	var reopened []string
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.IssueClosedBanner(design.LightPalette, bizboard.IssueClosedBannerProps{
				Note: "Done · read only",
				Right: func() {
					bizboard.ReopenControl(design.LightPalette, bizboard.ReopenControlProps{
						Targets:  []bizboard.ReopenTarget{{Status: "todo", Label: "Todo"}, {Status: "in_progress", Label: "In progress"}},
						OnReopen: func(s string) { reopened = append(reopened, s) },
					})
				},
			})
			bizboard.Property(design.LightPalette, bizboard.PropertyProps{Label: "Repo", Icon: "repos", Value: func() { myui.Text("vibevalley") }})
			bizboard.SheetLabel(design.LightPalette, "Properties", true, false)
			bizboard.SheetMore(design.LightPalette, func() { myui.Text("Written 3d ago") })
		})
	}, 960, 480)
	defer tt.Close()
	tt.Frame()
	bdMust(t, tt, "issue-closed-banner")
	bdMust(t, tt, "property-Repo")
	bdMust(t, tt, "sheet-label-Properties")
	bdClick(t, tt, "todo-reopen")
	bdClick(t, tt, "todo-reopen-where")
	bdClick(t, tt, "todo-reopen-in_progress")
	if strings.Join(reopened, ",") != "todo,in_progress" {
		t.Fatalf("reopened=%v", reopened)
	}
	bdAbsent(t, tt, "sheet-more-body")
	bdClick(t, tt, locales.RailMore())
	bdMust(t, tt, "sheet-more-body")
	assertCleanTester(t, tt)
}

// ---- stage_acts.go ----

func TestLiveHeroOfQuietDetection(t *testing.T) {
	now := int64(10_000_000)
	h := bizboard.LiveHeroOf(bizboard.LiveHeroInput{NowMs: now, Open: true, Working: true, SinceMs: now - 90_000, Doing: "Editing files", AgentName: "Codex"})
	if h == nil || h.Tone != "water" || !h.Pulse || h.Title != "Editing files" || h.Sub != "Codex · 1m" {
		t.Fatalf("working hero: %+v", h)
	}
	q := bizboard.LiveHeroOf(bizboard.LiveHeroInput{NowMs: now, Open: true, Working: true, SinceMs: now - 600_000, QuietSinceMs: now - 180_000, Doing: "Editing files"})
	if q == nil || q.Tone != "wheat" || q.Pulse || !q.Quiet || !strings.Contains(q.Title, "Quiet for 3m") {
		t.Fatalf("quiet hero: %+v", q)
	}
	notQuiet := bizboard.LiveHeroOf(bizboard.LiveHeroInput{NowMs: now, Open: true, Working: true, SinceMs: now - 600_000, QuietSinceMs: now - 179_999})
	if notQuiet == nil || notQuiet.Quiet {
		t.Fatalf("under 3m must not be quiet: %+v", notQuiet)
	}
	merged := bizboard.LiveHeroOf(bizboard.LiveHeroInput{NowMs: now, Open: true, MergedPRNumber: 5, MergedPRURL: "https://x/5"})
	if merged == nil || merged.Tone != "leaf" || !strings.Contains(merged.Title, "#5") {
		t.Fatalf("merged hero: %+v", merged)
	}
	if bizboard.LiveHeroOf(bizboard.LiveHeroInput{NowMs: now, Open: false, Working: true}) != nil ||
		bizboard.LiveHeroOf(bizboard.LiveHeroInput{NowMs: now, Open: true}) != nil {
		t.Fatal("closed or idle must have no hero")
	}
}

func TestLiveHeroBannerActions(t *testing.T) {
	stage := protocol.IssueStage{State: protocol.IssueStageKindWorking, Acts: []protocol.IssueAction{
		bdAct(protocol.IssueActTell), protocol.IssueActionStop(protocol.IssueActStop), bdAct(protocol.IssueActComplete),
	}}
	var tell, stop, done int
	var traj string
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.LiveHeroBanner(design.LightPalette, bizboard.LiveHeroBannerProps{
				Hero:   bizboard.LiveHero{Tone: "water", Pulse: true, Title: "Editing", Sub: "Codex · 1m", SessionID: "s1"},
				Stage:  stage,
				OnTell: func() { tell++ }, OnStop: func() { stop++ }, OnComplete: func() { done++ },
				OnOpenTrajectory: func(id string) { traj = id },
			})
		})
	}, 960, 200)
	defer tt.Close()
	tt.Frame()
	bdMust(t, tt, "issue-live-hero-pulse")
	for _, id := range []string{"issue-hero-tell", "issue-hero-stop", "issue-hero-trajectory", "issue-hero-complete"} {
		bdClick(t, tt, id)
	}
	if tell != 1 || stop != 1 || done != 1 || traj != "s1" {
		t.Fatalf("tell=%d stop=%d done=%d traj=%q", tell, stop, done, traj)
	}
	assertCleanTester(t, tt)
}

func TestLiveHeroBannerHidesUnofferedActs(t *testing.T) {
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.LiveHeroBanner(design.LightPalette, bizboard.LiveHeroBannerProps{
				Hero:  bizboard.LiveHero{Tone: "wheat", Quiet: true, Title: "Quiet"},
				Stage: protocol.IssueStage{State: protocol.IssueStageKindWorking, Acts: []protocol.IssueAction{bdAct(protocol.IssueActTell)}},
			})
		})
	}, 960, 200)
	defer tt.Close()
	tt.Frame()
	bdAbsent(t, tt, "issue-hero-tell")
	bdMust(t, tt, "issue-live-hero-dot")
	for _, id := range []string{"issue-hero-stop", "issue-hero-complete", "issue-hero-trajectory", "issue-live-hero-pulse"} {
		bdAbsent(t, tt, id)
	}
	assertCleanTester(t, tt)
}

func TestIssueAskCardQuestionsActsAndReply(t *testing.T) {
	stage := protocol.IssueStage{
		State: protocol.IssueStageKindAsking, Lead: bdActPtr(protocol.IssueActAnswer),
		Acts: []protocol.IssueAction{bdAct(protocol.IssueActAnswer), bdAct(protocol.IssueActReject), bdAct(protocol.IssueActStop), bdAct(protocol.IssueActClose)},
	}
	text := myui.NewSignal("")
	var acts []protocol.IssueAct
	var option string
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.IssueAskCard(design.LightPalette, bizboard.IssueAskCardProps{
				Stage: stage, Tone: "wheat", Head: "Needs you", Line: "Which database?", SessionID: "s1",
				Questions:      []protocol.Question{{Question: "DB?", Options: []string{"sqlite", "pg"}}},
				Text:           text,
				OnAct:          func(a protocol.IssueAct) { acts = append(acts, a) },
				OnAnswerOption: func(o string) { option = o },
			})
		})
	}, 960, 600)
	defer tt.Close()
	tt.Frame()
	for _, id := range []string{"issue-ask", "issue-ask-line", "issue-ask-trajectory", locales.MobileEnterMessage(), "answer-option-sqlite", locales.SharedActAnswer(), locales.SharedActReject()} {
		bdMust(t, tt, id)
	}
	// stop and close are the page's own: never offered as extra buttons.
	bdAbsent(t, tt, "act-stop")
	bdAbsent(t, tt, "act-close")
	bdClick(t, tt, "answer-option-pg")
	if option != "pg" {
		t.Fatalf("option=%q", option)
	}
	bdClick(t, tt, locales.SharedActReject())
	bdClick(t, tt, locales.SharedActAnswer())
	if len(acts) != 2 || acts[0] != protocol.IssueActReject || acts[1] != protocol.IssueActAnswer {
		t.Fatalf("acts=%v", acts)
	}
	assertCleanTester(t, tt)
}

func TestIssueAskCardMultiQuestionComposesReply(t *testing.T) {
	text := myui.NewSignal("")
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.IssueAskCard(design.LightPalette, bizboard.IssueAskCardProps{
				Stage: protocol.IssueStage{State: protocol.IssueStageKindAsking}, Tone: "wheat", Head: "Needs you", Text: text,
				Questions: []protocol.Question{{Question: "DB?", Options: []string{"pg"}}, {Question: "Cache?", Options: []string{"redis"}}},
			})
		})
	}, 960, 600)
	defer tt.Close()
	tt.Frame()
	bdClick(t, tt, "answer-option-pg")
	bdClick(t, tt, "answer-option-redis")
	if got := text.Peek(); got != "DB?: pg\nCache?: redis" {
		t.Fatalf("composed=%q", got)
	}
	assertCleanTester(t, tt)
}

func TestOtherActsAndComposeAnswerLine(t *testing.T) {
	stage := protocol.IssueStage{Lead: bdActPtr(protocol.IssueActComplete), Acts: []protocol.IssueAction{
		bdAct(protocol.IssueActComplete), bdAct(protocol.IssueActReject), bdAct(protocol.IssueActClose), bdAct(protocol.IssueActStop), bdAct(protocol.IssueActTell),
	}}
	got := bizboard.OtherActs(stage)
	if len(got) != 2 || got[0] != protocol.IssueActReject || got[1] != protocol.IssueActTell {
		t.Fatalf("others=%v", got)
	}
	if !bizboard.StageHasAct(stage, protocol.IssueActStop) || bizboard.StageHasAct(stage, protocol.IssueActStart) {
		t.Fatal("StageHasAct")
	}
	if bizboard.ComposeAnswerLine("", "Q", "a") != "Q: a" || bizboard.ComposeAnswerLine(" x ", "Q", "a") != "x\nQ: a" {
		t.Fatal("ComposeAnswerLine")
	}
}

func TestActLinesPendingSayAgainTakeBack(t *testing.T) {
	var again, back, retry, putBack string
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.ActLines(design.LightPalette, bizboard.ActLinesProps{
				Move:       &bizboard.PendingMove{Key: "m1", Reason: "No runtime"},
				Words:      []bizboard.PendingWord{{Key: "w1", Text: "please retry", Failed: true, Reason: "offline"}, {Key: "w2", Text: "ok"}},
				OnSayAgain: func(k string) { again = k }, OnTakeBack: func(k string) { back = k },
				OnRetryMove: func(k string) { retry = k }, OnPutBackMove: func(k string) { putBack = k },
			})
		})
	}, 960, 400)
	defer tt.Close()
	tt.Frame()
	bdMust(t, tt, "issue-pending-acts")
	bdClick(t, tt, "said-retry")
	bdClick(t, tt, "said-take-back")
	bdClick(t, tt, "move-retry")
	bdClick(t, tt, "move-put-back")
	if again != "w1" || back != "w1" || retry != "m1" || putBack != "m1" {
		t.Fatalf("again=%q back=%q retry=%q putBack=%q", again, back, retry, putBack)
	}
	assertCleanTester(t, tt)
}

// ---- todo_talk.go ----

func TestTodoTalkCardDraftAndQuestions(t *testing.T) {
	text := myui.NewSignal("")
	var drafted []string
	cancelled := 0
	build := func(props bizboard.TodoTalkCardProps) *myui.Tester {
		props.Text = text
		props.OnDraft = func(w string) { drafted = append(drafted, w) }
		props.OnCancelDraft = func() { cancelled++ }
		tt := myui.NewTester(func() {
			myui.Column().Children(func() { bizboard.TodoTalkCard(design.LightPalette, props) })
		}, 960, 600)
		tt.Frame()
		return tt
	}

	tt := build(bizboard.TodoTalkCardProps{Drafting: true, DrafterName: "Codex", CanRefine: false})
	bdMust(t, tt, "issue-talk-pulse")
	bdClick(t, tt, "issue-draft")
	if len(drafted) != 0 {
		t.Fatal("disabled Draft must not fire")
	}
	assertCleanTester(t, tt)
	tt.Close()

	text.Set("make it small")
	tt = build(bizboard.TodoTalkCardProps{Refined: true, CanRefine: true, RefineOpen: true})
	bdAbsent(t, tt, "issue-talk-pulse")
	bdClick(t, tt, "issue-draft")
	bdClick(t, tt, "issue-draft-cancel")
	if len(drafted) != 1 || drafted[0] != "make it small" || cancelled != 1 {
		t.Fatalf("drafted=%v cancelled=%d", drafted, cancelled)
	}
	assertCleanTester(t, tt)
	tt.Close()

	text.Set("")
	tt = build(bizboard.TodoTalkCardProps{
		CanRefine: true, RefineOpen: true,
		Questions: []protocol.Question{{Question: "Scope?", Options: []string{"small", "large"}}},
	})
	bdAbsent(t, tt, "issue-draft-cancel") // pending questions keep the box open
	bdClick(t, tt, "answer-option-large")
	if text.Peek() != "large" {
		t.Fatalf("single question option fills the box, got %q", text.Peek())
	}
	assertCleanTester(t, tt)
	tt.Close()

	if !bizboard.TodoTalkVisible(true, bizboard.TodoTalkCardProps{Drafting: true}) ||
		bizboard.TodoTalkVisible(false, bizboard.TodoTalkCardProps{Drafting: true}) ||
		bizboard.TodoTalkVisible(true, bizboard.TodoTalkCardProps{}) {
		t.Fatal("TodoTalkVisible")
	}
}

func TestQueuedBannerSaveBarAndTriage(t *testing.T) {
	var unq, saved, ready, openDraft int
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.QueuedBanner(design.LightPalette, bizboard.QueuedBannerProps{AgoText: "2m", OnUnqueue: func() { unq++ }})
			bizboard.TodoSaveBar(design.LightPalette, bizboard.TodoSaveBarProps{Edited: true, CanSave: true, State: bizboard.SaveSaving, OnSave: func() { saved++ }})
			bizboard.TodoTriageActions(design.LightPalette, bizboard.TodoTriageActionsProps{
				Backlog: true, Startable: true, Polish: true,
				OnMarkReady: func() { ready++ }, OnOpenDraft: func() { openDraft++ },
			})
		})
	}, 960, 480)
	defer tt.Close()
	tt.Frame()
	bdMust(t, tt, "issue-unsaved-dot")
	bdMust(t, tt, "issue-save-status")
	bdClick(t, tt, "issue-queued-banner")
	bdClick(t, tt, "issue-unqueue")
	bdClick(t, tt, "issue-save")
	bdClick(t, tt, "todo-mark-ready")
	bdClick(t, tt, "issue-draft-toggle")
	if unq != 1 || saved != 1 || ready != 1 || openDraft != 1 {
		t.Fatalf("unq=%d saved=%d ready=%d openDraft=%d", unq, saved, ready, openDraft)
	}
	assertCleanTester(t, tt)
}

func TestTodoSaveBarHiddenWhenIdle(t *testing.T) {
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.TodoSaveBar(design.LightPalette, bizboard.TodoSaveBarProps{State: bizboard.SaveIdle})
			bizboard.TodoTriageActions(design.LightPalette, bizboard.TodoTriageActionsProps{Backlog: false})
		})
	}, 400, 200)
	defer tt.Close()
	tt.Frame()
	bdAbsent(t, tt, "issue-save-bar")
	bdAbsent(t, tt, "todo-triage-actions")
	assertCleanTester(t, tt)
}
