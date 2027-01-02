package desktop

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	pagesprojects "vibevalley.dev/vibevalley/gui/pages/projects"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestVV065AndVV066QuickSwitcherAndComposerLayerStack(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteBoard))
	tester := myui.NewTester(sh.View, 1280, 800)
	defer tester.Close()
	tester.Frame()

	// 1. Cmd+J / TriggerQuickSwitcher preserves the current page and opens QuickSwitcher in LayerStack.
	sh.TriggerQuickSwitcher()
	tester.Frame()
	if sh.CurrentRoute() != state.RouteBoard {
		t.Fatalf("expected TriggerQuickSwitcher to stay on /board, got %q", sh.CurrentRoute())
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
	st := wb.Projects
	st.Repos = []*pagesprojects.RepoEntry{{ID: "r1", Name: "demo", Path: t.TempDir()}}
	st.ActiveRepoID = "r1"
	st.ModelMenuSig.Set(true)
	sh.Navigate(string(state.RouteProjects))
	st.Bump(sh.App)
	tester.Frame()
	if !sh.Env.Layers.Contains("chat-model-popover") {
		t.Fatalf("expected chat-model-popover registered in LayerStack")
	}
	if !sh.Env.Layers.HandleEscape() {
		t.Fatalf("expected HandleEscape to dismiss chat-model-popover")
	}
	tester.Frame()
	stillOpen := st.ModelMenuSig.Peek()
	if stillOpen {
		t.Fatalf("expected ModelMenuOpen=false after LayerStack.HandleEscape")
	}
}

func TestVV070ChannelAutocompleteEnterInsertsInsteadOfSending(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	stub.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.OpAgentList.Op() {
			return setupReply(t, []protocol.Agent{
				{Id: "coder", Code: "coder", Name: "Coder Bot", Enabled: true, Role: protocol.AgentRoleWorker, Mode: protocol.AgentExecutionModeManaged, PersonaMode: protocol.PersonaModeAppend, Runtime: "claude"},
			})
		}
		return bridge.CallReply{}, nil
	}
	sh.Navigate(string(state.RouteChannels))
	tester := myui.NewTester(sh.View, 1280, 800)
	defer tester.Close()
	tester.Frame()

	// Type "@" in channel composer; pressing Enter must complete the mention instead of calling channel.message.send.
	wb.Channels.ChannelDraft.Set("@")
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

	if slices.Contains(stub.CallOps(), protocol.OpChannelMessageSend.Op()) {
		t.Fatalf("expected Enter while autocomplete is open NOT to send raw '@' message, ops=%v", stub.CallOps())
	}
	if got := wb.Channels.ChannelDraft.Get(); got == "@" || got == "" {
		t.Fatalf("expected autocomplete candidate inserted into ChannelDraft, got %q", got)
	}
}

func TestVV075CompactWindowAutoCollapsesRightPane(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	st := wb.Projects
	st.Repos = []*pagesprojects.RepoEntry{{ID: "r1", Name: "demo", Path: t.TempDir()}}
	st.ActiveRepoID = "r1"
	st.SetRightPaneOpen(true)

	sh.Navigate(string(state.RouteProjects))
	// At 1024x768 (< 1100px), secondary right hub pane auto-collapses.
	tester := myui.NewTester(sh.View, 1024, 768)
	defer tester.Close()
	tester.Frame()
	if _, ok := tester.Find("projects-right-hub"); ok {
		t.Fatalf("expected projects-right-hub to auto-collapse on 1024x768 compact window")
	}
}

