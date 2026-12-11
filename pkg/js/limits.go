package js

import "time"

const (
	DefaultMaxMemoryBytes   = 16 << 20 // 16 MiB
	DefaultMaxStringBytes   = 1 << 20  // 1 MiB
	DefaultMaxSourceBytes   = 512 << 10
	DefaultMaxOutputBytes   = 1 << 20
	DefaultMaxCallStackSize = 256
	DefaultMaxSteps         = 10_000
	DefaultMaxVars          = 256
	DefaultTimeout          = 5 * time.Second
)

// Limits bounds CPU, memory, call-stack, string, variable, and output usage
// for a single isolated Sandbox realm.
type Limits struct {
	Timeout          time.Duration
	MaxCallStackSize int
	MaxMemoryBytes   int
	MaxStringBytes   int
	MaxSourceBytes   int
	MaxOutputBytes   int
	MaxSteps         int
	MaxVars          int
}

// DefaultLimits returns balanced limits suitable for general sandbox scripts.
func DefaultLimits() Limits {
	return Limits{
		Timeout:          DefaultTimeout,
		MaxCallStackSize: DefaultMaxCallStackSize,
		MaxMemoryBytes:   DefaultMaxMemoryBytes,
		MaxStringBytes:   DefaultMaxStringBytes,
		MaxSourceBytes:   DefaultMaxSourceBytes,
		MaxOutputBytes:   DefaultMaxOutputBytes,
		MaxSteps:         0, // disabled unless explicitly enabled
		MaxVars:          DefaultMaxVars,
	}
}

// CodeModeLimits returns limits aligned with v/agent codemode defaults.
func CodeModeLimits() Limits {
	l := DefaultLimits()
	l.Timeout = 5 * time.Second
	l.MaxSteps = DefaultMaxSteps
	l.MaxSourceBytes = DefaultMaxMemoryBytes
	return l
}

// MotionLimits returns limits aligned with pkg/motion runtime defaults.
func MotionLimits() Limits {
	l := DefaultLimits()
	l.Timeout = 1500 * time.Millisecond
	return l
}

// WidgetLimits returns limits aligned with VvWidget render/event defaults.
func WidgetLimits(taskMode bool) Limits {
	l := DefaultLimits()
	if taskMode {
		l.Timeout = 500 * time.Millisecond
	} else {
		l.Timeout = 25 * time.Millisecond
	}
	return l
}

// Normalize fills zero/negative fields with safe defaults and enforces caps.
func (l Limits) Normalize() Limits {
	if l.Timeout <= 0 {
		l.Timeout = DefaultTimeout
	}
	if l.MaxCallStackSize <= 0 {
		l.MaxCallStackSize = DefaultMaxCallStackSize
	}
	if l.MaxMemoryBytes <= 0 {
		l.MaxMemoryBytes = DefaultMaxMemoryBytes
	}
	if l.MaxStringBytes <= 0 {
		l.MaxStringBytes = DefaultMaxStringBytes
	}
	if l.MaxStringBytes > l.MaxMemoryBytes {
		l.MaxStringBytes = l.MaxMemoryBytes
	}
	if l.MaxSourceBytes <= 0 {
		l.MaxSourceBytes = DefaultMaxSourceBytes
	}
	if l.MaxSourceBytes > l.MaxMemoryBytes {
		l.MaxSourceBytes = l.MaxMemoryBytes
	}
	if l.MaxOutputBytes <= 0 {
		l.MaxOutputBytes = DefaultMaxOutputBytes
	}
	if l.MaxVars <= 0 {
		l.MaxVars = DefaultMaxVars
	}
	return l
}
