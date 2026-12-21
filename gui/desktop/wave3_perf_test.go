package desktop

import (
	"context"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestVV013ChannelTimelineSnapshotMemoizesSort(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	wb.Channels.ResetTimelineCache()

	for range 4 {
		_ = wb.Channels.SnapshotTimeline(sh.App)
	}
	sorts := wb.Channels.TimelineSortCount()
	if sorts != 1 {
		t.Fatalf("expected 4 snapshotChannelTimeline calls at same collab.Seq to sort once, got %d", sorts)
	}
}

func TestVV021DashboardDigestAndRetroCacheOnBoardSeq(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	st := wb.Dashboard
	board := sh.Bridge.Board()
	sessions := sh.Bridge.Sessions()

	_ = st.ResolveMorningDigest(sh.App, board, sessions)
	_ = st.ResolveRetroReport(sh.App, board, protocol.RetroWindowDays7)
	callsAfterFirst := len(stub.CallOps())

	// Advancing Farm slice (bumps Bridge.Epoch, NOT board.Seq) must NOT trigger new RPCs.
	stub.mu.Lock()
	stub.bundle.Farm.Seq++
	stub.mu.Unlock()
	if err := sh.Bridge.AttachEmbedded(stub); err != nil {
		t.Fatalf("re-attach embedded: %v", err)
	}
	_ = st.ResolveMorningDigest(sh.App, sh.Bridge.Board(), sh.Bridge.Sessions())
	_ = st.ResolveRetroReport(sh.App, sh.Bridge.Board(), protocol.RetroWindowDays7)
	if got := len(stub.CallOps()); got != callsAfterFirst {
		t.Fatalf("expected non-Board slice change not to trigger digest/retro RPCs (%d -> %d)", callsAfterFirst, got)
	}
}

func TestVV023AndVV029RunAsyncAndWorkbenchCloseIsolation(t *testing.T) {
	wb1, sh1, stub1 := newSeededWorkbench(t)
	wb2, _, _ := newSeededWorkbench(t)

	// Per-Workbench view states are completely disjoint (no global map[*Workbench]).
	if wb1.Projects == wb2.Projects {
		t.Fatalf("expected distinct Projects page per Workbench")
	}
	if wb1.Channels == wb2.Channels {
		t.Fatalf("expected distinct Channels page per Workbench")
	}

	called := false
	sh1.RunAsync("test-op", func(parentCtx context.Context) {
		ctx, cancel := context.WithTimeout(parentCtx, 2*time.Second)
		err := sh1.Bridge.CallVoid(ctx, protocol.OpChannelMarkRead, protocol.ChannelMarkReadInput{})
		cancel()
		sh1.UpdateOnMain(func() {
			if err != nil {
				t.Errorf("unexpected typed Bridge.CallVoid error: %v", err)
			}
			called = true
		})
	})
	if !called || len(stub1.CallOps()) == 0 {
		t.Fatalf("expected RunAsync to invoke typed Bridge.CallVoid and callback")
	}

	// Close shuts down cleanly without panicking.
	wb1.Close()
	wb2.Close()
}

func TestVV012StreamPollerPausesOffProjectsRoute(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	st := wb.Projects
	st.StreamPollInterval = 15 * time.Millisecond

	// Navigate away to /settings before starting poller.
	sh.Navigate(string(state.RouteSettings))
	revBefore := sh.Store.Rev.Get()
	callsBefore := len(stub.CallOps())

	st.EnsureStreamPoller(sh.App, "sess-bg-1")
	time.Sleep(60 * time.Millisecond)
	wb.Close()

	if sh.Store.Rev.Get() != revBefore {
		t.Fatalf("expected background poller off /projects not to bump Shell.Rev (%d -> %d)", revBefore, sh.Store.Rev.Get())
	}
	if len(stub.CallOps()) != callsBefore {
		t.Fatalf("expected poller paused on /settings to issue 0 RPCs, got %d", len(stub.CallOps())-callsBefore)
	}
}
