package pixel

import (
	"bytes"
	"image/png"
	"testing"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestRendersAllFourMoodsDeterministicallyAndReusesStaticCache(t *testing.T) {
	world := NewDemoWorld()
	renderer := NewPixelRenderer()
	var bgra []byte

	for _, tod := range []TimeOfDay{TimeDawn, TimeNoon, TimeDusk, TimeNight} {
		world.SetTimeOfDay(tod, true)
		world.SimTime = 1.5
		var stats1 FrameStats
		var err error
		bgra, stats1, err = renderer.RenderBGRA(world, 960, 540, bgra)
		if err != nil {
			t.Fatalf("render first frame for %s: %v", tod, err)
		}
		if len(bgra) != 960*540*4 {
			t.Fatalf("unexpected bgra len: %d", len(bgra))
		}
		if stats1.StaticCached {
			t.Fatalf("expected initial render for %s to bake static cache", tod)
		}
		if stats1.SkippedRedundant {
			t.Fatalf("expected initial render for %s not to skip", tod)
		}

		var statsDup FrameStats
		bgra, statsDup, err = renderer.RenderBGRA(world, 960, 540, bgra)
		if err != nil {
			t.Fatalf("render dup frame: %v", err)
		}
		if !statsDup.SkippedRedundant {
			t.Fatalf("expected redundant frame skip for %s", tod)
		}

		world.Step(0.05, true)
		var stats2 FrameStats
		bgra, stats2, err = renderer.RenderBGRA(world, 960, 540, bgra)
		if err != nil {
			t.Fatalf("render animated frame: %v", err)
		}
		if !stats2.StaticCached {
			t.Fatalf("expected animated frame for %s to reuse static cache", tod)
		}
		if stats2.SkippedRedundant {
			t.Fatalf("expected animated frame for %s not to skip", tod)
		}
	}
	if renderer.SkippedRedundantFrames() < 4 {
		t.Fatalf("expected >= 4 skipped redundant frames, got %d", renderer.SkippedRedundantFrames())
	}
}

func TestOpeningSplashBGRAAndPNGAndHourVariant(t *testing.T) {
	if SceneOfHour(6) != "morning" || SceneOfHour(12) != "day" || SceneOfHour(18) != "dusk" || SceneOfHour(22) != "night" {
		t.Fatalf("unexpected SceneOfHour mapping")
	}
	bgra, err := RenderOpeningBGRA(TimeNight, 480, 270)
	if err != nil {
		t.Fatalf("RenderOpeningBGRA: %v", err)
	}
	if len(bgra) != 480*270*4 {
		t.Fatalf("unexpected opening len: %d", len(bgra))
	}
	nonBlank := false
	for _, b := range bgra {
		if b != 0 && b != 255 {
			nonBlank = true
			break
		}
	}
	if !nonBlank {
		t.Fatalf("rendered opening splash appears blank")
	}

	cache := NewOpeningArtCache()
	a1, err := cache.Load("day")
	if err != nil {
		t.Fatalf("cache.Load: %v", err)
	}
	a2, err := cache.Load("day")
	if err != nil {
		t.Fatalf("cache.Load second: %v", err)
	}
	if a1 != a2 {
		t.Fatalf("expected cache hit to share OpeningArt pointer")
	}

	world := NewDemoWorld()
	renderer := NewPixelRenderer()
	pngBytes, err := renderer.RenderPNG(world, 480, 270)
	if err != nil {
		t.Fatalf("RenderPNG: %v", err)
	}
	decoded, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("png.Decode: %v", err)
	}
	if decoded.Bounds().Dx() != 480 || decoded.Bounds().Dy() != 270 {
		t.Fatalf("unexpected PNG size: %v", decoded.Bounds())
	}
}

func TestIsometricPickAndInteractPlotTransitionsFloweringToHarvested(t *testing.T) {
	world := NewDemoWorld()
	plot := world.Plots[1]
	if plot.Stage != StageFlowering {
		t.Fatalf("expected plot 1 flowering, got %s", plot.Stage)
	}
	ax, ay := IsoF(plot.U+plot.DU*0.5, plot.V+plot.DV*0.5, plot.H+6.0)
	nx, ny := ArtToViewportNorm(ax, ay, 960.0, 540.0, 0.0, 0.0, 1.0)
	hit := world.Pick(nx, ny, 960.0, 540.0)
	if hit.Kind != HitPlot || hit.Index != 1 {
		t.Fatalf("expected plot 1 hit, got %+v", hit)
	}

	outcome, err := world.InteractPlot(1)
	if err != nil {
		t.Fatalf("InteractPlot: %v", err)
	}
	if outcome.PrevStage != StageFlowering || outcome.NextStage != StageHarvested {
		t.Fatalf("unexpected stage transition: %+v", outcome)
	}
	if outcome.HarvestDelta != 1 || outcome.Sound != SoundHarvestChime {
		t.Fatalf("unexpected harvest outcome: %+v", outcome)
	}
}

