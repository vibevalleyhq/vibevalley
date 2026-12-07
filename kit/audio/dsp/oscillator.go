package dsp

import (
	"math"
	"sync"
)

const (
	oscTableSize    = 8192
	oscHalfSize     = oscTableSize / 2
	oscMaxHarmonics = 512
	twoTo64         = 18446744073709551616.0 // 2^64
	inv24           = float32(1.0 / 16777216.0)
)

type waveEntry struct {
	val   float32
	delta float32
}

var (
	oscSineOnce  sync.Once
	oscSineTable []waveEntry

	oscPlanOnce sync.Once
	oscIFFTPlan *FftPlan64

	oscCacheMu sync.Mutex
	oscCache   = make(map[int32][]waveEntry)
)

func buildWaveEntries(samples []float32) []waveEntry {
	entries := make([]waveEntry, oscTableSize)
	for i := 0; i < oscTableSize; i++ {
		s0 := samples[i]
		next := i + 1
		if next >= oscTableSize {
			next = 0
		}
		entries[i] = waveEntry{val: s0, delta: samples[next] - s0}
	}
	return entries
}

func getSineTable() []waveEntry {
	oscSineOnce.Do(func() {
		step := 2.0 * math.Pi / float64(oscTableSize)
		samples := make([]float32, oscTableSize)
		for i := range samples {
			samples[i] = float32(math.Sin(float64(i) * step))
		}
		oscSineTable = buildWaveEntries(samples)
	})
	return oscSineTable
}

func getOscIFFTPlan() *FftPlan64 {
	oscPlanOnce.Do(func() {
		oscIFFTPlan = NewFftPlan64(oscTableSize)
	})
	return oscIFFTPlan
}

func wavetableFor(oscType OscillatorType, harmonics int) []waveEntry {
	if oscType == OscSine {
		return getSineTable()
	}
	bucket := ((harmonics + 3) / 4) * 4
	key := int32(oscType)*100000 + int32(bucket)

	oscCacheMu.Lock()
	if tbl, ok := oscCache[key]; ok {
		oscCacheMu.Unlock()
		return tbl
	}
	oscCacheMu.Unlock()

	limit := min(max(bucket, 1), oscHalfSize-1)
	spectrum := make([]Complex64, oscTableSize)
	nScale := -0.5 * float64(oscTableSize)
	setHarmonic := func(k int, amp float64) {
		im := nScale * amp
		spectrum[k] = Complex64{Re: 0, Im: im}
		spectrum[oscTableSize-k] = Complex64{Re: 0, Im: -im}
	}

	switch oscType {
	case OscSine:
		setHarmonic(1, 1.0)
	case OscSquare:
		for k := 1; k <= limit; k += 2 {
			setHarmonic(k, 4.0/(math.Pi*float64(k)))
		}
	case OscSawtooth:
		for k := 1; k <= limit; k++ {
			sign := 1.0
			if k&1 == 0 {
				sign = -1.0
			}
			setHarmonic(k, (2.0/math.Pi)*sign/float64(k))
		}
	case OscTriangle:
		sign := 1.0
		for k := 1; k <= limit; k += 2 {
			setHarmonic(k, (8.0/(math.Pi*math.Pi))*sign/float64(k*k))
			sign = -sign
		}
	}

	getOscIFFTPlan().Inverse(spectrum)
	samples := make([]float32, oscTableSize)
	for i, c := range spectrum {
		samples[i] = float32(c.Re)
	}
	table := buildWaveEntries(samples)

	oscCacheMu.Lock()
	if existing, ok := oscCache[key]; ok {
		oscCacheMu.Unlock()
		return existing
	}
	oscCache[key] = table
	oscCacheMu.Unlock()
	return table
}

// OscillatorState maintains fixed-point phase and cached band-limited wavetable lookup.
type OscillatorState struct {
	phase64     uint64
	cachedKey   int32
	cachedTable []waveEntry
}

// NewOscillatorState constructs an OscillatorState starting at phase 0.
func NewOscillatorState() OscillatorState {
	return OscillatorState{
		phase64:     0,
		cachedKey:   -1,
		cachedTable: getSineTable(),
	}
}

// Phase returns the current phase in [0, 1).
func (s *OscillatorState) Phase() float64 {
	return float64(s.phase64) / twoTo64
}

