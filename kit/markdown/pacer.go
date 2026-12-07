package markdown

import (
	"time"
	"unicode/utf8"
)

// PacerConfig holds tunable cadence and burst-shaping parameters for Pacer.
type PacerConfig struct {
	// RampInBytes is the initial byte range governed by soft ramp-in speed limiting.
	RampInBytes int
	// RampInMaxBytesPerFrame is the maximum UTF-8 bytes revealed per paced frame during initial ramp-in.
	RampInMaxBytesPerFrame int
	// RampInIntervalMS is the minimum frame interval during ramp-in (ms).
	RampInIntervalMS uint64
	// SteadyIntervalMS is the balanced steady-state interval for typical replies (< 8 KiB).
	SteadyIntervalMS uint64
	// LongDocIntervalMS is the slower balanced interval for medium-long replies (8–24 KiB).
	LongDocIntervalMS uint64
	// HugeDocIntervalMS is the balanced interval for very long reasoning traces (> 24 KiB).
	HugeDocIntervalMS uint64
	// SteadyMaxBytesPerFrame is the maximum UTF-8 bytes revealed per frame during normal steady-state bursts
	// before catch-up scaling.
	SteadyMaxBytesPerFrame int
	// MaxCatchupBytesPerFrame is the upper cap on bytes revealed in a single catch-up frame when a huge burst arrives.
	MaxCatchupBytesPerFrame int
}

// DefaultPacerConfig returns VibeValley's calibrated default stream pacer parameters.
func DefaultPacerConfig() PacerConfig {
	return PacerConfig{
		RampInBytes:             192,
		RampInMaxBytesPerFrame:  32,
		RampInIntervalMS:        24,
		SteadyIntervalMS:        40,
		LongDocIntervalMS:       64,
		HugeDocIntervalMS:       88,
		SteadyMaxBytesPerFrame:  220,
		MaxCatchupBytesPerFrame: 1536,
	}
}

// PacePhase describes the current pacing phase of a Pacer (useful for telemetry and testing).
type PacePhase uint8

const (
	// PhaseRampIn is the initial soft start that caps reveal velocity so opening bursts feel calm and fluid.
	PhaseRampIn PacePhase = iota
	// PhaseSteady is the balanced reading cadence for typical replies (< 8 KiB).
	PhaseSteady
	// PhaseLongDoc is the slightly slower, CPU-flat cadence for long replies (8–24 KiB).
	PhaseLongDoc
	// PhaseHugeDoc is the conservative balanced cadence for very long traces (> 24 KiB).
	PhaseHugeDoc
	// PhaseSettled indicates the stream finished and all bytes are revealed immediately.
	PhaseSettled
)

// String returns the human-readable phase name.
func (p PacePhase) String() string {
	switch p {
	case PhaseRampIn:
		return "rampIn"
	case PhaseSteady:
		return "steady"
	case PhaseLongDoc:
		return "longDoc"
	case PhaseHugeDoc:
		return "hugeDoc"
	case PhaseSettled:
		return "settled"
	default:
		return "unknown"
	}
}

// PaceDecision is the outcome of feeding a new source snapshot at monotonic timestamp nowMS.
type PaceDecision struct {
	// ShouldEmit reports whether the UI / parser should emit a new render frame right now.
	ShouldEmit bool
	// VisibleEnd is the UTF-8 byte boundary up to which source should be revealed (<= len(source)).
	VisibleEnd int
	// BacklogBytes is the remaining buffered bytes still waiting to be smoothly trickled out.
	BacklogBytes int
	// HasNextTick reports whether NextTickInMS holds a scheduled follow-up delay.
	HasNextTick bool
	// NextTickInMS is the suggested delay in ms before the next scheduled trickle tick when HasNextTick is true.
	NextTickInMS uint64
	// Phase is the current pacing phase.
	Phase PacePhase
}

// Pacer is a deterministic 3-phase adaptive burst-absorbing cadence pacer for LLM token streams.
//
// It solves two coupled problems:
//  1. Perceptual smoothness (anti-burst): soft ramp-in caps bytes revealed per frame at the start,
//     then eases into a balanced steady pace that slows gently on very long replies.
//  2. CPU & memory savings: coalesces rapid token deltas into paced frames while still flushing
//     immediately on first token (0ms TTFT) and stream completion (streaming == false).
type Pacer struct {
	config       PacerConfig
	visibleEnd   int
	hasLastEmit  bool
	lastEmitMS   uint64
	totalIngests int
	totalEmits   int
}

// NewPacer constructs a Pacer with the provided config.
func NewPacer(config PacerConfig) *Pacer {
	return &Pacer{config: config}
}

// NewDefaultPacer constructs a Pacer with DefaultPacerConfig().
func NewDefaultPacer() *Pacer {
	return NewPacer(DefaultPacerConfig())
}

// Reset resets the visible reveal cursor and last emit timestamp.
func (p *Pacer) Reset() {
	p.visibleEnd = 0
	p.hasLastEmit = false
	p.lastEmitMS = 0
}

// SeedExisting seeds VisibleEnd when mounting onto an already-populated mid-stream message
// so already-received text appears immediately while future deltas are paced smoothly.
func (p *Pacer) SeedExisting(existingLen int, nowMS uint64) {
	if existingLen > p.config.RampInBytes {
		p.visibleEnd = existingLen
		p.hasLastEmit = true
		p.lastEmitMS = nowMS
	}
}

// VisibleEnd returns the current revealed UTF-8 byte offset.
func (p *Pacer) VisibleEnd() int { return p.visibleEnd }

// TotalIngests returns the total number of Pace calls observed.
func (p *Pacer) TotalIngests() int { return p.totalIngests }

