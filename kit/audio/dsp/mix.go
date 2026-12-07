package dsp

import (
	"math"
	"sync"
)

// OversamplerTaps is the number of FIR taps per polyphase branch in the 4x oversampler.
const OversamplerTaps = 12

type oversamplerTables struct {
	filters     [4][OversamplerTaps]float32
	maxFilterL1 float32
}

var (
	oversamplerOnce   sync.Once
	oversamplerCached oversamplerTables
)

func getOversamplerTables() *oversamplerTables {
	oversamplerOnce.Do(func() {
		const n = 4 * OversamplerTaps
		centre := float64(n-1) / 2.0
		var filters [4][OversamplerTaps]float32
		var maxL1 float32
		for p := 0; p < 4; p++ {
			var h [OversamplerTaps]float64
			sum := 0.0
			for j := 0; j < OversamplerTaps; j++ {
				k := float64(4*j + p)
				t := (k - centre) / 4.0
				sinc := 1.0
				if t != 0.0 {
					sinc = math.Sin(math.Pi*t) / (math.Pi * t)
				}
				window := 0.5 - 0.5*math.Cos(2.0*math.Pi*(k+0.5)/float64(n))
				v := sinc * window
				h[j] = v
				sum += v
			}
			var l1 float32
			for j := 0; j < OversamplerTaps; j++ {
				// Reversed to match convolution kernel order
				v := float32(h[OversamplerTaps-1-j] / sum)
				filters[p][j] = v
				l1 += absF32(v)
			}
			if l1 > maxL1 {
				maxL1 = l1
			}
		}
		oversamplerCached = oversamplerTables{
			filters:     filters,
			maxFilterL1: maxL1,
		}
	})
	return &oversamplerCached
}

func fir12Envelope(src []float32, filters *[4][OversamplerTaps]float32, eOut []float32) {
	n := len(eOut)
	for p := 0; p < 4; p++ {
		f := &filters[p]
		f0, f1, f2, f3 := f[0], f[1], f[2], f[3]
		f4, f5, f6, f7 := f[4], f[5], f[6], f[7]
		f8, f9, f10, f11 := f[8], f[9], f[10], f[11]
		for i := 0; i < n; i++ {
			s := src[i : i+OversamplerTaps : i+OversamplerTaps]
			acc := s[0]*f0 + s[1]*f1 + s[2]*f2 + s[3]*f3 +
				s[4]*f4 + s[5]*f5 + s[6]*f6 + s[7]*f7 +
				s[8]*f8 + s[9]*f9 + s[10]*f10 + s[11]*f11
			if a := absF32(acc); a > eOut[i] {
				eOut[i] = a
			}
		}
	}
}

func fir12TruePeak(src []float32, filters *[4][OversamplerTaps]float32, length int, peak float32) float32 {
	for p := 0; p < 4; p++ {
		f := &filters[p]
		f0, f1, f2, f3 := f[0], f[1], f[2], f[3]
		f4, f5, f6, f7 := f[4], f[5], f[6], f[7]
		f8, f9, f10, f11 := f[8], f[9], f[10], f[11]
		for i := 0; i < length; i++ {
			s := src[i : i+OversamplerTaps : i+OversamplerTaps]
			acc := s[0]*f0 + s[1]*f1 + s[2]*f2 + s[3]*f3 +
				s[4]*f4 + s[5]*f5 + s[6]*f6 + s[7]*f7 +
				s[8]*f8 + s[9]*f9 + s[10]*f10 + s[11]*f11
			if a := absF32(acc); a > peak {
				peak = a
			}
		}
	}
	return peak
}

// OversamplerMaxFilterL1 returns the maximum L1 norm across the 4 polyphase FIR filters.
func OversamplerMaxFilterL1() float32 {
	return getOversamplerTables().maxFilterL1
}

// OversamplerPhases computes 4-phase 4x polyphase FIR convolution over x.
func OversamplerPhases(x []float32) [4][]float32 {
	if len(x) == 0 {
		return [4][]float32{}
	}
	tables := getOversamplerTables()
	padded := make([]float32, OversamplerTaps-1+len(x))
	copy(padded[OversamplerTaps-1:], x)
	var out [4][]float32
	for p := 0; p < 4; p++ {
		dst := make([]float32, len(x))
		f := &tables.filters[p]
		for i := range dst {
			s := padded[i : i+OversamplerTaps : i+OversamplerTaps]
			dst[i] = s[0]*f[0] + s[1]*f[1] + s[2]*f[2] + s[3]*f[3] +
				s[4]*f[4] + s[5]*f[5] + s[6]*f[6] + s[7]*f[7] +
				s[8]*f[8] + s[9]*f[9] + s[10]*f[10] + s[11]*f[11]
		}
		out[p] = dst
	}
	return out
}

