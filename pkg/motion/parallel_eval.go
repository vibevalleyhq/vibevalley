package motion

import (
	"context"
	"fmt"
	"runtime"
	"time"

	"github.com/MoeForge/moejs"
	"vibevalley.dev/vibevalley/pkg/core"
)

// PrefetchFrame warms upcoming images and video streams on an isolated runtime.
// The preview thread skips a tick if the primary runtime is evaluating a frame.
func (p *Project) PrefetchFrame(tSecs float64) {
	if p == nil || p.closed.Load() || tSecs < 0 || !p.prefetchBusy.CompareAndSwap(0, 1) {
		return
	}
	// The busy flag owns the schedule until the background pass completes.
	linked := p.schedulePrefetch(time.Now().UnixNano())
	if linked == nil {
		p.prefetchBusy.Store(0)
		return
	}
	tg := core.NewTaskGroup(context.Background())
	tg.Go("motion-prefetch-frame", func(ctx context.Context) {
		defer p.prefetchBusy.Store(0)
		p.prefetchMu.Lock()
		defer p.prefetchMu.Unlock()
		if p.closed.Load() {
			return
		}
		if p.prefetchRT == nil {
			rt, err := p.spawnEvalWorker(ctx, linked)
			if err != nil {
				return
			}
			p.prefetchRT = rt
		}
		times, count := prefetchTimes(tSecs, p.Stage.Duration, p.prefetchIdle)
		success := true
		for i, target := range times[:count] {
			if p.closed.Load() {
				return
			}
			fr, err := evalReactiveFrameOnRuntime(ctx, p.prefetchRT, target, false)
			if err != nil || fr == nil {
				success = false
				continue
			}
			// Layer keys belong to this VM. Walk inline children for assets without
			// storing unused definitions in the primary renderer's bounded cache.
			lead := -1.0
			if i == 0 {
				lead = max(0.0, target-tSecs)
			}
			p.prewarmFrameAssetsWithLead(fr, lead)
		}
		p.prefetchIdle = success && !p.hasPrefetchMedia()
	})
}

func (p *Project) hasPrefetchMedia() bool {
	p.assetMu.Lock()
	defer p.assetMu.Unlock()
	// Both caches are created lazily on the first media request, even on a miss.
	return p.bitmaps != nil || p.videoCache != nil
}

func (p *Project) schedulePrefetch(nowNano int64) *moejs.Module {
	elapsed := time.Duration(nowNano - p.lastPrefetchAt)
	if elapsed < 45*time.Millisecond {
		return nil
	}
	// Keep probing procedural scenes for dynamically introduced media. A first
	// request on the primary renderer also restores full lookahead immediately.
	if p.prefetchIdle && p.hasPrefetchMedia() {
		p.prefetchIdle = false
	}
	if p.prefetchIdle && elapsed < 150*time.Millisecond {
		return nil
	}
	if !p.evalMu.TryLock() {
		return nil
	}
	defer p.evalMu.Unlock()
	linked := p.parallelModuleLocked()
	if linked != nil {
		p.lastPrefetchAt = nowNano
	}
	return linked
}

// The first target also warms video. Keep it when offsets collapse at the end.
func prefetchTimes(t, duration float64, idle bool) ([3]float64, int) {
	times := [3]float64{t + 0.25, t + 0.02, t + 0.65}
	if duration > 0 {
		for i := range times {
			times[i] = min(times[i], duration)
		}
	}
	if idle || times[0] == times[1] {
		return times, 1
	}
	if times[0] == times[2] {
		return times, 2
	}
	return times, len(times)
}

func (p *Project) prewarmFrameAssets(frame *reactiveFrame) {
	p.prewarmFrameAssetsWithLead(frame, 0)
}

func (p *Project) prewarmFrameAssetsWithLead(frame *reactiveFrame, leadSecs float64) {
	if p == nil || frame == nil || p.closed.Load() {
		return
	}
	for i := range frame.Layers {
		p.prewarmNodeAssets(frame.Layers[i].Root, leadSecs)
	}
}

func (p *Project) prewarmNodeAssets(n *reactiveNode, leadSecs float64) {
	if n == nil || p.closed.Load() {
		return
	}
	if n.Src != "" && n.Kind != "video" {
		_ = p.loadCachedBitmap(n.Src, !n.Smoothing && n.Kind == "img")
	}
	if len(n.DrawCmds) > 0 {
		p.prewarmCmdAssets(n.DrawCmds, leadSecs)
	}
	for i := range n.Children {
		p.prewarmNodeAssets(n.Children[i], leadSecs)
	}
}

