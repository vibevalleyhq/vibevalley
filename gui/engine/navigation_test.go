package engine

import (
	"math"
	"testing"
)

func TestHelpersPassAndReturn(t *testing.T) {
	// Include both the normal drawing cadence and a faster simulation.
	for _, hz := range []int{30, 60} {
		for _, w := range []*World{NewDemoWorld(), makeBenchFarmWorld24Plots()} {
			arrivals := make([]int, len(w.Helpers))
			minGap := float32(math.MaxFloat32)
			dt := 1 / float32(hz)
			for frame := range 120 * hz {
				w.updateHelpers(dt)
				for i := range w.Helpers {
					h := &w.Helpers[i]
					if h.WaitTimer == helperStopDuration && !h.yielding {
						arrivals[i]++
					}
					if w.IsWater(int(h.X), int(h.Z)) {
						t.Fatalf("%s entered the canal at frame %d", h.ID, frame)
					}
					for j := range w.Plots {
						p := &w.Plots[j]
						if abs(p.X-h.X) < plotHalfSize+.16 && abs(p.Z-h.Z) < plotHalfSize+.16 {
							t.Fatalf("%s stepped through rack %d at %.2f,%.2f", h.ID, j, h.X, h.Z)
						}
					}
					for j := range i {
						dx, dz := h.X-w.Helpers[j].X, h.Z-w.Helpers[j].Z
						minGap = min(minGap, dx*dx+dz*dz)
					}
				}
			}
			t.Logf("%d Hz, %d beds, 120 s: arrivals %v, minimum gap %.3f", hz, len(w.Plots), arrivals, math.Sqrt(float64(minGap)))
			if minGap < .58*.58 {
				t.Fatal("helpers lost their passing distance")
			}
			for i, n := range arrivals {
				if n < 2 {
					t.Fatalf("%s did not complete a round trip", w.Helpers[i].ID)
				}
			}
		}
	}
}

func TestHelperGaitTracksDistance(t *testing.T) {
	for _, speed := range []float32{.9, 1.75} {
		w := NewWorld()
		w.Helpers = []Helper{{X: 3.5, Z: 5.5, Speed: speed, Path: [][2]int{{3, 5}, {3, 6}, {3, 7}, {3, 8}}}}
		h := &w.Helpers[0]
		const dt = 1. / 30
		for range 150 {
			before := *h
			w.updateHelpers(dt)
			if h.Stride < 0 || h.Stride > 1 || abs(h.Yaw-before.Yaw) > 8*dt+.00001 {
				t.Fatalf("unbounded blend or turn: %+v", h)
			}
			delta := float64(h.Phase-before.Phase) - 2*math.Pi*float64(h.Z-before.Z)/helperStrideLength
			if math.Abs(math.Remainder(delta, 2*math.Pi)) > .00002 {
				t.Fatalf("stride drift at speed %.2f, %.6f radians", speed, delta)
			}
			if h.WaitTimer > 0 && h.Stride == 0 {
				break
			}
		}
		if h.Z != 8.5 || h.Stride != 0 || h.WaitTimer <= 0 {
			t.Fatalf("failed to settle: %+v", h)
		}
	}
}

func TestHelperRosterPreservesTripsAndClearsVacatedSlots(t *testing.T) {
	w := NewDemoWorld()
	w.SelectedPlot = 4
	frame := SnapshotSync{
		Plots:   []PlotSync{{Index: 0, IssueID: "active", Stage: StageGrowing}},
		Helpers: []HelperSync{{ID: "courier", State: HelperStateTesting}, {ID: "idle", State: HelperStateIdle}},
	}
	w.ApplySync(&frame)
	if w.SelectedPlot != -1 || w.Plots[4].Stage != StageEmpty || w.Plots[4].IssueID != "" {
		t.Fatal("previous selection or crop leaked into the current snapshot")
	}
	for range 50 {
		w.updateHelpers(1. / 30)
	}
	before := w.Helpers[0]
	if before.PathIdx == 0 || before.PathIdx >= len(before.Path) || before.Stride == 0 {
		t.Fatalf("expected a trip in progress: %+v", before)
	}
	frame.Helpers[0].Name = "updated"
	frame.Helpers[0], frame.Helpers[1] = frame.Helpers[1], frame.Helpers[0]
	w.ApplySync(&frame)
	idle, h := w.Helpers[0], w.Helpers[1]
	if idle.Path != nil || idle.Stride != 0 || idle.Phase != 0 || idle.WaitTimer != 0 {
		t.Fatalf("idle helper acquired motion: %+v", idle)
	}
	if h.Name != "updated" || h.X != before.X || h.Z != before.Z || h.Phase != before.Phase || h.Yaw != before.Yaw || h.PathIdx != before.PathIdx || &h.Path[0] != &before.Path[0] {
		t.Fatal("equivalent roster update restarted a trip")
	}
	w.ApplySync(&SnapshotSync{Plots: []PlotSync{}, Helpers: []HelperSync{}})
	if len(w.Helpers) != 0 || w.Plots[0].IssueID != "" {
		t.Fatal("empty roster did not clear old entities")
	}
}

func TestPathApproachesBlockedGoalFromReachableSide(t *testing.T) {
	// A blocked center and a solid wall isolate every tile on the left.
	path := FindPath(5, func(x, z int) bool { return x != 2 }, 4, 2, 2, 2)
	if len(path) != 2 || path[1] != [2]int{3, 2} {
		t.Fatalf("expected the adjacent reachable tile, got %v", path)
	}
}

func TestPathStopsAtClosestBlockedGoalNeighbor(t *testing.T) {
	// A blocked goal next to a clear aisle should not trigger a search
	// through the distant half of the courtyard.
	path := FindPath(WorldSize, func(x, z int) bool {
		if z > 8 {
			t.Fatal("searched beyond the nearest reachable neighbor")
		}
		return x != 8 || z != 6
	}, 3, 6, 8, 6)
	if len(path) != 5 || path[4] != [2]int{7, 6} {
		t.Fatalf("expected the shortest approach from the west, got %v", path)
	}
}
