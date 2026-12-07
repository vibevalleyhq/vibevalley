package dsp

import (
	"math"
	"slices"
)

// LoudnessReport summarizes EBU R128 integrated loudness (LUFS) and 4x oversampled true peak (dBTP).
type LoudnessReport struct {
	IntegratedLUFS float64
	HasIntegrated  bool
	TruePeakDBTP   float64
}

// MeasureLoudness measures EBU R128 integrated loudness and 4x true peak for 48 kHz stereo audio.
func MeasureLoudness(left, right []float32) LoudnessReport {
	lufs, ok := LoudnessIntegrated(left, right, 0, -1)
	tp := LoudnessTruePeak(left, right, 0, -1)
	return LoudnessReport{
		IntegratedLUFS: lufs,
		HasIntegrated:  ok,
		TruePeakDBTP:   tp,
	}
}

// HannWindow returns a periodic (denormalized) Hann window of length n: 0.5 * (1 - cos(2*pi*k/n)).
func HannWindow(n int) []float32 {
	if n <= 0 {
		return nil
	}
	step := 2.0 * math.Pi / float64(n)
	w := make([]float32, n)
	for k := 0; k < n; k++ {
		w[k] = float32(0.5 * (1.0 - math.Cos(float64(k)*step)))
	}
	return w
}

// DetectOnsets performs spectral-flux onset detection matching v/audio/src/dsp/listen.rs.
func DetectOnsets(mono []float32, sampleRate float64) []float64 {
	const n = 1024
	const half = n / 2
	if len(mono) <= n || sampleRate <= 0.0 {
		return nil
	}
	hop := int(sampleRate / 200.0)
	if hop <= 0 {
		return nil
	}
	fftPlan := NewRealFftPlan32(n)
	window := HannWindow(n)
	frame := make([]float32, n)
	scratch := make([]Complex32, half)
	bins := make([]Complex32, half+1)
	previous := make([]float32, half)
	var flux []float32
	var levels []float64

	for i := 0; i+n <= len(mono); i += hop {
		var energy float32
		for j := 0; j < n; j++ {
			v := mono[i+j] * window[j]
			frame[j] = v
			energy += v * v
		}
		energy /= float32(n)
		fftPlan.Forward(frame, scratch, bins)

		var f float32
		for b := 1; b < half; b++ {
			mag := 2.0 * float32(math.Hypot(float64(bins[b].Re), float64(bins[b].Im)))
			m := float32(math.Log1p(float64(mag)))
			if diff := m - previous[b]; diff > 0 {
				f += diff
			}
			previous[b] = m
		}
		flux = append(flux, f)
		e := math.Max(float64(energy), 1e-12)
		levels = append(levels, 10.0*math.Log10(e))
	}

	if len(flux) == 0 {
		return nil
	}

	maxLevel := math.Inf(-1)
	for _, l := range levels {
		if l > maxLevel {
			maxLevel = l
		}
	}
	gate := maxLevel - 45.0
	loud := make([]bool, len(levels))
	for i, l := range levels {
		loud[i] = l > gate
	}

	sortedFlux := slices.Clone(flux)
	slices.Sort(sortedFlux)
	floor := sortedFlux[int(float64(len(sortedFlux)-1)*0.95)] * 0.02

	var times []float64
	last := -1.0
	around := make([]float32, 0, 41)
	for k := 0; k < len(flux); k++ {
		loudEnd := min(k+3, len(loud)-1)
		anyLoud := false
		for j := k; j <= loudEnd; j++ {
			if loud[j] {
				anyLoud = true
				break
			}
		}
		if !anyLoud {
			continue
		}
		nearStart := max(k-3, 0)
		nearEnd := min(k+3, len(flux)-1)
		nearMax := float32(math.Inf(-1))
		for j := nearStart; j <= nearEnd; j++ {
			if flux[j] > nearMax {
				nearMax = flux[j]
			}
		}
		if flux[k] != nearMax {
			continue
		}
		aroundStart := max(k-20, 0)
		aroundEnd := min(k+20, len(flux)-1)
		around = append(around[:0], flux[aroundStart:aroundEnd+1]...)
		slices.Sort(around)
		median := around[len(around)/2]
		t := (float64(k*hop) + float64(n)/2.0) / sampleRate
		if flux[k] > median*1.5+floor && t-last >= 0.03 {
			times = append(times, t)
			last = t
		}
	}
	return times
}

