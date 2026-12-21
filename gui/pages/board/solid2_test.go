package board

import (
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func waitForBoardAsync(t *testing.T, tt *myui.Tester, cond func() bool) {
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

func TestBoardStampsDriveRepoReloadWithoutCatalog(t *testing.T) {
	pg, s, tr := newTestBoardHarness(t)
	defer pg.Close()

	var repoCalls atomic.Int32
	var triageCalls atomic.Int32
	tr.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.OpRepoList.Op():
			repoCalls.Add(1)
			raw, _ := json.Marshal([]protocol.RepoSummary{
				{Name: "vibevalley", Path: "/tmp/vibevalley"},
				{Name: "docs", Path: "/tmp/docs"},
			})
			return bridge.CallReply{Payload: raw}, nil
		case protocol.OpIssueTriageList.Op():
			triageCalls.Add(1)
			raw, _ := json.Marshal([]protocol.BacklogTriageSuggestion{
				{Id: "tri-1", IssueId: "iss-1", IssueNumber: 101, IssueTitle: "Implement native Kanban", Summary: "Ready for todo"},
			})
			return bridge.CallReply{Payload: raw}, nil
		}
		return bridge.CallReply{}, nil
	}

	tt := myui.NewTester(func() { pg.Render(s) }, 1400, 900)
	defer tt.Close()
	tt.Frame()

	// Bump DomainStamps.Repos via OpsSlice -> triggers typed OpRepoList via myui.NewAsync.
	var bundle protocol.SliceBundle
	bundle.Ops.Seq = 2
	bundle.Ops.Stamps = protocol.DomainStamps{Repos: 1}
	s.Bridge.ApplyBundle(protocol.SliceMaskOps, bundle)
	s.BumpSlice(protocol.SliceMaskOps)
	waitForBoardAsync(t, tt, func() bool {
		return repoCalls.Load() == 1 && len(ensureBoardParity(pg.ensureExtra()).repos) == 2
	})

	if got := repoCalls.Load(); got != 1 {
		t.Fatalf("expected Repos stamp bump to invoke repo.list once, got %d", got)
	}
	if got := triageCalls.Load(); got != 0 {
		t.Fatalf("Repos stamp bump should not reload triage, got %d", got)
	}
	repos := ensureBoardParity(pg.ensureExtra()).repos
	if len(repos) != 2 || repos[0].Name != "vibevalley" || repos[1].Name != "docs" {
		t.Fatalf("unexpected loaded repos: %+v", repos)
	}

	// Bump DomainStamps.Issues via OpsSlice -> triggers typed OpIssueTriageList via myui.NewAsync.
	bundle.Ops.Seq = 3
	bundle.Ops.Stamps = protocol.DomainStamps{Repos: 1, Issues: 1}
	s.Bridge.ApplyBundle(protocol.SliceMaskOps, bundle)
	s.BumpSlice(protocol.SliceMaskOps)
	waitForBoardAsync(t, tt, func() bool {
		return triageCalls.Load() == 1 && len(pg.ensureExtra().triageItems) == 1
	})
	if got := triageCalls.Load(); got != 1 {
		t.Fatalf("expected Issues stamp bump to invoke issue.triage.list once, got %d", got)
	}

	// Unrelated Settings stamp bump must not trigger repo.list or issue.triage.list.
	bundle.Ops.Seq = 4
	bundle.Ops.Stamps = protocol.DomainStamps{Repos: 1, Issues: 1, Settings: 1}
	s.Bridge.ApplyBundle(protocol.SliceMaskOps, bundle)
	s.BumpSlice(protocol.SliceMaskOps)
	tt.Frame()
	if repoCalls.Load() != 1 || triageCalls.Load() != 1 {
		t.Fatalf("unrelated stamp bump should not reload repos/triage (repos=%d triage=%d)", repoCalls.Load(), triageCalls.Load())
	}

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 || len(tt.StoreWrites()) != 0 || len(tt.OwnedWrites()) != 0 {
		t.Fatalf("reactive issues: untracked=%v static=%v storeWrites=%v ownedWrites=%v",
			tt.Untracked(), tt.StaticEffects(), tt.StoreWrites(), tt.OwnedWrites())
	}
}
