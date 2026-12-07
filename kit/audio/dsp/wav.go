package dsp

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
)

const wavWriteChunkFrames = 16384

// F32ToI16 converts a normalized float32 sample to signed 16-bit PCM with symmetric
// rounding and clamping, mapping NaN/Inf to 0 (matching v/audio/src/dsp/wav.rs).
func F32ToI16(sample float32) int16 {
	if math.IsNaN(float64(sample)) || math.IsInf(float64(sample), 0) {
		return 0
	}
	clamped := sample
	if clamped < -1.0 {
		clamped = -1.0
	} else if clamped > 1.0 {
		clamped = 1.0
	}
	return int16(math.Round(float64(clamped * 32767.0)))
}

// I16ToF32 converts a signed 16-bit PCM sample into normalized float32 in [-1, 1].
func I16ToF32(sample int16) float32 {
	if sample == math.MinInt16 {
		return -1.0
	}
	return float32(sample) / 32767.0
}

// WavHeaderPCM16 builds the 44-byte RIFF/WAVE header for uncompressed 16-bit signed PCM audio.
func WavHeaderPCM16(sampleRate uint32, channels uint16, dataBytes uint32) [44]byte {
	blockAlign := saturatingMulU16(channels, 2)
	byteRate := saturatingMulU32(sampleRate, uint32(blockAlign))
	riffSize := saturatingAddU32(36, dataBytes)
	var header [44]byte
	copy(header[0:4], "RIFF")
	binary.LittleEndian.PutUint32(header[4:8], riffSize)
	copy(header[8:12], "WAVE")
	copy(header[12:16], "fmt ")
	binary.LittleEndian.PutUint32(header[16:20], 16)
	binary.LittleEndian.PutUint16(header[20:22], 1)
	binary.LittleEndian.PutUint16(header[22:24], channels)
	binary.LittleEndian.PutUint32(header[24:28], sampleRate)
	binary.LittleEndian.PutUint32(header[28:32], byteRate)
	binary.LittleEndian.PutUint16(header[32:34], blockAlign)
	binary.LittleEndian.PutUint16(header[34:36], 16)
	copy(header[36:40], "data")
	binary.LittleEndian.PutUint32(header[40:44], dataBytes)
	return header
}

// WavWithHeaderPCM16 allocates a WAV buffer initialized with the 44-byte PCM16 header
// and capacity for dataBytes of PCM payload.
func WavWithHeaderPCM16(sampleRate uint32, channels uint16, dataBytes uint32) []byte {
	hdr := WavHeaderPCM16(sampleRate, channels, dataBytes)
	wav := make([]byte, 44, 44+uint64(dataBytes))
	copy(wav, hdr[:])
	return wav
}

// EncodeWavPCM16 encodes interleaved 16-bit signed PCM samples into a complete RIFF/WAVE buffer.
func EncodeWavPCM16(sampleRate uint32, channels uint16, samples []int16) []byte {
	dataBytes := uint32(len(samples) * 2)
	wav := WavWithHeaderPCM16(sampleRate, channels, dataBytes)
	for _, s := range samples {
		wav = binary.LittleEndian.AppendUint16(wav, uint16(s))
	}
	return wav
}

// WriteWavHeader writes a 44-byte RIFF WAVE header for interleaved PCM or IEEE float audio.
func WriteWavHeader(w io.Writer, channels uint16, sampleRate uint32, bitsPerSample uint16, isFloat bool, frames int) error {
	if channels == 0 {
		return NewWavInvalidError("WAV channels must be >= 1")
	}
	if sampleRate == 0 {
		return NewWavInvalidError("WAV sample rate must be >= 1")
	}
	if bitsPerSample == 0 || bitsPerSample%8 != 0 {
		return NewWavInvalidError("WAV bits per sample must be a positive multiple of 8")
	}
	if frames < 0 {
		return NewWavLimitError("WAV frame count must be non-negative")
	}

	bytesPerSample := uint32(bitsPerSample / 8)
	blockAlign := uint32(channels) * bytesPerSample
	if blockAlign > math.MaxUint16 {
		return NewWavLimitError("WAV block align overflow")
	}
	byteRate64 := uint64(sampleRate) * uint64(blockAlign)
	if byteRate64 > math.MaxUint32 {
		return NewWavLimitError("WAV byte rate overflow")
	}
	dataBytes64 := uint64(frames) * uint64(blockAlign)
	if dataBytes64 > math.MaxUint32 {
		return NewWavLimitError("WAV data size exceeds 4 GiB RIFF limit")
	}
	dataBytes := uint32(dataBytes64)
	if uint64(dataBytes)+36 > math.MaxUint32 {
		return NewWavLimitError("WAV RIFF size exceeds 4 GiB limit")
	}
	riffSize := 36 + dataBytes
	var formatTag uint16 = 1
	if isFloat {
		formatTag = 3
	}

	var hdr [44]byte
	copy(hdr[0:4], "RIFF")
	binary.LittleEndian.PutUint32(hdr[4:8], riffSize)
	copy(hdr[8:12], "WAVE")
	copy(hdr[12:16], "fmt ")
	binary.LittleEndian.PutUint32(hdr[16:20], 16)
	binary.LittleEndian.PutUint16(hdr[20:22], formatTag)
	binary.LittleEndian.PutUint16(hdr[22:24], channels)
	binary.LittleEndian.PutUint32(hdr[24:28], sampleRate)
	binary.LittleEndian.PutUint32(hdr[28:32], uint32(byteRate64))
	binary.LittleEndian.PutUint16(hdr[32:34], uint16(blockAlign))
	binary.LittleEndian.PutUint16(hdr[34:36], bitsPerSample)
	copy(hdr[36:40], "data")
	binary.LittleEndian.PutUint32(hdr[40:44], dataBytes)

	if _, err := w.Write(hdr[:]); err != nil {
		return NewWavHeaderWriteError(err)
	}
	return nil
}