// IntensityRGB maps normalized intensity x in [0, 1] onto the black-violet-red-yellow-white ramp.
func IntensityRGB(x float64) [3]uint8 {
	stops := [5][3]float64{
		{0.0, 0.0, 0.0},
		{0.35, 0.05, 0.55},
		{0.85, 0.1, 0.2},
		{1.0, 0.8, 0.1},
		{1.0, 1.0, 1.0},
	}
	t := x * float64(len(stops)-1)
	i := min(len(stops)-2, max(int(t), 0))
	f := t - float64(i)
	mix := func(a, b float64) uint8 {
		v := (a + (b-a)*f) * 255.0
		if v < 0.0 {
			return 0
		}
		if v > 255.0 {
			return 255
		}
		return uint8(v)
	}
	return [3]uint8{
		mix(stops[i][0], stops[i+1][0]),
		mix(stops[i][1], stops[i+1][1]),
		mix(stops[i][2], stops[i+1][2]),
	}
}

// SpectrogramRGBA renders the stereo master spectrogram as tightly packed RGBA8 pixels (width*height*4).
// Returns (pixels, true), or (nil, false) for invalid dimensions or empty range.
func SpectrogramRGBA(left, right []float32, sampleRate, from, to float64, width, height int) ([]uint8, bool) {
	count := min(len(left), len(right))
	if width <= 0 || height <= 0 || sampleRate <= 0.0 {
		return nil, false
	}
	a := max(int(from*sampleRate), 0)
	b := min(max(int(to*sampleRate), 0), count)
	if b <= a {
		return nil, false
	}
	mono := make([]float32, b-a)
	for i := a; i < b; i++ {
		mono[i-a] = 0.5*left[i] + 0.5*right[i]
	}

	const n = 4096
	const half = n / 2
	fftPlan := NewRealFftPlan32(n)
	window := HannWindow(n)
	var winSum float32
	for _, w := range window {
		winSum += w
	}
	scale := 2.0 / winSum

	denom := float64(max(height-1, 1))
	rows := make([]float64, height)
	for r := 0; r < height; r++ {
		f := 20.0 * math.Pow(1000.0, float64(height-1-r)/denom)
		rows[r] = f / sampleRate * float64(n)
	}

	frame := make([]float32, n)
	scratch := make([]Complex32, half)
	bins := make([]Complex32, half+1)
	mags := make([]float32, half)
	pixels := make([]uint8, width*height*4)

	for col := 0; col < width; col++ {
		centre := len(mono)*col/width + len(mono)/(2*width)
		for i := 0; i < n; i++ {
			j := centre - half + i
			if j >= 0 && j < len(mono) {
				frame[i] = mono[j] * window[i]
			} else {
				frame[i] = 0.0
			}
		}
		fftPlan.Forward(frame, scratch, bins)
		for k := 0; k < half; k++ {
			mags[k] = float32(math.Hypot(float64(bins[k].Re), float64(bins[k].Im)))
		}
		for r, bin := range rows {
			k := min(max(int(math.Round(bin)), 1), half-1)
			m := maxF32(mags[k], maxF32(mags[max(k-1, 1)], mags[min(k+1, half-1)])) * scale
			mv := math.Max(float64(m), 1e-9)
			level := clampF64((20.0*math.Log10(mv)+100.0)/100.0, 0.0, 1.0)
			rgb := IntensityRGB(level)
			o := (r*width + col) * 4
			pixels[o] = rgb[0]
			pixels[o+1] = rgb[1]
			pixels[o+2] = rgb[2]
			pixels[o+3] = 255
		}
	}
	return pixels, true
}
