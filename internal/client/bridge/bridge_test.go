package bridge_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type fakeInProc struct {
	bundle protocol.SliceBundle
	cb     func(protocol.SliceMask, protocol.SliceBundle)
	reply  bridge.CallReply
}

func (f *fakeInProc) Call(_ context.Context, _ string, _ json.RawMessage) (bridge.CallReply, error) {
	return f.reply, nil
}
func (f *fakeInProc) SnapshotBundle() protocol.SliceBundle { return f.bundle }
func (f *fakeInProc) SubscribeSlices(onUpdate func(protocol.SliceMask, protocol.SliceBundle)) func() {
	f.cb = onUpdate
	return func() { f.cb = nil }
}

func TestEmbeddedBridgeZeroCopyAndOptimisticSettlement(t *testing.T) {
	var wakes atomic.Int32
	b := bridge.NewBridge(func(protocol.SliceMask) { wakes.Add(1) })
	defer b.Close()

	inproc := &fakeInProc{
		bundle: protocol.SliceBundle{
			Board: protocol.BoardSlice{Seq: 10},
		},
		reply: bridge.CallReply{Seq: 12, Payload: json.RawMessage(`{"ok":true}`)},
	}
	if err := b.AttachEmbedded(inproc); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	if b.Mode() != bridge.ModeEmbedded || b.Board().Seq != 10 {
		t.Fatalf("unexpected mode/seq: %v / %d", b.Mode(), b.Board().Seq)
	}

	// Optimistic write gets reply.Seq=12 while board slice is still at 10 -> stays pending!
	if _, err := b.CallOptimistic(context.Background(), protocol.SliceKindBoard, "req-1", "Move issue", "issue/update", nil); err != nil {
		t.Fatalf("CallOptimistic: %v", err)
	}
	if !b.Optimistic().HasPending("req-1") {
		t.Fatalf("expected optimistic intent req-1 to stay pending until slice.Seq >= 12")
	}

	// Slice advances to 11 -> still pending.
	inproc.cb(protocol.SliceMaskBoard, protocol.SliceBundle{Board: protocol.BoardSlice{Seq: 11}})
	if !b.Optimistic().HasPending("req-1") {
		t.Fatalf("expected req-1 still pending at seq 11")
	}

	// Slice reaches 12 -> settled!
	inproc.cb(protocol.SliceMaskBoard, protocol.SliceBundle{Board: protocol.BoardSlice{Seq: 12}})
	if b.Optimistic().HasPending("req-1") {
		t.Fatalf("expected req-1 settled once board slice reached seq 12")
	}
	if wakes.Load() == 0 {
		t.Fatalf("expected UI wake notifications")
	}
}

func TestRemoteBridgeHTTPAndSSELastEventID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret-tok" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/v1/slice/") {
			_, _ = w.Write([]byte(`{"seq":5}`))
			return
		}
		if r.URL.Path == "/api/v1/events" {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("id: 7\nevent: slice:board\ndata: {\"seq\":7}\n\n"))
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
			return
		}
		if r.URL.Path == "/api/v1/health" {
			_, _ = w.Write([]byte(`{"seq":8,"data":{"ok":true}}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	b := bridge.NewBridge(nil)
	defer b.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := b.AttachRemote(ctx, srv.URL, "secret-tok"); err != nil {
		t.Fatalf("AttachRemote: %v", err)
	}
	if b.Mode() != bridge.ModeRemote {
		t.Fatalf("expected ModeRemote")
	}
	reply, err := b.CallRaw(ctx, "health", nil)
	if err != nil || reply.Seq != 8 {
		t.Fatalf("remote Call failed: reply=%+v err=%v", reply, err)
	}

	// Wait briefly for SSE frame seq=7 to land.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && b.Board().Seq < 7 {
		time.Sleep(10 * time.Millisecond)
	}
	if b.Board().Seq != 7 {
		t.Fatalf("expected SSE board slice seq=7, got %d", b.Board().Seq)
	}
}
