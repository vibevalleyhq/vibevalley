package views

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func newUXTestShellAndState(t *testing.T) (*shell.Shell, *projectsViewState) {
	t.Helper()
	wb, s, _ := newSeededWorkbench(t)
	s.Locale = protocol.LocaleZh
	st := projectsStateFor(wb)
	return s, st
}

func initTempGitRepoUX(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "ux-repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir repo: %v", err)
	}
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Tester", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Tester", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	run("init")
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatalf("write main.go: %v", err)
	}
	run("add", "main.go")
	run("commit", "-m", "initial")
	return dir
}

func TestProjectsUXPermissionAndThoughtCopy(t *testing.T) {
	// #001: Permission mode tooltip & subtitles explain file-edit vs command scope
	for _, mode := range []protocol.SessionPermissionMode{
		protocol.SessionPermissionModeAsk,
		protocol.SessionPermissionModeAcceptEdits,
		protocol.SessionPermissionModeBypass,
		protocol.SessionPermissionModePlan,
		protocol.SessionPermissionModeReadOnly,
	} {
		tipZh := chatPermissionTriggerTooltip(mode, true)
		tipEn := chatPermissionTriggerTooltip(mode, false)
		if !strings.Contains(tipZh, "Shift+Tab") || !strings.Contains(tipEn, "Shift+Tab") {
			t.Fatalf("permission tooltip missing Shift+Tab hint for %s: zh=%q en=%q", mode, tipZh, tipEn)
		}
		_, lbl, hint := chatPermissionModeDisplay(mode, true)
		if lbl == "" || hint == "" {
			t.Fatalf("permission display empty for %s", mode)
		}
	}

	// #002: Thought level speed/cost descriptions
	for _, effort := range []string{"low", "medium", "high", "max", "off"} {
		lbl, desc, tip := chatThoughtLevelMeta(effort, true)
		if lbl == "" || desc == "" || tip == "" {
			t.Fatalf("thought level meta empty for %q: %q %q %q", effort, lbl, desc, tip)
		}
		modelTip := chatModelTriggerTooltip("Claude Sonnet 4.6", effort, true)
		if !strings.Contains(modelTip, "Claude Sonnet 4.6") || !strings.Contains(modelTip, tip) {
			t.Fatalf("unexpected model trigger tooltip: %q", modelTip)
		}
	}
}

func TestProjectsUXMentionGitFirstAndSmartPaste(t *testing.T) {
	// #085: Git status files rank ahead of open tabs & plain tree files with M/A/D badges
	tree := []MentionFileItem{
		{Path: "README.md", Name: "README.md", Kind: "file"},
		{Path: "internal/app.go", Name: "app.go", Kind: "file"},
		{Path: "internal/new.go", Name: "new.go", Kind: "file"},
	}
	tabs := []MentionTabHint{{Title: "README.md", Active: true, Kind: "file"}}
	changes := []projectGitChange{
		{Path: "internal/app.go", Status: "M", Staged: false},
		{Path: "internal/new.go", Status: "A", Staged: false},
	}
	ranked, statusMap := rankMentionFilesGitFirst(tree, tabs, changes, nil)
	if len(ranked) < 3 {
		t.Fatalf("expected >= 3 ranked mention items, got %d", len(ranked))
	}
	if ranked[0].Path != "internal/app.go" || ranked[1].Path != "internal/new.go" {
		t.Fatalf("expected git changed files first, got %q then %q", ranked[0].Path, ranked[1].Path)
	}
	if statusMap["internal/app.go"] != "M" || statusMap["internal/new.go"] != "A" {
		t.Fatalf("unexpected git status map: %v", statusMap)
	}

	// #086: Smart clipboard paste for GitHub PR/Issue URLs and >30-line code / stack traces
	s, st := newUXTestShellAndState(t)
	if !st.handleSmartPaste(s, "https://github.com/vibevalley/core/pull/42") {
		t.Fatalf("expected GitHub PR URL to be recognized by smart paste")
	}
	var longCode strings.Builder
	for range 35 {
		longCode.WriteString("func example() { return }\n")
	}
	if !st.handleSmartPaste(s, longCode.String()) {
		t.Fatalf("expected >30 line code paste to fold into snippet capsule")
	}
	stackTrace := "panic: runtime error: invalid memory address\ngoroutine 1 [running]:\nmain.go:42\nmain.go:10\nmain.go:1\n"
	if !st.handleSmartPaste(s, stackTrace) {
		t.Fatalf("expected stack trace paste to fold into snippet capsule")
	}
	if st.handleSmartPaste(s, "short normal paste") {
		t.Fatalf("expected short plain text to pass through normal paste")
	}
	snips := st.activePastedSnippets()
	if len(snips) != 3 || snips[0].Kind != "link" || snips[1].Kind != "code" || snips[2].Kind != "stack" {
		t.Fatalf("unexpected pasted snippets: %+v", snips)
	}
}

