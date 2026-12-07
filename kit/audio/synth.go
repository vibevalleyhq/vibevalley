package audio

import (
	"encoding/binary"
	"math"
	"strings"
)

// SynthRate is the sample rate (32 kHz mono) of all procedural UI and foley synth SFX.
const SynthRate uint32 = 32000

const (
	synthRateF  = float64(SynthRate)
	synthStart  = 0.005
	synthVolume = 0.55
)

var synthBellPartials = [4][2]float64{
	{1.0, 1.0},
	{2.01, 0.42},
	{3.03, 0.18},
	{4.17, 0.09},
}

// UiSound enumerates all 29 built-in procedural UI and foley sound presets
// matching v/audio/src/synth.rs.
type UiSound int

// Aliases for callers using Cue, SoundKind, or Preset terminology.
type (
	Cue       = UiSound
	SoundKind = UiSound
	Preset    = UiSound
)

const (
	SoundTap UiSound = iota
	SoundNope
	SoundPick
	SoundOpen
	SoundClose
	SoundWater
	SoundSpray
	SoundWeed
	SoundHarvest
	SoundShovel
	SoundPlant
	SoundRipe
	SoundBug
	SoundCoin
	SoundLevelUp
	SoundAchievement
	SoundArrive
	SoundRustle
	SoundSplash
	SoundThud
	SoundWoof
	SoundYip
	SoundPant
	SoundMeow
	SoundMew
	SoundPurr
	SoundVoiceOn
	SoundRing
	SoundVoiceOff
)

var allUiSounds = []UiSound{
	SoundTap,
	SoundNope,
	SoundPick,
	SoundOpen,
	SoundClose,
	SoundWater,
	SoundSpray,
	SoundWeed,
	SoundHarvest,
	SoundShovel,
	SoundPlant,
	SoundRipe,
	SoundBug,
	SoundCoin,
	SoundLevelUp,
	SoundAchievement,
	SoundArrive,
	SoundRustle,
	SoundSplash,
	SoundThud,
	SoundWoof,
	SoundYip,
	SoundPant,
	SoundMeow,
	SoundMew,
	SoundPurr,
	SoundVoiceOn,
	SoundRing,
	SoundVoiceOff,
}

var uiSoundNames = [...]string{
	SoundTap:         "tap",
	SoundNope:        "nope",
	SoundPick:        "pick",
	SoundOpen:        "open",
	SoundClose:       "close",
	SoundWater:       "water",
	SoundSpray:       "spray",
	SoundWeed:        "weed",
	SoundHarvest:     "harvest",
	SoundShovel:      "shovel",
	SoundPlant:       "plant",
	SoundRipe:        "ripe",
	SoundBug:         "bug",
	SoundCoin:        "coin",
	SoundLevelUp:     "level_up",
	SoundAchievement: "achievement",
	SoundArrive:      "arrive",
	SoundRustle:      "rustle",
	SoundSplash:      "splash",
	SoundThud:        "thud",
	SoundWoof:        "woof",
	SoundYip:         "yip",
	SoundPant:        "pant",
	SoundMeow:        "meow",
	SoundMew:         "mew",
	SoundPurr:        "purr",
	SoundVoiceOn:     "voice_on",
	SoundRing:        "ring",
	SoundVoiceOff:    "voice_off",
}

// AllUiSounds returns a copy of all 29 built-in procedural UI sound presets.
func AllUiSounds() []UiSound {
	out := make([]UiSound, len(allUiSounds))
	copy(out, allUiSounds)
	return out
}

// String returns the canonical snake_case name of the preset.
func (s UiSound) String() string {
	if int(s) >= 0 && int(s) < len(uiSoundNames) {
		return uiSoundNames[s]
	}
	return "unknown"
}

// ParseUiSound parses a preset name (snake_case, kebab-case, or camelCase).
func ParseUiSound(name string) (UiSound, bool) {
	norm := strings.ToLower(strings.TrimSpace(name))
	norm = strings.ReplaceAll(norm, "-", "_")
	switch norm {
	case "levelup":
		return SoundLevelUp, true
	case "voiceon":
		return SoundVoiceOn, true
	case "voiceoff":
		return SoundVoiceOff, true
	}
	for i, n := range uiSoundNames {
		if n == norm {
			return UiSound(i), true
		}
	}
	return 0, false
}

