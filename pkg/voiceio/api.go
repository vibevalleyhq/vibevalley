package voiceio

import (
	"errors"
	"sync"
	"sync/atomic"
)

// Backend abstracts the OS full-duplex voice audio driver (macOS AudioToolbox
// VPIO, Windows WASAPI Voice Capture DSP, Linux PipeWire/PulseAudio, or an
// offline LoopbackBackend for tests).
type Backend interface {
	AECMode() AECMode
	StartPCM(format PcmFormat) error
	StartCallDuplex(format PcmFormat) error
	AppendBytes(pcm []byte) error
	PlaybackState() PlaybackState
	CompletedFrames() uint64
	StopOutput()
	CaptureStart() error
	CaptureRead(dst []byte) (int, error)
	CaptureStop()
	Close() error
}

// Engine coordinates mutually exclusive audio leases, the platform Backend,
// and an optional PlaybackScheduler.
type Engine struct {
	backend Backend
	leases  *leaseManager
}

// LoopbackBackend is a deterministic, cross-platform in-memory Backend for
// offline testing and headless environments.
type LoopbackBackend struct {
	mu            sync.Mutex
	aecMode       AECMode
	captureRing   *CaptureRing
	playback      playbackFIFO
	captureActive bool
	duplexActive  bool
	playedHistory [][]byte
	closed        atomic.Bool
}

// Lease represents an exclusive audio reservation (output, capture, or full-duplex call).
// Release is idempotent and safe to call multiple times.
type Lease interface {
	Release()
}

// CaptureLease holds exclusive microphone capture rights until Release is called.
type CaptureLease struct {
	mgr  *leaseManager
	once sync.Once
}

// OutputLease holds exclusive audio output rights until Release is called.
type OutputLease struct {
	mgr  *leaseManager
	once sync.Once
}

// CallLease holds both capture and output leases atomically for a full-duplex call.
type CallLease struct {
	capture *CaptureLease
	output  *OutputLease
	once    sync.Once
}

// CaptureRing is a thread-safe fixed-capacity sliding-window ring buffer for
// uplink 16 kHz mono PCM16 capture. On overflow it discards oldest complete
// frame-aligned blocks (default 640 bytes = 20 ms) rather than breaking framing
// or killing an active voice call.
type CaptureRing struct {
	mu           sync.Mutex
	buf          []byte
	frameBytes   int
	head         int
	length       int
	droppedBytes uint64
}

// Sentinel errors returned by voiceio operations.
var (
	ErrInvalidPcmFormat     = errors.New("PCM requires 8000-192000 Hz, mono or stereo signed 16-bit little-endian samples")
	errCaptureAlreadyActive = errors.New("microphone capture is already active")
	errOutputReservedByCall = errors.New("audio is already reserved by a call")
	errOutputNotStarted     = errors.New("PCM playback has not started")
	errPartialSampleFrame   = errors.New("PCM chunk contains a partial sample frame")
	errPlaybackQueueFull    = errors.New("PCM playback queue is full")
	errPendingBufferLimit   = errors.New("PCM playback buffer exceeded 60s limit")
	errDeviceUnavailable    = errors.New("audio device is unavailable")
	errInvalidPosition      = errors.New("audio position must be finite and non-negative")
)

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

// PcmFormat describes signed 16-bit little-endian interleaved PCM parameters.
type PcmFormat struct {
	SampleRate uint32
	Channels   uint32
}

// PlaybackState is a point-in-time snapshot of output playback progress.
type PlaybackState struct {
	Playing         bool
	QueuedSeconds   float64
	CompletedFrames uint64
	PlayedAudioMs   uint64
}

// NewEngine creates an Engine backed by backend. If backend is nil, it uses
// NewPlatformBackend().
func NewEngine(backend Backend) *Engine {
	return newEngineImpl(backend)
}

// NewLoopbackBackend constructs a deterministic in-memory Backend reporting hardware AEC.
func NewLoopbackBackend() *LoopbackBackend {
	return newLoopbackBackendImpl()
}

// NewCaptureRing constructs a capture ring with the given byte capacity and
// frame alignment. Zero values default to CaptureRingCapacity (160,000 bytes,
// 5 seconds @ 16 kHz mono) and CaptureFrameBytes (640 bytes, 20 ms).
func NewCaptureRing(capacity, frameBytes int) *CaptureRing {
	return newCaptureRingImpl(capacity, frameBytes)
}

// DefaultCaptureFormat returns 16 kHz mono PCM16.
func DefaultCaptureFormat() PcmFormat {
	return defaultCaptureFormatImpl()
}

// PCM16RMSLevel computes calibrated microphone RMS amplitude in [0.0, 1.0] from
// signed 16-bit little-endian PCM bytes. It applies a -54 dBFS noise-floor gate
// and dB/gamma curve so quiet room noise stays at 0 while normal speech maps
// prominently across 0.25..0.95.
func PCM16RMSLevel(pcm []byte) float64 {
	return pCM16RMSLevelImpl(pcm)
}

// NewPlatformBackend returns the platform-native audio backend with graceful PTT fallback.
func NewPlatformBackend() Backend {
	return newPlatformBackend()
}
