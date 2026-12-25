package media

import (
	"errors"
	"sync"

	"vibevalley.dev/vibevalley/pkg/voiceio"
)

// AudioDeviceErrorKind classifies platform audio device errors.
type audioDeviceErrorKind uint8

const (
	audioDeviceErrorInvalidPcmFormat audioDeviceErrorKind = iota
	audioDeviceErrorHostNotInstalled
	audioDeviceErrorOutputStopped
	audioDeviceErrorDevice
)

// AudioDeviceError represents errors from platform PCM audio I/O operations.
type audioDeviceError struct {
	Kind    audioDeviceErrorKind
	Message string
	Cause   error
}

func (e *audioDeviceError) Error() string {
	switch e.Kind {
	case audioDeviceErrorInvalidPcmFormat:
		return "PCM requires 8000-192000 Hz, mono or stereo signed 16-bit little-endian samples"
	case audioDeviceErrorHostNotInstalled:
		return "platform audio host is not installed"
	case audioDeviceErrorOutputStopped:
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

func (e *audioDeviceError) Unwrap() error {
	return e.Cause
}

func newDeviceErr(err error) *audioDeviceError {
	if err == nil {
		return nil
	}
	if ade, ok := errors.AsType[*audioDeviceError](err); ok {
		return ade
	}
	if errors.Is(err, voiceio.ErrInvalidPcmFormat) {
		return &audioDeviceError{Kind: audioDeviceErrorInvalidPcmFormat, Cause: err}
	}
	return &audioDeviceError{Kind: audioDeviceErrorDevice, Message: err.Error(), Cause: err}
}

// ValidatePcmFormat checks that sample rate is 8000..=192000 Hz and channels is 1 or 2.
func validatePcmFormat(f PcmFormat) error {
	if err := f.Validate(); err != nil {
		return &audioDeviceError{Kind: audioDeviceErrorInvalidPcmFormat, Cause: err}
	}
	return nil
}

// PCM16RMSLevel computes calibrated microphone RMS amplitude in [0.0, 1.0].
func pcM16RMSLevel(pcm []byte) float64 {
	return voiceio.PCM16RMSLevel(pcm)
}

// NewEngineAudioHost wraps engine as a VoiceAudioHost.
func newEngineAudioHostImpl(engine *voiceio.Engine) *EngineAudioHost {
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
func installAudioHostImpl(host VoiceAudioHost) {
	audioHostMu.Lock()
	audioHost = host
	audioHostMu.Unlock()
}

// InstalledAudioHost returns the installed VoiceAudioHost or HostNotInstalled error.
func installedAudioHostImpl() (VoiceAudioHost, error) {
	audioHostMu.RLock()
	h := audioHost
	audioHostMu.RUnlock()
	if h == nil {
		return nil, &audioDeviceError{Kind: audioDeviceErrorHostNotInstalled}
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
