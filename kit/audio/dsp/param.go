package dsp

import (
	"math"
	"sync"
)

// EventKind classifies an AudioParam automation event.
type EventKind int

const (
	EventSetValue EventKind = iota
	EventLinearRamp
	EventExponentialRamp
	EventSetTarget
)

// AutomationEvent represents a scheduled automation point on an AudioParam timeline.
type AutomationEvent struct {
	Kind         EventKind
	Time         float64
	Value        float64
	TimeConstant float64
}

// AudioParamInner holds the mutable state of an AudioParam.
type AudioParamInner struct {
	DefaultValue     float64
	Events           []AutomationEvent
	HasModulators    bool
	ModulationBuffer []float32
	ModulationCount  int
}

// NewAudioParamInner creates a new AudioParamInner initialized to defaultValue.
func NewAudioParamInner(defaultValue float64) AudioParamInner {
	return AudioParamInner{
		DefaultValue: defaultValue,
	}
}

// SetValue schedules a SetValue event at t = 0.
func (p *AudioParamInner) SetValue(v float64) {
	p.SetValueAtTime(v, 0.0)
}

// SetValueAtTime schedules an abrupt value change at time.
func (p *AudioParamInner) SetValueAtTime(value, time float64) {
	p.insert(AutomationEvent{Kind: EventSetValue, Time: time, Value: value})
}

// LinearRampToValueAtTime schedules a linear ramp ending at endTime.
func (p *AudioParamInner) LinearRampToValueAtTime(value, endTime float64) {
	p.seedIfEmpty()
	p.insert(AutomationEvent{Kind: EventLinearRamp, Time: endTime, Value: value})
}

// ExponentialRampToValueAtTime schedules an exponential ramp ending at endTime.
func (p *AudioParamInner) ExponentialRampToValueAtTime(value, endTime float64) {
	p.seedIfEmpty()
	p.insert(AutomationEvent{Kind: EventExponentialRamp, Time: endTime, Value: value})
}

// SetTargetAtTime schedules an exponential approach toward target starting at startTime.
func (p *AudioParamInner) SetTargetAtTime(target, startTime, timeConstant float64) {
	p.insert(AutomationEvent{Kind: EventSetTarget, Time: startTime, Value: target, TimeConstant: timeConstant})
}

// IsConstant reports whether there are no scheduled events and no modulators.
func (p *AudioParamInner) IsConstant() bool {
	return len(p.Events) == 0 && !p.HasModulators
}

// IsEffectivelyConstant reports whether the parameter has a single unchanging value for all t >= 0.
func (p *AudioParamInner) IsEffectivelyConstant() bool {
	if p.HasModulators {
		return false
	}
	if len(p.Events) == 0 {
		return true
	}
	return len(p.Events) == 1 && p.Events[0].Kind == EventSetValue && p.Events[0].Time <= 0.0
}

// ConstantValueRaw returns the first event's value, or DefaultValue if empty.
func (p *AudioParamInner) ConstantValueRaw() float64 {
	if len(p.Events) == 0 {
		return p.DefaultValue
	}
	return p.Events[0].Value
}

func (p *AudioParamInner) seedIfEmpty() {
	if len(p.Events) == 0 {
		p.Events = append(p.Events, AutomationEvent{Kind: EventSetValue, Time: 0.0, Value: p.DefaultValue})
	}
}

func (p *AudioParamInner) insert(e AutomationEvent) {
	i := len(p.Events)
	for i > 0 && p.Events[i-1].Time > e.Time {
		i--
	}
	p.Events = append(p.Events, AutomationEvent{})
	copy(p.Events[i+1:], p.Events[i:])
	p.Events[i] = e
}

func (p *AudioParamInner) valueAt(i int) float64 {
	switch p.Events[i].Kind {
	case EventSetValue, EventLinearRamp, EventExponentialRamp:
		return p.Events[i].Value
	default:
		return p.valueJustBefore(i)
	}
}

func (p *AudioParamInner) valueJustBefore(i int) float64 {
	if i == 0 {
		return p.DefaultValue
	}
	prev := p.Events[i-1]
	switch prev.Kind {
	case EventSetValue, EventLinearRamp, EventExponentialRamp:
		return prev.Value
	default:
		v0 := p.valueJustBefore(i - 1)
		dt := p.Events[i].Time - prev.Time
		if prev.TimeConstant > 0.0 {
			return prev.Value + (v0-prev.Value)*math.Exp(-dt/prev.TimeConstant)
		}
		return prev.Value
	}
}

