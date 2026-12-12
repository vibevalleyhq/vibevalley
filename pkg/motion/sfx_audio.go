package motion

import (
	"math"
	"os"
	"strings"

	vvaudio "vibevalley.dev/vibevalley/pkg/audio"
)

const sfxMixSampleRate = 48000

// SFXEvent describes one procedural sound-design cue scheduled on a timeline via tl.sfx(...).
type SFXEvent struct {
	Kind   string  `json:"kind"`             // "click" | "doubleClick" | "key" | "whoosh" | "pop" | "tick" | "chime" | "shutter" | "thud"
	AtSecs float64 `json:"atSecs"`           // global project timestamp in seconds
	Gain   float64 `json:"gain,omitempty"`   // linear amplitude multiplier (default 1.0)
	Pitch  float64 `json:"pitch,omitempty"`  // frequency ratio (default 1.0)
	Pan    float64 `json:"pan,omitempty"`    // stereo pan [-1..+1] (default 0.0)
}

type sfxPRNG struct {
	state uint32
}

func newSFXPRNG(seed uint32) sfxPRNG {
	if seed == 0 {
		seed = 0x9E3779B9
	}
	return sfxPRNG{state: seed}
}

func (r *sfxPRNG) nextBipolar() float64 {
	x := r.state
	x ^= x << 13
	x ^= x >> 17
	x ^= x << 5
	r.state = x
	return (float64(x&0xFFFFFF)/float64(0x800000) - 1.0)
}

func panGains(pan float64) (float32, float32) {
	p := max(-1.0, min(1.0, pan))
	angle := (p + 1.0) * (math.Pi * 0.25)
	return float32(math.Cos(angle)), float32(math.Sin(angle))
}

func softLimitSample(x float32) float32 {
	// Transparent up to ±0.65, smooth hyperbolic saturation ceiling at ±0.96 (-0.35 dBFS).
	ax := math.Abs(float64(x))
	if ax <= 0.65 {
		return x
	}
	excess := (ax - 0.65) / 0.31
	sat := 0.65 + 0.31*math.Tanh(excess)
	if x < 0 {
		return float32(-sat)
	}
	return float32(sat)
}

