package projects

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	bizworkspace "vibevalley.dev/vibevalley/gui/components/workspace"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func newUXTestShellAndPage(t *testing.T) (*shell.Shell, *Page) {
	t.Helper()
	pg, s, _ := newSeededProjectsHarness(t)
	s.Locale = protocol.LocaleZh
	return s, pg
}

func TestProjectsUXPermissionAndThoughtCopy(t *testing.T) {
	// #001: Permission mode tooltip & subtitles explain file-edit vs command scope
	for _, mode := range []protocol.SessionPermissionMode{
		protocol.SessionPermissionModeBypass,
		protocol.SessionPermissionModeAcceptEdits,
		protocol.SessionPermissionModeAsk,
		protocol.SessionPermissionModePlan,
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
	changes := []GitChange{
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
	s, pg := newUXTestShellAndPage(t)
	if !pg.handleSmartPaste(s, "https://github.com/vibevalley/core/pull/42") {
		t.Fatalf("expected GitHub PR URL to be recognized by smart paste")
	}
	var longCode strings.Builder
	for range 35 {
		longCode.WriteString("func example() { return }\n")
	}
	if !pg.handleSmartPaste(s, longCode.String()) {
		t.Fatalf("expected >30 line code paste to fold into snippet capsule")
	}
	stackTrace := "panic: runtime error: invalid memory address\ngoroutine 1 [running]:\nmain.go:42\nmain.go:10\nmain.go:1\n"
	if !pg.handleSmartPaste(s, stackTrace) {
		t.Fatalf("expected stack trace paste to fold into snippet capsule")
	}
	if pg.handleSmartPaste(s, "short normal paste") {
		t.Fatalf("expected short plain text to pass through normal paste")
	}
	snips := pg.activePastedSnippets()
	if len(snips) != 3 || snips[0].Kind != "link" || snips[1].Kind != "code" || snips[2].Kind != "stack" {
		t.Fatalf("unexpected pasted snippets: %+v", snips)
	}
}

func TestProjectsUXProgressiveShortcutHint(t *testing.T) {
	// #024: Shortcut hint collapses to compact info icon after >= 5 sent messages
	s, pg := newUXTestShellAndPage(t)
	p := s.Env.Palette
	var opts ChatComposerOptions

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			if pg.rev != nil {
				_ = pg.rev.Get()
			}
			renderComposerShortcutHint(p, s, pg, opts, true)
		})
	}, 400, 80)
	defer tester.Close()
	tester.Frame()
	if tester.Click("chat-composer-shortcut-hint") == nil {
		t.Fatalf("expected full text hint (no icon button) before 5 sent messages")
	}

	pg.mu.Lock()
	pg.ux.SentMessageCount = 5
	pg.mu.Unlock()
	pg.markViewDirty(s)
	tester.Frame()
	if err := tester.Click("chat-composer-shortcut-hint"); err != nil {
		t.Fatalf("expected compact shortcut hint icon button after 5 sent messages: %v", err)
	}
	tester.Frame()
	pg.mu.Lock()
	opened := pg.ux.ShortcutHintOpen
	pg.mu.Unlock()
	if !opened {
		t.Fatalf("expected clicking shortcut hint icon to toggle expanded hint")
	}
}

func TestProjectsUXHistoryRecallAndDoubleEscStop(t *testing.T) {
	// #038: Local prompt history recall immediately after sending
	s, pg := newUXTestShellAndPage(t)
	repo := BuildRepoEntry("demo", t.TempDir(), nil, nil)
	pg.mu.Lock()
	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	pg.recordLocalPromptHistoryLocked(repo, "s-1", "first prompt")
	pg.recordLocalPromptHistoryLocked(repo, "s-1", "second prompt")
	hist := pg.collectSessionPromptHistoryLocked(repo, "s-1")
	pg.mu.Unlock()
	if len(hist) != 2 || hist[0] != "first prompt" || hist[1] != "second prompt" {
		t.Fatalf("unexpected prompt history: %v", hist)
	}

	// #039: Double-Esc arming & stop while working
	pg.mu.Lock()
	repo.Layout.OpenChatSession("s-1", "antigravity", repo.Path, new("Work"))
	_ = pg.stepTurnLocked(SessionKey("s-1"), TurnEvent{Kind: TurnEvSyncServerFacts, EventWork: true, LiveActive: true, HasEvents: true})
	pg.mu.Unlock()
	if !pg.handleComposerEscapeStop(s) {
		t.Fatalf("first Esc while working should arm stop confirmation")
	}
	if !pg.isEscStopArmed() {
		t.Fatalf("expected EscStopArmedUntil to be armed after first Esc")
	}
	if !pg.handleComposerEscapeStop(s) {
		t.Fatalf("second Esc while armed should trigger stop")
	}
	if pg.isEscStopArmed() {
		t.Fatalf("expected EscStopArmedUntil to clear after second Esc")
	}
}

