package dsp

import "math"

// BiquadCoefficients holds normalized Direct Form I biquad filter coefficients.
type BiquadCoefficients struct {
	B0 float64
	B1 float64
	B2 float64
	A1 float64
	A2 float64
}

// BiquadIdentity is the pass-through biquad coefficient set.
var BiquadIdentity = BiquadCoefficients{B0: 1.0}

// ComputeBiquadCoefficients computes Web Audio filter coefficients for all 8 BiquadType modes.
func ComputeBiquadCoefficients(filterType BiquadType, freq, q, gainDB, sampleRate float64) BiquadCoefficients {
	nyquist := sampleRate * 0.5
	f0 := clampF64(freq, 1e-6, nyquist*0.9999)
	w0 := 2.0 * math.Pi * f0 / sampleRate
	sinw0, cosw0 := math.Sincos(w0)

	switch filterType {
	case BiquadLowpass:
		alpha := sinw0 / (2.0 * math.Pow(10.0, q/20.0))
		a0 := 1.0 + alpha
		b1 := 1.0 - cosw0
		return BiquadCoefficients{
			B0: (b1 * 0.5) / a0,
			B1: b1 / a0,
			B2: (b1 * 0.5) / a0,
			A1: (-2.0 * cosw0) / a0,
			A2: (1.0 - alpha) / a0,
		}
	case BiquadHighpass:
		alpha := sinw0 / (2.0 * math.Pow(10.0, q/20.0))
		a0 := 1.0 + alpha
		b1 := -(1.0 + cosw0)
		return BiquadCoefficients{
			B0: (-b1 * 0.5) / a0,
			B1: b1 / a0,
			B2: (-b1 * 0.5) / a0,
			A1: (-2.0 * cosw0) / a0,
			A2: (1.0 - alpha) / a0,
		}
	case BiquadBandpass:
		alpha := sinw0 / (2.0 * q)
		a0 := 1.0 + alpha
		return BiquadCoefficients{
			B0: alpha / a0,
			B1: 0.0,
			B2: -alpha / a0,
			A1: (-2.0 * cosw0) / a0,
			A2: (1.0 - alpha) / a0,
		}
	case BiquadNotch:
		alpha := sinw0 / (2.0 * q)
		a0 := 1.0 + alpha
		return BiquadCoefficients{
			B0: 1.0 / a0,
			B1: (-2.0 * cosw0) / a0,
			B2: 1.0 / a0,
			A1: (-2.0 * cosw0) / a0,
			A2: (1.0 - alpha) / a0,
		}
	case BiquadAllpass:
		alpha := sinw0 / (2.0 * q)
		a0 := 1.0 + alpha
		return BiquadCoefficients{
			B0: (1.0 - alpha) / a0,
			B1: (-2.0 * cosw0) / a0,
			B2: (1.0 + alpha) / a0,
			A1: (-2.0 * cosw0) / a0,
			A2: (1.0 - alpha) / a0,
		}
	case BiquadPeaking:
		amp := math.Pow(10.0, gainDB/40.0)
		alpha := sinw0 / (2.0 * q)
		a0 := 1.0 + alpha/amp
		return BiquadCoefficients{
			B0: (1.0 + alpha*amp) / a0,
			B1: (-2.0 * cosw0) / a0,
			B2: (1.0 - alpha*amp) / a0,
			A1: (-2.0 * cosw0) / a0,
			A2: (1.0 - alpha/amp) / a0,
		}
	case BiquadLowshelf:
		amp := math.Pow(10.0, gainDB/40.0)
		twoSqrtAAlpha := sinw0 * math.Sqrt(2.0*amp)
		a0 := (amp + 1.0) + (amp-1.0)*cosw0 + twoSqrtAAlpha
		return BiquadCoefficients{
			B0: amp * ((amp + 1.0) - (amp-1.0)*cosw0 + twoSqrtAAlpha) / a0,
			B1: 2.0 * amp * ((amp - 1.0) - (amp+1.0)*cosw0) / a0,
			B2: amp * ((amp + 1.0) - (amp-1.0)*cosw0 - twoSqrtAAlpha) / a0,
			A1: -2.0 * ((amp - 1.0) + (amp+1.0)*cosw0) / a0,
			A2: ((amp + 1.0) + (amp-1.0)*cosw0 - twoSqrtAAlpha) / a0,
		}
	case BiquadHighshelf:
		amp := math.Pow(10.0, gainDB/40.0)
		twoSqrtAAlpha := sinw0 * math.Sqrt(2.0*amp)
		a0 := (amp + 1.0) - (amp-1.0)*cosw0 + twoSqrtAAlpha
		return BiquadCoefficients{
			B0: amp * ((amp + 1.0) + (amp-1.0)*cosw0 + twoSqrtAAlpha) / a0,
			B1: -2.0 * amp * ((amp - 1.0) + (amp+1.0)*cosw0) / a0,
			B2: amp * ((amp + 1.0) + (amp-1.0)*cosw0 - twoSqrtAAlpha) / a0,
			A1: 2.0 * ((amp - 1.0) - (amp+1.0)*cosw0) / a0,
			A2: ((amp + 1.0) - (amp-1.0)*cosw0 - twoSqrtAAlpha) / a0,
		}
	default:
		return BiquadIdentity
	}
}

