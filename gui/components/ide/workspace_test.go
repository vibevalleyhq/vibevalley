package ide_test

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/ide"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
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
		ide.Sidebar(design.LightPalette, ide.SidebarProps{
			ActiveSessionSig: activeSig,
			MenuOpenSig:      menuSig,
			MountPathSig:     mountPath,
			ReadHeader: func() ide.SidebarHeaderState {
				_ = navRev.Get()
				return ide.SidebarHeaderState{RepoCount: 1, AnyExpanded: true}
			},
			ReadRepos: func() []ide.RepoItem {
				_ = navRev.Get()
				readReposCalls++
				return []ide.RepoItem{{
					ID:           "repo-1",
					Name:         "demo",
					Path:         "/tmp/demo",
					Branch:       "main",
					Expanded:     true,
					IsActiveRepo: true,
				}}
			},
			ReadSessions: func(repoID string) []ide.SessionItem {
				_ = navRev.Get()
				readSessionsCalls++
				return []ide.SessionItem{
					{RowKey: "sess-1", RepoID: repoID, RepoName: "demo", SessionIdx: 0, SessionID: "sess-1", Title: "Session One", LocaleZh: true},
					{RowKey: "sess-2", RepoID: repoID, RepoName: "demo", SessionIdx: 1, SessionID: "sess-2", Title: "Session Two", LocaleZh: true},
				}
			},
			OnSelectSession: func(it ide.SessionItem) {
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
			OnOpenTrajectory: func(it ide.SessionItem) {
				trajID = it.SessionID
			},
		})
	}, 280, 640)
	defer tester.Close()
	tester.Frame()

	reposBefore := readReposCalls
	sessionsBefore := readSessionsCalls

	// Draft status badges are not rendered in the sidebar.
	if _, ok := tester.Find("sidebar-session-draft-badge"); ok {
		t.Fatalf("expected no draft badge rendered in sidebar")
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
	if _, ok := tester.Find("sidebar-session-draft-badge"); ok {
		t.Fatalf("expected no draft badge rendered on inactive sess-1")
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

func TestSidebarCollapsedActiveRepoAlignsWithoutLeftBar(t *testing.T) {
	tester := myui.NewTester(func() {
		ide.Sidebar(design.LightPalette, ide.SidebarProps{
			ReadHeader: func() ide.SidebarHeaderState {
				return ide.SidebarHeaderState{RepoCount: 2, AnyExpanded: false}
			},
			ReadRepos: func() []ide.RepoItem {
				return []ide.RepoItem{
					{
						ID:           "repo-1",
						Name:         "vibevalley",
						Path:         "/Users/demo/projects/vibevalley",
						ParentHint:   "projects",
						Branch:       "main",
						Expanded:     false,
						IsActiveRepo: true,
					},
					{
						ID:           "repo-2",
						Name:         "everme",
						Path:         "/Users/demo/projects/everme",
						ParentHint:   "projects",
						Branch:       "main",
						Expanded:     false,
						IsActiveRepo: false,
					},
				}
			},
		})
	}, 280, 480)
	defer tester.Close()
	tester.Frame()

	activeBtn, ok := tester.Find("repo-vibevalley")
	if !ok {
		t.Fatalf("expected repo-vibevalley button")
	}
	inactiveBtn, ok := tester.Find("repo-everme")
	if !ok {
		t.Fatalf("expected repo-everme button")
	}
	if activeBtn.X != inactiveBtn.X {
		t.Fatalf("expected collapsed active repo button X (%v) to align with inactive repo button X (%v) without extra left indicator bar",
			activeBtn.X, inactiveBtn.X)
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func TestFilesPaneTreeAndOpenFileTabs(t *testing.T) {
	var toggledDir, openedFile, selectedTab, closedTab string
	collapseHits := 0
	backHits := 0
	activeFile := myui.NewSignal("")

	tree := []ide.FileTreeNode{
		{
			ID:        "src",
			Slug:      "src",
			Label:     "src",
			IsDir:     true,
			GitStatus: "M",
			Children: []ide.FileTreeNode{
				{ID: "src/main.go", Slug: "src-main-go", Label: "main.go", GitStatus: "A"},
			},
		},
	}
	openFiles := []ide.OpenFileTab{
		{Path: "src/main.go", Title: "main.go", Slug: "main-go"},
		{Path: "README.md", Title: "README.md", Slug: "readme-md"},
	}

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			ide.FilesPane(design.LightPalette, ide.FilesPaneProps{
				RepoName:       "vibevalley",
				Tree:           tree,
				ExpandedDirs:   map[string]bool{"src": true},
				OpenFiles:      openFiles,
				ActiveOpenFile: activeFile.Get(),
				RenderOpenFile: func(tab ide.OpenFileTab) {
					myui.Text("viewer:" + tab.Path)
				},
				OnBackToTree:     func() { backHits++ },
				OnSelectOpenFile: func(path string) { selectedTab = path },
				OnCloseOpenFile:  func(path string) { closedTab = path },
				OnCollapseAll:    func() { collapseHits++ },
				OnToggleDir:      func(id string) { toggledDir = id },
				OnOpenFile:       func(id string) { openedFile = id },
			})
		})
	}, 760, 520)
	defer tester.Close()
	tester.Frame()

	checkTreeHeader := func() {
		t.Helper()
		button, ok := tester.Find("right-files-collapse-all")
		first, found := tester.Find("tree-node-src")
		if !ok || !found || button.Y+button.H > first.Y {
			t.Fatalf("toolbar overlaps first file status: button=%+v first=%+v", button, first)
		}
	}
	checkTreeHeader()

	for _, lbl := range []string{"tree-node-src", "tree-node-src-main-go", "right-files-collapse-all"} {
		if err := tester.Click(lbl); err != nil {
			t.Fatalf("click %s: %v", lbl, err)
		}
	}
	if toggledDir != "src" || openedFile != "src/main.go" || collapseHits != 1 {
		t.Fatalf("unexpected tree callbacks: dir=%q file=%q collapse=%d", toggledDir, openedFile, collapseHits)
	}

	activeFile.Set("src/main.go")
	tester.Frame()
	checkTreeHeader()
	if _, ok := tester.Find("projects-files-split"); !ok {
		t.Fatalf("expected Left|Right projects-files-split when open file is active")
	}
	if _, ok := tester.Find("tree-node-src-main-go"); !ok {
		t.Fatalf("expected file tree to stay visible on the left alongside open file viewer")
	}
	if _, ok := tester.Find("viewer:src/main.go"); !ok {
		t.Fatalf("expected RenderOpenFile slot for src/main.go")
	}
	for _, lbl := range []string{"open-file-tab-readme-md", "close-open-file-main-go", "right-files-back-tree"} {
		if err := tester.Click(lbl); err != nil {
			t.Fatalf("click %s: %v", lbl, err)
		}
	}
	if selectedTab != "README.md" || closedTab != "src/main.go" || backHits != 1 {
		t.Fatalf("unexpected open-file callbacks: select=%q close=%q back=%d", selectedTab, closedTab, backHits)
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func TestSidebarFloatingMountPopoverAndSessionMenuZeroLayoutShift(t *testing.T) {
	activeSig := myui.NewSignal("sess-1")
	menuSig := myui.NewSignal("")
	mountOpenSig := myui.NewSignal(false)
	mountPath := myui.NewSignal("")
	var mountedPath string

	tester := myui.NewTester(func() {
		ide.Sidebar(design.LightPalette, ide.SidebarProps{
			ActiveSessionSig: activeSig,
			MenuOpenSig:      menuSig,
			MountOpenSig:     mountOpenSig,
			MountPathSig:     mountPath,
			ReadHeader: func() ide.SidebarHeaderState {
				return ide.SidebarHeaderState{RepoCount: 1, AnyExpanded: true}
			},
			ReadRepos: func() []ide.RepoItem {
				return []ide.RepoItem{{
					ID:           "repo-1",
					Name:         "demo",
					Path:         "/tmp/demo",
					Branch:       "main",
					Expanded:     true,
					IsActiveRepo: true,
				}}
			},
			ReadSessions: func(repoID string) []ide.SessionItem {
				return []ide.SessionItem{
					{RowKey: "sess-1", RepoID: repoID, RepoName: "demo", SessionIdx: 0, SessionID: "sess-1", Title: "Session One"},
					{RowKey: "sess-2", RepoID: repoID, RepoName: "demo", SessionIdx: 1, SessionID: "sess-2", Title: "Session Two"},
				}
			},
			OnConfirmMount: func(rawPath string) {
				mountedPath = rawPath
				mountOpenSig.Set(false)
			},
		})
	}, 280, 640)
	defer tester.Close()
	tester.Frame()

	repoBefore, ok := tester.Find("workspace-repo-demo")
	if !ok {
		t.Fatalf("expected workspace-repo-demo")
	}
	sess2Before, ok := tester.Find("sidebar-session-row-sess-2")
	if !ok {
		t.Fatalf("expected sidebar-session-row-sess-2")
	}
	sess1Row, ok := tester.Find("sidebar-session-row-sess-1")
	if !ok {
		t.Fatalf("expected sidebar-session-row-sess-1")
	}
	sess1Btn, ok := tester.Find("project-session-demo-0")
	if !ok {
		t.Fatalf("expected project-session-demo-0")
	}
	sess1More, ok := tester.Find("sidebar-session-more-sess-1")
	if !ok {
		t.Fatalf("expected sidebar-session-more-sess-1")
	}
	if sess1More.Y < sess1Row.Y || sess1More.Y+sess1More.H > sess1Row.Y+sess1Row.H {
		t.Fatalf("expected session more trigger %+v to sit vertically inside session row %+v", sess1More, sess1Row)
	}
	if sess1More.X < sess1Btn.X+sess1Btn.W {
		t.Fatalf("expected session more trigger %+v to sit to the right of session title button %+v", sess1More, sess1Btn)
	}
	if gap := sess2Before.Y - (sess1Row.Y + sess1Row.H); gap < 0 || gap > 8 {
		t.Fatalf("expected sess-2 directly below sess-1 (gap=%.1f, sess1=%+v, sess2=%+v)", gap, sess1Row, sess2Before)
	}

	// 1. Opening Mount Local Repo opens as a floating Popover without pushing repo rows down.
	if err := tester.Click("sidebar-add-repo"); err != nil {
		t.Fatalf("click sidebar-add-repo: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("projects-mount-form"); !ok {
		t.Fatalf("expected floating projects-mount-form popover")
	}
	repoDuringMount, _ := tester.Find("workspace-repo-demo")
	if repoDuringMount.Y != repoBefore.Y {
		t.Fatalf("expected Mount Local Repo popover not to shift repo list Y (%v -> %v)", repoBefore.Y, repoDuringMount.Y)
	}
	mountPath.Set("/Users/demo/repo")
	if err := tester.Click(locales.ProjectsMount()); err != nil {
		t.Fatalf("click projects-mount-confirm: %v", err)
	}
	tester.Frame()
	if mountedPath != "/Users/demo/repo" {
		t.Fatalf("expected OnConfirmMount(/Users/demo/repo), got %q", mountedPath)
	}

	// 2. Opening session ••• menu opens as a floating Menu without pushing sibling session rows down.
	if err := tester.Click("sidebar-session-more-sess-1"); err != nil {
		t.Fatalf("click sidebar-session-more-sess-1: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("sidebar-session-menu-sess-1"); !ok {
		t.Fatalf("expected floating sidebar-session-menu-sess-1")
	}
	sess2DuringMenu, _ := tester.Find("sidebar-session-row-sess-2")
	if sess2DuringMenu.Y != sess2Before.Y {
		t.Fatalf("expected session floating menu not to push sess-2 row down (%v -> %v)", sess2Before.Y, sess2DuringMenu.Y)
	}

	// Escape dismisses the floating menu cleanly.
	tester.Key(0, myui.KeyEscape)
	tester.Frame()
	if menuSig.Get() != "" {
		t.Fatalf("expected menuSig cleared on Escape, got %q", menuSig.Get())
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func TestFilesPanePreservesTreeScrollOnFileClick(t *testing.T) {
	treeScroll := myui.NewScrollState()
	nodes := make([]ide.FileTreeNode, 30)
	openTabs := make([]ide.OpenFileTab, 30)
	for i := range nodes {
		slug := "file-" + string(rune('0'+(i/10))) + string(rune('0'+(i%10))) + "-go"
		path := "src/file_" + string(rune('0'+(i/10))) + string(rune('0'+(i%10))) + ".go"
		nodes[i] = ide.FileTreeNode{
			ID:    path,
			Slug:  slug,
			Label: path[4:],
		}
		openTabs[i] = ide.OpenFileTab{
			Path:  path,
			Title: path[4:],
			Slug:  slug,
		}
	}
	activeFile := myui.NewSignal(nodes[0].ID)

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			ide.FilesPane(design.LightPalette, ide.FilesPaneProps{
				RepoName:       "vibevalley",
				Tree:           nodes,
				OpenFiles:      openTabs[:2],
				ActiveOpenFile: activeFile.Get(),
				TreeScroll:     treeScroll,
				RenderOpenFile: func(tab ide.OpenFileTab) {
					myui.Text("viewer:" + tab.Path)
				},
				OnOpenFile: func(id string) {
					activeFile.Set(id)
				},
			})
		})
	}, 760, 360)
	defer tester.Close()
	tester.Frame()

	treeScroll.ScrollTo(0, 240)
	tester.Frame()
	scrolledY := treeScroll.Y()
	if scrolledY < 160 {
		t.Fatalf("expected files tree to scroll down before click, got Y=%v", scrolledY)
	}

	if err := tester.Click("tree-node-" + nodes[16].Slug); err != nil {
		t.Fatalf("click %s: %v", nodes[16].Slug, err)
	}
	tester.Frame()

	if activeFile.Peek() != nodes[16].ID {
		t.Fatalf("expected activeFile=%q, got %q", nodes[16].ID, activeFile.Peek())
	}
	if afterY := treeScroll.Y(); afterY != scrolledY {
		t.Fatalf("expected files tree scroll Y=%v to stay stable on click, got %v", scrolledY, afterY)
	}
}

func TestBlankProjectHintRemainsVisibleWhileNaming(t *testing.T) {
	var created string
	tt := myui.NewTester(func() {
		ide.Sidebar(design.LightPalette, ide.SidebarProps{
			ProjectNameSig:  myui.NewSignal(""),
			OnCreateProject: func(name string) { created = name },
		})
	}, 280, 640)
	defer tt.Close()
	tt.Frame()
	for _, label := range []string{"sidebar-add-repo", "projects-create-name-input"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	tt.Type("demo")
	tt.Frame()
	hint, visible := tt.Find(locales.ProjectsNoRepositoryRequired())
	field, editable := tt.Find("projects-create-name-input")
	if !visible || !editable || hint.Y+hint.H > field.Y || hint.X+hint.W > 280 {
		t.Fatalf("expected the hint above the name field: hint=%+v field=%+v", hint, field)
	}
	if err := tt.Click("projects-create-confirm"); err != nil || created != "demo" {
		t.Fatalf("create project returned %q, err=%v", created, err)
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("untracked=%v static=%v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestSidebarArchivedSectionAndArchiveUnarchiveMenu(t *testing.T) {
	activeSig := myui.NewSignal("sess-1")
	menuSig := myui.NewSignal("")
	archivedExpanded := myui.NewSignal(false)

	var archivedID, unarchivedID, selectedArchivedID string

	tt := myui.NewTester(func() {
		ide.Sidebar(design.LightPalette, ide.SidebarProps{
			ActiveSessionSig:    activeSig,
			MenuOpenSig:         menuSig,
			ArchivedExpandedSig: archivedExpanded,
			ReadHeader: func() ide.SidebarHeaderState {
				return ide.SidebarHeaderState{RepoCount: 1, AnyExpanded: true}
			},
			ReadRepos: func() []ide.RepoItem {
				return []ide.RepoItem{{
					ID:           "repo-1",
					Name:         "demo",
					Path:         "/tmp/demo",
					Expanded:     true,
					IsActiveRepo: true,
				}}
			},
			ReadSessions: func(repoID string) []ide.SessionItem {
				return []ide.SessionItem{
					{RowKey: "sess-1", RepoID: repoID, RepoName: "demo", SessionIdx: 0, SessionID: "sess-1", Title: "Active Chat"},
				}
			},
			ReadArchivedSessions: func() []ide.SessionItem {
				return []ide.SessionItem{
					{RowKey: "sess-old", RepoID: "repo-1", RepoName: "demo", SessionIdx: 0, SessionID: "sess-old", Title: "Old Chat", Archived: true},
				}
			},
			OnSelectSession: func(it ide.SessionItem) {
				if it.Archived {
					selectedArchivedID = it.SessionID
				}
				activeSig.Set(it.RowKey)
			},
			OnArchiveSession: func(it ide.SessionItem) {
				archivedID = it.SessionID
			},
			OnUnarchiveSession: func(it ide.SessionItem) {
				unarchivedID = it.SessionID
			},
		})
	}, 280, 640)
	defer tt.Close()
	tt.Frame()

	// Active row menu has Archive Conversation.
	if err := tt.Click("sidebar-session-more-sess-1"); err != nil {
		t.Fatalf("click active more: %v", err)
	}
	tt.Frame()
	if err := tt.Click("session-action-archive-sess-1"); err != nil {
		t.Fatalf("click archive action: %v", err)
	}
	tt.Frame()
	if archivedID != "sess-1" {
		t.Fatalf("expected OnArchiveSession(sess-1), got %q", archivedID)
	}

	// Archived section starts collapsed.
	if _, ok := tt.Find("archived-session-sess-old"); ok {
		t.Fatalf("expected archived session hidden while collapsed")
	}
	if err := tt.Click("projects-archived-toggle"); err != nil {
		t.Fatalf("click archived toggle: %v", err)
	}
	tt.Frame()

	// Expanded archived row can be selected and unarchived.
	if err := tt.Click("archived-session-sess-old"); err != nil {
		t.Fatalf("click archived row: %v", err)
	}
	tt.Frame()
	if selectedArchivedID != "sess-old" {
		t.Fatalf("expected OnSelectSession for archived sess-old, got %q", selectedArchivedID)
	}
	if err := tt.Click("sidebar-session-more-sess-old"); err != nil {
		t.Fatalf("click archived more: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("session-action-archive-sess-old"); ok {
		t.Fatalf("archived row menu must not offer Archive Conversation")
	}
	if err := tt.Click("session-action-unarchive-sess-old"); err != nil {
		t.Fatalf("click unarchive action: %v", err)
	}
	tt.Frame()
	if unarchivedID != "sess-old" {
		t.Fatalf("expected OnUnarchiveSession(sess-old), got %q", unarchivedID)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tt.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func TestSidebarSessionMenuSwitchDoesNotClobberActiveMenu(t *testing.T) {
	menuSig := myui.NewSignal("")
	var menuEvents []string

	tt := myui.NewTester(func() {
		ide.Sidebar(design.LightPalette, ide.SidebarProps{
			MenuOpenSig: menuSig,
			ReadRepos: func() []ide.RepoItem {
				return []ide.RepoItem{{ID: "r1", Name: "alpha", Path: "/tmp/alpha", Expanded: true, IsActiveRepo: true}}
			},
			ReadSessions: func(string) []ide.SessionItem {
				return []ide.SessionItem{
					{RowKey: "sess-1", RepoID: "r1", RepoName: "alpha", SessionIdx: 0, SessionID: "sess-1", Title: "First"},
					{RowKey: "sess-2", RepoID: "r1", RepoName: "alpha", SessionIdx: 1, SessionID: "sess-2", Title: "Second"},
				}
			},
			OnSessionMenuChange: func(rowKey string) {
				menuEvents = append(menuEvents, rowKey)
				if menuSig.Peek() != rowKey {
					menuSig.Set(rowKey)
				}
			},
		})
	}, 320, 480)
	defer tt.Close()
	tt.Frame()

	// Open sess-1 menu, then switch shared MenuOpenSig directly to sess-2.
	// Closing sess-1's local signal must NOT emit OnSessionMenuChange("") and clobber sess-2.
	menuSig.Set("sess-1")
	tt.Frame()
	if _, ok := tt.Find("sidebar-session-menu-sess-1"); !ok {
		t.Fatalf("expected sess-1 menu open")
	}
	menuSig.Set("sess-2")
	tt.Frame()
	if got := menuSig.Peek(); got != "sess-2" {
		t.Fatalf("expected MenuOpenSig to stay sess-2 after switch, got %q (events=%v)", got, menuEvents)
	}
	if _, ok := tt.Find("sidebar-session-menu-sess-2"); !ok {
		t.Fatalf("expected sess-2 menu open after switching from sess-1")
	}
}
