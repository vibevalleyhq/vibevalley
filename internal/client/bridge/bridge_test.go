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

func TestEmbeddedBridgeZeroCopySliceUpdates(t *testing.T) {
	var wakes atomic.Int32
	b := bridge.NewBridge(func(protocol.SliceMask) { wakes.Add(1) })
	defer b.Close()

	inproc := &fakeInProc{
		bundle: protocol.SliceBundle{
			Board: protocol.BoardSlice{Seq: 10},
		},
		reply: bridge.CallReply{Seq: 12, Payload: json.RawMessage(`{"ok":true,"version":"1.0"}`)},
	}
	if err := b.AttachEmbedded(inproc); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	if b.Mode() != bridge.ModeEmbedded || b.Board().Seq != 10 {
		t.Fatalf("unexpected mode/seq: %v / %d", b.Mode(), b.Board().Seq)
	}

	health, err := b.Call(context.Background(), protocol.OpServerHealthGet, protocol.NoInput{})
	if err != nil || !health.Ok || health.Version != "1.0" {
		t.Fatalf("Bridge.Call failed: health=%+v err=%v", health, err)
	}

	inproc.cb(protocol.SliceMaskBoard, protocol.SliceBundle{Board: protocol.BoardSlice{Seq: 12}})
	if b.Board().Seq != 12 {
		t.Fatalf("expected board slice seq 12, got %d", b.Board().Seq)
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
		if r.URL.Path == "/api/v1/live" {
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