// EncodeWavI16 encodes stereo float32 channels as an in-memory 16-bit PCM RIFF WAV buffer.
func EncodeWavI16(left, right []float32, sampleRate uint32) ([]byte, error) {
	frames := min(len(left), len(right))
	var out bytes.Buffer
	out.Grow(44 + frames*4)
	if err := WriteWavHeader(&out, 2, sampleRate, 16, false, frames); err != nil {
		return nil, err
	}
	var frame [4]byte
	for i := 0; i < frames; i++ {
		binary.LittleEndian.PutUint16(frame[0:2], uint16(F32ToI16(left[i])))
		binary.LittleEndian.PutUint16(frame[2:4], uint16(F32ToI16(right[i])))
		_, _ = out.Write(frame[:])
	}
	return out.Bytes(), nil
}

// EncodeWavF32 encodes stereo float32 channels as an in-memory 32-bit IEEE float RIFF WAV buffer.
func EncodeWavF32(left, right []float32, sampleRate uint32) ([]byte, error) {
	frames := min(len(left), len(right))
	var out bytes.Buffer
	out.Grow(44 + frames*8)
	if err := WriteWavHeader(&out, 2, sampleRate, 32, true, frames); err != nil {
		return nil, err
	}
	var frame [8]byte
	for i := 0; i < frames; i++ {
		binary.LittleEndian.PutUint32(frame[0:4], math.Float32bits(left[i]))
		binary.LittleEndian.PutUint32(frame[4:8], math.Float32bits(right[i]))
		_, _ = out.Write(frame[:])
	}
	return out.Bytes(), nil
}

// EncodeWavPCM16Float encodes interleaved float32 samples (mono, stereo, or multi-channel)
// into a 16-bit PCM RIFF WAV buffer with validation and clamping.
func EncodeWavPCM16Float(sampleRate uint32, channels uint16, interleaved []float32) ([]byte, error) {
	if channels == 0 {
		return nil, NewWavInvalidError("WAV channels must be >= 1")
	}
	if sampleRate == 0 {
		return nil, NewWavInvalidError("WAV sample rate must be >= 1")
	}
	if len(interleaved)%int(channels) != 0 {
		return nil, NewWavInvalidError("WAV interleaved sample count is not a multiple of channel count")
	}
	frames := len(interleaved) / int(channels)
	var out bytes.Buffer
	out.Grow(44 + len(interleaved)*2)
	if err := WriteWavHeader(&out, channels, sampleRate, 16, false, frames); err != nil {
		return nil, err
	}
	var sample [2]byte
	for _, s := range interleaved {
		binary.LittleEndian.PutUint16(sample[:], uint16(F32ToI16(s)))
		_, _ = out.Write(sample[:])
	}
	return out.Bytes(), nil
}

// WriteWavI16 writes stereo float32 channels to path as a 16-bit PCM RIFF WAV file.
func WriteWavI16(path string, left, right []float32, sampleRate uint32) error {
	frames := min(len(left), len(right))
	_ = os.Remove(path)
	f, err := os.Create(path)
	if err != nil {
		return NewWriteFileError(path, err)
	}
	defer func() { _ = f.Close() }()

	w := bufio.NewWriterSize(f, 256*1024)
	if err := WriteWavHeader(w, 2, sampleRate, 16, false, frames); err != nil {
		return NewWriteFileHeaderError(path, err)
	}

	scratch := make([]byte, wavWriteChunkFrames*4)
	for at := 0; at < frames; {
		n := min(wavWriteChunkFrames, frames-at)
		off := 0
		for i := at; i < at+n; i++ {
			binary.LittleEndian.PutUint16(scratch[off:off+2], uint16(F32ToI16(left[i])))
			binary.LittleEndian.PutUint16(scratch[off+2:off+4], uint16(F32ToI16(right[i])))
			off += 4
		}
		if _, err := w.Write(scratch[:off]); err != nil {
			return NewWriteFileError(path, err)
		}
		at += n
	}
	if err := w.Flush(); err != nil {
		return NewFlushFileError(path, err)
	}
	return nil
}

