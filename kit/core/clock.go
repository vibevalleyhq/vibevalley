// Package core provides domain-agnostic application kernel and system primitives:
// Clock/ManualClock, BizError/ErrorClass, Secret[T] & Redactor, TaskGroup, Lifecycle/Application,
// EventBus, KeyLock[K], SingleFlight[K,V], RetryPolicy, atomic FS, bounded Process, and Git helpers.
package core

import (
	"sync/atomic"
	"time"
)

// Clock provides wall-clock timestamps (injectable for deterministic testing).
type Clock interface {
	Now() time.Time
	NowMS() int64
}

// SystemClock implements Clock using the OS wall clock.
type SystemClock struct{}

// Now returns the current UTC time.
func (SystemClock) Now() time.Time {
	return time.Now().UTC() //ward:allow time-now
}

// NowMS returns the current Unix epoch timestamp in milliseconds.
func (SystemClock) NowMS() int64 {
	return time.Now().UnixMilli() //ward:allow time-now
}

var defaultSystemClock Clock = SystemClock{}

// DefaultClock returns the shared SystemClock singleton.
func DefaultClock() Clock {
	return defaultSystemClock
}

// ManualClock is a thread-safe deterministic clock for tests.
type ManualClock struct {
	ms atomic.Int64
}

// NewManualClock creates a ManualClock initialized to startMS (Unix epoch milliseconds).
func NewManualClock(startMS int64) *ManualClock {
	c := &ManualClock{}
	c.ms.Store(startMS)
	return c
}

// Now returns the manual clock's current UTC time.
func (c *ManualClock) Now() time.Time {
	return time.UnixMilli(c.ms.Load()).UTC()
}

// NowMS returns the manual clock's current Unix epoch milliseconds.
func (c *ManualClock) NowMS() int64 {
	return c.ms.Load()
}

// Set sets the manual clock to t.
func (c *ManualClock) Set(t time.Time) {
	c.ms.Store(t.UnixMilli())
}

// SetMS sets the manual clock to ms (Unix epoch milliseconds).
func (c *ManualClock) SetMS(ms int64) {
	c.ms.Store(ms)
}

// Advance moves the manual clock forward by d and returns the new timestamp in milliseconds.
func (c *ManualClock) Advance(d time.Duration) int64 {
	return c.ms.Add(d.Milliseconds())
}
