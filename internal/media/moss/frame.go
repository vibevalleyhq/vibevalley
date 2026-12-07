package moss

import (
	"encoding/binary"
	"fmt"
	"math"
	"time"
)

const (
	audioTag byte = 0x00

	// CAMERA_VIDEO_TAG is the uplink binary tag for camera video stream frames (0x05).
	CAMERA_VIDEO_TAG byte = 0x05
	// SCREEN_VIDEO_TAG is the uplink binary tag for screen-share video stream frames (0x06).
	SCREEN_VIDEO_TAG byte = 0x06
	// VIDEO_HEADER_BYTES is the video frame header length: 1B tag + 8B 16 kHz timestamp + 1B flags.
	VIDEO_HEADER_BYTES = 10

	// Bitmask flags carried in the 1-byte video frame header flag field.
	VIDEO_FLAG_KEYFRAME       byte = 0x01
	VIDEO_FLAG_FRAGMENT_START byte = 0x02
	VIDEO_FLAG_FRAGMENT_END   byte = 0x04

	mld1Magic     = "MLD1"
	mld1MaxFrames = 256

	// uplinkFrameBytes is 20 ms of the default uplink: 16 kHz mono PCM S16LE.
	uplinkFrameBytes = 640
)

// VideoSource identifies the binary frame tag (0x05 camera, 0x06 screen).
type VideoSource string

const (
	VideoSourceCamera VideoSource = "camera"
	VideoSourceScreen VideoSource = "screen"
)

// BinaryTag returns the wire tag byte for this VideoSource.
func (s VideoSource) BinaryTag() byte {
	switch s {
	case VideoSourceCamera:
		return CAMERA_VIDEO_TAG
	case VideoSourceScreen:
		return SCREEN_VIDEO_TAG
	default:
		return 0
	}
}

// VideoSourceFromTag decodes a binary video frame tag byte.
func VideoSourceFromTag(tag byte) (VideoSource, bool) {
	switch tag {
	case CAMERA_VIDEO_TAG:
		return VideoSourceCamera, true
	case SCREEN_VIDEO_TAG:
		return VideoSourceScreen, true
	default:
		return "", false
	}
}

// VideoFrame is a decoded MOSS Live binary video frame
// (0x05/0x06 + 8B LE 16 kHz timestamp + 1B flags + payload).
type VideoFrame struct {
	Source         VideoSource
	Timestamp16kHz uint64
	Flags          byte
	Payload        []byte
}

// IsKeyframe reports whether VIDEO_FLAG_KEYFRAME is set.
func (f VideoFrame) IsKeyframe() bool {
	return (f.Flags & VIDEO_FLAG_KEYFRAME) != 0
}

// IsFragmentStart reports whether VIDEO_FLAG_FRAGMENT_START is set.
func (f VideoFrame) IsFragmentStart() bool {
	return (f.Flags & VIDEO_FLAG_FRAGMENT_START) != 0
}

// IsFragmentEnd reports whether VIDEO_FLAG_FRAGMENT_END is set.
func (f VideoFrame) IsFragmentEnd() bool {
	return (f.Flags & VIDEO_FLAG_FRAGMENT_END) != 0
}

// EncodeVideoFrame encodes one MOSS Live video frame
// (0x05/0x06 + 8B LE 16 kHz sample timestamp + 1B flags + payload).
func EncodeVideoFrame(source VideoSource, timestamp16kHz uint64, flags byte, payload []byte) ([]byte, error) {
	tag := source.BinaryTag()
	if tag == 0 {
		return nil, newLimit("video frame tag", source, "camera (0x05) or screen (0x06)")
	}
	if len(payload) == 0 {
		return nil, newLimit("video frame payload", 0, "1 byte or more")
	}
	out := make([]byte, VIDEO_HEADER_BYTES+len(payload))
	out[0] = tag
	binary.LittleEndian.PutUint64(out[1:9], timestamp16kHz)
	out[9] = flags
	copy(out[VIDEO_HEADER_BYTES:], payload)
	return out, nil
}

