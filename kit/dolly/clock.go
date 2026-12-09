package dolly

import (
	"fmt"
	"math"
	"slices"
	"sync"
	"time"
)

// SceneBand describes the time span of a single project scene in seconds.
type SceneBand struct {
	Name     string  `json:"name"`
	Start    float64 `json:"start"`
	Duration float64 `json:"duration"`
}

// End returns the end timestamp of this scene band in seconds.
func (s SceneBand) End() float64 {
	return s.Start + s.Duration
}

// TimeEventCue represents a named cue timestamp in project seconds.
type TimeEventCue struct {
	Name string  `json:"name"`
	T    float64 `json:"t"`
}

// LoopRange is an inclusive frame range [Start, End] for work-area loop playback.
type LoopRange struct {
	Start int64 `json:"start"`
	End   int64 `json:"end"`
}

const (
	maxAudioDriftJumpSecs = 0.5
	audioDriftClampSecs   = 0.04
)

// FrameClock is a monotonic playback transport FSM with loop-range wrapping,
// playback rate scaling, gentle audio drift sync, magnetic snapping, and prefetch windowing.
type FrameClock struct {
	FPS         uint32
	TotalFrames int64
	Frame       int64
	Playing     bool
	LoopEnabled bool
	LoopRange   *LoopRange
	Rate        float64

	anchorTime      time.Time
	anchorMediaSecs float64
	highestFrame    int64
}

// PlaybackClock aliases FrameClock for parity with v/dolly/src/core/clock.rs.
type PlaybackClock = FrameClock

// NewFrameClock constructs a stopped FrameClock at frame 0 with rate 1.0.
func NewFrameClock(fps uint32, totalFrames int64) *FrameClock {
	if fps < 1 {
		fps = 1
	}
	if totalFrames < 1 {
		totalFrames = 1
	}
	return &FrameClock{
		FPS:         fps,
		TotalFrames: totalFrames,
		Rate:        1.0,
		anchorTime:  time.Now(),
	}
}

// Duration returns the total timeline duration in seconds.
func (c *FrameClock) Duration() float64 {
	return float64(c.TotalFrames) / float64(c.FPS)
}

// FrameDuration returns the duration of one frame in seconds.
func (c *FrameClock) FrameDuration() float64 {
	return 1.0 / float64(c.FPS)
}

// FrameTime returns the clamped timestamp in seconds for frame.
func (c *FrameClock) FrameTime(frame int64) float64 {
	clamped := max(int64(0), min(c.TotalFrames-1, frame))
	return float64(clamped) / float64(c.FPS)
}

// MediaTime returns the continuous project time in seconds reached at wall time now.
func (c *FrameClock) MediaTime(now time.Time) float64 {
	if !c.Playing {
		return c.anchorMediaSecs
	}
	elapsed := max(0.0, now.Sub(c.anchorTime).Seconds()) * c.effectiveRate()
	return c.anchorMediaSecs + elapsed
}

func (c *FrameClock) effectiveRate() float64 {
	if !isFinite(c.Rate) || c.Rate <= 0 {
		return 1.0
	}
	return c.Rate
}

// SetRate updates playback speed multiplier (clamped to [0.1, 8.0]) without jumping position.
func (c *FrameClock) SetRate(rate float64, now time.Time) {
	if !isFinite(rate) || rate <= 0 {
		rate = 1.0
	}
	rate = max(0.1, min(8.0, rate))
	if c.Playing {
		c.anchorMediaSecs = c.MediaTime(now)
		c.anchorTime = now
	}
	c.Rate = rate
}

// Play starts playback anchored at time.Now().
func (c *FrameClock) Play() {
	c.PlayAt(time.Now())
}

// PlayAt starts playback anchored at now, wrapping from the start of the active span
// when positioned at or past the end.
func (c *FrameClock) PlayAt(now time.Time) {
	startFrame := c.Frame
	if c.LoopEnabled && c.LoopRange != nil {
		if c.Frame < c.LoopRange.Start || c.Frame >= c.LoopRange.End {
			startFrame = c.LoopRange.Start
		}
	} else if c.Frame >= c.TotalFrames-1 {
		startFrame = 0
	}
	c.Frame = startFrame
	c.highestFrame = startFrame
	c.anchorTime = now
	c.anchorMediaSecs = float64(startFrame) / float64(c.FPS)
	c.Playing = true
}

// Pause halts playback and freezes media time at the current frame.
func (c *FrameClock) Pause() {
	if c.Playing {
		c.anchorMediaSecs = float64(c.Frame) / float64(c.FPS)
		c.Playing = false
	}
}

