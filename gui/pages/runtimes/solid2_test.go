package runtimes

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type stubRuntimesTransport struct {
	mu       sync.Mutex
	bundle   protocol.SliceBundle
	ops      []string
	runtimes []protocol.RuntimeInfo
}

func (st *stubRuntimesTransport) Call(_ context.Context, op string, _ json.RawMessage) (bridge.CallReply, error) {
	st.mu.Lock()
	st.ops = append(st.ops, op)
	st.bundle.Seq++
	seq := st.bundle.Seq
	rts := append([]protocol.RuntimeInfo(nil), st.runtimes...)
	st.mu.Unlock()
	if op == protocol.OpRuntimeList.Op() {
		raw, _ := json.Marshal(rts)
		return bridge.CallReply{Seq: seq, Payload: raw}, nil
	}
	return bridge.CallReply{Seq: seq}, nil
}

func (st *stubRuntimesTransport) SnapshotBundle() protocol.SliceBundle {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.bundle
}

func (st *stubRuntimesTransport) SubscribeSlices(func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}

func (st *stubRuntimesTransport) countOp(target string) int {
	st.mu.Lock()
	defer st.mu.Unlock()
	n := 0
	for _, op := range st.ops {
		if op == target {
			n++
		}
	}
	return n
}

func TestRuntimesStampsDriveSelectiveReloadWithoutMutexes(t *testing.T) {
	tr := &stubRuntimesTransport{
		bundle: protocol.SliceBundle{Seq: 1, Ops: protocol.OpsSlice{Seq: 1}},
		runtimes: []protocol.RuntimeInfo{{
			Id: "claude",
			Preset: protocol.RuntimePreset{
				Id:    "claude",
				Label: "Claude Code",
				Look:  protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
			},
			Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{Via: protocol.ViaExecutable, Command: "/usr/bin/claude", Version: new("1.0.0")}),
			Settings:     protocol.RuntimeSettings{Enabled: true},
		}},
	}
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	sh := state.NewApp(b, false)
	pg := New()
	t.Cleanup(func() {
		pg.Close()
		sh.Close()
		b.Close()
	})
	sh.RenderView = func(s *state.App) { pg.Render(s) }
	sh.Navigate(string(state.RouteRuntimes))

	tt := myui.NewTester(sh.View, 1280, 900)
	defer tt.Close()
	tt.Frame()

	initialLists := tr.countOp(protocol.OpRuntimeList.Op())
	if initialLists == 0 {
		t.Fatal("expected initial runtime.list RPC on mount")
	}

	// Unrelated stamp (Settings) must NOT trigger runtime.list.
	var opsSettings protocol.SliceBundle
	opsSettings.Ops.Seq = 2
	opsSettings.Ops.Stamps = protocol.DomainStamps{Settings: 1}
	sh.Bridge.ApplyBundle(protocol.SliceMaskOps, opsSettings)
	sh.BumpSlice(protocol.SliceMaskOps)
	tt.Frame()
	if got := tr.countOp(protocol.OpRuntimeList.Op()); got != initialLists {
		t.Fatalf("unrelated Settings stamp triggered runtime.list: %d -> %d", initialLists, got)
	}

	// External mutation bumps Runtimes stamp -> reloads runtime.list and shows new runtime.
	tr.mu.Lock()
	tr.runtimes = append(tr.runtimes, protocol.RuntimeInfo{
		Id: "codex",
		Preset: protocol.RuntimePreset{
			Id:    "codex",
			Label: "Codex External",
			Look:  protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
		},
		Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{Via: protocol.ViaExecutable, Command: "/usr/bin/codex", Version: new("2.0.0")}),
		Settings:     protocol.RuntimeSettings{Enabled: true},
	})
	tr.mu.Unlock()

	var opsRuntimes protocol.SliceBundle
	opsRuntimes.Ops.Seq = 3
	opsRuntimes.Ops.Stamps = protocol.DomainStamps{Settings: 1, Runtimes: 1}
	sh.Bridge.ApplyBundle(protocol.SliceMaskOps, opsRuntimes)
	sh.BumpSlice(protocol.SliceMaskOps)
	tt.Frame()

	if got := tr.countOp(protocol.OpRuntimeList.Op()); got != initialLists+1 {
		t.Fatalf("expected Runtimes stamp bump to trigger runtime.list (%d -> %d)", initialLists, got)
	}
	if len(pg.Runtimes()) != 2 {
		t.Fatalf("expected 2 runtimes after stamp refresh, got %d", len(pg.Runtimes()))
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("expected 0 untracked reads, got %v", u)
	}
	if se := tt.StaticEffects(); len(se) != 0 {
		t.Fatalf("expected 0 static effects, got %v", se)
	}
}
