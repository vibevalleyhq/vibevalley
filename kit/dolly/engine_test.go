package dolly

import (
	"context"
	"image"
	"image/color"
	"math"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestEasingNameRoundtripAndCubicBezier(t *testing.T) {
	all := AllEasings()
	if len(all) < 30 {
		t.Fatalf("expected >= 30 easings, got %d", len(all))
	}
	for _, e := range all {
		name := EasingName(e)
		if got := EasingByName(name); got != e {
			t.Fatalf("EasingByName(%q) = %d, want %d", name, got, e)
		}
		if math.Abs(Ease(e, 0)) > 1e-6 {
			t.Fatalf("Ease(%s, 0) = %f, want 0", name, Ease(e, 0))
		}
		if math.Abs(Ease(e, 1)-1.0) > 1e-6 {
			t.Fatalf("Ease(%s, 1) = %f, want 1", name, Ease(e, 1))
		}
	}

	// Linear cubic-bezier(0,0,1,1)
	for _, u := range []float64{0, 0.25, 0.5, 0.75, 1.0} {
		if got := CubicBezier(0, 0, 1, 1, u); math.Abs(got-u) > 1e-5 {
			t.Fatalf("linear CubicBezier(%g) = %g", u, got)
		}
	}
	// CSS ease-in-out cubic-bezier(0.42, 0, 0.58, 1) is symmetric around (0.5, 0.5).
	curve := BezierCurve{X1: 0.42, Y1: 0, X2: 0.58, Y2: 1}
	if mid := curve.Eval(0.5); math.Abs(mid-0.5) > 1e-4 {
		t.Fatalf("symmetric ease-in-out mid = %f, want 0.5", mid)
	}
	if q1, q3 := curve.Eval(0.25), curve.Eval(0.75); math.Abs((q1+q3)-1.0) > 1e-4 {
		t.Fatalf("ease-in-out symmetry violated: q1=%f q3=%f", q1, q3)
	}
}

func TestEvalSpringDampingRegimesAndDelay(t *testing.T) {
	delay := 0.5
	underdamped := &SpringConfig{From: 0, To: 100, Mass: 1, Stiffness: 180, Damping: 10, Delay: &delay}
	if got := EvalSpring(underdamped, 0.25); got != 0 {
		t.Fatalf("expected 0 during delay, got %f", got)
	}
	if settled := EvalSpring(underdamped, 6.0); math.Abs(settled-100) > 0.5 {
		t.Fatalf("expected underdamped spring to settle near 100, got %f", settled)
	}

	crit := &SpringConfig{From: 10, To: 50, Mass: 1, Stiffness: 100, Damping: 20}
	if v := EvalSpring(crit, 0.5); v <= 10 || v > 50.01 {
		t.Fatalf("critically damped spring out of bounds: %f", v)
	}
	over := &SpringConfig{From: 0, To: 100, Mass: 1, Stiffness: 100, Damping: 40}
	if v := EvalSpring(over, 1.0); v <= 0 || v > 100.01 {
		t.Fatalf("overdamped spring out of bounds: %f", v)
	}
}

func TestEvalKeyframesOrderingAndAllEaseKinds(t *testing.T) {
	kfs := []Keyframe{
		{T: 2.0, Value: 100},
		{T: 0.0, Value: 0, Ease: EaseOutQuad},
		{T: 1.0, Value: 50, Ease: EaseSmooth},
	}
	if got := EvalKeyframes(kfs, -1.0); got != 0 {
		t.Fatalf("before start = %f, want 0", got)
	}
	if got := EvalKeyframes(kfs, 0.5); math.Abs(got-37.5) > 1e-5 {
		t.Fatalf("outQuad midpoint = %f, want 37.5", got)
	}
	if got := EvalKeyframes(kfs, 1.5); math.Abs(got-75.0) > 1e-5 {
		t.Fatalf("smooth midpoint = %f, want 75.0", got)
	}
	if got := EvalKeyframes(kfs, 5.0); got != 100 {
		t.Fatalf("after end = %f, want 100", got)
	}
}

func TestFrameClockStepsAndStopsAtEnd(t *testing.T) {
	clock := NewFrameClock(60, 120)
	t0 := time.Now()
	clock.PlayAt(t0)

	if _, changed := clock.Step(t0.Add(5 * time.Millisecond)); changed {
		t.Fatalf("expected no frame change after 5ms at 60fps")
	}
	if f, changed := clock.Step(t0.Add(500 * time.Millisecond)); !changed || f != 30 {
		t.Fatalf("expected frame 30 at 500ms, got f=%d changed=%v", f, changed)
	}
	if !clock.Playing || clock.Frame != 30 {
		t.Fatalf("expected playing at frame 30")
	}

	if f, changed := clock.Step(t0.Add(3 * time.Second)); !changed || f != 119 {
		t.Fatalf("expected stop on last frame 119, got f=%d changed=%v", f, changed)
	}
	if clock.Playing {
		t.Fatalf("expected clock stopped after end")
	}
	if _, changed := clock.Step(t0.Add(4 * time.Second)); changed {
		t.Fatalf("expected no change once stopped")
	}
}

func TestFrameClockLoopFullAndWorkAreaRange(t *testing.T) {
	clock := NewFrameClock(60, 100)
	clock.SetLoop(true, nil)
	t0 := time.Now()
	clock.PlayAt(t0)

	if f, ok := clock.Step(t0.Add(1000 * time.Millisecond)); !ok || f != 60 {
		t.Fatalf("expected frame 60, got %d (%v)", f, ok)
	}
	if f, ok := clock.Step(t0.Add(2000 * time.Millisecond)); !ok || f != 0 || !clock.Playing {
		t.Fatalf("expected wrap to frame 0 playing=true, got f=%d ok=%v playing=%v", f, ok, clock.Playing)
	}

	clock.SetLoop(true, &LoopRange{Start: 20, End: 40})
	t1 := t0.Add(3 * time.Second)
	clock.SeekAt(25, t1)
	if f, ok := clock.Step(t1.Add(200 * time.Millisecond)); !ok || f != 37 {
		t.Fatalf("expected frame 37 inside work area, got %d (%v)", f, ok)
	}
	if f, ok := clock.Step(t1.Add(400 * time.Millisecond)); !ok || f != 20 {
		t.Fatalf("expected wrap to loop start 20, got %d (%v)", f, ok)
	}
}

func TestFrameClockPlaybackRateAndPauseResume(t *testing.T) {
	clock := NewFrameClock(30, 300)
	t0 := time.Now()
	clock.SetRate(2.0, t0)
	clock.PlayAt(t0)

	if f, ok := clock.Step(t0.Add(500 * time.Millisecond)); !ok || f != 30 {
		t.Fatalf("2x playback at 0.5s should reach frame 30, got %d (%v)", f, ok)
	}
	clock.Pause()
	if clock.Playing {
		t.Fatalf("expected paused")
	}
	if _, ok := clock.Step(t0.Add(2 * time.Second)); ok {
		t.Fatalf("paused clock must not advance")
	}
	if math.Abs(clock.FrameDuration()-1.0/30.0) > 1e-9 {
		t.Fatalf("unexpected FrameDuration: %f", clock.FrameDuration())
	}
}

func TestFrameClockAudioDriftDeadbandClampAndJumpIgnore(t *testing.T) {
	clock := NewFrameClock(60, 600)
	t0 := time.Now()
	clock.PlayAt(t0)
	t1 := t0.Add(2 * time.Second)

	// 10ms within 15ms deadband -> untouched.
	clock.SyncAudioDrift(2.010, t1)
	if math.Abs(clock.MediaTime(t1)-2.0) > 1e-6 {
		t.Fatalf("deadband drift should not shift media time: %f", clock.MediaTime(t1))
	}
	// +200ms clamped to +0.04s.
	clock.SyncAudioDrift(2.200, t1)
	if math.Abs(clock.MediaTime(t1)-2.04) > 1e-6 {
		t.Fatalf("expected +0.04s clamp -> 2.04, got %f", clock.MediaTime(t1))
	}
	// -150ms clamped to -0.04s -> back to 2.00s.
	clock.SyncAudioDrift(1.890, t1)
	if math.Abs(clock.MediaTime(t1)-2.00) > 1e-6 {
		t.Fatalf("expected -0.04s clamp -> 2.00, got %f", clock.MediaTime(t1))
	}
	// Implausible jump (>0.5s) ignored.
	clock.SyncAudioDrift(4.0, t1)
	if math.Abs(clock.MediaTime(t1)-2.00) > 1e-6 {
		t.Fatalf("implausible jump should be ignored, got %f", clock.MediaTime(t1))
	}
}

func TestFrameClockMagneticSnapAndPrefetchWindow(t *testing.T) {
	clock := NewFrameClock(60, 600)
	scenes := []SceneBand{
		{Name: "intro", Start: 0.0, Duration: 2.0},
		{Name: "main", Start: 2.0, Duration: 5.0},
	}
	events := []TimeEventCue{{Name: "beat", T: 3.5}}

	if got := clock.SnapFrame(117, scenes, events, 4); got != 120 {
		t.Fatalf("expected snap to 120, got %d", got)
	}
	if got := clock.SnapFrame(213, scenes, events, 4); got != 210 {
		t.Fatalf("expected snap to 210, got %d", got)
	}
	if got := clock.SnapFrame(150, scenes, events, 4); got != 150 {
		t.Fatalf("expected unsnapped 150, got %d", got)
	}

	clock.SetLoop(true, &LoopRange{Start: 10, End: 13})
	clock.SeekFrame(12)
	clock.Playing = true
	win := clock.PrefetchWindow(1920, 1080)
	if len(win) != 4 || win[0] != 13 || win[1] != 10 || win[2] != 11 || win[3] != 12 {
		t.Fatalf("unexpected wrapped prefetch window: %v", win)
	}
}

func TestPrefetchPolicyAndBufferLifecycle(t *testing.T) {
	if got := PrefetchCapacity(1920, 1080, true); got != 6 {
		t.Fatalf("1080p playing cap = %d, want 6", got)
	}
	if got := PrefetchCapacity(1920, 1080, false); got != 2 {
		t.Fatalf("1080p idle cap = %d, want 2", got)
	}
	if got := PrefetchCapacity(3840, 2160, true); got != 3 {
		t.Fatalf("4K playing cap = %d, want 3", got)
	}

	buf := NewPrefetchBuffer[string]()
	g0 := buf.Generation()
	win := []int64{10, 11, 12, 13}
	if !buf.Store("a", 12, g0, win) || !buf.Store("b", 10, g0, win) || !buf.Store("c", 11, g0, win) {
		t.Fatalf("expected valid stores")
	}
	if buf.Store("outside", 99, g0, win) {
		t.Fatalf("expected outside-window store rejected")
	}
	if next, ok := buf.NextMissing(win); !ok || next != 13 {
		t.Fatalf("NextMissing = (%d, %v), want (13, true)", next, ok)
	}
	buf.Trim([]int64{11, 12, 13})
	if buf.Contains(10) || buf.Len() != 2 {
		t.Fatalf("expected trim to drop 10, len=%d", buf.Len())
	}
	if _, ok := buf.Take(999); ok {
		t.Fatalf("expected miss on 999")
	}
	if v, ok := buf.Take(11); !ok || v != "c" {
		t.Fatalf("expected hit c on 11, got (%q, %v)", v, ok)
	}
	if buf.Hits != 1 || buf.Misses != 1 {
		t.Fatalf("unexpected hit/miss counts: %d/%d", buf.Hits, buf.Misses)
	}

	buf.Invalidate()
	if buf.Generation() == g0 || !buf.IsEmpty() {
		t.Fatalf("invalidate failed")
	}
	if buf.Store("stale", 11, g0, win) {
		t.Fatalf("stale generation store must be rejected")
	}
}

func TestPrefetchBufferClaimNextAndUnclaim(t *testing.T) {
	buf := NewPrefetchBuffer[string]()
	win := []int64{5, 6, 7}
	f1, g1, ok1 := buf.ClaimNext(win)
	f2, g2, ok2 := buf.ClaimNext(win)
	f3, _, ok3 := buf.ClaimNext(win)
	if !ok1 || !ok2 || !ok3 || f1 != 5 || f2 != 6 || f3 != 7 {
		t.Fatalf("unexpected claims: %d,%d,%d", f1, f2, f3)
	}
	if _, _, ok := buf.ClaimNext(win); ok {
		t.Fatalf("expected exhausted claim window")
	}
	buf.Unclaim(6, g2)
	if f, _, ok := buf.ClaimNext(win); !ok || f != 6 {
		t.Fatalf("expected reclaim 6, got (%d, %v)", f, ok)
	}
	if !buf.Store("f5", 5, g1, win) {
		t.Fatalf("expected store f5")
	}
}

func TestFrameOrderBoundedConcurrencyNoDeadlock(t *testing.T) {
	workers, block, units, limit := 4, 8, 64, 12
	order := NewFrameOrder[int](workers, block, units, &limit, 1)
	if order.InFlightLimit != limit {
		t.Fatalf("InFlightLimit = %d, want %d", order.InFlightLimit, limit)
	}

	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			for {
				unit, ok := order.Next(w)
				if !ok {
					return
				}
				if (unit/block)%workers != w {
					t.Errorf("unit %d assigned to wrong worker %d", unit, w)
				}
				order.Complete(unit, unit+1)
				order.RecordDraw(w, 0.01)
			}
		})
	}

	for unit := range units {
		tok, err := order.Take(unit)
		if err != nil {
			t.Fatalf("Take(%d): %v", unit, err)
		}
		if tok != unit+1 {
			t.Fatalf("Take(%d) = %d, want %d", unit, tok, unit+1)
		}
		order.Release(unit)
	}
	wg.Wait()
	if order.MaxObservedInFlight() > limit+2 {
		t.Fatalf("peak in-flight %d exceeded limit %d+2", order.MaxObservedInFlight(), limit)
	}
	if math.Abs(order.DrawingSeconds()-float64(units)*0.01) > 1e-6 {
		t.Fatalf("DrawingSeconds = %f", order.DrawingSeconds())
	}
}

