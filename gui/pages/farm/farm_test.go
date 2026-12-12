package farm

import (
	"testing"

	"vibevalley.dev/vibevalley/gui/engine"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestWaitingPlotUsesLiveIssueOnly(t *testing.T) {
	plots := []engine.Plot{
		{IssueID: "sample", Stage: engine.StageWaiting, Title: "Sample"},
		{IssueID: "done", Stage: engine.StageHarvested},
		{IssueID: "active", Stage: engine.StageWaiting},
	}
	board := &protocol.BoardSlice{Issues: []protocol.Issue{{Id: "active", Number: 12, Title: "Review"}}}
	frame := &protocol.FarmFrame{}
	if p, id := waitingPlot(plots, frame, board); id != "" || p.Title != "Sample" {
		t.Fatalf("unexpected demo marker: %v %v", p, id)
	}
	frame.View.Plots = map[string]protocol.PlotView{"done": {}, "active": {Crop: protocol.CropDry}}
	if p, id := waitingPlot(plots, frame, nil); id != "" || p.Title != "" {
		t.Fatal("marker linked before board loaded")
	}
	if p, id := waitingPlot(plots, frame, board); id != "active" || p.Title != "#12 Review" {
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
