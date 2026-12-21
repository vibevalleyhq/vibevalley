package dashboard

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type stubDashboardTransport struct {
	mu     sync.Mutex
	bundle protocol.SliceBundle
	ops    []string
}

func (st *stubDashboardTransport) Call(_ context.Context, op string, _ json.RawMessage) (bridge.CallReply, error) {
	st.mu.Lock()
	st.ops = append(st.ops, op)
	st.mu.Unlock()
	switch op {
	case protocol.OpIssueDigestGet.Op():
		raw, _ := json.Marshal(protocol.MorningDigest{
			GeneratedAt: time.Now().UnixMilli(),
			RepoHealth: []protocol.RepoHealth{
				{Repo: "vibevalley", Status: protocol.RepoHealthStatusOnTrack},
			},
			Triage: []protocol.BacklogTriageSuggestion{
				{
					Id:          "tri-1",
					IssueId:     "iss-1",
					IssueNumber: 101,
					IssueTitle:  "Polish dashboard",
					Summary:     "Move to Todo",
					Reason:      "Ready",
					Source:      protocol.ActorKindUser,
				},
			},
		})
		return bridge.CallReply{Seq: 1, Payload: raw}, nil
	case protocol.OpIssueRetroGet.Op():
		raw, _ := json.Marshal(protocol.IssueRetroReport{CompletedCount: 3})
		return bridge.CallReply{Seq: 1, Payload: raw}, nil
	case protocol.OpIssueTriageConfirm.Op():
		raw, _ := json.Marshal(protocol.AppliedIssue{Seq: 2})
		return bridge.CallReply{Seq: 2, Payload: raw}, nil
	}
	return bridge.CallReply{Seq: 1}, nil
}

func (st *stubDashboardTransport) SnapshotBundle() protocol.SliceBundle {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.bundle
}

func (st *stubDashboardTransport) SubscribeSlices(func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}

func (st *stubDashboardTransport) callOps() []string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return slices.Clone(st.ops)
}

func TestDashboardSolid2StampsAndForStoreRuns(t *testing.T) {
	now := time.Now().UnixMilli()
	stub := &stubDashboardTransport{
		bundle: protocol.SliceBundle{
			Seq: 1,
			Board: protocol.BoardSlice{
				Seq:    1,
				Issues: []protocol.Issue{protocol.NewIssue("iss-1", 101, "Polish dashboard", now)},
			},
			Sessions: protocol.SessionsSlice{
				Seq: 1,
				Sessions: []protocol.SessionView{
					{
						Id:      "sess-1",
						Name:    "Codex",
						Runtime: "codex",
						Runs:    2,
						Phase:   protocol.PhaseView{Tag: protocol.PhaseKindWorking},
					},
				},
			},
		},
	}

	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(stub); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	s := state.NewApp(b, false)
	pg := New()
	defer func() {
		pg.Close()
		s.Close()
		b.Close()
	}()

	tt := myui.NewTester(func() { pg.Render(s) }, 1280, 900)
	defer tt.Close()
	tt.Frame()

	initialDigestCalls := countOp(stub.callOps(), protocol.OpIssueDigestGet.Op())
	if initialDigestCalls == 0 {
		t.Fatalf("expected initial OpIssueDigestGet call, got %v", stub.callOps())
	}

	// Bump DomainStamps.Issues -> invalidates digest cache and re-fetches via typed OpIssueDigestGet.
	var opsBundle protocol.SliceBundle
	opsBundle.Ops.Seq = 2
	opsBundle.Ops.Stamps = protocol.DomainStamps{Issues: 1}
	s.Bridge.ApplyBundle(protocol.SliceMaskOps, opsBundle)
	s.BumpSlice(protocol.SliceMaskOps)
	tt.Frame()

	if got := countOp(stub.callOps(), protocol.OpIssueDigestGet.Op()); got <= initialDigestCalls {
		t.Fatalf("expected Issues stamp bump to reload digest (%d -> %d)", initialDigestCalls, got)
	}

	// Switch to Retro tab -> invokes typed OpIssueRetroGet.
	pg.SetTab("retro")
	s.Bump()
	tt.Frame()
	if !slices.Contains(stub.callOps(), protocol.OpIssueRetroGet.Op()) {
		t.Fatalf("expected %s in %v", protocol.OpIssueRetroGet.Op(), stub.callOps())
	}

	// Switch to Runs tab -> renders via myui.ForStore and updates on Sessions slice change.
	pg.SetTab("runs")
	s.Bump()
	tt.Frame()
	if _, ok := tt.Find("Run Row sess-1"); !ok {
		t.Fatal("expected Run Row sess-1 in Runs view")
	}

	nextSess := stub.SnapshotBundle()
	nextSess.Seq = 3
	nextSess.Sessions.Seq = 3
	nextSess.Sessions.Sessions = append(nextSess.Sessions.Sessions, protocol.SessionView{
		Id:      "sess-2",
		Name:    "Claude",
		Runtime: "claude",
		Runs:    1,
		Phase:   protocol.PhaseView{Tag: protocol.PhaseKindResting},
	})
	s.Bridge.ApplyBundle(protocol.SliceMaskSessions, nextSess)
	s.BumpSlice(protocol.SliceMaskSessions)
	tt.Frame()
	if _, ok := tt.Find("Run Row sess-2"); !ok {
		t.Fatal("expected Run Row sess-2 after Sessions store reconciliation")
	}

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 || len(tt.StoreWrites()) != 0 {
		t.Fatalf("reactive issues: untracked=%v static=%v storeWrites=%v", tt.Untracked(), tt.StaticEffects(), tt.StoreWrites())
	}
}

func countOp(ops []string, target string) int {
	n := 0
	for _, op := range ops {
		if op == target {
			n++
		}
	}
	return n
}