func TestFrameOrderFirstFailureWinsAndDrains(t *testing.T) {
	order := NewFrameOrder[int](1, 1, 2, nil, 1)
	u, ok := order.Next(0)
	if !ok || u != 0 {
		t.Fatalf("expected unit 0")
	}
	order.Complete(0, 99)
	order.Fail("first")
	order.Fail("second")
	if _, ok := order.Next(0); ok {
		t.Fatalf("expected Next=false after Fail")
	}
	if _, err := order.Take(0); err == nil || !strings.Contains(err.Error(), "first") {
		t.Fatalf("expected first error, got %v", err)
	}
	if drained := order.DrainReady(); len(drained) != 1 || drained[0] != 99 {
		t.Fatalf("unexpected drained tokens: %v", drained)
	}
}

func TestFrameOrderUrgentHeadroom(t *testing.T) {
	lim := 4
	order := NewFrameOrder[int](2, 8, 16, &lim, 4)
	var doneW1 atomic.Int32
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			u, ok := order.Next(1)
			if !ok {
				return
			}
			order.Complete(u, u+10)
			doneW1.Add(1)
		}
	})
	deadline := time.Now().Add(2 * time.Second)
	for doneW1.Load() < 4 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	for j := range 4 {
		u, ok := order.Next(0)
		if !ok || u != j {
			t.Fatalf("urgent worker 0 expected %d, got (%d, %v)", j, u, ok)
		}
		order.Complete(u, u+10)
	}
	order.Stop()
	wg.Wait()
}