func TestProjectsUXSessionSwitchOptimisticAndArchiveUndo(t *testing.T) {
	// #045, #056, #066, #096: Keyboard session cycle, optimistic new session, draft indicator, archive+undo
	pg, s, stub := newSeededProjectsHarness(t)
	stub.callFn = sessionOpenFixture()
	dir := initTempGitRepoUX(t)
	repo := BuildRepoEntry("demo", dir, nil, nil)
	repo.Layout.OpenChatSession("sess-a", "antigravity", dir, new("Alpha"))
	repo.Layout.OpenChatSession("sess-b", "antigravity", dir, new("Beta"))
	pg.mu.Lock()
	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	pg.mu.Unlock()

	// Set draft on sess-b and cycle back to sess-a (#045), then verify draft restores on return.
	pg.ChatDraft.Set("unfinished draft on beta")
	if !pg.cycleActiveRepoSession(s, -1) {
		t.Fatalf("expected cycleActiveRepoSession to switch sessions")
	}
	if !pg.cycleActiveRepoSession(s, 1) {
		t.Fatalf("expected cycleActiveRepoSession to return to sess-b")
	}
	if got := pg.ChatDraft.Peek(); got != "unfinished draft on beta" {
		t.Fatalf("expected sess-b draft restored after cycling back, got %q", got)
	}
	_ = pg.cycleActiveRepoSession(s, -1)

	// #056: Optimistic new session binds a real session immediately and subsequent calls append new sessions
	newSID1 := pg.openNewSessionOptimistic(s, repo)
	if newSID1 == "" {
		t.Fatalf("expected optimistic new session to return non-empty sid")
	}
	if _, ok := repo.Layout.FindChatBySessionID(newSID1); !ok {
		t.Fatalf("expected new session %q in repo.Layout", newSID1)
	}
	beforeCount := len(repo.Layout.Sessions)
	newSID2 := pg.openNewSessionOptimistic(s, repo)
	if newSID2 == "" || newSID2 == newSID1 || len(repo.Layout.Sessions) != beforeCount+1 {
		t.Fatalf("expected second optimistic new session to add a session tab, got sid=%q count=%d->%d", newSID2, beforeCount, len(repo.Layout.Sessions))
	}

	// #066: Archive session with 5s Undo toast restores original session & events
	pg.mu.Lock()
	pg.SessionEvents["sess-b"] = []protocol.SessionEvent{{Seq: 1, Type: protocol.SessionEventTypeUserMessage, Text: "keep me"}}
	pg.mu.Unlock()

	pg.archiveSessionWithUndo(s, repo, "sess-b", "sess-b")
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
	pg.mu.Lock()
	restoredEvents := len(pg.SessionEvents["sess-b"])
	pg.mu.Unlock()
	if restoredEvents != 1 {
		t.Fatalf("expected restored session to retain its events, got %d", restoredEvents)
	}
}

