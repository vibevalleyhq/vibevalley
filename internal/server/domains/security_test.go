package domains

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	oarmcp "vibevalley.dev/vibevalley/kit/oar/mcp"
)

func TestMCPBatchSizeCapped(t *testing.T) {
	env := newTestEnv(t)

	makeBatch := func(n int) string {
		items := make([]string, n)
		for i := range n {
			items[i] = fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"ping"}`, i+1)
		}
		return "[" + strings.Join(items, ",") + "]"
	}

	okReply := env.mcp.HandleHTTP(env.ctx, nil, "", makeBatch(maxMCPBatchSize))
	if okReply.Status != http.StatusOK {
		t.Fatalf("expected 200 for batch of %d, got %d: %s", maxMCPBatchSize, okReply.Status, okReply.Body)
	}

	overReply := env.mcp.HandleHTTP(env.ctx, nil, "", makeBatch(maxMCPBatchSize+1))
	if overReply.Status != http.StatusBadRequest {
		t.Fatalf("expected 400 for batch of %d, got %d: %s", maxMCPBatchSize+1, overReply.Status, overReply.Body)
	}
	var rpcResp oarmcp.RpcResponse
	if err := json.Unmarshal([]byte(overReply.Body), &rpcResp); err != nil {
		t.Fatalf("unmarshal error response: %v (%s)", err, overReply.Body)
	}
	if rpcResp.Error == nil || rpcResp.Error.Code != oarmcp.ErrInvalidRequest {
		t.Fatalf("expected JSON-RPC -32600 invalid request, got %+v", rpcResp.Error)
	}
}

func TestRepoServicePathTraversalAndMountValidation(t *testing.T) {
	env := newTestEnv(t)

	// Path traversal in Languages, Templates, Activity must return 400 (BizCodeInvalidInput).
	for _, badID := range []string{"../..", "..", ".", "a/b", `a\b`, "/etc"} {
		if _, err := env.repo.Languages(env.ctx, badID); err == nil || err.BizCode != protocol.BizCodeInvalidInput {
			t.Fatalf("Languages(%q) expected BizCodeInvalidInput, got %v", badID, err)
		}
		if _, err := env.repo.Templates(env.ctx, badID); err == nil || err.BizCode != protocol.BizCodeInvalidInput {
			t.Fatalf("Templates(%q) expected BizCodeInvalidInput, got %v", badID, err)
		}
		if _, err := env.repo.Activity(env.ctx, badID); err == nil || err.BizCode != protocol.BizCodeInvalidInput {
			t.Fatalf("Activity(%q) expected BizCodeInvalidInput, got %v", badID, err)
		}
	}

	// Mount validation: reject relative paths, root, /etc, and traversal names.
	if _, err := env.repo.Mount(env.ctx, protocol.MountRepo{Path: "../relative"}); err == nil || err.BizCode != protocol.BizCodeInvalidInput {
		t.Fatalf("Mount relative path expected BizCodeInvalidInput, got %v", err)
	}
	if _, err := env.repo.Mount(env.ctx, protocol.MountRepo{Path: "/"}); err == nil || err.BizCode != protocol.BizCodeRepoRefused {
		t.Fatalf("Mount / expected BizCodeRepoRefused, got %v", err)
	}
	if _, err := env.repo.Mount(env.ctx, protocol.MountRepo{Path: "/etc"}); err == nil || err.BizCode != protocol.BizCodeRepoRefused {
		t.Fatalf("Mount /etc expected BizCodeRepoRefused, got %v", err)
	}
	validDir := t.TempDir()
	badName := "../escape"
	if _, err := env.repo.Mount(env.ctx, protocol.MountRepo{Path: validDir, Name: &badName}); err == nil || err.BizCode != protocol.BizCodeInvalidInput {
		t.Fatalf("Mount bad name expected BizCodeInvalidInput, got %v", err)
	}

	// Languages skips files exceeding maxLanguageFileBytes.
	goodName := "bounded-repo"
	if _, err := env.repo.Mount(env.ctx, protocol.MountRepo{Path: validDir, Name: &goodName}); err != nil {
		t.Fatalf("Mount valid dir failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(validDir, "small.go"), []byte("package p\nfunc f() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bigBuf := make([]byte, maxLanguageFileBytes+1024)
	for i := range bigBuf {
		bigBuf[i] = 'a'
	}
	if err := os.WriteFile(filepath.Join(validDir, "huge.go"), bigBuf, 0o644); err != nil {
		t.Fatal(err)
	}
	langs, apiErr := env.repo.Languages(env.ctx, goodName)
	if apiErr != nil {
		t.Fatalf("Languages failed: %v", apiErr)
	}
	if len(langs.Languages) != 1 || langs.Languages[0].Name != "Go" || langs.Languages[0].Files != 1 {
		t.Fatalf("expected only small.go counted (huge.go skipped), got %+v", langs.Languages)
	}
}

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
