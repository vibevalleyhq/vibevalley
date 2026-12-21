package channels

import (
	"encoding/json"
	"sync"
	"testing"

	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestChannelsStampsDriveSelectiveReloadWithoutMutexes(t *testing.T) {
	pg, s, tr := newSeededChannelsHarness(t)

	var mu sync.Mutex
	msgs := []protocol.ChatMessage{{
		Id:      "msg-init",
		Channel: "general",
		Number:  1,
		Kind:    protocol.MessageKindChat,
		Actor:   protocol.Actor{Kind: protocol.ActorKindUser},
		Name:    "Alice",
		Text:    "Initial message",
		At:      1765153560000,
	}}
	agents := []protocol.Agent{{
		Id: "he", Name: "小何", Enabled: true,
		Role: protocol.AgentRoleWorker, Mode: protocol.AgentExecutionModeManaged,
		PersonaMode: protocol.PersonaModeAppend,
		Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
	}}

	tr.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		mu.Lock()
		defer mu.Unlock()
		switch op {
		case protocol.OpChannelMessageList.Op():
			raw, _ := json.Marshal(msgs)
			return bridge.CallReply{Payload: raw}, nil
		case protocol.OpAgentList.Op():
			raw, _ := json.Marshal(agents)
			return bridge.CallReply{Payload: raw}, nil
		case protocol.OpRepoList.Op():
			raw, _ := json.Marshal([]protocol.RepoSummary{{Name: "core-gateway"}})
			return bridge.CallReply{Payload: raw}, nil
		default:
			return bridge.CallReply{}, nil
		}
	}

	tt, _ := testChannelUI(t, s)

	countOp := func(target string) int {
		n := 0
		for _, op := range tr.CallOps() {
			if op == target {
				n++
			}
		}
		return n
	}

	initMsgLists := countOp(protocol.OpChannelMessageList.Op())
	initAgentLists := countOp(protocol.OpAgentList.Op())
	if initMsgLists == 0 || initAgentLists == 0 {
		t.Fatalf("expected initial channel.message.list & agent.list, got msg=%d agent=%d", initMsgLists, initAgentLists)
	}

	// External mutation bumps Channels stamp -> reloads active channel messages.
	mu.Lock()
	msgs = append(msgs, protocol.ChatMessage{
		Id:      "msg-from-cli",
		Channel: "general",
		Number:  2,
		Kind:    protocol.MessageKindChat,
		Actor:   protocol.Actor{Kind: protocol.ActorKindUser},
		Name:    "CLI",
		Text:    "Posted from external CLI",
		At:      1765153565000,
	})
	mu.Unlock()

	var bundle protocol.SliceBundle
	bundle.Ops.Seq = 2
	bundle.Ops.Stamps = protocol.DomainStamps{Channels: 1}
	s.Bridge.ApplyBundle(protocol.SliceMaskOps, bundle)
	s.BumpSlice(protocol.SliceMaskOps)
	tt.Frame()

	if got := countOp(protocol.OpChannelMessageList.Op()); got != initMsgLists+1 {
		t.Fatalf("expected Channels stamp bump to reload channel.message.list (%d -> %d)", initMsgLists, got)
	}
	if _, ok := tt.Find("channel-msg-row-msg-from-cli"); !ok {
		t.Fatal("expected channel-msg-row-msg-from-cli rendered after Channels stamp bump")
	}

	// External mutation bumps Agents stamp -> reloads channel binding agents.
	mu.Lock()
	agents = append(agents, protocol.Agent{
		Id: "han", Name: "小韩", Enabled: true,
		Role: protocol.AgentRoleWorker, Mode: protocol.AgentExecutionModeManaged,
		PersonaMode: protocol.PersonaModeAppend,
		Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
	})
	mu.Unlock()

	bundle.Ops.Seq = 3
	bundle.Ops.Stamps = protocol.DomainStamps{Channels: 1, Agents: 1}
	s.Bridge.ApplyBundle(protocol.SliceMaskOps, bundle)
	s.BumpSlice(protocol.SliceMaskOps)
	tt.Frame()

	if got := countOp(protocol.OpAgentList.Op()); got != initAgentLists+1 {
		t.Fatalf("expected Agents stamp bump to reload agent.list (%d -> %d)", initAgentLists, got)
	}
	if got := len(pg.availableChannelAgents(pg.getExtra())); got < 3 {
		t.Fatalf("expected orchestrator + 2 refreshed agents, got %d", got)
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("expected 0 untracked reads, got %v", u)
	}
	if se := tt.StaticEffects(); len(se) != 0 {
		t.Fatalf("expected 0 static effects, got %v", se)
	}
}
