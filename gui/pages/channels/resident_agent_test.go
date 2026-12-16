package channels

import (
	"encoding/json"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestChannelResidentAgentAndRepoBindingPopover(t *testing.T) {
	pg, sh, stub := newSeededChannelsHarness(t)

	var updates []protocol.ChannelUpdateInput
	stub.callFn = func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.EndpointAgentList.Op():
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
		default:
			return bridge.CallReply{}, nil
		}
	}

	pg.SetSelectedChannel("release-ops")
	sh.Navigate(string(shell.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// 1. Open resident agent binding menu on unbound channel #release-ops.
	if err := tester.Click("channel-bind-agent-trigger"); err != nil {
		t.Fatalf("click channel-bind-agent-trigger: %v", err)
	}
	tester.Frame()
	assertOpsContain(t, stub.CallOps(), protocol.EndpointAgentList, protocol.EndpointRepoList)

	// 2. Bind linked repository "core-gateway", then bind custom agent "researcher".
	if err := tester.Click("channel-bind-repo-core-gateway"); err != nil {
		t.Fatalf("click channel-bind-repo-core-gateway: %v", err)
	}
	tester.Frame()
	if err := tester.Click("channel-bind-agent-researcher"); err != nil {
		t.Fatalf("click channel-bind-agent-researcher: %v", err)
	}
	tester.Frame()

	if len(updates) != 2 {
		t.Fatalf("expected 2 channel.update calls, got %d (%+v)", len(updates), updates)
	}
	if updates[0].Id != "release-ops" || updates[0].Repo == nil || *updates[0].Repo != "core-gateway" {
		t.Fatalf("unexpected repo binding update: %+v", updates[0])
	}
	if updates[1].Id != "release-ops" || updates[1].Orchestrator == nil || *updates[1].Orchestrator != "researcher" {
		t.Fatalf("unexpected agent binding update: %+v", updates[1])
	}

	// 3. Switch to bound #general and unbind its default resident agent.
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

	if len(updates) != 3 {
		t.Fatalf("expected 3rd channel.update for unbind, got %d", len(updates))
	}
	if updates[2].Id != "general" || updates[2].Orchestrator == nil || *updates[2].Orchestrator != "" {
		t.Fatalf("expected empty string unbind payload, got %+v", updates[2])
	}
}
