// Package nativeabi provides a zero-CGO, zero-panic isolation bulkhead around
// dynamic native library loading and symbol binding.
//
// Unlike raw purego library-symbol registration—which panics when a symbol is
// missing or moved in a future OS release—Library.Bind and Library.BindOptional
// resolve symbols explicitly and guard trampoline registration with panic
// recovery so callers can degrade gracefully across OS upgrades.
package nativeabi

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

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

// Open dynamically loads the shared library at path with lazy/global symbol
// visibility on supported Unix platforms (darwin, linux).
func Open(path string) (*Library, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("nativeabi: empty library path")
	}
	h, err := sysDlopen(path)
	if err != nil {
		return nil, err
	}
	if h == 0 {
		return nil, fmt.Errorf("nativeabi: dlopen %s returned null handle", path)
	}
	return &Library{path: path, handle: h}, nil
}

// Path returns the path passed to Open.
func (l *Library) Path() string {
	if l == nil {
		return ""
	}
	return l.path
}

// Handle returns the underlying dynamic loader handle.
func (l *Library) Handle() uintptr {
	if l == nil {
		return 0
	}
	return l.handle
}

// Bound returns the count of successfully bound symbols.
func (l *Library) Bound() int {
	if l == nil {
		return 0
	}
	return l.bound
}

// Total returns the total count of required and optional symbol binding attempts.
func (l *Library) Total() int {
	if l == nil {
		return 0
	}
	return l.total
}

// Missing returns a copy of all required symbols that failed to resolve or bind.
func (l *Library) Missing() []string {
	if l == nil || len(l.missing) == 0 {
		return nil
	}
	return slices.Clone(l.missing)
}

// OptionalMissing returns a copy of optional symbols that were absent at runtime.
func (l *Library) OptionalMissing() []string {
	if l == nil || len(l.optionalMissing) == 0 {
		return nil
	}
	return slices.Clone(l.optionalMissing)
}

// Degraded reports whether at least one optional symbol was unavailable.
func (l *Library) Degraded() bool {
	return l != nil && len(l.optionalMissing) > 0
}

// OK reports whether the library handle is valid and all required symbols bound cleanly.
func (l *Library) OK() bool {
	return l != nil && l.handle != 0 && len(l.missing) == 0
}

// Err returns nil if OK() is true, or a descriptive error listing missing required symbols.
func (l *Library) Err() error {
	if l == nil {
		return errors.New("nativeabi: library not opened")
	}
	if l.handle == 0 {
		return fmt.Errorf("nativeabi: %s: invalid library handle", l.path)
	}
	if len(l.missing) == 0 {
		return nil
	}
	return fmt.Errorf("nativeabi: %s: missing required symbol(s): %s", l.path, strings.Join(l.missing, ", "))
}

// Sym resolves a raw symbol address without panicking or mutating binding counters.
func (l *Library) Sym(symbol string) (uintptr, bool) {
	if l == nil || l.handle == 0 || symbol == "" {
		return 0, false
	}
	addr, err := safeDlsym(l.handle, symbol)
	if err != nil || addr == 0 {
		return 0, false
	}
	return addr, true
}

// Bind resolves a required symbol and registers its Go function trampoline into fptr.
// If the symbol is absent or trampoline registration fails, Bind records symbol in
// Missing and returns false without panicking.
func (l *Library) Bind(fptr any, symbol string) bool {
	if l == nil {
		return false
	}
	l.total++
	if l.handle == 0 || fptr == nil || symbol == "" {
		l.missing = append(l.missing, symbol)
		return false
	}
	addr, err := safeDlsym(l.handle, symbol)
	if err != nil || addr == 0 {
		l.missing = append(l.missing, symbol)
		return false
	}
	if !RegisterAddr(fptr, addr) {
		l.missing = append(l.missing, symbol)
		return false
	}
	l.bound++
	return true
}

// BindOptional resolves an optional symbol and registers its Go function trampoline
// into fptr. If the symbol is absent, BindOptional returns false without recording
// it in Missing so l.OK() remains true.
func (l *Library) BindOptional(fptr any, symbol string) bool {
	if l == nil {
		return false
	}
	l.total++
	if l.handle == 0 || fptr == nil || symbol == "" {
		l.optionalMissing = append(l.optionalMissing, symbol)
		return false
	}
	addr, err := safeDlsym(l.handle, symbol)
	if err != nil || addr == 0 {
		l.optionalMissing = append(l.optionalMissing, symbol)
		return false
	}
	if !RegisterAddr(fptr, addr) {
		l.optionalMissing = append(l.optionalMissing, symbol)
		return false
	}
	l.bound++
	return true
}

// RegisterAddr binds a pre-resolved C function address to fptr inside a panic-recovery
// safety net, returning false if registration fails or panics.
func RegisterAddr(fptr any, addr uintptr) (ok bool) {
	if fptr == nil || addr == 0 {
		return false
	}
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	return sysRegisterFunc(fptr, addr)
}

func safeDlsym(handle uintptr, symbol string) (addr uintptr, err error) {
	defer func() {
		if r := recover(); r != nil {
			addr = 0
			err = fmt.Errorf("nativeabi: dlsym %s panicked: %v", symbol, r)
		}
	}()
	return sysDlsym(handle, symbol)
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

// Summarize aggregates one or more Library binding states into a subsystem ProbeReport.
func Summarize(subsystem string, libs ...*Library) ProbeReport {
	rep := ProbeReport{
		Subsystem: subsystem,
		Available: len(libs) > 0,
	}
	var optMissing []string
	for _, l := range libs {
		if l == nil || l.handle == 0 {
			rep.Available = false
			continue
		}
		rep.Bound += l.bound
		rep.Total += l.total
		if len(l.missing) > 0 {
			rep.Available = false
			rep.Missing = append(rep.Missing, l.missing...)
		}
		if len(l.optionalMissing) > 0 {
			rep.Degraded = true
			optMissing = append(optMissing, l.optionalMissing...)
		}
	}
	if len(optMissing) > 0 {
		rep.Detail = "optional symbols unavailable: " + strings.Join(optMissing, ", ")
	}
	return rep
}

var (
	probesMu sync.RWMutex
	probes   = make(map[string]func() ProbeReport)
)

// RegisterProbe registers a named subsystem ABI health probe.
func RegisterProbe(subsystem string, fn func() ProbeReport) {
	subsystem = strings.TrimSpace(subsystem)
	if subsystem == "" || fn == nil {
		return
	}
	probesMu.Lock()
	probes[subsystem] = fn
	probesMu.Unlock()
}

// RunProbes executes all registered subsystem probes and returns their reports
// sorted deterministically by Subsystem.
func RunProbes() []ProbeReport {
	probesMu.RLock()
	names := make([]string, 0, len(probes))
	snapshot := make(map[string]func() ProbeReport, len(probes))
	for name, fn := range probes {
		names = append(names, name)
		snapshot[name] = fn
	}
	probesMu.RUnlock()

	slices.Sort(names)
	out := make([]ProbeReport, 0, len(names))
	for _, name := range names {
		out = append(out, runSingleProbe(name, snapshot[name]))
	}
	return out
}

func runSingleProbe(name string, fn func() ProbeReport) (rep ProbeReport) {
	defer func() {
		if r := recover(); r != nil {
			rep = ProbeReport{
				Subsystem: name,
				Available: false,
				Degraded:  true,
				Detail:    fmt.Sprintf("probe panicked: %v", r),
			}
		}
	}()
	rep = fn()
	if rep.Subsystem == "" {
		rep.Subsystem = name
	}
	return rep
}
