package dsp

import "math"

const (
	compPreDelayTime          = float32(0.006)
	compReleaseZone1          = float32(0.09)
	compReleaseZone2          = float32(0.16)
	compReleaseZone3          = float32(0.42)
	compReleaseZone4          = float32(0.98)
	compSatReleaseTime        = float32(0.0025)
	compMaxPreDelayFrames     = 1024
	compMaxPreDelayFramesMask = 1023
	compDefaultPreDelayFrames = 256
	compDivisionFrames        = 32
	fracPi2F32                = float32(math.Pi * 0.5)
)

func compTwoDBLinear() float32 {
	return float32(math.Pow(10.0, -0.1))
}

func compLinearToDecibels(linear float32) float32 {
	v := linear
	if v < 1e-8 {
		v = 1e-8
	}
	return 20.0 * float32(math.Log10(float64(v)))
}

func compDecibelsToLinear(db float32) float32 {
	return float32(math.Pow(10.0, 0.05*float64(db)))
}

func compIsFinite(x float32) bool {
	return !math.IsNaN(float64(x)) && !math.IsInf(float64(x), 0)
}

func compEnsureFinite(x, fallback float32) float32 {
	if compIsFinite(x) {
		return x
	}
	return fallback
}

func clampF32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// DynamicsCompressor is a Chromium/WebKit DynamicsCompressorNode DSP port in float32.
type DynamicsCompressor struct {
	sampleRate        float32
	satReleaseFrames  float32
	minSatReleaseRate float32
	preDelay          []float32
	preDelayChannels  int
	preDelayReadIdx   int
	preDelayWriteIdx  int
	lastPreDelayFrm   int
	detectorAverage   float32
	compressorGain    float32
	dbMaxAttackDiff   float32

	dbThreshold         float32
	dbKnee              float32
	ratio               float32
	linearThreshold     float32
	slope               float32
	dbKneeThreshold     float32
	kneeThresholdLinear float32
	dbYKneeThreshold    float32
	k                   float32
	linearPostGain      float32

	cachedReleaseTime float32
	polyA             float32
	polyB             float32
	polyC             float32
	polyD             float32
	polyE             float32

	angleScratch [compDivisionFrames]float32
	warpScratch  [compDivisionFrames]float32
}

// NewDynamicsCompressor constructs a DynamicsCompressor at sampleRate for channels (>= 2).
func NewDynamicsCompressor(sampleRate float64, channels int) *DynamicsCompressor {
	sr := float32(sampleRate)
	satFrames := compSatReleaseTime * sr
	minSatReleaseRate := compDecibelsToLinear(2.0/satFrames) - 1.0
	pdChannels := max(channels, 2)
	nan32 := float32(math.NaN())
	comp := &DynamicsCompressor{
		sampleRate:        sr,
		satReleaseFrames:  satFrames,
		minSatReleaseRate: minSatReleaseRate,
		preDelay:          make([]float32, pdChannels*compMaxPreDelayFrames),
		preDelayChannels:  pdChannels,
		preDelayReadIdx:   0,
		preDelayWriteIdx:  compDefaultPreDelayFrames,
		lastPreDelayFrm:   compDefaultPreDelayFrames,
		detectorAverage:   0.0,
		compressorGain:    1.0,
		dbMaxAttackDiff:   -1.0,
		dbThreshold:       nan32,
		dbKnee:            nan32,
		ratio:             nan32,
		k:                 5.0,
		linearPostGain:    1.0,
		cachedReleaseTime: nan32,
	}
	comp.setPreDelayTime(compPreDelayTime)
	return comp
}

func (c *DynamicsCompressor) kneeCurve(x, k float32) float32 {
	if x < c.linearThreshold {
		return x
	}
	return c.linearThreshold + (1.0-float32(math.Exp(float64(-k*(x-c.linearThreshold)))))/k
}

func (c *DynamicsCompressor) saturate(x, k float32) float32 {
	if x < c.kneeThresholdLinear {
		return c.kneeCurve(x, k)
	}
	dbX := compLinearToDecibels(x)
	dbY := c.dbYKneeThreshold + c.slope*(dbX-c.dbKneeThreshold)
	return compDecibelsToLinear(dbY)
}

