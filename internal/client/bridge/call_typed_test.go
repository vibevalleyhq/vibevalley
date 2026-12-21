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

type directFakeInProc struct {
	bundle        protocol.SliceBundle
	directCalls   atomic.Int32
	jsonCalls     atomic.Int32
	lastDirectOp  string
	lastDirectReq any
	handleDirect  bool
	directResp    any
	jsonReply     bridge.CallReply
}

func (f *directFakeInProc) Call(_ context.Context, _ string, _ json.RawMessage) (bridge.CallReply, error) {
	f.jsonCalls.Add(1)
	return f.jsonReply, nil
}

func (f *directFakeInProc) CallDirect(_ context.Context, op string, req any) (any, int64, bool, error) {
	f.directCalls.Add(1)
	f.lastDirectOp = op
	f.lastDirectReq = req
	if !f.handleDirect {
		return nil, 0, false, nil
	}
	return f.directResp, 42, true, nil
}

func (f *directFakeInProc) SnapshotBundle() protocol.SliceBundle { return f.bundle }
func (f *directFakeInProc) SubscribeSlices(func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}

func TestBridgeGenericCallZeroJSONDirectPathAndFallback(t *testing.T) {
	ctx := context.Background()
	b := bridge.NewBridge(nil)
	defer b.Close()

	inproc := &directFakeInProc{
		handleDirect: true,
		directResp:   []protocol.Agent{{Id: "ag-1", Name: "Vivian"}},
	}
	if err := b.AttachEmbedded(inproc); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}

	// 1. Direct zero-JSON fast path with NoInput -> req passed as nil, zero JSON calls.
	agents, err := b.Call(ctx, protocol.OpAgentList, protocol.NoInput{})
	if err != nil {
		t.Fatalf("Bridge.Call(OpAgentList): %v", err)
	}
	if len(agents) != 1 || agents[0].Id != "ag-1" {
		t.Fatalf("unexpected agents: %+v", agents)
	}
	if inproc.directCalls.Load() != 1 || inproc.jsonCalls.Load() != 0 {
		t.Fatalf("expected direct=1 json=0, got direct=%d json=%d", inproc.directCalls.Load(), inproc.jsonCalls.Load())
	}
	if inproc.lastDirectOp != "agent.list" || inproc.lastDirectReq != nil {
		t.Fatalf("expected op=agent.list req=nil, got op=%q req=%#v", inproc.lastDirectOp, inproc.lastDirectReq)
	}

	// 2. Direct path with typed input struct.
	inproc.directResp = protocol.Issue{Id: "iss-9", Title: "Fast Path"}
	iss, err := b.Call(ctx, protocol.OpIssueGet, protocol.IssueGetInput{Id: "iss-9"})
	if err != nil {
		t.Fatalf("Bridge.Call(OpIssueGet): %v", err)
	}
	if iss.Id != "iss-9" || iss.Title != "Fast Path" || inproc.jsonCalls.Load() != 0 {
		t.Fatalf("unexpected direct issue=%+v jsonCalls=%d", iss, inproc.jsonCalls.Load())
	}

	// 3. Fallback to CallRaw + JSON decode when CallDirect returns handled=false.
	inproc.handleDirect = false
	inproc.jsonReply = bridge.CallReply{Seq: 50, Payload: json.RawMessage(`{"ok":true,"version":"3.0.0"}`)}
	health, err := b.Call(ctx, protocol.OpServerHealthGet, protocol.NoInput{})
	if err != nil {
		t.Fatalf("Bridge.Call(OpServerHealthGet): %v", err)
	}
	if !health.Ok || health.Version != "3.0.0" || inproc.jsonCalls.Load() != 1 {
		t.Fatalf("unexpected fallback health=%+v jsonCalls=%d", health, inproc.jsonCalls.Load())
	}

	// 4. CallVoid over fallback with null payload.
	inproc.jsonReply = bridge.CallReply{Seq: 51, Payload: json.RawMessage(`null`)}
	if err := b.CallVoid(ctx, protocol.OpAgentDelete, protocol.AgentDeleteInput{Id: "ag-1"}); err != nil {
		t.Fatalf("Bridge.CallVoid(OpAgentDelete): %v", err)
	}
}

func TestBridgeGenericCallRemoteHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v1/slice/") {
			_, _ = w.Write([]byte(`{"seq":1}`))
			return
		}
		if r.URL.Path == "/api/v1/events" {
			w.Header().Set("Content-Type", "text/event-stream")
			return
		}
		if r.URL.Path == "/api/v1/server/health/get" {
			_, _ = w.Write([]byte(`{"seq":9,"data":{"ok":true,"version":"remote-v3"}}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	b := bridge.NewBridge(nil)
	defer b.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := b.AttachRemote(ctx, srv.URL, "tok"); err != nil {
		t.Fatalf("AttachRemote: %v", err)
	}
	health, err := b.Call(ctx, protocol.OpServerHealthGet, protocol.NoInput{})
	if err != nil {
		t.Fatalf("remote Bridge.Call: %v", err)
	}
	if !health.Ok || health.Version != "remote-v3" {
		t.Fatalf("unexpected remote health: %+v", health)
	}
}