func synthOneImpulse(left, right []float32, startIdx int, gain, pitch, pan float64, kind string, seed uint32) {
	sr := float64(sfxMixSampleRate)
	if pitch <= 0.1 {
		pitch = 1.0
	}
	if gain <= 0 {
		gain = 1.0
	}
	lg, rg := panGains(pan)
	rng := newSFXPRNG(seed)

	addMono := func(offset int, sample float64) {
		idx := startIdx + offset
		if idx < 0 || idx >= len(left) {
			return
		}
		v := float32(sample * gain)
		left[idx] += v * lg
		right[idx] += v * rg
	}
	addStereo := func(offset int, sL, sR float64) {
		idx := startIdx + offset
		if idx < 0 || idx >= len(left) {
			return
		}
		left[idx] += float32(sL*gain) * lg
		right[idx] += float32(sR*gain) * rg
	}

	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "click":
		// Crisp Force-Touch micro-switch: dual damped high modes + 2ms low tactile thump.
		n := int(0.028 * sr)
		for i := range n {
			t := float64(i) / sr
			body := math.Sin(2*math.Pi*260*pitch*t) * math.Exp(-t*220) * 0.42
			snap1 := math.Sin(2*math.Pi*2350*pitch*t) * math.Exp(-t*420) * 0.48
			snap2 := math.Sin(2*math.Pi*5400*pitch*t) * math.Exp(-t*760) * 0.24
			transient := rng.nextBipolar() * math.Exp(-t*1100) * 0.22
			addMono(i, (body+snap1+snap2+transient)*0.55)
		}
	case "doubleclick", "double-click":
		synthOneImpulse(left, right, startIdx, gain*0.92, pitch, pan, "click", seed)
		synthOneImpulse(left, right, startIdx+int(0.062*sr), gain*1.0, pitch*1.08, pan, "click", seed+17)
	case "key":
		// Custom tactile mechanical key switch: top clack + housing resonance + subtle pitch variance.
		n := int(0.042 * sr)
		lp := 0.0
		for i := range n {
			t := float64(i) / sr
			thock := math.Sin(2*math.Pi*380*pitch*t) * math.Exp(-t*145) * 0.45
			clack := math.Sin(2*math.Pi*2950*pitch*t) * math.Exp(-t*380) * 0.34
			rawN := rng.nextBipolar()
			lp += 0.32 * (rawN - lp)
			air := lp * math.Exp(-t*520) * 0.30
			addMono(i, (thock+clack+air)*0.48)
		}
	case "tick":
		// Precision watch-escapement micro-impulse for tickers & scrub markers.
		n := int(0.012 * sr)
		for i := range n {
			t := float64(i) / sr
			s := (math.Sin(2*math.Pi*4100*pitch*t)*0.65 + rng.nextBipolar()*0.35) * math.Exp(-t*920)
			addMono(i, s*0.36)
		}
	case "pop":
		// Playful upward pitch-swept harmonic droplet (360 Hz -> 940 Hz).
		n := int(0.068 * sr)
		phase := 0.0
		for i := range n {
			t := float64(i) / sr
			u := min(1.0, t/0.048)
			freq := (340.0 + 620.0*math.Pow(u, 0.65)) * pitch
			phase += 2 * math.Pi * freq / sr
			atk := min(1.0, t/0.003)
			env := atk * math.Exp(-t*58)
			s := (math.Sin(phase)*0.78 + math.Sin(phase*2.0)*0.22) * env
			addMono(i, s*0.50)
		}
	case "whoosh":
		// State-variable bandpass-swept stereo air transition with spatial movement.
		dur := 0.28 / math.Sqrt(pitch)
		n := int(dur * sr)
		var lowL, bandL, lowR, bandR float64
		for i := range n {
			t := float64(i) / sr
			u := t / dur
			env := math.Sin(math.Pi*u) * math.Exp(-u*1.35)
			cutoff := (280.0 + 1850.0*math.Sin(math.Pi*math.Pow(u, 0.75))) * pitch
			f := min(0.75, 2.0*math.Sin(math.Pi*cutoff/sr))
			q := 0.55

			inL := rng.nextBipolar()
			lowL += f * bandL
			highL := inL - lowL - q*bandL
			bandL += f * highL

			inR := rng.nextBipolar()
			lowR += f * bandR
			highR := inR - lowR - q*bandR
			bandR += f * highR

			sweepPan := 0.35 + 0.30*u
			addStereo(i, bandL*env*(1.15-sweepPan)*0.34, bandR*env*(0.55+sweepPan)*0.34)
		}
	case "chime":
		// Warm FM glass bell triad (A5 + E6 + B6 shimmer).
		n := int(0.72 * sr)
		freqs := [3]float64{880.0 * pitch, 1318.51 * pitch, 1975.53 * pitch}
		amps := [3]float64{0.46, 0.30, 0.16}
		decays := [3]float64{4.8, 6.4, 8.8}
		for i := range n {
			t := float64(i) / sr
			atk := min(1.0, t/0.004)
			var sL, sR float64
			for k := range 3 {
				mod := math.Sin(2*math.Pi*freqs[k]*2.41*t) * math.Exp(-t*22.0) * 0.45
				sig := math.Sin(2*math.Pi*freqs[k]*t+mod) * amps[k] * math.Exp(-t*decays[k])
				if k == 1 {
					sL += sig * 0.85
					sR += sig * 1.15
				} else {
					sL += sig * 1.08
					sR += sig * 0.92
				}
			}
			addStereo(i, sL*atk*0.42, sR*atk*0.42)
		}
	case "shutter":
		// Dual-blade mechanical camera aperture snap.
		synthOneImpulse(left, right, startIdx, gain*0.85, pitch*1.15, pan-0.1, "click", seed)
		synthOneImpulse(left, right, startIdx+int(0.019*sr), gain*0.95, pitch*0.92, pan+0.1, "key", seed+31)
	case "thud":
		// Cinema low-end card landing (145 Hz -> 48 Hz pitch drop).
		n := int(0.18 * sr)
		phase := 0.0
		for i := range n {
			t := float64(i) / sr
			freq := (46.0 + 105.0*math.Exp(-t*38.0)) * pitch
			phase += 2 * math.Pi * freq / sr
			atk := min(1.0, t/0.0025)
			env := atk * math.Exp(-t*18.5)
			punch := rng.nextBipolar() * math.Exp(-t*360.0) * 0.18
			addMono(i, (math.Tanh(math.Sin(phase)*1.35)*env+punch)*0.56)
		}
	default:
		synthOneImpulse(left, right, startIdx, gain, pitch, pan, "click", seed)
	}
}