// ComputeBiquadPrecomputed computes biquad coefficients from precomputed trig/Q/gain terms.
func ComputeBiquadPrecomputed(filterType BiquadType, cosw0, sinw0, inv2Q, amp, sqrtA2 float64) BiquadCoefficients {
	switch filterType {
	case BiquadLowpass:
		alpha := sinw0 * inv2Q
		invA0 := 1.0 / (1.0 + alpha)
		b1 := 1.0 - cosw0
		b0 := b1 * 0.5 * invA0
		return BiquadCoefficients{
			B0: b0,
			B1: b1 * invA0,
			B2: b0,
			A1: (-2.0 * cosw0) * invA0,
			A2: (1.0 - alpha) * invA0,
		}
	case BiquadHighpass:
		alpha := sinw0 * inv2Q
		invA0 := 1.0 / (1.0 + alpha)
		b1 := -(1.0 + cosw0)
		b0 := -b1 * 0.5 * invA0
		return BiquadCoefficients{
			B0: b0,
			B1: b1 * invA0,
			B2: b0,
			A1: (-2.0 * cosw0) * invA0,
			A2: (1.0 - alpha) * invA0,
		}
	case BiquadBandpass:
		alpha := sinw0 * inv2Q
		invA0 := 1.0 / (1.0 + alpha)
		return BiquadCoefficients{
			B0: alpha * invA0,
			B1: 0.0,
			B2: -alpha * invA0,
			A1: (-2.0 * cosw0) * invA0,
			A2: (1.0 - alpha) * invA0,
		}
	case BiquadNotch:
		alpha := sinw0 * inv2Q
		invA0 := 1.0 / (1.0 + alpha)
		a1 := (-2.0 * cosw0) * invA0
		return BiquadCoefficients{
			B0: invA0,
			B1: a1,
			B2: invA0,
			A1: a1,
			A2: (1.0 - alpha) * invA0,
		}
	case BiquadAllpass:
		alpha := sinw0 * inv2Q
		invA0 := 1.0 / (1.0 + alpha)
		a1 := (-2.0 * cosw0) * invA0
		a2 := (1.0 - alpha) * invA0
		return BiquadCoefficients{
			B0: a2,
			B1: a1,
			B2: (1.0 + alpha) * invA0,
			A1: a1,
			A2: a2,
		}
	case BiquadPeaking:
		alpha := sinw0 * inv2Q
		alphaDivAmp := alpha / amp
		alphaMulAmp := alpha * amp
		invA0 := 1.0 / (1.0 + alphaDivAmp)
		a1 := (-2.0 * cosw0) * invA0
		return BiquadCoefficients{
			B0: (1.0 + alphaMulAmp) * invA0,
			B1: a1,
			B2: (1.0 - alphaMulAmp) * invA0,
			A1: a1,
			A2: (1.0 - alphaDivAmp) * invA0,
		}
	case BiquadLowshelf:
		twoSqrtAAlpha := sinw0 * sqrtA2
		aPlus1 := amp + 1.0
		aMinus1 := amp - 1.0
		aMinusCos := aMinus1 * cosw0
		aPlusCos := aPlus1 * cosw0
		invA0 := 1.0 / (aPlus1 + aMinusCos + twoSqrtAAlpha)
		return BiquadCoefficients{
			B0: amp * (aPlus1 - aMinusCos + twoSqrtAAlpha) * invA0,
			B1: 2.0 * amp * (aMinus1 - aPlusCos) * invA0,
			B2: amp * (aPlus1 - aMinusCos - twoSqrtAAlpha) * invA0,
			A1: -2.0 * (aMinus1 + aPlusCos) * invA0,
			A2: (aPlus1 + aMinusCos - twoSqrtAAlpha) * invA0,
		}
	case BiquadHighshelf:
		twoSqrtAAlpha := sinw0 * sqrtA2
		aPlus1 := amp + 1.0
		aMinus1 := amp - 1.0
		aMinusCos := aMinus1 * cosw0
		aPlusCos := aPlus1 * cosw0
		invA0 := 1.0 / (aPlus1 - aMinusCos + twoSqrtAAlpha)
		return BiquadCoefficients{
			B0: amp * (aPlus1 + aMinusCos + twoSqrtAAlpha) * invA0,
			B1: -2.0 * amp * (aMinus1 + aPlusCos) * invA0,
			B2: amp * (aPlus1 + aMinusCos - twoSqrtAAlpha) * invA0,
			A1: 2.0 * (aMinus1 - aPlusCos) * invA0,
			A2: (aPlus1 - aMinusCos - twoSqrtAAlpha) * invA0,
		}
	default:
		return BiquadIdentity
	}
}

