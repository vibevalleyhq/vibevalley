package git

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestParsePorcelainV2ZAndStatus(t *testing.T) {
	sample := "# branch.oid abc123\x00# branch.head main\x00# branch.upstream origin/main\x00# branch.ab +2 -1\x001 M. N... 100644 100644 100644 a b modified file.go\x00? untracked.txt\x00"
	st, err := ParsePorcelainV2Z([]byte(sample))
	if err != nil {
		t.Fatalf("ParsePorcelainV2Z failed: %v", err)
	}
	if st.Head != "abc123" || st.Branch != "main" || st.Ahead != 2 || st.Behind != 1 || len(st.Entries) != 2 {
		t.Fatalf("unexpected parsed git status: %+v", st)
	}
	if st.Entries[0].Path != "modified file.go" || st.Entries[0].Index != Modified || st.Entries[1].Worktree != Untracked {
		t.Fatalf("unexpected entries: %+v", st.Entries)
	}

	repoDir := t.TempDir()
	repo := Open(repoDir)
	if err := repo.InitBranch(context.Background(), "main"); err != nil {
		t.Skipf("git not available: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "hello.txt"), []byte("hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gst, err := repo.Status(context.Background())
	if err != nil {
		t.Fatalf("git status failed: %v", err)
	}
	if len(gst.Entries) != 1 || gst.Entries[0].Path != "hello.txt" || gst.Entries[0].Worktree != Untracked {
		t.Fatalf("unexpected real git status: %+v", gst)
	}
}

func TestCountFileLinesCapsSizeAndSkipsBinary(t *testing.T) {
	dir := t.TempDir()

	txtPath := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(txtPath, []byte("line1\nline2\nline3"), 0o600); err != nil {
		t.Fatalf("write sample.txt: %v", err)
	}
	if got := countFileLines(txtPath); got != 3 {
		t.Fatalf("expected 3 lines, got %d", got)
	}

	binPath := filepath.Join(dir, "blob.bin")
	if err := os.WriteFile(binPath, []byte("hello\x00world\nfoo\n"), 0o600); err != nil {
		t.Fatalf("write blob.bin: %v", err)
	}
	if got := countFileLines(binPath); got != 0 {
		t.Fatalf("expected 0 lines for binary file, got %d", got)
	}

	bigPath := filepath.Join(dir, "huge.log")
	if err := os.WriteFile(bigPath, bytes.Repeat([]byte("a\n"), (maxUntrackedLineCountBytes/2)+100), 0o600); err != nil {
		t.Fatalf("write huge.log: %v", err)
	}
	if got := countFileLines(bigPath); got != 0 {
		t.Fatalf("expected 0 lines for >1 MiB file, got %d", got)
	}
}

func TestRepoCommitRefsAndDiffTotals(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	repo := Open(dir)
	if err := repo.InitBranch(ctx, "main"); err != nil {
		t.Skipf("git not available: %v", err)
	}
	_, _ = repo.runText("config", "user.name", "Tester")
	_, _ = repo.runText("config", "user.email", "tester@example.com")

	hello := filepath.Join(dir, "hello.txt")
	if err := os.WriteFile(hello, []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := repo.Stage("hello.txt"); err != nil {
		t.Fatalf("Stage: %v", err)
	}
	if _, err := repo.CommitStaged("initial commit"); err != nil {
		t.Fatalf("CommitStaged: %v", err)
	}
	if !repo.VerifyRef(ctx, "main") {
		t.Fatal("expected VerifyRef(main) to be true")
	}
	if got := repo.BaseBranch(ctx); got != "main" {
		t.Fatalf("BaseBranch=%q, want main", got)
	}
	if got := repo.CurrentBranch(ctx); got != "main" {
		t.Fatalf("CurrentBranch=%q, want main", got)
	}
	commits := repo.Commits(5)
	if len(commits) != 1 || commits[0].Subject != "initial commit" || commits[0].Author != "Tester" {
		t.Fatalf("unexpected commits: %+v", commits)
	}

	if err := os.WriteFile(hello, []byte("one\ntwo\nthree\nfour\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	added, removed, ok := repo.DiffTotals(ctx)
	if !ok || added != 2 || removed != 0 {
		t.Fatalf("DiffTotals=(%d,%d,%v), want (2,0,true)", added, removed, ok)
	}
	snap := repo.Inspect()
	if !snap.IsRepo || snap.Branch != "main" || snap.Commits != 1 || len(snap.Changes) != 1 {
		t.Fatalf("unexpected Inspect snapshot: %+v", snap)
	}
}