// DecodeVideoFrame decodes one MOSS Live binary video frame.
func DecodeVideoFrame(data []byte) (VideoFrame, error) {
	if len(data) <= VIDEO_HEADER_BYTES {
		return VideoFrame{}, newLimit("video frame", len(data), "more than 10 header bytes")
	}
	source, ok := VideoSourceFromTag(data[0])
	if !ok {
		return VideoFrame{}, newLimit("video frame tag", data[0], "0x05 (camera) or 0x06 (screen)")
	}
	ts := binary.LittleEndian.Uint64(data[1:9])
	return VideoFrame{
		Source:         source,
		Timestamp16kHz: ts,
		Flags:          data[9],
		Payload:        data[VIDEO_HEADER_BYTES:],
	}, nil
}

// EncodeMLD1Packet encodes low-bitrate Opus packets into MOSS Live's MLD1 packet table
// ("MLD1" + u16 LE count + u16[] LE lengths + payloads).
func EncodeMLD1Packet(frames [][]byte) ([]byte, error) {
	if err := limitCount("mld1 frames", len(frames), 1, mld1MaxFrames); err != nil {
		return nil, err
	}
	totalPayload := 0
	for _, f := range frames {
		if len(f) == 0 || len(f) > math.MaxUint16 {
			return nil, newLimit("mld1 frame length", len(f), "1..=65535 bytes")
		}
		totalPayload += len(f)
	}
	out := make([]byte, 0, 4+2+len(frames)*2+totalPayload)
	out = append(out, mld1Magic...)
	out = binary.LittleEndian.AppendUint16(out, uint16(len(frames)))
	for _, f := range frames {
		out = binary.LittleEndian.AppendUint16(out, uint16(len(f)))
	}
	for _, f := range frames {
		out = append(out, f...)
	}
	return out, nil
}

// DecodeMLD1Packet decodes an MLD1 low-bitrate Opus packet table into its individual Opus packet slices.
func DecodeMLD1Packet(data []byte) ([][]byte, error) {
	if len(data) < 6 || string(data[0:4]) != mld1Magic {
		return nil, newLimit("mld1 header", len(data), "MLD1 magic + u16 frame count")
	}
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	if err := limitCount("mld1 frames", count, 1, mld1MaxFrames); err != nil {
		return nil, err
	}
	tableEnd := 6 + count*2
	if len(data) < tableEnd {
		return nil, newLimit("mld1 length table", len(data), fmt.Sprintf("%d bytes or more", tableEnd))
	}
	lengths := make([]int, count)
	expectedPayload := 0
	for i := 0; i < count; i++ {
		off := 6 + i*2
		n := int(binary.LittleEndian.Uint16(data[off : off+2]))
		if n == 0 {
			return nil, newLimit("mld1 frame length", 0, "1 byte or more")
		}
		expectedPayload += n
		lengths[i] = n
	}
	if len(data) != tableEnd+expectedPayload {
		return nil, newLimit("mld1 packet size", len(data), fmt.Sprintf("exactly %d bytes", tableEnd+expectedPayload))
	}
	out := make([][]byte, count)
	cursor := tableEnd
	for i, n := range lengths {
		out[i] = data[cursor : cursor+n]
		cursor += n
	}
	return out, nil
}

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
func PCM16Duration(byteLen int, sampleRate uint32) time.Duration {
	if sampleRate == 0 || byteLen <= 0 {
		return 0
	}
	micros := (uint64(byteLen) / 2) * 1_000_000 / uint64(sampleRate)
	return time.Duration(micros) * time.Microsecond
}

// PCM16FramesDuration returns the play time of mono PCM S16LE sample frame count at sampleRate Hz.
func PCM16FramesDuration(frames uint64, sampleRate uint32) time.Duration {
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
func PCM16ToWAV(pcm []byte, sampleRate uint32, channels uint16) []byte {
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
