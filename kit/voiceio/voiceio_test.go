package voiceio

import (
	"encoding/binary"
	"errors"
	"math"
	"sync"
	"sync/atomic"
	"testing"
)

func TestPcmFormatAndPositionValidation(t *testing.T) {
	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -1.0} {
		if _, err := ValidatePosition(bad); err == nil {
			t.Fatalf("expected error for position %v", bad)
		}
	}
	if pos, err := ValidatePosition(1.25); err != nil || pos != 1.25 {
		t.Fatalf("ValidatePosition(1.25) = (%v, %v)", pos, err)
	}

	if err := (PcmFormat{SampleRate: 24_000, Channels: 1}).Validate(); err != nil {
		t.Fatalf("unexpected error for 24kHz mono: %v", err)
	}
	for _, bad := range []PcmFormat{
		{SampleRate: 0, Channels: 1},
		{SampleRate: 7999, Channels: 1},
		{SampleRate: 192001, Channels: 1},
		{SampleRate: 24_000, Channels: 0},
		{SampleRate: 24_000, Channels: 3},
	} {
		if err := bad.Validate(); !errors.Is(err, ErrInvalidPcmFormat) {
			t.Fatalf("format %+v: got %v, want ErrInvalidPcmFormat", bad, err)
		}
	}
}

func TestPCM16RMSLevelCalibration(t *testing.T) {
	if got := PCM16RMSLevel(nil); got != 0 {
		t.Fatalf("empty = %v, want 0", got)
	}
	if got := PCM16RMSLevel([]byte{0, 0, 0, 0}); got != 0 {
		t.Fatalf("silence = %v, want 0", got)
	}

	pack := func(v int16) []byte {
		var b [4]byte
		binary.LittleEndian.PutUint16(b[0:2], uint16(v))
		binary.LittleEndian.PutUint16(b[2:4], uint16(v))
		return b[:]
	}

	// Quiet room noise at or below -54 dBFS stays gated at 0; faint hum stays near 0.
	if got := PCM16RMSLevel(pack(64)); got != 0 {
		t.Fatalf("quiet room = %v, want 0", got)
	}
	if got := PCM16RMSLevel(pack(82)); got >= 0.12 {
		t.Fatalf("faint room hum = %v, want < 0.12", got)
	}

	soft := PCM16RMSLevel(pack(164))    // ~0.005 RMS
	medium := PCM16RMSLevel(pack(655))  // ~0.020 RMS
	strong := PCM16RMSLevel(pack(1638)) // ~0.050 RMS
	mid := PCM16RMSLevel(pack(4096))    // ~0.125 RMS

	for name, lvl := range map[string]float64{"soft": soft, "medium": medium, "strong": strong} {
		if lvl < 0.25 || lvl > 0.95 {
			t.Fatalf("%s speech = %v, want in [0.25, 0.95]", name, lvl)
		}
	}
	if !(soft < medium && medium < strong && strong < mid) {
		t.Fatalf("expected monotonic increase: soft=%v medium=%v strong=%v mid=%v", soft, medium, strong, mid)
	}
	if mid <= 0.85 || mid >= 0.98 {
		t.Fatalf("mid speech = %v, want in (0.85, 0.98)", mid)
	}

	var peak [2]byte
	binary.LittleEndian.PutUint16(peak[:], uint16(math.MaxInt16))
	if got := PCM16RMSLevel(peak[:]); got != 1.0 {
		t.Fatalf("positive peak = %v, want 1.0", got)
	}
	binary.LittleEndian.PutUint16(peak[:], uint16(0x8000)) // -32768
	if got := PCM16RMSLevel(peak[:]); got != 1.0 {
		t.Fatalf("negative peak = %v, want 1.0", got)
	}
}

func TestCaptureRingFrameAlignmentAndOverflow(t *testing.T) {
	ring := NewCaptureRing(CaptureFrameBytes*3, CaptureFrameBytes)

	frame := func(tag byte) []byte {
		b := make([]byte, CaptureFrameBytes)
		for i := range b {
			b[i] = tag
		}
		return b
	}

	// Write 2.5 frames -> only 2 whole frames readable.
	ring.Write(frame(1))
	ring.Write(frame(2))
	ring.Write(frame(3)[:CaptureFrameBytes/2])

	dst := make([]byte, CaptureFrameBytes*4)
	n := ring.ReadAligned(dst)
	if n != CaptureFrameBytes*2 {
		t.Fatalf("ReadAligned = %d, want %d", n, CaptureFrameBytes*2)
	}
	if dst[0] != 1 || dst[CaptureFrameBytes] != 2 {
		t.Fatalf("unexpected frame bytes: %d, %d", dst[0], dst[CaptureFrameBytes])
	}
	if ring.Len() != CaptureFrameBytes/2 {
		t.Fatalf("remaining len = %d, want %d", ring.Len(), CaptureFrameBytes/2)
	}

	// Complete frame 3, then write frames 4, 5, 6 to trigger frame-aligned overflow drop.
	ring.Write(frame(3)[CaptureFrameBytes/2:])
	ring.Write(frame(4))
	ring.Write(frame(5))
	ring.Write(frame(6))

	if ring.DroppedBytes() == 0 || ring.DroppedBytes()%uint64(CaptureFrameBytes) != 0 {
		t.Fatalf("DroppedBytes = %d, want non-zero multiple of %d", ring.DroppedBytes(), CaptureFrameBytes)
	}
	n = ring.ReadAligned(dst)
	if n != CaptureFrameBytes*3 {
		t.Fatalf("ReadAligned after overflow = %d, want %d", n, CaptureFrameBytes*3)
	}
	if dst[0] != 4 || dst[CaptureFrameBytes] != 5 || dst[CaptureFrameBytes*2] != 6 {
		t.Fatalf("expected newest 3 frames [4,5,6], got [%d,%d,%d]", dst[0], dst[CaptureFrameBytes], dst[CaptureFrameBytes*2])
	}
}

