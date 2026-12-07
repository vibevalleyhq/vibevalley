package audio

import (
	"bytes"
	"io"
	"math"
	"testing"

	mygoaudio "github.com/egoist/mygo/audio"

	"vibevalley.dev/vibevalley/kit/audio/dsp"
)

func TestTopLevelWavRoundTripAndErrors(t *testing.T) {
	samples := []int16{0, 1234, -1234, 32767, -32768, 42}
	wav := EncodeWavPCM16(24000, 2, samples)
	if string(wav[:4]) != "RIFF" || string(wav[8:16]) != "WAVEfmt " {
		t.Fatal("invalid PCM16 WAV header")
	}
	dec, err := DecodeWavPCM16(wav)
	if err != nil {
		t.Fatalf("DecodeWavPCM16: %v", err)
	}
	if dec.SampleRate != 24000 || dec.Channels != 2 || len(dec.Samples) != len(samples) {
		t.Fatalf("unexpected decoded WAV: %+v", dec)
	}
	for i := range samples {
		if dec.Samples[i] != samples[i] {
			t.Fatalf("sample[%d]=%d want %d", i, dec.Samples[i], samples[i])
		}
	}

	// Float -> PCM16 clamping & validation
	interleaved := []float32{0.0, 1.5, -2.0, float32(math.NaN())}
	fWav, err := EncodeWavPCM16Float(48000, 2, interleaved)
	if err != nil {
		t.Fatalf("EncodeWavPCM16Float: %v", err)
	}
	fDec, err := DecodeWavPCM16(fWav)
	if err != nil {
		t.Fatalf("DecodeWavPCM16: %v", err)
	}
	want := []int16{0, 32767, -32767, 0}
	for i, w := range want {
		if fDec.Samples[i] != w {
			t.Fatalf("clamped sample[%d]=%d want %d", i, fDec.Samples[i], w)
		}
	}

	if _, err := EncodeWavPCM16Float(48000, 2, []float32{0.1, 0.2, 0.3}); err == nil {
		t.Fatal("expected error for misaligned interleaved slice")
	}
}

func TestAll29SynthSFXDeterminismBoundsAndWav(t *testing.T) {
	sounds := AllUiSounds()
	if len(sounds) != 29 {
		t.Fatalf("expected 29 UI sounds, got %d", len(sounds))
	}

	seen := make(map[string]bool)
	for _, s := range sounds {
		name := s.String()
		if name == "unknown" || seen[name] {
			t.Fatalf("invalid or duplicate sound name %q", name)
		}
		seen[name] = true
		parsed, ok := ParseUiSound(name)
		if !ok || parsed != s {
			t.Fatalf("ParseUiSound(%q) = (%v, %v), want %v", name, parsed, ok, s)
		}

		// Determinism for float32 samples & WAV bytes
		f1 := RenderSynthSamples(s, 42)
		f2 := RenderSynthSamples(s, 42)
		if len(f1) == 0 || len(f1) != len(f2) {
			t.Fatalf("%s: empty or non-deterministic length %d vs %d", name, len(f1), len(f2))
		}
		var peak float32
		for i := range f1 {
			if f1[i] != f2[i] {
				t.Fatalf("%s: non-deterministic sample at %d", name, i)
			}
			if math.IsNaN(float64(f1[i])) || math.IsInf(float64(f1[i]), 0) || f1[i] < -1.0 || f1[i] > 1.0 {
				t.Fatalf("%s: out-of-bounds sample %v at %d", name, f1[i], i)
			}
			a := f1[i]
			if a < 0 {
				a = -a
			}
			if a > peak {
				peak = a
			}
		}
		if peak < 0.01 {
			t.Fatalf("%s: output too quiet / silent (peak=%v)", name, peak)
		}

		wav1 := RenderSynthWav(s, 42)
		wav2 := RenderSynthWav(s, 42)
		if !bytes.Equal(wav1, wav2) {
			t.Fatalf("%s: non-deterministic WAV output", name)
		}
		dec, err := DecodeWavPCM16(wav1)
		if err != nil {
			t.Fatalf("%s: DecodeWavPCM16 failed: %v", name, err)
		}
		if dec.SampleRate != SynthRate || dec.Channels != 1 || len(dec.Samples) != len(f1) {
			t.Fatalf("%s: unexpected WAV format rate=%d ch=%d len=%d", name, dec.SampleRate, dec.Channels, len(dec.Samples))
		}
		pcm := RenderSynthPCM16(s, 42)
		for i := range pcm {
			if pcm[i] != dec.Samples[i] {
				t.Fatalf("%s: PCM16 mismatch at %d", name, i)
			}
		}

		// Also verify mygo/audio natively decodes our WAV
		if snd, err := mygoaudio.DecodeSound(wav1); err != nil || snd.Duration() <= 0 {
			t.Fatalf("%s: mygoaudio.DecodeSound failed: err=%v", name, err)
		}
	}

	// Verify seed changes noise-driven presets
	if bytes.Equal(RenderSynthWav(SoundWater, 1), RenderSynthWav(SoundWater, 999)) {
		t.Fatal("expected different seeds to produce distinct noise variations for SoundWater")
	}
}

