package farm

import (
	"testing"

	"vibevalley.dev/vibevalley/gui/engine"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestFarmFocusUsesLiveIssueOnly(t *testing.T) {
	plots := []engine.Plot{
		{IssueID: "sample", Stage: engine.StageWaiting, Title: "Sample"},
		{IssueID: "done", Stage: engine.StageHarvested},
		{IssueID: "active", Stage: engine.StageWaiting, Title: "#12 Review"},
	}
	board := &protocol.BoardSlice{Issues: []protocol.Issue{{Id: "active", Number: 12, Title: "Review"}}}
	frame := &protocol.FarmFrame{}
	if p, id := farmFocus(plots, frame, board, ""); id != "" || p.Title != "" {
		t.Fatalf("unexpected demo marker: %v %v", p, id)
	}
	frame.View.Plots = map[string]protocol.PlotView{"active": {Crop: protocol.CropDry, Stage: protocol.IssueStageKindAsking}}
	if p, id := farmFocus(plots, frame, nil, ""); id != "" || p.Title != "" {
		t.Fatal("marker linked before board loaded")
	}
	if p, id := farmFocus(plots, frame, board, ""); id != "active" || p.Title != "#12 Review" {
		t.Fatalf("unexpected live marker: %v %v", p, id)
	}
}

func TestProgressDistinguishesUnknownFromZero(t *testing.T) {
	if coins, daily := farmProgressLabels(nil); coins != "—" || daily != "—" {
		t.Fatalf("unexpected sample values %s %s", coins, daily)
	}
	p := &protocol.Progress{Daily: &protocol.DailyTaskBoard{Tasks: []protocol.DailyTask{{Completed: true}, {}}}}
	if coins, daily := farmProgressLabels(p); coins != "0" || daily != "1/2" {
		t.Fatalf("unexpected counters %s %s", coins, daily)
	}
}

func TestLivePageReplacesSnapshotAfterReconnect(t *testing.T) {
	b := bridge.NewBridge(nil)
	defer b.Close()
	s := state.NewApp(b, false)
	defer s.Close()
	pg := New()
	defer pg.Close()
	if len(pg.world.Helpers) != 0 || pg.world.Plots[0].IssueID != "" {
		t.Fatal("desktop initialized with demo content")
	}
	// Reconnecting to another server can reuse the same sequence number.
	bind := func(id string) {
		issue := protocol.NewIssue(id, 8, "River", 1)
		issue.Stage.State = protocol.IssueStageKindWorking
		b.ApplyBundle(protocol.SliceMaskBoard|protocol.SliceMaskFarm, protocol.SliceBundle{
			Board: protocol.BoardSlice{Seq: 2, Issues: []protocol.Issue{issue}},
			Farm: protocol.FarmFrame{Seq: 3, View: protocol.FarmView{
				Plots:   map[string]protocol.PlotView{id: {Number: issue.Number, Title: issue.Title, Stage: issue.Stage.State, Crop: protocol.CropLeafy}},
				Workers: []protocol.FarmWorker{{SessionId: "session-" + id, IssueId: id, Name: "Plant", Action: protocol.SessionActionEditFile}},
			}},
		})
		s.Store.SyncSignalsFromBridge(protocol.SliceMaskBoard | protocol.SliceMaskFarm)
		pg.syncLiveSlices(s, false)
		if pg.focusIssueID != id || len(pg.world.Helpers) != 1 || pg.world.Helpers[0].ID != "session-"+id || pg.world.Plots[0].IssueID != id {
			t.Fatalf("stale frame after loading %s", id)
		}
	}
	bind("first")
	bind("second")
	b.ApplyBundle(protocol.SliceMaskFarm, protocol.SliceBundle{Farm: protocol.FarmFrame{Seq: 4}})
	s.Store.SyncSignalsFromBridge(protocol.SliceMaskFarm)
	pg.syncLiveSlices(s, false)
	if pg.focusIssueID != "" || len(pg.world.Helpers) != 0 || pg.world.Plots[0].IssueID != "" {
		t.Fatal("live scene not cleared")
	}
}
