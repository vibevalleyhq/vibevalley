package voiceio

import (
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
	leases  *LeaseManager
}

// NewEngine creates an Engine backed by backend. If backend is nil, it uses
// NewPlatformBackend().
func NewEngine(backend Backend) *Engine {
	if backend == nil {
		backend = NewPlatformBackend()
	}
	e := &Engine{backend: backend}
	e.leases = NewLeaseManager(
		func() { e.backend.CaptureStop() },
		func() { e.backend.StopOutput() },
		nil,
	)
	return e
}

// Backend returns the underlying platform or test backend.
func (e *Engine) Backend() Backend {
	return e.backend
}

// AECMode reports the echo-cancellation mode supported by the backend.
func (e *Engine) AECMode() AECMode {
	return e.backend.AECMode()
}

// ReserveOutput acquires the exclusive output lease.
func (e *Engine) ReserveOutput() (*OutputLease, error) {
	return e.leases.ReserveOutput()
}

// ReserveCapture acquires the exclusive capture lease.
func (e *Engine) ReserveCapture() (*CaptureLease, error) {
	return e.leases.ReserveCapture()
}

// ReserveForCall acquires both output and capture leases atomically.
func (e *Engine) ReserveForCall() (*CallLease, error) {
	return e.leases.ReserveForCall()
}

// OutputReserved reports whether audio output is currently leased.
func (e *Engine) OutputReserved() bool {
	return e.leases.OutputReserved()
}

// CaptureReserved reports whether microphone capture is currently leased.
func (e *Engine) CaptureReserved() bool {
	return e.leases.CaptureReserved()
}

// StartPCM initializes playback-only PCM streaming.
func (e *Engine) StartPCM(format PcmFormat) error {
	if err := format.Validate(); err != nil {
		return err
	}
	return e.backend.StartPCM(format)
}

// StartCallDuplex atomically initializes full-duplex hardware-AEC capture + PCM playback.
func (e *Engine) StartCallDuplex(format PcmFormat) error {
	if err := format.Validate(); err != nil {
		return err
	}
	return e.backend.StartCallDuplex(format)
}

// AppendBytes appends complete PCM16 sample frames to the output playback queue.
func (e *Engine) AppendBytes(pcm []byte) error {
	return e.backend.AppendBytes(pcm)
}

// PlaybackState returns the current playback state snapshot.
func (e *Engine) PlaybackState() PlaybackState {
	return e.backend.PlaybackState()
}

// QueuedSeconds returns seconds of audio currently queued in the output driver.
func (e *Engine) QueuedSeconds() float64 {
	return e.backend.PlaybackState().QueuedSeconds
}

// CompletedFrames returns the cumulative playback frames rendered since StartPCM/StartCallDuplex.
func (e *Engine) CompletedFrames() uint64 {
	return e.backend.CompletedFrames()
}

// StopOutput halts PCM playback immediately and resets queued/completed counters.
func (e *Engine) StopOutput() {
	e.backend.StopOutput()
}

// CaptureStart starts 16 kHz mono PCM16 microphone capture.
func (e *Engine) CaptureStart() error {
	return e.backend.CaptureStart()
}

// CaptureRead reads available complete 20 ms (640-byte) capture frames.
func (e *Engine) CaptureRead() ([]byte, error) {
	buf := make([]byte, CaptureFrameBytes*10)
	n, err := e.backend.CaptureRead(buf)
	if err != nil {
		return nil, err
	}
	return buf[:n], nil
}

// CaptureReadInto reads available complete 20 ms frames into dst.
func (e *Engine) CaptureReadInto(dst []byte) (int, error) {
	return e.backend.CaptureRead(dst)
}

// CaptureStop halts microphone capture and clears buffered capture audio.
func (e *Engine) CaptureStop() {
	e.backend.CaptureStop()
}

// Close releases backend resources.
func (e *Engine) Close() error {
	return e.backend.Close()
}

// playbackFIFO is a bounded ring buffer shared by OS backends (darwin/windows/linux)
// to transfer PCM16 bytes from AppendBytes to the real-time render callback/loop
// while accurately tracking queuedFrames and completedFrames.
type playbackFIFO struct {
	mu              sync.Mutex
	format          PcmFormat
	started         bool
	generation      uint64
	buf             []byte
	head            int
	length          int
	queuedFrames    uint64
	completedFrames uint64
}