// SeekFrame seeks to frame (clamped) anchored at time.Now().
func (c *FrameClock) SeekFrame(frame int64) {
	c.SeekAt(frame, time.Now())
}

// SeekAt seeks to frame (clamped to [0, TotalFrames-1]) anchored at now.
func (c *FrameClock) SeekAt(frame int64, now time.Time) {
	clamped := max(int64(0), min(c.TotalFrames-1, frame))
	c.Frame = clamped
	c.highestFrame = clamped
	c.anchorTime = now
	c.anchorMediaSecs = float64(clamped) / float64(c.FPS)
}

// SetLoop configures looping and an optional clamped work-area loop range.
func (c *FrameClock) SetLoop(enabled bool, rng *LoopRange) {
	c.LoopEnabled = enabled
	if rng == nil {
		c.LoopRange = nil
		return
	}
	maxFrame := c.TotalFrames - 1
	a := max(int64(0), min(maxFrame, rng.Start))
	b := max(int64(0), min(maxFrame, rng.End))
	c.LoopRange = &LoopRange{Start: min(a, b), End: max(a, b)}
}

// Step advances the clock to now. Returns (frame, true) when the active frame changed
// (including loop wraps), or (Frame, false) when paused, unchanged, or stopped.
func (c *FrameClock) Step(now time.Time) (int64, bool) {
	if !c.Playing {
		return c.Frame, false
	}
	// 1 ns tolerance absorbs binary64 rounding for non-dyadic frame rates (24/30/60 fps).
	elapsed := max(0.0, now.Sub(c.anchorTime).Seconds())*c.effectiveRate() + 1e-9
	raw := int64(math.Floor((c.anchorMediaSecs + elapsed) * float64(c.FPS)))

	if c.LoopEnabled && c.LoopRange != nil {
		r := *c.LoopRange
		if raw >= r.Start && raw <= r.End && c.highestFrame <= r.End {
			next := max(c.highestFrame, raw)
			c.highestFrame = next
			if next != c.Frame {
				c.Frame = next
				return next, true
			}
			return c.Frame, false
		}
		c.anchorTime = now
		c.anchorMediaSecs = float64(r.Start) / float64(c.FPS)
		c.highestFrame = r.Start
		if c.Frame != r.Start {
			c.Frame = r.Start
			return r.Start, true
		}
		return c.Frame, false
	}

	if raw < c.TotalFrames {
		next := max(c.highestFrame, raw)
		c.highestFrame = next
		if next != c.Frame {
			c.Frame = next
			return next, true
		}
		return c.Frame, false
	}

	if c.LoopEnabled {
		c.anchorTime = now
		c.anchorMediaSecs = 0.0
		c.highestFrame = 0
		if c.Frame != 0 {
			c.Frame = 0
			return 0, true
		}
		return c.Frame, false
	}

	c.Playing = false
	last := c.TotalFrames - 1
	c.highestFrame = last
	c.anchorMediaSecs = float64(last) / float64(c.FPS)
	if c.Frame != last {
		c.Frame = last
		return last, true
	}
	return c.Frame, false
}

// SyncAudioDrift gently nudges the clock anchor toward live audio playback position (±0.04s clamp),
// ignoring sub-deadband jitter or implausible jumps (> 0.5s).
func (c *FrameClock) SyncAudioDrift(audioSeconds float64, now time.Time) {
	if !c.Playing || !isFinite(audioSeconds) || audioSeconds < 0 || audioSeconds >= c.Duration() {
		return
	}
	frameLen := 1.0 / float64(c.FPS)
	if c.LoopEnabled && c.LoopRange != nil {
		rangeStart := float64(c.LoopRange.Start) * frameLen
		rangeEnd := float64(c.LoopRange.End+1) * frameLen
		if audioSeconds < rangeStart-frameLen || audioSeconds > rangeEnd {
			return
		}
	}
	drift := audioSeconds - c.MediaTime(now)
	deadband := max(frameLen*0.5, 0.015)
	if math.Abs(drift) > maxAudioDriftJumpSecs || math.Abs(drift) <= deadband {
		return
	}
	correction := max(-audioDriftClampSecs, min(audioDriftClampSecs, drift))
	c.anchorMediaSecs += correction
}