func (p *AudioParamInner) setTargetValue(i int, t float64) float64 {
	e := p.Events[i]
	v0 := p.valueJustBefore(i)
	if e.TimeConstant <= 0.0 {
		return e.Value
	}
	return e.Value + (v0-e.Value)*math.Exp(-(t-e.Time)/e.TimeConstant)
}

func (p *AudioParamInner) segmentIndex(t float64) int {
	last := len(p.Events) - 1
	if t >= p.Events[last].Time {
		return last
	}
	lo := 0
	hi := last
	pos := 0
	for lo <= hi {
		mid := (lo + hi) >> 1
		if p.Events[mid].Time <= t {
			pos = mid
			lo = mid + 1
		} else {
			if mid == 0 {
				break
			}
			hi = mid - 1
		}
	}
	return pos
}

// ComputedValue evaluates the automation curve at time t in seconds.
func (p *AudioParamInner) ComputedValue(t float64) float64 {
	if len(p.Events) == 0 || t < p.Events[0].Time {
		return p.DefaultValue
	}
	pos := p.segmentIndex(t)
	if pos == len(p.Events)-1 {
		e := p.Events[pos]
		switch e.Kind {
		case EventSetValue, EventLinearRamp, EventExponentialRamp:
			return e.Value
		default:
			return p.setTargetValue(pos, t)
		}
	}
	next := p.Events[pos+1]
	if next.Kind == EventLinearRamp || next.Kind == EventExponentialRamp {
		t0 := p.Events[pos].Time
		v0 := p.valueAt(pos)
		t1 := next.Time
		v1 := next.Value
		if t >= t1 {
			return v1
		}
		frac := 1.0
		if t1 > t0 {
			frac = (t - t0) / (t1 - t0)
		}
		if next.Kind == EventLinearRamp {
			return v0 + (v1-v0)*frac
		}
		if v0 == 0.0 || (v0 < 0.0) != (v1 < 0.0) {
			return v0
		}
		return v0 * math.Pow(v1/v0, frac)
	}
	switch p.Events[pos].Kind {
	case EventSetValue, EventLinearRamp, EventExponentialRamp:
		return p.Events[pos].Value
	default:
		return p.setTargetValue(pos, t)
	}
}

// Render evaluates len(out) samples starting at t0 at sampleRate into out.
func (p *AudioParamInner) Render(t0, sampleRate float64, out []float32) {
	if len(out) == 0 {
		return
	}
	eval := NewParamEvaluatorFromInner(p, nil)
	eval.Render(t0, len(out), sampleRate, out)
}

// AudioParam is a thread-safe handle to an automated Web Audio parameter.
type AudioParam struct {
	mu    sync.Mutex
	inner AudioParamInner
}

// NewAudioParam constructs an AudioParam initialized to defaultValue.
func NewAudioParam(defaultValue float64) *AudioParam {
	return &AudioParam{
		inner: NewAudioParamInner(defaultValue),
	}
}

// DefaultValue returns the parameter's initial default value.
func (p *AudioParam) DefaultValue() float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.inner.DefaultValue
}

// SetValue sets the parameter value at t = 0.
func (p *AudioParam) SetValue(v float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.inner.SetValue(v)
}

// SetValueAtTime schedules an abrupt value change at time.
func (p *AudioParam) SetValueAtTime(value, time float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.inner.SetValueAtTime(value, time)
}

// LinearRampToValueAtTime schedules a linear ramp ending at endTime.
func (p *AudioParam) LinearRampToValueAtTime(value, endTime float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.inner.LinearRampToValueAtTime(value, endTime)
}

// ExponentialRampToValueAtTime schedules an exponential ramp ending at endTime.
func (p *AudioParam) ExponentialRampToValueAtTime(value, endTime float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.inner.ExponentialRampToValueAtTime(value, endTime)
}

// SetTargetAtTime schedules an exponential approach toward target starting at startTime.
func (p *AudioParam) SetTargetAtTime(target, startTime, timeConstant float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.inner.SetTargetAtTime(target, startTime, timeConstant)
}

// ComputedValue returns the parameter value at time at.
func (p *AudioParam) ComputedValue(at float64) float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.inner.ComputedValue(at)
}