// OversamplerEnvelope computes the 4x oversampled stereo peak envelope.
func OversamplerEnvelope(left, right []float32) []float32 {
	n := min(len(left), len(right))
	if n == 0 {
		return nil
	}
	tables := getOversamplerTables()
	tail := max(n-6, 0)
	const chunkSize = 16384
	env := make([]float32, n)

	for cStart := 0; cStart < n; cStart += chunkSize {
		cEnd := min(n, cStart+chunkSize)
		eOut := env[cStart:cEnd]
		for i := 0; i < cEnd-cStart; i++ {
			eOut[i] = maxF32(absF32(left[cStart+i]), absF32(right[cStart+i]))
		}
		cTail := max(min(cEnd, tail)-cStart, 0)
		if cTail == 0 {
			continue
		}
		if cStart < 5 {
			leadZeros := 5 - cStart
			padLen := cTail + OversamplerTaps - 1
			padBuf := make([]float32, padLen)
			copyLen := padLen - leadZeros
			for _, chSrc := range [2][]float32{left, right} {
				clear(padBuf[:leadZeros])
				copy(padBuf[leadZeros:], chSrc[:copyLen])
				fir12Envelope(padBuf, &tables.filters, eOut[:cTail])
			}
		} else {
			baseOff := cStart - 5
			span := cTail + OversamplerTaps - 1
			for _, chSrc := range [2][]float32{left, right} {
				fir12Envelope(chSrc[baseOff:baseOff+span], &tables.filters, eOut[:cTail])
			}
		}
	}
	return env
}

// Stage 1: head shelf; Stage 2: RLB high-pass (ITU-R BS.1770-4 at 48 kHz)
var (
	bs1770S1B = [3]float64{1.53512485958697, -2.69169618940638, 1.19839281085285}
	bs1770S1A = [2]float64{-1.69065929318241, 0.73248077421585}
	bs1770S2B = [3]float64{1.0, -2.0, 1.0}
	bs1770S2A = [2]float64{-1.99004745483398, 0.99007225036621}
)

func kweightStepEnergies(left, right []float32, from, step int, energy []float64) {
	for _, channel := range [2][]float32{left, right} {
		var s1x1, s1x2, s1y1, s1y2 float64
		var s2x1, s2x2, s2y1, s2y2 float64
		for k := range energy {
			start := from + k*step
			sum := 0.0
			seg := channel[start : start+step]
			for _, sample := range seg {
				x0 := float64(sample)
				y1 := bs1770S1B[0]*x0 + bs1770S1B[1]*s1x1 + bs1770S1B[2]*s1x2 - bs1770S1A[0]*s1y1 - bs1770S1A[1]*s1y2
				s1x2 = s1x1
				s1x1 = x0
				s1y2 = s1y1
				s1y1 = y1

				y2 := bs1770S2B[0]*y1 + bs1770S2B[1]*s2x1 + bs1770S2B[2]*s2x2 - bs1770S2A[0]*s2y1 - bs1770S2A[1]*s2y2
				s2x2 = s2x1
				s2x1 = y1
				s2y2 = s2y1
				s2y1 = y2

				sum += y2 * y2
			}
			energy[k] += sum
		}
	}
}

// LoudnessIntegrated computes EBU R128 / ITU-R BS.1770-4 integrated loudness in LUFS at 48 kHz.
// Pass to < 0 to measure through the end of the shorter channel.
// Returns (lufs, true), or (0, false) if audio is shorter than 400 ms or below the -70 LUFS gate.
func LoudnessIntegrated(left, right []float32, from, to int) (float64, bool) {
	length := min(len(left), len(right))
	if to < 0 || to > length {
		to = length
	}
	if from < 0 {
		from = 0
	}
	if from > to {
		from = to
	}
	const block = 19200
	const step = 4800
	if to-from < block {
		return 0, false
	}
	steps := (to - from) / step
	energy := make([]float64, steps)
	kweightStepEnergies(left, right, from, step, energy)

	lufs := func(z float64) float64 { return -0.691 + 10.0*math.Log10(z) }
	absSum := 0.0
	absCount := 0
	blocks := make([]float64, 0, steps-3)
	for k := 0; k <= steps-4; k++ {
		z := (energy[k] + energy[k+1] + energy[k+2] + energy[k+3]) / float64(block)
		if z > 0.0 && lufs(z) > -70.0 {
			blocks = append(blocks, z)
			absSum += z
			absCount++
		}
	}
	if absCount == 0 {
		return 0, false
	}
	relative := lufs(absSum/float64(absCount)) - 10.0
	gatedSum := 0.0
	gatedCount := 0
	for _, z := range blocks {
		if lufs(z) > relative {
			gatedSum += z
			gatedCount++
		}
	}
	if gatedCount == 0 {
		return 0, false
	}
	return lufs(gatedSum / float64(gatedCount)), true
}