func TestDiffDocumentsIncrementalPatches(t *testing.T) {
	w1, h1 := 640.0, 360.0
	base := &DollySceneSpec{
		Width:      &w1,
		Height:     &h1,
		Background: "#FAF9F5",
		Root: DollyNode{
			Kind: "node",
			Children: []DollyNode{
				{Kind: "rect", ID: "r1", X: StaticNum(10), Y: StaticNum(20), Width: new(100.0), Height: new(50.0)},
			},
		},
	}
	if patches := base.Diff(base); len(patches) != 0 {
		t.Fatalf("identical docs should have 0 patches, got %+v", patches)
	}

	next := &DollySceneSpec{
		Width:      &w1,
		Height:     &h1,
		Background: "#191816",
		Root: DollyNode{
			Kind: "node",
			Children: []DollyNode{
				{Kind: "rect", ID: "r1", X: StaticNum(40), Y: StaticNum(20), Width: new(100.0), Height: new(50.0)},
				{Kind: "txt", ID: "t1", Text: "Added"},
			},
		},
		Tracks: []DollyTrack{{Target: "r1", Property: "x", Keyframes: []Keyframe{{T: 0, Value: 10}, {T: 1, Value: 40}}}},
	}
	patches := DiffDocuments(base, next)
	var hasBg, hasGeo, hasAdded, hasTrack bool
	for _, p := range patches {
		switch {
		case p.Kind == PatchRootProp && p.Property == "background":
			hasBg = true
		case p.Kind == PatchNodeUpdated && p.NodeID == "r1" && p.Property == "geometry":
			hasGeo = true
		case p.Kind == PatchNodeAdded && p.NodeID == "t1":
			hasAdded = true
		case p.Kind == PatchTrackChanged:
			hasTrack = true
		}
	}
	if !hasBg || !hasGeo || !hasAdded || !hasTrack {
		t.Fatalf("missing expected patches: bg=%v geo=%v add=%v track=%v patches=%+v", hasBg, hasGeo, hasAdded, hasTrack, patches)
	}
}

