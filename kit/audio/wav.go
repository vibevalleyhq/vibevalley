package audio

import (
	"io"

	"vibevalley.dev/vibevalley/kit/audio/dsp"
)

// DecodedPCM16 holds a decoded 16-bit signed PCM RIFF/WAVE payload.
type DecodedPCM16 = dsp.DecodedPCM16

// DecodedF32 holds a decoded RIFF/WAVE payload as interleaved normalized float32 samples.
type DecodedF32 = dsp.DecodedF32

// F32ToI16 converts a normalized float32 sample to signed 16-bit PCM with symmetric
// rounding and clamping, mapping NaN/Inf to 0.
func F32ToI16(sample float32) int16 {
	return dsp.F32ToI16(sample)
}

// I16ToF32 converts a signed 16-bit PCM sample to normalized float32 in [-1, 1].
func I16ToF32(sample int16) float32 {
	return dsp.I16ToF32(sample)
}

// WavHeaderPCM16 builds the 44-byte RIFF/WAVE header for uncompressed 16-bit signed PCM audio.
func WavHeaderPCM16(sampleRate uint32, channels uint16, dataBytes uint32) [44]byte {
	return dsp.WavHeaderPCM16(sampleRate, channels, dataBytes)
}

// WavWithHeaderPCM16 allocates a WAV buffer initialized with the 44-byte PCM16 header
// and room for dataBytes of PCM payload.
func WavWithHeaderPCM16(sampleRate uint32, channels uint16, dataBytes uint32) []byte {
	return dsp.WavWithHeaderPCM16(sampleRate, channels, dataBytes)
}

// EncodeWavPCM16 encodes interleaved 16-bit signed PCM samples into a complete RIFF/WAVE buffer.
func EncodeWavPCM16(sampleRate uint32, channels uint16, samples []int16) []byte {
	return dsp.EncodeWavPCM16(sampleRate, channels, samples)
}

// WriteWavHeader writes a 44-byte RIFF/WAVE header for PCM or IEEE float audio.
func WriteWavHeader(w io.Writer, channels uint16, sampleRate uint32, bitsPerSample uint16, isFloat bool, frames int) error {
	return dsp.WriteWavHeader(w, channels, sampleRate, bitsPerSample, isFloat, frames)
}

// EncodeWavI16 encodes stereo float32 channels into a 16-bit PCM RIFF/WAVE buffer.
func EncodeWavI16(left, right []float32, sampleRate uint32) ([]byte, error) {
	return dsp.EncodeWavI16(left, right, sampleRate)
}

// EncodeWavF32 encodes stereo float32 channels into a 32-bit IEEE float RIFF/WAVE buffer.
func EncodeWavF32(left, right []float32, sampleRate uint32) ([]byte, error) {
	return dsp.EncodeWavF32(left, right, sampleRate)
}

// EncodeWavPCM16Float encodes interleaved float32 samples (mono, stereo, or multi-channel)
// into a 16-bit PCM RIFF/WAVE buffer with validation and clamping.
func EncodeWavPCM16Float(sampleRate uint32, channels uint16, interleaved []float32) ([]byte, error) {
	return dsp.EncodeWavPCM16Float(sampleRate, channels, interleaved)
}

// WriteWavI16 writes stereo float32 channels to path as a 16-bit PCM RIFF/WAVE file.
func WriteWavI16(path string, left, right []float32, sampleRate uint32) error {
	return dsp.WriteWavI16(path, left, right, sampleRate)
}

// WriteWavF32 writes stereo float32 channels to path as a 32-bit IEEE float RIFF/WAVE file.
func WriteWavF32(path string, left, right []float32, sampleRate uint32) error {
	return dsp.WriteWavF32(path, left, right, sampleRate)
}

// DecodeWavPCM16 validates and decodes a 16-bit PCM RIFF/WAVE buffer.
func DecodeWavPCM16(raw []byte) (*DecodedPCM16, error) {
	return dsp.DecodeWavPCM16(raw)
}

// DecodeWavF32 validates and decodes a 16-bit PCM or 32-bit IEEE float RIFF/WAVE buffer
// into interleaved float32 samples.
func DecodeWavF32(raw []byte) (*DecodedF32, error) {
	return dsp.DecodeWavF32(raw)
}
