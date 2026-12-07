package dsp

import (
	"math"
	"sync"
)

// SampleBuffer is a thread-safe planar multi-channel float32 audio buffer.
type SampleBuffer struct {
	mu         sync.RWMutex
	channels   [][]float32
	sampleRate float64
}

// NewSampleBuffer allocates a zeroed SampleBuffer with max(1, numberOfChannels) channels.
func NewSampleBuffer(numberOfChannels, length int, sampleRate float64) *SampleBuffer {
	ch := max(numberOfChannels, 1)
	channels := make([][]float32, ch)
	for i := range channels {
		channels[i] = make([]float32, length)
	}
	return &SampleBuffer{
		channels:   channels,
		sampleRate: sampleRate,
	}
}

// NewSampleBufferFromChannels creates a SampleBuffer wrapping the supplied channel slices.
func NewSampleBufferFromChannels(channels [][]float32, sampleRate float64) *SampleBuffer {
	copied := make([][]float32, len(channels))
	for i, c := range channels {
		dup := make([]float32, len(c))
		copy(dup, c)
		copied[i] = dup
	}
	return &SampleBuffer{
		channels:   copied,
		sampleRate: sampleRate,
	}
}

// NumberOfChannels returns the channel count.
func (b *SampleBuffer) NumberOfChannels() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.channels)
}

// Length returns the frame count of channel 0 (or 0 if no channels).
func (b *SampleBuffer) Length() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if len(b.channels) == 0 {
		return 0
	}
	return len(b.channels[0])
}

// SampleRate returns the buffer's sample rate in Hz.
func (b *SampleBuffer) SampleRate() float64 {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.sampleRate
}

// Bytes returns the total sample storage size in bytes (4 bytes per float32).
func (b *SampleBuffer) Bytes() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	total := 0
	for _, c := range b.channels {
		total += len(c) * 4
	}
	return total
}

// CopyChannel returns a copy of channel ch's samples, or nil if out of range.
func (b *SampleBuffer) CopyChannel(ch int) []float32 {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if ch < 0 || ch >= len(b.channels) {
		return nil
	}
	out := make([]float32, len(b.channels[ch]))
	copy(out, b.channels[ch])
	return out
}

// CopyChannels returns a deep copy of all channels.
func (b *SampleBuffer) CopyChannels() [][]float32 {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make([][]float32, len(b.channels))
	for i, c := range b.channels {
		dup := make([]float32, len(c))
		copy(dup, c)
		out[i] = dup
	}
	return out
}

// FillChannel copies data into channel ch (truncated to channel length).
// Returns false if ch is out of range.
func (b *SampleBuffer) FillChannel(ch int, data []float32) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if ch < 0 || ch >= len(b.channels) {
		return false
	}
	copy(b.channels[ch], data)
	return true
}

// CubicHermite performs 4-point cubic Hermite interpolation at fractional offset t in [0, 1].
func CubicHermite(ym1, y0, y1, y2, t float32) float32 {
	c0 := y0
	c1 := 0.5 * (y1 - ym1)
	c2 := ym1 - 2.5*y0 + 2.0*y1 - 0.5*y2
	c3 := 0.5*(y2-ym1) + 1.5*(y0-y1)
	return ((c3*t+c2)*t+c1)*t + c0
}

// BufferSourceNode implements a Web Audio AudioBufferSourceNode with resampling and looping.
type BufferSourceNode struct {
	PlaybackRate *AudioParam
	Detune       *AudioParam
	Buffer       *SampleBuffer
	LoopEnabled  bool
	StartFrame   *int64
	StopFrame    *int64
	IsExhausted  bool

	offsetFrames float64
	playhead     float64
	rateScratch  []float32
	rrScratch    []float32
	ddScratch    []float32
}

// NewBufferSourceNode creates a BufferSourceNode initialized with Web Audio defaults.
func NewBufferSourceNode() *BufferSourceNode {
	return &BufferSourceNode{
		PlaybackRate: NewAudioParam(DefaultBufferSourcePlaybackRate),
		Detune:       NewAudioParam(DefaultBufferSourceDetune),
		playhead:     -1.0,
	}
}

