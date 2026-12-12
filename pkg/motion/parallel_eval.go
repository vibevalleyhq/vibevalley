package motion

import (
	"context"
	"fmt"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/MoeForge/moejs"
	"vibevalley.dev/vibevalley/pkg/core"
)

// PrefetchFrame asynchronously pre-warms upcoming timeline image/SVG assets on an isolated
// background moejs runtime without contending on p.evalMu or mutating stateful Metal GPU targets.
func (p *Project) PrefetchFrame(tSecs float64) {
	if p == nil || p.closed.Load() || tSecs < 0 || !p.canParallelizeExport() {
		return
	}
	nowNano := time.Now().UnixNano()
	if nowNano-atomicLoadInt64(&p.lastPrefetchAt) < int64(45*time.Millisecond) {
		return
	}
	if !p.prefetchBusy.CompareAndSwap(0, 1) {
		return
	}
	atomicStoreInt64(&p.lastPrefetchAt, nowNano)
	tg := core.NewTaskGroup(context.Background())
	tg.Go("motion-prefetch-frame", func(ctx context.Context) {
		defer p.prefetchBusy.Store(0)
		if p.closed.Load() || !p.canParallelizeExport() {
			return
		}
		p.prefetchMu.Lock()
		defer p.prefetchMu.Unlock()
		if p.closed.Load() {
			return
		}
		if p.prefetchRT == nil {
			rt, err := p.spawnEvalWorker(ctx)
			if err != nil {
				return
			}
			p.prefetchRT = rt
		}
		dur := p.Stage.Duration
		offsets := [3]float64{0.02, 0.25, 0.65}
		for _, off := range offsets {
			if p.closed.Load() {
				return
			}
			targetT := tSecs + off
			if dur > 0 && targetT > dur {
				targetT = dur
			}
			fr, err := evalReactiveFrameOnRuntime(ctx, p.prefetchRT, targetT, false)
			if err != nil || fr == nil {
				continue
			}
			p.captureFrameLayerDefs(fr)
			if off >= 0.20 && off <= 0.35 {
				p.prewarmFrameAssetsWithLead(fr, targetT-tSecs)
			} else {
				p.prewarmFrameAssetsWithLead(fr, -1)
			}
		}
	})
}

func atomicLoadInt64(addr *int64) int64 {
	return atomic.LoadInt64(addr)
}

func atomicStoreInt64(addr *int64, val int64) {
	atomic.StoreInt64(addr, val)
}

func (p *Project) prewarmFrameAssets(frame *ReactiveFrame) {
	p.prewarmFrameAssetsWithLead(frame, 0)
}

func (p *Project) prewarmFrameAssetsWithLead(frame *ReactiveFrame, leadSecs float64) {
	if p == nil || frame == nil || p.closed.Load() {
		return
	}
	for i := range frame.Layers {
		p.prewarmNodeAssets(frame.Layers[i].Root, leadSecs)
	}
}

func (p *Project) prewarmNodeAssets(n *ReactiveNode, leadSecs float64) {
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

func (p *Project) prewarmCmdAssets(cmds []DrawCmd, leadSecs float64) {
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

func (p *Project) canParallelizeExport() bool {
	if p == nil || p.linkedMod == nil {
		return false
	}
	// Projects that bind stateful GPU pass targets inside JS (__vvGPU*) run on the primary VM
	// so gpuTargetId textures stay 1:1 synchronized with Paint.
	p.assetMu.Lock()
	hasLiveGPU := p.gpuBox != nil && p.gpuBox.host != nil
	p.assetMu.Unlock()
	return !hasLiveGPU
}

func (p *Project) spawnEvalWorker(ctx context.Context) (*moejs.Runtime, error) {
	rt := moejs.NewRuntime(moejs.Options{
		MemoryLimit:        defaultRuntimeMemLim,
		DisableDynamicCode: true,
		TimeZone:           time.UTC,
	})
	installReactiveHostGlobals(rt, p.Dir, nil)
	err := rt.RunContext(ctx, func(rt *moejs.Runtime) error {
		return rt.Load(p.linkedMod)
	})
	if err != nil {
		return nil, err
	}
	return rt, nil
}

type parallelFramePipeline struct {
	tg      *core.TaskGroup
	window  chan struct{}
	results []chan *ReactiveFrame
}

func (p *Project) startParallelExportPipeline(parentCtx context.Context, startSecs, fps float64, totalFrames int) *parallelFramePipeline {
	if totalFrames < 4 || !p.canParallelizeExport() {
		return nil
	}
	// Warm frame 0 on primary runtime first to confirm no lazy GPU pass target was allocated.
	if _, err := p.evalReactiveFrame(startSecs, false); err != nil || !p.canParallelizeExport() {
		return nil
	}

	workers := min(max(2, runtime.NumCPU()), 6, totalFrames)
	tg := core.NewTaskGroup(parentCtx)

	runtimes := make([]*moejs.Runtime, 0, workers)
	for range workers {
		rt, err := p.spawnEvalWorker(tg.Context())
		if err != nil {
			tg.Shutdown(50 * time.Millisecond)
			return nil
		}
		runtimes = append(runtimes, rt)
	}

	results := make([]chan *ReactiveFrame, totalFrames)
	for i := range results {
		results[i] = make(chan *ReactiveFrame, 1)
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

func (pf *parallelFramePipeline) take(frameIdx int) *ReactiveFrame {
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
