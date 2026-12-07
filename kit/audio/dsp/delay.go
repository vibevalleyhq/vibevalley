package dsp

import "math"

const (
	// DefaultMaxDelayTime is the Web Audio default maximum delay in seconds.
	DefaultMaxDelayTime = 1.0
	// MaxAllowedDelayTime is the maximum permitted maxDelayTime in seconds.
	MaxAllowedDelayTime    = 180.0
	cycleMinDelaySamples   = 128.0
)

// DelayNode implements a deterministic ring-buffer delay line with linear fractional-sample
// interpolation and 128-frame cycle breaking support.
type DelayNode struct {
	MaxDelayTime float64
	DelayTime    *AudioParam

	bufferLength     int
	ring             [][]float32
	activeChannels   int
	writeIndex       int
	nonZeroRemaining int
	delayScratch     []float32
}

// NewDelayNode creates a DelayNode with the given maxDelayTime (seconds) and sampleRate.
func NewDelayNode(maxDelayTime, sampleRate float64) *DelayNode {
	maxSamples := max(int(math.Ceil(maxDelayTime*sampleRate)), 1)
	bufLen := max(maxSamples, 128) + 2
	ring := make([][]float32, 2)
	ring[0] = make([]float32, bufLen)
	ring[1] = make([]float32, bufLen)
	return &DelayNode{
		MaxDelayTime:   maxDelayTime,
		DelayTime:      NewAudioParam(DefaultDelayDelayTime),
		bufferLength:   bufLen,
		ring:           ring,
		activeChannels: 1,
		delayScratch:   make([]float32, 128),
	}
}

// IsDrained reports whether the delay ring contains only silence.
func (d *DelayNode) IsDrained() bool {
	return d.nonZeroRemaining == 0
}

// OutputChannelCount returns the active channel count.
func (d *DelayNode) OutputChannelCount() int {
	return d.activeChannels
}

func (d *DelayNode) ensureChannels(count int) {
	needed := max(count, 1)
	for len(d.ring) < needed {
		d.ring = append(d.ring, make([]float32, d.bufferLength))
	}
	if needed > d.activeChannels {
		d.activeChannels = needed
	}
}

// ProcessBlock performs non-cyclic delay processing. Returns true when output is silent.
func (d *DelayNode) ProcessBlock(
	inBase []float32,
	inStride int,
	inChannels int,
	isSilent bool,
	outBase []float32,
	outStride int,
	count int,
	startFrame int,
	sampleRate float64,
	delayEval *ParamEvaluator,
) bool {
	d.ensureChannels(inChannels)
	if isSilent && d.nonZeroRemaining == 0 {
		return true
	}
	if !isSilent {
		d.nonZeroRemaining = d.bufferLength
	} else {
		d.nonZeroRemaining = max(d.nonZeroRemaining-count, 0)
	}

	maxSamples := d.MaxDelayTime * sampleRate
	bufLen := d.bufferLength
	t0 := float64(startFrame) / sampleRate

	if constDelay, ok := delayEval.ConstantValue(t0, count, sampleRate); ok {
		delaySamps := clampF64(constDelay*sampleRate, 0.0, maxSamples)
		i0 := int(delaySamps)
		frac := float32(delaySamps - float64(i0))
		w := d.writeIndex
		for c := 0; c < inChannels; c++ {
			var inCh []float32
			if !isSilent && inBase != nil {
				inCh = inBase[c*inStride : c*inStride+count]
			}
			outCh := outBase[c*outStride : c*outStride+count]
			r := d.ring[c]
			wc := w
			for i := 0; i < count; i++ {
				if inCh != nil {
					r[wc] = inCh[i]
				} else {
					r[wc] = 0.0
				}
				idx0 := wc - i0
				if idx0 < 0 {
					idx0 += bufLen
				}
				idx1 := idx0 - 1
				if idx1 < 0 {
					idx1 = bufLen - 1
				}
				s0 := r[idx0]
				outCh[i] = s0 + (r[idx1]-s0)*frac
				wc++
				if wc == bufLen {
					wc = 0
				}
			}
		}
		wNext := w + count
		for wNext >= bufLen {
			wNext -= bufLen
		}
		d.writeIndex = wNext
		return false
	}

	if len(d.delayScratch) < count {
		d.delayScratch = make([]float32, count)
	}
	delayEval.Render(t0, count, sampleRate, d.delayScratch[:count])
	w := d.writeIndex
	for c := 0; c < inChannels; c++ {
		var inCh []float32
		if !isSilent && inBase != nil {
			inCh = inBase[c*inStride : c*inStride+count]
		}
		outCh := outBase[c*outStride : c*outStride+count]
		r := d.ring[c]
		wc := w
		for i := 0; i < count; i++ {
			delaySamps := clampF64(float64(d.delayScratch[i])*sampleRate, 0.0, maxSamples)
			i0 := int(delaySamps)
			frac := float32(delaySamps - float64(i0))
			idx0 := wc - i0
			if idx0 < 0 {
				idx0 += bufLen
			}
			idx1 := idx0 - 1
			if idx1 < 0 {
				idx1 = bufLen - 1
			}
			if inCh != nil {
				r[wc] = inCh[i]
			} else {
				r[wc] = 0.0
			}
			s0 := r[idx0]
			outCh[i] = s0 + (r[idx1]-s0)*frac
			wc++
			if wc == bufLen {
				wc = 0
			}
		}
	}
	wNext := w + count
	for wNext >= bufLen {
		wNext -= bufLen
	}
	d.writeIndex = wNext
	return false
}

