package audio_test

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"vibevalley.dev/vibevalley/kit/audio"
)

func TestWavPCM16AndF32RoundTrip(t *testing.T) {
	pcm := []int16{-32768, -16384, 0, 16384, 32767, 1024}
	wav := audio.EncodeWavPCM16(44100, 2, pcm)
	dec, err := audio.DecodeWavPCM16(wav)
	if err != nil {
		t.Fatalf("DecodeWavPCM16: %v", err)
	}
	if dec.SampleRate != 44100 || dec.Channels != 2 || len(dec.Samples) != len(pcm) {
		t.Fatalf("unexpected PCM16 metadata: %+v", dec)
	}
	for i := range pcm {
		if dec.Samples[i] != pcm[i] {
			t.Fatalf("sample %d = %d, want %d", i, dec.Samples[i], pcm[i])
		}
	}

	left := []float32{0, 0.5, -0.5, 1.0}
	right := []float32{0.25, -0.25, 0.75, -1.0}
	f32Wav, err := audio.EncodeWavF32(left, right, 48000)
	if err != nil {
		t.Fatalf("EncodeWavF32: %v", err)
	}
	decF32, err := audio.DecodeWavF32(f32Wav)
	if err != nil {
		t.Fatalf("DecodeWavF32: %v", err)
	}
	if decF32.SampleRate != 48000 || decF32.Channels != 2 || !decF32.IsFloat || len(decF32.Samples) != 8 {
		t.Fatalf("unexpected F32 metadata: %+v", decF32)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "out.wav")
	if err := audio.WriteWavI16(path, left, right, 16000); err != nil {
		t.Fatalf("WriteWavI16: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read written wav: %v", err)
	}
	decFile, err := audio.DecodeWavF32(raw)
	if err != nil {
		t.Fatalf("DecodeWavF32 file: %v", err)
	}
	if decFile.SampleRate != 16000 || math.Abs(float64(decFile.Samples[2]-0.5)) > 1e-3 {
		t.Fatalf("unexpected decoded file: %+v", decFile)
	}
}
