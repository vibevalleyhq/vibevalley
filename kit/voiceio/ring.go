package voiceio

import "sync"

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

// NewCaptureRing constructs a capture ring with the given byte capacity and
// frame alignment. Zero values default to CaptureRingCapacity (160,000 bytes,
// 5 seconds @ 16 kHz mono) and CaptureFrameBytes (640 bytes, 20 ms).
func NewCaptureRing(capacity, frameBytes int) *CaptureRing {
	if frameBytes <= 0 {
		frameBytes = CaptureFrameBytes
	}
	if capacity < frameBytes {
		capacity = CaptureRingCapacity
	}
	return &CaptureRing{
		buf:        make([]byte, capacity),
		frameBytes: frameBytes,
	}
}

// Reset clears all buffered audio and resets the dropped byte counter.
func (r *CaptureRing) Reset() {
	r.mu.Lock()
	r.head = 0
	r.length = 0
	r.droppedBytes = 0
	r.mu.Unlock()
}

// Write appends captured PCM bytes into the ring, discarding whole oldest frames
// if needed to fit within capacity.
func (r *CaptureRing) Write(src []byte) {
	n := len(src)
	if n == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	capBytes := len(r.buf)
	if n >= capBytes {
		keep := capBytes - (capBytes % r.frameBytes)
		if keep == 0 {
			keep = capBytes
		}
		skip := n - keep
		r.droppedBytes += uint64(r.length) + uint64(skip)
		copy(r.buf[:keep], src[skip:skip+keep])
		r.head = 0
		r.length = keep
		return
	}
	if r.length+n > capBytes {
		overflow := (r.length + n) - capBytes
		drop := ((overflow + r.frameBytes - 1) / r.frameBytes) * r.frameBytes
		if drop > r.length {
			drop = r.length
		}
		r.head = (r.head + drop) % capBytes
		r.length -= drop
		r.droppedBytes += uint64(drop)
	}
	tail := (r.head + r.length) % capBytes
	first := capBytes - tail
	if first >= n {
		copy(r.buf[tail:tail+n], src)
	} else {
		copy(r.buf[tail:capBytes], src[:first])
		copy(r.buf[0:n-first], src[first:])
	}
	r.length += n
}

// ReadAligned drains up to len(dst) bytes, rounded down to whole frameBytes
// (e.g. 640-byte 20 ms frames), into dst and returns the number of bytes read.
func (r *CaptureRing) ReadAligned(dst []byte) int {
	if len(dst) == 0 {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	n := len(dst)
	if n > r.length {
		n = r.length
	}
	n -= n % r.frameBytes
	if n <= 0 {
		return 0
	}
	capBytes := len(r.buf)
	first := capBytes - r.head
	if first >= n {
		copy(dst[:n], r.buf[r.head:r.head+n])
	} else {
		copy(dst[:first], r.buf[r.head:capBytes])
		copy(dst[first:n], r.buf[0:n-first])
	}
	r.head = (r.head + n) % capBytes
	r.length -= n
	return n
}

// Len returns the number of buffered bytes currently available.
func (r *CaptureRing) Len() int {
	r.mu.Lock()
	n := r.length
	r.mu.Unlock()
	return n
}

// DroppedBytes returns the cumulative bytes discarded due to ring overflow.
func (r *CaptureRing) DroppedBytes() uint64 {
	r.mu.Lock()
	d := r.droppedBytes
	r.mu.Unlock()
	return d
}
