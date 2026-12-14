package motion

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestPrefetchTimes(t *testing.T) {
	for _, tc := range []struct {
		duration float64
		idle     bool
		want     []float64
	}{
		{1, false, []float64{0.25, 0.02, 0.65}},
		{1, true, []float64{0.25}},
		{0.5, false, []float64{0.25, 0.02, 0.5}},
		{0.1, false, []float64{0.1, 0.02}},
		{0.01, false, []float64{0.01}},
		{0.01, true, []float64{0.01}},
	} {
		times, n := prefetchTimes(0, tc.duration, tc.idle)
		if !slices.Equal(times[:n], tc.want) {
			t.Errorf("duration %g idle %t: got %v, want %v", tc.duration, tc.idle, times[:n], tc.want)
		}
	}
}

func compileLookaheadProject(t *testing.T) *Project {
	t.Helper()
	const src = `import { defineMotion, scene, createLayer, Canvas, useTime } from "vv:motion";
const layer = createLayer(64, 64, (d: any) => {
  for (let i = 0; i < 8; i++) d.fill({ toSpec: () => ({box: [i, 0, 1, 16]}) }, "#ffffff");
});
export default defineMotion({ width: 64, height: 64, fps: 60, scenes: [
  scene("intro", {duration: 2}, () => <Canvas w={64} h={64} draw={(d: any) => {
    d.image(layer);
    const t = useTime();
    if (t > 1.6) throw new Error("frame unavailable");
    if (t >= 1 && t < 1.1) d.group({}, () => d.image("late.svg"));
  }} />),
] });`
	dir := t.TempDir()
	const svg = `<svg width="16" height="16" xmlns="http://www.w3.org/2000/svg"><rect width="16" height="16" fill="#fff"/></svg>`
	if err := os.WriteFile(filepath.Join(dir, "late.svg"), []byte(svg), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := CompileProjectSource(context.Background(), dir, "project.tsx", src)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPlaybackPumpPrefetchesMediaOnlyWhenAdvancing(t *testing.T) {
	p := compileLookaheadProject(t)
	synctest.Test(t, func(t *testing.T) {
		defer p.Close()
		pump := p.ensurePlaybackPump()
		request := func(want, next float64) {
			pump.mu.Lock()
			pump.pending = playbackEvalReq{wantT: want, nextT: next}
			pump.hasPending = true
			pump.mu.Unlock()
			pump.wakeCh <- struct{}{}
			synctest.Wait()
		}
		// Scrubbing and still thumbnails request only the current frame.
		request(.75, .75)
		if p.prefetchRT != nil || p.hasPrefetchMedia() {
			t.Fatal("a still frame started speculative prefetch")
		}
		request(.75, .75+1.0/60)
		if p.bitmaps["late.svg"] == nil {
			t.Fatal("forward playback did not prefetch the image at 1s")
		}
	})
}

func TestPrefetchFrameAdaptiveLookahead(t *testing.T) {
	p := compileLookaheadProject(t)
	defer p.Close()
	synctest.Test(t, func(t *testing.T) {
		// Only the farthest target fails. Incomplete probes cannot establish
		// whether the scene is procedural.
		p.PrefetchFrame(1.1)
		synctest.Wait()
		if p.prefetchIdle || p.hasPrefetchMedia() {
			t.Fatal("incomplete lookahead counted as a successful empty probe")
		}
		time.Sleep(45 * time.Millisecond)
		p.PrefetchFrame(0)
		synctest.Wait()
		if !p.prefetchIdle || p.hasPrefetchMedia() {
			t.Fatal("successful procedural lookahead should enter idle probing")
		}
		if len(p.layerDefOrder) != 0 {
			t.Fatal("prefetch VM occupied the renderer's layer cache")
		}
		first := p.lastPrefetchAt
		time.Sleep(149 * time.Millisecond)
		p.PrefetchFrame(0.75)
		synctest.Wait()
		if p.lastPrefetchAt != first {
			t.Fatal("idle probe ran too early")
		}
		time.Sleep(time.Millisecond)
		p.PrefetchFrame(0.75)
		synctest.Wait()
		if p.prefetchIdle || p.bitmaps["late.svg"] == nil {
			t.Fatal("quarter-second probe missed a dynamically introduced image")
		}
		last := p.lastPrefetchAt
		time.Sleep(45 * time.Millisecond)
		p.PrefetchFrame(0.8)
		synctest.Wait()
		if p.lastPrefetchAt == last {
			t.Fatal("media did not restore normal lookahead")
		}
		time.Sleep(45 * time.Millisecond)
		p.PrefetchFrame(0.85)
		p.Close()
		synctest.Wait()
		if p.prefetchBusy.Load() != 0 || p.prefetchRT != nil || p.hasPrefetchMedia() {
			t.Fatal("prefetch retained resources after project close")
		}
	})
}
