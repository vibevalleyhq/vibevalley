package telemetry

import (
	"encoding/json"
	"math"
	"slices"
	"sync"

	"vibevalley.dev/vibevalley/kit/core"
)

// DefaultHitchCapacity is the default bounded ring size for HitchRecorder.
const DefaultHitchCapacity = 64

// Round2 rounds v to 2 decimal places.
func Round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// HitchRecord captures one slow frame, stall, or budget overrun.
type HitchRecord struct {
	Seq         uint64          `json:"seq"`
	AtMS        int64           `json:"atMs"`
	Category    string          `json:"category"`
	Name        string          `json:"name"`
	DurationMS  float64         `json:"durationMs"`
	ThresholdMS float64         `json:"thresholdMs"`
	Context     json.RawMessage `json:"context,omitempty"`
}

// HitchRecorder is an always-on L0 black-box ring buffer for slow operations.
type HitchRecorder struct {
	mu       sync.Mutex
	capacity int
	seq      uint64
	clock    core.Clock
	records  []HitchRecord
}

// NewHitchRecorder constructs a HitchRecorder with bounded capacity.
func NewHitchRecorder(capacity int, clock core.Clock) *HitchRecorder {
	if capacity < 1 {
		capacity = 1
	}
	if clock == nil {
		clock = core.DefaultClock()
	}
	return &HitchRecorder{
		capacity: capacity,
		clock:    clock,
		records:  make([]HitchRecord, 0, capacity),
	}
}

// RecordIfSlow records a hitch iff durationMS >= thresholdMS.
// contextFn is invoked only when the threshold is exceeded.
func (r *HitchRecorder) RecordIfSlow(category, name string, durationMS, thresholdMS float64, contextFn func() json.RawMessage) bool {
	if durationMS < thresholdMS {
		return false
	}
	var ctx json.RawMessage
	if contextFn != nil {
		ctx = contextFn()
	}
	r.mu.Lock()
	r.seq++
	rec := HitchRecord{
		Seq:         r.seq,
		AtMS:        r.clock.NowMS(),
		Category:    category,
		Name:        name,
		DurationMS:  Round2(durationMS),
		ThresholdMS: Round2(thresholdMS),
		Context:     ctx,
	}
	if len(r.records) >= r.capacity {
		copy(r.records, r.records[1:])
		r.records[len(r.records)-1] = rec
	} else {
		r.records = append(r.records, rec)
	}
	r.mu.Unlock()
	return true
}

// Snapshot returns a copy of all buffered hitch records.
func (r *HitchRecorder) Snapshot() []HitchRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]HitchRecord, len(r.records))
	copy(out, r.records)
	return out
}

// Since returns buffered records with Seq > afterSeq.
func (r *HitchRecorder) Since(afterSeq uint64) []HitchRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []HitchRecord
	for _, rec := range r.records {
		if rec.Seq > afterSeq {
			out = append(out, rec)
		}
	}
	return out
}

// LatestSeq returns the highest sequence number recorded so far.
func (r *HitchRecorder) LatestSeq() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.seq
}

var (
	globalHitchesOnce sync.Once
	globalHitchesInst *HitchRecorder
)

// GlobalHitches returns the process-wide L0 HitchRecorder.
func GlobalHitches() *HitchRecorder {
	globalHitchesOnce.Do(func() {
		globalHitchesInst = NewHitchRecorder(DefaultHitchCapacity, core.DefaultClock())
	})
	return globalHitchesInst
}

// StatSummary holds percentile and hitch-rate statistics for millisecond latency samples.
type StatSummary struct {
	Count      int     `json:"count"`
	MinMS      float64 `json:"minMs"`
	AvgMS      float64 `json:"avgMs"`
	P50MS      float64 `json:"p50Ms"`
	P95MS      float64 `json:"p95Ms"`
	P99MS      float64 `json:"p99Ms"`
	MaxMS      float64 `json:"maxMs"`
	OnePctLow  float64 `json:"onePctLowFps,omitempty"`
	HitchRatio float64 `json:"hitchRatio"`
}

// SummarizeMS computes percentile summary statistics from raw millisecond samples.
func SummarizeMS(samples []float64, hitchThresholdMS float64) StatSummary {
	if len(samples) == 0 {
		return StatSummary{}
	}
	sorted := slices.Clone(samples)
	slices.Sort(sorted)
	var sum float64
	hitches := 0
	for _, v := range sorted {
		sum += v
		if hitchThresholdMS > 0 && v >= hitchThresholdMS {
			hitches++
		}
	}
	pct := func(p float64) float64 {
		idx := int(math.Ceil(p*float64(len(sorted)))) - 1
		if idx < 0 {
			idx = 0
		}
		if idx >= len(sorted) {
			idx = len(sorted) - 1
		}
		return Round2(sorted[idx])
	}
	p99 := pct(0.99)
	var onePctLow float64
	if p99 > 0 {
		onePctLow = Round2(1000.0 / p99)
	}
	return StatSummary{
		Count:      len(sorted),
		MinMS:      Round2(sorted[0]),
		AvgMS:      Round2(sum / float64(len(sorted))),
		P50MS:      pct(0.50),
		P95MS:      pct(0.95),
		P99MS:      p99,
		MaxMS:      Round2(sorted[len(sorted)-1]),
		OnePctLow:  onePctLow,
		HitchRatio: Round2(float64(hitches) / float64(len(sorted))),
	}
}
