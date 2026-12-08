package telemetry

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/kit/core"
)

// DefaultTimelineCapacity is the default bounded event ring size for Timeline.
const DefaultTimelineCapacity = 8192

type traceArg struct {
	Key string
	Val any
}

type traceEvent struct {
	Name string          `json:"name"`
	Cat  string          `json:"cat,omitempty"`
	Ph   string          `json:"ph"`
	Ts   uint64          `json:"ts,omitempty"`
	Dur  *uint64         `json:"dur,omitempty"`
	Pid  int             `json:"pid"`
	Tid  uint64          `json:"tid"`
	Args json.RawMessage `json:"args,omitempty"`
}

// Timeline is a cross-goroutine Perfetto / Chrome Trace JSON recorder.
// When disabled, Span / Mark / Counter pay a single atomic load and perform zero allocations.
type Timeline struct {
	enabled  atomic.Bool
	origin   time.Time
	pid      int
	mu       sync.Mutex
	capacity int
	events   []traceEvent
}

// NewTimeline creates a Timeline with bounded event capacity.
func NewTimeline(capacity int, enabled bool) *Timeline {
	if capacity < 16 {
		capacity = 16
	}
	tl := &Timeline{
		origin:   time.Now(), //ward:allow time-now
		pid:      os.Getpid(),
		capacity: capacity,
		events:   make([]traceEvent, 0, min(capacity, 1024)),
	}
	tl.enabled.Store(enabled)
	return tl
}

// IsEnabled reports whether timeline capture is currently active.
func (t *Timeline) IsEnabled() bool {
	return t != nil && t.enabled.Load()
}

// SetEnabled toggles timeline capture atomically.
func (t *Timeline) SetEnabled(enabled bool) {
	if t != nil {
		t.enabled.Store(enabled)
	}
}

// NowUS returns elapsed microseconds since the timeline origin.
func (t *Timeline) NowUS() uint64 {
	d := time.Since(t.origin)
	if d < 0 {
		return 0
	}
	return uint64(d.Microseconds())
}

// SpanGuard records a complete ("X") Perfetto span when End() is called (typically via defer).
type SpanGuard struct {
	timeline *Timeline
	cat      string
	name     string
	startUS  uint64
	active   bool
	attrs    []slog.Attr
}

// Span begins a traced span. Call defer g.End() to record completion.
func (t *Timeline) Span(cat, name string, attrs ...slog.Attr) SpanGuard {
	if !t.IsEnabled() {
		return SpanGuard{}
	}
	return SpanGuard{
		timeline: t,
		cat:      cat,
		name:     name,
		startUS:  t.NowUS(),
		active:   true,
		attrs:    attrs,
	}
}

// End finalizes the span and appends it to the timeline if active.
func (g *SpanGuard) End() {
	if !g.active || g.timeline == nil {
		return
	}
	g.active = false
	endUS := g.timeline.NowUS()
	var dur uint64
	if endUS > g.startUS {
		dur = endUS - g.startUS
	}
	g.timeline.RecordSpan(g.cat, g.name, g.startUS, dur, g.attrs...)
}

// RecordSpan records a completed ("X") span with explicit startUS and durUS.
func (t *Timeline) RecordSpan(cat, name string, startUS, durUS uint64, attrs ...slog.Attr) {
	if !t.IsEnabled() {
		return
	}
	d := durUS
	t.pushEvent(traceEvent{
		Name: name,
		Cat:  cat,
		Ph:   "X",
		Ts:   startUS,
		Dur:  &d,
		Pid:  t.pid,
		Tid:  1,
		Args: encodeRedactedAttrs(attrs),
	})
}

// Mark records an instant ("i") milestone event.
func (t *Timeline) Mark(cat, name string, attrs ...slog.Attr) {
	if !t.IsEnabled() {
		return
	}
	t.pushEvent(traceEvent{
		Name: name,
		Cat:  cat,
		Ph:   "i",
		Ts:   t.NowUS(),
		Pid:  t.pid,
		Tid:  1,
		Args: encodeRedactedAttrs(attrs),
	})
}

// Counter records a numeric counter ("C") track sample.
func (t *Timeline) Counter(cat, name string, value float64) {
	if !t.IsEnabled() {
		return
	}
	args, _ := json.Marshal(struct {
		Value float64 `json:"value"`
	}{Value: value})
	t.pushEvent(traceEvent{
		Name: name,
		Cat:  cat,
		Ph:   "C",
		Ts:   t.NowUS(),
		Pid:  t.pid,
		Tid:  1,
		Args: args,
	})
}

func (t *Timeline) pushEvent(ev traceEvent) {
	t.mu.Lock()
	if len(t.events) >= t.capacity {
		copy(t.events, t.events[1:])
		t.events[len(t.events)-1] = ev
	} else {
		t.events = append(t.events, ev)
	}
	t.mu.Unlock()
}

