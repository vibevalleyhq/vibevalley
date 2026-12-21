package board

import (
	"encoding/json"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestBoardStampsDriveRepoReloadWithoutCatalog(t *testing.T) {
	pg, s, tr := newTestBoardHarness(t)
	defer pg.Close()

	repoCalls := 0
	tr.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.OpRepoList.Op() {
			repoCalls++
			raw, _ := json.Marshal([]protocol.RepoSummary{
				{Name: "vibevalley", Path: "/tmp/vibevalley"},
				{Name: "docs", Path: "/tmp/docs"},
			})
			return bridge.CallReply{Payload: raw}, nil
		}
		return bridge.CallReply{}, nil
	}

	tt := myui.NewTester(func() { pg.Render(s) }, 1400, 900)
	defer tt.Close()
	tt.Frame()

	// Bump DomainStamps.Repos via OpsSlice -> triggers typed OpRepoList without Store.Catalog.
	var bundle protocol.SliceBundle
	bundle.Ops.Seq = 2
	bundle.Ops.Stamps = protocol.DomainStamps{Repos: 1}
	s.Bridge.ApplyBundle(protocol.SliceMaskOps, bundle)
	s.BumpSlice(protocol.SliceMaskOps)
	tt.Frame()

	if repoCalls != 1 {
		t.Fatalf("expected Repos stamp bump to invoke repo.list once, got %d", repoCalls)
	}
	repos := ensureBoardParity(pg.ensureExtra()).repos
	if len(repos) != 2 || repos[0].Name != "vibevalley" || repos[1].Name != "docs" {
		t.Fatalf("unexpected loaded repos: %+v", repos)
	}

	// Unrelated Settings stamp bump must not trigger repo.list.
	bundle.Ops.Seq = 3
	bundle.Ops.Stamps = protocol.DomainStamps{Repos: 1, Settings: 1}
	s.Bridge.ApplyBundle(protocol.SliceMaskOps, bundle)
	s.BumpSlice(protocol.SliceMaskOps)
	tt.Frame()
	if repoCalls != 1 {
		t.Fatalf("unrelated stamp bump should not reload repos, got %d", repoCalls)
	}

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 || len(tt.StoreWrites()) != 0 {
		t.Fatalf("reactive issues: untracked=%v static=%v storeWrites=%v", tt.Untracked(), tt.StaticEffects(), tt.StoreWrites())
	}
}
