// Package voice implements VibeValley's cross-platform MOSS Live voice call,
// dictation ASR, and streamed TTS speech runtimes.
package voice

import (
	"errors"
	"fmt"
	"sync"

	"vibevalley.dev/vibevalley/kit/voiceio"
)

// AudioDeviceErrorKind classifies platform audio device errors.
type AudioDeviceErrorKind uint8

const (
	AudioDeviceErrorInvalidPcmFormat AudioDeviceErrorKind = iota
	AudioDeviceErrorHostNotInstalled
	AudioDeviceErrorOutputStopped
	AudioDeviceErrorDevice
)

// AudioDeviceError represents errors from platform PCM audio I/O operations.
type AudioDeviceError struct {
	Kind    AudioDeviceErrorKind
	Message string
	Cause   error
}

func (e *AudioDeviceError) Error() string {
	switch e.Kind {
	case AudioDeviceErrorInvalidPcmFormat:
		return "PCM requires 8000-192000 Hz, mono or stereo signed 16-bit little-endian samples"
	case AudioDeviceErrorHostNotInstalled:
		return "platform audio host is not installed"
	case AudioDeviceErrorOutputStopped:
		return "the audio output device stopped"
	default:
		if e.Message != "" {
			return e.Message
		}
		if e.Cause != nil {
			return e.Cause.Error()
		}
		return "audio device error"
	}
}

func (e *AudioDeviceError) Unwrap() error {
	return e.Cause
}

func newDeviceErr(err error) *AudioDeviceError {
	if err == nil {
		return nil
	}
	if ade, ok := errors.AsType[*AudioDeviceError](err); ok {
		return ade
	}
	if errors.Is(err, voiceio.ErrInvalidPcmFormat) {
		return &AudioDeviceError{Kind: AudioDeviceErrorInvalidPcmFormat, Cause: err}
	}
	return &AudioDeviceError{Kind: AudioDeviceErrorDevice, Message: err.Error(), Cause: err}
}

// AudioLease is a releasable audio device reservation (output, capture, or full-duplex call).
type AudioLease = voiceio.Lease

// PcmFormat describes signed 16-bit little-endian PCM parameters.
type PcmFormat = voiceio.PcmFormat

// ValidatePcmFormat checks that sample rate is 8000..=192000 Hz and channels is 1 or 2.
func ValidatePcmFormat(f PcmFormat) error {
	if err := f.Validate(); err != nil {
		return &AudioDeviceError{Kind: AudioDeviceErrorInvalidPcmFormat, Cause: err}
	}
	return nil
}

// PCM16RMSLevel computes calibrated microphone RMS amplitude in [0.0, 1.0].
func PCM16RMSLevel(pcm []byte) float64 {
	return voiceio.PCM16RMSLevel(pcm)
}

// VoiceAudioHost is the platform audio I/O backend implemented by desktop/mobile hosts
// (via kit/voiceio) or fake test backends.
type VoiceAudioHost interface {
	ReserveOutput() (AudioLease, error)
	ReserveCapture() (AudioLease, error)
	ReserveForCall() (AudioLease, error)
	OutputReserved() bool
	CaptureReserved() bool
	StartPCM(format PcmFormat) error
	StartCallDuplex(format PcmFormat) error
	AppendBytes(pcm []byte) error
	QueuedSeconds() float64
	CompletedFrames() uint64
	StopOutput()
	CaptureStart() error
	CaptureRead() ([]byte, error)
	CaptureStop()
}

// EngineAudioHost adapts a kit/voiceio.Engine to VoiceAudioHost.
type EngineAudioHost struct {
	engine *voiceio.Engine
}

// NewEngineAudioHost wraps engine as a VoiceAudioHost.
func NewEngineAudioHost(engine *voiceio.Engine) *EngineAudioHost {
	if engine == nil {
		engine = voiceio.NewEngine(nil)
	}
	return &EngineAudioHost{engine: engine}
}

func (h *EngineAudioHost) ReserveOutput() (AudioLease, error) {
	l, err := h.engine.ReserveOutput()
	if err != nil {
		return nil, newDeviceErr(err)
	}
	return l, nil
}

func (h *EngineAudioHost) ReserveCapture() (AudioLease, error) {
	l, err := h.engine.ReserveCapture()
	if err != nil {
		return nil, newDeviceErr(err)
	}
	return l, nil
}

func (h *EngineAudioHost) ReserveForCall() (AudioLease, error) {
	l, err := h.engine.ReserveForCall()
	if err != nil {
		return nil, newDeviceErr(err)
	}
	return l, nil
}

func (h *EngineAudioHost) OutputReserved() bool  { return h.engine.OutputReserved() }
func (h *EngineAudioHost) CaptureReserved() bool { return h.engine.CaptureReserved() }

func (h *EngineAudioHost) StartPCM(format PcmFormat) error {
	return newDeviceErr(h.engine.StartPCM(format))
}

func (h *EngineAudioHost) StartCallDuplex(format PcmFormat) error {
	return newDeviceErr(h.engine.StartCallDuplex(format))
}

func (h *EngineAudioHost) AppendBytes(pcm []byte) error {
	return newDeviceErr(h.engine.AppendBytes(pcm))
}

func (h *EngineAudioHost) QueuedSeconds() float64  { return h.engine.QueuedSeconds() }
func (h *EngineAudioHost) CompletedFrames() uint64 { return h.engine.CompletedFrames() }
func (h *EngineAudioHost) StopOutput()             { h.engine.StopOutput() }

func (h *EngineAudioHost) CaptureStart() error {
	return newDeviceErr(h.engine.CaptureStart())
}

func (h *EngineAudioHost) CaptureRead() ([]byte, error) {
	b, err := h.engine.CaptureRead()
	if err != nil {
		return nil, newDeviceErr(err)
	}
	return b, nil
}

func (h *EngineAudioHost) CaptureStop() { h.engine.CaptureStop() }

var (
	audioHostMu sync.RWMutex
	audioHost   VoiceAudioHost
)

// InstallAudioHost installs the process-wide platform audio backend at startup.
func InstallAudioHost(host VoiceAudioHost) {
	audioHostMu.Lock()
	audioHost = host
	audioHostMu.Unlock()
}

// InstalledAudioHost returns the installed VoiceAudioHost or HostNotInstalled error.
func InstalledAudioHost() (VoiceAudioHost, error) {
	audioHostMu.RLock()
	h := audioHost
	audioHostMu.RUnlock()
	if h == nil {
		return nil, &AudioDeviceError{Kind: AudioDeviceErrorHostNotInstalled}
	}
	return h, nil
}

func outputReserved() bool {
	audioHostMu.RLock()
	h := audioHost
	audioHostMu.RUnlock()
	return h != nil && h.OutputReserved()
}

func captureReserved() bool {
	audioHostMu.RLock()
	h := audioHost
	audioHostMu.RUnlock()
	return h != nil && h.CaptureReserved()
}

// FormatDeviceError formats any error as a string without panicking on nil.
func FormatDeviceError(err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprint(err)
}
