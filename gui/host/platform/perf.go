package platform

import (
	"slices"
	"time"
)

// DefaultHitchThreshold is the frame duration above which a main-thread hitch is recorded.
const defaultHitchThreshold = 50 * time.Millisecond

// NewPerfTrace creates a frame & hitch telemetry ring buffer.
func newPerfTrace(capacity int, hitchThreshold time.Duration) *PerfTrace {
	if capacity <= 0 {
		capacity = 240
	}
	if hitchThreshold <= 0 {
		hitchThreshold = defaultHitchThreshold
	}
	return &PerfTrace{
		hitchThreshold: hitchThreshold,
		frameBuf:       make([]float64, capacity),
		maxHitches:     64,
	}
}

var defaultPerfTrace = newPerfTrace(240, defaultHitchThreshold)

// GlobalPerfTrace returns the process-wide frame & hitch telemetry recorder.
func globalPerfTraceImpl() *PerfTrace {
	return defaultPerfTrace
}

// RecordFrame records one rendered frame duration and emits a HitchEvent when it
// exceeds the hitch threshold.
func (p *PerfTrace) RecordFrame(dur time.Duration, route, activeOp string) {
	if p == nil {
		return
	}
	ms := float64(dur.Microseconds()) / 1000.0
	p.mu.Lock()
	defer p.mu.Unlock()

	p.frameBuf[p.frameHead] = ms
	p.frameHead = (p.frameHead + 1) % len(p.frameBuf)
	if p.frameCount < len(p.frameBuf) {
		p.frameCount++
	}
	p.totalFrames++

	if dur >= p.hitchThreshold {
		p.hitchCount++
		p.hitches = append(p.hitches, HitchEvent{
			TimestampMS: time.Now().UnixMilli(),
			DurationMS:  ms,
			Route:       route,
			ActiveOp:    activeOp,
		})
		if len(p.hitches) > p.maxHitches {
			p.hitches = p.hitches[len(p.hitches)-p.maxHitches:]
		}
	}
}

// Snapshot returns current frame latency percentiles, recent hitches, and live memory footprint.
func (p *PerfTrace) Snapshot() PerfSnapshot {
	p.mu.Lock()
	samples := make([]float64, p.frameCount)
	copy(samples, p.frameBuf[:p.frameCount])
	hitches := make([]HitchEvent, len(p.hitches))
	copy(hitches, p.hitches)
	totalFrames := p.totalFrames
	hitchCount := p.hitchCount
	p.mu.Unlock()

	snap := PerfSnapshot{
		SampleCount: len(samples),
		TotalFrames: totalFrames,
		HitchCount:  hitchCount,
		RecentHitch: hitches,
		Memory:      currentProcessMemory(),
	}
	if len(samples) > 0 {
		slices.Sort(samples)
		snap.P50FrameMS = percentile(samples, 0.50)
		snap.P95FrameMS = percentile(samples, 0.95)
		snap.P99FrameMS = percentile(samples, 0.99)
		snap.MaxFrameMS = samples[len(samples)-1]
	}
	return snap
}

func percentile(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := min(max(int(float64(len(sorted)-1)*q), 0), len(sorted)-1)
	return sorted[idx]
}
