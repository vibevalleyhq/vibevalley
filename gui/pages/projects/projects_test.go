package projects_test

import (
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizchat "vibevalley.dev/vibevalley/gui/components/biz/chat"
	bizworkspace "vibevalley.dev/vibevalley/gui/components/biz/workspace"
	pagesprojects "vibevalley.dev/vibevalley/gui/pages/projects"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

func TestProjectsPageDomainSignalsIsolation(t *testing.T) {
	dom := pagesprojects.NewDomainSignals(true, true, "files")
	dom.ApplyAtomic("sess-1", "", true, true, "files")
	if dom.NavRev.Peek() != 0 || dom.FeedRev.Peek() != 0 || dom.ComposerRev.Peek() != 0 || dom.RightHubRev.Peek() != 0 {
		t.Fatalf("ApplyAtomic must not bump domain revisions")
	}

	dom.Bump(pagesprojects.DomainFeed | pagesprojects.DomainComposer)
	if dom.FeedRev.Peek() != 1 || dom.ComposerRev.Peek() != 1 {
		t.Fatalf("expected feed/composer revs=1, got %d/%d", dom.FeedRev.Peek(), dom.ComposerRev.Peek())
	}
	if dom.NavRev.Peek() != 0 || dom.RightHubRev.Peek() != 0 {
		t.Fatalf("expected nav/rightHub revs unchanged, got %d/%d", dom.NavRev.Peek(), dom.RightHubRev.Peek())
	}

	fp1 := pagesprojects.ComputeRightHubFingerprint(pagesprojects.RightHubFingerprintInput{
		ActiveRepoID:   "repo-1",
		RightPaneOpen:  true,
		ActiveRightTab: "files",
		OpenFilePaths:  []string{"a.go"},
	})
	fp2 := pagesprojects.ComputeRightHubFingerprint(pagesprojects.RightHubFingerprintInput{
		ActiveRepoID:   "repo-1",
		RightPaneOpen:  true,
		ActiveRightTab: "files",
		OpenFilePaths:  []string{"a.go"},
	})
	if fp1 != fp2 {
		t.Fatalf("expected identical RightHubFingerprints to be equal")
	}
}

func TestProjectsPageLayoutPreservesMainStageAcrossPaneToggles(t *testing.T) {
	dom := pagesprojects.NewDomainSignals(true, true, "files")
	dom.ApplyAtomic("sess-1", "", true, true, "files")
	sideW := myui.NewSignal[float32](256)
	rightW := myui.NewSignal[float32](376)
	draft := myui.NewSignal("")
	focused := myui.NewSignal(false)
	modelOpen := myui.NewSignal(false)
	modeOpen := myui.NewSignal(false)
	modelSearch := myui.NewSignal("")

	var inputEl myui.Element
	readSessionsCalls := 0

	tester := myui.NewTester(func() {
		pagesprojects.RenderLayout(components.LightPalette, pagesprojects.LayoutProps{
			SidebarVisible:   dom.SidebarVisible.Get,
			RightPaneVisible: dom.RightPaneOpen.Get,
			SidebarWidth:     sideW,
			RightPaneWidth:   rightW,
			RenderSidebar: func() {
				bizworkspace.Sidebar(components.LightPalette, bizworkspace.SidebarProps{
					ActiveSessionSig: dom.ActiveSession,
					MenuOpenSig:      dom.SessionMenuOpen,
					ReadHeader: func() bizworkspace.SidebarHeaderState {
						_ = dom.NavRev.Get()
						return bizworkspace.SidebarHeaderState{RepoCount: 1, AnyExpanded: true}
					},
					ReadRepos: func() []bizworkspace.RepoItem {
						_ = dom.NavRev.Get()
						return []bizworkspace.RepoItem{{ID: "r1", Name: "demo", Path: "/tmp/demo", Expanded: true, IsActiveRepo: true}}
					},
					ReadSessions: func(repoID string) []bizworkspace.SessionItem {
						_ = dom.NavRev.Get()
						readSessionsCalls++
						return []bizworkspace.SessionItem{
							{RowKey: "sess-1", RepoID: repoID, RepoName: "demo", SessionIdx: 0, SessionID: "sess-1", Title: "One"},
							{RowKey: "sess-2", RepoID: repoID, RepoName: "demo", SessionIdx: 1, SessionID: "sess-2", Title: "Two"},
						}
					},
					OnSelectSession: func(it bizworkspace.SessionItem) {
						dom.ApplyAtomic(it.RowKey, "", dom.SidebarVisible.Peek(), dom.RightPaneOpen.Peek(), dom.ActiveRightTab.Peek())
						dom.Bump(pagesprojects.DomainFeed | pagesprojects.DomainComposer)
					},
				})
			},
			RenderMainStage: func() {
				myui.Column().Label("projects-main-stage").Style(style.Grow(1), style.MinWidth(0), style.Height(style.Percent(100))).Children(func() {
					bizchat.Composer(components.LightPalette, bizchat.ComposerProps{
						DraftSig:       draft,
						FocusedSig:     focused,
						ModelMenuSig:   modelOpen,
						ModeMenuSig:    modeOpen,
						ModelSearchSig: modelSearch,
						ReadSnapshot: func() bizchat.ComposerSnapshot {
							_ = dom.ComposerRev.Get()
							return bizchat.ComposerSnapshot{SessionID: dom.ActiveSession.Peek(), RuntimeDisplayName: "Antigravity"}
						},
						IsInputFocused: func() bool { return focused.Peek() },
						OnBindInput:    func(el myui.Element) { inputEl = el },
					})
				})
			},
			RenderRightPane: func() {
				myui.Box().Label("projects-right-pane-stub").Style(style.Grow(1), style.Height(style.Percent(100)))
			},
		})
	}, 1440, 900)
	defer tester.Close()
	tester.Frame()

	initialInput := inputEl
	sessionsBefore := readSessionsCalls

	// Toggle RightPaneOpen and SidebarVisible -> Composer must stay mounted (zero teardown).
	dom.RightPaneOpen.Set(false)
	tester.Frame()
	if _, ok := tester.Find("projects-right-pane-stub"); ok {
		t.Fatalf("expected right pane hidden after RightPaneOpen=false")
	}
	if inputEl != initialInput {
		t.Fatalf("expected Composer element identity preserved across RightPaneOpen toggle")
	}

	// Switch session in sidebar -> zero session list rebuild, Composer element preserved.
	if err := tester.Click("project-session-demo-1"); err != nil {
		t.Fatalf("click project-session-demo-1: %v", err)
	}
	tester.Frame()
	if readSessionsCalls != sessionsBefore {
		t.Fatalf("expected zero ReadSessions rebuilds on session switch (%d -> %d)", sessionsBefore, readSessionsCalls)
	}
	if inputEl != initialInput {
		t.Fatalf("expected Composer element identity preserved across session switch")
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}
