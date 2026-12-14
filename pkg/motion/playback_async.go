package motion

import (
	"context"
	"math"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/pkg/core"
)

const (
	liveEvalWaitBudget      = 2 * time.Millisecond
	liveFirstFrameWaitLimit = 35 * time.Millisecond
)

type playbackEvalReq struct {
	wantT   float64
	nextT   float64
	onReady func()
}

type playbackPump struct {
	mu         sync.Mutex
	pending    playbackEvalReq
	hasPending bool
	shownT     float64
	shownFrame *ReactiveFrame
	readyT     float64
	readyFrame *ReactiveFrame
	wakeCh     chan struct{}
	doneCh     chan struct{}
	stopCh     chan struct{}
	stoppedCh  chan struct{}
	closeOnce  sync.Once
	tg         *core.TaskGroup
}

func (p *Project) ensurePlaybackPump() *playbackPump {
	p.playbackMu.Lock()
	defer p.playbackMu.Unlock()
	// Close stops the pump under playbackMu before clearing the runtime.
	if p.closed.Load() || p.reactiveRT == nil {
		return nil
	}
	if p.playback != nil {
		return p.playback
	}
	pump := &playbackPump{
		wakeCh:    make(chan struct{}, 1),
		doneCh:    make(chan struct{}),
		stopCh:    make(chan struct{}),
		stoppedCh: make(chan struct{}),
		tg:        core.NewTaskGroup(context.Background()),
	}
	p.playback = pump
	pump.tg.Go("motion-playback-pump", func(_ context.Context) {
		p.runPlaybackPump(pump)
	})
	return pump
}

func (p *Project) closePlaybackPump() {
	p.playbackMu.Lock()
	pump := p.playback
	p.playback = nil
	p.playbackMu.Unlock()
	if pump == nil {
		return
	}
	pump.closeOnce.Do(func() {
		close(pump.stopCh)
		<-pump.stoppedCh
		if pump.tg != nil {
			_ = pump.tg.Shutdown(time.Second)
		}
	})
}

func (p *Project) runPlaybackPump(pump *playbackPump) {
	defer close(pump.stoppedCh)
	fps := max(1.0, nonZero(p.Stage.FPS, 60))
	halfFrame := 0.45 / fps

	evalOne := func(targetT float64, notify func()) bool {
		if p.closed.Load() || targetT < 0 {
			return false
		}
		fr := p.lookupCachedFrame(targetT, halfFrame, false)
		if fr == nil {
			var err error
			fr, err = p.evalReactiveFrame(targetT, false)
			if err != nil || fr == nil {
				return false
			}
		}
		p.prewarmFrameAssetsWithLead(fr, 0)
		p.predecodeReactiveVideoRGBAs(fr)

		pump.mu.Lock()
		pump.readyT = targetT
		pump.readyFrame = fr
		oldDone := pump.doneCh
		pump.doneCh = make(chan struct{})
		pump.mu.Unlock()
		close(oldDone)
		if notify != nil {
			notify()
		}
		return true
	}

	for {
		select {
		case <-pump.stopCh:
			return
		case <-pump.wakeCh:
		}
		for {
			if p.closed.Load() {
				return
			}
			pump.mu.Lock()
			if !pump.hasPending {
				pump.mu.Unlock()
				break
			}
			req := pump.pending
			pump.hasPending = false
			pump.mu.Unlock()

			ready := evalOne(req.wantT, req.onReady)

			pump.mu.Lock()
			superseded := pump.hasPending
			pump.mu.Unlock()
			if !superseded && req.nextT >= 0 && math.Abs(req.nextT-req.wantT) > halfFrame {
				// Probe farther ahead for upcoming assets only during forward
				// playback. Scrubs and still previews request a single frame.
				if ready && req.nextT > req.wantT {
					p.PrefetchFrame(req.wantT)
				}
				evalOne(req.nextT, nil)
			}
		}
	}
}

func quantizePlaybackTime(tSecs, fps, dur float64) float64 {
	if tSecs <= 0 || math.IsNaN(tSecs) {
		return 0
	}
	if dur > 0 && tSecs > dur {
		tSecs = dur
	}
	return math.Floor(tSecs*fps+1e-6) / fps
}

// PaintPlayback renders live Studio playback or scrubbing without blocking the UI thread
// on heavy JS frame evaluation or cold video seeks. Pre-evaluated lookahead frames hit the
// frame cache in O(1); frames exceeding liveEvalWaitBudget finish asynchronously on the
// background worker while the main thread stays responsive to input events.
func (p *Project) PaintPlayback(painter *ui.Painter, viewport ui.Rect, tSecs, nextTSecs float64, onAsyncReady func()) {
	if p == nil || painter == nil || viewport.W <= 0 || viewport.H <= 0 || p.closed.Load() {
		return
	}
	fps := max(1.0, nonZero(p.Stage.FPS, 60))
	dur := p.Stage.Duration
	qNow := quantizePlaybackTime(tSecs, fps, dur)
	qNext := quantizePlaybackTime(nextTSecs, fps, dur)
	tol := 0.55 / fps

	pump := p.ensurePlaybackPump()
	if pump == nil {
		return
	}

	if cached := p.lookupCachedFrame(qNow, tol, false); cached != nil {
		pump.mu.Lock()
		pump.shownT = qNow
		pump.shownFrame = cached
		if qNext >= 0 && math.Abs(qNext-qNow) > 0.45/fps && p.lookupCachedFrame(qNext, tol, false) == nil {
			pump.pending = playbackEvalReq{wantT: qNext, nextT: quantizePlaybackTime(qNext+1.0/fps, fps, dur)}
			pump.hasPending = true
			select {
			case pump.wakeCh <- struct{}{}:
			default:
			}
		}
		pump.mu.Unlock()
		p.paintReactiveFrameMode(painter, viewport, cached, qNow, true)
		return
	}

	pump.mu.Lock()
	pump.pending = playbackEvalReq{
		wantT:   qNow,
		nextT:   qNext,
		onReady: onAsyncReady,
	}
	pump.hasPending = true
	waitCh := pump.doneCh
	hasShown := pump.shownFrame != nil
	pump.mu.Unlock()

	select {
	case pump.wakeCh <- struct{}{}:
	default:
	}

	budget := liveEvalWaitBudget
	if !hasShown {
		budget = liveFirstFrameWaitLimit
	}
	timer := time.NewTimer(budget)
	select {
	case <-waitCh:
		timer.Stop()
	case <-timer.C:
	case <-pump.stopCh:
		timer.Stop()
		return
	}

	chosen := p.lookupCachedFrame(qNow, tol, false)
	chosenT := qNow
	pump.mu.Lock()
	if chosen != nil {
		pump.shownT = qNow
		pump.shownFrame = chosen
	} else if pump.readyFrame != nil && (pump.shownFrame == nil ||
		(pump.readyFrame != pump.shownFrame &&
			(pump.readyT >= pump.shownT-tol || qNow < pump.shownT-0.05 || math.Abs(pump.readyT-qNow) <= math.Abs(pump.shownT-qNow)))) {
		chosen = pump.readyFrame
		chosenT = pump.readyT
		pump.shownT = chosenT
		pump.shownFrame = chosen
	} else {
		chosen = pump.shownFrame
		chosenT = pump.shownT
	}
	pump.mu.Unlock()

	if chosen != nil {
		p.paintReactiveFrameMode(painter, viewport, chosen, chosenT, true)
	}
}