func TestProjectsUXClearDraftUndo(t *testing.T) {
	// #065: Clearing a draft via /clear or clear button provides one-step Undo toast
	s, pg := newUXTestShellAndPage(t)
	pg.ChatDraft.Set("a very long prompt that should not be lost forever")
	pg.mu.Lock()
	pg.PendingAttachments = []string{"att-1"}
	pg.PendingAttachNames = []string{"spec.md"}
	pg.mu.Unlock()

	pg.clearDraftWithUndo(s, nil)
	if got := pg.ChatDraft.Peek(); got != "" {
		t.Fatalf("expected draft cleared, got %q", got)
	}
	toasts := s.Toasts.Items()
	if len(toasts) == 0 || toasts[len(toasts)-1].ActionLabel == "" {
		t.Fatalf("expected undo toast after clearing draft")
	}
	if !s.Toasts.TriggerAction(toasts[len(toasts)-1].ID) {
		t.Fatalf("expected TriggerAction to restore cleared draft")
	}
	if got := pg.ChatDraft.Peek(); got != "a very long prompt that should not be lost forever" {
		t.Fatalf("expected draft restored by Undo, got %q", got)
	}
	pg.mu.Lock()
	attLen := len(pg.PendingAttachments)
	pg.mu.Unlock()
	if attLen != 1 {
		t.Fatalf("expected pending attachments restored by Undo, got %d", attLen)
	}
}

func TestProjectsUXChangesGroupsOptimisticStageDiscardUndo(t *testing.T) {
	// #017, #057, #071: Partition staged/unstaged/untracked, optimistic stage, discard with undo
	s, pg := newUXTestShellAndPage(t)
	dir := initTempGitRepoUX(t)

	// Modify tracked main.go and add untracked notes.txt
	modifiedContent := "package main\n\nfunc main() { println(\"edited\") }\n"
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(modifiedContent), 0o644); err != nil {
		t.Fatalf("modify main.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("untracked note\n"), 0o644); err != nil {
		t.Fatalf("write notes.txt: %v", err)
	}
	repo := BuildRepoEntry("demo", dir, nil, nil)
	pg.mu.Lock()
	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	pg.mu.Unlock()

	staged, unstaged, untracked := partitionGitChanges(repo.Changes)
	if len(staged) != 0 || len(unstaged) != 1 || len(untracked) != 1 {
		t.Fatalf("expected 0 staged / 1 unstaged / 1 untracked, got %d/%d/%d", len(staged), len(unstaged), len(untracked))
	}
	if !pg.isChangeGroupExpanded("staged", true) || !pg.isChangeGroupExpanded("unstaged", true) || pg.isChangeGroupExpanded("untracked", true) {
		t.Fatalf("expected staged & unstaged expanded by default and untracked collapsed when tracked changes exist")
	}

	// #071: Discard unstaged main.go with Undo toast restoring exact modified bytes
	pg.discardUnstagedFileWithUndo(s, repo, dir, unstaged[0])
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
	pg.toggleStageFileOptimistic(s, repo, dir, unstaged[0])
	staged, _, _ = partitionGitChanges(repo.Changes)
	if len(staged) != 1 || staged[0].Path != "main.go" {
		t.Fatalf("expected main.go staged after toggleStageFileOptimistic, got %+v", repo.Changes)
	}
}

func TestProjectsUXNonGitInitAndCommitSummaryAndAIReview(t *testing.T) {
	// #078: Non-Git folder shows friendly empty state with 1-click git init
	s, pg := newUXTestShellAndPage(t)
	nonGitDir := filepath.Join(t.TempDir(), "plain-folder")
	if err := os.MkdirAll(nonGitDir, 0o755); err != nil {
		t.Fatalf("mkdir non-git: %v", err)
	}
	repo := BuildRepoEntry("plain-folder", nonGitDir, nil, nil)
	if repo.IsGit {
		t.Fatalf("expected plain folder IsGit=false")
	}
	p := s.Env.Palette
	tester := myui.NewTester(func() {
		renderNonGitEmptyState(p, s, pg, repo, "projects-companion-diff", "")
	}, 420, 320)
	defer tester.Close()
	tester.Frame()
	if err := tester.Click("projects-git-init"); err != nil {
		t.Fatalf("click projects-git-init: %v", err)
	}
	tester.Frame()
	if !repo.IsGit {
		t.Fatalf("expected repo.IsGit=true after clicking git init button")
	}

	// #089: Commit summary generation from staged/unstaged changes
	msg := generateCommitMessageFromChanges([]GitChange{
		{Path: "gui/pages/projects/chat_composer.go", Status: "M", Added: 20, Removed: 5, Staged: true},
		{Path: "gui/pages/projects/ux_polish.go", Status: "A", Added: 120, Removed: 0, Staged: true},
	})
	if !strings.HasPrefix(msg, "feat(projects):") || !strings.Contains(msg, "chat_composer.go") {
		t.Fatalf("unexpected generated commit summary: %q", msg)
	}

	// #100: AI review prompt includes changed files list and diff context
	gitDir := initTempGitRepoUX(t)
	if err := os.WriteFile(filepath.Join(gitDir, "main.go"), []byte("package main\n\nfunc main() { println(\"review me\") }\n"), 0o644); err != nil {
		t.Fatalf("modify main.go: %v", err)
	}
	gitRepo := BuildRepoEntry("review-repo", gitDir, nil, nil)
	prompt := buildGitDiffReviewPrompt(gitDir, gitRepo.Changes, true)
	if !strings.Contains(prompt, "main.go") || !strings.Contains(prompt, "review me") {
		t.Fatalf("expected AI review prompt to include file and diff, got:\n%s", prompt)
	}
}

