//go:build linux && !android

package voiceio

import (
	"context"
	"fmt"
	"sync"
	"time"
	"unsafe"

	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/nativeabi"
)

// Linux PipeWire / PulseAudio simple purego backend (CGO_ENABLED=0).
// Probes libpipewire-0.3.so.0 (native PipeWire with echo-cancel filter support)
// and libpulse-simple.so.0 (PulseAudio / PipeWire-pulse compat). When neither
// audio daemon library is present, gracefully degrades to AECModePTTFallback.

const (
	paStreamPlayback = 1
	paStreamRecord   = 2
	paSampleS16LE    = 3
)

type paSampleSpec struct {
	format   int32
	rate     uint32
	channels uint8
}

var (
	linuxAudioOnce   sync.Once
	linuxAudioErr    error
	linuxPulseLib    *nativeabi.Library
	linuxPulseErrLib *nativeabi.Library
	linuxHasPW       bool
	linuxHasPulse    bool

	paSimpleNew   func(server, name *byte, dir int32, dev, stream *byte, spec *paSampleSpec, chmap, attr unsafe.Pointer, err *int32) uintptr
	paSimpleWrite func(s uintptr, data unsafe.Pointer, bytes uintptr, err *int32) int32
	paSimpleRead  func(s uintptr, data unsafe.Pointer, bytes uintptr, err *int32) int32
	paSimpleFree  func(s uintptr)
	paStrerror    func(err int32) string
)

func init() {
	nativeabi.RegisterProbe("voiceio", func() nativeabi.ProbeReport {
		loadLinuxAudio()
		if linuxPulseLib == nil {
			rep := nativeabi.ProbeReport{Subsystem: "voiceio", Available: false, Degraded: true}
			if linuxAudioErr != nil {
				rep.Detail = linuxAudioErr.Error()
			}
			return rep
		}
		libs := []*nativeabi.Library{linuxPulseLib}
		if linuxPulseErrLib != nil {
			libs = append(libs, linuxPulseErrLib)
		}
		rep := nativeabi.Summarize("voiceio", libs...)
		if !linuxHasPW {
			rep.Degraded = true
			if rep.Detail == "" {
				rep.Detail = "libpipewire-0.3.so.0 unavailable; PulseAudio/PTT fallback active"
			}
		}
		return rep
	})
}

func loadLinuxAudio() {
	linuxAudioOnce.Do(func() {
		if pw, err := nativeabi.Open("libpipewire-0.3.so.0"); err == nil && pw.OK() {
			linuxHasPW = true
		}
		lib, err := nativeabi.Open("libpulse-simple.so.0")
		if err != nil {
			linuxAudioErr = err
			return
		}
		lib.Bind(&paSimpleNew, "pa_simple_new")
		lib.Bind(&paSimpleWrite, "pa_simple_write")
		lib.Bind(&paSimpleRead, "pa_simple_read")
		lib.Bind(&paSimpleFree, "pa_simple_free")
		linuxPulseLib = lib
		if !lib.OK() {
			linuxAudioErr = lib.Err()
			return
		}
		if pLib, perr := nativeabi.Open("libpulse.so.0"); perr == nil {
			pLib.BindOptional(&paStrerror, "pa_strerror")
			linuxPulseErrLib = pLib
		}
		linuxHasPulse = true
	})
}

func cstr(s string) *byte {
	b := append([]byte(s), 0)
	return &b[0]
}

type linuxVoiceBackend struct {
	mu            sync.Mutex
	captureRing   *CaptureRing
	playback      playbackFIFO
	captureActive bool
	outputActive  bool
	stopCapture   chan struct{}
	stopOutput    chan struct{}
	tasks         *kitcore.TaskGroup
}

// NewPlatformBackend returns the Linux PipeWire/PulseAudio purego backend
// with graceful degradation to PTT fallback when no daemon library is found.
func NewPlatformBackend() Backend {
	loadLinuxAudio()
	return &linuxVoiceBackend{
		captureRing: NewCaptureRing(CaptureRingCapacity, CaptureFrameBytes),
		tasks:       kitcore.NewTaskGroup(nil),
	}
}

func (b *linuxVoiceBackend) AECMode() AECMode {
	loadLinuxAudio()
	if linuxHasPW && linuxHasPulse {
		return AECModeHardware
	}
	if linuxHasPulse {
		return AECModeSoftwareFallback
	}
	return AECModePTTFallback
}

