package desktop

import (
	"testing"
	"time"

	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestVV013ChannelTimelineSnapshotMemoizesSort(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	wb.Channels.ResetTimelineCache()

	for range 4 {
		_ = wb.Channels.SnapshotTimeline(sh)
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

	_ = st.ResolveMorningDigest(sh, board, sessions)
	_ = st.ResolveRetroReport(sh, board, protocol.RetroWindowDays7)
	callsAfterFirst := len(stub.CallOps())

	// Advancing Farm slice (bumps Bridge.Epoch, NOT board.Seq) must NOT trigger new RPCs.
	stub.mu.Lock()
	stub.bundle.Farm.Seq++
	stub.mu.Unlock()
	if err := sh.Bridge.AttachEmbedded(stub); err != nil {
		t.Fatalf("re-attach embedded: %v", err)
	}
	_ = st.ResolveMorningDigest(sh, sh.Bridge.Board(), sh.Bridge.Sessions())
	_ = st.ResolveRetroReport(sh, sh.Bridge.Board(), protocol.RetroWindowDays7)
	if got := len(stub.CallOps()); got != callsAfterFirst {
		t.Fatalf("expected non-Board slice change not to trigger digest/retro RPCs (%d -> %d)", callsAfterFirst, got)
	}
}

func TestVV023AndVV029RunRPCAsyncAndWorkbenchCloseIsolation(t *testing.T) {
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
	wb1.RunServerAction(sh1, "test-op", 2*time.Second, protocol.EndpointChannelMarkRead.Op(), nil, func(_ bridge.CallReply, err error) {
		if err != nil {
			t.Errorf("unexpected RunServerAction error: %v", err)
		}
		called = true
	})
	if !called || len(stub1.CallOps()) == 0 {
		t.Fatalf("expected RunServerAction to invoke Bridge.Call and callback")
	}

	// Close shuts down cleanly without panicking.
	wb1.Close()
	wb2.Close()
}

func TestVV012StreamPollerPausesOffProjectsRoute(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	st := wb.Projects
	st.WithLock(func() {
		st.StreamPollInterval = 15 * time.Millisecond
	})

	// Navigate away to /settings before starting poller.
	sh.Navigate(string(shell.RouteSettings))
	revBefore := sh.Rev.Get()
	callsBefore := len(stub.CallOps())

	st.EnsureStreamPoller(sh, "sess-bg-1")
	time.Sleep(60 * time.Millisecond)
	wb.Close()

	if sh.Rev.Get() != revBefore {
		t.Fatalf("expected background poller off /projects not to bump Shell.Rev (%d -> %d)", revBefore, sh.Rev.Get())
	}
	if len(stub.CallOps()) != callsBefore {
		t.Fatalf("expected poller paused on /settings to issue 0 RPCs, got %d", len(stub.CallOps())-callsBefore)
	}
}