// LoudnessTruePeak computes the 4x oversampled stereo true peak in dBTP.
// Pass to < 0 to measure through the end of the shorter channel.
func LoudnessTruePeak(left, right []float32, from, to int) float64 {
	length := min(len(left), len(right))
	if to < 0 || to > length {
		to = length
	}
	if from < 0 {
		from = 0
	}
	if from > to {
		from = to
	}
	n := to - from
	if n == 0 {
		return math.Inf(-1)
	}
	tables := getOversamplerTables()
	peak := PeakAbsStereoF32(left[from:to], right[from:to])
	const chunkSize = 16384
	padded := make([]float32, OversamplerTaps-1+chunkSize)

	for _, channel := range [2][]float32{left, right} {
		src := channel[from:to]
		for offset := 0; offset < n; {
			lenChunk := min(chunkSize, n-offset)
			histStart := offset - (OversamplerTaps - 1)
			if histStart < 0 {
				zeros := -histStart
				clear(padded[:zeros])
				copyLen := (OversamplerTaps - 1 - zeros) + lenChunk
				copy(padded[zeros:zeros+copyLen], src[:copyLen])
			} else {
				total := (OversamplerTaps - 1) + lenChunk
				copy(padded[:total], src[histStart:histStart+total])
			}
			peak = fir12TruePeak(padded, &tables.filters, lenChunk, peak)
			offset += lenChunk
		}
	}
	return 20.0 * math.Log10(float64(peak))
}

// LimiterLimited applies a 4x true-peak lookahead limiter to stereo audio.
// Returns (outLeft, outRight, true) when limiting was applied, or (nil, nil, false) when
// audio already sits safely below ceiling.
func LimiterLimited(left, right []float32, ceiling float32, attack, release float64) ([]float32, []float32, bool) {
	n := min(len(left), len(right))
	if n == 0 || ceiling <= 0.0 {
		return nil, nil, false
	}
	peak := PeakAbsStereoF32(left[:n], right[:n])
	if peak*OversamplerMaxFilterL1() <= ceiling {
		return nil, nil, false
	}

	work := OversamplerEnvelope(left[:n], right[:n])
	if PeakAbsF32(work) <= ceiling {
		return nil, nil, false
	}

	for i, w := range work {
		if w > ceiling {
			work[i] = ceiling / w
		} else {
			work[i] = 1.0
		}
	}

	a := max(int(attack*SampleRate), 1)
	qCap := 1
	for qCap <= a+1 {
		qCap <<= 1
	}
	qMask := qCap - 1
	qIdx := make([]int, qCap)
	qVal := make([]float32, qCap)
	head := 0
	tail := 0
	for i := n - 1; i >= 0; i-- {
		v := work[i]
		for tail > head && qVal[(tail-1)&qMask] >= v {
			tail--
		}
		slot := tail & qMask
		qIdx[slot] = i
		qVal[slot] = v
		tail++
		limit := i + a - 1
		for qIdx[head&qMask] > limit {
			head++
		}
		work[i] = qVal[head&qMask]
	}

	rise := float32(1.0 - math.Exp(-1.0/(release*SampleRate)))
	invA := 1.0 / float64(a)
	heldRing := make([]float32, a)
	fillF32(heldRing, 1.0)
	g := float32(1.0)
	sum := float64(a)
	ringPos := 0
	unityRun := a
	for i := 0; i < n; {
		target := work[i]
		if target == 1.0 && g == 1.0 && unityRun >= a {
			i++
			for i < n && work[i] == 1.0 {
				i++
			}
			continue
		}
		nextG := g + (1.0-g)*rise
		if target < nextG {
			g = target
		} else {
			g = nextG
		}
		prev := heldRing[ringPos]
		heldRing[ringPos] = g
		ringPos++
		if ringPos == a {
			ringPos = 0
		}
		sum += float64(g) - float64(prev)
		if g == 1.0 {
			unityRun++
			if unityRun >= a {
				sum = float64(a)
			}
		} else {
			unityRun = 0
		}
		work[i] = float32(sum * invA)
		i++
	}

	outL := make([]float32, n)
	outR := make([]float32, n)
	for i := 0; i < n; i++ {
		gv := work[i]
		outL[i] = left[i] * gv
		outR[i] = right[i] * gv
	}
	return outL, outR, true
}