func TestLeaseManagerMutualExclusion(t *testing.T) {
	var capStops, outStops atomic.Int32
	mgr := NewLeaseManager(
		func() { capStops.Add(1) },
		func() { outStops.Add(1) },
		nil,
	)

	capLease, err := mgr.ReserveCapture()
	if err != nil {
		t.Fatalf("ReserveCapture failed: %v", err)
	}
	if _, err := mgr.ReserveCapture(); !errors.Is(err, ErrCaptureAlreadyActive) {
		t.Fatalf("second ReserveCapture got %v, want ErrCaptureAlreadyActive", err)
	}
	outLease, err := mgr.ReserveOutput()
	if err != nil {
		t.Fatalf("ReserveOutput failed while capture active: %v", err)
	}
	// Call requires both -> must fail and not release existing leases.
	if _, err := mgr.ReserveForCall(); err == nil {
		t.Fatalf("ReserveForCall should fail when output+capture already held")
	}

	outLease.Release()
	// Now only capture is held -> ReserveForCall must acquire output, fail on capture, and roll back output!
	if _, err := mgr.ReserveForCall(); !errors.Is(err, ErrCaptureAlreadyActive) {
		t.Fatalf("ReserveForCall with capture held got %v, want ErrCaptureAlreadyActive", err)
	}
	if mgr.OutputReserved() {
		t.Fatalf("output lease leaked after ReserveForCall rollback")
	}

	capLease.Release()
	capLease.Release() // idempotent
	if capStops.Load() != 1 {
		t.Fatalf("capture stop hook called %d times, want 1", capStops.Load())
	}

	callLease, err := mgr.ReserveForCall()
	if err != nil {
		t.Fatalf("ReserveForCall failed: %v", err)
	}
	if _, err := mgr.ReserveCapture(); err == nil {
		t.Fatalf("ReserveCapture should fail while call held")
	}
	if _, err := mgr.ReserveOutput(); err == nil {
		t.Fatalf("ReserveOutput should fail while call held")
	}
	callLease.Release()
	callLease.Release()
	if mgr.CaptureReserved() || mgr.OutputReserved() {
		t.Fatalf("leases still held after CallLease.Release()")
	}
}

func TestPlaybackSchedulerSlicingTombstonesAndPlayedMs(t *testing.T) {
	format := PcmFormat{SampleRate: 48_000, Channels: 1}
	sched, err := NewPlaybackScheduler(format)
	if err != nil {
		t.Fatalf("NewPlaybackScheduler: %v", err)
	}
	backend := NewLoopbackBackend()
	if err := backend.StartPCM(format); err != nil {
		t.Fatalf("StartPCM: %v", err)
	}

	// Enqueue 350 ms of 48 kHz mono PCM (33,600 bytes) -> must slice into 4 chunks (100ms, 100ms, 100ms, 50ms).
	pcm350 := make([]byte, 48_000*2*350/1000)
	accepted, err := sched.Enqueue("r1", pcm350, backend.CompletedFrames())
	if err != nil || !accepted {
		t.Fatalf("Enqueue r1 = (%v, %v)", accepted, err)
	}
	if got := sched.PendingChunks(); got != 4 {
		t.Fatalf("PendingChunks = %d, want 4 (100ms slices)", got)
	}

	if err := sched.Drain(backend); err != nil {
		t.Fatalf("Drain: %v", err)
	}
	chunks := backend.PlayedChunks()
	if len(chunks) != 4 {
		t.Fatalf("PlayedChunks = %d, want 4", len(chunks))
	}
	wantSliceBytes := format.SliceBytes() // 9600 bytes = 100 ms @ 48 kHz mono
	for i := 0; i < 3; i++ {
		if len(chunks[i]) != wantSliceBytes {
			t.Fatalf("chunk[%d] len = %d, want %d", i, len(chunks[i]), wantSliceBytes)
		}
	}
	if len(chunks[3]) != wantSliceBytes/2 {
		t.Fatalf("chunk[3] len = %d, want %d", len(chunks[3]), wantSliceBytes/2)
	}

	// Simulate hardware completing 100 ms (4800 frames), then barge-in interrupt.
	backend.AdvancePlayback(4800)
	playedMs := sched.Interrupt("r1", backend)
	if playedMs != 100 {
		t.Fatalf("Interrupt played_audio_ms = %d, want 100", playedMs)
	}
	if !sched.IsTombstoned("r1") {
		t.Fatalf("r1 should be tombstoned after Interrupt")
	}

	// Late audio and FinishRun for tombstoned r1 must be ignored.
	accepted, err = sched.Enqueue("r1", make([]byte, 960), backend.CompletedFrames())
	if err != nil || accepted {
		t.Fatalf("late Enqueue for tombstoned r1 = (%v, %v), want (false, nil)", accepted, err)
	}
	if ok, _ := sched.FinishRun("r1", backend.CompletedFrames()); ok {
		t.Fatalf("late FinishRun for tombstoned r1 should be rejected")
	}

	// A new run r2 works normally.
	if err := backend.StartPCM(format); err != nil {
		t.Fatalf("restart StartPCM: %v", err)
	}
	accepted, err = sched.Enqueue("r2", make([]byte, wantSliceBytes), backend.CompletedFrames())
	if err != nil || !accepted {
		t.Fatalf("Enqueue r2 = (%v, %v)", accepted, err)
	}
	if err := sched.Drain(backend); err != nil {
		t.Fatalf("Drain r2: %v", err)
	}
	backend.AdvancePlayback(4800)
	ok, r2Ms := sched.FinishRun("r2", backend.CompletedFrames())
	if !ok || r2Ms != 100 {
		t.Fatalf("FinishRun r2 = (%v, %d), want (true, 100)", ok, r2Ms)
	}
}

