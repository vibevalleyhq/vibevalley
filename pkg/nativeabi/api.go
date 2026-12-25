package nativeabi

import "errors"

// ErrUnsupported indicates dynamic dlopen/dlsym probing is not supported on the current OS.
var ErrUnsupported = errors.New("nativeabi: dynamic dlopen unsupported on platform")

// Library tracks an opened dynamic shared library and the outcome of every
// required and optional symbol binding performed against it.
type Library struct {
	path            string
	handle          uintptr
	bound           int
	total           int
	missing         []string
	optionalMissing []string
}

// ProbeReport summarizes the live symbol binding health of a native subsystem.
type ProbeReport struct {
	Subsystem string   `json:"subsystem"`
	Available bool     `json:"available"`
	Degraded  bool     `json:"degraded,omitempty"`
	Bound     int      `json:"bound"`
	Total     int      `json:"total"`
	Missing   []string `json:"missing,omitempty"`
	Detail    string   `json:"detail,omitempty"`
}

// Open dynamically loads the shared library at path with lazy/global symbol
// visibility on supported Unix platforms (darwin, linux).
func Open(path string) (*Library, error) {
	return openLibrary(path)
}

// RegisterAddr binds a pre-resolved C function address to fptr inside a panic-recovery
// safety net, returning false if registration fails or panics.
func RegisterAddr(fptr any, addr uintptr) (ok bool) {
	return registerAddr(fptr, addr)
}

// Summarize aggregates one or more Library binding states into a subsystem ProbeReport.
func Summarize(subsystem string, libs ...*Library) ProbeReport {
	return summarizeLibs(subsystem, libs...)
}

// RegisterProbe registers a named subsystem ABI health probe.
func RegisterProbe(subsystem string, fn func() ProbeReport) {
	registerProbe(subsystem, fn)
}

// RunProbes executes all registered subsystem probes and returns their reports
// sorted deterministically by Subsystem.
func RunProbes() []ProbeReport {
	return runProbes()
}