// WaveformPeaks computes count peak-envelope buckets over stereo audio.
// Pass duration <= 0 to infer duration from len(left)/SampleRate.
func WaveformPeaks(left, right []float32, duration float64, count int) []float32 {
	if count <= 0 {
		return nil
	}
	total := min(len(left), len(right))
	dur := duration
	if dur <= 0.0 {
		dur = float64(total) / SampleRate
	}
	result := make([]float32, count)
	if dur <= 0.0 || total == 0 {
		return result
	}
	step := dur / float64(count)
	chunk := max(int(math.Round(step*SampleRate)), 1)
	for b := 0; b < count; b++ {
		start := b * chunk
		if start >= total {
			break
		}
		end := min(total, start+chunk)
		result[b] = PeakAbsStereoF32(left[start:end], right[start:end])
	}
	return result
}

// ClipMixInput describes a resolved stereo clip ready to be mixed onto a stem.
type ClipMixInput struct {
	At       float64
	Gain     float64
	FadeIn   float64
	FadeOut  float64
	From     float64
	Length   *float64
	LoopClip bool
	SrcLeft  []float32
	SrcRight []float32
	DuckEnv  []float32
}

// MixStem renders clips into a stereo float32 buffer of frames at 48 kHz.
func MixStem(clips []ClipMixInput, frames int) (outL, outR []float32) {
	outL = make([]float32, frames)
	outR = make([]float32, frames)
	rate := SampleRate

	for i := range clips {
		c := &clips[i]
		srcCount := min(len(c.SrcLeft), len(c.SrcRight))
		if srcCount == 0 {
			continue
		}
		start := int(math.Round(c.At * rate))
		offset := int(math.Round(c.From * rate))
		srcSeconds := float64(srcCount) / rate
		available := math.Inf(1)
		if !c.LoopClip {
			available = math.Max(srcSeconds-c.From, 0.0)
		}
		seconds := available
		if c.Length != nil && *c.Length < seconds {
			seconds = *c.Length
		}
		remProj := float64(frames)/rate - c.At
		if remProj < seconds {
			seconds = remProj
		}
		if seconds < 0.001 {
			seconds = 0.001
		}
		length := min(int(math.Round(seconds*rate)), frames-start)
		if length <= 0 {
			continue
		}
		fadeIn := int(math.Round(math.Min(c.FadeIn, seconds) * rate))
		fadeOut := int(math.Round(math.Min(c.FadeOut, seconds) * rate))
		gain := float32(math.Pow(10.0, c.Gain/20.0))
		var invFadeIn, invFadeOut float32
		if fadeIn > 0 {
			invFadeIn = 1.0 / float32(fadeIn)
		}
		if fadeOut > 0 {
			invFadeOut = 1.0 / float32(fadeOut)
		}
		fadeOutStart := max(length-fadeOut, 0)

		if !c.LoopClip && c.DuckEnv == nil && start >= 0 && offset >= 0 {
			count := min(length, max(srcCount-offset, 0))
			if count == 0 {
				continue
			}
			fadeInEnd := min(fadeIn, count)
			midStart := fadeInEnd
			midEnd := min(max(fadeOutStart, midStart), count)
			for k := 0; k < fadeInEnd; k++ {
				g := gain * float32(k) * invFadeIn
				if fadeOut > 0 && k >= fadeOutStart {
					g *= float32(length-k) * invFadeOut
				}
				at := start + k
				j := offset + k
				outL[at] += c.SrcLeft[j] * g
				outR[at] += c.SrcRight[j] * g
			}
			if midEnd > midStart {
				lenMid := midEnd - midStart
				dstS := start + midStart
				srcS := offset + midStart
				MulAddIntoF32(outL[dstS:dstS+lenMid], c.SrcLeft[srcS:srcS+lenMid], gain)
				MulAddIntoF32(outR[dstS:dstS+lenMid], c.SrcRight[srcS:srcS+lenMid], gain)
			}
			for k := midEnd; k < count; k++ {
				g := gain * float32(length-k) * invFadeOut
				at := start + k
				j := offset + k
				outL[at] += c.SrcLeft[j] * g
				outR[at] += c.SrcRight[j] * g
			}
			continue
		}

		for k := 0; k < length; k++ {
			j := offset + k
			if j < 0 {
				continue
			}
			if c.LoopClip {
				j %= srcCount
			} else if j >= srcCount {
				break
			}
			at := start + k
			if at < 0 || at >= frames {
				continue
			}
			g := gain
			if k < fadeIn {
				g *= float32(k) * invFadeIn
			}
			if fadeOut > 0 && k >= fadeOutStart {
				g *= float32(length-k) * invFadeOut
			}
			if c.DuckEnv != nil {
				g *= c.DuckEnv[at]
			}
			outL[at] += c.SrcLeft[j] * g
			outR[at] += c.SrcRight[j] * g
		}
	}
	return outL, outR
}

