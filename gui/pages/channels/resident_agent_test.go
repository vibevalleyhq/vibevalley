package channels

import (
	"encoding/json"
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestChannelResidentAgentAndRepoBindingPopover(t *testing.T) {
	pg, sh, stub := newSeededChannelsHarness(t)

	var updates []protocol.ChannelUpdateInput
	var memberAdds []protocol.ChannelMemberRequest
	var memberRemoves []protocol.ChannelMemberRequest
	stub.callFn = func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.OpAgentList.Op():
			raw, _ := json.Marshal([]protocol.Agent{
				{
					Id:          "researcher",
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
		case protocol.OpRepoList.Op():
			raw, _ := json.Marshal([]protocol.RepoSummary{
				{Name: "core-gateway", Path: "/tmp/core-gateway"},
			})
			return bridge.CallReply{Payload: raw}, nil
		case protocol.OpChannelUpdate.Op():
			var in protocol.ChannelUpdateInput
			if err := json.Unmarshal(payload, &in); err != nil {
				t.Fatalf("unmarshal ChannelUpdateInput: %v", err)
			}
			updates = append(updates, in)
			return bridge.CallReply{}, nil
		case protocol.OpChannelMemberAdd.Op():
			var in protocol.ChannelMemberRequest
			if err := json.Unmarshal(payload, &in); err != nil {
				t.Fatalf("unmarshal ChannelMemberRequest(add): %v", err)
			}
			memberAdds = append(memberAdds, in)
			return bridge.CallReply{}, nil
		case protocol.OpChannelMemberRemove.Op():
			var in protocol.ChannelMemberRequest
			if err := json.Unmarshal(payload, &in); err != nil {
				t.Fatalf("unmarshal ChannelMemberRequest(remove): %v", err)
			}
			memberRemoves = append(memberRemoves, in)
			return bridge.CallReply{}, nil
		default:
			return bridge.CallReply{}, nil
		}
	}

	pg.SetSelectedChannel("release-ops")
	sh.Navigate(string(state.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	waitForChannelsAsync(t, tester, func() bool {
		return len(pg.availableChannelAgents(pg.getExtra())) >= 2 && len(pg.availableChannelRepos(pg.getExtra())) > 0
	})

	// 1. Open channel member/repo menu on #release-ops.
	if err := tester.Click("channel-bind-agent-trigger"); err != nil {
		t.Fatalf("click channel-bind-agent-trigger: %v", err)
	}
	tester.Frame()
	assertOpsContain(t, stub.CallOps(), protocol.OpAgentList.ID(), protocol.OpRepoList.ID())

	// 2. Bind linked repository "core-gateway", then add custom agent "researcher" as member.
	if err := tester.Click("channel-bind-repo-core-gateway"); err != nil {
		t.Fatalf("click channel-bind-repo-core-gateway: %v", err)
	}
	tester.Frame()
	if err := tester.Click("channel-bind-agent-researcher"); err != nil {
		t.Fatalf("click channel-bind-agent-researcher: %v", err)
	}
	tester.Frame()

	if len(updates) != 1 || updates[0].Id != "release-ops" || updates[0].Repo == nil || *updates[0].Repo != "core-gateway" {
		t.Fatalf("unexpected repo binding updates: %+v", updates)
	}
	if len(memberAdds) != 1 || memberAdds[0].Id != "release-ops" || memberAdds[0].Participant != "agent:researcher" {
		t.Fatalf("unexpected member add calls: %+v", memberAdds)
	}

	// 3. Switch to #general and remove its agent member.
	pg.SetSelectedChannel("general")
	sh.Bump()
	tester.Frame()
	if err := tester.Click("channel-bind-agent-trigger"); err != nil {
		t.Fatalf("click channel-bind-agent-trigger on general: %v", err)
	}
	tester.Frame()
	if err := tester.Click("channel-unbind-agent"); err != nil {
		t.Fatalf("click channel-unbind-agent: %v", err)
	}
	tester.Frame()

	if len(memberRemoves) != 1 || memberRemoves[0].Id != "general" || memberRemoves[0].Participant != "agent:vivian" {
		t.Fatalf("expected member remove for agent:vivian on general, got %+v", memberRemoves)
	}
}

func TestChannelSlashAutocompleteAgentMentionsAndRichPresence(t *testing.T) {
	if m, ok := ParseTypedChannelTrigger("/mo", 3); !ok || m.Trigger != '/' || m.Query != "mo" {
		t.Fatalf("expected leading / trigger, got (%+v, %v)", m, ok)
	}
	if _, ok := ParseTypedChannelTrigger("path/to/file", len("path/to/file")); ok {
		t.Fatalf("mid-word slash must not trigger command autocomplete")
	}
	cmds := FilterChannelNameables(buildChannelSlashCommandCandidates(true), "approve")
	if len(cmds) < 2 || cmds[0].Token != "/approve" {
		t.Fatalf("expected /approve commands, got %+v", cmds)
	}

	cands := buildChannelAgentMentionCandidates([]protocol.Agent{
		{Id: "be", Code: "backend", Name: "后端专家", Runtime: "codex", Enabled: true},
		{Id: "off", Code: "disabled", Name: "停用", Runtime: "codex", Enabled: false},
	}, nil)
	foundBackend := false
	for _, c := range cands {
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

func TestChannelInlinePermApprovalAndHeaderBotControls(t *testing.T) {
	pg, sh, stub := newSeededChannelsHarness(t)

	var sent []protocol.SayRequest
	var routedAgent string
	sh.OnSelectTarget = func(route state.RouteID, id string) bool {
		if route == state.RouteAgents {
			routedAgent = id
			return true
		}
		return false
	}

	permKey := "ch-perm:general:orchestrator:req-1"
	stub.callFn = func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.OpChannelMessageList.Op():
			raw, _ := json.Marshal([]protocol.ChatMessage{{
				Id:      "msg-perm-1",
				Number:  1,
				Channel: "general",
				From:    "agent:orchestrator",
				Name:    "主助手",
				Actor:   protocol.ActorAgent("agent:orchestrator", protocol.AgentRoleOrchestrator, nil, nil),
				Text:    "需要审批工具 Bash",
				SendKey: &permKey,
				At:      1700000000000,
			}})
			return bridge.CallReply{Payload: raw}, nil
		case protocol.OpChannelMessageSend.Op():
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
	ex := pg.getExtra()
	ex.channelMessages["general"] = []protocol.ChatMessage{{
		Id:      "msg-perm-1",
		Number:  2,
		Channel: "general",
		From:    "agent:orchestrator",
		Name:    "主助手",
		Actor:   protocol.ActorAgent("agent:orchestrator", protocol.AgentRoleOrchestrator, nil, nil),
		Text:    "需要审批工具 Bash",
		SendKey: &permKey,
		At:      1700000000000,
	}}
	ex.channelMessagesFetched["general"] = true
	ex.timelineCacheValid = false
	sh.Navigate(string(state.RouteChannels))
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

	// 2. Open resident agent popover, switch mode to plan, then click Configure Agent deep-link.
	if err := tester.Click("channel-bind-agent-trigger"); err != nil {
		t.Fatalf("click channel-bind-agent-trigger: %v", err)
	}
	tester.Frame()
	if err := tester.Click("channel-bot-mode-plan"); err != nil {
		t.Fatalf("click channel-bot-mode-plan: %v", err)
	}
	tester.Frame()
	if len(sent) != 2 || sent[1].Text != "/mode plan" {
		t.Fatalf("expected /mode plan command sent, got %+v", sent)
	}

	if err := tester.Click("channel-bind-agent-trigger"); err != nil {
		t.Fatalf("reopen channel-bind-agent-trigger: %v", err)
	}
	tester.Frame()
	if err := tester.Click("channel-configure-agent"); err != nil {
		t.Fatalf("click channel-configure-agent: %v", err)
	}
	tester.Frame()
	if routedAgent != "vivian" {
		t.Fatalf("expected deep-link to RouteAgents(vivian), got %q", routedAgent)
	}
}