// SetPhase sets the phase in turns (wrapped into [0, 1)).
func (s *OscillatorState) SetPhase(turns float64) {
	s.phase64 = turnsToU64(turns)
}

func turnsToU64(turns float64) uint64 {
	if math.IsNaN(turns) || math.IsInf(turns, 0) {
		return 0
	}
	inc := turns - math.Floor(turns)
	if !(inc >= 0.0 && inc < 1.0) {
		return 0
	}
	scaled := math.Round(inc * twoTo64)
	if scaled >= twoTo64 || scaled < 0.0 {
		return 0
	}
	return uint64(scaled)
}

func oscHarmonicCount(peakFreq, sampleRate float64) int {
	if math.IsNaN(peakFreq) || math.IsInf(peakFreq, 0) || peakFreq <= 0.0 {
		return 1
	}
	ratio := (sampleRate * 0.5) / peakFreq
	if !(ratio < float64(oscMaxHarmonics)) {
		return oscMaxHarmonics
	}
	h := int(ratio)
	if h < 1 {
		return 1
	}
	return h
}

func (s *OscillatorState) tableFor(oscType OscillatorType, harmonics int) []waveEntry {
	if oscType == OscSine {
		return getSineTable()
	}
	bucket := ((harmonics + 3) / 4) * 4
	key := int32(oscType)*100000 + int32(bucket)
	if key != s.cachedKey {
		s.cachedTable = wavetableFor(oscType, harmonics)
		s.cachedKey = key
	}
	return s.cachedTable
}

// Render generates audio-rate frequency-modulated samples into out.
func (s *OscillatorState) Render(oscType OscillatorType, freqHz []float32, sampleRate float64, out []float32) {
	count := min(len(freqHz), len(out))
	if count == 0 {
		return
	}
	var peakFreq float32
	if oscType != OscSine {
		peakFreq = PeakAbsF32(freqHz[:count])
	}
	harmonics := oscHarmonicCount(float64(peakFreq), sampleRate)
	invRate := 1.0 / sampleRate
	invRateScaled := twoTo64 * invRate
	p := s.phase64

	var tbl []waveEntry
	if oscType == OscSine {
		tbl = getSineTable()
	} else {
		tbl = s.tableFor(oscType, harmonics)
	}

	for i := 0; i < count; i++ {
		f := float64(freqHz[i])
		if f >= 0.0 && f < sampleRate {
			scaled := f * invRateScaled
			var inc uint64
			if scaled < twoTo64 && scaled >= 0.0 {
				inc = uint64(scaled)
			}
			p += inc
		} else {
			p += turnsToU64(f * invRate)
		}
		e := tbl[p>>51]
		frac := float32((p>>27)&0x00FFFFFF) * inv24
		out[i] = e.val + e.delta*frac
	}
	s.phase64 = p
}

// RenderConstant generates constant-frequency band-limited waveform samples into out.
func (s *OscillatorState) RenderConstant(oscType OscillatorType, freqHz, sampleRate float64, out []float32) {
	count := len(out)
	if count == 0 {
		return
	}
	harmonics := 1
	if oscType != OscSine {
		harmonics = oscHarmonicCount(math.Abs(freqHz), sampleRate)
	}
	inc64 := turnsToU64(freqHz / sampleRate)
	inc2 := inc64 + inc64
	inc3 := inc2 + inc64
	inc4 := inc2 + inc2
	p := s.phase64

	var tbl []waveEntry
	if oscType == OscSine {
		tbl = getSineTable()
	} else {
		tbl = s.tableFor(oscType, harmonics)
	}

	i := 0
	for i+4 <= count {
		p0 := p + inc64
		p1 := p + inc2
		p2 := p + inc3
		p3 := p + inc4
		p = p3
		e0 := tbl[p0>>51]
		e1 := tbl[p1>>51]
		e2 := tbl[p2>>51]
		e3 := tbl[p3>>51]
		f0 := float32((p0>>27)&0x00FFFFFF) * inv24
		f1 := float32((p1>>27)&0x00FFFFFF) * inv24
		f2 := float32((p2>>27)&0x00FFFFFF) * inv24
		f3 := float32((p3>>27)&0x00FFFFFF) * inv24
		out[i] = e0.val + e0.delta*f0
		out[i+1] = e1.val + e1.delta*f1
		out[i+2] = e2.val + e2.delta*f2
		out[i+3] = e3.val + e3.delta*f3
		i += 4
	}
	for ; i < count; i++ {
		p += inc64
		e := tbl[p>>51]
		t := float32((p>>27)&0x00FFFFFF) * inv24
		out[i] = e.val + e.delta*t
	}
	s.phase64 = p
}

