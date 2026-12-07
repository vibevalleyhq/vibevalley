package dsp

// NodeKind is the kind of node an offline audio graph creates (matching v/audio/src/dsp/codes.generated.rs).
type NodeKind int32

const (
	NodeGain         NodeKind = 0
	NodeOscillator   NodeKind = 1
	NodeBiquad       NodeKind = 2
	NodePanner       NodeKind = 3
	NodeCompressor   NodeKind = 4
	NodeConvolver    NodeKind = 5
	NodeBufferSource NodeKind = 6
	NodeDelay        NodeKind = 7
)

// NodeKindFromInt32 decodes a numeric wire code into a NodeKind.
func NodeKindFromInt32(raw int32) (NodeKind, bool) {
	if raw < int32(NodeGain) || raw > int32(NodeDelay) {
		return 0, false
	}
	return NodeKind(raw), true
}

// String returns the canonical Web Audio identifier for the node kind.
func (k NodeKind) String() string {
	switch k {
	case NodeGain:
		return "gain"
	case NodeOscillator:
		return "oscillator"
	case NodeBiquad:
		return "biquad"
	case NodePanner:
		return "panner"
	case NodeCompressor:
		return "compressor"
	case NodeConvolver:
		return "convolver"
	case NodeBufferSource:
		return "bufferSource"
	case NodeDelay:
		return "delay"
	default:
		return "unknown"
	}
}

// ParamCode identifies an AudioParam on a graph node.
type ParamCode int32

const (
	ParamGain         ParamCode = 0
	ParamFrequency    ParamCode = 1
	ParamDetune       ParamCode = 2
	ParamQ            ParamCode = 3
	ParamPan          ParamCode = 4
	ParamThreshold    ParamCode = 5
	ParamKnee         ParamCode = 6
	ParamRatio        ParamCode = 7
	ParamAttack       ParamCode = 8
	ParamRelease      ParamCode = 9
	ParamPlaybackRate ParamCode = 10
	ParamDelayTime    ParamCode = 11
)

// ParamCodeFromInt32 decodes a numeric wire code into a ParamCode.
func ParamCodeFromInt32(raw int32) (ParamCode, bool) {
	if raw < int32(ParamGain) || raw > int32(ParamDelayTime) {
		return 0, false
	}
	return ParamCode(raw), true
}

// String returns the canonical Web Audio parameter name.
func (c ParamCode) String() string {
	switch c {
	case ParamGain:
		return "gain"
	case ParamFrequency:
		return "frequency"
	case ParamDetune:
		return "detune"
	case ParamQ:
		return "q"
	case ParamPan:
		return "pan"
	case ParamThreshold:
		return "threshold"
	case ParamKnee:
		return "knee"
	case ParamRatio:
		return "ratio"
	case ParamAttack:
		return "attack"
	case ParamRelease:
		return "release"
	case ParamPlaybackRate:
		return "playbackRate"
	case ParamDelayTime:
		return "delayTime"
	default:
		return "unknown"
	}
}

// AutomationOp identifies an AudioParam scheduling operation.
type AutomationOp int32

const (
	OpSetValue        AutomationOp = 0
	OpSetValueAtTime  AutomationOp = 1
	OpLinearRamp      AutomationOp = 2
	OpExponentialRamp AutomationOp = 3
	OpSetTarget       AutomationOp = 4
)

// AutomationOpFromInt32 decodes a numeric wire code into an AutomationOp.
func AutomationOpFromInt32(raw int32) (AutomationOp, bool) {
	if raw < int32(OpSetValue) || raw > int32(OpSetTarget) {
		return 0, false
	}
	return AutomationOp(raw), true
}

// String returns the canonical Web Audio automation operation name.
func (o AutomationOp) String() string {
	switch o {
	case OpSetValue:
		return "setValue"
	case OpSetValueAtTime:
		return "setValueAtTime"
	case OpLinearRamp:
		return "linearRamp"
	case OpExponentialRamp:
		return "exponentialRamp"
	case OpSetTarget:
		return "setTarget"
	default:
		return "unknown"
	}
}

// OscillatorType represents OscillatorNode.type.
type OscillatorType int32

const (
	OscSine     OscillatorType = 0
	OscSquare   OscillatorType = 1
	OscSawtooth OscillatorType = 2
	OscTriangle OscillatorType = 3
)

// OscillatorTypeFromInt32 decodes a numeric wire code into an OscillatorType.
func OscillatorTypeFromInt32(raw int32) (OscillatorType, bool) {
	if raw < int32(OscSine) || raw > int32(OscTriangle) {
		return 0, false
	}
	return OscillatorType(raw), true
}

// String returns the canonical Web Audio oscillator waveform name.
func (t OscillatorType) String() string {
	switch t {
	case OscSine:
		return "sine"
	case OscSquare:
		return "square"
	case OscSawtooth:
		return "sawtooth"
	case OscTriangle:
		return "triangle"
	default:
		return "unknown"
	}
}

// BiquadType represents BiquadFilterNode.type.
type BiquadType int32

const (
	BiquadLowpass   BiquadType = 0
	BiquadHighpass  BiquadType = 1
	BiquadBandpass  BiquadType = 2
	BiquadLowshelf  BiquadType = 3
	BiquadHighshelf BiquadType = 4
	BiquadPeaking   BiquadType = 5
	BiquadNotch     BiquadType = 6
	BiquadAllpass   BiquadType = 7
)

// BiquadTypeFromInt32 decodes a numeric wire code into a BiquadType.
func BiquadTypeFromInt32(raw int32) (BiquadType, bool) {
	if raw < int32(BiquadLowpass) || raw > int32(BiquadAllpass) {
		return 0, false
	}
	return BiquadType(raw), true
}

// String returns the canonical Web Audio biquad filter type name.
func (t BiquadType) String() string {
	switch t {
	case BiquadLowpass:
		return "lowpass"
	case BiquadHighpass:
		return "highpass"
	case BiquadBandpass:
		return "bandpass"
	case BiquadLowshelf:
		return "lowshelf"
	case BiquadHighshelf:
		return "highshelf"
	case BiquadPeaking:
		return "peaking"
	case BiquadNotch:
		return "notch"
	case BiquadAllpass:
		return "allpass"
	default:
		return "unknown"
	}
}

// Web Audio default parameter values for every node type.
const (
	DefaultGainGain                 = 1.0
	DefaultOscillatorFrequency      = 440.0
	DefaultOscillatorDetune         = 0.0
	DefaultBiquadFrequency          = 350.0
	DefaultBiquadQ                  = 1.0
	DefaultBiquadGain               = 0.0
	DefaultBiquadDetune             = 0.0
	DefaultPannerPan                = 0.0
	DefaultCompressorThreshold      = -24.0
	DefaultCompressorKnee           = 30.0
	DefaultCompressorRatio          = 12.0
	DefaultCompressorAttack         = 0.003
	DefaultCompressorRelease        = 0.25
	DefaultBufferSourcePlaybackRate = 1.0
	DefaultBufferSourceDetune       = 0.0
	DefaultDelayDelayTime           = 0.0
)