type synthShape struct {
	at     float64
	dur    float64
	gain   float64
	attack float64
}

func newSynthShape(at, dur, gain float64) synthShape {
	return synthShape{at: at, dur: dur, gain: gain, attack: 0.005}
}

func (s synthShape) withAttack(attack float64) synthShape {
	s.attack = attack
	return s
}

type synthWave int

const (
	waveSine synthWave = iota
	waveSquare
	waveSawtooth
	waveTriangle
)

type synthFilter int

const (
	filterLowpass synthFilter = iota
	filterHighpass
	filterBandpass
)

type synthVoice struct {
	isNoise    bool
	shape      synthShape
	freq       float64
	to         float64
	hasTo      bool
	wave       synthWave
	lowpass    float64
	hasLowpass bool
	filter     synthFilter
	q          float64
	seed       uint32
}

type synthGrainSpec struct {
	at     float64
	span   float64
	count  int
	freq   float64
	gain   float64
	q      float64
	filter synthFilter
}

type synthRng struct {
	state uint32
}

func newSynthRng(seed uint32) synthRng {
	if seed == 0 {
		seed = 1
	}
	return synthRng{state: seed}
}

func (r *synthRng) nextU32() uint32 {
	s := r.state
	s ^= s << 13
	s ^= s >> 17
	s ^= s << 5
	r.state = s
	return s
}

func (r *synthRng) unit() float64 {
	return float64(r.nextU32()%10000) / 10000.0
}

func (r *synthRng) bipolar() float64 {
	return (float64(r.nextU32())/float64(math.MaxUint32))*2.0 - 1.0
}

type synthBiquad struct {
	kind synthFilter
	q    float64
	x1   float64
	x2   float64
	y1   float64
	y2   float64
}

func newSynthBiquad(kind synthFilter, q float64) synthBiquad {
	return synthBiquad{kind: kind, q: q}
}

func (b *synthBiquad) process(x, freq float64) float64 {
	f := math.Min(freq, synthRateF/2.0-1.0)
	w0 := (2.0 * math.Pi * f) / synthRateF
	sin, cos := math.Sincos(w0)
	var alpha float64
	if b.kind == filterBandpass {
		alpha = sin / (2.0 * b.q)
	} else {
		alpha = sin / (2.0 * math.Pow(10.0, b.q/20.0))
	}
	var b0, b1, b2 float64
	switch b.kind {
	case filterLowpass:
		b1 = 1.0 - cos
		b0 = b1 / 2.0
		b2 = b0
	case filterHighpass:
		b1 = -(1.0 + cos)
		b0 = (1.0 + cos) / 2.0
		b2 = b0
	case filterBandpass:
		b0 = alpha
		b1 = 0.0
		b2 = -alpha
	}
	a0 := 1.0 + alpha
	a1 := -2.0 * cos
	a2 := 1.0 - alpha
	y := (b0*x + b1*b.x1 + b2*b.x2 - a1*b.y1 - a2*b.y2) / a0
	b.x2 = b.x1
	b.x1 = x
	b.y2 = b.y1
	b.y1 = y
	return y
}

func synthEnvelope(t float64, shape synthShape) float64 {
	a := math.Min(shape.attack, shape.dur*0.5)
	peak := math.Max(shape.gain, 0.0002)
	if t < 0.0 {
		return 0.0
	}
	if t < a {
		return 0.0001 * math.Pow(peak/0.0001, t/a)
	}
	if t < shape.dur {
		return peak * math.Pow(0.0001/peak, (t-a)/(shape.dur-a))
	}
	return 0.0001
}

func synthGlide(from, to float64, hasTo bool, t, dur float64) float64 {
	if hasTo && to != 0.0 {
		if t >= dur {
			return to
		}
		return from * math.Pow(to/from, t/dur)
	}
	return from
}