func TestDynamicIslandClickRoutingAcrossAllTargets(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	repoDir := t.TempDir()
	repoName := "vibevalley"
	chName := "general"

	stub.mu.Lock()
	stub.bundle.Sessions = protocol.SessionsSlice{
		Seq: 2,
		Sessions: []protocol.SessionView{
			{
				Id:       "w15",
				Name:     "Fix Dynamic Island jump",
				Runtime:  "antigravity",
				Cwd:      &repoDir,
				Repo:     &repoName,
				FreeUser: true,
				Phase:    protocol.PhaseView{Tag: protocol.PhaseKindWorking},
			},
			{
				Id:      "w16",
				Name:    "Channel responder",
				Runtime: "claude",
				Channel: &chName,
				Phase:   protocol.PhaseView{Tag: protocol.PhaseKindWorking},
			},
			{Id: "w17", Name: "Review", Runtime: "codex"},
			{Id: "w18", Orchestrator: true, Profile: new("coder")},
		},
	}
	stub.bundle.Collab.Chat.Channels = append(stub.bundle.Collab.Chat.Channels, protocol.Channel{
		Id: "dm_coder", Title: "Coder", Type: protocol.ChannelTypeDirect, Peer: new("agent:coder"),
	})
	stub.mu.Unlock()
	if err := sh.Bridge.AttachEmbedded(stub); err != nil {
		t.Fatalf("re-attach stub: %v", err)
	}
	sh.SyncIsland()

	sh.Navigate(string(state.RouteBoard))
	tester := myui.NewTester(sh.View, 1280, 800)
	defer tester.Close()
	tester.Frame()

	// 1. Clicking an issue on the Dynamic Island while already on /board must open its detail modal.
	sh.OpenIslandTarget("iss-1")
	tester.Frame()
	if sh.CurrentRoute() != state.RouteBoard || wb.Board.SelectedIssue() != "iss-1" {
		t.Fatalf("expected RouteBoard + SelectedIssue=iss-1, got route=%s selected=%q", sh.CurrentRoute(), wb.Board.SelectedIssue())
	}
	if _, ok := tester.Find("issue-detail-modal-backdrop"); !ok {
		t.Fatalf("expected issue-detail-modal-backdrop to open when clicking iss-1 from Dynamic Island while already on /board")
	}

	// 2. Overflow footer ("inbox") and live voice row ("voice:active") must route to /inbox, never /board/inbox.
	sh.OpenIslandTarget("inbox")
	tester.Frame()
	if sh.CurrentRoute() != state.RouteInbox {
		t.Fatalf("expected overflow 'inbox' click to navigate to /inbox, got %s (sub=%s)", sh.CurrentRoute(), sh.CurrentSubRoute())
	}
	sh.OpenIslandTarget("voice:active")
	tester.Frame()
	if sh.CurrentRoute() != state.RouteInbox {
		t.Fatalf("expected 'voice:active' click to navigate to /inbox, got %s", sh.CurrentRoute())
	}

	// 3. Clicking workspace coding session "w15" (no "sess" prefix) must route to /projects and focus session "w15".
	sh.OpenIslandTarget("w15")
	tester.Frame()
	if sh.CurrentRoute() != state.RouteProjects {
		t.Fatalf("expected workspace session 'w15' click to route to /projects, got %s (sub=%s)", sh.CurrentRoute(), sh.CurrentSubRoute())
	}
	var activeSID string
	for _, r := range wb.Projects.Repos {
		if r != nil && r.ID == wb.Projects.ActiveRepoID {
			if sw := r.Layout.ActiveSessionPtr(); sw != nil {
				activeSID = sw.SessionID()
			}
		}
	}
	if activeSID != "w15" {
		t.Fatalf("expected Projects active session tab to be 'w15', got %q", activeSID)
	}

	// 4. Clicking channel session "w16" must route to /channels and select channel "general".
	sh.OpenIslandTarget("w16")
	tester.Frame()
	if sh.CurrentRoute() != state.RouteChannels || wb.Channels.SelectedChannel() != "general" {
		t.Fatalf("expected channel session 'w16' click to route to /channels (general), got route=%s ch=%q", sh.CurrentRoute(), wb.Channels.SelectedChannel())
	}

	// Opening a standalone run routes directly to its Projects context. Existing DMs require no write.
	sh.OpenIslandTarget("w17")
	tester.Frame()
	if sh.CurrentRoute() != state.RouteProjects || sh.CurrentSubRoute() != "/w17" {
		t.Fatalf("island did not route standalone run to projects: %s %s", sh.CurrentRoute(), sh.CurrentSubRoute())
	}
	sh.OpenIslandTarget("w18")
	tester.Frame()
	if sh.CurrentRoute() != state.RouteChannels || wb.Channels.SelectedChannel() != "dm_coder" || slices.Contains(stub.CallOps(), protocol.OpChannelDirectCreate.Op()) {
		t.Fatalf("existing DM should have been selected without creating one: %s %s %v", sh.CurrentRoute(), wb.Channels.SelectedChannel(), stub.CallOps())
	}

	// Even after "w15" finishes and drops out of SessionsSlice, cached target in IslandController still routes to /projects.
	stub.mu.Lock()
	stub.bundle.Sessions = protocol.SessionsSlice{Seq: 3}
	stub.mu.Unlock()
	if err := sh.Bridge.AttachEmbedded(stub); err != nil {
		t.Fatalf("re-attach empty sessions stub: %v", err)
	}
	sh.SyncIsland()

	sh.OpenIslandTarget("w15")
	tester.Frame()
	if sh.CurrentRoute() != state.RouteProjects {
		t.Fatalf("expected completed session 'w15' click to still route to /projects via target cache, got %s", sh.CurrentRoute())
	}

	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked signal reads: %v", u)
	}
	if se := tester.StaticEffects(); len(se) > 0 {
		t.Fatalf("unexpected static effects: %v", se)
	}
}

