// Package voiceio provides cross-platform full-duplex 16 kHz PCM voice I/O
// with OS hardware acoustic echo cancellation (AEC) without CGo, mutually
// exclusive audio leases, 100 ms interrupt slicing, run tombstones, and
// played_audio_ms tracking.
package voiceio

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

const (
	// DefaultCaptureSampleRate is the canonical uplink voice sample rate (16 kHz).
	DefaultCaptureSampleRate uint32 = 16_000
	// DefaultCaptureChannels is the canonical uplink channel count (mono).
	DefaultCaptureChannels uint32 = 1
	// CaptureFrameMillis is the canonical uplink packet cadence (20 ms).
	CaptureFrameMillis = 20
	// CaptureFrameBytes is one 20 ms frame at 16 kHz mono signed 16-bit PCM (640 bytes).
	CaptureFrameBytes = int(DefaultCaptureSampleRate) * int(DefaultCaptureChannels) * 2 * CaptureFrameMillis / 1000
	// CaptureRingSeconds is the sliding-window capacity of the capture ring buffer.
	CaptureRingSeconds = 5
	// CaptureRingCapacity is 5 seconds of 16 kHz mono PCM16 (160,000 bytes).
	CaptureRingCapacity = int(DefaultCaptureSampleRate) * int(DefaultCaptureChannels) * 2 * CaptureRingSeconds

	// InterruptSliceMillis bounds each scheduled playback sub-chunk to 100 ms so
	// hardware completion receipts stay accurate on barge-in.
	InterruptSliceMillis = 100
	// MaxHardwareLookaheadSeconds bounds frames queued in the OS audio buffer.
	MaxHardwareLookaheadSeconds = 2
	// MaxPendingPlaybackSeconds bounds buffered playback ahead of the device.
	MaxPendingPlaybackSeconds = 60
	// MaxDeviceQueueSeconds bounds pending frames inside the OS audio driver.
	MaxDeviceQueueSeconds = 5

	// MinSampleRate is the minimum supported PCM sample rate in Hz.
	MinSampleRate uint32 = 8_000
	// MaxSampleRate is the maximum supported PCM sample rate in Hz.
	MaxSampleRate uint32 = 192_000
)

// Sentinel errors returned by voiceio operations.
var (
	ErrInvalidPcmFormat     = errors.New("PCM requires 8000-192000 Hz, mono or stereo signed 16-bit little-endian samples")
	ErrCaptureAlreadyActive = errors.New("microphone capture is already active")
	ErrOutputReservedByCall = errors.New("audio is already reserved by a call")
	ErrOutputNotStarted     = errors.New("PCM playback has not started")
	ErrPartialSampleFrame   = errors.New("PCM chunk contains a partial sample frame")
	ErrPlaybackQueueFull    = errors.New("PCM playback queue is full")
	ErrPendingBufferLimit   = errors.New("PCM playback buffer exceeded 60s limit")
	ErrCaptureOverflow      = errors.New("microphone audio overflowed or its format changed")
	ErrDeviceUnavailable    = errors.New("audio device is unavailable")
	ErrPermissionDenied     = errors.New("microphone permission was denied")
	ErrInvalidPosition      = errors.New("audio position must be finite and non-negative")
)

// DeviceError wraps an OS-level audio backend error with an operation name.
type DeviceError struct {
	Op      string
	Message string
	Err     error
}

func (e *DeviceError) Error() string {
	if e.Message != "" && e.Err != nil {
		return fmt.Sprintf("voiceio %s: %s: %v", e.Op, e.Message, e.Err)
	}
	if e.Message != "" {
		return fmt.Sprintf("voiceio %s: %s", e.Op, e.Message)
	}
	if e.Err != nil {
		return fmt.Sprintf("voiceio %s: %v", e.Op, e.Err)
	}
	return fmt.Sprintf("voiceio %s: device error", e.Op)
}

func (e *DeviceError) Unwrap() error {
	return e.Err
}

// AECMode describes how acoustic echo cancellation is provided by the platform backend.
type AECMode uint8

const (
	// AECModeHardware indicates OS-level hardware/DSP echo cancellation is active
	// (macOS VPIO, Windows WASAPI Voice Capture DSP, Linux PipeWire/Pulse echo-cancel).
	AECModeHardware AECMode = iota
	// AECModeSoftwareFallback indicates software-assisted capture without confirmed OS AEC.
	AECModeSoftwareFallback
	// AECModePTTFallback indicates full-duplex AEC is unavailable; callers should degrade to
	// unidirectional playback or push-to-talk (PTT).
	AECModePTTFallback
)

