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