func (f *playbackFIFO) start(format PcmFormat) {
	f.mu.Lock()
	defer f.mu.Unlock()
	capBytes := format.BytesPerSecond() * MaxDeviceQueueSeconds
	if capBytes < 4096 {
		capBytes = 4096
	}
	f.format = format
	f.started = true
	f.generation++
	f.buf = make([]byte, capBytes)
	f.head = 0
	f.length = 0
	f.queuedFrames = 0
	f.completedFrames = 0
}

func (f *playbackFIFO) stop() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started = false
	f.generation++
	f.head = 0
	f.length = 0
	f.queuedFrames = 0
	f.completedFrames = 0
}

func (f *playbackFIFO) appendPCM(pcm []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.started {
		return ErrOutputNotStarted
	}
	bpf := f.format.BytesPerFrame()
	if len(pcm)%bpf != 0 {
		return ErrPartialSampleFrame
	}
	if len(pcm) == 0 {
		return nil
	}
	frames := uint64(len(pcm) / bpf)
	maxFrames := uint64(f.format.SampleRate) * MaxDeviceQueueSeconds
	if frames+f.queuedFrames > maxFrames {
		return ErrPlaybackQueueFull
	}
	capBytes := len(f.buf)
	if f.length+len(pcm) > capBytes {
		return ErrPlaybackQueueFull
	}
	tail := (f.head + f.length) % capBytes
	first := capBytes - tail
	if first >= len(pcm) {
		copy(f.buf[tail:tail+len(pcm)], pcm)
	} else {
		copy(f.buf[tail:capBytes], pcm[:first])
		copy(f.buf[0:len(pcm)-first], pcm[first:])
	}
	f.length += len(pcm)
	f.queuedFrames += frames
	return nil
}

// pullPCM copies up to len(dst) bytes (zero-filling any remainder on underrun)
// and advances completedFrames by the actual played frames.
func (f *playbackFIFO) pullPCM(dst []byte) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.started || f.length == 0 {
		clear(dst)
		return 0
	}
	bpf := f.format.BytesPerFrame()
	n := len(dst)
	if n > f.length {
		n = f.length
	}
	n -= n % bpf
	if n > 0 {
		capBytes := len(f.buf)
		first := capBytes - f.head
		if first >= n {
			copy(dst[:n], f.buf[f.head:f.head+n])
		} else {
			copy(dst[:first], f.buf[f.head:capBytes])
			copy(dst[first:n], f.buf[0:n-first])
		}
		f.head = (f.head + n) % capBytes
		f.length -= n
		played := uint64(n / bpf)
		if played > f.queuedFrames {
			f.queuedFrames = 0
		} else {
			f.queuedFrames -= played
		}
		f.completedFrames += played
	}
	if n < len(dst) {
		clear(dst[n:])
	}
	return n
}

func (f *playbackFIFO) state() PlaybackState {
	f.mu.Lock()
	defer f.mu.Unlock()
	var queuedSec float64
	if f.format.SampleRate > 0 {
		queuedSec = float64(f.queuedFrames) / float64(f.format.SampleRate)
	}
	return PlaybackState{
		Playing:         f.started && f.queuedFrames > 0,
		QueuedSeconds:   queuedSec,
		CompletedFrames: f.completedFrames,
		PlayedAudioMs:   f.format.MillisFromFrames(f.completedFrames),
	}
}

func (f *playbackFIFO) completed() uint64 {
	f.mu.Lock()
	c := f.completedFrames
	f.mu.Unlock()
	return c
}

// LoopbackBackend is a deterministic, cross-platform in-memory Backend for
// offline testing and headless environments.
type LoopbackBackend struct {
	mu              sync.Mutex
	aecMode         AECMode
	captureRing     *CaptureRing
	playback        playbackFIFO
	captureActive   bool
	duplexActive    bool
	capturedHistory [][]byte
	playedHistory   [][]byte
	captureErr      error
	closed          atomic.Bool
}

