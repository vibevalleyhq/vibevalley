package state

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"

	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type catalogStubBackend struct {
	runtimeCalls atomic.Int32
	agentCalls   atomic.Int32
	repoCalls    atomic.Int32
	noteCalls    atomic.Int32
}

func (b *catalogStubBackend) SnapshotBundle() protocol.SliceBundle { return protocol.SliceBundle{} }
func (b *catalogStubBackend) SubscribeSlices(func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}
func (b *catalogStubBackend) Call(_ context.Context, op string, _ json.RawMessage) (bridge.CallReply, error) {
	switch op {
	case protocol.EndpointRuntimeList.Op():
		b.runtimeCalls.Add(1)
		preset := protocol.RuntimePreset{Label: "DeepSeek Harness", Look: protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded}}
		raw, _ := json.Marshal([]protocol.RuntimeInfo{{Id: "dsh", Preset: preset, Installation: protocol.NewInstallationNotFound()}})
		return bridge.CallReply{Payload: raw}, nil
	case protocol.EndpointRuntimeRefresh.Op():
		models := []protocol.ModelEntry{{Id: "deepseek-v4-pro", Name: "DeepSeek-V4-Pro"}}
		preset := protocol.RuntimePreset{Label: "DeepSeek Harness", Look: protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded}}
		raw, _ := json.Marshal(protocol.RuntimeInfo{Id: "dsh", Preset: preset, Installation: protocol.NewInstallationNotFound(), Models: &models})
		return bridge.CallReply{Payload: raw}, nil
	case protocol.EndpointAgentList.Op():
		b.agentCalls.Add(1)
		raw, _ := json.Marshal([]protocol.Agent{{Id: "orchestrator", Name: "Orchestrator", Role: protocol.AgentRoleOrchestrator, Mode: protocol.AgentExecutionModeManaged, PersonaMode: protocol.PersonaModeAppend, Look: protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded}, Enabled: true}})
		return bridge.CallReply{Payload: raw}, nil
	case protocol.EndpointRepoList.Op():
		b.repoCalls.Add(1)
		raw, _ := json.Marshal([]protocol.RepoSummary{{Name: "vibevalley", Path: "/tmp/vibevalley"}})
		return bridge.CallReply{Payload: raw}, nil
	case protocol.EndpointNoteList.Op():
		b.noteCalls.Add(1)
		raw, _ := json.Marshal([]protocol.Note{{ID: "note-1", Title: "Architecture", NoteType: protocol.NoteTypeDoc}})
		return bridge.CallReply{Payload: raw}, nil
	default:
		return bridge.CallReply{Payload: json.RawMessage("null")}, nil
	}
}

func TestCatalogStoreCachesSharesAndInvalidatesAcrossConsumers(t *testing.T) {
	stub := &catalogStubBackend{}
	br := bridge.NewBridge(nil)
	defer br.Close()
	if err := br.AttachEmbedded(stub); err != nil {
		t.Fatal(err)
	}
	st := NewStoreWithBridge(br, false, nil)
	ctx := context.Background()

	// 1. Multiple consumers calling LoadRepos / LoadAgents / LoadRuntimes / LoadNotes hit RPC once.
	for range 3 {
		if repos, err := st.Catalog.LoadRepos(ctx); err != nil || len(repos) != 1 {
			t.Fatalf("LoadRepos = (%+v, %v)", repos, err)
		}
		if agents, err := st.Catalog.LoadAgents(ctx); err != nil || len(agents) != 1 {
			t.Fatalf("LoadAgents = (%+v, %v)", agents, err)
		}
		if rts, err := st.Catalog.LoadRuntimes(ctx); err != nil || len(rts) != 1 {
			t.Fatalf("LoadRuntimes = (%+v, %v)", rts, err)
		}
		if notes, err := st.Catalog.LoadNotes(ctx); err != nil || len(notes) != 1 {
			t.Fatalf("LoadNotes = (%+v, %v)", notes, err)
		}
	}
	if stub.repoCalls.Load() != 1 || stub.agentCalls.Load() != 1 || stub.runtimeCalls.Load() != 1 || stub.noteCalls.Load() != 1 {
		t.Fatalf("expected 1 RPC per catalog, got repo=%d agent=%d runtime=%d note=%d",
			stub.repoCalls.Load(), stub.agentCalls.Load(), stub.runtimeCalls.Load(), stub.noteCalls.Load())
	}

	// 2. RefreshRuntime updates the shared Runtimes cache and bumps RuntimesRev.
	revBefore := st.Catalog.RuntimesRev().Peek()
	if _, err := st.Catalog.RefreshRuntime(ctx, "dsh"); err != nil {
		t.Fatalf("RefreshRuntime: %v", err)
	}
	if st.Catalog.RuntimesRev().Peek() <= revBefore {
		t.Fatal("expected RuntimesRev bumped after RefreshRuntime")
	}
	rts, ok := st.Catalog.Runtimes()
	if !ok || len(rts) != 1 || rts[0].Models == nil || len(*rts[0].Models) != 1 {
		t.Fatalf("expected refreshed dsh models in shared cache, got %+v", rts)
	}

	// 3. Invalidate marks only the specified catalog stale so next Load refetches it.
	st.Catalog.Invalidate(CatalogRepos)
	if _, err := st.Catalog.LoadRepos(ctx); err != nil {
		t.Fatalf("LoadRepos after invalidate: %v", err)
	}
	if stub.repoCalls.Load() != 2 || stub.agentCalls.Load() != 1 {
		t.Fatalf("expected only repos refetched (repo=%d agent=%d)", stub.repoCalls.Load(), stub.agentCalls.Load())
	}
}
