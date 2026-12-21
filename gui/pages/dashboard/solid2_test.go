package dashboard

import (
	"context"
	"encoding/json"
	"errors"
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
	mu      sync.Mutex
	bundle  protocol.SliceBundle
	ops     []string
	failOps map[string]error
	gates   map[string]chan struct{}
}

func (st *stubDashboardTransport) blockOp(op string) chan struct{} {
	ch := make(chan struct{})
	st.mu.Lock()
	if st.gates == nil {
		st.gates = make(map[string]chan struct{})
	}
	st.gates[op] = ch
	st.mu.Unlock()
	return ch
}

func (st *stubDashboardTransport) clearGate(op string) {
	st.mu.Lock()
	delete(st.gates, op)
	st.mu.Unlock()
}

func (st *stubDashboardTransport) setFail(op string, err error) {
	st.mu.Lock()
	if st.failOps == nil {
		st.failOps = make(map[string]error)
	}
	if err == nil {
		delete(st.failOps, op)
	} else {
		st.failOps[op] = err
	}
	st.mu.Unlock()
}

func (st *stubDashboardTransport) Call(ctx context.Context, op string, _ json.RawMessage) (bridge.CallReply, error) {
	st.mu.Lock()
	st.ops = append(st.ops, op)
	ch := st.gates[op]
	failErr := st.failOps[op]
	st.mu.Unlock()

	if ch != nil {
		select {
		case <-ch:
		case <-ctx.Done():
			return bridge.CallReply{}, ctx.Err()
		}
	}
	if failErr != nil {
		return bridge.CallReply{}, failErr
	}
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
		raw, _ := json.Marshal(protocol.IssueRetroReport{Window: protocol.RetroWindowDays7, CompletedCount: 3})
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

func waitForDashboardAsync(t *testing.T, tt *myui.Tester, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	tt.Frame()
}

func newDashboardTestHarness(t *testing.T) (*Page, *state.App, *stubDashboardTransport) {
	t.Helper()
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
	t.Cleanup(func() {
		pg.Close()
		s.Close()
		b.Close()
	})
	return pg, s, stub
}

func TestDashboardSolid2StampsAndForStoreRuns(t *testing.T) {
	pg, s, stub := newDashboardTestHarness(t)

	tt := myui.NewTester(func() { pg.Render(s) }, 1280, 900)
	defer tt.Close()
	waitForDashboardAsync(t, tt, func() bool {
		_, ok := tt.Find("dashboard-morning-digest-body")
		return ok && countOp(stub.callOps(), protocol.OpIssueDigestGet.Op()) > 0
	})

	initialDigestCalls := countOp(stub.callOps(), protocol.OpIssueDigestGet.Op())
	if initialDigestCalls == 0 {
		t.Fatalf("expected initial OpIssueDigestGet call, got %v", stub.callOps())
	}

	// Bump DomainStamps.Issues -> wakes digest myui.NewAsync and re-fetches via typed OpIssueDigestGet.
	var opsBundle protocol.SliceBundle
	opsBundle.Ops.Seq = 2
	opsBundle.Ops.Stamps = protocol.DomainStamps{Issues: 1}
	s.Bridge.ApplyBundle(protocol.SliceMaskOps, opsBundle)
	s.BumpSlice(protocol.SliceMaskOps)
	waitForDashboardAsync(t, tt, func() bool {
		return countOp(stub.callOps(), protocol.OpIssueDigestGet.Op()) > initialDigestCalls
	})

	if got := countOp(stub.callOps(), protocol.OpIssueDigestGet.Op()); got <= initialDigestCalls {
		t.Fatalf("expected Issues stamp bump to reload digest (%d -> %d)", initialDigestCalls, got)
	}

	// Switch to Retro tab -> invokes typed OpIssueRetroGet via myui.NewAsync.
	pg.SetTab("retro")
	s.Bump()
	waitForDashboardAsync(t, tt, func() bool {
		_, ok := tt.Find("dashboard-retro-body")
		return ok && slices.Contains(stub.callOps(), protocol.OpIssueRetroGet.Op())
	})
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

func TestDashboardNativeAsyncLoadingErroredRetryAndPending(t *testing.T) {
	cases := []struct {
		name       string
		tab        string
		op         string
		loadingLbl string
		errorLbl   string
		retryLbl   string
		pendingLbl string
		bodyLbl    string
	}{
		{
			name:       "digest",
			tab:        "overview",
			op:         protocol.OpIssueDigestGet.Op(),
			loadingLbl: "dashboard-async-loading-digest",
			errorLbl:   "dashboard-async-error-digest",
			retryLbl:   "dashboard-async-retry-digest",
			pendingLbl: "dashboard-async-pending-digest",
			bodyLbl:    "dashboard-morning-digest-body",
		},
		{
			name:       "retro",
			tab:        "retro",
			op:         protocol.OpIssueRetroGet.Op(),
			loadingLbl: "dashboard-async-loading-retro",
			errorLbl:   "dashboard-async-error-retro",
			retryLbl:   "dashboard-async-retry-retro",
			pendingLbl: "dashboard-async-pending-retro",
			bodyLbl:    "dashboard-retro-body",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pg, s, stub := newDashboardTestHarness(t)
			pg.SetTab(tc.tab)
			gate1 := stub.blockOp(tc.op)
			stub.setFail(tc.op, errors.New("dashboard rpc unavailable"))

			tt := myui.NewTester(func() { pg.Render(s) }, 1280, 900)
			defer tt.Close()
			tt.Frame()

			// 1. Initial load displays myui.Loading fallback while fetch is blocked.
			if _, ok := tt.Find(tc.loadingLbl); !ok {
				t.Fatalf("expected loading fallback %q while %s is in flight", tc.loadingLbl, tc.op)
			}

			// 2. Release gate with failure -> myui.Errored shows error card + Retry button.
			close(gate1)
			waitForDashboardAsync(t, tt, func() bool {
				_, ok := tt.Find(tc.errorLbl)
				return ok
			})
			if _, ok := tt.Find(tc.errorLbl); !ok {
				t.Fatalf("expected error boundary %q after failed fetch", tc.errorLbl)
			}

			// 3. Clear error & click Retry -> reset() refetches and renders resolved body.
			stub.setFail(tc.op, nil)
			stub.clearGate(tc.op)
			if err := tt.Click(tc.retryLbl); err != nil {
				t.Fatalf("click retry %q: %v", tc.retryLbl, err)
			}
			waitForDashboardAsync(t, tt, func() bool {
				_, ok := tt.Find(tc.bodyLbl)
				return ok
			})
			if _, ok := tt.Find(tc.bodyLbl); !ok {
				_, errStill := tt.Find(tc.errorLbl)
				_, loadStill := tt.Find(tc.loadingLbl)
				t.Fatalf("expected resolved body %q after retry (errStill=%v loadStill=%v ops=%v texts=%v)", tc.bodyLbl, errStill, loadStill, stub.callOps(), tt.Texts())
			}

			// 4. Issues stamp bump with blocked fetch -> keeps body visible AND displays myui.IsPending pill.
			gate2 := stub.blockOp(tc.op)
			var opsBundle protocol.SliceBundle
			opsBundle.Ops.Seq = 2
			opsBundle.Ops.Stamps = protocol.DomainStamps{Issues: 1}
			s.Bridge.ApplyBundle(protocol.SliceMaskOps, opsBundle)
			s.BumpSlice(protocol.SliceMaskOps)
			waitForDashboardAsync(t, tt, func() bool {
				_, ok := tt.Find(tc.pendingLbl)
				return ok
			})
			if _, ok := tt.Find(tc.pendingLbl); !ok {
				t.Fatalf("expected pending pill %q during stamp refresh", tc.pendingLbl)
			}
			if _, ok := tt.Find(tc.bodyLbl); !ok {
				t.Fatalf("expected resolved body %q to stay visible while pending", tc.bodyLbl)
			}

			close(gate2)
			waitForDashboardAsync(t, tt, func() bool {
				_, pending := tt.Find(tc.pendingLbl)
				return !pending
			})

			if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 || len(tt.StoreWrites()) != 0 || len(tt.OwnedWrites()) != 0 {
				t.Fatalf("reactive issues: untracked=%v static=%v storeWrites=%v ownedWrites=%v",
					tt.Untracked(), tt.StaticEffects(), tt.StoreWrites(), tt.OwnedWrites())
			}
		})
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
