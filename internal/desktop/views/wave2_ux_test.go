package views

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestVV065AndVV066QuickSwitcherAndComposerLayerStack(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	sh.Navigate(string(shell.RouteBoard))
	tester := myui.NewTester(sh.View, 1280, 800)
	tester.Frame()

	// 1. Cmd+J / TriggerQuickSwitcher navigates to /channels and opens QuickSwitcher in LayerStack.
	sh.TriggerQuickSwitcher()
	tester.Frame()
	if sh.Route != shell.RouteChannels {
		t.Fatalf("expected TriggerQuickSwitcher to navigate to /channels, got %q", sh.Route)
	}
	if _, ok := tester.Find("channel-quick-switcher"); !ok {
		t.Fatalf("expected channel-quick-switcher to be visible")
	}
	if !sh.Env.Layers.Contains("channel-quick-switcher-layer") {
		t.Fatalf("expected QuickSwitcher to register in LayerStack")
	}
	// Escape via LayerStack dismisses QuickSwitcher even when input lacks focus.
	if !sh.Env.Layers.HandleEscape() {
		t.Fatalf("expected LayerStack.HandleEscape to dismiss QuickSwitcher")
	}
	tester.Frame()
	if _, ok := tester.Find("channel-quick-switcher"); ok {
		t.Fatalf("expected QuickSwitcher closed after LayerStack.HandleEscape")
	}

	// 2. ChatComposer popovers register in LayerStack and dismiss on HandleEscape.
	st := projectsStateFor(wb)
	st.mu.Lock()
	st.Repos = []*projectRepoEntry{{ID: "r1", Name: "demo", Path: t.TempDir()}}
	st.ActiveRepoID = "r1"
	st.ModelMenuOpen = true
	st.mu.Unlock()
	sh.Navigate(string(shell.RouteProjects))
	st.bump(sh)
	tester.Frame()
	if !sh.Env.Layers.Contains("chat-model-popover") {
		t.Fatalf("expected chat-model-popover registered in LayerStack")
	}
	if !sh.Env.Layers.HandleEscape() {
		t.Fatalf("expected HandleEscape to dismiss chat-model-popover")
	}
	tester.Frame()
	st.mu.Lock()
	stillOpen := st.ModelMenuOpen
	st.mu.Unlock()
	if stillOpen {
		t.Fatalf("expected ModelMenuOpen=false after LayerStack.HandleEscape")
	}
}

func TestVV069PerSessionDraftIsolationAndHistoryReset(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	st := projectsStateFor(wb)

	st.mu.Lock()
	r1 := &projectRepoEntry{ID: "repo-a", Name: "alpha", Path: t.TempDir()}
	r2 := &projectRepoEntry{ID: "repo-b", Name: "beta", Path: t.TempDir()}
	st.Repos = []*projectRepoEntry{r1, r2}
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

func TestVV070ChannelAutocompleteEnterInsertsInsteadOfSending(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(shell.RouteChannels))
	tester := myui.NewTester(sh.View, 1280, 800)
	tester.Frame()

	// Type "@" in channel composer; pressing Enter must complete the mention instead of calling channel.message.send.
	wb.ChannelDraft.Set("@")
	sh.Bump()
	tester.Frame()

	if _, ok := tester.Find("channel-composer-autocomplete"); !ok {
		t.Fatalf("expected channel-composer-autocomplete popup to appear for '@'")
	}
	if err := tester.Focus("channel-composer-input"); err != nil {
		t.Fatalf("focus channel-composer-input: %v", err)
	}
	tester.Key(0, myui.KeyEnter)
	tester.Frame()

	if slices.Contains(stub.CallOps(), protocol.EndpointChannelMessageSend.Op()) {
		t.Fatalf("expected Enter while autocomplete is open NOT to send raw '@' message, ops=%v", stub.CallOps())
	}
	if got := wb.ChannelDraft.Get(); got == "@" || got == "" {
		t.Fatalf("expected autocomplete candidate inserted into ChannelDraft, got %q", got)
	}
}

func TestVV074SessionSetConfigAndRepoMountRollbackOnError(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	stub.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.EndpointSessionSetConfig.Op(),
			protocol.EndpointRepoMount.Op():
			return bridge.CallReply{}, errors.New("server denied")
		}
		return bridge.CallReply{}, nil
	}

	st := projectsStateFor(wb)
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

func TestVV075CompactWindowAutoCollapsesRightPane(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	st := projectsStateFor(wb)
	st.mu.Lock()
	st.Repos = []*projectRepoEntry{{ID: "r1", Name: "demo", Path: t.TempDir()}}
	st.ActiveRepoID = "r1"
	st.RightPaneOpen = true
	st.mu.Unlock()

	sh.Navigate(string(shell.RouteProjects))
	// At 1024x768 (< 1100px), secondary right hub pane auto-collapses.
	tester := myui.NewTester(sh.View, 1024, 768)
	tester.Frame()
	if _, ok := tester.Find("projects-right-hub"); ok {
		t.Fatalf("expected projects-right-hub to auto-collapse on 1024x768 compact window")
	}
}