// ReadCycleBlock performs Cyclic Phase 1 read (enforcing 128-sample minimum delay in feedback cycles)
// without advancing writeIndex. Returns true when output is silent.
func (d *DelayNode) ReadCycleBlock(
	outBase []float32,
	outStride int,
	count int,
	startFrame int,
	sampleRate float64,
	delayEval *ParamEvaluator,
) bool {
	if d.nonZeroRemaining == 0 {
		return true
	}
	channels := d.activeChannels
	minSamples := cycleMinDelaySamples
	maxSamples := math.Max(d.MaxDelayTime*sampleRate, minSamples)
	bufLen := d.bufferLength
	t0 := float64(startFrame) / sampleRate
	w := d.writeIndex

	if constDelay, ok := delayEval.ConstantValue(t0, count, sampleRate); ok {
		delaySamps := clampF64(constDelay*sampleRate, minSamples, maxSamples)
		i0 := int(delaySamps)
		frac := float32(delaySamps - float64(i0))
		for c := 0; c < channels; c++ {
			outCh := outBase[c*outStride : c*outStride+count]
			r := d.ring[c]
			wc := w
			for i := 0; i < count; i++ {
				idx0 := wc - i0
				if idx0 < 0 {
					idx0 += bufLen
				}
				idx1 := idx0 - 1
				if idx1 < 0 {
					idx1 = bufLen - 1
				}
				s0 := r[idx0]
				outCh[i] = s0 + (r[idx1]-s0)*frac
				wc++
				if wc == bufLen {
					wc = 0
				}
			}
		}
		return false
	}

	if len(d.delayScratch) < count {
		d.delayScratch = make([]float32, count)
	}
	delayEval.Render(t0, count, sampleRate, d.delayScratch[:count])
	for c := 0; c < channels; c++ {
		outCh := outBase[c*outStride : c*outStride+count]
		r := d.ring[c]
		wc := w
		for i := 0; i < count; i++ {
			delaySamps := clampF64(float64(d.delayScratch[i])*sampleRate, minSamples, maxSamples)
			i0 := int(delaySamps)
			frac := float32(delaySamps - float64(i0))
			idx0 := wc - i0
			if idx0 < 0 {
				idx0 += bufLen
			}
			idx1 := idx0 - 1
			if idx1 < 0 {
				idx1 = bufLen - 1
			}
			s0 := r[idx0]
			outCh[i] = s0 + (r[idx1]-s0)*frac
			wc++
			if wc == bufLen {
				wc = 0
			}
		}
	}
	return false
}

// WriteCycleBlock performs Cyclic Phase 2 write into the ring buffer and advances writeIndex.
func (d *DelayNode) WriteCycleBlock(inBase []float32, inStride, inChannels int, isSilent bool, count int) {
	d.ensureChannels(inChannels)
	if isSilent && d.nonZeroRemaining == 0 {
		return
	}
	if !isSilent {
		d.nonZeroRemaining = d.bufferLength
	} else {
		d.nonZeroRemaining = max(d.nonZeroRemaining-count, 0)
	}
	bufLen := d.bufferLength
	channels := d.activeChannels
	w := d.writeIndex
	for c := 0; c < channels; c++ {
		srcCh := min(c, inChannels-1)
		var inCh []float32
		if !isSilent && inBase != nil {
			inCh = inBase[srcCh*inStride : srcCh*inStride+count]
		}
		r := d.ring[c]
		wc := w
		if inCh != nil {
			for _, v := range inCh {
				r[wc] = v
				wc++
				if wc == bufLen {
					wc = 0
				}
			}
		} else {
			for i := 0; i < count; i++ {
				r[wc] = 0.0
				wc++
				if wc == bufLen {
					wc = 0
				}
			}
		}
	}
	wNext := w + count
	for wNext >= bufLen {
		wNext -= bufLen
	}
	d.writeIndex = wNext
}
