package scenario

import (
	"testing"

	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/game"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestAllScenarioPresetsAndFarmSliceFrame(t *testing.T) {
	core.SetLocale("zh")
	for _, d := range AllDensities {
		bundle := Preset(d)
		frame := game.FarmSliceFrameFromBundle(bundle)
		if len(frame.Issues()) != len(bundle.Board.Issues) {
			t.Fatalf("density %s: issues len mismatch", d)
		}
		if len(frame.SessionViews()) != len(bundle.Sessions.Sessions) {
			t.Fatalf("density %s: sessions len mismatch", d)
		}
		fixtures := ScenarioFixtureFiles(d)
		if fixtures[0].Path == "" || len(fixtures[0].Content) == 0 {
			t.Fatalf("density %s: empty scenario fixture", d)
		}
	}
}

func TestCoreDensePresetReconcilesSlots(t *testing.T) {
	core.SetLocale("zh")
	dense := Preset(DensityDense)
	var working int64
	for _, iss := range dense.Board.Issues {
		if iss.Status == protocol.IssueStatusInProgress {
			working++
		}
	}
	if dense.Board.BoardSummary.LaneCounts.InProgress != working {
		t.Fatalf("inProgress mismatch: %d != %d", dense.Board.BoardSummary.LaneCounts.InProgress, working)
	}
	if dense.Board.BoardSummary.RunningSlots != 6 {
		t.Fatalf("expected 6 running slots, got %d", dense.Board.BoardSummary.RunningSlots)
	}
	if dense.Board.BoardSummary.MaxRunning != int64(protocol.MaxRunning) {
		t.Fatalf("expected maxRunning=%d, got %d", protocol.MaxRunning, dense.Board.BoardSummary.MaxRunning)
	}
}
