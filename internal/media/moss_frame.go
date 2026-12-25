package media

import (
	"encoding/binary"
	"math"
	"time"
)

const (
	audioTag byte = 0x00

	// uplinkFrameBytes is 20 ms of the default uplink: 16 kHz mono PCM S16LE.
	uplinkFrameBytes = 640
)

// VideoSource identifies a MOSS Live video stream source ("camera" or "screen").
type intVideoSource string

const (
	videoSourceCamera intVideoSource = "camera"
	videoSourceScreen intVideoSource = "screen"
)

func encodeAudioFrame(payload []byte) []byte {
	out := make([]byte, len(payload)+1)
	out[0] = audioTag
	copy(out[1:], payload)
	return out
}

func encodeSilentAudioFrame(length int) []byte {
	return make([]byte, length+1)
}

// PCM16Duration returns the play time of mono PCM S16LE byte count at sampleRate Hz.
func pcM16Duration(byteLen int, sampleRate uint32) time.Duration {
	if sampleRate == 0 || byteLen <= 0 {
		return 0
	}
	micros := (uint64(byteLen) / 2) * 1_000_000 / uint64(sampleRate)
	return time.Duration(micros) * time.Microsecond
}

// PCM16FramesDuration returns the play time of mono PCM S16LE sample frame count at sampleRate Hz.
func pcM16FramesDuration(frames uint64, sampleRate uint32) time.Duration {
	if sampleRate == 0 || frames == 0 {
		return 0
	}
	sr := uint64(sampleRate)
	sec := frames / sr
	rem := frames % sr
	nanos := sec*1_000_000_000 + (rem*1_000_000_000)/sr
	return time.Duration(nanos)
}

// PCM16ToWAV wraps signed 16-bit little-endian PCM bytes into a standard 44-byte RIFF/WAVE container.
func pcM16ToWAV(pcm []byte, sampleRate uint32, channels uint16) []byte {
	var dataLen uint32
	if len(pcm) > math.MaxUint32 {
		dataLen = math.MaxUint32
	} else {
		dataLen = uint32(len(pcm))
	}
	var blockAlign uint16
	if channels > math.MaxUint16/2 {
		blockAlign = math.MaxUint16
	} else {
		blockAlign = channels * 2
	}
	var byteRate uint32
	if blockAlign > 0 && sampleRate > math.MaxUint32/uint32(blockAlign) {
		byteRate = math.MaxUint32
	} else {
		byteRate = sampleRate * uint32(blockAlign)
	}
	var riffSize uint32
	if dataLen > math.MaxUint32-36 {
		riffSize = math.MaxUint32
	} else {
		riffSize = dataLen + 36
	}

	wav := make([]byte, 0, 44+len(pcm))
	wav = append(wav, "RIFF"...)
	wav = binary.LittleEndian.AppendUint32(wav, riffSize)
	wav = append(wav, "WAVEfmt "...)
	wav = binary.LittleEndian.AppendUint32(wav, 16)
	wav = binary.LittleEndian.AppendUint16(wav, 1)
	wav = binary.LittleEndian.AppendUint16(wav, channels)
	wav = binary.LittleEndian.AppendUint32(wav, sampleRate)
	wav = binary.LittleEndian.AppendUint32(wav, byteRate)
	wav = binary.LittleEndian.AppendUint16(wav, blockAlign)
	wav = binary.LittleEndian.AppendUint16(wav, 16)
	wav = append(wav, "data"...)
	wav = binary.LittleEndian.AppendUint32(wav, dataLen)
	wav = append(wav, pcm...)
	return wav
}