func (p *Project) prewarmCmdAssets(cmds []drawCmd, leadSecs float64) {
	for i := range cmds {
		if p.closed.Load() {
			return
		}
		c := &cmds[i]
		if c.Op == "image" && c.ImgSrc != "" {
			pixelated := c.Smooth != nil && !*c.Smooth
			_ = p.loadCachedBitmap(c.ImgSrc, pixelated)
		} else if c.Op == "video" && c.ImgSrc != "" && leadSecs >= 0 {
			p.prewarmVideoCmd(c, leadSecs)
		}
		if len(c.Children) > 0 {
			p.prewarmCmdAssets(c.Children, leadSecs)
		}
	}
}

// Hold evalMu while checking the primary VM's lazy GPU host and taking a
// snapshot of the linked module. Close clears the module under the same lock.
func (p *Project) parallelModuleLocked() *moejs.Module {
	if p.closed.Load() || p.linkedMod == nil {
		return nil
	}
	p.assetMu.Lock()
	defer p.assetMu.Unlock()
	if p.gpuBox != nil && p.gpuBox.host != nil {
		return nil
	}
	return p.linkedMod
}

func (p *Project) parallelModule() *moejs.Module {
	if p == nil {
		return nil
	}
	p.evalMu.Lock()
	defer p.evalMu.Unlock()
	return p.parallelModuleLocked()
}

func (p *Project) canParallelizeExport() bool {
	return p.parallelModule() != nil
}

func (p *Project) spawnEvalWorker(ctx context.Context, linked *moejs.Module) (*moejs.Runtime, error) {
	rt := moejs.NewRuntime(moejs.Options{
		MemoryLimit:        defaultRuntimeMemLim,
		DisableDynamicCode: true,
		TimeZone:           time.UTC,
	})
	installReactiveHostGlobals(rt, p.Dir, nil)
	err := rt.RunContext(ctx, func(rt *moejs.Runtime) error {
		return rt.Load(linked)
	})
	if err != nil {
		return nil, err
	}
	return rt, nil
}

type parallelFramePipeline struct {
	tg      *core.TaskGroup
	window  chan struct{}
	results []chan *reactiveFrame
}

func (p *Project) startParallelExportPipeline(parentCtx context.Context, startSecs, fps float64, totalFrames int) *parallelFramePipeline {
	if totalFrames < 4 || !p.canParallelizeExport() {
		return nil
	}
	// Warm frame 0 on primary runtime first to confirm no lazy GPU pass target was allocated.
	if _, err := p.evalReactiveFrame(startSecs, false); err != nil {
		return nil
	}
	linked := p.parallelModule()
	if linked == nil {
		return nil
	}

	workers := min(max(2, runtime.NumCPU()), 6, totalFrames)
	tg := core.NewTaskGroup(parentCtx)

	runtimes := make([]*moejs.Runtime, 0, workers)
	for range workers {
		rt, err := p.spawnEvalWorker(tg.Context(), linked)
		if err != nil {
			tg.Shutdown(50 * time.Millisecond)
			return nil
		}
		runtimes = append(runtimes, rt)
	}

	results := make([]chan *reactiveFrame, totalFrames)
	for i := range results {
		results[i] = make(chan *reactiveFrame, 1)
	}

	// Bounded sliding window semaphore prevents unbounded RAM usage on long 60fps exports.
	window := make(chan struct{}, workers*3)
	jobs := make(chan int, workers*2)

	pipe := &parallelFramePipeline{
		tg:      tg,
		window:  window,
		results: results,
	}

	tg.Go("motion-export-feeder", func(ctx context.Context) {
		defer close(jobs)
		for idx := range totalFrames {
			select {
			case <-ctx.Done():
				return
			case window <- struct{}{}:
			}
			select {
			case <-ctx.Done():
				return
			case jobs <- idx:
			}
		}
	})

	for wi, workerRT := range runtimes {
		rt := workerRT
		tg.Go(fmt.Sprintf("motion-export-worker-%d", wi), func(ctx context.Context) {
			for idx := range jobs {
				if ctx.Err() != nil {
					close(results[idx])
					continue
				}
				tNow := startSecs + float64(idx)/fps
				fr, _ := evalReactiveFrameOnRuntime(ctx, rt, tNow, false)
				p.captureFrameLayerDefs(fr)
				p.prewarmFrameAssets(fr)
				results[idx] <- fr
				close(results[idx])
			}
		})
	}
	return pipe
}

func (pf *parallelFramePipeline) take(frameIdx int) *reactiveFrame {
	if pf == nil || frameIdx < 0 || frameIdx >= len(pf.results) {
		return nil
	}
	fr, ok := <-pf.results[frameIdx]
	if ok || fr != nil {
		select {
		case <-pf.window:
		default:
		}
	}
	return fr
}

func (pf *parallelFramePipeline) close() {
	if pf == nil || pf.tg == nil {
		return
	}
	pf.tg.Shutdown(2 * time.Second)
}
