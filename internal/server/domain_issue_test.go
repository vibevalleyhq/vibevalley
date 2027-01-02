package server

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/media/storage"
	noteengine "vibevalley.dev/vibevalley/internal/note/engine"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func openTestIssueService(t *testing.T, onDone func(context.Context, string)) (*issueService, string, *protocol.SliceMask) {
	t.Helper()
	ctx := context.Background()
	home := t.TempDir()
	workRoot := filepath.Join(home, "work")
	sqlSvc, err := store.OpenStore(ctx, home)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = sqlSvc.Close() })

	clk := kitcore.NewManualClock(1_735_000_000_000)
	tasks := kitcore.NewTaskGroup(ctx)
	t.Cleanup(func() { _ = tasks.Shutdown(time.Second) })

	var svc *issueService
	noteSvc := noteengine.Open(ctx, noteengine.Deps{
		SQL:     sqlSvc,
		Storage: storage.NewMemoryBackend(clk),
		Clock:   clk,
		Home:    home,
		Tasks:   tasks,
		IssueBodyNoteID: func(ctx context.Context, ref string) (string, string, bool) {
			if svc == nil {
				return "", "", false
			}
			iss, apiErr := svc.Get(ctx, ref)
			if apiErr != nil {
				return "", "", false
			}
			return iss.Id, iss.BodyNoteId, true
		},
		SetIssueBodyNote: func(ctx context.Context, issueID, noteID string) error {
			if svc == nil {
				return errors.New("issue service unavailable")
			}
			_, apiErr := svc.SetBodyNote(ctx, issueID, noteID)
			if apiErr != nil {
				return errors.New(apiErr.Message)
			}
			return nil
		},
	})

	var synced protocol.SliceMask
	sqlSvc.SetOnDomainDirty(func(mask protocol.SliceMask, _ []protocol.DomainStampKind) {
		synced |= mask
	})
	var seq int64
	svc = openIssueService(ctx, issueDeps{
		IssueRepo:         sqlSvc.Issue,
		SessionRepo:       sqlSvc.Session,
		SessionsForIssues: sqlSvc.SessionsForIssues,
		Clock:             clk,
		WorkRoot:          workRoot,
		OnDone:            onDone,
		CreateBodyNote:    noteSvc.CreateIssueBodyNote,
		AttachBodyNote:    noteSvc.AttachNoteToIssue,
		DeleteBodyNote: func(ctx context.Context, noteID string) error {
			if apiErr := noteSvc.Delete(ctx, protocol.NoteId(noteID)); apiErr != nil {
				return errors.New(apiErr.Message)
			}
			return nil
		},
		SyncBodyNote: noteSvc.SyncIssueBodyNote,
		NextSeq: func(_ context.Context) int64 {
			seq++
			return seq
		},
	})
	return svc, workRoot, &synced
}

func TestIssueServiceIsolatedLifecycleAndRanking(t *testing.T) {
	ctx := context.Background()
	doneCalls := 0
	svc, _, synced := openTestIssueService(t, func(_ context.Context, _ string) {
		doneCalls++
	})

	a, apiErr := svc.Create(ctx, protocol.IssueRequest{Title: "First"})
	if apiErr != nil || a.Issue.Number <= 0 {
		t.Fatalf("create A: %+v err=%v", a, apiErr)
	}
	b, _ := svc.Create(ctx, protocol.IssueRequest{Title: "Second"})
	c, _ := svc.Create(ctx, protocol.IssueRequest{Title: "Third"})

	beforeA := a.Issue.Id
	if _, apiErr := svc.Update(ctx, protocol.IssueUpdateInput{Id: c.Issue.Id, Before: &beforeA}); apiErr != nil {
		t.Fatalf("reorder C before A: %v", apiErr)
	}
	list := svc.List(ctx, protocol.IssueFilter{})
	byID := make(map[string]protocol.Issue, len(list))
	for _, it := range list {
		byID[it.Id] = it
	}
	if core.IssueOrder(byID[c.Issue.Id], byID[a.Issue.Id]) >= 0 {
		t.Fatalf("expected C ordered before A via core.IssueOrder, got C.Rank=%v A.Rank=%v",
			byID[c.Issue.Id].Rank, byID[a.Issue.Id].Rank)
	}
	_ = b

	if _, apiErr := svc.CommentCreate(ctx, protocol.IssueCommentCreateInput{Id: a.Issue.Id, Text: "Solid!"}); apiErr != nil {
		t.Fatalf("comment create: %v", apiErr)
	}
	if comments, apiErr := svc.CommentList(ctx, a.Issue.Id); apiErr != nil || len(comments) != 1 {
		t.Fatalf("comment list: len=%d err=%v", len(comments), apiErr)
	}

	*synced = 0
	if _, apiErr := svc.UpdateStatus(ctx, protocol.IssueStatusUpdateInput{Id: a.Issue.Id, Status: protocol.IssueStatusDone}); apiErr != nil {
		t.Fatalf("issue done: %v", apiErr)
	}
	if *synced&protocol.SliceMaskBoard == 0 || doneCalls != 1 {
		t.Fatalf("expected board sync & onDone=1, got mask=%v doneCalls=%d", *synced, doneCalls)
	}
	if tl, apiErr := svc.Timeline(ctx, a.Issue.Id); apiErr != nil || len(tl.Milestones) < 2 {
		t.Fatalf("expected >=2 milestones, got %+v err=%v", tl, apiErr)
	}
}

func TestIssueServiceResolveRepoDirTraversalAndSingleGitDiff(t *testing.T) {
	ctx := context.Background()
	svc, workRoot, _ := openTestIssueService(t, nil)

	if got := svc.resolveRepoDir(ctx, "../.."); got != "" {
		t.Fatalf("expected empty dir for traversal, got %q", got)
	}
	unmountedAbs := t.TempDir()
	if got := svc.resolveRepoDir(ctx, unmountedAbs); got != "" {
		t.Fatalf("expected empty dir for unmounted absolute path, got %q", got)
	}

	repoDir := filepath.Join(workRoot, "repos", "demo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", repoDir}, args...)...)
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

	if err := os.WriteFile(filepath.Join(repoDir, "a.go"), []byte("package a\n// edited a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "b.go"), []byte("package b\n// edited b\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if got := svc.resolveRepoDir(ctx, "demo"); got != repoDir {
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
	svc.populateGitChanges(ctx, repoDir, &out)
	if len(out.Commits) != 1 || len(out.Files) != 2 {
		t.Fatalf("expected 1 commit and 2 changed files, got commits=%d files=%+v", len(out.Commits), out.Files)
	}
	for _, f := range out.Files {
		if f.Patch == nil || !strings.Contains(*f.Patch, "edited") {
			t.Fatalf("expected patch content for %s, got %v", f.Path, f.Patch)
		}
	}
}