// SnapFrame magnetically snaps raw to the nearest scene start/end or time event within thresholdFrames.
func (c *FrameClock) SnapFrame(raw int64, scenes []SceneBand, events []TimeEventCue, thresholdFrames int64) int64 {
	maxFrame := c.TotalFrames - 1
	clampedRaw := max(int64(0), min(maxFrame, raw))
	if thresholdFrames <= 0 {
		return clampedRaw
	}
	fps := float64(c.FPS)
	toFrame := func(secs float64) (int64, bool) {
		if !isFinite(secs) {
			return 0, false
		}
		f := int64(math.Round(secs * fps))
		return max(int64(0), min(maxFrame, f)), true
	}

	hasBest := false
	var bestDist, bestFrame int64
	consider := func(cand int64) {
		dist := cand - clampedRaw
		if dist < 0 {
			dist = -dist
		}
		if dist <= thresholdFrames && (!hasBest || dist < bestDist) {
			hasBest = true
			bestDist = dist
			bestFrame = cand
		}
	}

	for _, sc := range scenes {
		if f, ok := toFrame(sc.Start); ok {
			consider(f)
		}
		if f, ok := toFrame(sc.End()); ok {
			consider(f)
		}
	}
	for _, ev := range events {
		if f, ok := toFrame(ev.T); ok {
			consider(f)
		}
	}
	if hasBest {
		return bestFrame
	}
	return clampedRaw
}

// PrefetchWindow returns the ordered lookahead frame indices starting after Frame,
// sized according to PrefetchCapacity and respecting loop wrap boundaries.
func (c *FrameClock) PrefetchWindow(width, height uint32) []int64 {
	capFrames := PrefetchCapacity(width, height, c.Playing)
	out := make([]int64, 0, capFrames)
	start := int64(0)
	end := c.TotalFrames - 1
	if c.LoopEnabled && c.LoopRange != nil {
		start = c.LoopRange.Start
		end = c.LoopRange.End
	}
	cur := c.Frame
	for range capFrames {
		next := cur + 1
		if next > end {
			if c.LoopEnabled {
				next = start
			} else {
				break
			}
		}
		if slices.Contains(out, next) {
			break
		}
		out = append(out, next)
		cur = next
	}
	return out
}

// --- Lookahead Prefetch Buffer ---

const (
	PrefetchMaxPlayingFrames = 6
	PrefetchMaxIdleFrames    = 2
	PrefetchByteBudget       = 96 << 20 // 96 MiB
)

// PrefetchCapacity computes maximum lookahead frames for width x height RGBA frames.
func PrefetchCapacity(width, height uint32, playing bool) int {
	w := max(uint64(1), uint64(width))
	h := max(uint64(1), uint64(height))
	frameBytes := w * h * 4
	byMemory := max(1, int(uint64(PrefetchByteBudget)/frameBytes))
	ceiling := PrefetchMaxIdleFrames
	if playing {
		ceiling = PrefetchMaxPlayingFrames
	}
	return min(ceiling, byMemory)
}

// PrefetchBuffer is a generation-tracked bounded lookahead frame cache keyed by frame index.
type PrefetchBuffer[T any] struct {
	entries    map[int64]T
	order      []int64
	inFlight   map[int64]struct{}
	generation uint64
	Hits       uint64
	Misses     uint64
}

// NewPrefetchBuffer creates an empty PrefetchBuffer.
func NewPrefetchBuffer[T any]() *PrefetchBuffer[T] {
	return &PrefetchBuffer[T]{
		entries:  make(map[int64]T),
		inFlight: make(map[int64]struct{}),
	}
}

func (b *PrefetchBuffer[T]) Generation() uint64      { return b.generation }
func (b *PrefetchBuffer[T]) Len() int                { return len(b.entries) }
func (b *PrefetchBuffer[T]) IsEmpty() bool           { return len(b.entries) == 0 }
func (b *PrefetchBuffer[T]) Indices() []int64        { return append([]int64(nil), b.order...) }
func (b *PrefetchBuffer[T]) Contains(idx int64) bool { _, ok := b.entries[idx]; return ok }

// Get returns the cached frame for idx without consuming it.
func (b *PrefetchBuffer[T]) Get(idx int64) (T, bool) {
	v, ok := b.entries[idx]
	return v, ok
}

// Invalidate bumps generation and drops all cached frames and in-flight claims.
func (b *PrefetchBuffer[T]) Invalidate() {
	b.generation++
	clear(b.entries)
	b.order = b.order[:0]
	clear(b.inFlight)
}

// Take consumes and returns the cached frame for idx, updating Hits/Misses.
func (b *PrefetchBuffer[T]) Take(idx int64) (T, bool) {
	v, ok := b.entries[idx]
	if !ok {
		b.Misses++
		var zero T
		return zero, false
	}
	delete(b.entries, idx)
	b.Hits++
	if pos := slices.Index(b.order, idx); pos >= 0 {
		b.order = slices.Delete(b.order, pos, pos+1)
	}
	return v, true
}

