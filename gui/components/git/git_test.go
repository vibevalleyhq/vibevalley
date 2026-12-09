package git_test

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	bizgit "vibevalley.dev/vibevalley/gui/components/git"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
)

func TestBranchesPaneCreateCheckoutAndWorktree(t *testing.T) {
	newBranch := myui.NewSignal("feat/new-ui")
	created := ""
	checkedOut := ""
	selectedWT := ""

	tester := myui.NewTester(func() {
		bizgit.BranchesPane(design.LightPalette, bizgit.BranchesPaneProps{
			NewBranchInput: newBranch,
			ActiveWorktree: "/repo/main",
			Branches: []bizgit.BranchItem{
				{Name: "main", Current: true, Upstream: "origin/main"},
				{Name: "feat/ui", Current: false},
				{Name: "origin/main", Remote: true},
			},
			Worktrees: []bizgit.WorktreeItem{
				{Path: "/repo/main", Branch: "main", Main: true},
				{Path: "/repo/wt-ui", Branch: "feat/ui"},
			},
			OnCreateBranch:   func(name string) { created = name },
			OnCheckoutBranch: func(name string) { checkedOut = name },
			OnSelectWorktree: func(w bizgit.WorktreeItem) { selectedWT = w.Path },
		})
	}, 420, 640)
	defer tester.Close()
	tester.Frame()

	if err := tester.Click("right-branch-create"); err != nil {
		t.Fatalf("click right-branch-create: %v", err)
	}
	if created != "feat/new-ui" {
		t.Fatalf("expected created='feat/new-ui', got %q", created)
	}
	if err := tester.Click("branch-row-feat-ui"); err != nil {
		t.Fatalf("click branch-row-feat-ui: %v", err)
	}
	if checkedOut != "feat/ui" {
		t.Fatalf("expected checkedOut='feat/ui', got %q", checkedOut)
	}
	if err := tester.Click("right-worktree-feat-ui"); err != nil {
		t.Fatalf("click right-worktree-feat-ui: %v", err)
	}
	if selectedWT != "/repo/wt-ui" {
		t.Fatalf("expected selectedWT='/repo/wt-ui', got %q", selectedWT)
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func TestCommitsPaneListToDiffDrilldown(t *testing.T) {
	selHash := myui.NewSignal("")
	refreshed := false
	backed := false
	commits := []bizgit.CommitItem{
		{Hash: "abc123456789", ShortHash: "abc1234", Subject: "Extract biz/git pane", Author: "Lucas", RelTime: "2m ago"},
	}

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			bizgit.CommitsPane(design.LightPalette, bizgit.CommitsPaneProps{
				Branch:       "main",
				Commits:      commits,
				SelectedHash: selHash.Get(),
				SelectedDiff: "+hello world",
				OnRefresh:    func() { refreshed = true },
				OnSelectCommit: func(c bizgit.CommitItem) {
					selHash.Set(c.Hash)
				},
				OnBack: func() {
					backed = true
					selHash.Set("")
				},
			})
		})
	}, 460, 600)
	defer tester.Close()
	tester.Frame()

	if err := tester.Click("right-commits-refresh"); err != nil {
		t.Fatalf("click right-commits-refresh: %v", err)
	}
	if !refreshed {
		t.Fatalf("expected OnRefresh called")
	}
	if err := tester.Click("commit-row-abc1234"); err != nil {
		t.Fatalf("click commit-row-abc1234: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("right-commits-back"); !ok {
		t.Fatalf("expected right-commits-back visible in commit diff view")
	}
	if err := tester.Click("right-commits-back"); err != nil {
		t.Fatalf("click right-commits-back: %v", err)
	}
	if !backed {
		t.Fatalf("expected OnBack called")
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func TestChangesPaneStageDiscardCommitAndDiffMode(t *testing.T) {
	commitMsg := myui.NewSignal("feat: extract changes pane")
	var committedMsg, toggledGroup, selectedPath, discardedPath, stagedPath string
	var diffMode widgets.DiffMode = widgets.DiffUnified

	tester := myui.NewTester(func() {
		bizgit.ChangesPane(design.LightPalette, bizgit.ChangesPaneProps{
			Zh:           true,
			CommitMsg:    commitMsg,
			CommitsCount: 3,
			DiffMode:     diffMode,
			Changes: []bizgit.ChangeItem{
				{Path: "src/staged.go", Status: "M", Staged: true, Added: 4, Removed: 1},
				{Path: "src/unstaged.go", Status: "M", Staged: false, Added: 2, Removed: 0},
			},
			DiffOldText:       "old\n",
			DiffNewText:       "new\n",
			OnCommit:          func(msg string, _ int) { committedMsg = msg },
			OnToggleGroup:     func(k string, _ bool) { toggledGroup = k },
			OnSelectFile:      func(it bizgit.ChangeItem) { selectedPath = it.Path },
			OnDiscardFile:     func(it bizgit.ChangeItem) { discardedPath = it.Path },
			OnToggleStageFile: func(it bizgit.ChangeItem) { stagedPath = it.Path },
			OnSetDiffMode:     func(m widgets.DiffMode) { diffMode = m },
		})
	}, 780, 760)
	defer tester.Close()
	tester.Frame()

	for _, splitLbl := range []string{"projects-changes-split", "projects-changes-list-pane", "projects-changes-diff-pane"} {
		if _, ok := tester.Find(splitLbl); !ok {
			t.Fatalf("expected Left|Right split element %q", splitLbl)
		}
	}

	for _, lbl := range []string{
		"projects-git-commit",
		"changes-group-staged",
		"diff-file-unstaged.go",
		"discard-change-unstaged.go",
		"toggle-stage-unstaged.go",
		"Split Diff",
	} {
		if err := tester.Click(lbl); err != nil {
			t.Fatalf("click %s: %v", lbl, err)
		}
	}
	if committedMsg != "feat: extract changes pane" || toggledGroup != "staged" || selectedPath != "src/unstaged.go" || discardedPath != "src/unstaged.go" || stagedPath != "src/unstaged.go" || diffMode != widgets.DiffSplit {
		t.Fatalf("unexpected ChangesPane callback states: commit=%q group=%q sel=%q disc=%q stage=%q mode=%v",
			committedMsg, toggledGroup, selectedPath, discardedPath, stagedPath, diffMode)
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}
