package engine

import (
	"math"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/engine/mesh"
	"vibevalley.dev/vibevalley/gui/engine/render"
)

func TestHelperFootPlantAndJointContinuity(t *testing.T) {
	w, lib := NewWorld(), mesh.DefaultLibrary()
	v := math3d.V3
	check := func(part string, a, b math3d.Vec3) {
		t.Helper()
		if !(a.Sub(b).LenSq() < 1e-8) {
			t.Fatalf("%s detached: %+v vs %+v", part, a, b)
		}
	}
	for _, yaw := range []float32{0, .75, math.Pi / 2, -math.Pi / 2} {
		h := Helper{Yaw: yaw, Stride: 1}
		var planted math3d.Vec3
		for frame := range 320 {
			distance := float32(frame) * helperStrideLength / 64
			delta := v(0, 0, distance).RotateY(yaw)
			h.X, h.Z, h.Phase = 5.9+delta.X, 7.61+delta.Z, float32(frame%64)*math.Pi/32
			if yaw < 0 {
				h.X = 10.1 + delta.X
			}
			pose := h.pose(w, lib, float32(frame)/60)
			check("neck", pose.body.Apply(v(0, .66, 0)), pose.head.Apply(v(0, .66, 0)))
			for j := range 2 {
				check("elbow", pose.sleeve[j].Apply(v(0, -.163, 0)), pose.cuff[j].Pos)
				check("knee", pose.thigh[j].Apply(v(0, -.15, 0)), pose.shin[j].Pos)
				check("ankle", pose.shin[j].Apply(v(0, -.15, 0)), pose.boot[j].Apply(v(0, .084, 0)))
			}
			foot := pose.boot[(frame/32)%2].Pos
			if frame%32 == 0 {
				planted = foot
				planted.Y = bridgeHeight(foot.X, foot.Z)
			}
			check("stance boot", foot, planted)
		}
	}
}

func TestHelperWateringAndPropBinding(t *testing.T) {
	w, lib := NewWorld(), mesh.DefaultLibrary()
	h := Helper{State: HelperStateWorking, HomePlot: 0, X: w.Plots[0].X, Z: w.Plots[0].Z - 1.42, Path: [][2]int{{1, 4}}, PathIdx: 1, WaitTimer: 1.25}
	v := math3d.V3
	pose := h.pose(w, lib, .48)
	if pose.prop != lib.WateringCan || pose.grip.Pitch <= .39 {
		t.Fatalf("expected to pour from tilted can, got %+v", pose.grip)
	}
	for i, x := range [...]float32{-.223, .223} {
		if d := pose.cuff[i].Apply(v(0, -.19, 0)).Sub(pose.grip.Apply(v(x, 0, 0))).LenSq(); d > 1e-8 {
			t.Fatalf("hand %d no longer holds the can", i)
		}
	}
	for _, tc := range []struct {
		name   string
		change func(*Helper)
		want   *mesh.Mesh
	}{
		{"en route", func(h *Helper) { h.PathIdx = 0 }, lib.Parcel},
		{"yielding", func(h *Helper) { h.yielding = true }, nil},
		{"unreachable", func(h *Helper) { h.Path = nil; h.PathIdx = 0 }, nil},
		{"outside reach", func(h *Helper) { h.Z -= 2 }, nil},
		{"turning", func(h *Helper) { h.Yaw = math.Pi / 2 }, nil},
		{"return to study", func(h *Helper) { h.returning = true }, lib.Book},
		{"review", func(h *Helper) { h.State = HelperStateReading }, lib.Book},
		{"test", func(h *Helper) { h.State = HelperStateTesting }, lib.Terminal},
		{"break", func(h *Helper) { h.State = HelperStateResting }, lib.Teacup},
	} {
		other := h
		tc.change(&other)
		if got := other.pose(w, lib, .48).prop; got != tc.want {
			t.Errorf("%s: wrong hand prop", tc.name)
		}
	}
}