func TestDiffRGBAIdenticalAndChangedRegions(t *testing.T) {
	a := make([]byte, 32*32*4)
	for i := range a {
		a[i] = 128
	}
	same, ok := DiffRGBA(a, a, 32, 32, 0)
	if !ok || same.Differing != 0 || same.RMSE != 0 || !math.IsInf(same.PSNR, 1) || len(same.Regions) != 0 {
		t.Fatalf("unexpected identical DiffRGBA: %+v", same)
	}

	w, h := 100, 60
	imgA := make([]byte, w*h*4)
	for i := range imgA {
		imgA[i] = 255
	}
	imgB := append([]byte(nil), imgA...)
	for y := 20; y < 30; y++ {
		for x := 40; x < 50; x++ {
			off := (y*w + x) * 4
			imgB[off], imgB[off+1], imgB[off+2] = 0, 0, 0
		}
	}
	imgB[(55*w+95)*4] = 250

	d, ok := DiffRGBA(imgA, imgB, w, h, 0)
	if !ok || d.Differing != 101 || d.MaxDifference != 255 || len(d.Regions) != 2 {
		t.Fatalf("unexpected changed DiffRGBA: diff=%d max=%d regions=%d", d.Differing, d.MaxDifference, len(d.Regions))
	}
	wantR0 := DiffRect{X: 32, Y: 16, Width: 32, Height: 16}
	if d.Regions[0] != wantR0 {
		t.Fatalf("region 0 = %+v, want %+v", d.Regions[0], wantR0)
	}
	// 2px blue outline at top-left of region 0
	off := (16*w + 32) * 4
	if d.Heat[off] != 40 || d.Heat[off+1] != 110 || d.Heat[off+2] != 255 {
		t.Fatalf("expected blue outline pixel, got %v", d.Heat[off:off+4])
	}
	filtered, _ := DiffRGBA(imgA, imgB, w, h, 5)
	if filtered.Differing != 100 {
		t.Fatalf("threshold=5 differing = %d, want 100", filtered.Differing)
	}
}

