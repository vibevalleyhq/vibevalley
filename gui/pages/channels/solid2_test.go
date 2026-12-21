package channels

import (
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func waitForChannelsAsync(t *testing.T, tt *myui.Tester, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	tt.Frame()
}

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

	waitForChannelsAsync(t, tt, func() bool {
		return countOp(protocol.OpChannelMessageList.Op()) > 0 && countOp(protocol.OpAgentList.Op()) > 0 && len(pg.availableChannelAgents(pg.getExtra())) >= 2
	})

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

	// External mutation bumps Agents stamp -> reloads channel binding agents via myui.NewAsync.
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
	waitForChannelsAsync(t, tt, func() bool {
		return countOp(protocol.OpAgentList.Op()) > initAgentLists && len(pg.availableChannelAgents(pg.getExtra())) >= 3
	})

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
	if sw := tt.StoreWrites(); len(sw) != 0 {
		t.Fatalf("expected 0 store writes, got %v", sw)
	}
	if ow := tt.OwnedWrites(); len(ow) != 0 {
		t.Fatalf("expected 0 owned writes, got %v", ow)
	}
}

func TestChannelsBindingAsyncErrorBannerAndRetry(t *testing.T) {
	pg, s, tr := newSeededChannelsHarness(t)

	var agentAttempts atomic.Int32
	tr.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.OpAgentList.Op():
			if agentAttempts.Add(1) == 1 {
				return bridge.CallReply{}, errors.New("agent catalog offline")
			}
			raw, _ := json.Marshal([]protocol.Agent{{
				Id: "he", Name: "小何", Enabled: true,
				Role: protocol.AgentRoleWorker, Mode: protocol.AgentExecutionModeManaged,
				PersonaMode: protocol.PersonaModeAppend,
				Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
			}})
			return bridge.CallReply{Payload: raw}, nil
		case protocol.OpRepoList.Op():
			raw, _ := json.Marshal([]protocol.RepoSummary{{Name: "core-gateway"}})
			return bridge.CallReply{Payload: raw}, nil
		default:
			return bridge.CallReply{}, nil
		}
	}

	tt, click := testChannelUI(t, s)
	waitForChannelsAsync(t, tt, func() bool {
		_, ok := tt.Find("channel-binding-async-error")
		return ok
	})
	if _, ok := tt.Find("channel-binding-async-error"); !ok {
		t.Fatal("expected channel-binding-async-error banner on agent.list error")
	}

	click("channel-binding-async-retry")
	waitForChannelsAsync(t, tt, func() bool {
		_, errVisible := tt.Find("channel-binding-async-error")
		return !errVisible && len(pg.availableChannelAgents(pg.getExtra())) >= 2
	})
	if got := len(pg.availableChannelAgents(pg.getExtra())); got < 2 {
		t.Fatalf("expected recovered agents after retry, got %d", got)
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 || len(tt.StoreWrites()) != 0 || len(tt.OwnedWrites()) != 0 {
		t.Fatalf("reactive issues: untracked=%v static=%v storeWrites=%v ownedWrites=%v",
			tt.Untracked(), tt.StaticEffects(), tt.StoreWrites(), tt.OwnedWrites())
	}
}