// EventCount returns the number of buffered events.
func (t *Timeline) EventCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.events)
}

// Clear drops all buffered events.
func (t *Timeline) Clear() {
	t.mu.Lock()
	t.events = t.events[:0]
	t.mu.Unlock()
}

type perfettoEnvelope struct {
	TraceEvents []traceEvent `json:"traceEvents"`
}

// ToPerfettoJSON serializes buffered events into Chrome Trace / Perfetto JSON format.
func (t *Timeline) ToPerfettoJSON() []byte {
	t.mu.Lock()
	snapshot := make([]traceEvent, 0, len(t.events)+1)
	metaArgs, _ := json.Marshal(struct {
		Name string `json:"name"`
	}{Name: "main"})
	snapshot = append(snapshot, traceEvent{
		Name: "thread_name",
		Ph:   "M",
		Pid:  t.pid,
		Tid:  1,
		Args: metaArgs,
	})
	snapshot = append(snapshot, t.events...)
	t.mu.Unlock()

	raw, err := json.Marshal(perfettoEnvelope{TraceEvents: snapshot})
	if err != nil {
		return []byte(`{"traceEvents":[]}`)
	}
	return raw
}

// WritePerfettoFile atomically writes Perfetto JSON to path.
func (t *Timeline) WritePerfettoFile(path string) error {
	return core.WriteAtomic(path, t.ToPerfettoJSON())
}

func encodeRedactedAttrs(attrs []slog.Attr) json.RawMessage {
	if len(attrs) == 0 {
		return nil
	}
	redactor := core.GlobalRedactor()
	out := make(map[string]any, len(attrs)) //ward:allow map-any
	for _, a := range attrs {
		a.Value = a.Value.Resolve()
		if a.Key == "" {
			continue
		}
		if core.IsSensitiveKey(a.Key) {
			out[a.Key] = core.Redacted
			continue
		}
		switch a.Value.Kind() {
		case slog.KindInt64:
			out[a.Key] = a.Value.Int64()
		case slog.KindUint64:
			out[a.Key] = a.Value.Uint64()
		case slog.KindFloat64:
			out[a.Key] = a.Value.Float64()
		case slog.KindBool:
			out[a.Key] = a.Value.Bool()
		default:
			cleaned, _ := redactor.RedactString(a.Value.String())
			out[a.Key] = cleaned
		}
	}
	if len(out) == 0 {
		return nil
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil
	}
	return raw
}

var (
	globalTimelineOnce sync.Once
	globalTimelineInst *Timeline
)

// GlobalTimeline returns the process-wide Perfetto Timeline (disabled by default).
func GlobalTimeline() *Timeline {
	globalTimelineOnce.Do(func() {
		globalTimelineInst = NewTimeline(DefaultTimelineCapacity, false)
	})
	return globalTimelineInst
}

// TimelineHandler bridges slog records into a Timeline as Perfetto instant ("i")
// or duration ("X", when a "duration_us" attribute is present) events.
// When the underlying Timeline is disabled, Enabled returns false with zero allocations.
type TimelineHandler struct {
	timeline *Timeline
	cat      string
	attrs    []slog.Attr
}

// NewTimelineHandler creates a TimelineHandler writing to tl under category cat.
func NewTimelineHandler(tl *Timeline, cat string) *TimelineHandler {
	if tl == nil {
		tl = GlobalTimeline()
	}
	if cat == "" {
		cat = "slog"
	}
	return &TimelineHandler{
		timeline: tl,
		cat:      cat,
	}
}

func (h *TimelineHandler) Enabled(_ context.Context, _ slog.Level) bool {
	return h.timeline.IsEnabled()
}

func (h *TimelineHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	cp := *h
	cp.attrs = append(slices.Clone(h.attrs), attrs...)
	return &cp
}

func (h *TimelineHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	cp := *h
	cp.cat = h.cat + "." + name
	return &cp
}

func (h *TimelineHandler) Handle(_ context.Context, r slog.Record) error {
	if !h.timeline.IsEnabled() {
		return nil
	}
	attrs := make([]slog.Attr, 0, len(h.attrs)+r.NumAttrs())
	attrs = append(attrs, h.attrs...)
	var durUS uint64
	hasDur := false
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "duration_us" {
			v := a.Value.Resolve()
			if v.Kind() == slog.KindInt64 && v.Int64() >= 0 {
				durUS = uint64(v.Int64())
				hasDur = true
			} else if v.Kind() == slog.KindUint64 {
				durUS = v.Uint64()
				hasDur = true
			}
		}
		attrs = append(attrs, a)
		return true
	})
	if hasDur {
		end := h.timeline.NowUS()
		var start uint64
		if end > durUS {
			start = end - durUS
		}
		h.timeline.RecordSpan(h.cat, r.Message, start, durUS, attrs...)
	} else {
		h.timeline.Mark(h.cat, r.Message, attrs...)
	}
	return nil
}