// Response evaluates the complex frequency response H(e^{jw}) at angular frequency w (rad/sample).
func (c BiquadCoefficients) Response(w float64) (re, im float64) {
	s1, c1 := math.Sincos(-w)
	s2, c2 := math.Sincos(-2.0 * w)
	numRe := c.B0 + c.B1*c1 + c.B2*c2
	numIm := c.B1*s1 + c.B2*s2
	denRe := 1.0 + c.A1*c1 + c.A2*c2
	denIm := c.A1*s1 + c.A2*s2
	denomSq := denRe*denRe + denIm*denIm
	return (numRe*denRe + numIm*denIm) / denomSq, (numIm*denRe - numRe*denIm) / denomSq
}

// BiquadState stores Direct Form I delay memory for one channel.
type BiquadState struct {
	X1 float64
	X2 float64
	Y1 float64
	Y2 float64
}

// IsSettled reports whether the filter tail has decayed below 1e-9.
func (s BiquadState) IsSettled() bool {
	return math.Abs(s.X1)+math.Abs(s.X2)+math.Abs(s.Y1)+math.Abs(s.Y2) < 1e-9
}

// Process runs one Direct Form I sample through the biquad.
func (s *BiquadState) Process(x0 float64, c BiquadCoefficients) float64 {
	ff := math.FMA(c.B2*s.X2, 1.0, math.FMA(c.B1, s.X1, c.B0*x0))
	y0 := math.FMA(-c.A1, s.Y1, math.FMA(-c.A2, s.Y2, ff))
	s.X2 = s.X1
	s.X1 = x0
	s.Y2 = s.Y1
	s.Y1 = y0
	return y0
}

// BiquadNode implements a multi-channel Web Audio BiquadFilterNode.
type BiquadNode struct {
	FilterType BiquadType
	Frequency  *AudioParam
	Q          *AudioParam
	Gain       *AudioParam
	Detune     *AudioParam

	s0            BiquadState
	s1            BiquadState
	extraStates   []BiquadState
	stateChannels int

	hasCachedCoeffs bool
	cachedType      BiquadType
	cachedFreq      float64
	cachedQ         float64
	cachedGain      float64
	cachedRate      float64
	cachedCoeffs    BiquadCoefficients

	frScratch []float32
	qScratch  []float32
	gScratch  []float32
	dScratch  []float32
	sinBuf    []float64
	cosBuf    []float64
}