// IsConstant reports whether the parameter has no automation events and no modulators.
func (p *AudioParam) IsConstant() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.inner.IsConstant()
}

// SetHasModulators records whether audio-rate modulators are connected to this parameter.
func (p *AudioParam) SetHasModulators(has bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.inner.HasModulators = has
}

// Render evaluates len(out) samples starting at t0 into out.
func (p *AudioParam) Render(t0, sampleRate float64, out []float32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.inner.Render(t0, sampleRate, out)
}

// MakeEvaluator snapshots the AudioParam into a monotonic ParamEvaluator for one render pass.
func (p *AudioParam) MakeEvaluator(maxQuantum int) ParamEvaluator {
	p.mu.Lock()
	defer p.mu.Unlock()
	var modBuf []float32
	if p.inner.HasModulators && maxQuantum > 0 {
		modBuf = make([]float32, maxQuantum)
	}
	return NewParamEvaluatorFromInner(&p.inner, modBuf)
}

// ParamEvaluator is a snapshot of an AudioParam for one offline render pass,
// featuring a monotonic segment cursor and inline modulation buffer.
type ParamEvaluator struct {
	DefaultValue     float64
	Events           []AutomationEvent
	IsStaticConstant bool
	StaticValue      float64
	HasModulators    bool
	ModulationBuffer []float32
	ModulationCount  int
	Cursor           int
}

// NewParamEvaluatorFromInner builds a ParamEvaluator snapshot from an AudioParamInner.
func NewParamEvaluatorFromInner(inner *AudioParamInner, modulationBuffer []float32) ParamEvaluator {
	eventsCopy := make([]AutomationEvent, len(inner.Events))
	copy(eventsCopy, inner.Events)
	return ParamEvaluator{
		DefaultValue:     inner.DefaultValue,
		Events:           eventsCopy,
		IsStaticConstant: inner.IsEffectivelyConstant(),
		StaticValue:      inner.ConstantValueRaw(),
		HasModulators:    inner.HasModulators,
		ModulationBuffer: modulationBuffer,
	}
}

// ClearModulation zeroes the modulation buffer for count samples.
func (e *ParamEvaluator) ClearModulation(count int) {
	e.ModulationCount = count
	if len(e.ModulationBuffer) < count {
		e.ModulationBuffer = make([]float32, count)
	}
	clear(e.ModulationBuffer[:count])
}

// AddModulationPlanar downmixes planar channels and adds them to the modulation buffer.
func (e *ParamEvaluator) AddModulationPlanar(base []float32, stride, channels, count int) {
	if count == 0 || channels == 0 {
		return
	}
	d := e.ModulationBuffer[:count]
	if channels == 1 {
		s := base[:count]
		for i := 0; i < count; i++ {
			d[i] += s[i]
		}
	} else if channels == 2 {
		s0 := base[:count]
		s1 := base[stride : stride+count]
		for i := 0; i < count; i++ {
			d[i] += 0.5 * (s0[i] + s1[i])
		}
	} else {
		scale := 1.0 / float32(channels)
		for c := 0; c < channels; c++ {
			s := base[c*stride : c*stride+count]
			for i := 0; i < count; i++ {
				d[i] += s[i] * scale
			}
		}
	}
}

func (e *ParamEvaluator) valueAt(i int) float64 {
	switch e.Events[i].Kind {
	case EventSetValue, EventLinearRamp, EventExponentialRamp:
		return e.Events[i].Value
	default:
		return e.valueJustBefore(i)
	}
}

func (e *ParamEvaluator) valueJustBefore(i int) float64 {
	if i == 0 {
		return e.DefaultValue
	}
	prev := e.Events[i-1]
	switch prev.Kind {
	case EventSetValue, EventLinearRamp, EventExponentialRamp:
		return prev.Value
	default:
		v0 := e.valueJustBefore(i - 1)
		dt := e.Events[i].Time - prev.Time
		if prev.TimeConstant > 0.0 {
			return prev.Value + (v0-prev.Value)*math.Exp(-dt/prev.TimeConstant)
		}
		return prev.Value
	}
}