// WriteWavF32 writes stereo float32 channels to path as a 32-bit IEEE float RIFF WAV file.
func WriteWavF32(path string, left, right []float32, sampleRate uint32) error {
	frames := min(len(left), len(right))
	_ = os.Remove(path)
	f, err := os.Create(path)
	if err != nil {
		return NewWriteFileError(path, err)
	}
	defer func() { _ = f.Close() }()

	w := bufio.NewWriterSize(f, 256*1024)
	if err := WriteWavHeader(w, 2, sampleRate, 32, true, frames); err != nil {
		return NewWriteFileHeaderError(path, err)
	}

	scratch := make([]byte, wavWriteChunkFrames*8)
	for at := 0; at < frames; {
		n := min(wavWriteChunkFrames, frames-at)
		off := 0
		for i := at; i < at+n; i++ {
			binary.LittleEndian.PutUint32(scratch[off:off+4], math.Float32bits(left[i]))
			binary.LittleEndian.PutUint32(scratch[off+4:off+8], math.Float32bits(right[i]))
			off += 8
		}
		if _, err := w.Write(scratch[:off]); err != nil {
			return NewWriteFileError(path, err)
		}
		at += n
	}
	if err := w.Flush(); err != nil {
		return NewFlushFileError(path, err)
	}
	return nil
}

// DecodedPCM16 holds a decoded 16-bit signed PCM RIFF/WAVE payload.
type DecodedPCM16 struct {
	SampleRate uint32
	Channels   uint16
	Samples    []int16
}

// DecodedF32 holds a decoded RIFF/WAVE payload as interleaved normalized float32 samples.
type DecodedF32 struct {
	SampleRate    uint32
	Channels      uint16
	BitsPerSample uint16
	IsFloat       bool
	Samples       []float32
}

type wavParsed struct {
	sampleRate    uint32
	channels      uint16
	bitsPerSample uint16
	formatTag     uint16
	data          []byte
}

func parseWavBytes(raw []byte) (*wavParsed, error) {
	if len(raw) < 12 {
		return nil, NewWavInvalidError("WAV data too short for RIFF header")
	}
	if string(raw[0:4]) != "RIFF" || string(raw[8:12]) != "WAVE" {
		return nil, NewWavInvalidError("invalid RIFF/WAVE magic")
	}

	var parsed wavParsed
	haveFmt := false
	haveData := false
	off := 12

	for off+8 <= len(raw) {
		chunkID := string(raw[off : off+4])
		chunkSize := int(binary.LittleEndian.Uint32(raw[off+4 : off+8]))
		off += 8
		if chunkSize < 0 || off+chunkSize > len(raw) {
			return nil, NewWavInvalidError(fmt.Sprintf("WAV chunk %q truncated", chunkID))
		}
		body := raw[off : off+chunkSize]

		switch chunkID {
		case "fmt ":
			if len(body) < 16 {
				return nil, NewWavInvalidError("WAV fmt chunk too short")
			}
			tag := binary.LittleEndian.Uint16(body[0:2])
			ch := binary.LittleEndian.Uint16(body[2:4])
			sr := binary.LittleEndian.Uint32(body[4:8])
			blockAlign := binary.LittleEndian.Uint16(body[12:14])
			bps := binary.LittleEndian.Uint16(body[14:16])
			if tag == 0xFFFE && len(body) >= 40 {
				tag = binary.LittleEndian.Uint16(body[24:26])
			}
			if ch == 0 || int(ch) > MaxChannels {
				return nil, NewWavInvalidError(fmt.Sprintf("WAV unsupported channel count %d", ch))
			}
			if sr == 0 {
				return nil, NewWavInvalidError("WAV sample rate must be > 0")
			}
			if bps == 0 || bps%8 != 0 {
				return nil, NewWavInvalidError(fmt.Sprintf("WAV invalid bits per sample %d", bps))
			}
			expectedAlign := uint32(ch) * uint32(bps/8)
			if uint32(blockAlign) != expectedAlign {
				return nil, NewWavInvalidError(fmt.Sprintf("WAV block align %d does not match %d", blockAlign, expectedAlign))
			}
			parsed.formatTag = tag
			parsed.channels = ch
			parsed.sampleRate = sr
			parsed.bitsPerSample = bps
			haveFmt = true
		case "data":
			if !haveFmt {
				return nil, NewWavInvalidError("WAV data chunk precedes fmt chunk")
			}
			parsed.data = body
			haveData = true
		}

		// RIFF chunks are padded to even byte boundaries.
		next := off + chunkSize
		if chunkSize&1 == 1 && next < len(raw) {
			next++
		}
		off = next
		if haveFmt && haveData {
			break
		}
	}

	if !haveFmt {
		return nil, NewWavInvalidError("WAV missing fmt chunk")
	}
	if !haveData {
		return nil, NewWavInvalidError("WAV missing data chunk")
	}
	return &parsed, nil
}