// NewBiquadNode creates a BiquadNode initialized with Web Audio defaults.
func NewBiquadNode() *BiquadNode {
	return &BiquadNode{
		FilterType:   BiquadLowpass,
		Frequency:    NewAudioParam(DefaultBiquadFrequency),
		Q:            NewAudioParam(DefaultBiquadQ),
		Gain:         NewAudioParam(DefaultBiquadGain),
		Detune:       NewAudioParam(DefaultBiquadDetune),
		cachedCoeffs: BiquadIdentity,
		frScratch:    make([]float32, 128),
		qScratch:     make([]float32, 128),
		gScratch:     make([]float32, 128),
		dScratch:     make([]float32, 128),
		sinBuf:       make([]float64, 128),
		cosBuf:       make([]float64, 128),
	}
}

// IsSettled reports whether all active channel states have settled below 1e-9.
func (n *BiquadNode) IsSettled() bool {
	if n.stateChannels == 0 {
		return true
	}
	if !n.s0.IsSettled() {
		return false
	}
	if n.stateChannels >= 2 && !n.s1.IsSettled() {
		return false
	}
	for i := 0; i < len(n.extraStates); i++ {
		if !n.extraStates[i].IsSettled() {
			return false
		}
	}
	return true
}

func (n *BiquadNode) ensureStateChannels(channelCount int) {
	if n.stateChannels == channelCount {
		return
	}
	n.stateChannels = channelCount
	n.s0 = BiquadState{}
	n.s1 = BiquadState{}
	if channelCount > 2 {
		n.extraStates = make([]BiquadState, channelCount-2)
	} else {
		n.extraStates = n.extraStates[:0]
	}
}

func (n *BiquadNode) constantCoefficients(freq, q, gainDB, sampleRate float64) BiquadCoefficients {
	if n.hasCachedCoeffs &&
		n.cachedType == n.FilterType &&
		n.cachedFreq == freq &&
		n.cachedQ == q &&
		n.cachedGain == gainDB &&
		n.cachedRate == sampleRate {
		return n.cachedCoeffs
	}
	coeffs := ComputeBiquadCoefficients(n.FilterType, freq, q, gainDB, sampleRate)
	n.hasCachedCoeffs = true
	n.cachedType = n.FilterType
	n.cachedFreq = freq
	n.cachedQ = q
	n.cachedGain = gainDB
	n.cachedRate = sampleRate
	n.cachedCoeffs = coeffs
	return coeffs
}