// ClaimNext claims the earliest index in allowed not yet cached or in-flight.
func (b *PrefetchBuffer[T]) ClaimNext(allowed []int64) (int64, uint64, bool) {
	for _, idx := range allowed {
		if _, cached := b.entries[idx]; cached {
			continue
		}
		if _, busy := b.inFlight[idx]; busy {
			continue
		}
		b.inFlight[idx] = struct{}{}
		return idx, b.generation, true
	}
	return 0, b.generation, false
}

// Unclaim releases an in-flight claim when expectedGen matches the current generation.
func (b *PrefetchBuffer[T]) Unclaim(frame int64, expectedGen uint64) {
	if expectedGen == b.generation {
		delete(b.inFlight, frame)
	}
}

// Store stores frame for idx only if expectedGen matches and idx is in allowed, then trims.
func (b *PrefetchBuffer[T]) Store(frame T, idx int64, expectedGen uint64, allowed []int64) bool {
	if expectedGen != b.generation {
		return false
	}
	delete(b.inFlight, idx)
	if !slices.Contains(allowed, idx) {
		return false
	}
	b.entries[idx] = frame
	b.Trim(allowed)
	return true
}

// Trim drops cached frames and in-flight claims outside allowed, ordering Indices() by allowed.
func (b *PrefetchBuffer[T]) Trim(allowed []int64) {
	if len(b.entries) == 0 && len(b.inFlight) == 0 {
		b.order = b.order[:0]
		return
	}
	keep := make(map[int64]struct{}, len(allowed))
	for _, idx := range allowed {
		keep[idx] = struct{}{}
	}
	for k := range b.entries {
		if _, ok := keep[k]; !ok {
			delete(b.entries, k)
		}
	}
	for k := range b.inFlight {
		if _, ok := keep[k]; !ok {
			delete(b.inFlight, k)
		}
	}
	nextOrder := make([]int64, 0, len(b.entries))
	seen := make(map[int64]struct{}, len(b.entries))
	for _, idx := range allowed {
		if _, ok := b.entries[idx]; ok {
			if _, dup := seen[idx]; !dup {
				seen[idx] = struct{}{}
				nextOrder = append(nextOrder, idx)
			}
		}
	}
	b.order = nextOrder
}

// NextMissing returns the earliest index in allowed not yet cached.
func (b *PrefetchBuffer[T]) NextMissing(allowed []int64) (int64, bool) {
	for _, idx := range allowed {
		if _, ok := b.entries[idx]; !ok {
			return idx, true
		}
	}
	return 0, false
}

// --- Bounded Multi-Worker FrameOrder Scheduler ---

// FrameOrder coordinates bounded out-of-order multi-worker frame rendering with ordered delivery.
type FrameOrder[T any] struct {
	workers        int
	block          int
	units          int
	InFlightLimit  int
	urgentHeadroom int

	mu               sync.Mutex
	cond             *sync.Cond
	nextUnit         []int
	available        []int
	waiting          []bool
	drawTimes        []float64
	ready            map[int]T
	releasedAhead    map[int]struct{}
	oldestUnreleased int
	inFlight         int
	peakInFlight     int
	failure          string
	hasFailure       bool
	stopped          bool
}

// NewFrameOrder constructs a bounded FrameOrder scheduler.
func NewFrameOrder[T any](workers, block, units int, maxInFlight *int, subframes int) *FrameOrder[T] {
	workers = max(1, workers)
	block = max(1, block)
	totalQuota := workers * block
	defaultLimit := min(totalQuota, max(workers*3, block))
	limit := defaultLimit
	if maxInFlight != nil {
		limit = *maxInFlight
	}
	inFlightLimit := max(1, min(totalQuota, limit))
	urgentHeadroom := min(block, max(2, subframes))

	nextUnit := make([]int, workers)
	available := make([]int, workers)
	for w := range workers {
		nextUnit[w] = w * block
		available[w] = block
	}
	fo := &FrameOrder[T]{
		workers:        workers,
		block:          block,
		units:          units,
		InFlightLimit:  inFlightLimit,
		urgentHeadroom: urgentHeadroom,
		nextUnit:       nextUnit,
		available:      available,
		waiting:        make([]bool, workers),
		drawTimes:      make([]float64, workers),
		ready:          make(map[int]T),
		releasedAhead:  make(map[int]struct{}),
	}
	fo.cond = sync.NewCond(&fo.mu)
	return fo
}