func TestHelperPoseCacheAndSteadyState(t *testing.T) {
	w, s := NewDemoWorld(), NewSurface()
	key := func() surfaceFullKey { return computeFullKey(myui.Rect{}, w) }
	prev := key()
	for _, change := range []func(*Helper){
		func(h *Helper) { h.Stride = .33 },
		func(h *Helper) { h.HasHat = !h.HasHat },
		func(h *Helper) { h.Colors = defaultHelperSwatches[3] },
		func(h *Helper) { h.State = HelperStateResting },
	} {
		change(&w.Helpers[0])
		next := key()
		if prev == next || prev.base != next.base {
			t.Fatal("pose changes should invalidate only the dynamic layer")
		}
		prev = next
	}
	mood := render.MoodFor("noon")
	allocs := testing.AllocsPerRun(50, func() {
		s.Renderer.Reset()
		s.submitHelpers(w, 400, 300, mood)
	})
	if allocs != 0 {
		t.Fatalf("steady-state rig submission allocated %.1f times", allocs)
	}
	t.Logf("%d helpers projected %d faces", len(w.Helpers), s.Renderer.QueueLen())
}

func TestHelperStopBlendsIntoGestureAndBack(t *testing.T) {
	w, lib := NewWorld(), mesh.DefaultLibrary()
	for _, state := range []HelperState{HelperStateReading, HelperStateTesting, HelperStateWorking, HelperStateResting} {
		h := Helper{ID: "session-44", State: state, HomePlot: 0, X: w.Plots[0].X, Z: w.Plots[0].Z - 1.4, Path: [][2]int{{1, 4}}, PathIdx: 1}
		var prev helperPose
		for frame := range 67 {
			elapsed := float32(frame) / 30
			h.WaitTimer = helperStopDuration - elapsed
			got := h.pose(w, lib, elapsed)
			if (elapsed <= .4 || h.WaitTimer < .05) && got.grip.Scale.X != 0 {
				t.Fatalf("%s: prop visible during turn or departure", state)
			}
			if frame == 33 && (got.prop == nil || got.grip.Scale.X != 1) {
				t.Fatalf("%s: missed gesture", state)
			}
			if frame > 0 && (abs(got.cuff[1].Pitch-prev.cuff[1].Pitch) > .4 || abs(got.head.Pitch-prev.head.Pitch) > .1 || abs(got.grip.Scale.X-prev.grip.Scale.X) > .4) {
				t.Fatalf("%s: discontinuity at frame %d", state, frame)
			}
			prev = got
		}
	}
}

func TestHelperQuickRetargetDoesNotFlashPreviousProp(t *testing.T) {
	w, lib := NewWorld(), mesh.DefaultLibrary()
	w.Helpers = []Helper{{ID: "session-11", X: 12.5, Z: 4.5, Speed: 1.65}}
	for _, action := range []HelperState{HelperStateReading, HelperStateResting, HelperStateTesting, HelperStateReading, HelperStateTesting} {
		w.ApplySync(&SnapshotSync{Helpers: []HelperSync{{ID: "session-11", HomePlot: -1, State: action}}})
		w.Update(1. / 30)
		got := w.Helpers[0].pose(w, lib, w.SimTime)
		if got.grip.Scale.X != 0 || got.prop == lib.WateringCan {
			t.Fatalf("%s: flashed prop after retarget", action)
		}
	}
	for range 60 {
		w.Update(1. / 30)
		h := w.Helpers[0]
		p := h.pose(w, lib, w.SimTime)
		if p.grip.Scale.X != 1 {
			continue
		}
		if p.prop != lib.Terminal {
			t.Fatal("expected terminal at workshop")
		}
		h.ID = "session-12"
		if other := h.pose(w, lib, w.SimTime); other.cuff[1] == p.cuff[1] {
			t.Fatal("two operators moving in lockstep")
		}
		return
	}
	t.Fatal("terminal never raised")
}