func synthWaveSample(kind synthWave, phase float64) float64 {
	p := phase - math.Floor(phase)
	switch kind {
	case waveSine:
		return math.Sin(2.0 * math.Pi * p)
	case waveSquare:
		if p < 0.5 {
			return 1.0
		}
		return -1.0
	case waveSawtooth:
		return 2.0*p - 1.0
	case waveTriangle:
		return 1.0 - 4.0*math.Abs(p-0.5)
	default:
		return 0.0
	}
}

type synthPen struct {
	voices []synthVoice
	end    float64
	rng    synthRng
}

func newSynthPen(seed uint32) synthPen {
	return synthPen{rng: newSynthRng(seed)}
}

func (p *synthPen) tone(shape synthShape, freq, to float64, hasTo bool, wave synthWave, lowpass float64, hasLowpass bool) {
	stop := synthStart + shape.at + shape.dur + 0.05
	if stop > p.end {
		p.end = stop
	}
	p.voices = append(p.voices, synthVoice{
		isNoise:    false,
		shape:      shape,
		freq:       freq,
		to:         to,
		hasTo:      hasTo,
		wave:       wave,
		lowpass:    lowpass,
		hasLowpass: hasLowpass,
	})
}

func (p *synthPen) noise(shape synthShape, filter synthFilter, freq, to float64, hasTo bool, q float64) {
	stop := synthStart + shape.at + shape.dur + 0.05
	if stop > p.end {
		p.end = stop
	}
	_ = p.rng.unit()
	seed := (p.rng.state*1664525 + 1013904223) | 1
	p.voices = append(p.voices, synthVoice{
		isNoise: true,
		shape:   shape,
		filter:  filter,
		freq:    freq,
		to:      to,
		hasTo:   hasTo,
		q:       q,
		seed:    seed,
	})
}

func (p *synthPen) bell(at, freq, dur, gain float64) {
	for _, partial := range synthBellPartials {
		ratio, weight := partial[0], partial[1]
		p.tone(
			newSynthShape(at, dur/math.Sqrt(ratio), gain*weight).withAttack(0.002),
			freq*ratio,
			0, false,
			waveSine,
			0, false,
		)
	}
}

func (p *synthPen) grains(spec synthGrainSpec) {
	for i := 0; i < spec.count; i++ {
		f := spec.freq * (0.8 + p.rng.unit()*0.5)
		start := spec.at + p.rng.unit()*spec.span
		dur := 0.03 + p.rng.unit()*0.05
		g := spec.gain * (0.6 + p.rng.unit()*0.4)
		p.noise(newSynthShape(start, dur, g), spec.filter, f, 0, false, spec.q)
	}
}