func TestMyGoAudioBridgeAndDecoders(t *testing.T) {
	// SynthSound
	snd := SynthSound(SoundCoin, 7)
	if snd.Duration() <= 0 {
		t.Fatalf("expected positive SynthSound duration, got %v", snd.Duration())
	}

	// PCM16ToSound and WAVToSound
	pcm := RenderSynthPCM16(SoundTap, 1)
	pcmSnd, err := PCM16ToSound(int(SynthRate), 1, pcm)
	if err != nil || pcmSnd.Duration() <= 0 {
		t.Fatalf("PCM16ToSound failed: %v", err)
	}
	wavSnd, err := WAVToSound(RenderSynthWav(SoundHarvest, 1))
	if err != nil || wavSnd.Duration() <= 0 {
		t.Fatalf("WAVToSound failed: %v", err)
	}

	// GraphToSound and streaming GraphDecoder parity against AudioGraph.Render()
	buildGraph := func() *dsp.AudioGraph {
		sr := 48000.0
		g := dsp.NewAudioGraph(2, 1000, sr)
		osc := g.CreateNode(dsp.NodeOscillator)
		_ = g.SetOscillatorType(osc, dsp.OscSine)
		pf, _ := g.Param(osc, dsp.ParamFrequency)
		pf.SetValue(440.0)
		pan := g.CreateNode(dsp.NodePanner)
		pp, _ := g.Param(pan, dsp.ParamPan)
		pp.SetValue(-0.5)
		_ = g.Connect(osc, pan)
		_ = g.Connect(pan, dsp.DestinationID)
		_ = g.ScheduleStart(osc, 0.0, 0.0)
		return g
	}

	refPlanar := buildGraph().Render()
	gSound, err := GraphToSound(buildGraph())
	if err != nil || gSound.Duration() <= 0 {
		t.Fatalf("GraphToSound failed: %v", err)
	}

	dec, err := NewGraphDecoder(buildGraph())
	if err != nil {
		t.Fatalf("NewGraphDecoder: %v", err)
	}
	if dec.SampleRate() != 48000 || dec.Channels() != 2 || dec.Len() != 1000 {
		t.Fatalf("unexpected GraphDecoder metadata: sr=%d ch=%d len=%d", dec.SampleRate(), dec.Channels(), dec.Len())
	}

	// Stream in odd-sized chunks (e.g. 73 stereo frames = 146 samples)
	buf := make([]float32, 73*2)
	var collected []float32
	for {
		n, err := dec.Read(buf)
		collected = append(collected, buf[:n]...)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("GraphDecoder.Read error: %v", err)
		}
	}
	if len(collected) != 1000*2 {
		t.Fatalf("collected %d samples, want 2000", len(collected))
	}
	for i := 0; i < 1000; i++ {
		if collected[i*2] != refPlanar[0][i] || collected[i*2+1] != refPlanar[1][i] {
			t.Fatalf("frame %d mismatch: got (%v,%v) want (%v,%v)", i, collected[i*2], collected[i*2+1], refPlanar[0][i], refPlanar[1][i])
		}
	}

	// Seek backward & verify exact replay
	if err := dec.SetPosition(100); err != nil {
		t.Fatalf("SetPosition(100) failed: %v", err)
	}
	small := make([]float32, 10*2)
	n, err := dec.Read(small)
	if err != nil || n != 20 {
		t.Fatalf("post-seek Read got (%d, %v)", n, err)
	}
	for i := 0; i < 10; i++ {
		if small[i*2] != refPlanar[0][100+i] || small[i*2+1] != refPlanar[1][100+i] {
			t.Fatalf("post-seek frame %d mismatch", 100+i)
		}
	}
	if err := dec.SetPosition(-1); err == nil {
		t.Fatal("expected error for negative seek")
	}
	if err := dec.SetPosition(1001); err == nil {
		t.Fatal("expected error for past-end seek")
	}

	// Integration with mygoaudio.ReadSound and mygoaudio.NewPlayer (paused, no hardware opened)
	dec2, err := NewGraphDecoder(buildGraph())
	if err != nil {
		t.Fatal(err)
	}
	readSnd, err := mygoaudio.ReadSound(dec2)
	if err != nil || readSnd.Duration() != gSound.Duration() {
		t.Fatalf("mygoaudio.ReadSound mismatch: err=%v dur=%v want %v", err, readSnd.Duration(), gSound.Duration())
	}

	player, err := NewGraphPlayer(buildGraph())
	if err != nil {
		t.Fatalf("NewGraphPlayer: %v", err)
	}
	defer player.Close()
	if player.Duration() != gSound.Duration() {
		t.Fatalf("player.Duration()=%v want %v", player.Duration(), gSound.Duration())
	}
	player.SetVolume(0.5).SetLoop(true)
	if player.Volume() != 0.5 || !player.Loop() {
		t.Fatal("player volume/loop settings did not persist")
	}

	// PlanarDecoder & SampleBufferToSound & PCM16Decoder
	sb := dsp.NewSampleBufferFromChannels(refPlanar, 48000.0)
	sbSnd, err := SampleBufferToSound(sb)
	if err != nil || sbSnd.Duration() != gSound.Duration() {
		t.Fatalf("SampleBufferToSound failed: %v", err)
	}
	pDec, err := NewSampleBufferDecoder(sb)
	if err != nil {
		t.Fatal(err)
	}
	if rs, err := mygoaudio.ReadSound(pDec); err != nil || rs.Duration() != gSound.Duration() {
		t.Fatalf("PlanarDecoder ReadSound failed: %v", err)
	}

	pcmDec, err := NewPCM16Decoder(int(SynthRate), 1, pcm)
	if err != nil {
		t.Fatal(err)
	}
	if rs, err := mygoaudio.ReadSound(pcmDec); err != nil || rs.Duration() != pcmSnd.Duration() {
		t.Fatalf("PCM16Decoder ReadSound failed: %v", err)
	}
}
