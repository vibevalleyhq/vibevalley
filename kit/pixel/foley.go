package pixel

import (
	"encoding/binary"
	"math"
)

const (
	foleySampleRate = 32000
	foleyMasterGain = 0.42
)

// SoundKind identifies a cozy 16-bit procedural pixel-art SFX.
type SoundKind string

const (
	SoundFoldUp       SoundKind = "foldUp"
	SoundCardTap      SoundKind = "cardTap"
	SoundHarvestStamp SoundKind = "harvestStamp"
	SoundPaperStep    SoundKind = "paperStep"
	SoundHarvestChime SoundKind = "harvestChime"
	SoundAlertSoft    SoundKind = "alertSoft"
)

type synthWave uint8

const (
	waveTriangle synthWave = iota
	wavePulse25
)

type synthNote struct {
	freq   float32
	startS float32
	durS   float32
	wave   synthWave
	amp    float32
}

// SynthesizeWAV synthesizes a crisp, warm 16-bit cozy retro PCM16 WAV buffer
// for kind with zero disk assets.
func SynthesizeWAV(kind SoundKind) []byte {
	var samples []float32
	switch kind {
	case SoundFoldUp:
		samples = synthNotes([]synthNote{
			{440.0, 0.0, 0.08, waveTriangle, 0.7},
			{659.25, 0.05, 0.14, waveTriangle, 0.65},
		}, 0.22)
	case SoundCardTap:
		samples = synthNotes([]synthNote{
			{587.33, 0.0, 0.055, wavePulse25, 0.55},
			{880.0, 0.015, 0.05, waveTriangle, 0.4},
		}, 0.09)
	case SoundHarvestStamp:
		samples = synthNotes([]synthNote{
			{220.0, 0.0, 0.09, waveTriangle, 0.8},
			{523.25, 0.03, 0.11, wavePulse25, 0.45},
		}, 0.16)
	case SoundPaperStep:
		samples = synthNotes([]synthNote{
			{330.0, 0.0, 0.035, waveTriangle, 0.35},
		}, 0.055)
	case SoundHarvestChime:
		samples = synthNotes([]synthNote{
			{523.25, 0.00, 0.12, wavePulse25, 0.55},
			{659.25, 0.06, 0.12, wavePulse25, 0.55},
			{783.99, 0.12, 0.14, waveTriangle, 0.70},
			{1046.5, 0.18, 0.20, waveTriangle, 0.72},
		}, 0.40)
	case SoundAlertSoft:
		samples = synthNotes([]synthNote{
			{392.0, 0.0, 0.08, waveTriangle, 0.65},
			{329.63, 0.07, 0.11, waveTriangle, 0.55},
		}, 0.20)
	default:
		samples = synthNotes([]synthNote{
			{440.0, 0.0, 0.06, waveTriangle, 0.5},
		}, 0.08)
	}
	pcm := make([]int16, len(samples))
	for i, s := range samples {
		clamped := clampF32(s, -1.0, 1.0)
		pcm[i] = int16(clamped * 32767.0)
	}
	return encodeWAVPCM16(foleySampleRate, 1, pcm)
}

func synthNotes(notes []synthNote, totalSec float32) []float32 {
	total := int(math.Round(float64(totalSec * foleySampleRate)))
	if total < 1 {
		total = 1
	}
	buf := make([]float32, total)
	for _, n := range notes {
		start := int(math.Round(float64(n.startS * foleySampleRate)))
		length := int(math.Max(1.0, math.Round(float64(n.durS*foleySampleRate))))
		end := start + length
		if end > total {
			end = total
		}
		for i := 0; start+i < end; i++ {
			t := float32(i) / foleySampleRate
			u := float32(i) / float32(length)
			attack := u * 18.0
			if attack > 1.0 {
				attack = 1.0
			}
			decay := float32(math.Pow(float64(1.0-u), 1.8))
			env := attack * decay
			phase := fractF32(t * n.freq)
			var raw float32
			switch n.wave {
			case waveTriangle:
				raw = 1.0 - 4.0*absF32(phase-0.5)
			case wavePulse25:
				sq := float32(-0.3)
				if phase < 0.25 {
					sq = 0.7
				}
				tri := 1.0 - 4.0*absF32(phase-0.5)
				raw = sq*0.45 + tri*0.55
			}
			buf[start+i] += raw * env * n.amp * foleyMasterGain
		}
	}
	for i := range buf {
		buf[i] = clampF32(buf[i], -0.95, 0.95)
	}
	return buf
}

func encodeWAVPCM16(sampleRate uint32, channels uint16, samples []int16) []byte {
	dataSize := uint32(len(samples) * 2)
	byteRate := sampleRate * uint32(channels) * 2
	blockAlign := channels * 2
	out := make([]byte, 44+dataSize)
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], 36+dataSize)
	copy(out[8:12], "WAVE")
	copy(out[12:16], "fmt ")
	binary.LittleEndian.PutUint32(out[16:20], 16)
	binary.LittleEndian.PutUint16(out[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(out[22:24], channels)
	binary.LittleEndian.PutUint32(out[24:28], sampleRate)
	binary.LittleEndian.PutUint32(out[28:32], byteRate)
	binary.LittleEndian.PutUint16(out[32:34], blockAlign)
	binary.LittleEndian.PutUint16(out[34:36], 16)
	copy(out[36:40], "data")
	binary.LittleEndian.PutUint32(out[40:44], dataSize)
	for i, s := range samples {
		binary.LittleEndian.PutUint16(out[44+i*2:46+i*2], uint16(s))
	}
	return out
}