func composeSynth(name UiSound, pen *synthPen) {
	switch name {
	case SoundTap:
		pen.tone(newSynthShape(0.0, 0.06, 1.9), 620.0, 480.0, true, waveTriangle, 0, false)
		pen.noise(newSynthShape(0.0, 0.025, 0.59), filterHighpass, 3000.0, 0, false, 1.0)
	case SoundNope:
		pen.tone(newSynthShape(0.0, 0.09, 0.42), 180.0, 140.0, true, waveSine, 0, false)
		pen.noise(newSynthShape(0.0, 0.06, 0.23), filterLowpass, 500.0, 0, false, 1.0)
		pen.tone(newSynthShape(0.11, 0.11, 0.38), 150.0, 115.0, true, waveSine, 0, false)
		pen.noise(newSynthShape(0.11, 0.07, 0.19), filterLowpass, 420.0, 0, false, 1.0)
	case SoundPick:
		pen.noise(newSynthShape(0.0, 0.035, 4.24), filterBandpass, 1900.0, 0, false, 5.0)
		pen.tone(newSynthShape(0.0, 0.05, 1.55), 880.0, 700.0, true, waveSine, 0, false)
		pen.noise(newSynthShape(0.05, 0.03, 1.93), filterBandpass, 1500.0, 0, false, 5.0)
	case SoundOpen:
		pen.noise(newSynthShape(0.0, 0.22, 0.72).withAttack(0.08), filterBandpass, 700.0, 2600.0, true, 1.4)
	case SoundClose:
		pen.noise(newSynthShape(0.0, 0.2, 0.62).withAttack(0.05), filterBandpass, 2400.0, 650.0, true, 1.4)
	case SoundWater:
		pen.noise(newSynthShape(0.0, 0.75, 0.53).withAttack(0.12), filterBandpass, 900.0, 1500.0, true, 1.1)
		pen.noise(newSynthShape(0.0, 0.6, 0.1).withAttack(0.1), filterHighpass, 5000.0, 0, false, 1.0)
		for i := 0; i < 6; i++ {
			at := 0.15 + pen.rng.unit()*0.6
			freq := 1100.0 + pen.rng.unit()*900.0
			pen.tone(newSynthShape(at, 0.06, 0.23), freq, freq*0.55, true, waveSine, 0, false)
		}
	case SoundSpray:
		for _, at := range [2]float64{0.0, 0.22} {
			pen.noise(newSynthShape(at, 0.17, 0.23).withAttack(0.01), filterHighpass, 3800.0, 0, false, 1.0)
			pen.noise(newSynthShape(at, 0.12, 0.1), filterBandpass, 6500.0, 0, false, 2.0)
		}
	case SoundWeed:
		pen.tone(newSynthShape(0.0, 0.12, 1.61), 210.0, 90.0, true, waveSine, 0, false)
		pen.grains(synthGrainSpec{at: 0.04, span: 0.22, count: 7, freq: 2600.0, gain: 0.56, q: 2.0, filter: filterBandpass})
	case SoundHarvest:
		pen.grains(synthGrainSpec{at: 0.0, span: 0.25, count: 9, freq: 3200.0, gain: 0.16, q: 2.0, filter: filterBandpass})
		pen.bell(0.18, 1047.0, 0.6, 0.19)
		pen.bell(0.28, 1319.0, 0.7, 0.16)
	case SoundShovel:
		pen.noise(newSynthShape(0.0, 0.16, 1.79).withAttack(0.004), filterLowpass, 450.0, 0, false, 1.0)
		pen.tone(newSynthShape(0.0, 0.16, 1.49), 120.0, 55.0, true, waveSine, 0, false)
		pen.grains(synthGrainSpec{at: 0.1, span: 0.3, count: 8, freq: 900.0, gain: 0.48, q: 2.0, filter: filterLowpass})
	case SoundPlant:
		pen.tone(newSynthShape(0.0, 0.09, 1.34), 320.0, 760.0, true, waveSine, 0, false)
		pen.noise(newSynthShape(0.03, 0.06, 0.68), filterLowpass, 600.0, 0, false, 1.0)
	case SoundRipe:
		for i, freq := range [3]float64{1568.0, 2093.0, 2637.0} {
			pen.bell(float64(i)*0.07, freq, 0.45, 0.12)
		}
	case SoundBug:
		pen.tone(newSynthShape(0.0, 0.32, 0.48).withAttack(0.02), 190.0, 0, false, waveSawtooth, 1100.0, true)
		pen.tone(newSynthShape(0.0, 0.32, 0.38).withAttack(0.02), 196.0, 0, false, waveSawtooth, 1100.0, true)
		pen.tone(newSynthShape(0.36, 0.2, 0.38).withAttack(0.02), 210.0, 0, false, waveSawtooth, 1000.0, true)
	case SoundCoin:
		pen.tone(newSynthShape(0.0, 0.08, 0.23), 988.0, 0, false, waveSquare, 4000.0, true)
		pen.tone(newSynthShape(0.07, 0.25, 0.23), 1319.0, 0, false, waveSquare, 4500.0, true)
		pen.bell(0.07, 2637.0, 0.3, 0.11)
	case SoundLevelUp:
		for i, freq := range [4]float64{523.0, 659.0, 784.0, 1047.0} {
			pen.tone(newSynthShape(float64(i)*0.09, 0.24, 0.23), freq, 0, false, waveTriangle, 0, false)
		}
		pen.bell(0.38, 1047.0, 1.1, 0.16)
		pen.bell(0.38, 1319.0, 1.1, 0.12)
		pen.bell(0.38, 1568.0, 1.1, 0.1)
	case SoundAchievement:
		pen.bell(0.0, 784.0, 0.6, 0.21)
		pen.bell(0.12, 1175.0, 0.9, 0.21)
		pen.grains(synthGrainSpec{at: 0.15, span: 0.35, count: 6, freq: 7000.0, gain: 0.064, q: 4.0, filter: filterBandpass})
	case SoundArrive:
		pen.tone(newSynthShape(0.0, 0.08, 0.48), 440.0, 520.0, true, waveTriangle, 0, false)
		pen.tone(newSynthShape(0.09, 0.1, 0.43), 660.0, 760.0, true, waveTriangle, 0, false)
	case SoundRustle:
		pen.grains(synthGrainSpec{at: 0.0, span: 0.18, count: 8, freq: 3000.0, gain: 0.5, q: 2.0, filter: filterBandpass})
		pen.grains(synthGrainSpec{at: 0.05, span: 0.15, count: 4, freq: 1800.0, gain: 0.3, q: 2.0, filter: filterBandpass})
	case SoundSplash:
		pen.tone(newSynthShape(0.0, 0.09, 1.1), 720.0, 260.0, true, waveSine, 0, false)
		pen.noise(newSynthShape(0.0, 0.12, 0.43), filterBandpass, 1400.0, 0, false, 1.2)
		pen.tone(newSynthShape(0.12, 0.05, 0.3), 1300.0, 800.0, true, waveSine, 0, false)
		pen.tone(newSynthShape(0.19, 0.05, 0.24), 1100.0, 700.0, true, waveSine, 0, false)
	case SoundThud:
		pen.tone(newSynthShape(0.0, 0.09, 1.3), 150.0, 80.0, true, waveSine, 0, false)
		pen.noise(newSynthShape(0.0, 0.08, 0.56), filterLowpass, 700.0, 0, false, 1.0)
	case SoundWoof:
		pen.tone(newSynthShape(0.0, 0.08, 0.44).withAttack(0.008), 560.0, 360.0, true, waveSawtooth, 1500.0, true)
		pen.tone(newSynthShape(0.13, 0.1, 0.41).withAttack(0.008), 620.0, 380.0, true, waveSawtooth, 1500.0, true)
	case SoundYip:
		pen.tone(newSynthShape(0.0, 0.09, 1.45), 900.0, 620.0, true, waveSawtooth, 2400.0, true)
	case SoundPant:
		for i, at := range [3]float64{0.0, 0.12, 0.24} {
			pen.noise(newSynthShape(at, 0.08, 1.4), filterBandpass, 1500.0-float64(i)*120.0, 0, false, 1.6)
		}
	case SoundMeow:
		pen.tone(newSynthShape(0.0, 0.14, 0.5).withAttack(0.02), 620.0, 980.0, true, waveTriangle, 2600.0, true)
		pen.tone(newSynthShape(0.13, 0.22, 0.45), 980.0, 560.0, true, waveTriangle, 2400.0, true)
	case SoundMew:
		pen.tone(newSynthShape(0.0, 0.1, 0.5).withAttack(0.01), 1100.0, 1400.0, true, waveTriangle, 3000.0, true)
	case SoundPurr:
		for i := 0; i < 12; i++ {
			pen.noise(newSynthShape(float64(i)*0.045, 0.035, 1.6), filterLowpass, 260.0, 0, false, 1.0)
		}
	case SoundVoiceOn:
		pen.bell(0.0, 659.0, 0.35, 0.19)
		pen.bell(0.12, 988.0, 0.5, 0.19)
	case SoundRing:
		for _, at := range [2]float64{0.0, 0.42} {
			for i := 0; i < 8; i++ {
				freq := 1480.0
				if i%2 == 1 {
					freq = 1320.0
				}
				pen.bell(at+float64(i)*0.04, freq, 0.05, 0.07)
			}
		}
	case SoundVoiceOff:
		pen.bell(0.0, 988.0, 0.3, 0.19)
		pen.bell(0.12, 587.0, 0.45, 0.19)
	}
}