func (c *DynamicsCompressor) kAtSlope(desiredSlope float32) float32 {
	dbX := c.dbThreshold + c.dbKnee
	x := compDecibelsToLinear(dbX)
	x2 := float32(1.0)
	dbX2 := float32(0.0)
	if !(x < c.linearThreshold) {
		x2 = x * 1.001
		dbX2 = compLinearToDecibels(x2)
	}
	minK := float32(0.1)
	maxK := float32(10000.0)
	kk := float32(5.0)
	slopeAt := float32(1.0)
	for iter := 0; iter < 15; iter++ {
		if !(x < c.linearThreshold) {
			dbY := compLinearToDecibels(c.kneeCurve(x, kk))
			dbY2 := compLinearToDecibels(c.kneeCurve(x2, kk))
			slopeAt = (dbY2 - dbY) / (dbX2 - dbX)
		}
		if slopeAt < desiredSlope {
			maxK = kk
		} else {
			minK = kk
		}
		kk = float32(math.Sqrt(float64(minK * maxK)))
	}
	return kk
}

func (c *DynamicsCompressor) updateStaticCurveParameters(dbThreshold, dbKnee, ratio float32) {
	if dbThreshold == c.dbThreshold && dbKnee == c.dbKnee && ratio == c.ratio {
		return
	}
	c.dbThreshold = dbThreshold
	c.linearThreshold = compDecibelsToLinear(dbThreshold)
	c.dbKnee = dbKnee
	c.ratio = ratio
	c.slope = 1.0 / ratio
	kk := c.kAtSlope(1.0 / ratio)
	c.dbKneeThreshold = dbThreshold + dbKnee
	c.kneeThresholdLinear = compDecibelsToLinear(c.dbKneeThreshold)
	c.dbYKneeThreshold = compLinearToDecibels(c.kneeCurve(c.kneeThresholdLinear, kk))
	c.k = kk
	c.linearPostGain = float32(math.Pow(float64(1.0/c.saturate(1.0, kk)), 0.6))
}

func (c *DynamicsCompressor) updateReleasePolynomial(releaseTime float32) {
	if releaseTime == c.cachedReleaseTime {
		return
	}
	c.cachedReleaseTime = releaseTime
	releaseFrames := c.sampleRate * releaseTime
	y1 := releaseFrames * compReleaseZone1
	y2 := releaseFrames * compReleaseZone2
	y3 := releaseFrames * compReleaseZone3
	y4 := releaseFrames * compReleaseZone4
	c.polyA = 0.9999999999999998*y1 + 1.8432219684323923e-16*y2 - 1.9373394351676423e-16*y3 + 8.824516011816245e-18*y4
	c.polyB = -1.5788320352845888*y1 + 2.3305837032074286*y2 - 0.9141194204840429*y3 + 0.1623677525612032*y4
	c.polyC = 0.5334142869106424*y1 - 1.272736789213631*y2 + 0.9258856042207512*y3 - 0.18656310191776226*y4
	c.polyD = 0.08783463138207234*y1 - 0.1694162967925622*y2 + 0.08588057951595272*y3 - 0.00429891410546283*y4
	c.polyE = -0.042416883008123074*y1 + 0.1115693827987602*y2 - 0.09764676325265872*y3 + 0.028494263462021576*y4
}

func (c *DynamicsCompressor) setPreDelayTime(preDelayTime float32) {
	frames := min(int(preDelayTime*c.sampleRate), compMaxPreDelayFrames-1)
	if frames == c.lastPreDelayFrm {
		return
	}
	c.lastPreDelayFrm = frames
	clear(c.preDelay)
	c.preDelayReadIdx = 0
	c.preDelayWriteIdx = frames
}

func (c *DynamicsCompressor) divisionEnvelope(attackFrames float32) (scaledDesiredGain, envelopeRate float32) {
	c.detectorAverage = compEnsureFinite(c.detectorAverage, 1.0)
	desiredGain := c.detectorAverage
	if desiredGain == 1.0 {
		scaledDesiredGain = 1.0
	} else {
		scaledDesiredGain = float32(math.Asin(float64(desiredGain))) / float32(math.Pi) * 2.0
	}

	isReleasing := scaledDesiredGain > c.compressorGain
	var dbCompressionDiff float32
	if scaledDesiredGain == 0.0 {
		if isReleasing {
			dbCompressionDiff = -1.0
		} else {
			dbCompressionDiff = 1.0
		}
	} else if c.compressorGain == scaledDesiredGain {
		dbCompressionDiff = 0.0
	} else {
		dbCompressionDiff = compLinearToDecibels(c.compressorGain / scaledDesiredGain)
	}

	if isReleasing {
		c.dbMaxAttackDiff = -1.0
		dbCompressionDiff = compEnsureFinite(dbCompressionDiff, -1.0)
		x := clampF32(dbCompressionDiff, -12.0, 0.0)
		x = 0.25 * (x + 12.0)
		x2 := x * x
		x3 := x2 * x
		x4 := x2 * x2
		calcReleaseFrames := c.polyA + c.polyB*x + c.polyC*x2 + c.polyD*x3 + c.polyE*x4
		dbPerFrame := 5.0 / calcReleaseFrames
		envelopeRate = compDecibelsToLinear(dbPerFrame)
	} else {
		dbCompressionDiff = compEnsureFinite(dbCompressionDiff, 1.0)
		if c.dbMaxAttackDiff == -1.0 || c.dbMaxAttackDiff < dbCompressionDiff {
			c.dbMaxAttackDiff = dbCompressionDiff
		}
		dbEffAttenDiff := maxF32(c.dbMaxAttackDiff, 0.5)
		x := 0.25 / dbEffAttenDiff
		envelopeRate = 1.0 - float32(math.Pow(float64(x), float64(1.0/attackFrames)))
	}
	return scaledDesiredGain, envelopeRate
}