// TotalEmits returns the total number of frames emitted.
func (p *Pacer) TotalEmits() int { return p.totalEmits }

// PhaseAndInterval computes the active pacing phase and target interval (ms) for totalLen bytes.
func (p *Pacer) PhaseAndInterval(totalLen int, streaming bool) (PacePhase, uint64) {
	if !streaming {
		return PhaseSettled, 0
	}
	if p.visibleEnd < p.config.RampInBytes {
		return PhaseRampIn, p.config.RampInIntervalMS
	}
	if totalLen < 8*1024 {
		return PhaseSteady, p.config.SteadyIntervalMS
	}
	if totalLen < 24*1024 {
		return PhaseLongDoc, p.config.LongDocIntervalMS
	}
	return PhaseHugeDoc, p.config.HugeDocIntervalMS
}

// Pace evaluates whether to emit a new visible slice of source at monotonic timestamp nowMS.
//
// Guarantees:
//   - First non-empty token emits immediately (0ms TTFT) with soft burst capping.
//   - Initial burst is smoothed across frames (PhaseRampIn), then transitions to balanced cruise.
//   - Non-streaming (streaming == false) immediately reveals 100% of source.
//   - Returned VisibleEnd is always a valid UTF-8 rune boundary <= len(source).
func (p *Pacer) Pace(source string, streaming bool, nowMS uint64) PaceDecision {
	p.totalIngests++
	totalLen := len(source)

	// Non-append shrink/edit resets visible cursor safely.
	if totalLen < p.visibleEnd {
		p.visibleEnd = 0
		p.hasLastEmit = false
		p.lastEmitMS = 0
	}

	if !streaming {
		changed := p.visibleEnd != totalLen || !p.hasLastEmit
		p.visibleEnd = totalLen
		p.hasLastEmit = true
		p.lastEmitMS = nowMS
		if changed {
			p.totalEmits++
		}
		return PaceDecision{
			ShouldEmit:   changed,
			VisibleEnd:   totalLen,
			BacklogBytes: 0,
			HasNextTick:  false,
			Phase:        PhaseSettled,
		}
	}

	if totalLen == 0 {
		return PaceDecision{
			ShouldEmit:   false,
			VisibleEnd:   0,
			BacklogBytes: 0,
			HasNextTick:  false,
			Phase:        PhaseRampIn,
		}
	}

	backlog := totalLen - p.visibleEnd
	if backlog < 0 {
		backlog = 0
	}
	phase, intervalMS := p.PhaseAndInterval(totalLen, true)

	if backlog == 0 {
		return PaceDecision{
			ShouldEmit:   false,
			VisibleEnd:   p.visibleEnd,
			BacklogBytes: 0,
			HasNextTick:  false,
			Phase:        phase,
		}
	}

	var elapsedMS uint64
	if !p.hasLastEmit {
		elapsedMS = ^uint64(0)
	} else if nowMS >= p.lastEmitMS {
		elapsedMS = nowMS - p.lastEmitMS
	}
	isFirstEmit := !p.hasLastEmit

	if !isFirstEmit && elapsedMS < intervalMS {
		return PaceDecision{
			ShouldEmit:   false,
			VisibleEnd:   p.visibleEnd,
			BacklogBytes: backlog,
			HasNextTick:  true,
			NextTickInMS: intervalMS - elapsedMS,
			Phase:        phase,
		}
	}

	var stepBudget int
	switch phase {
	case PhaseRampIn:
		// Soft start: absorb initial burst gently while keeping TTFT instant.
		// If an enormous backlog (> 2KB) arrives immediately, gently ramp budget up so latency stays bounded.
		if backlog > 2048 {
			stepBudget = clampInt(backlog/6, p.config.RampInMaxBytesPerFrame, 256)
		} else {
			stepBudget = p.config.RampInMaxBytesPerFrame
		}
	case PhaseSteady, PhaseLongDoc, PhaseHugeDoc:
		if backlog <= p.config.SteadyMaxBytesPerFrame {
			stepBudget = backlog
		} else {
			// Proportional burst smoother: spread spikes over ~2-3 frames while bounding lag.
			stepBudget = clampInt(backlog/2, p.config.SteadyMaxBytesPerFrame, p.config.MaxCatchupBytesPerFrame)
		}
	case PhaseSettled:
		stepBudget = backlog
	}

	target := min(p.visibleEnd+stepBudget, totalLen)
	nextEnd := snapUTF8Boundary(source, target)
	finalEnd := min(max(nextEnd, p.visibleEnd), totalLen)
	p.visibleEnd = finalEnd
	p.hasLastEmit = true
	p.lastEmitMS = nowMS
	p.totalEmits++

	remaining := totalLen - finalEnd
	if remaining < 0 {
		remaining = 0
	}
	_, nextInterval := p.PhaseAndInterval(totalLen, true)
	return PaceDecision{
		ShouldEmit:   true,
		VisibleEnd:   finalEnd,
		BacklogBytes: remaining,
		HasNextTick:  remaining > 0,
		NextTickInMS: nextInterval,
		Phase:        phase,
	}
}

// AdaptiveMermaidThrottle returns the adaptive throttle interval for progressive Mermaid re-renders
// scaled by diagram complexity (nodeCount).
func AdaptiveMermaidThrottle(nodeCount int) time.Duration {
	if nodeCount <= 6 {
		return 160 * time.Millisecond
	}
	if nodeCount <= 14 {
		return 240 * time.Millisecond
	}
	return 340 * time.Millisecond
}

func snapUTF8Boundary(s string, idx int) int {
	if idx > len(s) {
		idx = len(s)
	}
	for idx < len(s) && !utf8.RuneStart(s[idx]) {
		idx++
	}
	return idx
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