func (m AECMode) String() string {
	switch m {
	case AECModeHardware:
		return "hardware"
	case AECModeSoftwareFallback:
		return "software_fallback"
	case AECModePTTFallback:
		return "ptt_fallback"
	default:
		return "unknown"
	}
}

// PcmFormat describes signed 16-bit little-endian interleaved PCM parameters.
type PcmFormat struct {
	SampleRate uint32
	Channels   uint32
}

// DefaultCaptureFormat returns 16 kHz mono PCM16.
func DefaultCaptureFormat() PcmFormat {
	return PcmFormat{
		SampleRate: DefaultCaptureSampleRate,
		Channels:   DefaultCaptureChannels,
	}
}

// Validate checks that sample rate is 8000..=192000 Hz and channels is 1 or 2.
func (f PcmFormat) Validate() error {
	if f.SampleRate < MinSampleRate || f.SampleRate > MaxSampleRate || f.Channels < 1 || f.Channels > 2 {
		return ErrInvalidPcmFormat
	}
	return nil
}

// BytesPerFrame returns the byte width of one sample frame (2 * Channels).
func (f PcmFormat) BytesPerFrame() int {
	return int(f.Channels) * 2
}

// BytesPerSecond returns the PCM byte rate.
func (f PcmFormat) BytesPerSecond() int {
	return int(f.SampleRate) * f.BytesPerFrame()
}

// FramesFromBytes returns the number of complete sample frames in byteLen.
func (f PcmFormat) FramesFromBytes(byteLen int) uint64 {
	bpf := f.BytesPerFrame()
	if bpf <= 0 || byteLen <= 0 {
		return 0
	}
	return uint64(byteLen / bpf)
}

// MillisFromFrames converts a frame count to milliseconds at this sample rate.
func (f PcmFormat) MillisFromFrames(frames uint64) uint64 {
	if f.SampleRate == 0 || frames == 0 {
		return 0
	}
	return (frames * 1000) / uint64(f.SampleRate)
}

// SliceBytes returns the byte size of one InterruptSliceMillis (100 ms) chunk.
func (f PcmFormat) SliceBytes() int {
	sliceFrames := int(f.SampleRate) / (1000 / InterruptSliceMillis)
	if sliceFrames < 1 {
		sliceFrames = 1
	}
	return sliceFrames * f.BytesPerFrame()
}

// PlaybackState is a point-in-time snapshot of output playback progress.
type PlaybackState struct {
	Playing         bool
	QueuedSeconds   float64
	CompletedFrames uint64
	PlayedAudioMs   uint64
}

// ValidatePosition checks that a playback seek position in seconds is finite and non-negative.
func ValidatePosition(seconds float64) (float64, error) {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 {
		return 0, ErrInvalidPosition
	}
	return seconds, nil
}

// PCM16RMSLevel computes calibrated microphone RMS amplitude in [0.0, 1.0] from
// signed 16-bit little-endian PCM bytes. It applies a -54 dBFS noise-floor gate
// and dB/gamma curve so quiet room noise stays at 0 while normal speech maps
// prominently across 0.25..0.95.
func PCM16RMSLevel(pcm []byte) float64 {
	const (
		noiseFloorRMS = 0.002 // ~ -54 dBFS
		floorDB       = -54.0
		ceilDB        = -14.0
		levelGamma    = 0.80
	)
	samples := len(pcm) / 2
	if samples == 0 {
		return 0
	}
	var sumSq float64
	for i := 0; i+1 < len(pcm); i += 2 {
		s := float64(int16(binary.LittleEndian.Uint16(pcm[i:i+2]))) / 32768.0
		sumSq += s * s
	}
	rawRMS := math.Sqrt(sumSq / float64(samples))
	if rawRMS <= noiseFloorRMS {
		return 0
	}
	db := 20.0 * math.Log10(rawRMS)
	normalized := (db - floorDB) / (ceilDB - floorDB)
	if normalized < 0 {
		normalized = 0
	} else if normalized > 1 {
		normalized = 1
	}
	level := math.Pow(normalized, levelGamma)
	if level < 0 {
		return 0
	}
	if level > 1 {
		return 1
	}
	return level
}