func TestInspectSceneHitTestAndOverride(t *testing.T) {
	spec := &DollySceneSpec{
		Width:  new(400.0),
		Height: new(200.0),
		Root: DollyNode{
			Kind:      "layout",
			ID:        "row",
			Direction: FlexRow,
			Gap:       new(10.0),
			Padding:   &DollyPadding{Top: 10, Right: 10, Bottom: 10, Left: 10},
			Children: []DollyNode{
				{Kind: "rect", ID: "left", Width: new(100.0), Height: new(80.0)},
				{Kind: "rect", ID: "right", Width: new(120.0), Height: new(80.0)},
			},
		},
	}
	nodes := InspectScene(spec, 0, false)
	if len(nodes) != 3 {
		t.Fatalf("expected 3 inspected nodes, got %d", len(nodes))
	}
	// right box starts at padL(10) + leftW(100) + gap(10) = 120
	if nodes[2].ID != "right" || math.Abs(nodes[2].Bounds.X-120) > 1e-6 {
		t.Fatalf("unexpected right node bounds: %+v", nodes[2])
	}
	if hit := HitTestScene(spec, 0, 150, 40); hit == nil || hit.ID != "right" {
		t.Fatalf("expected hit on right, got %+v", hit)
	}
	if hit := HitTestScene(spec, 0, 390, 190); hit != nil && hit.ID != "row" {
		t.Fatalf("unexpected hit outside children: %+v", hit)
	}

	if err := ApplyPropertyOverride(spec, "left.opacity", 0.4); err != nil {
		t.Fatalf("ApplyPropertyOverride: %v", err)
	}
	if math.Abs(EvalAnimNumber(spec.Root.Children[0].Opacity, 0)-0.4) > 1e-6 {
		t.Fatalf("override opacity not applied")
	}
	if err := ApplyPropertyOverride(spec, "missing.x", 10); err == nil {
		t.Fatalf("expected error on missing node override")
	}
}

func TestGojaExpandedDSLGroupCameraAudioAnimateAndEaseHelpers(t *testing.T) {
	script := `
		scene(({ group, rect, text, circle, path, video, camera, audio, animate, ease, spring, useTime, useFrame }) => {
			const t = useTime();
			const f = useFrame(30);
			const x = animate(10, 110, 0, 1.0, "outCubic");
			const b = ease.cubicBezier(0.25, 0.1, 0.25, 1.0, 0.5);
			const s = spring({ from: 16, to: 32, stiffness: 180, damping: 18 }, t);
			return {
				width: 480,
				height: 270,
				fps: 30,
				duration: 2.0,
				camera: camera({ x: 4, y: 2, zoom: 1.05 }),
				audio: [audio({ id: "chime", src: "synth:click", start: 0.1, gain: 0.8 })],
				root: group({ id: "root_grp" },
					rect({ id: "bg_card", x, y: 20, width: 200, height: 100, radius: 12, fill: "#FAF4E6" }),
					circle({ id: "dot", cx: 80, cy: 160, r: s, fill: "#4D7A2A" }),
					path({ id: "wave", d: "M 10 200 L 120 220", stroke: "#2C6AA3" }),
					video({ id: "clip", x: 240, y: 20, width: 160, height: 90 }),
					text("Frame " + f + " b=" + b.toFixed(2), { id: "lbl", x: 20, y: 240, fontSize: 16 })
				)
			};
		});
	`
	ev, err := EvaluateScript(context.Background(), script, 0.5, false, DefaultRuntimeLimits())
	if err != nil {
		t.Fatalf("EvaluateScript expanded DSL: %v", err)
	}
	if ev.Spec == nil || ev.Spec.Camera == nil || len(ev.Spec.Audio) != 1 {
		t.Fatalf("expected camera and audio cue in evaluated spec: %+v", ev.Spec)
	}
	if !strings.Contains(ev.SVG, `data-dolly-id="bg_card"`) || !strings.Contains(ev.SVG, `Frame 15`) {
		t.Fatalf("unexpected expanded DSL SVG: %s", ev.SVG)
	}
	clk := NewClockForSpec(ev.Spec, 0)
	if clk.FPS != 30 || clk.TotalFrames != 60 {
		t.Fatalf("unexpected NewClockForSpec: fps=%d frames=%d", clk.FPS, clk.TotalFrames)
	}
}

