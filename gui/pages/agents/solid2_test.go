package agents

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestAgentsStampsDriveSelectiveReloadWithoutMutexes(t *testing.T) {
	var mu sync.Mutex
	agents := []protocol.Agent{{
		Id:          "worker-claude",
		Code:        "W-01",
		Name:        "Claude Code",
		Role:        protocol.AgentRoleWorker,
		Mode:        protocol.AgentExecutionModeManaged,
		Duty:        "Coding agent",
		Enabled:     true,
		Runtime:     "claude",
		PersonaMode: protocol.PersonaModeAppend,
		Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
	}}
	memories := []protocol.Memory{{
		Id:     "mem-1",
		Agent:  "worker-claude",
		Kind:   protocol.MemoryKindNote,
		Text:   "Initial memory",
		Author: protocol.ActorKindUser,
		At:     time.Now().UnixMilli(),
	}}

	pg, sh, stub := newAgentMemoryHarness(t, func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		mu.Lock()
		defer mu.Unlock()
		switch op {
		case protocol.OpAgentList.Op():
			return bridge.CallReply{Payload: mustJSON(t, agents)}, nil
		case protocol.OpRuntimeList.Op():
			return bridge.CallReply{Payload: mustJSON(t, []protocol.RuntimeInfo{{
				Id:           "claude",
				Preset:       protocol.RuntimePreset{Id: "claude", Label: "Claude Code", Look: protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded}},
				Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{Via: protocol.ViaExecutable}),
				Settings:     protocol.RuntimeSettings{Enabled: true},
			}})}, nil
		case protocol.OpMemoryList.Op():
			return bridge.CallReply{Payload: mustJSON(t, protocol.MemoryList{Memories: memories})}, nil
		default:
			return bridge.CallReply{}, nil
		}
	})
	t.Cleanup(pg.Close)

	tt := myui.NewTester(sh.View, 1440, 960)
	defer tt.Close()
	tt.Frame()

	countOp := func(target string) int {
		n := 0
		for _, op := range stub.CallOps() {
			if op == target {
				n++
			}
		}
		return n
	}

	initAgentLists := countOp(protocol.OpAgentList.Op())
	initMemLists := countOp(protocol.OpMemoryList.Op())
	if initAgentLists == 0 || initMemLists == 0 {
		t.Fatalf("expected initial agent.list & memory.list calls, got agent=%d mem=%d", initAgentLists, initMemLists)
	}

	// External agent creation bumps DomainStamps.Agents -> triggers agent.list reload.
	mu.Lock()
	agents = append(agents, protocol.Agent{
		Id:          "worker-external",
		Code:        "W-02",
		Name:        "External Teammate",
		Role:        protocol.AgentRoleWorker,
		Mode:        protocol.AgentExecutionModeManaged,
		Duty:        "Added via MCP",
		Enabled:     true,
		Runtime:     "claude",
		PersonaMode: protocol.PersonaModeAppend,
		Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
	})
	mu.Unlock()

	var bundle protocol.SliceBundle
	bundle.Ops.Seq = 2
	bundle.Ops.Stamps = protocol.DomainStamps{Agents: 1}
	sh.Bridge.ApplyBundle(protocol.SliceMaskOps, bundle)
	sh.BumpSlice(protocol.SliceMaskOps)
	tt.Frame()

	if got := countOp(protocol.OpAgentList.Op()); got != initAgentLists+1 {
		t.Fatalf("expected Agents stamp bump to reload agent.list (%d -> %d)", initAgentLists, got)
	}
	if len(pg.Agents()) != 2 {
		t.Fatalf("expected 2 agents after stamp refresh, got %d", len(pg.Agents()))
	}

	// External memory write bumps DomainStamps.Memory -> triggers memory.list reload.
	mu.Lock()
	memories = append(memories, protocol.Memory{
		Id:     "mem-external",
		Agent:  "worker-claude",
		Kind:   protocol.MemoryKindNote,
		Text:   "External memory from CLI",
		Author: protocol.ActorKindAgent,
		At:     time.Now().UnixMilli(),
	})
	mu.Unlock()

	bundle.Ops.Seq = 3
	bundle.Ops.Stamps = protocol.DomainStamps{Agents: 1, Memory: 1}
	sh.Bridge.ApplyBundle(protocol.SliceMaskOps, bundle)
	sh.BumpSlice(protocol.SliceMaskOps)
	tt.Frame()

	if got := countOp(protocol.OpMemoryList.Op()); got != initMemLists+1 {
		t.Fatalf("expected Memory stamp bump to reload memory.list (%d -> %d)", initMemLists, got)
	}
	if _, ok := tt.Find("memory-mem-external"); !ok {
		t.Fatal("expected memory-mem-external rendered after Memory stamp bump")
	}

	assertCleanTester(t, tt)
}