// NewLoopbackBackend constructs a deterministic in-memory Backend reporting hardware AEC.
func NewLoopbackBackend() *LoopbackBackend {
	return &LoopbackBackend{
		aecMode:     AECModeHardware,
		captureRing: NewCaptureRing(CaptureRingCapacity, CaptureFrameBytes),
	}
}

func (b *LoopbackBackend) SetAECMode(mode AECMode) {
	b.mu.Lock()
	b.aecMode = mode
	b.mu.Unlock()
}

func (b *LoopbackBackend) AECMode() AECMode {
	b.mu.Lock()
	m := b.aecMode
	b.mu.Unlock()
	return m
}

func (b *LoopbackBackend) StartPCM(format PcmFormat) error {
	if err := format.Validate(); err != nil {
		return err
	}
	b.playback.start(format)
	return nil
}

func (b *LoopbackBackend) StartCallDuplex(format PcmFormat) error {
	if err := format.Validate(); err != nil {
		return err
	}
	b.mu.Lock()
	if b.captureActive {
		b.mu.Unlock()
		return ErrCaptureAlreadyActive
	}
	b.captureActive = true
	b.duplexActive = true
	b.mu.Unlock()
	b.captureRing.Reset()
	b.playback.start(format)
	return nil
}

func (b *LoopbackBackend) AppendBytes(pcm []byte) error {
	if err := b.playback.appendPCM(pcm); err != nil {
		return err
	}
	if len(pcm) > 0 {
		cp := make([]byte, len(pcm))
		copy(cp, pcm)
		b.mu.Lock()
		b.playedHistory = append(b.playedHistory, cp)
		b.mu.Unlock()
	}
	return nil
}

// AdvancePlayback simulates hardware rendering `frames` PCM frames from the FIFO.
func (b *LoopbackBackend) AdvancePlayback(frames int) []byte {
	b.playback.mu.Lock()
	bpf := b.playback.format.BytesPerFrame()
	b.playback.mu.Unlock()
	if bpf <= 0 || frames <= 0 {
		return nil
	}
	out := make([]byte, frames*bpf)
	n := b.playback.pullPCM(out)
	return out[:n]
}

// InjectCapture feeds synthetic 16 kHz mono PCM16 microphone audio into the ring.
func (b *LoopbackBackend) InjectCapture(pcm []byte) {
	b.captureRing.Write(pcm)
}

// SetCaptureError injects a one-shot error returned by the next CaptureRead.
func (b *LoopbackBackend) SetCaptureError(err error) {
	b.mu.Lock()
	b.captureErr = err
	b.mu.Unlock()
}

// PlayedChunks returns a copy of all PCM slices passed to AppendBytes.
func (b *LoopbackBackend) PlayedChunks() [][]byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([][]byte, len(b.playedHistory))
	copy(out, b.playedHistory)
	return out
}

// IsDuplexActive reports whether StartCallDuplex is currently active.
func (b *LoopbackBackend) IsDuplexActive() bool {
	b.mu.Lock()
	v := b.duplexActive
	b.mu.Unlock()
	return v
}

func (b *LoopbackBackend) PlaybackState() PlaybackState {
	return b.playback.state()
}

func (b *LoopbackBackend) CompletedFrames() uint64 {
	return b.playback.completed()
}

func (b *LoopbackBackend) StopOutput() {
	b.playback.stop()
}

func (b *LoopbackBackend) CaptureStart() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.captureActive {
		return ErrCaptureAlreadyActive
	}
	b.captureActive = true
	b.captureRing.Reset()
	return nil
}

func (b *LoopbackBackend) CaptureRead(dst []byte) (int, error) {
	b.mu.Lock()
	if err := b.captureErr; err != nil {
		b.captureErr = nil
		b.mu.Unlock()
		return 0, err
	}
	b.mu.Unlock()
	return b.captureRing.ReadAligned(dst), nil
}

func (b *LoopbackBackend) CaptureStop() {
	b.mu.Lock()
	b.captureActive = false
	b.duplexActive = false
	b.mu.Unlock()
	b.captureRing.Reset()
}

func (b *LoopbackBackend) Close() error {
	b.closed.Store(true)
	b.CaptureStop()
	b.StopOutput()
	return nil
}