// SpeechInterval marks a detected speech span [Start, End] in seconds.
type SpeechInterval struct {
	Start float64
	End   float64
}

// DetectSpeech detects active speech segments in a 48 kHz stereo voice stem.
func DetectSpeech(left, right []float32) []SpeechInterval {
	const threshold = float32(0.01)
	least := int(0.25 * SampleRate)
	count := min(len(left), len(right))
	type span struct{ s, e int }
	var silences []span
	quietFrom := -1

	for i := 0; i < count; i++ {
		if absF32(left[i]) < threshold && absF32(right[i]) < threshold {
			if quietFrom < 0 {
				quietFrom = i
			}
		} else if quietFrom >= 0 {
			if i-quietFrom >= least {
				silences = append(silences, span{s: quietFrom, e: i})
			}
			quietFrom = -1
		}
	}
	if quietFrom >= 0 && count-quietFrom >= least {
		silences = append(silences, span{s: quietFrom, e: count})
	}

	var speech []SpeechInterval
	at := 0.0
	total := float64(count) / SampleRate
	for _, sl := range silences {
		a := float64(sl.s) / SampleRate
		b := float64(sl.e) / SampleRate
		if a-at > 0.02 {
			speech = append(speech, SpeechInterval{Start: at, End: a})
		}
		at = b
	}
	if total-at > 0.02 {
		speech = append(speech, SpeechInterval{Start: at, End: total})
	}
	return speech
}

// DuckEnvelope generates a smooth linear-gain ducking envelope attenuating by `by` dB under speech.
func DuckEnvelope(speech []SpeechInterval, by float64, frames int) []float32 {
	if frames <= 0 {
		return nil
	}
	if len(speech) == 0 || by <= 0.0 {
		out := make([]float32, frames)
		fillF32(out, 1.0)
		return out
	}
	floor := math.Pow(10.0, -by/20.0)
	const r = 0.15
	rate := SampleRate
	invR := 1.0 / r
	depth := make([]float32, frames)

	for _, sp := range speech {
		startT := sp.Start - r
		endT := sp.End + r
		i0 := max(int(math.Floor(startT*rate)), 0)
		i1 := max(min(int(math.Ceil(endT*rate))+1, frames), 0)
		if i0 >= i1 {
			continue
		}
		holdStart := min(max(int(math.Ceil(sp.Start*rate)), i0), i1)
		holdEnd := min(max(int(math.Floor(sp.End*rate))+1, holdStart), i1)
		for i := i0; i < holdStart; i++ {
			t := float64(i) / rate
			d := float32(clampF64(math.Min((t-startT)*invR, (endT-t)*invR), 0.0, 1.0))
			if d > depth[i] {
				depth[i] = d
			}
		}
		if holdStart < holdEnd {
			fillF32(depth[holdStart:holdEnd], 1.0)
		}
		for i := holdEnd; i < i1; i++ {
			t := float64(i) / rate
			d := float32(clampF64(math.Min((t-startT)*invR, (endT-t)*invR), 0.0, 1.0))
			if d > depth[i] {
				depth[i] = d
			}
		}
	}

	scale := float32(-(1.0 - floor))
	for i := range depth {
		depth[i] = depth[i]*scale + 1.0
	}
	return depth
}