func mixExistingWAVClip(left, right []float32, clip AudioClip) bool {
	if clip.FullPath == "" || !strings.EqualFold(clip.FullPath[max(0, len(clip.FullPath)-4):], ".wav") {
		return false
	}
	raw, err := os.ReadFile(clip.FullPath)
	if err != nil {
		return false
	}
	dec, err := vvaudio.DecodeWavF32(raw)
	if err != nil || dec == nil || dec.Channels == 0 || dec.SampleRate == 0 || len(dec.Samples) == 0 {
		return false
	}
	ch := int(dec.Channels)
	srcFrames := len(dec.Samples) / ch
	if srcFrames <= 0 {
		return false
	}
	gain := 1.0
	if clip.GainDB != 0 {
		gain = math.Pow(10.0, clip.GainDB/20.0)
	}
	startFrame := max(0, int(math.Round(max(0, clip.Start)*float64(sfxMixSampleRate))))
	ratio := float64(dec.SampleRate) / float64(sfxMixSampleRate)
	maxOut := len(left) - startFrame
	if clip.Duration > 0 {
		maxOut = min(maxOut, int(math.Round(clip.Duration*float64(sfxMixSampleRate))))
	}
	for i := range max(0, maxOut) {
		srcPos := float64(i) * ratio
		i0 := int(srcPos)
		if i0 >= srcFrames {
			break
		}
		i1 := min(srcFrames-1, i0+1)
		frac := float32(srcPos - float64(i0))
		l0 := dec.Samples[i0*ch]
		l1 := dec.Samples[i1*ch]
		r0, r1 := l0, l1
		if ch >= 2 {
			r0 = dec.Samples[i0*ch+1]
			r1 = dec.Samples[i1*ch+1]
		}
		sL := (l0 + (l1-l0)*frac) * float32(gain)
		sR := (r0 + (r1-r0)*frac) * float32(gain)
		left[startFrame+i] += sL
		right[startFrame+i] += sR
	}
	return true
}

// synthesizeProjectSFXMix renders procedural SFX cues (plus any WAV clips) into a single
// 48 kHz 16-bit stereo WAV file for unified Studio live playback, timeline waveform peaks, and MP4 export.
func synthesizeProjectSFXMix(durationSecs float64, baseClips []AudioClip, events []SFXEvent) (string, error) {
	if len(events) == 0 {
		return "", nil
	}
	dur := max(0.5, durationSecs)
	for _, ev := range events {
		if ev.AtSecs+0.8 > dur {
			dur = ev.AtSecs + 0.8
		}
	}
	totalFrames := max(256, int(math.Ceil(dur*float64(sfxMixSampleRate))))
	left := make([]float32, totalFrames)
	right := make([]float32, totalFrames)

	for _, clip := range baseClips {
		mixExistingWAVClip(left, right, clip)
	}
	for i, ev := range events {
		startIdx := int(math.Round(max(0, ev.AtSecs) * float64(sfxMixSampleRate)))
		seed := uint32(i*2654435761) ^ uint32(startIdx+1337)
		synthOneImpulse(left, right, startIdx, ev.Gain, ev.Pitch, ev.Pan, ev.Kind, seed)
	}
	for i := range totalFrames {
		left[i] = softLimitSample(left[i])
		right[i] = softLimitSample(right[i])
	}

	tmpFile, err := os.CreateTemp("", "vv-motion-sfx-*.wav")
	if err != nil {
		return "", err
	}
	tmpPath := tmpFile.Name()
	_ = tmpFile.Close()
	if err := vvaudio.WriteWavI16(tmpPath, left, right, sfxMixSampleRate); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return tmpPath, nil
}