func TestRenderRGBAAndPostFXAndGradientsAndSpriteCompositing(t *testing.T) {
	spec := &DollySceneSpec{
		Width:      new(160.0),
		Height:     new(100.0),
		Background: "#191816",
		Camera:     &DollyCamera{X: StaticNum(2), Y: StaticNum(1), Zoom: StaticNum(1.02)},
		PostFX: &DollyPostFX{
			BloomIntensity: 0.4,
			BloomThreshold: 0.6,
			BloomRadius:    2,
			FilmGrain:      0.15,
			Vignette:       0.25,
		},
		Root: DollyNode{
			Kind: "group",
			Children: []DollyNode{
				{
					Kind: "rect", ID: "bright", X: StaticNum(30), Y: StaticNum(20), Width: new(100.0), Height: new(60.0), Radius: StaticNum(10),
					Fill:    &DollyPaint{Color: "#FFFFFF"},
					Shadows: []DollyShadow{{DX: 2, DY: 4, Blur: 6, Color: "#000000"}},
				},
			},
		},
	}

	img, err := RenderRGBA(spec, 5, 30, 160, 100, true)
	if err != nil {
		t.Fatalf("RenderRGBA: %v", err)
	}
	if img.Bounds().Dx() != 160 || img.Bounds().Dy() != 100 {
		t.Fatalf("unexpected RGBA dimensions: %v", img.Bounds())
	}

	// Verify linear & radial gradients, rounded clip, drop shadow, and sprite compositing.
	canvas := image.NewRGBA(image.Rect(0, 0, 80, 60))
	FillLinearGradientRGBA(canvas, canvas.Bounds(), 0, 0, 1, 0, []DollyGradientStop{
		{Offset: 0, Color: "#ff0000"},
		{Offset: 1, Color: "#0000ff"},
	})
	leftPx := canvas.RGBAAt(2, 30)
	rightPx := canvas.RGBAAt(77, 30)
	if leftPx.R <= rightPx.R || rightPx.B <= leftPx.B {
		t.Fatalf("linear gradient not smoothly interpolated: left=%+v right=%+v", leftPx, rightPx)
	}

	radCanvas := image.NewRGBA(image.Rect(0, 0, 60, 60))
	FillRadialGradientRGBA(radCanvas, radCanvas.Bounds(), 0.5, 0.5, 0.5, []DollyGradientStop{
		{Offset: 0, Color: "#ffffff"},
		{Offset: 1, Color: "#000000"},
	})
	if radCanvas.RGBAAt(30, 30).R <= radCanvas.RGBAAt(2, 2).R {
		t.Fatalf("radial gradient center should be brighter than corner")
	}

	sprite := image.NewRGBA(image.Rect(0, 0, 20, 20))
	for y := range 20 {
		for x := range 20 {
			sprite.SetRGBA(x, y, color.RGBA{R: 0, G: 200, B: 0, A: 255})
		}
	}
	ApplyDropShadowRGBA(canvas, sprite, 12, 12, 2, color.NRGBA{R: 0, G: 0, B: 0, A: 128})
	DrawSpriteRGBA(canvas, sprite, 10, 10, 0.8)
	CompositeAlphaRGBA(canvas, sprite, 0.5)
	ApplyRoundedClipRGBA(canvas, 0, 0, 80, 60, 12)
	if canvas.RGBAAt(0, 0).A != 0 {
		t.Fatalf("rounded clip should mask outer corner pixel (0,0), got alpha=%d", canvas.RGBAAt(0, 0).A)
	}

	// PaintFrame with camera + shadows on mygo/ui Painter
	tester := ui.NewTester(func() {
		ui.Box().Style(mygostyle.Width(160), mygostyle.Height(100)).Draw(func(p *ui.Painter, r ui.Rect) {
			PaintFrame(p, r, spec, 0.2, true)
		})
	}, 160, 100)
	tester.Frame()
	if tester.Image() == nil {
		t.Fatalf("expected non-nil PaintFrame image")
	}
}

func TestProjectInitScanManifestAndExportPlan(t *testing.T) {
	dir := filepath.Join(t.TempDir(), SlugifyProjectName("My Launch Video!"))
	snap, err := InitProjectDir(dir, "My Launch Video")
	if err != nil {
		t.Fatalf("InitProjectDir: %v", err)
	}
	if snap.ActiveEntry != "scenes/intro.js" || snap.Manifest.Title != "My Launch Video" {
		t.Fatalf("unexpected project snapshot: %+v", snap)
	}
	if len(snap.Files) < 2 {
		t.Fatalf("expected >=2 files in initialized project, got %+v", snap.Files)
	}
	svg, err := ExportProjectFrameSVG(context.Background(), filepath.Join(dir, snap.ActiveEntry), 0.5, false)
	if err != nil || !strings.Contains(svg, "My Launch Video") {
		t.Fatalf("ExportProjectFrameSVG failed: err=%v", err)
	}

	spec := &DollySceneSpec{Width: new(321.0), Height: new(181.0), Duration: new(2.0)}
	plan, err := PlanExportMP4(spec, 0, 0, 24)
	if err != nil {
		t.Fatalf("PlanExportMP4: %v", err)
	}
	if plan.Width%2 != 0 || plan.Height%2 != 0 || plan.Frames != 48 {
		t.Fatalf("unexpected MP4 export plan: %+v", plan)
	}
	backend := DetectRenderBackend()
	if backend.OS == "" || backend.PreferredMP4Codec == "" {
		t.Fatalf("unexpected backend info: %+v", backend)
	}
}

