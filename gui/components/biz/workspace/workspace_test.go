package workspace_test

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/biz/workspace"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

func TestSidebarKeyedReuseAndMenuZeroListRebuild(t *testing.T) {
	navRev := myui.NewSignal(uint64(0))
	activeSig := myui.NewSignal("sess-1")
	menuSig := myui.NewSignal("")
	mountPath := myui.NewSignal("")

	readReposCalls := 0
	readSessionsCalls := 0
	selectedID := ""
	trajID := ""

	tester := myui.NewTester(func() {
		workspace.Sidebar(components.LightPalette, workspace.SidebarProps{
			ActiveSessionSig: activeSig,
			MenuOpenSig:      menuSig,
			MountPathSig:     mountPath,
			ReadHeader: func() workspace.SidebarHeaderState {
				_ = navRev.Get()
				return workspace.SidebarHeaderState{RepoCount: 1, AnyExpanded: true}
			},
			ReadRepos: func() []workspace.RepoItem {
				_ = navRev.Get()
				readReposCalls++
				return []workspace.RepoItem{{
					ID:           "repo-1",
					Name:         "demo",
					Path:         "/tmp/demo",
					Branch:       "main",
					Expanded:     true,
					IsActiveRepo: true,
				}}
			},
			ReadSessions: func(repoID string) []workspace.SessionItem {
				_ = navRev.Get()
				readSessionsCalls++
				return []workspace.SessionItem{
					{RowKey: "sess-1", RepoID: repoID, RepoName: "demo", SessionIdx: 0, SessionID: "sess-1", Title: "Session One", HasDraft: true, LocaleZh: true},
					{RowKey: "sess-2", RepoID: repoID, RepoName: "demo", SessionIdx: 1, SessionID: "sess-2", Title: "Session Two", LocaleZh: true},
				}
			},
			OnSelectSession: func(it workspace.SessionItem) {
				selectedID = it.SessionID
				activeSig.Set(it.RowKey)
			},
			OnToggleSessionMenu: func(rowKey string) {
				if menuSig.Peek() == rowKey {
					menuSig.Set("")
				} else {
					menuSig.Set(rowKey)
				}
			},
			OnOpenTrajectory: func(it workspace.SessionItem) {
				trajID = it.SessionID
			},
		})
	}, 280, 640)
	defer tester.Close()
	tester.Frame()

	reposBefore := readReposCalls
	sessionsBefore := readSessionsCalls

	// Draft badge is hidden while sess-1 is active.
	if _, ok := tester.Find("sidebar-session-draft-badge"); ok {
		t.Fatalf("expected draft badge hidden while sess-1 is selected")
	}

	// Switching active session must NOT re-run ReadRepos or ReadSessions.
	if err := tester.Click("project-session-demo-1"); err != nil {
		t.Fatalf("click project-session-demo-1: %v", err)
	}
	tester.Frame()
	if selectedID != "sess-2" {
		t.Fatalf("expected OnSelectSession(sess-2), got %q", selectedID)
	}
	if readReposCalls != reposBefore || readSessionsCalls != sessionsBefore {
		t.Fatalf("expected zero list rebuilds on session switch: repos=%d->%d sessions=%d->%d",
			reposBefore, readReposCalls, sessionsBefore, readSessionsCalls)
	}
	// Draft badge now appears on inactive sess-1 via reactive myui.Show.
	if _, ok := tester.Find("sidebar-session-draft-badge"); !ok {
		t.Fatalf("expected draft badge visible on inactive sess-1")
	}

	// Opening context menu must NOT re-run ReadRepos or ReadSessions.
	if err := tester.Click("sidebar-session-more-sess-2"); err != nil {
		t.Fatalf("click sidebar-session-more-sess-2: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("sidebar-session-menu-sess-2"); !ok {
		t.Fatalf("expected sidebar-session-menu-sess-2 visible")
	}
	if readReposCalls != reposBefore || readSessionsCalls != sessionsBefore {
		t.Fatalf("expected zero list rebuilds when opening menu")
	}
	if err := tester.Click("session-action-trajectory-sess-2"); err != nil {
		t.Fatalf("click session-action-trajectory-sess-2: %v", err)
	}
	if trajID != "sess-2" {
		t.Fatalf("expected OnOpenTrajectory(sess-2), got %q", trajID)
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}
