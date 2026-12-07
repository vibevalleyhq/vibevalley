// Package telemetry provides domain-agnostic observability and performance instrumentation:
//   - Lock-free enum-indexed atomic metrics (counters, gauges, fixed-bucket latency histograms)
//   - Redacting slog.Handler with size/day-rotating log files and bounded recent-line ring
//   - Cross-thread Perfetto/Chrome Trace Timeline + TimelineHandler (zero-alloc fast path when disabled)
//   - L0 always-on HitchRecorder ring buffer and percentile Baseline summaries
package telemetry

import (
	"sync"
	"sync/atomic"
)

// LatencyBoundsUS defines the 6 fixed latency histogram upper bounds in microseconds:
// <1ms, <5ms, <20ms, <100ms, <500ms, <2s, >=2s.
var LatencyBoundsUS = [6]uint64{1_000, 5_000, 20_000, 100_000, 500_000, 2_000_000}

// CounterID is the compile-time catalog of monotonic counters.
type CounterID int

const (
	CounterRPCTotal CounterID = iota
	CounterRPCErrors
	CounterProjectionRuns
	CounterUIHitches
	CounterFaultsSwallowed
	counterCount
)

// String returns the canonical metric key name for id.
func (id CounterID) String() string {
	switch id {
	case CounterRPCTotal:
		return "rpc.total"
	case CounterRPCErrors:
		return "rpc.errors"
	case CounterProjectionRuns:
		return "projection.runs"
	case CounterUIHitches:
		return "ui.hitches"
	case CounterFaultsSwallowed:
		return "faults.swallowed"
	default:
		return "unknown"
	}
}

func (id CounterID) isBuiltinField() bool {
	return id == CounterRPCTotal || id == CounterRPCErrors || id == CounterProjectionRuns
}

// GaugeID is the compile-time catalog of point-in-time gauges.
type GaugeID int

const (
	GaugeUILiveHostedViews GaugeID = iota
	gaugeCount
)

// String returns the canonical metric key name for id.
func (id GaugeID) String() string {
	switch id {
	case GaugeUILiveHostedViews:
		return "ui.live_hosted_views"
	default:
		return "unknown"
	}
}

// HistogramID is the compile-time catalog of microsecond latency histograms.
type HistogramID int

const (
	HistRPCLatency HistogramID = iota
	HistProjectionLatency
	HistUIResizeToCommit
	HistUIInputToPaint
	HistUIMainThreadHeartbeatDrift
	HistUIHostOpSync
	HistUIShellRender
	HistUIFrameGap
	HistUIRailClickToRoute
	HistUIRouteCommit
	histogramCount
)

// String returns the canonical metric key name for id.
func (id HistogramID) String() string {
	switch id {
	case HistRPCLatency:
		return "rpc.latency"
	case HistProjectionLatency:
		return "projection.latency"
	case HistUIResizeToCommit:
		return "ui.resize_to_commit"
	case HistUIInputToPaint:
		return "ui.input_to_paint"
	case HistUIMainThreadHeartbeatDrift:
		return "ui.main_thread_heartbeat_drift"
	case HistUIHostOpSync:
		return "ui.host_op_sync"
	case HistUIShellRender:
		return "ui.shell_render"
	case HistUIFrameGap:
		return "ui.frame_gap"
	case HistUIRailClickToRoute:
		return "ui.rail_click_to_route"
	case HistUIRouteCommit:
		return "ui.route_commit"
	default:
		return "unknown"
	}
}

func (id HistogramID) isBuiltinField() bool {
	return id == HistRPCLatency || id == HistProjectionLatency
}

// HistogramSnapshot is a point-in-time serializable copy of a LatencyHistogram.
type HistogramSnapshot struct {
	Count    uint64    `json:"count"`
	SumUS    uint64    `json:"sumUs"`
	MaxUS    uint64    `json:"maxUs"`
	BoundsUS [6]uint64 `json:"boundsUs"`
	Buckets  [7]uint64 `json:"buckets"`
}

// LatencyHistogram is a lock-free fixed-bucket microsecond latency histogram.
type LatencyHistogram struct {
	buckets [7]atomic.Uint64
	count   atomic.Uint64
	sumUS   atomic.Uint64
	maxUS   atomic.Uint64
}

// RecordUS records one latency observation in microseconds.
func (h *LatencyHistogram) RecordUS(us uint64) {
	idx := len(LatencyBoundsUS)
	for i, bound := range LatencyBoundsUS {
		if us < bound {
			idx = i
			break
		}
	}
	h.buckets[idx].Add(1)
	h.count.Add(1)
	h.sumUS.Add(us)
	for {
		prev := h.maxUS.Load()
		if us <= prev || h.maxUS.CompareAndSwap(prev, us) {
			break
		}
	}
}