func TestProjectsUXFileLineHighlightAndTerminalErrorExtract(t *testing.T) {
	// #029: File open parses :line, renders syntax-highlighted editor on frame 1 (single pass), and flush-fills source pane
	s, pg := newUXTestShellAndPage(t)
	dir := initTempGitRepoUX(t)
	var lines strings.Builder
	for range 40 {
		lines.WriteString("package main // line\n")
	}
	if err := os.WriteFile(filepath.Join(dir, "big.go"), []byte(lines.String()), 0o644); err != nil {
		t.Fatalf("write big.go: %v", err)
	}
	repo := BuildRepoEntry("demo", dir, nil, nil)
	beforeRev := pg.Domains().RightHubRev.Peek()
	pg.openFileInPrimarySource(s, repo, "big.go:25")
	afterRev := pg.Domains().RightHubRev.Peek()
	if afterRev-beforeRev != 1 {
		t.Fatalf("expected single DomainRightHub refresh on file open, got delta=%d", afterRev-beforeRev)
	}
	pg.mu.Lock()
	focusPath, focusLine := pg.ux.FileFocusPath, pg.ux.FileFocusLine
	var opened *RightOpenFile
	for i := range pg.OpenFiles {
		if pg.OpenFiles[i].Path == "big.go" {
			cp := pg.OpenFiles[i]
			opened = &cp
			break
		}
	}
	pg.mu.Unlock()
	if focusPath != "big.go" || focusLine != 25 || opened == nil {
		t.Fatalf("expected file focus target on big.go:25, got path=%q line=%d opened=%v", focusPath, focusLine, opened)
	}

	tester := myui.NewTester(func() {
		renderProjectSourcePaneFocused(design.LightPalette, s, pg, opened)
	}, 640, 480)
	defer tester.Close()
	tester.Frame()

	paneBounds, ok := tester.Find("projects-source-pane")
	if !ok {
		t.Fatalf("expected projects-source-pane")
	}
	codeBounds, ok := tester.Find("code-block")
	if !ok {
		t.Fatalf("expected syntax-highlighted editor code-block on frame 1 without monochrome intermediate pass")
	}
	if codeBounds.X != paneBounds.X || codeBounds.W != paneBounds.W {
		t.Fatalf("expected flush edge-to-edge code-block width, got pane=%+v code=%+v", paneBounds, codeBounds)
	}
}

