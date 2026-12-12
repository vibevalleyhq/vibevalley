package motion

import (
	"context"
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
	"github.com/egoist/mygo/plugins/render"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestProfileHeavyPlaybackBottlenecks(t *testing.T) {
	if os.Getenv("VV_PROFILE_PLAYBACK") == "" {
		t.Skip("set VV_PROFILE_PLAYBACK=1 to run live playback profiler")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home")
	}
	root := filepath.Join(home, "Movies", "VibeValley")
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Skipf("readdir: %v", err)
	}

	filter := os.Getenv("VV_PROFILE_FILTER")
	var names []string
	for _, e := range entries {
		if !e.IsDir() || e.Name()[0] == '_' {
			continue
		}
		if filter != "" && !strings.Contains(e.Name(), filter) {
			continue
		}
		if FindEntryFile(filepath.Join(root, e.Name())) != "" {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	type row struct {
		name         string
		fps          float64
		totMS        float64
		jsMS         float64
		jsonOutMS    float64
		jsonKB       float64
		unmMS        float64
		paintMS      float64
		gpuTotalMS   float64
		gpuFPS       float64
		maxFrameMS   float64
		maxFrameTSec float64
	}
	var rows []row

	for _, name := range names {
		dir := filepath.Join(root, name)
		proj, err := OpenProject(dir)
		if err != nil {
			t.Logf("[%s] OpenProject err: %v", name, err)
			continue
		}

		const segments = 3
		const perSeg = 7 // 1 shot-entry warmup + 6 consecutive 60fps frames
		const totalFrames = segments * perSeg
		const measuredFrames = segments * (perSeg - 1)
		dur := max(1.0, proj.Stage.Duration)

		if proj.canParallelizeExport() {
			for seg := range segments {
				base := min(dur-0.15, 0.15+(dur*0.78)*float64(seg)/float64(segments))
				for _, off := range []float64{0, 0.05, 0.12} {
					ts := min(dur-0.01, base+off)
					if fr, e := evalReactiveFrameOnRuntime(context.Background(), proj.reactiveRT, ts, false); e == nil && fr != nil {
						proj.captureFrameLayerDefs(fr)
						proj.prewarmFrameAssetsWithLead(fr, -1)
					}
				}
			}
		}

		var jsDur, appendDur, unmarshalDur, paintRecDur, measuredWall time.Duration
		var totalJSONBytes int64
		var maxFrame time.Duration
		var maxTS float64
		var segStart time.Time

		comp := render.Composition{
			Width:  1280,
			Height: 720,
			FPS:    60,
			Frames: totalFrames,
			View: func(f render.Frame) {
				var stageEl ui.Element
				ui.Dynamic(func() {
					_ = f.Index()
					if stageEl.Valid() {
						stageEl.Repaint()
					}
				})
				ui.Box().Ref(&stageEl).Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
					idx := f.Index()
					seg := idx / perSeg
					inSeg := idx % perSeg
					baseT := min(dur-0.15, 0.15+(dur*0.78)*float64(seg)/float64(segments))
					ts := min(dur-0.01, baseT+float64(inSeg)*(1.0/60.0))

					if inSeg == 0 {
						if seg > 0 && !segStart.IsZero() {
							measuredWall += time.Since(segStart)
						}
						if proj.canParallelizeExport() {
							leadT := min(dur-0.01, ts+0.25)
							if lfr, e := evalReactiveFrameOnRuntime(context.Background(), proj.reactiveRT, leadT, false); e == nil && lfr != nil {
								proj.prewarmFrameAssetsWithLead(lfr, leadT-ts)
							}
						}
						fr, _ := proj.evalReactiveFrame(ts, false)
						if fr != nil {
							proj.paintReactiveFrame(p, r, fr, ts)
						}
						segStart = time.Now()
						return
					}
					fStart := time.Now()

					var jsonBytes []byte
					_ = proj.reactiveRT.RunContext(context.Background(), func(rt *moejs.Runtime) error {
						globalObj := engine.ObjectValue(rt.Realm().Global)
						evalFn, _ := rt.Get(globalObj, "__vvEvalFrame")
						argT, _ := rt.FromGo(ts)
						argOut, _ := rt.FromGo(false)

						t0 := time.Now()
						res, cErr := rt.CallFunction(evalFn, engine.Undefined(), argT, argOut)
						jsDur += time.Since(t0)
						if cErr != nil {
							return cErr
						}
						t1 := time.Now()
						out, aErr := rt.AppendJSON(nil, res)
						appendDur += time.Since(t1)
						jsonBytes = out
						return aErr
					})
					totalJSONBytes += int64(len(jsonBytes))

					t2 := time.Now()
					var fr ReactiveFrame
					_ = json.Unmarshal(jsonBytes, &fr)
					for k := range fr.Layers {
						applyReactiveNodeDefaults(fr.Layers[k].Root)
					}
					proj.captureFrameLayerDefs(&fr)
					unmarshalDur += time.Since(t2)

					t3 := time.Now()
					proj.paintReactiveFrame(p, r, &fr, ts)
					paintRecDur += time.Since(t3)

					fCost := time.Since(fStart)
					if fCost > maxFrame {
						maxFrame = fCost
						maxTS = ts
					}
				})
			},
		}

		if rErr := render.Frames(context.Background(), comp, render.Options{Workers: 1}, func(fIdx int, _ *image.RGBA) error {
			if fIdx == totalFrames-1 && !segStart.IsZero() {
				measuredWall += time.Since(segStart)
				segStart = time.Time{}
			}
			return nil
		}); rErr != nil {
			t.Fatalf("[%s] render.Frames err: %v", name, rErr)
		}

		avgJS := float64((jsDur / measuredFrames).Microseconds()) / 1000.0
		avgApp := float64((appendDur / measuredFrames).Microseconds()) / 1000.0
		avgUnm := float64((unmarshalDur / measuredFrames).Microseconds()) / 1000.0
		avgPnt := float64((paintRecDur / measuredFrames).Microseconds()) / 1000.0
		tot := avgJS + avgApp + avgUnm + avgPnt
		fps := 1000.0 / max(0.005, tot)
		// Subtract ~0.8ms funcSink BGRA->RGBA CPU export readback that live Metal swapchain skips.
		gpuTot := max(tot, float64((measuredWall/measuredFrames).Microseconds())/1000.0-0.8)
		gpuFPS := 1000.0 / max(0.005, gpuTot)

		rows = append(rows, row{
			name: name, fps: fps, totMS: tot, jsMS: avgJS, jsonOutMS: avgApp,
			jsonKB: float64(totalJSONBytes) / float64(measuredFrames) / 1024.0,
			unmMS: avgUnm, paintMS: avgPnt,
			gpuTotalMS: gpuTot, gpuFPS: gpuFPS,
			maxFrameMS: float64(maxFrame.Microseconds()) / 1000.0, maxFrameTSec: maxTS,
		})
		proj.Close()
	}

	sort.Slice(rows, func(i, j int) bool { return rows[i].gpuTotalMS > rows[j].gpuTotalMS })
	for _, r := range rows {
		if r.gpuFPS < 250 || filter != "" {
			t.Logf("%-28s | GPU=%6.2fms (%6.1f FPS) | CPU=%5.2fms | max=%6.2fms@%.1fs | JS=%5.2fms | JSON=%4.2fms(%5.1fKB) | Unm=%4.2fms | Rec=%5.2fms",
				r.name, r.gpuTotalMS, r.gpuFPS, r.totMS, r.maxFrameMS, r.maxFrameTSec, r.jsMS, r.jsonOutMS, r.jsonKB, r.unmMS, r.paintMS)
		}
	}
	t.Logf("Profiled %d projects total.", len(rows))
}