// Snapshot returns a relaxed atomic snapshot of h.
func (h *LatencyHistogram) Snapshot() HistogramSnapshot {
	var b [7]uint64
	for i := range b {
		b[i] = h.buckets[i].Load()
	}
	return HistogramSnapshot{
		Count:    h.count.Load(),
		SumUS:    h.sumUS.Load(),
		MaxUS:    h.maxUS.Load(),
		BoundsUS: LatencyBoundsUS,
		Buckets:  b,
	}
}

// MetricsSnapshot is the serializable snapshot of MetricsRegistry.
type MetricsSnapshot struct {
	RPCTotal          uint64                       `json:"rpcTotal"`
	RPCErrors         uint64                       `json:"rpcErrors"`
	RPCLatency        HistogramSnapshot            `json:"rpcLatency"`
	ProjectionRuns    uint64                       `json:"projectionRuns"`
	ProjectionLatency HistogramSnapshot            `json:"projectionLatency"`
	Latencies         map[string]HistogramSnapshot `json:"latencies,omitempty"`
	Counters          map[string]uint64            `json:"counters,omitempty"`
	Gauges            map[string]int64             `json:"gauges,omitempty"`
}

// MetricsRegistry is a lock-free fixed-array registry indexed directly by enum IDs.
type MetricsRegistry struct {
	counters   [counterCount]atomic.Uint64
	gauges     [gaugeCount]atomic.Int64
	histograms [histogramCount]LatencyHistogram
}

// NewMetricsRegistry creates a zeroed MetricsRegistry.
func NewMetricsRegistry() *MetricsRegistry {
	return &MetricsRegistry{}
}

// RecordRPC records an RPC duration in microseconds and optional error flag.
func (r *MetricsRegistry) RecordRPC(durationUS uint64, isError bool) {
	r.IncCounter(CounterRPCTotal)
	if isError {
		r.IncCounter(CounterRPCErrors)
	}
	r.RecordLatency(HistRPCLatency, durationUS)
}

// RecordProjection records a slice projection run duration in microseconds.
func (r *MetricsRegistry) RecordProjection(durationUS uint64) {
	r.IncCounter(CounterProjectionRuns)
	r.RecordLatency(HistProjectionLatency, durationUS)
}

// RecordLatency records durationUS under histogram id.
func (r *MetricsRegistry) RecordLatency(id HistogramID, durationUS uint64) {
	if id >= 0 && id < histogramCount {
		r.histograms[id].RecordUS(durationUS)
	}
}

// IncCounter increments counter id by 1.
func (r *MetricsRegistry) IncCounter(id CounterID) {
	r.AddCounter(id, 1)
}

// AddCounter increments counter id by delta.
func (r *MetricsRegistry) AddCounter(id CounterID, delta uint64) {
	if id >= 0 && id < counterCount {
		r.counters[id].Add(delta)
	}
}

// SetGauge sets gauge id to value.
func (r *MetricsRegistry) SetGauge(id GaugeID, value int64) {
	if id >= 0 && id < gaugeCount {
		r.gauges[id].Store(value)
	}
}

// Snapshot returns a serializable MetricsSnapshot.
func (r *MetricsRegistry) Snapshot() MetricsSnapshot {
	latencies := make(map[string]HistogramSnapshot)
	for id := HistogramID(0); id < histogramCount; id++ {
		if id.isBuiltinField() {
			continue
		}
		snap := r.histograms[id].Snapshot()
		if snap.Count > 0 {
			latencies[id.String()] = snap
		}
	}
	counters := make(map[string]uint64)
	for id := CounterID(0); id < counterCount; id++ {
		if id.isBuiltinField() {
			continue
		}
		if v := r.counters[id].Load(); v > 0 {
			counters[id.String()] = v
		}
	}
	gauges := make(map[string]int64)
	for id := GaugeID(0); id < gaugeCount; id++ {
		if v := r.gauges[id].Load(); v != 0 {
			gauges[id.String()] = v
		}
	}
	return MetricsSnapshot{
		RPCTotal:          r.counters[CounterRPCTotal].Load(),
		RPCErrors:         r.counters[CounterRPCErrors].Load(),
		RPCLatency:        r.histograms[HistRPCLatency].Snapshot(),
		ProjectionRuns:    r.counters[CounterProjectionRuns].Load(),
		ProjectionLatency: r.histograms[HistProjectionLatency].Snapshot(),
		Latencies:         latencies,
		Counters:          counters,
		Gauges:            gauges,
	}
}

var (
	globalMetricsOnce sync.Once
	globalMetricsInst *MetricsRegistry
)

// GlobalMetrics returns the process-wide lock-free MetricsRegistry.
func GlobalMetrics() *MetricsRegistry {
	globalMetricsOnce.Do(func() {
		globalMetricsInst = NewMetricsRegistry()
	})
	return globalMetricsInst
}
