package motion

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestPaintPlaybackDoesNotStallUIThreadOnHeavyJSFrame(t *testing.T) {
	const src = `import { defineMotion, scene, Box, useTime } from "vv:motion";
export default defineMotion({
  width: 320,
  height: 180,
  fps: 60,
  scenes: [
    scene("heavy", { duration: 2 }, () => {
      const t = useTime();
      let acc = 0;
      if (t > 0.05) {
        const deadline = Date.now() + 55;
        while (Date.now() < deadline) {
          acc = (acc + 1) & 0xffff;
        }
      }
      return <Box id={t > 0.05 ? "late-" + acc : "frame0"} w={120} h={80} fill={t > 0.05 ? "#22cc88" : "#3366ff"} />;
    }),
  ],
});`

	proj, err := CompileProjectSource(context.Background(), t.TempDir(), "project.tsx", src)
	if err != nil {
		t.Fatalf("CompileProjectSource: %v", err)
	}
	defer proj.Close()

	readyCh := make(chan struct{}, 4)
	var curT, nextT float64
	var lastDrawDur time.Duration
	rec := ui.NewRecorder(func() {
		ui.Box().Style(style.Width(320), style.Height(180)).Draw(func(p *ui.Painter, r ui.Rect) {
			start := time.Now()
			proj.PaintPlayback(p, r, curT, nextT, func() {
				select {
				case readyCh <- struct{}{}:
				default:
				}
			})
			lastDrawDur = time.Since(start)
			p.AnimationFrame()
		})
	}, ui.RecorderOptions{Width: 320, Height: 180, Scale: 1})
	defer rec.Close()

	// Warm frame 0 (fast path).
	curT, nextT = 0.0, 0.0
	_ = rec.Frame(0, nil)

	// Request heavy 55ms JS frame: PaintPlayback must yield within its ~2ms budget instead of blocking UI for 55ms.
	curT, nextT = 0.20, 0.22
	_ = rec.Frame(16*time.Millisecond, nil)
	if lastDrawDur >= 35*time.Millisecond {
		t.Fatalf("PaintPlayback blocked UI thread for %v on a 55ms JS frame (want < 35ms)", lastDrawDur)
	}

	// Wait for background worker completion notification, then verify subsequent draw hits cache immediately.
	select {
	case <-readyCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for async PaintPlayback worker completion")
	}

	_ = rec.Frame(80*time.Millisecond, nil)
	if lastDrawDur >= 15*time.Millisecond {
		t.Fatalf("expected warm PaintPlayback cache hit < 15ms, got %v", lastDrawDur)
	}
}

func TestPaintPlaybackConcurrentWithRenderThumbRaceFree(t *testing.T) {
	const src = `import { defineMotion, scene, Box, useTime } from "vv:motion";
export default defineMotion({
  width: 320,
  height: 180,
  fps: 30,
  scenes: [
    scene("fx", { duration: 2 }, () => {
      const t = useTime();
      return (
        <Box w={200} h={100} fill="#ff6644" effect={[{ kind: "blur", radius: 6 }]}>
          <Box w={80} h={40} x={t * 20} fill="#ffffff" />
        </Box>
      );
    }),
  ],
});`

	proj, err := CompileProjectSource(context.Background(), t.TempDir(), "project.tsx", src)
	if err != nil {
		t.Fatalf("CompileProjectSource: %v", err)
	}
	defer proj.Close()

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		var curT float64
		rec := ui.NewRecorder(func() {
			ui.Box().Style(style.Width(320), style.Height(180)).Draw(func(p *ui.Painter, r ui.Rect) {
				proj.PaintPlayback(p, r, curT, curT+1.0/30.0, nil)
				p.AnimationFrame()
			})
		}, ui.RecorderOptions{Width: 320, Height: 180, Scale: 1})
		defer rec.Close()
		for i := range 12 {
			curT = float64(i) / 30.0
			_ = rec.Frame(time.Duration(i)*33*time.Millisecond, nil)
		}
	}()
	go func() {
		defer wg.Done()
		for i := range 4 {
			if _, err := proj.RenderThumb(float64(i)*0.3, 160, 90); err != nil {
				t.Errorf("RenderThumb(%d): %v", i, err)
				return
			}
		}
	}()
	wg.Wait()
}