// ProcessBlock filters a planar audio block. Returns true when output is silent.
func (n *BiquadNode) ProcessBlock(
	inBase []float32,
	inStride int,
	inChannels int,
	isSilent bool,
	outBase []float32,
	outStride int,
	count int,
	startFrame int,
	sampleRate float64,
	freqEval *ParamEvaluator,
	qEval *ParamEvaluator,
	gainEval *ParamEvaluator,
	detuneEval *ParamEvaluator,
) bool {
	n.ensureStateChannels(inChannels)
	if isSilent && n.IsSettled() {
		return true
	}
	if count == 0 {
		return true
	}

	t0 := float64(startFrame) / sampleRate
	cf, okF := freqEval.ConstantValue(t0, count, sampleRate)
	cq, okQ := qEval.ConstantValue(t0, count, sampleRate)
	cg, okG := gainEval.ConstantValue(t0, count, sampleRate)
	cd, okD := detuneEval.ConstantValue(t0, count, sampleRate)

	if okF && okQ && okG && okD {
		f := cf
		if cd != 0.0 {
			f = cf * math.Pow(2.0, cd/1200.0)
		}
		coeffs := n.constantCoefficients(f, cq, cg, sampleRate)
		b0, b1, b2 := coeffs.B0, coeffs.B1, coeffs.B2
		na1, na2 := -coeffs.A1, -coeffs.A2

		for c := 0; c < inChannels; c++ {
			var st BiquadState
			switch c {
			case 0:
				st = n.s0
			case 1:
				st = n.s1
			default:
				st = n.extraStates[c-2]
			}
			x1, x2, y1, y2 := st.X1, st.X2, st.Y1, st.Y2
			dst := outBase[c*outStride : c*outStride+count]
			if !isSilent && inBase != nil {
				src := inBase[c*inStride : c*inStride+count]
				for i := 0; i < count; i++ {
					x0 := float64(src[i])
					ff := math.FMA(b0, x0, math.FMA(b1, x1, b2*x2))
					y0 := math.FMA(na1, y1, math.FMA(na2, y2, ff))
					x2 = x1
					x1 = x0
					y2 = y1
					y1 = y0
					dst[i] = float32(y0)
				}
			} else {
				for i := 0; i < count; i++ {
					ff := math.FMA(b1, x1, b2*x2)
					y0 := math.FMA(na1, y1, math.FMA(na2, y2, ff))
					x2 = x1
					x1 = 0.0
					y2 = y1
					y1 = y0
					dst[i] = float32(y0)
				}
			}
			updated := BiquadState{X1: x1, X2: x2, Y1: y1, Y2: y2}
			switch c {
			case 0:
				n.s0 = updated
			case 1:
				n.s1 = updated
			default:
				n.extraStates[c-2] = updated
			}
		}
		return false
	}

	if !okF {
		if len(n.frScratch) < count {
			n.frScratch = make([]float32, count)
		}
		freqEval.Render(t0, count, sampleRate, n.frScratch[:count])
	}
	if !okQ {
		if len(n.qScratch) < count {
			n.qScratch = make([]float32, count)
		}
		qEval.Render(t0, count, sampleRate, n.qScratch[:count])
	}
	if !okG {
		if len(n.gScratch) < count {
			n.gScratch = make([]float32, count)
		}
		gainEval.Render(t0, count, sampleRate, n.gScratch[:count])
	}
	if !okD {
		if len(n.dScratch) < count {
			n.dScratch = make([]float32, count)
		}
		detuneEval.Render(t0, count, sampleRate, n.dScratch[:count])
	}

	detuneMult := 1.0
	if okD && cd != 0.0 {
		detuneMult = math.Pow(2.0, cd/1200.0)
	}

	if okQ && okG {
		if len(n.sinBuf) < count {
			n.sinBuf = make([]float64, count)
			n.cosBuf = make([]float64, count)
		}
		const minFreq = 1e-6
		maxFreq := (sampleRate * 0.5) * 0.9999
		twoPiOverSR := 2.0 * math.Pi / sampleRate
		for i := 0; i < count; i++ {
			baseF := cf
			if !okF {
				baseF = float64(n.frScratch[i])
			}
			rawF := baseF * detuneMult
			if !okD {
				rawF = baseF * math.Pow(2.0, float64(n.dScratch[i])/1200.0)
			}
			w0 := twoPiOverSR * clampF64(rawF, minFreq, maxFreq)
			s, c := math.Sincos(w0)
			n.sinBuf[i] = s
			n.cosBuf[i] = c
		}

		var inv2Q, amp, sqrtA2 float64
		switch n.FilterType {
		case BiquadLowpass, BiquadHighpass:
			inv2Q = 1.0 / (2.0 * math.Pow(10.0, cq/20.0))
			amp = 1.0
		case BiquadBandpass, BiquadNotch, BiquadAllpass:
			inv2Q = 1.0 / (2.0 * cq)
			amp = 1.0
		case BiquadPeaking:
			inv2Q = 1.0 / (2.0 * cq)
			amp = math.Pow(10.0, cg/40.0)
		case BiquadLowshelf, BiquadHighshelf:
			amp = math.Pow(10.0, cg/40.0)
			sqrtA2 = math.Sqrt(2.0 * amp)
		}

		ftype := n.FilterType
		if inChannels == 1 && !isSilent && inBase != nil {
			x1, x2, y1, y2 := n.s0.X1, n.s0.X2, n.s0.Y1, n.s0.Y2
			switch ftype {
			case BiquadLowpass:
				for i := 0; i < count; i++ {
					cosw0 := n.cosBuf[i]
					alpha := n.sinBuf[i] * inv2Q
					invA0 := 1.0 / (1.0 + alpha)
					b1 := (1.0 - cosw0) * invA0
					b0 := b1 * 0.5
					na1 := (2.0 * cosw0) * invA0
					na2 := (alpha - 1.0) * invA0
					x0 := float64(inBase[i])
					ff := b0*(x0+x2) + b1*x1
					y0 := math.FMA(na1, y1, math.FMA(na2, y2, ff))
					x2, x1, y2, y1 = x1, x0, y1, y0
					outBase[i] = float32(y0)
				}
			case BiquadBandpass:
				for i := 0; i < count; i++ {
					cosw0 := n.cosBuf[i]
					alpha := n.sinBuf[i] * inv2Q
					invA0 := 1.0 / (1.0 + alpha)
					b0 := alpha * invA0
					na1 := (2.0 * cosw0) * invA0
					na2 := (alpha - 1.0) * invA0
					x0 := float64(inBase[i])
					ff := b0 * (x0 - x2)
					y0 := math.FMA(na1, y1, math.FMA(na2, y2, ff))
					x2, x1, y2, y1 = x1, x0, y1, y0
					outBase[i] = float32(y0)
				}
			default:
				for i := 0; i < count; i++ {
					c := ComputeBiquadPrecomputed(ftype, n.cosBuf[i], n.sinBuf[i], inv2Q, amp, sqrtA2)
					x0 := float64(inBase[i])
					ff := math.FMA(c.B0, x0, math.FMA(c.B1, x1, c.B2*x2))
					y0 := math.FMA(-c.A1, y1, math.FMA(-c.A2, y2, ff))
					x2, x1, y2, y1 = x1, x0, y1, y0
					outBase[i] = float32(y0)
				}
			}
			n.s0 = BiquadState{X1: x1, X2: x2, Y1: y1, Y2: y2}
		} else if inChannels == 1 {
			st0 := n.s0
			for i := 0; i < count; i++ {
				c := ComputeBiquadPrecomputed(ftype, n.cosBuf[i], n.sinBuf[i], inv2Q, amp, sqrtA2)
				outBase[i] = float32(st0.Process(0.0, c))
			}
			n.s0 = st0
		} else if inChannels == 2 {
			st0, st1 := n.s0, n.s1
			for i := 0; i < count; i++ {
				c := ComputeBiquadPrecomputed(ftype, n.cosBuf[i], n.sinBuf[i], inv2Q, amp, sqrtA2)
				var x0, x1 float64
				if !isSilent && inBase != nil {
					x0 = float64(inBase[i])
					x1 = float64(inBase[inStride+i])
				}
				outBase[i] = float32(st0.Process(x0, c))
				outBase[outStride+i] = float32(st1.Process(x1, c))
			}
			n.s0, n.s1 = st0, st1
		} else {
			for i := 0; i < count; i++ {
				c := ComputeBiquadPrecomputed(ftype, n.cosBuf[i], n.sinBuf[i], inv2Q, amp, sqrtA2)
				var x0, x1 float64
				if !isSilent && inBase != nil {
					x0 = float64(inBase[i])
					x1 = float64(inBase[inStride+i])
				}
				outBase[i] = float32(n.s0.Process(x0, c))
				outBase[outStride+i] = float32(n.s1.Process(x1, c))
				for ch := 2; ch < inChannels; ch++ {
					var xc float64
					if !isSilent && inBase != nil {
						xc = float64(inBase[ch*inStride+i])
					}
					outBase[ch*outStride+i] = float32(n.extraStates[ch-2].Process(xc, c))
				}
			}
		}
		return false
	}

	// General path: frequency/Q/gain/detune changing per sample
	for i := 0; i < count; i++ {
		baseF := cf
		if !okF {
			baseF = float64(n.frScratch[i])
		}
		f := baseF * detuneMult
		if !okD {
			f = baseF * math.Pow(2.0, float64(n.dScratch[i])/1200.0)
		}
		qVal := cq
		if !okQ {
			qVal = float64(n.qScratch[i])
		}
		gVal := cg
		if !okG {
			gVal = float64(n.gScratch[i])
		}
		coeffs := ComputeBiquadCoefficients(n.FilterType, f, qVal, gVal, sampleRate)
		var x0 float64
		if !isSilent && inBase != nil {
			x0 = float64(inBase[i])
		}
		outBase[i] = float32(n.s0.Process(x0, coeffs))
		if inChannels >= 2 {
			var x1 float64
			if !isSilent && inBase != nil {
				x1 = float64(inBase[inStride+i])
			}
			outBase[outStride+i] = float32(n.s1.Process(x1, coeffs))
		}
		for ch := 2; ch < inChannels; ch++ {
			var xc float64
			if !isSilent && inBase != nil {
				xc = float64(inBase[ch*inStride+i])
			}
			outBase[ch*outStride+i] = float32(n.extraStates[ch-2].Process(xc, coeffs))
		}
	}
	return false
}

func clampF64(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
