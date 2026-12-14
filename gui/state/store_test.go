package state_test

import (
	"testing"

	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestClientStoreTracksSixSliceSignalsAndPairURL(t *testing.T) {
	srvURL, code, err := bridge.ParsePairURL("vibevalley://pair?url=http%3A%2F%2F127.0.0.1%3A7533&code=ab23cd")
	if err != nil {
		t.Fatalf("ParsePairURL failed: %v", err)
	}
	if srvURL != "http://127.0.0.1:7533" || code != "AB23CD" {
		t.Fatalf("unexpected ParsePairURL got (%q, %q)", srvURL, code)
	}

	var posted int
	st := state.NewStore(false, func(fn func()) {
		posted++
		fn()
	})
	defer st.Close()

	var bundle protocol.SliceBundle
	bundle.Board.Seq = 11
	bundle.Inbox.Seq = 7
	bundle.Inbox.Items = make([]protocol.InboxItem, 2)
	st.Bridge.ApplyBundle(protocol.SliceMaskBoard|protocol.SliceMaskInbox, bundle)

	if posted == 0 {
		t.Fatal("expected postUI callback on slice wake")
	}
	if got := st.BoardSeq.Peek(); got != 11 {
		t.Fatalf("BoardSeq = %d, want 11", got)
	}
	if got := st.UnreadInboxCount(); got != 2 {
		t.Fatalf("UnreadInboxCount = %d, want 2", got)
	}
}

func TestAsyncStatusFiniteTransitions(t *testing.T) {
	var s state.AsyncStatus
	if !s.CanAutoFetch() || s.Busy() {
		t.Fatalf("expected initial AsyncIdle to allow auto-fetch")
	}
	if !s.BeginLoad() || s.CanAutoFetch() || !s.Busy() || s.Phase != state.AsyncLoading {
		t.Fatalf("expected BeginLoad to enter AsyncLoading, got %+v", s)
	}
	if s.BeginLoad() {
		t.Fatalf("duplicate BeginLoad while busy must return false")
	}
	s.Fail("connection refused")
	if s.Busy() || s.Phase != state.AsyncFailed || s.Err != "connection refused" {
		t.Fatalf("expected AsyncFailed with error, got %+v", s)
	}
	if !s.BeginLoad() {
		t.Fatalf("expected retry BeginLoad after failure to succeed")
	}
	s.Succeed("Synced")
	if !s.Loaded || s.Busy() || s.Phase != state.AsyncReady || s.Err != "" || s.Notice != "Synced" {
		t.Fatalf("expected AsyncReady with cleared Err, got %+v", s)
	}
	if !s.BeginLoad() || s.Phase != state.AsyncRefreshing {
		t.Fatalf("expected reload after Loaded to enter AsyncRefreshing, got %+v", s)
	}
	s.Fail("timeout")
	if s.Notice != "" || s.Err != "timeout" {
		t.Fatalf("expected Fail to clear stale Notice, got %+v", s)
	}
}

func TestStoreSliceSignalMatrixAdvanceVsSyncSemantics(t *testing.T) {
	// Caller-owned Bridge: Store must NOT hijack OnWakeSlice callback.
	extBridge := bridge.NewBridge(nil)
	defer extBridge.Close()
	var externalWakes int
	extBridge.SetOnWakeSlice(func(protocol.SliceMask) { externalWakes++ })

	var seed protocol.SliceBundle
	seed.Board.Seq = 10
	seed.Sessions.Seq = 20
	seed.Collab.Seq = 30
	seed.Inbox.Seq = 40
	seed.Ops.Seq = 50
	seed.Farm.Seq = 60
	extBridge.ApplyBundle(protocol.SliceMaskEmpty, seed)
	if externalWakes != 1 {
		t.Fatalf("expected external wake before NewStoreWithBridge, got %d", externalWakes)
	}

	st := state.NewStoreWithBridge(extBridge, false, nil)
	snap := func() [6]int64 {
		return [6]int64{
			st.BoardSeq.Peek(),
			st.SessionSeq.Peek(),
			st.CollabSeq.Peek(),
			st.InboxSeq.Peek(),
			st.OpsSeq.Peek(),
			st.FarmSeq.Peek(),
		}
	}
	if got := snap(); got != [6]int64{10, 20, 30, 40, 50, 60} {
		t.Fatalf("initial signal snapshot = %v, want [10 20 30 40 50 60]", got)
	}

	// Verify caller-owned wake hook remains intact after NewStoreWithBridge.
	extBridge.ApplyBundle(protocol.SliceMaskBoard, seed)
	if externalWakes != 2 {
		t.Fatalf("NewStoreWithBridge overwrote caller-owned Bridge wake hook: externalWakes=%d", externalWakes)
	}

	// 1. Empty mask on AdvanceSlice is a strict no-op.
	st.AdvanceSlice(protocol.SliceMaskEmpty)
	if got := snap(); got != [6]int64{10, 20, 30, 40, 50, 60} {
		t.Fatalf("AdvanceSlice(Empty) mutated signals: %v", got)
	}

	// 2. Each of the 6 single masks advances ONLY its signal by +1 when server Seq is unchanged (same Seq).
	singleMasks := []struct {
		mask protocol.SliceMask
		idx  int
	}{
		{protocol.SliceMaskBoard, 0},
		{protocol.SliceMaskSessions, 1},
		{protocol.SliceMaskCollab, 2},
		{protocol.SliceMaskInbox, 3},
		{protocol.SliceMaskOps, 4},
		{protocol.SliceMaskFarm, 5},
	}
	want := [6]int64{10, 20, 30, 40, 50, 60}
	for _, sm := range singleMasks {
		st.AdvanceSlice(sm.mask)
		want[sm.idx]++
		if got := snap(); got != want {
			t.Fatalf("AdvanceSlice(%v) = %v, want %v", sm.mask, got, want)
		}
	}

	// 3. Combined mask jumps to server Seq when server Seq > cur+1, and increments +1 when server Seq <= cur.
	seed.Board.Seq = 25 // > cur+1 (12) -> jumps to 25
	seed.Ops.Seq = 50   // <= cur (51) -> advances monotonically to 52
	extBridge.ApplyBundle(protocol.SliceMaskBoard|protocol.SliceMaskOps, seed)
	st.AdvanceSlice(protocol.SliceMaskBoard | protocol.SliceMaskOps)
	want[0] = 25
	want[4] = 52
	if got := snap(); got != want {
		t.Fatalf("AdvanceSlice(Board|Ops) = %v, want %v", got, want)
	}

	// 4. SyncSignalsFromBridge aligns targeted slice directly to server Seq (even on rollback/same Seq).
	st.SyncSignalsFromBridge(protocol.SliceMaskOps)
	want[4] = 50
	if got := snap(); got != want {
		t.Fatalf("SyncSignalsFromBridge(Ops rollback) = %v, want %v", got, want)
	}

	// 5. Reconnect / full reset with SliceMaskEmpty aligns ALL 6 slice signals and connection status.
	var reconnected protocol.SliceBundle
	reconnected.Board.Seq = 1
	reconnected.Sessions.Seq = 2
	reconnected.Collab.Seq = 3
	reconnected.Inbox.Seq = 4
	reconnected.Ops.Seq = 5
	reconnected.Farm.Seq = 6
	extBridge.ApplyBundle(protocol.SliceMaskEmpty, reconnected)
	st.SyncSignalsFromBridge(protocol.SliceMaskEmpty)
	if got := snap(); got != [6]int64{1, 2, 3, 4, 5, 6} {
		t.Fatalf("SyncSignalsFromBridge(Empty reconnect) = %v, want [1 2 3 4 5 6]", got)
	}
}

func TestAsyncJobGenerationGuardRejectsStaleAndCancelledRuns(t *testing.T) {
	var job state.AsyncJob
	if job.Running() {
		t.Fatalf("expected zero AsyncJob idle, got %+v", job)
	}
	gen1 := job.Begin("gif")
	if !job.Running() || job.Kind != "gif" || gen1 != 1 {
		t.Fatalf("expected gen 1 running gif, got %+v", job)
	}
	if !job.Advance(gen1, 1.5) || job.Progress != 1 {
		t.Fatalf("expected clamped progress=1, got %+v", job)
	}
	gen2 := job.Begin("mp4")
	if gen2 != 2 || job.Kind != "mp4" || job.Progress != 0 {
		t.Fatalf("expected gen 2 mp4 reset progress, got %+v", job)
	}
	if job.Advance(gen1, 0.5) || job.Succeed(gen1, "stale", 10, "stale") || job.Fail(gen1, "stale") {
		t.Fatalf("expected stale gen1 callbacks rejected, got %+v", job)
	}
	if !job.Succeed(gen2, "abc123", 4096, "exported mp4") {
		t.Fatalf("expected active gen2 Succeed, got %+v", job)
	}
	if job.Running() || job.Phase != state.AsyncReady || job.Digest != "abc123" || job.Bytes != 4096 {
		t.Fatalf("unexpected settled job: %+v", job)
	}
	gen3 := job.Begin("png")
	job.Cancel()
	if job.Running() || job.Phase != state.AsyncIdle || job.Succeed(gen3, "late", 12, "late") {
		t.Fatalf("expected cancelled gen3 rejected and idle, got %+v", job)
	}
}