// ProcessStereoRaw runs stereo dynamic compression into outL[:count] and outR[:count].
// Passing nil for inL/inR feeds silence (letting the pre-delay ring drain).
func (c *DynamicsCompressor) ProcessStereoRaw(
	inL, inR []float32,
	outL, outR []float32,
	count int,
	dbThreshold, dbKnee, ratio, attackTime, releaseTime float32,
) {
	if c.preDelayChannels < 2 {
		c.preDelayChannels = 2
		c.preDelay = make([]float32, 2*compMaxPreDelayFrames)
	}
	c.updateStaticCurveParameters(dbThreshold, dbKnee, ratio)
	c.updateReleasePolynomial(releaseTime)

	kk := c.k
	postGain := c.linearPostGain
	attackFrames := maxF32(attackTime, 0.001) * c.sampleRate
	invSatRelease := 1.0 / c.satReleaseFrames
	minSatRate := c.minSatReleaseRate
	linearThresh := c.linearThreshold
	if c.kneeThresholdLinear < linearThresh {
		linearThresh = c.kneeThresholdLinear
	}
	twoDBLin := compTwoDBLinear()

	frameIndex := 0
	for frameIndex < count {
		scaledDesiredGain, envelopeRate := c.divisionEnvelope(attackFrames)
		preReadIndex := c.preDelayReadIdx
		preWriteIndex := c.preDelayWriteIdx
		localDetector := c.detectorAverage
		localGain := c.compressorGain
		loopFrames := min(compDivisionFrames, count-frameIndex)
		startFrame := frameIndex
		endFrame := frameIndex + loopFrames
		envLt1 := envelopeRate < 1.0

		// Phase 1: push into pre-delay ring & update detector
		if inL != nil && inR != nil {
			var maxL, maxR float32
			for f := startFrame; f < endFrame; f++ {
				if a := absF32(inL[f]); a > maxL {
					maxL = a
				}
				if b := absF32(inR[f]); b > maxR {
					maxR = b
				}
			}
			if maxF32(maxL, maxR) < linearThresh {
				w := preWriteIndex
				for f := startFrame; f < endFrame; f++ {
					c.preDelay[w] = inL[f]
					c.preDelay[compMaxPreDelayFrames+w] = inR[f]
					w = (w + 1) & compMaxPreDelayFramesMask
				}
				preWriteIndex = w
				if localDetector < 1.0 {
					for j := 0; j < loopFrames; j++ {
						localDetector += (1.0 - localDetector) * minSatRate
						if localDetector > 1.0 {
							localDetector = 1.0
						}
						if !compIsFinite(localDetector) {
							localDetector = 1.0
						}
					}
				}
			} else {
				w := preWriteIndex
				for f := startFrame; f < endFrame; f++ {
					ul := inL[f]
					ur := inR[f]
					c.preDelay[w] = ul
					c.preDelay[compMaxPreDelayFrames+w] = ur
					w = (w + 1) & compMaxPreDelayFramesMask
					absInput := maxF32(absF32(ul), absF32(ur))
					var attenuation float32
					if absInput < linearThresh || absInput <= 0.0001 {
						attenuation = 1.0
					} else {
						attenuation = c.saturate(absInput, kk) / absInput
					}
					if attenuation > localDetector {
						var satRate float32
						if attenuation >= twoDBLin {
							satRate = minSatRate
						} else {
							satRate = compDecibelsToLinear(-compLinearToDecibels(attenuation)*invSatRelease) - 1.0
						}
						localDetector += (attenuation - localDetector) * satRate
					} else {
						localDetector = attenuation
					}
					if localDetector > 1.0 {
						localDetector = 1.0
					}
					if !compIsFinite(localDetector) {
						localDetector = 1.0
					}
				}
				preWriteIndex = w
			}
		} else {
			w := preWriteIndex
			for j := 0; j < loopFrames; j++ {
				c.preDelay[w] = 0.0
				c.preDelay[compMaxPreDelayFrames+w] = 0.0
				w = (w + 1) & compMaxPreDelayFramesMask
			}
			preWriteIndex = w
			if localDetector < 1.0 {
				for j := 0; j < loopFrames; j++ {
					localDetector += (1.0 - localDetector) * minSatRate
					if localDetector > 1.0 {
						localDetector = 1.0
					}
					if !compIsFinite(localDetector) {
						localDetector = 1.0
					}
				}
			}
		}

		// Phase 2: gain ramp & sine warp
		if localGain == 1.0 && (!envLt1 || scaledDesiredGain == 1.0) {
			r := preReadIndex
			for f := startFrame; f < endFrame; f++ {
				outL[f] = c.preDelay[r] * postGain
				outR[f] = c.preDelay[compMaxPreDelayFrames+r] * postGain
				r = (r + 1) & compMaxPreDelayFramesMask
			}
			preReadIndex = r
		} else {
			if envLt1 {
				for j := 0; j < loopFrames; j++ {
					localGain += (scaledDesiredGain - localGain) * envelopeRate
					c.angleScratch[j] = fracPi2F32 * localGain
				}
			} else {
				for j := 0; j < loopFrames; j++ {
					localGain = localGain * envelopeRate
					if localGain > 1.0 {
						localGain = 1.0
					}
					c.angleScratch[j] = fracPi2F32 * localGain
				}
			}
			for j := 0; j < loopFrames; j++ {
				c.warpScratch[j] = float32(math.Sin(float64(c.angleScratch[j]))) * postGain
			}
			r := preReadIndex
			for j := 0; j < loopFrames; j++ {
				g := c.warpScratch[j]
				outL[startFrame+j] = c.preDelay[r] * g
				outR[startFrame+j] = c.preDelay[compMaxPreDelayFrames+r] * g
				r = (r + 1) & compMaxPreDelayFramesMask
			}
			preReadIndex = r
		}

		frameIndex = endFrame
		c.preDelayReadIdx = preReadIndex
		c.preDelayWriteIdx = preWriteIndex
		c.detectorAverage = localDetector
		c.compressorGain = localGain
	}
}