func (e *ParamEvaluator) advanceCursor(t float64) int {
	last := len(e.Events) - 1
	if t >= e.Events[last].Time {
		e.Cursor = last
		return last
	}
	p := e.Cursor
	if p <= last && e.Events[p].Time <= t {
		for p < last && e.Events[p+1].Time <= t {
			p++
		}
		e.Cursor = p
		return p
	}
	lo := 0
	hi := last
	p = 0
	for lo <= hi {
		mid := (lo + hi) >> 1
		if e.Events[mid].Time <= t {
			p = mid
			lo = mid + 1
		} else {
			if mid == 0 {
				break
			}
			hi = mid - 1
		}
	}
	e.Cursor = p
	return p
}

func (e *ParamEvaluator) computedValue(t float64) float64 {
	if len(e.Events) == 0 || t < e.Events[0].Time {
		return e.DefaultValue
	}
	p := e.advanceCursor(t)
	if p == len(e.Events)-1 {
		ev := e.Events[p]
		switch ev.Kind {
		case EventSetValue, EventLinearRamp, EventExponentialRamp:
			return ev.Value
		default:
			if ev.TimeConstant <= 0.0 {
				return ev.Value
			}
			v0 := e.valueJustBefore(p)
			return ev.Value + (v0-ev.Value)*math.Exp(-(t-ev.Time)/ev.TimeConstant)
		}
	}
	next := e.Events[p+1]
	if next.Kind == EventLinearRamp || next.Kind == EventExponentialRamp {
		t0 := e.Events[p].Time
		v0 := e.valueAt(p)
		t1 := next.Time
		v1 := next.Value
		if t >= t1 {
			return v1
		}
		frac := 1.0
		if t1 > t0 {
			frac = (t - t0) / (t1 - t0)
		}
		if next.Kind == EventLinearRamp {
			return v0 + (v1-v0)*frac
		}
		if v0 == 0.0 || (v0 < 0.0) != (v1 < 0.0) {
			return v0
		}
		return v0 * math.Pow(v1/v0, frac)
	}
	ev := e.Events[p]
	switch ev.Kind {
	case EventSetValue, EventLinearRamp, EventExponentialRamp:
		return ev.Value
	default:
		if ev.TimeConstant <= 0.0 {
			return ev.Value
		}
		v0 := e.valueJustBefore(p)
		return ev.Value + (v0-ev.Value)*math.Exp(-(t-ev.Time)/ev.TimeConstant)
	}
}

// KRateValue evaluates the k-rate value at block start t, including any modulation sample[0].
func (e *ParamEvaluator) KRateValue(t float64) float64 {
	var base float64
	if e.IsStaticConstant {
		base = e.StaticValue
	} else {
		base = e.computedValue(t)
	}
	if e.HasModulators && e.ModulationCount > 0 {
		return base + float64(e.ModulationBuffer[0])
	}
	return base
}

// ConstantValue returns (val, true) when the parameter is guaranteed constant across [t0, t0+(count-1)/sampleRate].
func (e *ParamEvaluator) ConstantValue(t0 float64, count int, sampleRate float64) (float64, bool) {
	if e.IsStaticConstant {
		return e.StaticValue, true
	}
	if e.HasModulators {
		return 0, false
	}
	if len(e.Events) == 0 {
		return e.DefaultValue, true
	}
	tEnd := t0
	if count > 1 {
		tEnd = t0 + float64(count-1)/sampleRate
	}
	if tEnd < e.Events[0].Time {
		return e.DefaultValue, true
	}
	if t0 < e.Events[0].Time {
		return 0, false
	}
	p := e.advanceCursor(t0)
	if p == len(e.Events)-1 {
		ev := e.Events[p]
		switch ev.Kind {
		case EventSetValue, EventLinearRamp, EventExponentialRamp:
			return ev.Value, true
		default:
			if ev.TimeConstant <= 0.0 {
				return ev.Value, true
			}
			return 0, false
		}
	}
	if tEnd >= e.Events[p+1].Time {
		return 0, false
	}
	next := e.Events[p+1]
	if next.Kind == EventLinearRamp || next.Kind == EventExponentialRamp {
		return 0, false
	}
	ev := e.Events[p]
	switch ev.Kind {
	case EventSetValue, EventLinearRamp, EventExponentialRamp:
		return ev.Value, true
	default:
		if ev.TimeConstant <= 0.0 {
			return ev.Value, true
		}
		return 0, false
	}
}

