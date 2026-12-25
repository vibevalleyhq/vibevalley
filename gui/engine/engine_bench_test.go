package engine

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

func makeBenchFarmWorld24Plots() *World {
	w := NewDemoWorld()
	tod := TimeNight
	species := []CropSpecies{SpeciesGo, SpeciesPython, SpeciesRust, SpeciesJS, SpeciesCPP}
	stages := []PlotStage{StageGrowing, StageFlowering, StageHarvested, StageSeeding}
	plots := make([]PlotSync, 24)
	for i := range 24 {
		plots[i] = PlotSync{
			Index:   i,
			IssueID: fmt.Sprintf("iss-%d", i+1),
			Stage:   stages[i%len(stages)],
			Species: species[i%len(species)],
			Title:   fmt.Sprintf("Bench plot #%d", i+1),
		}
	}
	jobs := []HelperState{HelperStateTesting, HelperStateWorking, HelperStateReading, HelperStateWorking, HelperStateWorking, HelperStateWorking}
	helpers := make([]HelperSync, 6)
	for i := range 6 {
		helpers[i] = HelperSync{
			ID:       fmt.Sprintf("sess-%d", i+1),
			Name:     fmt.Sprintf("Helper-%d", i+1),
			HomePlot: (i * 4) % 24,
			State:    jobs[i],
		}
	}
	decs := []DecorationSync{
		{ID: "d1", Asset: "lantern", X: 5.0, Z: 6.0, Scale: 1.0},
		{ID: "d2", Asset: "lantern", X: 10.5, Z: 6.0, Scale: 1.0},
		{ID: "d3", Asset: "lantern", X: 5.0, Z: 10.0, Scale: 1.0},
		{ID: "d4", Asset: "lantern", X: 10.5, Z: 10.0, Scale: 1.0},
		{ID: "d5", Asset: "tea-pavilion", X: 4.0, Z: 13.0, Scale: 1.0},
		{ID: "d6", Asset: "bamboo", X: 12.5, Z: 13.0, Scale: 1.0},
	}
	w.ApplySync(&SnapshotSync{
		TimeOfDay:   &tod,
		Plots:       plots,
		Helpers:     helpers,
		Decorations: decs,
	})
	if w.Water != nil {
		w.Water.AddRipple(8.0, 4.0)
		w.Water.AddRipple(8.0, 11.5)
	}
	return w
}

func BenchmarkFarmEngineDraw24Plots(b *testing.B) {
	w := makeBenchFarmWorld24Plots()
	surf := NewSurface()
	frameSig := myui.NewSignal(0)
	var drawCount int

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = frameSig.Get()
			myui.Box().
				Style(style.Width(style.Px(1280)), style.Height(style.Px(800))).
				Draw(func(p *myui.Painter, bounds myui.Rect) {
					drawCount++
					w.Update(1.0 / 30.0)
					surf.Draw(p, bounds, w)
				})
		})
	}, 1280, 800)
	defer tester.Close()

	tester.Frame()
	frameSig.Set(1)
	tester.Frame()
	if drawCount < 2 {
		b.Fatalf("expected Draw to execute on each frame bump, got drawCount=%d", drawCount)
	}

	b.ResetTimer()
	b.ReportAllocs()
	for i := 2; b.Loop(); i++ {
		frameSig.Set(i)
		tester.Frame()
	}
}

func BenchmarkNotesCoverStaticDraw(b *testing.B) {
	w := NewDemoWorld()
	w.SimTime = 12.0
	surf := NewSurface()
	frameSig := myui.NewSignal(0)
	var drawCount int

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = frameSig.Get()
			myui.Box().
				Style(style.Width(style.Px(960)), style.Height(style.Px(160))).
				Draw(func(p *myui.Painter, bounds myui.Rect) {
					drawCount++
					surf.Draw(p, bounds, w)
				})
		})
	}, 960, 160)
	defer tester.Close()

	tester.Frame()
	frameSig.Set(1)
	tester.Frame()
	if drawCount < 2 {
		b.Fatalf("expected Draw to execute on each frame bump, got drawCount=%d", drawCount)
	}

	b.ResetTimer()
	b.ReportAllocs()
	for i := 2; b.Loop(); i++ {
		frameSig.Set(i)
		tester.Frame()
	}
}

func BenchmarkEngineFindPath16x16(b *testing.B) {
	w := NewDemoWorld()
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		_ = findPath(w.Size, w.IsWalkable, 3, 5, 12, 5)
	}
}