func renderSynthMixF64(name UiSound, seed uint32) []float64 {
	pen := newSynthPen(seed)
	composeSynth(name, &pen)
	length := int(math.Ceil((pen.end + 0.02) * synthRateF))
	out := make([]float64, length)

	for _, voice := range pen.voices {
		t0 := synthStart + voice.shape.at
		stop := t0 + voice.shape.dur + 0.05
		from := int(math.Floor(t0 * synthRateF))
		to := min(int(math.Floor(stop*synthRateF)), len(out))
		if !voice.isNoise {
			useLP := voice.hasLowpass && voice.lowpass != 0.0
			lpFilter := newSynthBiquad(filterLowpass, 1.0)
			phase := 0.0
			for i := from; i < to; i++ {
				t := float64(i)/synthRateF - t0
				phase += synthGlide(voice.freq, voice.to, voice.hasTo, t, voice.shape.dur) / synthRateF
				sample := synthWaveSample(voice.wave, phase)
				if useLP {
					sample = lpFilter.process(sample, voice.lowpass)
				}
				out[i] += sample * synthEnvelope(t, voice.shape)
			}
		} else {
			flt := newSynthBiquad(voice.filter, voice.q)
			rng := newSynthRng(voice.seed)
			for i := from; i < to; i++ {
				t := float64(i)/synthRateF - t0
				freq := synthGlide(voice.freq, voice.to, voice.hasTo, t, voice.shape.dur)
				out[i] += flt.process(rng.bipolar(), freq) * synthEnvelope(t, voice.shape)
			}
		}
	}

	threshold := math.Pow(10.0, -10.0/20.0)
	attack := math.Exp(-1.0 / (0.003 * synthRateF))
	release := math.Exp(-1.0 / (0.12 * synthRateF))
	level := 0.0

	for i, sample := range out {
		x := sample * synthVolume
		a := math.Abs(x)
		if a > level {
			level = attack*level + (1.0-attack)*a
		} else {
			level = release*level + (1.0-release)*a
		}
		over := 1.0
		if level > threshold {
			over = (threshold * math.Pow(level/threshold, 1.0/6.0)) / level
		}
		clamped := x * over
		if clamped < -1.0 {
			clamped = -1.0
		} else if clamped > 1.0 {
			clamped = 1.0
		}
		out[i] = clamped
	}
	return out
}

