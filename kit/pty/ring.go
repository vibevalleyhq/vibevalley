package pty

import "sync"

// RingBuffer is a thread-safe bounded ring buffer for retaining recent raw PTY
// output bytes without unbounded memory growth.
type RingBuffer struct {
	mu   sync.RWMutex
	buf  []byte
	head int
	size int
}

// NewRingBuffer creates a RingBuffer with the given byte capacity.
func NewRingBuffer(capacity int) *RingBuffer {
	if capacity <= 0 {
		return &RingBuffer{}
	}
	return &RingBuffer{
		buf: make([]byte, capacity),
	}
}

// Write appends p into the ring buffer, overwriting the oldest bytes when full.
func (r *RingBuffer) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	capN := len(r.buf)
	if capN == 0 {
		return len(p), nil
	}
	if len(p) >= capN {
		copy(r.buf, p[len(p)-capN:])
		r.head = 0
		r.size = capN
		return len(p), nil
	}
	writePos := (r.head + r.size) % capN
	first := min(len(p), capN-writePos)
	copy(r.buf[writePos:writePos+first], p[:first])
	if first < len(p) {
		copy(r.buf[:len(p)-first], p[first:])
	}
	if r.size+len(p) > capN {
		overflow := r.size + len(p) - capN
		r.head = (r.head + overflow) % capN
		r.size = capN
	} else {
		r.size += len(p)
	}
	return len(p), nil
}

// Bytes returns a chronological copy of all bytes currently in the buffer.
func (r *RingBuffer) Bytes() []byte {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.size == 0 {
		return nil
	}
	out := make([]byte, r.size)
	capN := len(r.buf)
	first := min(r.size, capN-r.head)
	copy(out[:first], r.buf[r.head:r.head+first])
	if first < r.size {
		copy(out[first:], r.buf[:r.size-first])
	}
	return out
}

// Len returns the number of bytes currently stored.
func (r *RingBuffer) Len() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.size
}

// Cap returns the maximum byte capacity.
func (r *RingBuffer) Cap() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.buf)
}

// Reset clears the buffer contents while keeping allocated capacity.
func (r *RingBuffer) Reset() {
	r.mu.Lock()
	r.head = 0
	r.size = 0
	r.mu.Unlock()
}
