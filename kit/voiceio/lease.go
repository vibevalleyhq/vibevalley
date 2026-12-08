package voiceio

import (
	"sync"
	"sync/atomic"
)

// Lease represents an exclusive audio reservation (output, capture, or full-duplex call).
// Release is idempotent and safe to call multiple times.
type Lease interface {
	Release()
}

// LeaseManager enforces mutually exclusive audio reservations:
//   - Capture lease: exclusive microphone capture (e.g. dictation ASR)
//   - Output lease: exclusive PCM/TTS playback
//   - Call lease: holds BOTH output and capture atomically (full-duplex voice call)
//
// Matches apps/mac/src/platform/audio/device.rs semantics: output and capture
// may coexist independently, while a call lease conflicts with either.
type LeaseManager struct {
	captureReserved atomic.Bool
	outputReserved  atomic.Bool
	onReleaseCap    func()
	onReleaseOut    func()
	onFlushOut      func() error
}

// NewLeaseManager constructs a LeaseManager with optional lifecycle hooks
// invoked on capture/output release and output acquisition flush.
func NewLeaseManager(onReleaseCapture, onReleaseOutput func(), onFlushOutput func() error) *LeaseManager {
	return &LeaseManager{
		onReleaseCap: onReleaseCapture,
		onReleaseOut: onReleaseOutput,
		onFlushOut:   onFlushOutput,
	}
}

// CaptureLease holds exclusive microphone capture rights until Release is called.
type CaptureLease struct {
	mgr  *LeaseManager
	once sync.Once
}

// Release stops capture (if a hook is configured) and frees the capture lease.
func (l *CaptureLease) Release() {
	if l == nil || l.mgr == nil {
		return
	}
	l.once.Do(func() {
		if l.mgr.onReleaseCap != nil {
			l.mgr.onReleaseCap()
		}
		l.mgr.captureReserved.Store(false)
	})
}

// OutputLease holds exclusive audio output rights until Release is called.
type OutputLease struct {
	mgr  *LeaseManager
	once sync.Once
}

// Release stops output (if a hook is configured) and frees the output lease.
func (l *OutputLease) Release() {
	if l == nil || l.mgr == nil {
		return
	}
	l.once.Do(func() {
		if l.mgr.onReleaseOut != nil {
			l.mgr.onReleaseOut()
		}
		l.mgr.outputReserved.Store(false)
	})
}

// CallLease holds both capture and output leases atomically for a full-duplex call.
type CallLease struct {
	capture *CaptureLease
	output  *OutputLease
	once    sync.Once
}

// Release frees capture first, then output, matching Rust CallAudio drop order.
func (l *CallLease) Release() {
	if l == nil {
		return
	}
	l.once.Do(func() {
		if l.capture != nil {
			l.capture.Release()
		}
		if l.output != nil {
			l.output.Release()
		}
	})
}

// ReserveCapture acquires the exclusive capture lease.
func (m *LeaseManager) ReserveCapture() (*CaptureLease, error) {
	if m.captureReserved.Swap(true) {
		return nil, ErrCaptureAlreadyActive
	}
	return &CaptureLease{mgr: m}, nil
}

// ReserveOutput acquires the exclusive output lease and flushes any pending output queue.
func (m *LeaseManager) ReserveOutput() (*OutputLease, error) {
	if m.outputReserved.Swap(true) {
		return nil, ErrOutputReservedByCall
	}
	lease := &OutputLease{mgr: m}
	if m.onFlushOut != nil {
		if err := m.onFlushOut(); err != nil {
			lease.Release()
			return nil, err
		}
	}
	return lease, nil
}

// ReserveForCall atomically acquires both output and capture leases for a full-duplex call.
// If capture acquisition fails, the output lease is rolled back immediately.
func (m *LeaseManager) ReserveForCall() (*CallLease, error) {
	out, err := m.ReserveOutput()
	if err != nil {
		return nil, err
	}
	capLease, err := m.ReserveCapture()
	if err != nil {
		out.Release()
		return nil, err
	}
	return &CallLease{
		capture: capLease,
		output:  out,
	}, nil
}

// CaptureReserved reports whether microphone capture is currently leased.
func (m *LeaseManager) CaptureReserved() bool {
	return m.captureReserved.Load()
}

// OutputReserved reports whether audio output is currently leased.
func (m *LeaseManager) OutputReserved() bool {
	return m.outputReserved.Load()
}