// OscillatorNode implements a Web Audio OscillatorNode.
type OscillatorNode struct {
	OscType    OscillatorType
	Frequency  *AudioParam
	Detune     *AudioParam
	StartFrame *int64
	StopFrame  *int64

	state            OscillatorState
	freqScratch      []float32
	detuneScratch    []float32
	cachedDetuneVal  float64
	cachedDetuneMult float64
}

// NewOscillatorNode constructs an OscillatorNode with Web Audio defaults.
func NewOscillatorNode() *OscillatorNode {
	return &OscillatorNode{
		OscType:          OscSine,
		Frequency:        NewAudioParam(DefaultOscillatorFrequency),
		Detune:           NewAudioParam(DefaultOscillatorDetune),
		state:            NewOscillatorState(),
		freqScratch:      make([]float32, 128),
		detuneScratch:    make([]float32, 128),
		cachedDetuneVal:  0.0,
		cachedDetuneMult: 1.0,
	}
}

// ScheduleStart schedules oscillator playback starting at atFrame.
func (n *OscillatorNode) ScheduleStart(atFrame int64) {
	v := atFrame
	n.StartFrame = &v
}

// ScheduleStop schedules oscillator playback stopping at atFrame.
func (n *OscillatorNode) ScheduleStop(atFrame int64) {
	v := atFrame
	n.StopFrame = &v
}

// ProcessBlock renders one mono quantum into outBase[:count]. Returns true when silent.
func (n *OscillatorNode) ProcessBlock(
	outBase []float32,
	count int,
	quantumStart int64,
	sampleRate float64,
	freqEval *ParamEvaluator,
	detuneEval *ParamEvaluator,
) bool {
	if n.StartFrame == nil {
		return true
	}
	startF := *n.StartFrame
	stopF := int64(math.MaxInt64)
	if n.StopFrame != nil {
		stopF = *n.StopFrame
	}
	if quantumStart+int64(count) <= startF || quantumStart >= stopF {
		return true
	}

	t0 := float64(quantumStart) / sampleRate
	constFreq, okFreq := freqEval.ConstantValue(t0, count, sampleRate)
	constDetune, okDetune := detuneEval.ConstantValue(t0, count, sampleRate)

	if okFreq && okDetune {
		effFreq := constFreq
		if constDetune != 0.0 {
			if constDetune != n.cachedDetuneVal {
				n.cachedDetuneVal = constDetune
				n.cachedDetuneMult = math.Pow(2.0, constDetune/1200.0)
			}
			effFreq = constFreq * n.cachedDetuneMult
		}
		n.state.RenderConstant(n.OscType, effFreq, sampleRate, outBase[:count])
	} else {
		if len(n.freqScratch) < count {
			n.freqScratch = make([]float32, count)
		}
		if okFreq {
			fillF32(n.freqScratch[:count], float32(constFreq))
		} else {
			freqEval.Render(t0, count, sampleRate, n.freqScratch[:count])
		}
		if okDetune {
			if constDetune != 0.0 {
				mult := float32(math.Pow(2.0, constDetune/1200.0))
				for i := 0; i < count; i++ {
					n.freqScratch[i] *= mult
				}
			}
		} else {
			if len(n.detuneScratch) < count {
				n.detuneScratch = make([]float32, count)
			}
			detuneEval.Render(t0, count, sampleRate, n.detuneScratch[:count])
			for i := 0; i < count; i++ {
				det := n.detuneScratch[i]
				if det != 0.0 {
					n.freqScratch[i] *= float32(math.Pow(2.0, float64(det)/1200.0))
				}
			}
		}
		n.state.Render(n.OscType, n.freqScratch[:count], sampleRate, outBase[:count])
	}

	if quantumStart < startF {
		lead := min(count, int(startF-quantumStart))
		clear(outBase[:lead])
	}
	if quantumStart+int64(count) > stopF {
		keep := int(max(stopF-quantumStart, 0))
		if keep < count {
			clear(outBase[keep:count])
		}
	}
	return false
}