// RenderSynthSamples deterministically synthesizes name at 32 kHz mono float32 in [-1, 1].
func RenderSynthSamples(name UiSound, seed uint32) []float32 {
	raw := renderSynthMixF64(name, seed)
	out := make([]float32, len(raw))
	for i, v := range raw {
		out[i] = float32(v)
	}
	return out
}

// RenderSynthPCM16 deterministically synthesizes name at 32 kHz mono signed 16-bit PCM.
func RenderSynthPCM16(name UiSound, seed uint32) []int16 {
	raw := renderSynthMixF64(name, seed)
	out := make([]int16, len(raw))
	for i, v := range raw {
		out[i] = int16(math.Round(v * float64(math.MaxInt16)))
	}
	return out
}

// RenderSynthWav deterministically synthesizes name as a 32 kHz mono 16-bit PCM RIFF/WAVE buffer
// matching v/audio/src/synth.rs::render_wav.
func RenderSynthWav(name UiSound, seed uint32) []byte {
	raw := renderSynthMixF64(name, seed)
	dataBytes := uint32(len(raw) * 2)
	wav := WavWithHeaderPCM16(SynthRate, 1, dataBytes)
	for _, v := range raw {
		pcm := int16(math.Round(v * float64(math.MaxInt16)))
		wav = binary.LittleEndian.AppendUint16(wav, uint16(pcm))
	}
	return wav
}
