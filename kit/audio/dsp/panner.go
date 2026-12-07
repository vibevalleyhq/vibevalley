package dsp

import "math"

// PannerGains computes Web Audio equal-power panning gains for mono or stereo input.
func PannerGains(pan float64, stereoInput bool) (gl, gr float64) {
	p := clampF64(pan, -1.0, 1.0)
	var x float64
	if stereoInput {
		if p <= 0.0 {
			x = p + 1.0
		} else {
			x = p
		}
	} else {
		x = (p + 1.0) * 0.5
	}
	angle := x * (math.Pi * 0.5)
	s, c := math.Sincos(angle)
	return c, s
}

// ApplyPannerMono pans a mono sample into stereo left/right.
func ApplyPannerMono(pan, sample float64) (l, r float64) {
	gl, gr := PannerGains(pan, false)
	return sample * gl, sample * gr
}

// ApplyPannerStereo pans a stereo frame per Web Audio StereoPannerNode specification.
func ApplyPannerStereo(pan, left, right float64) (l, r float64) {
	p := clampF64(pan, -1.0, 1.0)
	gl, gr := PannerGains(p, true)
	if p <= 0.0 {
		return left + right*gl, right * gr
	}
	return left * gl, right + left*gr
}

// PannerNode implements a Web Audio StereoPannerNode.
type PannerNode struct {
	Pan            *AudioParam
	scratch        []float32
	hasCachedPan   bool
	cachedPan      float64
	cachedStereoIn bool
	cachedGL       float32
	cachedGR       float32
}

// NewPannerNode constructs a PannerNode centered at pan = 0.
func NewPannerNode() *PannerNode {
	return &PannerNode{
		Pan:     NewAudioParam(DefaultPannerPan),
		scratch: make([]float32, 128),
	}
}

// ProcessBlock pans mono or stereo planar input into stereo planar output.
// Returns true when output is silent.
func (n *PannerNode) ProcessBlock(
	inBase []float32,
	inStride int,
	inChannels int,
	isSilent bool,
	outBase []float32,
	outStride int,
	count int,
	startFrame int,
	sampleRate float64,
	panEval *ParamEvaluator,
) bool {
	if inBase == nil || isSilent || count == 0 {
		return true
	}
	stereoIn := inChannels >= 2
	inL := inBase[:count]
	var inR []float32
	if stereoIn {
		inR = inBase[inStride : inStride+count]
	}
	outL := outBase[:count]
	outR := outBase[outStride : outStride+count]

	t0 := float64(startFrame) / sampleRate
	if constPan, ok := panEval.ConstantValue(t0, count, sampleRate); ok {
		p := clampF64(constPan, -1.0, 1.0)
		var gl, gr float32
		if n.hasCachedPan && n.cachedPan == p && n.cachedStereoIn == stereoIn {
			gl, gr = n.cachedGL, n.cachedGR
		} else {
			gld, grd := PannerGains(p, stereoIn)
			gl, gr = float32(gld), float32(grd)
			n.hasCachedPan = true
			n.cachedPan = p
			n.cachedStereoIn = stereoIn
			n.cachedGL = gl
			n.cachedGR = gr
		}
		if stereoIn {
			if p <= 0.0 {
				for i := 0; i < count; i++ {
					outL[i] = inL[i] + inR[i]*gl
					outR[i] = inR[i] * gr
				}
			} else {
				for i := 0; i < count; i++ {
					outL[i] = inL[i] * gl
					outR[i] = inR[i] + inL[i]*gr
				}
			}
		} else {
			for i := 0; i < count; i++ {
				outL[i] = inL[i] * gl
				outR[i] = inL[i] * gr
			}
		}
		return false
	}

	if len(n.scratch) < count {
		n.scratch = make([]float32, count)
	}
	panEval.Render(t0, count, sampleRate, n.scratch[:count])
	if stereoIn {
		for i := 0; i < count; i++ {
			l, r := ApplyPannerStereo(float64(n.scratch[i]), float64(inL[i]), float64(inR[i]))
			outL[i] = float32(l)
			outR[i] = float32(r)
		}
	} else {
		for i := 0; i < count; i++ {
			l, r := ApplyPannerMono(float64(n.scratch[i]), float64(inL[i]))
			outL[i] = float32(l)
			outR[i] = float32(r)
		}
	}
	return false
}