// ScheduleStart schedules playback starting at atFrame with offsetSeconds into the buffer.
func (n *BufferSourceNode) ScheduleStart(atFrame int64, offsetSeconds, sampleRate float64) {
	v := atFrame
	n.StartFrame = &v
	n.offsetFrames = offsetSeconds * sampleRate
}

// ScheduleStop schedules playback stopping at atFrame.
func (n *BufferSourceNode) ScheduleStop(atFrame int64) {
	v := atFrame
	n.StopFrame = &v
}

// ProcessBlock renders count frames into planar outBase. Returns true when output is silent.
func (n *BufferSourceNode) ProcessBlock(
	outBase []float32,
	outStride int,
	count int,
	quantumStart int64,
	sampleRate float64,
	rateEval *ParamEvaluator,
	detuneEval *ParamEvaluator,
) bool {
	if n.Buffer == nil || n.StartFrame == nil {
		n.IsExhausted = true
		return true
	}
	startF := *n.StartFrame

	n.Buffer.mu.RLock()
	defer n.Buffer.mu.RUnlock()

	channels := len(n.Buffer.channels)
	bufLen := 0
	if channels > 0 {
		bufLen = len(n.Buffer.channels[0])
	}
	if bufLen == 0 || channels == 0 {
		n.IsExhausted = true
		return true
	}
	stopF := int64(math.MaxInt64)
	if n.StopFrame != nil {
		stopF = *n.StopFrame
	}
	if stopF <= startF || quantumStart >= stopF {
		n.IsExhausted = true
		return true
	}
	if quantumStart+int64(count) <= startF {
		return true
	}

	if n.playhead < 0.0 {
		n.playhead = n.offsetFrames
	}

	t0 := float64(quantumStart) / sampleRate
	constRate, okRate := rateEval.ConstantValue(t0, count, sampleRate)
	constDetune, okDetune := detuneEval.ConstantValue(t0, count, sampleRate)
	unitRate := okRate && okDetune && constRate == 1.0 && constDetune == 0.0

	if unitRate {
		iStart := int(max(startF-quantumStart, 0))
		iEnd := int(max(min(stopF-quantumStart, int64(count)), 0))
		if iEnd <= iStart {
			return true
		}
		activeFrames := iEnd - iStart

		if !n.LoopEnabled {
			if n.playhead >= float64(bufLen) {
				if rateEval.IsStaticConstant && detuneEval.IsStaticConstant {
					n.IsExhausted = true
				}
				return true
			}
			if n.playhead >= 0.0 {
				i0Start := int(n.playhead)
				frac := float32(n.playhead - float64(i0Start))
				avail := max(bufLen-i0Start, 0)
				copyCount := min(activeFrames, avail)
				n.playhead += float64(activeFrames)
				if copyCount == 0 {
					if rateEval.IsStaticConstant && detuneEval.IsStaticConstant && n.playhead >= float64(bufLen) {
						n.IsExhausted = true
					}
					return true
				}
				for c := 0; c < channels; c++ {
					dst := outBase[c*outStride : c*outStride+count]
					if iStart > 0 {
						clear(dst[:iStart])
					}
					src := n.Buffer.channels[c]
					if frac == 0.0 {
						copy(dst[iStart:iStart+copyCount], src[i0Start:i0Start+copyCount])
					} else {
						interpEnd := min(copyCount, max(bufLen-(1+i0Start), 0))
						for k := 0; k < interpEnd; k++ {
							s0 := src[i0Start+k]
							dst[iStart+k] = s0 + (src[i0Start+k+1]-s0)*frac
						}
						if interpEnd < copyCount {
							dst[iStart+interpEnd] = src[bufLen-1]
						}
					}
					filledEnd := iStart + copyCount
					if filledEnd < count {
						clear(dst[filledEnd:count])
					}
				}
				return false
			}
		} else {
			bufLenD := float64(bufLen)
			pos := math.Mod(n.playhead, bufLenD)
			if pos < 0.0 {
				pos += bufLenD
			}
			i0Init := int(pos)
			frac := float32(pos - float64(i0Init))
			n.playhead = pos + float64(activeFrames)
			if n.playhead >= bufLenD {
				n.playhead = math.Mod(n.playhead, bufLenD)
			}
			for c := 0; c < channels; c++ {
				dst := outBase[c*outStride : c*outStride+count]
				if iStart > 0 {
					clear(dst[:iStart])
				}
				src := n.Buffer.channels[c]
				idx := i0Init
				if frac == 0.0 {
					outPos := iStart
					rem := activeFrames
					for rem > 0 {
						take := min(rem, bufLen-idx)
						copy(dst[outPos:outPos+take], src[idx:idx+take])
						outPos += take
						rem -= take
						idx += take
						if idx == bufLen {
							idx = 0
						}
					}
				} else {
					for outPos := iStart; outPos < iStart+activeFrames; outPos++ {
						nextIdx := idx + 1
						if nextIdx == bufLen {
							nextIdx = 0
						}
						s0 := src[idx]
						dst[outPos] = s0 + (src[nextIdx]-s0)*frac
						idx = nextIdx
					}
				}
				if iEnd < count {
					clear(dst[iEnd:count])
				}
			}
			return false
		}
	}

	// General resampled path
	if len(n.rateScratch) < count {
		n.rateScratch = make([]float32, count)
	}
	if okRate && okDetune {
		eff := constRate
		if constDetune != 0.0 {
			eff = constRate * math.Pow(2.0, constDetune/1200.0)
		}
		fillF32(n.rateScratch[:count], float32(eff))
	} else {
		if len(n.rrScratch) < count {
			n.rrScratch = make([]float32, count)
		}
		if len(n.ddScratch) < count {
			n.ddScratch = make([]float32, count)
		}
		rateEval.Render(t0, count, sampleRate, n.rrScratch[:count])
		detuneEval.Render(t0, count, sampleRate, n.ddScratch[:count])
		for i := 0; i < count; i++ {
			d := n.ddScratch[i]
			if d == 0.0 {
				n.rateScratch[i] = n.rrScratch[i]
			} else {
				n.rateScratch[i] = n.rrScratch[i] * float32(math.Pow(2.0, float64(d)/1200.0))
			}
		}
	}

	for c := 0; c < channels; c++ {
		clear(outBase[c*outStride : c*outStride+count])
	}
	wroteAny := false
	bufLenD := float64(bufLen)
	for i := 0; i < count; i++ {
		g := quantumStart + int64(i)
		if g < startF || g >= stopF {
			continue
		}
		step := float64(n.rateScratch[i])
		pos := n.playhead
		if n.LoopEnabled {
			pos = math.Mod(pos, bufLenD)
			if pos < 0.0 {
				pos += bufLenD
			}
		}
		if pos < 0.0 || pos >= bufLenD {
			n.playhead += step
			continue
		}
		wroteAny = true
		i0 := int(pos)
		frac := float32(pos - float64(i0))
		var i1 int
		if n.LoopEnabled {
			i1 = i0 + 1
			if i1 == bufLen {
				i1 = 0
			}
		} else {
			i1 = min(i0+1, bufLen-1)
		}
		for c := 0; c < channels; c++ {
			s0 := n.Buffer.channels[c][i0]
			s1 := n.Buffer.channels[c][i1]
			outBase[c*outStride+i] = s0 + (s1-s0)*frac
		}
		n.playhead += step
	}
	if !wroteAny {
		if !n.LoopEnabled && rateEval.IsStaticConstant && detuneEval.IsStaticConstant {
			fixedStep := rateEval.StaticValue
			if detuneEval.StaticValue != 0.0 {
				fixedStep *= math.Pow(2.0, detuneEval.StaticValue/1200.0)
			}
			if (fixedStep >= 0.0 && n.playhead >= bufLenD) || (fixedStep <= 0.0 && n.playhead < 0.0) {
				n.IsExhausted = true
			}
		}
		return true
	}
	return false
}