func TestProjectsUXProgressiveShortcutHint(t *testing.T) {
	// #024: Shortcut hint collapses to compact info icon after >= 5 sent messages
	s, st := newUXTestShellAndState(t)
	p := s.Env.Palette
	var opts ChatComposerOptions

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			if st.rev != nil {
				_ = st.rev.Get()
			}
			renderComposerShortcutHint(p, s, st, opts, true)
		})
	}, 400, 80)
	tester.Frame()
	if tester.Click("chat-composer-shortcut-hint") == nil {
		t.Fatalf("expected full text hint (no icon button) before 5 sent messages")
	}

	st.mu.Lock()
	st.ux.SentMessageCount = 5
	st.mu.Unlock()
	st.bump(s)
	tester.Frame()
	if err := tester.Click("chat-composer-shortcut-hint"); err != nil {
		t.Fatalf("expected compact shortcut hint icon button after 5 sent messages: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	opened := st.ux.ShortcutHintOpen
	st.mu.Unlock()
	if !opened {
		t.Fatalf("expected clicking shortcut hint icon to toggle expanded hint")
	}
}

func TestProjectsUXHistoryRecallAndDoubleEscStop(t *testing.T) {
	// #038: Local prompt history recall immediately after sending
	s, st := newUXTestShellAndState(t)
	repo := buildRealProjectRepoEntry("demo", t.TempDir(), nil, nil)
	st.mu.Lock()
	st.Repos = []*projectRepoEntry{repo}
	st.ActiveRepoID = repo.ID
	st.recordLocalPromptHistoryLocked(repo, "s-1", "first prompt")
	st.recordLocalPromptHistoryLocked(repo, "s-1", "second prompt")
	hist := st.collectSessionPromptHistoryLocked(repo, "s-1")
	st.mu.Unlock()
	if len(hist) != 2 || hist[0] != "first prompt" || hist[1] != "second prompt" {
		t.Fatalf("unexpected prompt history: %v", hist)
	}

	// #039: Double-Esc arming & stop while working
	st.mu.Lock()
	repo.Layout.OpenChatSession("s-1", "antigravity", repo.Path, new("Work"))
	st.SessionWorking["s-1"] = true
	st.mu.Unlock()
	if !st.handleComposerEscapeStop(s) {
		t.Fatalf("first Esc while working should arm stop confirmation")
	}
	if !st.isEscStopArmed() {
		t.Fatalf("expected EscStopArmedUntil to be armed after first Esc")
	}
	if !st.handleComposerEscapeStop(s) {
		t.Fatalf("second Esc while armed should trigger stop")
	}
	if st.isEscStopArmed() {
		t.Fatalf("expected EscStopArmedUntil to clear after second Esc")
	}
}

func TestProjectsUXSessionSwitchOptimisticAndArchiveUndo(t *testing.T) {
	// #045, #056, #066, #096: Keyboard session cycle, optimistic new session, draft indicator, archive+undo
	s, st := newUXTestShellAndState(t)
	dir := initTempGitRepoUX(t)
	repo := buildRealProjectRepoEntry("demo", dir, nil, nil)
	repo.Layout.OpenChatSession("sess-a", "antigravity", dir, new("Alpha"))
	repo.Layout.OpenChatSession("sess-b", "antigravity", dir, new("Beta"))
	st.mu.Lock()
	st.Repos = []*projectRepoEntry{repo}
	st.ActiveRepoID = repo.ID
	st.mu.Unlock()

	// Set draft on sess-b and cycle back to sess-a (#045 + #096)
	st.ChatDraft.Set("unfinished draft on beta")
	if !st.cycleActiveRepoSession(s, -1) {
		t.Fatalf("expected cycleActiveRepoSession to switch sessions")
	}
	if !st.sessionHasUnsentDraft(repo, "sess-b", 0) {
		t.Fatalf("expected sess-b to report unsent draft badge after switching away")
	}

	// #056: Optimistic new session binds a real session immediately and subsequent calls append new sessions
	newSID1 := st.openNewSessionOptimistic(s, repo)
	if newSID1 == "" {
		t.Fatalf("expected optimistic new session to return non-empty sid")
	}
	if _, ok := repo.Layout.FindChatBySessionID(newSID1); !ok {
		t.Fatalf("expected new session %q in repo.Layout", newSID1)
	}
	beforeCount := len(repo.Layout.Sessions)
	newSID2 := st.openNewSessionOptimistic(s, repo)
	if newSID2 == "" || newSID2 == newSID1 || len(repo.Layout.Sessions) != beforeCount+1 {
		t.Fatalf("expected second optimistic new session to add a session tab, got sid=%q count=%d->%d", newSID2, beforeCount, len(repo.Layout.Sessions))
	}

	// #066: Archive session with 5s Undo toast restores original session & events
	st.mu.Lock()
	st.SessionEvents["sess-b"] = []protocol.SessionEvent{{Seq: 1, Type: protocol.SessionEventTypeUserMessage, Text: "keep me"}}
	var betaTabID = repo.Layout.Sessions[2].Chat.ID
	for _, sw := range repo.Layout.Sessions {
		if sw.SessionID() == "sess-b" {
			betaTabID = sw.Chat.ID
			break
		}
	}
	st.mu.Unlock()

	st.archiveSessionWithUndo(s, repo, betaTabID, "sess-b")
	if _, ok := repo.Layout.FindChatBySessionID("sess-b"); ok {
		t.Fatalf("expected sess-b to be removed immediately on archive")
	}
	toasts := s.Toasts.Items()
	if len(toasts) == 0 || toasts[len(toasts)-1].ActionLabel == "" {
		t.Fatalf("expected undo toast after archiving session, got %+v", toasts)
	}
	if !s.Toasts.TriggerAction(toasts[len(toasts)-1].ID) {
		t.Fatalf("expected TriggerAction to invoke archive undo callback")
	}
	if _, ok := repo.Layout.FindChatBySessionID("sess-b"); !ok {
		t.Fatalf("expected sess-b to be restored after clicking Undo toast")
	}
	st.mu.Lock()
	restoredEvents := len(st.SessionEvents["sess-b"])
	st.mu.Unlock()
	if restoredEvents != 1 {
		t.Fatalf("expected restored session to retain its events, got %d", restoredEvents)
	}
}

func TestProjectsUXClearDraftUndo(t *testing.T) {
	// #065: Clearing a draft via /clear or clear button provides one-step Undo toast
	s, st := newUXTestShellAndState(t)
	st.ChatDraft.Set("a very long prompt that should not be lost forever")
	st.mu.Lock()
	st.PendingAttachments = []string{"att-1"}
	st.PendingAttachNames = []string{"spec.md"}
	st.mu.Unlock()

	st.clearDraftWithUndo(s, nil)
	if got := st.ChatDraft.Peek(); got != "" {
		t.Fatalf("expected draft cleared, got %q", got)
	}
	toasts := s.Toasts.Items()
	if len(toasts) == 0 || toasts[len(toasts)-1].ActionLabel == "" {
		t.Fatalf("expected undo toast after clearing draft")
	}
	if !s.Toasts.TriggerAction(toasts[len(toasts)-1].ID) {
		t.Fatalf("expected TriggerAction to restore cleared draft")
	}
	if got := st.ChatDraft.Peek(); got != "a very long prompt that should not be lost forever" {
		t.Fatalf("expected draft restored by Undo, got %q", got)
	}
	st.mu.Lock()
	attLen := len(st.PendingAttachments)
	st.mu.Unlock()
	if attLen != 1 {
		t.Fatalf("expected pending attachments restored by Undo, got %d", attLen)
	}
}

func TestProjectsUXChangesGroupsOptimisticStageDiscardUndo(t *testing.T) {
	// #017, #057, #071: Partition staged/unstaged/untracked, optimistic stage, discard with undo
	s, st := newUXTestShellAndState(t)
	dir := initTempGitRepoUX(t)

	// Modify tracked main.go and add untracked notes.txt
	modifiedContent := "package main\n\nfunc main() { println(\"edited\") }\n"
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(modifiedContent), 0o644); err != nil {
		t.Fatalf("modify main.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("untracked note\n"), 0o644); err != nil {
		t.Fatalf("write notes.txt: %v", err)
	}
	repo := buildRealProjectRepoEntry("demo", dir, nil, nil)
	st.mu.Lock()
	st.Repos = []*projectRepoEntry{repo}
	st.ActiveRepoID = repo.ID
	st.mu.Unlock()

	staged, unstaged, untracked := partitionGitChanges(repo.Changes)
	if len(staged) != 0 || len(unstaged) != 1 || len(untracked) != 1 {
		t.Fatalf("expected 0 staged / 1 unstaged / 1 untracked, got %d/%d/%d", len(staged), len(unstaged), len(untracked))
	}
	if !st.isChangeGroupExpanded("staged", true) || !st.isChangeGroupExpanded("unstaged", true) || st.isChangeGroupExpanded("untracked", true) {
		t.Fatalf("expected staged & unstaged expanded by default and untracked collapsed when tracked changes exist")
	}

	// #071: Discard unstaged main.go with Undo toast restoring exact modified bytes
	st.discardUnstagedFileWithUndo(s, repo, dir, unstaged[0])
	afterDiscard, err := os.ReadFile(filepath.Join(dir, "main.go"))
	if err != nil {
		t.Fatalf("read main.go after discard: %v", err)
	}
	if strings.Contains(string(afterDiscard), "edited") {
		t.Fatalf("expected main.go to be reverted to HEAD on discard, got %q", string(afterDiscard))
	}
	toasts := s.Toasts.Items()
	if len(toasts) == 0 || !s.Toasts.TriggerAction(toasts[len(toasts)-1].ID) {
		t.Fatalf("expected Undo toast to restore discarded file")
	}
	afterUndo, err := os.ReadFile(filepath.Join(dir, "main.go"))
	if err != nil {
		t.Fatalf("read main.go after undo: %v", err)
	}
	if string(afterUndo) != modifiedContent {
		t.Fatalf("expected undo discard to restore exact modified bytes, got %q", string(afterUndo))
	}

	// #057: Optimistic stage moves main.go to staged
	st.toggleStageFileOptimistic(s, repo, dir, unstaged[0])
	staged, _, _ = partitionGitChanges(repo.Changes)
	if len(staged) != 1 || staged[0].Path != "main.go" {
		t.Fatalf("expected main.go staged after toggleStageFileOptimistic, got %+v", repo.Changes)
	}
}

func TestProjectsUXNonGitInitAndCommitSummaryAndAIReview(t *testing.T) {
	// #078: Non-Git folder shows friendly empty state with 1-click git init
	s, st := newUXTestShellAndState(t)
	nonGitDir := filepath.Join(t.TempDir(), "plain-folder")
	if err := os.MkdirAll(nonGitDir, 0o755); err != nil {
		t.Fatalf("mkdir non-git: %v", err)
	}
	repo := buildRealProjectRepoEntry("plain-folder", nonGitDir, nil, nil)
	if repo.IsGit {
		t.Fatalf("expected plain folder IsGit=false")
	}
	p := s.Env.Palette
	tester := myui.NewTester(func() {
		renderNonGitEmptyState(p, s, st, repo, "projects-companion-diff", "")
	}, 420, 320)
	tester.Frame()
	if err := tester.Click("projects-git-init"); err != nil {
		t.Fatalf("click projects-git-init: %v", err)
	}
	tester.Frame()
	if !repo.IsGit {
		t.Fatalf("expected repo.IsGit=true after clicking git init button")
	}

	// #089: Commit summary generation from staged/unstaged changes
	msg := generateCommitMessageFromChanges([]projectGitChange{
		{Path: "internal/desktop/views/chat_composer.go", Status: "M", Added: 20, Removed: 5, Staged: true},
		{Path: "internal/desktop/views/projects_ux_polish.go", Status: "A", Added: 120, Removed: 0, Staged: true},
	})
	if !strings.HasPrefix(msg, "feat(views):") || !strings.Contains(msg, "chat_composer.go") {
		t.Fatalf("unexpected generated commit summary: %q", msg)
	}

	// #100: AI review prompt includes changed files list and diff context
	gitDir := initTempGitRepoUX(t)
	if err := os.WriteFile(filepath.Join(gitDir, "main.go"), []byte("package main\n\nfunc main() { println(\"review me\") }\n"), 0o644); err != nil {
		t.Fatalf("modify main.go: %v", err)
	}
	gitRepo := buildRealProjectRepoEntry("review-repo", gitDir, nil, nil)
	prompt := buildGitDiffReviewPrompt(gitDir, gitRepo.Changes, true)
	if !strings.Contains(prompt, "main.go") || !strings.Contains(prompt, "review me") {
		t.Fatalf("expected AI review prompt to include file and diff, got:\n%s", prompt)
	}
}

func TestProjectsUXFileLineHighlightAndTerminalErrorExtract(t *testing.T) {
	// #029: File open parses :line, highlights target line for 1.2s, and scrolls to center
	s, st := newUXTestShellAndState(t)
	dir := initTempGitRepoUX(t)
	var lines strings.Builder
	for i := 1; i <= 40; i++ {
		lines.WriteString("package main // line\n")
	}
	if err := os.WriteFile(filepath.Join(dir, "big.go"), []byte(lines.String()), 0o644); err != nil {
		t.Fatalf("write big.go: %v", err)
	}
	repo := buildRealProjectRepoEntry("demo", dir, nil, nil)
	st.openFileInPrimarySource(s, repo, "big.go:25")
	st.mu.Lock()
	focusPath, focusLine, focusUntil := st.ux.FileFocusPath, st.ux.FileFocusLine, st.ux.FileFocusUntil
	st.mu.Unlock()
	if focusPath != "big.go" || focusLine != 25 || !time.Now().Before(focusUntil) {
		t.Fatalf("expected file focus highlight on big.go:25, got path=%q line=%d until=%v", focusPath, focusLine, focusUntil)
	}

	// #101: Terminal tail extraction caps at 40 non-empty lines & detects error markers
	var termOut strings.Builder
	for i := 1; i <= 60; i++ {
		termOut.WriteString("log line\n")
	}
	termOut.WriteString("FAIL\tpkg/foo\t0.12s\npanic: boom\nexit status 1\n")
	tail := extractTerminalTailLines(termOut.String(), 40)
	if n := len(strings.Split(tail, "\n")); n != 40 {
		t.Fatalf("expected 40 tail lines, got %d", n)
	}
	if !hasTerminalErrorSignal(tail) {
		t.Fatalf("expected hasTerminalErrorSignal=true for panic/exit status tail")
	}
	prompt := formatTerminalErrorPrompt(tail, true)
	if !strings.Contains(prompt, "panic: boom") {
		t.Fatalf("expected formatted terminal error prompt to contain error tail")
	}
}