func (f *FrameOrder[T]) hasEarlierWaiterLocked(unit int) bool {
	for k := range f.workers {
		if f.waiting[k] && f.available[k] > 0 && f.nextUnit[k] < unit {
			return true
		}
	}
	return false
}

func (f *FrameOrder[T]) canReserveLocked(worker int) bool {
	if f.available[worker] == 0 {
		return false
	}
	unit := f.nextUnit[worker]
	if unit < f.oldestUnreleased+f.urgentHeadroom {
		return true
	}
	return f.inFlight < f.InFlightLimit && !f.hasEarlierWaiterLocked(unit)
}

// Next reserves the next unit for worker, blocking until quota/ordering allows or stopped.
func (f *FrameOrder[T]) Next(worker int) (int, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if worker < 0 || worker >= f.workers || f.nextUnit[worker] >= f.units {
		if worker >= 0 && worker < f.workers {
			f.waiting[worker] = false
		}
		return 0, false
	}
	for !f.canReserveLocked(worker) && !f.stopped {
		f.waiting[worker] = true
		if f.inFlight < f.InFlightLimit && f.available[worker] > 0 {
			f.cond.Broadcast()
		}
		f.cond.Wait()
	}
	f.waiting[worker] = false
	if f.stopped {
		return 0, false
	}
	unit := f.nextUnit[worker]
	f.nextUnit[worker]++
	if f.nextUnit[worker]%f.block == 0 {
		f.nextUnit[worker] += (f.workers - 1) * f.block
	}
	f.available[worker]--
	f.inFlight++
	if f.inFlight > f.peakInFlight {
		f.peakInFlight = f.inFlight
	}
	if f.inFlight < f.InFlightLimit {
		f.cond.Broadcast()
	}
	return unit, true
}

// Complete delivers a rendered token for unit. Returns false if stopped.
func (f *FrameOrder[T]) Complete(unit int, token T) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	accepted := !f.stopped
	if accepted {
		f.ready[unit] = token
	}
	f.cond.Broadcast()
	return accepted
}

// Take blocks until unit is ready and removes it in order, or returns an error if stopped/failed.
func (f *FrameOrder[T]) Take(unit int) (T, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for {
		if f.stopped {
			msg := "render stopped"
			if f.hasFailure {
				msg = f.failure
			}
			var zero T
			return zero, &DollyError{Kind: "frame_order", Message: msg}
		}
		if tok, ok := f.ready[unit]; ok {
			delete(f.ready, unit)
			return tok, nil
		}
		f.cond.Wait()
	}
}

// Release frees unit's worker quota slot and advances oldestUnreleased.
func (f *FrameOrder[T]) Release(unit int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.available[(unit/f.block)%f.workers]++
	if f.inFlight > 0 {
		f.inFlight--
	}
	if unit == f.oldestUnreleased {
		next := unit + 1
		for {
			if _, ok := f.releasedAhead[next]; !ok {
				break
			}
			delete(f.releasedAhead, next)
			next++
		}
		f.oldestUnreleased = next
	} else if unit > f.oldestUnreleased {
		f.releasedAhead[unit] = struct{}{}
	}
	f.cond.Broadcast()
}

// Fail records the first failure message, stops scheduling, and wakes all waiters.
func (f *FrameOrder[T]) Fail(msg string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.hasFailure {
		f.failure = msg
		f.hasFailure = true
	}
	f.stopped = true
	f.cond.Broadcast()
}

// Stop halts scheduling and wakes all waiters.
func (f *FrameOrder[T]) Stop() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = true
	f.cond.Broadcast()
}

// RecordDraw accumulates draw seconds for worker.
func (f *FrameOrder[T]) RecordDraw(worker int, seconds float64) float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	if worker >= 0 && worker < len(f.drawTimes) {
		f.drawTimes[worker] += seconds
		return f.drawTimes[worker]
	}
	return 0
}

// DrawingSeconds returns the sum of draw times across all workers.
func (f *FrameOrder[T]) DrawingSeconds() float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	sum := 0.0
	for _, s := range f.drawTimes {
		sum += s
	}
	return sum
}

// MaxObservedInFlight returns peak concurrent in-flight units.
func (f *FrameOrder[T]) MaxObservedInFlight() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.peakInFlight
}

// DrainReady empties and returns any unconsumed ready tokens.
func (f *FrameOrder[T]) DrainReady() []T {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]T, 0, len(f.ready))
	for _, tok := range f.ready {
		out = append(out, tok)
	}
	clear(f.ready)
	return out
}

var _ = fmt.Sprintf