func TestSpecJSONCodecsAnimNumberPaintClipPaddingPoint2D(t *testing.T) {
	raw := `{
		"width": 320,
		"height": 180,
		"duration": 2,
		"gradients": [{"kind": "linearGradient", "id": "g1", "x1": 0, "y1": 0, "x2": 1, "y2": 0, "stops": [{"offset": 0, "color": "#4D7A2A"}, {"offset": 1, "color": "#2C6AA3"}]}],
		"masks": [{"id": "m1", "children": [{"kind": "rect", "width": 100, "height": 50}]}],
		"root": {
			"kind": "layout",
			"direction": "column",
			"padding": [8, 12],
			"align": "center",
			"justify": "spaceBetween",
			"clip": {"x": 0, "y": 0, "width": 320, "height": 180, "radius": 12},
			"children": [
				{"kind": "rect", "id": "box", "x": [{"t": 0, "value": 0}, {"t": 1, "value": 50}], "width": 120, "height": 40, "fill": {"kind": "radialGradient", "id": "rg", "stops": [{"offset": 0, "color": "#fff"}, {"offset": 1, "color": "#000"}]}},
				{"kind": "cubicBezier", "id": "cb", "p0": [0, 0], "p1": {"x": 20, "y": 40}, "p2": [80, 40], "p3": [100, 0]},
				{"kind": "line", "id": "ln", "x1": 0, "y1": 0, "x2": 100, "y2": 10},
				{"kind": "svg", "id": "raw", "markup": "<circle cx='10' cy='10' r='5'/>"}
			]
		}
	}`
	spec, isScript, err := ValidateSource(raw)
	if err != nil || isScript || spec == nil {
		t.Fatalf("ValidateSource JSON failed: isScript=%v err=%v", isScript, err)
	}
	svg, err := EvaluateFrame(spec, 0.5, false)
	if err != nil {
		t.Fatalf("EvaluateFrame: %v", err)
	}
	for _, want := range []string{"<linearGradient", "<radialGradient", "<mask", "<clipPath", `data-dolly-id="cb"`, `data-dolly-id="ln"`} {
		if !strings.Contains(svg, want) {
			t.Fatalf("expected %q in SVG output", want)
		}
	}
}

func TestFlexLayoutAllJustifyAndAlignModes(t *testing.T) {
	for _, justify := range []FlexJustify{JustifyStart, JustifyCenter, JustifyEnd, JustifySpaceBetween, JustifySpaceAround} {
		for _, align := range []FlexAlign{AlignStart, AlignCenter, AlignEnd, AlignStretch} {
			node := &DollyNode{
				Kind:      "layout",
				Direction: FlexRow,
				Gap:       new(8.0),
				Justify:   justify,
				Align:     string(align),
				Children: []DollyNode{
					{Kind: "rect", Width: new(40.0), Height: new(20.0)},
					{Kind: "rect", Width: new(60.0), Height: new(30.0)},
				},
			}
			boxes := ComputeFlexChildren(node, 300, 100, nil, 0)
			if len(boxes) != 2 {
				t.Fatalf("expected 2 boxes for %s/%s", justify, align)
			}
			if boxes[1].X < boxes[0].X+boxes[0].W-1e-6 {
				t.Fatalf("overlapping row boxes for %s/%s: %+v", justify, align, boxes)
			}
			if align == AlignStretch && math.Abs(boxes[0].H-100) > 1e-6 {
				t.Fatalf("AlignStretch should stretch height to 100, got %f", boxes[0].H)
			}
		}
	}
}