func (b *linuxVoiceBackend) StartPCM(format PcmFormat) error {
	if err := format.Validate(); err != nil {
		return err
	}
	loadLinuxAudio()
	if !linuxHasPulse {
		return &DeviceError{Op: "StartPCM", Message: "PipeWire/PulseAudio unavailable; falling back to PTT/unidirectional mode", Err: ErrDeviceUnavailable}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stopOutputLocked()
	b.playback.start(format)

	spec := paSampleSpec{
		format:   paSampleS16LE,
		rate:     format.SampleRate,
		channels: uint8(format.Channels),
	}
	var paErr int32
	stream := paSimpleNew(nil, cstr("vibevalley"), paStreamPlayback, nil, cstr("voice-playback"), &spec, nil, nil, &paErr)
	if stream == 0 {
		b.playback.stop()
		return &DeviceError{Op: "pa_simple_new(playback)", Message: pulseErrString(paErr), Err: ErrDeviceUnavailable}
	}

	stopCh := make(chan struct{})
	b.stopOutput = stopCh
	b.outputActive = true
	if !b.tasks.Go("voiceio-linux-playback", func(context.Context) {
		b.renderLoop(stream, format, stopCh)
	}) {
		paSimpleFree(stream)
		b.outputActive = false
		b.stopOutput = nil
		b.playback.stop()
		return &DeviceError{Op: "StartPCM", Message: "backend closed", Err: ErrDeviceUnavailable}
	}
	return nil
}

func (b *linuxVoiceBackend) StartCallDuplex(format PcmFormat) error {
	if err := format.Validate(); err != nil {
		return err
	}
	if err := b.CaptureStart(); err != nil {
		return err
	}
	if err := b.StartPCM(format); err != nil {
		b.CaptureStop()
		return err
	}
	return nil
}

func (b *linuxVoiceBackend) AppendBytes(pcm []byte) error {
	return b.playback.appendPCM(pcm)
}

func (b *linuxVoiceBackend) PlaybackState() PlaybackState {
	return b.playback.state()
}

func (b *linuxVoiceBackend) CompletedFrames() uint64 {
	return b.playback.completed()
}

func (b *linuxVoiceBackend) StopOutput() {
	b.mu.Lock()
	b.stopOutputLocked()
	b.mu.Unlock()
	b.playback.stop()
}

func (b *linuxVoiceBackend) stopOutputLocked() {
	if b.stopOutput != nil {
		close(b.stopOutput)
		b.stopOutput = nil
		b.outputActive = false
	}
}

func (b *linuxVoiceBackend) CaptureStart() error {
	loadLinuxAudio()
	if !linuxHasPulse {
		return &DeviceError{Op: "CaptureStart", Message: "PipeWire/PulseAudio unavailable; PTT fallback required", Err: ErrDeviceUnavailable}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.captureActive {
		return ErrCaptureAlreadyActive
	}
	b.captureRing.Reset()

	spec := paSampleSpec{
		format:   paSampleS16LE,
		rate:     DefaultCaptureSampleRate,
		channels: uint8(DefaultCaptureChannels),
	}
	var paErr int32
	// Prefer system echo-cancel source when present; fall back to default capture source.
	stream := paSimpleNew(nil, cstr("vibevalley"), paStreamRecord, cstr("echo-cancel.source"), cstr("voice-capture"), &spec, nil, nil, &paErr)
	if stream == 0 {
		paErr = 0
		stream = paSimpleNew(nil, cstr("vibevalley"), paStreamRecord, nil, cstr("voice-capture"), &spec, nil, nil, &paErr)
	}
	if stream == 0 {
		return &DeviceError{Op: "pa_simple_new(record)", Message: pulseErrString(paErr), Err: ErrDeviceUnavailable}
	}

	stopCh := make(chan struct{})
	b.stopCapture = stopCh
	b.captureActive = true
	if !b.tasks.Go("voiceio-linux-capture", func(context.Context) {
		b.captureLoop(stream, stopCh)
	}) {
		paSimpleFree(stream)
		b.captureActive = false
		b.stopCapture = nil
		return &DeviceError{Op: "CaptureStart", Message: "backend closed", Err: ErrDeviceUnavailable}
	}
	return nil
}

func (b *linuxVoiceBackend) CaptureRead(dst []byte) (int, error) {
	return b.captureRing.ReadAligned(dst), nil
}

func (b *linuxVoiceBackend) CaptureStop() {
	b.mu.Lock()
	if b.stopCapture != nil {
		close(b.stopCapture)
		b.stopCapture = nil
		b.captureActive = false
	}
	b.mu.Unlock()
	b.captureRing.Reset()
}

func (b *linuxVoiceBackend) Close() error {
	b.CaptureStop()
	b.StopOutput()
	_ = b.tasks.Shutdown(5 * time.Second)
	return nil
}

func (b *linuxVoiceBackend) renderLoop(stream uintptr, format PcmFormat, stopCh <-chan struct{}) {
	defer paSimpleFree(stream)

	// 20 ms render chunks
	chunkBytes := (int(format.SampleRate) / 50) * format.BytesPerFrame()
	if chunkBytes < format.BytesPerFrame() {
		chunkBytes = format.BytesPerFrame()
	}
	buf := make([]byte, chunkBytes)
	var paErr int32
	for {
		select {
		case <-stopCh:
			return
		default:
		}
		n := b.playback.pullPCM(buf)
		if n == 0 {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		if paSimpleWrite(stream, unsafe.Pointer(&buf[0]), uintptr(n), &paErr) < 0 {
			return
		}
	}
}

func (b *linuxVoiceBackend) captureLoop(stream uintptr, stopCh <-chan struct{}) {
	defer paSimpleFree(stream)

	buf := make([]byte, CaptureFrameBytes)
	var paErr int32
	for {
		select {
		case <-stopCh:
			return
		default:
		}
		if paSimpleRead(stream, unsafe.Pointer(&buf[0]), uintptr(len(buf)), &paErr) < 0 {
			return
		}
		b.captureRing.Write(buf)
	}
}

func pulseErrString(code int32) string {
	if paStrerror != nil {
		if s := paStrerror(code); s != "" {
			return s
		}
	}
	return fmt.Sprintf("pulse error %d", code)
}