// DecodeWavPCM16 validates and decodes a 16-bit integer PCM RIFF/WAVE buffer.
func DecodeWavPCM16(raw []byte) (*DecodedPCM16, error) {
	p, err := parseWavBytes(raw)
	if err != nil {
		return nil, err
	}
	if p.formatTag != 1 || p.bitsPerSample != 16 {
		return nil, NewWavInvalidError(fmt.Sprintf("expected 16-bit PCM WAV (tag=1, bits=16), got tag=%d bits=%d", p.formatTag, p.bitsPerSample))
	}
	frameBytes := int(p.channels) * 2
	if len(p.data)%frameBytes != 0 {
		return nil, NewWavInvalidError("WAV PCM16 data size is not aligned to whole frames")
	}
	sampleCount := len(p.data) / 2
	samples := make([]int16, sampleCount)
	for i := 0; i < sampleCount; i++ {
		samples[i] = int16(binary.LittleEndian.Uint16(p.data[i*2 : i*2+2]))
	}
	return &DecodedPCM16{
		SampleRate: p.sampleRate,
		Channels:   p.channels,
		Samples:    samples,
	}, nil
}

// DecodeWavF32 validates and decodes a 16-bit PCM or 32-bit IEEE float RIFF/WAVE buffer
// into interleaved float32 samples clamped to [-1, 1] for PCM16 (preserving exact IEEE float32 values).
func DecodeWavF32(raw []byte) (*DecodedF32, error) {
	p, err := parseWavBytes(raw)
	if err != nil {
		return nil, err
	}
	switch {
	case p.formatTag == 1 && p.bitsPerSample == 16:
		frameBytes := int(p.channels) * 2
		if len(p.data)%frameBytes != 0 {
			return nil, NewWavInvalidError("WAV PCM16 data size is not aligned to whole frames")
		}
		sampleCount := len(p.data) / 2
		samples := make([]float32, sampleCount)
		for i := 0; i < sampleCount; i++ {
			s := int16(binary.LittleEndian.Uint16(p.data[i*2 : i*2+2]))
			samples[i] = I16ToF32(s)
		}
		return &DecodedF32{
			SampleRate:    p.sampleRate,
			Channels:      p.channels,
			BitsPerSample: 16,
			IsFloat:       false,
			Samples:       samples,
		}, nil
	case p.formatTag == 3 && p.bitsPerSample == 32:
		frameBytes := int(p.channels) * 4
		if len(p.data)%frameBytes != 0 {
			return nil, NewWavInvalidError("WAV float32 data size is not aligned to whole frames")
		}
		sampleCount := len(p.data) / 4
		samples := make([]float32, sampleCount)
		for i := 0; i < sampleCount; i++ {
			samples[i] = math.Float32frombits(binary.LittleEndian.Uint32(p.data[i*4 : i*4+4]))
		}
		return &DecodedF32{
			SampleRate:    p.sampleRate,
			Channels:      p.channels,
			BitsPerSample: 32,
			IsFloat:       true,
			Samples:       samples,
		}, nil
	default:
		return nil, NewWavInvalidError(fmt.Sprintf("unsupported WAV encoding tag=%d bits=%d", p.formatTag, p.bitsPerSample))
	}
}

func saturatingMulU16(a, b uint16) uint16 {
	res := uint32(a) * uint32(b)
	if res > math.MaxUint16 {
		return math.MaxUint16
	}
	return uint16(res)
}

func saturatingMulU32(a, b uint32) uint32 {
	res := uint64(a) * uint64(b)
	if res > math.MaxUint32 {
		return math.MaxUint32
	}
	return uint32(res)
}

func saturatingAddU32(a, b uint32) uint32 {
	res := uint64(a) + uint64(b)
	if res > math.MaxUint32 {
		return math.MaxUint32
	}
	return uint32(res)
}
