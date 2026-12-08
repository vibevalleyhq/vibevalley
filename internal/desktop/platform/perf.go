package platform

import (
	"slices"
	"sync"
	"time"
)

// DefaultHitchThreshold is the frame duration above which a main-thread hitch is recorded.
const DefaultHitchThreshold = 50 * time.Millisecond

// HitchEvent records one main-thread stall exceeding the configured hitch threshold.
type HitchEvent struct {
	TimestampMS int64   `json:"timestampMs"`
	DurationMS  float64 `json:"durationMs"`
	Route       string  `json:"route,omitempty"`
	ActiveOp    string  `json:"activeOp,omitempty"`
}

// PerfSnapshot summarizes frame latency percentiles, hitch counts, and recent stalls.
type PerfSnapshot struct {
	SampleCount int                   `json:"sampleCount"`
	TotalFrames uint64                `json:"totalFrames"`
	HitchCount  uint64                `json:"hitchCount"`
	P50FrameMS  float64               `json:"p50FrameMs"`
	P95FrameMS  float64               `json:"p95FrameMs"`
	P99FrameMS  float64               `json:"p99FrameMs"`
	MaxFrameMS  float64               `json:"maxFrameMs"`
	RecentHitch []HitchEvent          `json:"recentHitches,omitempty"`
	Memory      ProcessMemorySnapshot `json:"memory"`
}

// PerfTrace maintains a bounded ring buffer of frame timings and main-thread hitches
// for VDP metrics and DevTools telemetry (mirroring apps/mac/src/platform/perf.rs).
type PerfTrace struct {
	mu             sync.Mutex
	hitchThreshold time.Duration
	frameBuf       []float64
	frameHead      int
	frameCount     int
	totalFrames    uint64
	hitchCount     uint64
	hitches        []HitchEvent
	maxHitches     int
}

// NewPerfTrace creates a frame & hitch telemetry ring buffer.
func NewPerfTrace(capacity int, hitchThreshold time.Duration) *PerfTrace {
	if capacity <= 0 {
		capacity = 240
	}
	if hitchThreshold <= 0 {
		hitchThreshold = DefaultHitchThreshold
	}
	return &PerfTrace{
		hitchThreshold: hitchThreshold,
		frameBuf:       make([]float64, capacity),
		maxHitches:     64,
	}
}

var defaultPerfTrace = NewPerfTrace(240, DefaultHitchThreshold)

// GlobalPerfTrace returns the process-wide frame & hitch telemetry recorder.
func GlobalPerfTrace() *PerfTrace {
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
		Memory:      CurrentProcessMemory(),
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