func TestPlaybackSchedulerLookaheadPacingAndLimit(t *testing.T) {
	format := PcmFormat{SampleRate: 16_000, Channels: 1}
	sched, err := NewPlaybackScheduler(format)
	if err != nil {
		t.Fatalf("NewPlaybackScheduler: %v", err)
	}
	backend := NewLoopbackBackend()
	_ = backend.StartPCM(format)

	// Enqueue 3 seconds (exceeds 2s lookahead -> only 20 slices drained initially, 10 stay pending).
	pcm3s := make([]byte, format.BytesPerSecond()*3)
	if ok, err := sched.Enqueue("r-pace", pcm3s, 0); !ok || err != nil {
		t.Fatalf("Enqueue 3s: %v, %v", ok, err)
	}
	if err := sched.Drain(backend); err != nil {
		t.Fatalf("Drain: %v", err)
	}
	if sched.PendingChunks() != 10 {
		t.Fatalf("PendingChunks after 2s lookahead cap = %d, want 10", sched.PendingChunks())
	}

	// Advancing hardware by 1s allows the remaining 10 chunks to drain.
	backend.AdvancePlayback(16_000)
	if err := sched.Drain(backend); err != nil {
		t.Fatalf("Drain 2: %v", err)
	}
	if sched.PendingChunks() != 0 {
		t.Fatalf("PendingChunks after advance = %d, want 0", sched.PendingChunks())
	}

	// Enqueueing >60s must fail with ErrPendingBufferLimit.
	pcm61s := make([]byte, format.BytesPerSecond()*61)
	if _, err := sched.Enqueue("r-huge", pcm61s, 0); !errors.Is(err, ErrPendingBufferLimit) {
		t.Fatalf("Enqueue 61s got %v, want ErrPendingBufferLimit", err)
	}
}

func TestEngineFullDuplexAndConcurrentRing(t *testing.T) {
	lb := NewLoopbackBackend()
	eng := NewEngine(lb)
	defer func() { _ = eng.Close() }()

	if eng.AECMode() != AECModeHardware {
		t.Fatalf("AECMode = %v, want hardware", eng.AECMode())
	}
	callLease, err := eng.ReserveForCall()
	if err != nil {
		t.Fatalf("ReserveForCall: %v", err)
	}
	defer callLease.Release()

	if err := eng.StartCallDuplex(PcmFormat{SampleRate: 24_000, Channels: 1}); err != nil {
		t.Fatalf("StartCallDuplex: %v", err)
	}
	if !lb.IsDuplexActive() {
		t.Fatalf("expected duplex active")
	}

	// Concurrent producer/consumer on capture ring under -race.
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		frame := make([]byte, CaptureFrameBytes)
		for i := 0; i < 50; i++ {
			frame[0] = byte(i)
			lb.InjectCapture(frame)
		}
	}()
	var totalRead atomic.Int64
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			b, rerr := eng.CaptureRead()
			if rerr != nil {
				t.Errorf("CaptureRead: %v", rerr)
				return
			}
			totalRead.Add(int64(len(b)))
		}
	}()
	wg.Wait()

	// Drain any remaining bytes.
	if rem, err := eng.CaptureRead(); err != nil {
		t.Fatalf("final CaptureRead: %v", err)
	} else {
		totalRead.Add(int64(len(rem)))
	}
	if totalRead.Load()%int64(CaptureFrameBytes) != 0 {
		t.Fatalf("totalRead = %d not frame-aligned", totalRead.Load())
	}
}