// Render evaluates count samples starting at t0 into dst[:count].
func (e *ParamEvaluator) Render(t0 float64, count int, sampleRate float64, dst []float32) {
	if count == 0 {
		return
	}
	out := dst[:count]
	if e.IsStaticConstant {
		fillF32(out, float32(e.StaticValue))
		return
	}
	if len(e.Events) == 0 {
		fillF32(out, float32(e.DefaultValue))
	} else {
		dt := 1.0 / sampleRate
		tEnd := t0 + float64(count-1)*dt
		if tEnd < e.Events[0].Time {
			fillF32(out, float32(e.DefaultValue))
		} else if t0 >= e.Events[0].Time {
			p := e.advanceCursor(t0)
			if p == len(e.Events)-1 {
				e.renderHoldOrTarget(p, t0, dt, out)
			} else if tEnd < e.Events[p+1].Time {
				next := e.Events[p+1]
				if next.Kind == EventLinearRamp {
					tStart := e.Events[p].Time
					v0 := e.valueAt(p)
					t1 := next.Time
					v1 := next.Value
					if t1 > tStart {
						slope := (v1 - v0) / (t1 - tStart)
						v := v0 + slope*(t0-tStart)
						step := slope * dt
						for i := range out {
							out[i] = float32(v)
							v += step
						}
					} else {
						fillF32(out, float32(v1))
					}
				} else if next.Kind == EventExponentialRamp {
					tStart := e.Events[p].Time
					v0 := e.valueAt(p)
					t1 := next.Time
					v1 := next.Value
					if v0 == 0.0 || (v0 < 0.0) != (v1 < 0.0) {
						fillF32(out, float32(v0))
					} else if t1 > tStart {
						ratio := v1 / v0
						invDur := 1.0 / (t1 - tStart)
						mult := math.Pow(ratio, dt*invDur)
						vStart := v0 * math.Pow(ratio, (t0-tStart)*invDur)
						a0 := vStart
						a1 := a0 * mult
						a2 := a1 * mult
						a3 := a2 * mult
						m2 := mult * mult
						m4 := m2 * m2
						i := 0
						for i+4 <= count {
							out[i] = float32(a0)
							out[i+1] = float32(a1)
							out[i+2] = float32(a2)
							out[i+3] = float32(a3)
							a0 *= m4
							a1 *= m4
							a2 *= m4
							a3 *= m4
							i += 4
						}
						for ; i < count; i++ {
							out[i] = float32(a0)
							a0 *= mult
						}
					} else {
						fillF32(out, float32(v1))
					}
				} else {
					e.renderHoldOrTarget(p, t0, dt, out)
				}
			} else {
				for i := range out {
					out[i] = float32(e.computedValue(t0 + float64(i)*dt))
				}
			}
		} else {
			for i := range out {
				out[i] = float32(e.computedValue(t0 + float64(i)*dt))
			}
		}
	}
	if e.HasModulators && e.ModulationCount >= count {
		for i := 0; i < count; i++ {
			out[i] += e.ModulationBuffer[i]
		}
	}
}

func (e *ParamEvaluator) renderHoldOrTarget(p int, t0, dt float64, out []float32) {
	ev := e.Events[p]
	switch ev.Kind {
	case EventSetValue, EventLinearRamp, EventExponentialRamp:
		fillF32(out, float32(ev.Value))
	default:
		if ev.TimeConstant <= 0.0 {
			fillF32(out, float32(ev.Value))
			return
		}
		v0 := e.valueJustBefore(p)
		target := ev.Value
		decay := math.Exp(-dt / ev.TimeConstant)
		d0 := (v0 - target) * math.Exp(-(t0-ev.Time)/ev.TimeConstant)
		d1 := d0 * decay
		d2 := d1 * decay
		d3 := d2 * decay
		dec2 := decay * decay
		dec4 := dec2 * dec2
		count := len(out)
		i := 0
		for i+4 <= count {
			out[i] = float32(target + d0)
			out[i+1] = float32(target + d1)
			out[i+2] = float32(target + d2)
			out[i+3] = float32(target + d3)
			d0 *= dec4
			d1 *= dec4
			d2 *= dec4
			d3 *= dec4
			i += 4
		}
		for ; i < count; i++ {
			out[i] = float32(target + d0)
			d0 *= decay
		}
	}
}

func fillF32(dst []float32, v float32) {
	for i := range dst {
		dst[i] = v
	}
}