func TestTrackTimelineSpringAndOutOfOrderInsertAndEvalSince(t *testing.T) {
	var tl TrackTimeline
	tl.Record(TrackKeyMeta{Time: 2.0, Kind: TrackKeySpring, Duration: 1.0, Mass: 1, Stiffness: 180, Damping: 18})
	tl.Record(TrackKeyMeta{Time: 0.5, Kind: TrackKeySet})
	tl.Record(TrackKeyMeta{Time: 1.0, Kind: TrackKeyUnset})

	if q := tl.EvalSince(0.1, 0.2, false); !q.Skip {
		t.Fatalf("expected skip before first keyframe")
	}
	if q := tl.EvalAt(2.3); q.Mode != EvalBlend || q.Weight <= 0 || q.Weight > 1.5 {
		t.Fatalf("unexpected spring track eval at 2.3: %+v", q)
	}
	if q := tl.EvalSince(5.0, 4.0, false); !q.Skip || q.Weight != 1.0 {
		t.Fatalf("expected settled skip after settleTime, got %+v", q)
	}
	if q := tl.EvalSince(5.0, 4.0, true); q.Skip {
		t.Fatalf("dirty=true must force evaluation")
	}
}

func TestEvaluateTrackAtOverridesInlineAnimNumber(t *testing.T) {
	tr := DollyTrack{
		Target:   "box",
		Property: "x",
		Keyframes: []Keyframe{
			{T: 0, Value: 10, Ease: EaseLinear},
			{T: 1, Value: 110},
		},
	}
	if got := EvaluateTrackAt(tr, 0.5); math.Abs(got-60) > 1e-6 {
		t.Fatalf("EvaluateTrackAt(0.5) = %f, want 60", got)
	}
	spec := &DollySceneSpec{
		Width:  new(200.0),
		Height: new(100.0),
		Tracks: []DollyTrack{tr},
		Root: DollyNode{
			Kind: "node",
			Children: []DollyNode{
				{Kind: "rect", ID: "box", X: StaticNum(999), Width: new(40.0), Height: new(40.0)},
			},
		},
	}
	nodes := InspectScene(spec, 0.5, false)
	if len(nodes) != 2 || math.Abs(nodes[1].Bounds.X-60) > 1e-6 {
		t.Fatalf("track should override inline X=999 -> 60, got %+v", nodes)
	}
}

func TestThemeColorsDarkAndLightCSSVarResolution(t *testing.T) {
	light := NewThemeColors(false)
	dark := NewThemeColors(true)
	if light.ResolveCSSVar("var(--vv-accent)") == dark.ResolveCSSVar("var(--vv-accent)") {
		t.Fatalf("expected distinct light/dark --vv-accent tokens")
	}
	if got := light.ResolveCSSVar("#123456"); got != "#123456" {
		t.Fatalf("non-var color should pass through unchanged: %q", got)
	}
}

func TestDetectUnsupported3DOrMetalAllowsHexColors(t *testing.T) {
	if tok, bad := DetectUnsupported3DOrMetal(`{"fill": "#3d4e5f"}`); bad {
		t.Fatalf("hex color #3d4e5f should not trigger 3D rejection, got %q", tok)
	}
	for _, src := range []string{`new Node3D()`, `useMetalShader()`, `videoToolboxEncode()`, `mesh.draw()`} {
		if _, bad := DetectUnsupported3DOrMetal(src); !bad {
			t.Fatalf("expected 3D/Metal rejection for %q", src)
		}
	}
}

func TestInspectSourceJSONAndScriptMetadata(t *testing.T) {
	ctx := context.Background()
	jsonInsp, err := InspectSource(ctx, `{"width":400,"height":200,"duration":4,"root":{"kind":"rect","id":"a"}}`, 0, false)
	if err != nil || jsonInsp.SourceKind != "json" || jsonInsp.Width != 400 || jsonInsp.DurationSecs != 4 {
		t.Fatalf("unexpected JSON inspection: %+v err=%v", jsonInsp, err)
	}
	jsInsp, err := InspectSource(ctx, `scene(({ rect }) => rect({ id: "b", width: 80, height: 40 }))`, 0, true)
	if err != nil || jsInsp.SourceKind != "script" || len(jsInsp.PosterSHA256) != 64 {
		t.Fatalf("unexpected script inspection: %+v err=%v", jsInsp, err)
	}
}

func TestApplyFilmGrainDeterminismBySeed(t *testing.T) {
	mk := func() *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, 24, 24))
		for i := 0; i < len(img.Pix); i += 4 {
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 120, 120, 120, 255
		}
		return img
	}
	a, b, c := mk(), mk(), mk()
	ApplyFilmGrainRGBA(a, 0.3, 42)
	ApplyFilmGrainRGBA(b, 0.3, 42)
	ApplyFilmGrainRGBA(c, 0.3, 43)
	if string(a.Pix) != string(b.Pix) {
		t.Fatalf("same seed film grain must be deterministic")
	}
	if string(a.Pix) == string(c.Pix) {
		t.Fatalf("different seeds should produce distinct grain patterns")
	}
}

func TestApplyBloomBrightensNeighbors(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i+3] = 255
	}
	img.SetRGBA(8, 8, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	ApplyBloomRGBA(img, 200, 2, 1.0)
	if img.RGBAAt(7, 8).R == 0 {
		t.Fatalf("expected bloom glow to bleed into neighbor pixel (7,8)")
	}
}
