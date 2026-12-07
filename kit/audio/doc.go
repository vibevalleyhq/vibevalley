// Package audio provides pure-Go (CGO_ENABLED=0) audio primitives ported from v/audio:
//   - PCM-16 and IEEE float32 RIFF/WAVE encoding, decoding, and file writing
//   - All 29 procedural UI and foley synthesized sound effects (32 kHz mono)
//   - Playback bridge adapting WAV, PCM-16, synth SFX, SampleBuffer, and streaming
//     kit/audio/dsp.AudioGraph output to github.com/egoist/mygo/audio.
//
// Full offline Web Audio DSP graph, biquad, compressor, convolver, delay, FFT,
// EBU R128 loudness, lookahead limiter, onset/spectrogram analysis, and multi-stem
// project mixing live in kit/audio/dsp.
package audio
