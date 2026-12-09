package projects

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestVV019ProjectsDiffLoadRunsLockFreeAndDropsStaleSelection(t *testing.T) {
	origLoader := gitFileDiffLoader
	entered := make(chan struct{})
	release := make(chan struct{})
	gitFileDiffLoader = func(_ string, ch GitChange) (string, string) {
		close(entered)
		<-release
		return "old-" + ch.Path, "new-" + ch.Path
	}
	t.Cleanup(func() { gitFileDiffLoader = origLoader })

	st := New()
	t.Cleanup(st.Close)
	repo := &RepoEntry{
		ID:   "repo-1",
		Name: "demo",
		Path: t.TempDir(),
		Changes: []GitChange{
			{Path: "a.go", Staged: false},
			{Path: "b.go", Staged: false},
		},
	}

	st.mu.Lock()
	st.Repos = []*RepoEntry{repo}
	st.ActiveRepoID = repo.ID
	st.ActiveRightTab = RightTabChanges
	st.SelectedDiffPath = "a.go"
	pending := st.syncActiveRepoSelectionLocked(repo)
	st.mu.Unlock()
	if pending == nil {
		t.Fatalf("expected pendingDiffLoad for a.go")
	}

	done := make(chan struct{})
	go func() {
		st.applyPendingDiffLoad(pending)
		close(done)
	}()

	<-entered

	// Verify st.mu is NOT held while gitFileDiffLoader is running, and change selection mid-flight.
	locked := make(chan struct{})
	go func() {
		st.mu.Lock()
		st.SelectedDiffPath = "b.go"
		st.mu.Unlock()
		close(locked)
	}()
	select {
	case <-locked:
	case <-time.After(500 * time.Millisecond):
		t.Fatalf("st.mu was held while loadRealGitFileDiff was in flight")
	}

	close(release)
	<-done

	// Because selection moved to b.go mid-flight, stale diff for a.go must NOT overwrite DiffNewText.
	st.mu.Lock()
	gotNew := st.DiffNewText
	st.mu.Unlock()
	if gotNew != "" {
		t.Fatalf("expected stale diff to be discarded after selection changed, got %q", gotNew)
	}
}

func TestVV020CountFileLinesCapsSizeAndSkipsBinary(t *testing.T) {
	dir := t.TempDir()

	// 1. Regular text file
	txtPath := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(txtPath, []byte("line1\nline2\nline3"), 0o600); err != nil {
		t.Fatalf("write sample.txt: %v", err)
	}
	if got := countFileLines(txtPath); got != 3 {
		t.Fatalf("expected 3 lines, got %d", got)
	}

	// 2. Binary file containing NUL byte
	binPath := filepath.Join(dir, "blob.bin")
	if err := os.WriteFile(binPath, []byte("hello\x00world\nfoo\n"), 0o600); err != nil {
		t.Fatalf("write blob.bin: %v", err)
	}
	if got := countFileLines(binPath); got != 0 {
		t.Fatalf("expected 0 lines for binary file, got %d", got)
	}

	// 3. Oversized (>1 MiB) untracked file is skipped without reading into memory
	bigPath := filepath.Join(dir, "huge.log")
	if err := os.WriteFile(bigPath, bytes.Repeat([]byte("a\n"), (maxUntrackedLineCountBytes/2)+100), 0o600); err != nil {
		t.Fatalf("write huge.log: %v", err)
	}
	if got := countFileLines(bigPath); got != 0 {
		t.Fatalf("expected 0 lines for >1 MiB file, got %d", got)
	}
}

func TestVV069PerSessionDraftIsolationAndHistoryReset(t *testing.T) {
	st, sh, _ := newSeededProjectsHarness(t)

	st.mu.Lock()
	r1 := &RepoEntry{ID: "repo-a", Name: "alpha", Path: t.TempDir()}
	r2 := &RepoEntry{ID: "repo-b", Name: "beta", Path: t.TempDir()}
	st.Repos = []*RepoEntry{r1, r2}
	st.ActiveRepoID = r1.ID
	st.mu.Unlock()

	// Snapshot repo-a and write draft A.
	_ = st.snapshotSessionPane(sh)
	st.ChatDraft.Set("draft for alpha")

	// Switch to repo-b -> draft clears (isolated per session/repo).
	st.mu.Lock()
	st.ActiveRepoID = r2.ID
	st.mu.Unlock()
	_ = st.snapshotSessionPane(sh)
	if got := st.ChatDraft.Get(); got != "" {
		t.Fatalf("expected empty draft after switching to repo-b, got %q", got)
	}
	st.ChatDraft.Set("draft for beta")

	// Switch back to repo-a -> draft A is restored.
	st.mu.Lock()
	st.ActiveRepoID = r1.ID
	st.mu.Unlock()
	_ = st.snapshotSessionPane(sh)
	if got := st.ChatDraft.Get(); got != "draft for alpha" {
		t.Fatalf("expected repo-a draft restored, got %q", got)
	}
}

func TestVV074SessionSetConfigAndRepoMountRollbackOnError(t *testing.T) {
	st, sh, stub := newSeededProjectsHarness(t)
	stub.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.EndpointSessionSetConfig.Op(),
			protocol.EndpointRepoMount.Op():
			return bridge.CallReply{}, errors.New("server denied")
		}
		return bridge.CallReply{}, nil
	}

	st.mu.Lock()
	st.ActiveModel = "claude-sonnet-4-6"
	st.ActiveEffort = "medium"
	st.ActivePermissionMode = protocol.SessionPermissionModeAsk
	initialRepos := len(st.Repos)
	st.mu.Unlock()

	toastsBefore := len(sh.Toasts.Items())
	st.selectChatModelRPC(sh, "sess-1", "claude-opus-4-6")
	st.selectChatEffortRPC(sh, "sess-1", "high")
	st.selectPermissionModeRPC(sh, "sess-1", protocol.SessionPermissionModeBypass)

	st.mu.Lock()
	gotModel := st.ActiveModel
	gotEffort := st.ActiveEffort
	gotMode := st.ActivePermissionMode
	st.mu.Unlock()
	if gotModel != "claude-sonnet-4-6" || gotEffort != "medium" || gotMode != protocol.SessionPermissionModeAsk {
		t.Fatalf("expected failed SessionSetConfig to roll back optimistic values, got model=%q effort=%q mode=%q", gotModel, gotEffort, gotMode)
	}
	if len(sh.Toasts.Items()) <= toastsBefore {
		t.Fatalf("expected NotifyError to push error toast on SessionSetConfig failure")
	}

	// Failing RepoMount must not insert a phantom repo.
	st.mountRepoPath(sh, t.TempDir())
	st.mu.Lock()
	afterRepos := len(st.Repos)
	mountErr := st.MountError
	st.mu.Unlock()
	if afterRepos != initialRepos {
		t.Fatalf("expected no phantom repo inserted on mount error (%d -> %d)", initialRepos, afterRepos)
	}
	if mountErr == "" {
		t.Fatalf("expected MountError set on mount failure")
	}
}