func TestShellSyncIslandLoadsBotsAndRefreshesOnAgentsStamp(t *testing.T) {
	_, sh, stub := newSeededWorkbench(t)
	sh.Island.SetAssetCacheDir(t.TempDir())

	agentName := "全栈工程师"
	stub.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.OpAgentList.Op() {
			return setupReply(t, []protocol.Agent{
				{
					Id:          "fullstack",
					Code:        "fullstack",
					Name:        agentName,
					Role:        protocol.AgentRoleWorker,
					Mode:        protocol.AgentExecutionModeManaged,
					PersonaMode: protocol.PersonaModeAppend,
					Runtime:     "antigravity",
					Enabled:     true,
				},
			})
		}
		return bridge.CallReply{}, nil
	}

	stub.mu.Lock()
	stub.bundle.Ops.Stamps.Agents = 1
	stub.bundle.Sessions = protocol.SessionsSlice{
		Seq: 1,
		Sessions: []protocol.SessionView{
			{
				Id:        "sess-fs",
				Name:      "全栈工程师 · #general",
				Profile:   new("fullstack"),
				Runtime:   "antigravity",
				Phase:     protocol.PhaseView{Tag: protocol.PhaseKindWorking},
				PhaseText: "working",
			},
		},
	}
	stub.mu.Unlock()
	if err := sh.Bridge.AttachEmbedded(stub); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}

	sh.SyncIsland()
	glance, _ := sh.Island.Glance()
	if len(glance.Rows) != 1 {
		t.Fatalf("expected 1 island row, got %+v", glance.Rows)
	}
	row := glance.Rows[0]
	if row.AgentName == nil || *row.AgentName != "全栈工程师" || row.Title != "#general" {
		t.Fatalf("unexpected synced row: %+v", row)
	}
	if row.AvatarPath == nil || !strings.Contains(*row.AvatarPath, "avatar-fullstack-") {
		t.Fatalf("expected avatar-fullstack path, got %+v", row.AvatarPath)
	}
	if row.RuntimeIconPath == nil || !strings.Contains(*row.RuntimeIconPath, "engine-antigravity-") {
		t.Fatalf("expected engine-antigravity path, got %+v", row.RuntimeIconPath)
	}

	// Bump OpsSlice.Stamps.Agents and rename bot -> SyncIslandAgentsIfStale must re-query and update glance.
	agentName = "全栈大师"
	stub.mu.Lock()
	stub.bundle.Ops.Stamps.Agents = 2
	stub.mu.Unlock()
	if err := sh.Bridge.AttachEmbedded(stub); err != nil {
		t.Fatalf("re-AttachEmbedded: %v", err)
	}
	sh.SyncIslandAgentsIfStale()
	glance, _ = sh.Island.Glance()
	if len(glance.Rows) != 1 || glance.Rows[0].AgentName == nil || *glance.Rows[0].AgentName != "全栈大师" {
		t.Fatalf("expected renamed bot after Agents stamp bump, got %+v", glance.Rows)
	}
}
