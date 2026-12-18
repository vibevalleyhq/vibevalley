package channels

import (
	"encoding/json"
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestChannelMembersAndRepoPopover(t *testing.T) {
	pg, sh, stub := newSeededChannelsHarness(t)

	var updates []protocol.ChannelUpdateInput
	var added []protocol.ChannelMemberRequest
	var removed []protocol.ChannelMemberRequest
	stub.callFn = func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.EndpointAgentList.Op():
			raw, _ := json.Marshal([]protocol.Agent{
				{
					Id:          "shenkuo",
					Code:        "shenkuo",
					Name:        "沈括",
					Role:        protocol.AgentRoleWorker,
					Mode:        protocol.AgentExecutionModeManaged,
					PersonaMode: protocol.PersonaModeAppend,
					Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
					Enabled:     true,
					Runtime:     "claude",
				},
				{
					Id:          "researcher",
					Code:        "researcher",
					Name:        "调研专家",
					Role:        protocol.AgentRoleWorker,
					Mode:        protocol.AgentExecutionModeManaged,
					PersonaMode: protocol.PersonaModeAppend,
					Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
					Enabled:     true,
					Runtime:     "codex",
				},
			})
			return bridge.CallReply{Payload: raw}, nil
		case protocol.EndpointRepoList.Op():
			raw, _ := json.Marshal([]protocol.RepoSummary{
				{Name: "core-gateway", Path: "/tmp/core-gateway"},
			})
			return bridge.CallReply{Payload: raw}, nil
		case protocol.EndpointChannelUpdate.Op():
			var in protocol.ChannelUpdateInput
			if err := json.Unmarshal(payload, &in); err != nil {
				t.Fatalf("unmarshal ChannelUpdateInput: %v", err)
			}
			updates = append(updates, in)
			return bridge.CallReply{}, nil
		case protocol.EndpointChannelMemberAdd.Op():
			var in protocol.ChannelMemberRequest
			if err := json.Unmarshal(payload, &in); err != nil {
				t.Fatalf("unmarshal ChannelMemberRequest(add): %v", err)
			}
			added = append(added, in)
			return bridge.CallReply{}, nil
		case protocol.EndpointChannelMemberRemove.Op():
			var in protocol.ChannelMemberRequest
			if err := json.Unmarshal(payload, &in); err != nil {
				t.Fatalf("unmarshal ChannelMemberRequest(remove): %v", err)
			}
			removed = append(removed, in)
			return bridge.CallReply{}, nil
		default:
			return bridge.CallReply{}, nil
		}
	}

	pg.SetSelectedChannel("release-ops")
	sh.Navigate(string(shell.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// Ghost orchestrator sidebar row must NOT exist anywhere in /channels.
	if _, ok := tester.Find("channel-item-orchestrator"); ok {
		t.Fatalf("unexpected phantom channel-item-orchestrator row in sidebar")
	}

	// 1. Open members & environment menu on #release-ops.
	if err := tester.Click("channel-members-trigger"); err != nil {
		t.Fatalf("click channel-members-trigger: %v", err)
	}
	tester.Frame()
	assertOpsContain(t, stub.CallOps(), protocol.EndpointAgentList, protocol.EndpointRepoList)

	// 2. Bind linked repository "core-gateway" and add teammate "researcher" to #release-ops.
	if err := tester.Click("channel-bind-repo-core-gateway"); err != nil {
		t.Fatalf("click channel-bind-repo-core-gateway: %v", err)
	}
	tester.Frame()
	if err := tester.Click("channel-member-toggle-researcher"); err != nil {
		t.Fatalf("click channel-member-toggle-researcher: %v", err)
	}
	tester.Frame()

	if len(updates) != 1 || updates[0].Id != "release-ops" || updates[0].Repo == nil || *updates[0].Repo != "core-gateway" {
		t.Fatalf("unexpected repo update: %+v", updates)
	}
	if len(added) != 1 || added[0].Id != "release-ops" || added[0].Participant != "agent:researcher" {
		t.Fatalf("unexpected member add: %+v", added)
	}

	// 3. Switch to #general (where shenkuo is a member) and remove shenkuo via toggle.
	pg.SwitchSelectedChannel(sh, "general")
	tester.Frame()
	if err := tester.Click("channel-members-trigger"); err != nil {
		t.Fatalf("click channel-members-trigger on general: %v", err)
	}
	tester.Frame()
	if err := tester.Click("channel-member-toggle-shenkuo"); err != nil {
		t.Fatalf("click channel-member-toggle-shenkuo: %v", err)
	}
	tester.Frame()

	if len(removed) != 1 || removed[0].Id != "general" || removed[0].Participant != "agent:shenkuo" {
		t.Fatalf("expected member removal of agent:shenkuo from general, got %+v", removed)
	}
}

func TestChannelSlashAutocompleteAgentMentionsAndRichPresence(t *testing.T) {
	if m, ok := ParseTypedChannelTrigger("/mo", 3); !ok || m.Trigger != '/' || m.Query != "mo" {
		t.Fatalf("expected leading / trigger, got (%+v, %v)", m, ok)
	}
	if _, ok := ParseTypedChannelTrigger("path/to/file", len("path/to/file")); ok {
		t.Fatalf("mid-word slash must not trigger command autocomplete")
	}
	cmds := FilterChannelNameables(BuildChannelSlashCommandCandidates(true), "approve")
	if len(cmds) < 2 || cmds[0].Token != "/approve" {
		t.Fatalf("expected /approve commands, got %+v", cmds)
	}

	cands := BuildChannelAgentMentionCandidates([]protocol.Agent{
		{Id: "be", Code: "backend", Name: "后端专家", Runtime: "codex", Enabled: true},
		{Id: "fe", Code: "frontend", Name: "前端专家", Runtime: "claude", Enabled: true},
		{Id: "off", Code: "disabled", Name: "停用", Runtime: "codex", Enabled: false},
	}, []string{"agent:frontend"})
	if len(cands) < 2 || cands[0].Token != "@frontend" {
		t.Fatalf("expected active channel member @frontend ranked first, got %+v", cands)
	}
	foundBackend := false
	for _, c := range cands {
		if c.Token == "@orchestrator" {
			t.Fatalf("phantom @orchestrator must not appear in mention candidates")
		}
		if c.Token == "@backend" {
			foundBackend = true
		}
		if c.Token == "@disabled" {
			t.Fatalf("disabled agent should not appear in mention candidates")
		}
	}
	if !foundBackend {
		t.Fatalf("expected idle enabled agent @backend in mention candidates: %+v", cands)
	}

	pres := ActiveChannelPresences([]protocol.SessionView{{
		Id:   "sess-1",
		Name: "后端助手",
		Phase: protocol.PhaseView{
			Tag: protocol.PhaseKindWorking,
			Working: &protocol.PhaseWorkingView{
				Since: 1700000000000,
				Doing: protocol.DoingView{Action: protocol.SessionActionRunCommand, Label: "go test ./..."},
			},
		},
	}, {
		Id:   "sess-2",
		Name: "审批助手",
		Phase: protocol.PhaseView{
			Tag: protocol.PhaseKindWorking,
			Working: &protocol.PhaseWorkingView{
				Since: 1700000000000,
				Doing: protocol.DoingView{Action: protocol.SessionActionWait, Label: "Bash: rm -rf /tmp/x"},
			},
		},
	}})
	if len(pres) != 2 {
		t.Fatalf("expected 2 presences, got %d", len(pres))
	}
	if !strings.Contains(pres[0].Status, "go test ./...") {
		t.Fatalf("expected command label in presence status, got %q", pres[0].Status)
	}
	if !pres[1].WaitingPerm || !strings.Contains(pres[1].Status, "等待审批") {
		t.Fatalf("expected waiting perm presence, got %+v", pres[1])
	}
}

func TestChannelInlinePermApprovalHeaderControlsAndUnaddressedGuide(t *testing.T) {
	pg, sh, stub := newSeededChannelsHarness(t)

	var sent []protocol.SayRequest
	var routedAgent string
	sh.OnSelectTarget = func(route shell.RouteID, id string) bool {
		if route == shell.RouteAgents {
			routedAgent = id
			return true
		}
		return false
	}

	permKey := "ch-perm:general:shenkuo:req-1"
	stub.callFn = func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.EndpointAgentList.Op():
			raw, _ := json.Marshal([]protocol.Agent{
				{
					Id:          "shenkuo",
					Code:        "shenkuo",
					Name:        "沈括",
					Role:        protocol.AgentRoleWorker,
					Mode:        protocol.AgentExecutionModeManaged,
					PersonaMode: protocol.PersonaModeAppend,
					Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
					Enabled:     true,
					Runtime:     "claude",
				},
				{
					Id:          "linhui",
					Code:        "linhui",
					Name:        "林徽",
					Role:        protocol.AgentRoleWorker,
					Mode:        protocol.AgentExecutionModeManaged,
					PersonaMode: protocol.PersonaModeAppend,
					Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
					Enabled:     true,
					Runtime:     "codex",
				},
			})
			return bridge.CallReply{Payload: raw}, nil
		case protocol.EndpointChannelMessageList.Op():
			raw, _ := json.Marshal([]protocol.ChatMessage{{
				Id:      "msg-perm-1",
				Number:  1,
				Channel: "general",
				From:    "agent:shenkuo",
				Name:    "沈括",
				Actor:   protocol.ActorAgent("agent:shenkuo", protocol.AgentRoleWorker, nil, nil),
				Text:    "需要审批工具 Bash",
				SendKey: &permKey,
				At:      1700000000000,
			}})
			return bridge.CallReply{Payload: raw}, nil
		case protocol.EndpointChannelMessageSend.Op():
			var req protocol.SayRequest
			if err := json.Unmarshal(payload, &req); err != nil {
				t.Fatalf("unmarshal SayRequest: %v", err)
			}
			sent = append(sent, req)
			return bridge.CallReply{}, nil
		default:
			return bridge.CallReply{}, nil
		}
	}

	pg.SetSelectedChannel("general")
	ex := pg.channelState()
	pg.extraMu.Lock()
	ex.channelMessages["general"] = []protocol.ChatMessage{{
		Id:      "msg-perm-1",
		Number:  2,
		Channel: "general",
		From:    "agent:shenkuo",
		Name:    "沈括",
		Actor:   protocol.ActorAgent("agent:shenkuo", protocol.AgentRoleWorker, nil, nil),
		Text:    "需要审批工具 Bash",
		SendKey: &permKey,
		At:      1700000000000,
	}}
	ex.channelMessagesFetched["general"] = true
	ex.timelineCacheValid = false
	pg.extraMu.Unlock()
	sh.Navigate(string(shell.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// 1. Click inline Approve button on the ch-perm:* message.
	if err := tester.Click("channel-perm-approve-msg-perm-1"); err != nil {
		t.Fatalf("click channel-perm-approve-msg-perm-1: %v", err)
	}
	tester.Frame()
	if len(sent) != 1 || sent[0].Text != "/approve" {
		t.Fatalf("expected /approve command sent, got %+v", sent)
	}

	// 2. Open members & controls popover, switch mode to plan, then click Configure Teammate deep-link.
	if err := tester.Click("channel-members-trigger"); err != nil {
		t.Fatalf("click channel-members-trigger: %v", err)
	}
	tester.Frame()
	if err := tester.Click("channel-bot-mode-plan"); err != nil {
		t.Fatalf("click channel-bot-mode-plan: %v", err)
	}
	tester.Frame()
	if len(sent) != 2 || sent[1].Text != "/mode plan" {
		t.Fatalf("expected /mode plan command sent, got %+v", sent)
	}

	if err := tester.Click("channel-members-trigger"); err != nil {
		t.Fatalf("reopen channel-members-trigger: %v", err)
	}
	tester.Frame()
	if err := tester.Click("channel-configure-agent"); err != nil {
		t.Fatalf("click channel-configure-agent: %v", err)
	}
	tester.Frame()
	if routedAgent != "shenkuo" {
		t.Fatalf("expected deep-link to RouteAgents(shenkuo), got %q", routedAgent)
	}

	// 3. Switch to 0-member #release-ops with an unaddressed user message -> mention guide bar renders one-click teammate chips!
	userName := "You"
	pg.extraMu.Lock()
	ex.channelMessages["release-ops"] = []protocol.ChatMessage{{
		Id:      "msg-unaddr-1",
		Number:  5,
		Channel: "release-ops",
		From:    "user:self",
		Name:    userName,
		Actor:   protocol.ActorUser("user:self", &userName),
		Text:    "喂，我们现在有哪些人？",
		At:      1700000010000,
	}}
	ex.channelMessagesFetched["release-ops"] = true
	ex.timelineCacheValid = false
	pg.extraMu.Unlock()
	pg.SwitchSelectedChannel(sh, "release-ops")
	tester.Frame()

	if _, ok := tester.Find("channel-mention-guide-bar"); !ok {
		t.Fatalf("expected channel-mention-guide-bar to appear for unaddressed user message")
	}
	if err := tester.Click("channel-quick-mention-linhui"); err != nil {
		t.Fatalf("click channel-quick-mention-linhui: %v", err)
	}
	tester.Frame()
	if len(sent) != 3 || !strings.Contains(sent[2].Text, "@linhui") {
		t.Fatalf("expected one-click @linhui dispatch, got %+v", sent)
	}
}