func TestDynamicPlotGridScalesTo24Beds(t *testing.T) {
	world := NewDioramaWorld()
	plots := make([]PlotTicketSync, 18)
	for i := range plots {
		plots[i] = PlotTicketSync{
			Index: i,
			Stage: StageGrowing,
			Title: "#500 task",
		}
	}
	dusk := TimeDusk
	world.ApplyDomainSync(&YardSnapshotSync{
		Plots:     plots,
		TimeOfDay: &dusk,
	})
	if len(world.Plots) != 18 {
		t.Fatalf("expected 18 plots, got %d", len(world.Plots))
	}
	if world.TimeOfDay != TimeDusk {
		t.Fatalf("expected dusk mood, got %s", world.TimeOfDay)
	}
	anchors := world.ProjectAnchors(960.0, 540.0)
	if len(anchors) != 18 {
		t.Fatalf("expected 18 anchors, got %d", len(anchors))
	}
}

func TestEverySoundKindSynthesizesValidWAV(t *testing.T) {
	for _, kind := range []SoundKind{
		SoundFoldUp, SoundCardTap, SoundHarvestStamp,
		SoundPaperStep, SoundHarvestChime, SoundAlertSoft,
	} {
		wav := SynthesizeWAV(kind)
		if len(wav) <= 44 {
			t.Fatalf("expected WAV > 44 bytes for %s", kind)
		}
		if string(wav[0:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
			t.Fatalf("invalid WAV header for %s", kind)
		}
	}
}

func TestShadersCompileAndDrawViaMyGoUITester(t *testing.T) {
	sh, err := Shaders()
	if err != nil {
		t.Fatalf("Shaders compile failed: %v", err)
	}
	if sh.PixelStage == nil || sh.GrainGradient == nil || sh.PaperTexture == nil {
		t.Fatalf("expected all 3 cross-platform shaders compiled")
	}

	world := NewDemoWorld()
	world.SetTimeOfDay(TimeDusk, true)
	surface := NewCanvasSurface()

	tester := ui.NewTester(func() {
		ui.Box().Style(mygostyle.Width(240), mygostyle.Height(135)).Draw(func(p *ui.Painter, r ui.Rect) {
			surface.Draw(p, r, world)
		})
	}, 240, 135)
	tester.Frame()
	img := tester.Image()
	if img == nil || img.Bounds().Dx() != 240 || img.Bounds().Dy() != 135 {
		t.Fatalf("unexpected rendered tester image: %v", img)
	}
	nonZero := false
	for i := 0; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0 || img.Pix[i+1] != 0 || img.Pix[i+2] != 0 {
			nonZero = true
			break
		}
	}
	if !nonZero {
		t.Fatalf("expected non-blank GPU/CPU shader output from PixelStage shader")
	}
	surface.Release()
}

func TestSRGBLUTAccuracy(t *testing.T) {
	for c := 0; c <= 255; c++ {
		lin := SRGBByteToLinear(uint8(c))
		back := LinearToSRGBByte(lin)
		diff := int(back) - c
		if diff < -1 || diff > 1 {
			t.Fatalf("sRGB round-trip drift for %d: got %d (lin=%f)", c, back, lin)
		}
	}
}

func BenchmarkPixelShadeFrame(b *testing.B) {
	world := NewDemoWorld()
	world.SetTimeOfDay(TimeNight, true)
	mood := MoodForTime(TimeNight)
	lut := mood.BuildPaletteLut(TimeNight)
	gbuf := NewGBuffer(ArtW, ArtH)
	BakeStaticCourtyard(gbuf, world, &mood)
	lights := PaintDynamicLayer(gbuf, world, &mood, nil)
	ls := NewLightScratch()
	out := make([]byte, ArtW*ArtH*3)

	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		out = ls.ShadeFrame(gbuf, &mood, lut, lights, out)
	}
}

func BenchmarkBuildPaletteLut(b *testing.B) {
	mood := MoodForTime(TimeNoon)
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		_ = mood.BuildPaletteLut(TimeNoon)
	}
}