func TestProjectsArchiveUnarchiveAndViewArchivedSession(t *testing.T) {
	pg, s, stub := newSeededProjectsHarness(t)
	dir := initTempGitRepoUX(t)
	tsNow := int64(1735000000000)

	var archiveCalls []protocol.OnSet
	stub.callFn = func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.EndpointSessionArchiveSet.Op() {
			var req protocol.OnSet
			if err := json.Unmarshal(payload, &req); err != nil {
				t.Errorf("unmarshal archive req: %v", err)
			}
			archiveCalls = append(archiveCalls, req)
		}
		return bridge.CallReply{}, nil
	}

	stub.mu.Lock()
	resting := protocol.PhaseView{Tag: protocol.PhaseKindResting, Resting: &protocol.PhaseResting{}}
	stub.bundle.Sessions.Sessions = []protocol.SessionView{
		{Id: "sess-a", Name: "Alpha", Runtime: "antigravity", Cwd: &dir, Phase: resting},
		{Id: "sess-b", Name: "Beta", Runtime: "antigravity", Cwd: &dir, Phase: resting},
	}
	stub.mu.Unlock()
	if err := s.Bridge.AttachEmbedded(stub); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}

	repo := BuildRepoEntry("demo", dir, nil, stub.bundle.Sessions.Sessions)
	pg.mu.Lock()
	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	pg.ExpandedRepos[repo.ID] = true
	pg.mu.Unlock()

	noopSync := func() *RepoEntry { return repo }
	activeBefore := readProjectsSidebarSessions(s, pg, repo.ID, noopSync)
	if len(activeBefore) != 2 {
		t.Fatalf("expected 2 active sessions before archive, got %d", len(activeBefore))
	}

	// 1. Archive sess-b: removes from active sidebar, shows in Archived sidebar, sends RPC + Undo toast.
	itemB := bizworkspace.SessionItem{
		RowKey: "sess-b", RepoID: repo.ID, RepoName: repo.Name,
		SessionID: "sess-b", CWD: dir, Runtime: "antigravity", Title: "Beta",
	}
	pg.setSessionArchived(s, itemB, true)
	if len(archiveCalls) != 1 || archiveCalls[0].Id != "sess-b" || !archiveCalls[0].On {
		t.Fatalf("expected session.archive.set(sess-b, true), got %+v", archiveCalls)
	}
	activeAfter := readProjectsSidebarSessions(s, pg, repo.ID, noopSync)
	if len(activeAfter) != 1 || activeAfter[0].SessionID != "sess-a" {
		t.Fatalf("expected only sess-a active after archiving sess-b, got %+v", activeAfter)
	}
	archivedList := readProjectsSidebarArchivedSessions(s, pg, noopSync)
	if len(archivedList) != 1 || archivedList[0].SessionID != "sess-b" || !archivedList[0].Archived {
		t.Fatalf("expected sess-b in archived list, got %+v", archivedList)
	}

	// Reflect server state with Archived timestamp.
	stub.mu.Lock()
	stub.bundle.Sessions.Sessions[1].Archived = &tsNow
	stub.bundle.Sessions.Seq++
	stub.mu.Unlock()
	if err := s.Bridge.AttachEmbedded(stub); err != nil {
		t.Fatalf("AttachEmbedded after archive: %v", err)
	}

	// 2. Opening archived sess-b views it without adding it back to active repo list.
	pg.openArchivedSession(s, archivedList[0])
	if activeSW := repo.Layout.ActiveSessionPtr(); activeSW == nil || activeSW.SessionID() != "sess-b" {
		t.Fatalf("expected sess-b active in chat stage while viewing archived, got %+v", activeSW)
	}
	if activeWhileViewing := readProjectsSidebarSessions(s, pg, repo.ID, noopSync); len(activeWhileViewing) != 1 || activeWhileViewing[0].SessionID != "sess-a" {
		t.Fatalf("expected archived sess-b excluded from active sidebar while viewing, got %+v", activeWhileViewing)
	}

	// 3. Switching back to active sess-a closes temporary archived view.
	pg.activateSession(s, repo, "sess-a", "sess-a", dir, "antigravity", false)
	if _, ok := repo.Layout.FindChatBySessionID("sess-b"); ok {
		t.Fatalf("expected temporary archived sess-b tab closed on switching away")
	}

	// 4. Unarchive sess-b via Undo or menu action: calls session.archive.set(false) and restores it.
	pg.setSessionArchived(s, archivedList[0], false)
	if len(archiveCalls) != 2 || archiveCalls[1].Id != "sess-b" || archiveCalls[1].On {
		t.Fatalf("expected session.archive.set(sess-b, false), got %+v", archiveCalls)
	}
	if activeRestored := readProjectsSidebarSessions(s, pg, repo.ID, noopSync); len(activeRestored) != 2 {
		t.Fatalf("expected 2 active sessions after unarchive, got %+v", activeRestored)
	}
	if archivedAfterRestore := readProjectsSidebarArchivedSessions(s, pg, noopSync); len(archivedAfterRestore) != 0 {
		t.Fatalf("expected 0 archived sessions after unarchive, got %+v", archivedAfterRestore)
	}
}
