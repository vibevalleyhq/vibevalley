package projects

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"vibevalley.dev/vibevalley/gui/host/workspace"
)

func initTestGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	run("init", "-b", "main")
	run("config", "user.email", "test@vibevalley.dev")
	run("config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "README.md")
	run("commit", "-m", "init")
	return dir
}

func TestWorkspaceRepoServiceHydratesOnFocusAndSharesAcrossSessions(t *testing.T) {
	dir := initTestGitRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# updated\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	pg := New()
	defer pg.Close()

	repo := &RepoEntry{
		ID:   "repo-demo",
		Name: "demo",
		Path: dir,
	}
	repo.Layout.OpenChatSession("sess-1", "vivian", dir, new("First"))
	repo.Layout.OpenChatSession("sess-2", "vivian", dir, new("Second"))
	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	pg.RightPaneOpen = false // Even with the right pane closed, focusing the workspace hydrates changes.

	pg.focusWorkspaceRepo(nil, repo)

	if got, want := pg.FocusedRepoDir(), workspace.CanonicalRepoDir(dir); got != want {
		t.Fatalf("FocusedRepoDir = %q, want %q", got, want)
	}
	if !repo.GitLoaded || !repo.TreeLoaded {
		t.Fatalf("expected focused workspace hydrated even when RightPaneOpen=false: git=%v tree=%v", repo.GitLoaded, repo.TreeLoaded)
	}
	if len(repo.Changes) != 1 || repo.Changes[0].Path != "README.md" {
		t.Fatalf("expected README.md change detected on focus, got %+v", repo.Changes)
	}

	// Mutating a second file and calling RefreshFocusedWorkspace updates the shared repo snapshot.
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pg.RefreshFocusedWorkspace()

	if len(repo.Changes) != 2 {
		t.Fatalf("expected 2 changes after RefreshFocusedWorkspace, got %+v", repo.Changes)
	}
}
