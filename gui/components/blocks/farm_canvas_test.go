package blocks

import (
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/engine"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func TestSceneTracksIdentityAndClearsMissingRows(t *testing.T) {
	w := NewFarmStage().world
	defaults := len(w.Decorations)
	if len(w.Helpers) != 0 || w.Plots[0].IssueID != "" {
		t.Fatal("mobile world started with sample work")
	}
	f := &protocol.FarmFrame{View: protocol.FarmView{
		Plots: map[string]protocol.PlotView{
			"x": {Number: 32, Title: "Bridge", Crop: protocol.CropFlowering},
			"z": {Number: 2, Title: "Harbor", Crop: protocol.CropSprout},
		},
		Workers: []protocol.FarmWorker{
			{SessionId: "s1", IssueId: "x", Name: "Kai", Action: protocol.SessionActionEditFile},
			{SessionId: "s2", IssueId: "outside", Name: "Yan", Action: protocol.SessionActionEditFile},
		},
		Decorations: []protocol.YardDecoration{{Id: "shop", Asset: "bench", X: 4, Z: 13, Scale: 1}},
	}}
	SyncFarmFrame(f, w)
	if w.Plots[0].Stage != engine.StageSprout || w.Plots[1].IssueID != "x" || w.Plots[1].Title != "#32 Bridge" || len(w.Helpers) != 2 || len(w.Decorations) != defaults+1 {
		t.Fatalf("bad scene: %+v", w)
	}
	if h := w.Helpers[0]; h.HomePlot != 1 || h.State != engine.HelperStateWorking {
		t.Fatalf("unbound worker %+v", h)
	}
	if h := w.Helpers[1]; h.HomePlot != -1 || h.State != engine.HelperStateTesting {
		t.Fatalf("unrelated session watering a plot %+v", h)
	}
	w.Update(.05)
	before := w.Helpers[0]
	out, _ := w.InteractPlot(1)
	if out.HarvestDelta != 0 || w.Plots[1].Stage != engine.StageFlowering || w.TotalHarvests != 0 {
		t.Fatal("clicked a real issue into completion")
	}
	delete(f.View.Plots, "z")
	f.View.Plots["a"] = protocol.PlotView{Number: 48, Title: "Hill", Crop: protocol.CropSeeded}
	f.View.Plots["x"] = protocol.PlotView{Number: 32, Title: "Updated", Crop: protocol.CropDry}
	SyncFarmFrame(f, w)
	if w.Plots[1].Title != "#32 Updated" || w.Plots[0].IssueID != "a" || w.SelectedPlot != 1 || len(w.Tags) != 1 {
		t.Fatalf("lost slot or feedback: %+v", w.Plots)
	}
	if h := w.Helpers[0]; h.Phase != before.Phase || h.X != before.X || h.HomePlot != 1 || h.PathIdx != before.PathIdx {
		t.Fatal("metadata refresh restarted active trip")
	}
	SyncFarmFrame(f, w)
	if len(w.Tags) != 1 {
		t.Fatal("replayed effect on identical frame")
	}
	f.View.Workers[0].Action = protocol.SessionActionSearch
	SyncFarmFrame(f, w)
	if w.Helpers[0].State != engine.HelperStateReading || w.Helpers[0].Activity == "" {
		t.Fatal("search failed to update pose and activity")
	}
	SyncFarmFrame(&protocol.FarmFrame{}, w)
	if len(w.Helpers) != 0 || w.SelectedPlot != -1 || len(w.Decorations) != defaults {
		t.Fatal("cleared roster retained a worker, selection or purchased prop")
	}
	for i, p := range w.Plots {
		if p.IssueID != "" || p.Stage != engine.StageEmpty {
			t.Fatalf("stale plot %d", i)
		}
	}
	if click, _ := w.InteractPlot(0); click.Kind != engine.InteractNone || w.Plots[0].Stage != engine.StageEmpty {
		t.Fatal("empty plot manufactured a task")
	}
}

func TestWorkerActionsDriveDifferentStations(t *testing.T) {
	for _, tc := range []struct {
		action protocol.SessionAction
		want   engine.HelperState
	}{
		{protocol.SessionActionEditFile, engine.HelperStateWorking},
		{protocol.SessionActionReadFile, engine.HelperStateReading},
		{protocol.SessionActionRunCommand, engine.HelperStateTesting},
		{protocol.SessionActionMcp, engine.HelperStateTesting},
		{protocol.SessionActionWait, engine.HelperStateResting},
		{protocol.SessionActionNone, engine.HelperStateIdle},
	} {
		if got := workerState(tc.action, 0); got != tc.want {
			t.Errorf("%s: got %s want %s", tc.action, got, tc.want)
		}
	}
}

func TestFarmTimeButtonStaysReadableAtDusk(t *testing.T) {
	for _, p := range []design.Palette{design.LightPalette, design.DarkPalette} {
		stage := NewFarmStage()
		stage.Paused = true
		stage.CycleTimeOfDay()
		tt := myui.NewTester(func() {
			stage.Render(nil, p, func() { stage.CycleTimeOfDay() }, func() {}, func() {})
		}, 320, 640)
		defer tt.Close()
		tt.Frame()
		r, ok := tt.Find(locales.MobileFarmChangeTime())
		if !ok || stage.world.TimeOfDay != engine.TimeDusk {
			t.Fatalf("missing time button at dusk: %v", r)
		}
		for i, want := range []style.Color{p.Elevated, p.Hover.Over(p.Elevated)} {
			if i == 1 {
				tt.MoveTo(r.Center())
				tt.Frame()
			}
			// Sample inside the button, clear of its centered icon and border.
			px := tt.Image().RGBAAt(int(r.X+4), int(r.Y+r.H/2))
			if px.R != want.R || px.G != want.G || px.B != want.B {
				t.Errorf("dark=%t hover=%t: got %v, want opaque %v", p.Dark, i == 1, px, want)
			}
		}
		if err := tt.Click(locales.MobileFarmChangeTime()); err != nil || stage.world.TimeOfDay != engine.TimeNight {
			t.Fatalf("dusk did not advance to night: %v", err)
		}
		if u, st := tt.Untracked(), tt.StaticEffects(); len(u)+len(st) != 0 {
			t.Errorf("untracked %v, static %v", u, st)
		}
	}
}