// CompressorNode implements a Web Audio DynamicsCompressorNode.
type CompressorNode struct {
	Threshold *AudioParam
	Knee      *AudioParam
	Ratio     *AudioParam
	Attack    *AudioParam
	Release   *AudioParam
	dsp       *DynamicsCompressor
}

// NewCompressorNode constructs a CompressorNode with Web Audio defaults.
func NewCompressorNode() *CompressorNode {
	return &CompressorNode{
		Threshold: NewAudioParam(DefaultCompressorThreshold),
		Knee:      NewAudioParam(DefaultCompressorKnee),
		Ratio:     NewAudioParam(DefaultCompressorRatio),
		Attack:    NewAudioParam(DefaultCompressorAttack),
		Release:   NewAudioParam(DefaultCompressorRelease),
	}
}

// ProcessBlock processes a planar audio block into stereo planar output.
func (n *CompressorNode) ProcessBlock(
	inBase []float32,
	inStride int,
	inChannels int,
	isSilent bool,
	outBase []float32,
	outStride int,
	count int,
	startFrame int,
	sampleRate float64,
	threshEval *ParamEvaluator,
	kneeEval *ParamEvaluator,
	ratioEval *ParamEvaluator,
	attackEval *ParamEvaluator,
	releaseEval *ParamEvaluator,
) bool {
	if n.dsp == nil {
		n.dsp = NewDynamicsCompressor(sampleRate, 2)
	}
	t0 := float64(startFrame) / sampleRate
	var inL, inR []float32
	if !isSilent && inBase != nil {
		inL = inBase[:count]
		if inChannels >= 2 {
			inR = inBase[inStride : inStride+count]
		} else {
			inR = inBase[:count]
		}
	}
	n.dsp.ProcessStereoRaw(
		inL,
		inR,
		outBase[:count],
		outBase[outStride:outStride+count],
		count,
		float32(threshEval.KRateValue(t0)),
		float32(kneeEval.KRateValue(t0)),
		float32(ratioEval.KRateValue(t0)),
		float32(attackEval.KRateValue(t0)),
		float32(releaseEval.KRateValue(t0)),
	)
	return false
}
