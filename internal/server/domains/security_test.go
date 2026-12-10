package domains

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestIssueServiceResolveRepoDirTraversalAndSingleGitDiff(t *testing.T) {
	env := newTestEnv(t)

	// Traversal and unmounted absolute paths must resolve to "".
	if got := env.issue.resolveRepoDir(env.ctx, "../.."); got != "" {
		t.Fatalf("expected empty dir for traversal, got %q", got)
	}
	unmountedAbs := t.TempDir()
	if got := env.issue.resolveRepoDir(env.ctx, unmountedAbs); got != "" {
		t.Fatalf("expected empty dir for unmounted absolute path, got %q", got)
	}

	// Create a real git repo under <workRoot>/repos/demo and verify single-pass populateGitChanges.
	repoDir := filepath.Join(env.store.WorkRoot, "repos", "demo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(context.Background(), "git", append([]string{"-C", repoDir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repoDir, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "b.go"), []byte("package b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "a.go", "b.go")
	runGit("commit", "-m", "initial")

	// Modify both files without committing.
	if err := os.WriteFile(filepath.Join(repoDir, "a.go"), []byte("package a\n// edited a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "b.go"), []byte("package b\n// edited b\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if got := env.issue.resolveRepoDir(env.ctx, "demo"); got != repoDir {
		t.Fatalf("expected resolveRepoDir(demo) = %q, got %q", repoDir, got)
	}

	out := protocol.Changes{
		Repo:        "demo",
		Base:        "main",
		Commits:     []protocol.Commit{},
		Files:       []protocol.ChangedFile{},
		Uncommitted: []protocol.UncommittedItem{},
		Conflicts:   []string{},
	}
	env.issue.populateGitChanges(env.ctx, repoDir, &out)
	if len(out.Commits) != 1 || len(out.Files) != 2 {
		t.Fatalf("expected 1 commit and 2 changed files, got commits=%d files=%+v", len(out.Commits), out.Files)
	}
	for _, f := range out.Files {
		if f.Patch == nil || !strings.Contains(*f.Patch, "edited") {
			t.Fatalf("expected patch content for %s, got %v", f.Path, f.Patch)
		}
	}
}
