//go:build darwin

package platform

import (
	"sync"

	"vibevalley.dev/vibevalley/pkg/nativeabi"
)

// macOS os_log_type_t constants matching <os/log.h>.
const (
	osLogTypeDefault uint8 = 0x00
	osLogTypeInfo    uint8 = 0x01
	osLogTypeDebug   uint8 = 0x02
	osLogTypeError   uint8 = 0x10
	osLogTypeFault   uint8 = 0x11
)

var (
	osLogInitOnce sync.Once
	osLogLib      *nativeabi.Library
	osLogCreateFn func(subsystem, category string) uintptr
	osLogEnableFn func(log uintptr, logType uint8) bool
	osLogReady    bool
)

func init() {
	nativeabi.RegisterProbe("host.platform", func() nativeabi.ProbeReport {
		initFoundationABI()
		initProcRusage()
		initOSLog()
		return nativeabi.Summarize("host.platform", foundationLib, procRusageLib, osLogLib)
	})
}

func initOSLog() {
	osLogInitOnce.Do(func() {
		lib, err := nativeabi.Open("/usr/lib/libSystem.B.dylib")
		if err != nil {
			return
		}
		lib.Bind(&osLogCreateFn, "os_log_create")
		lib.Bind(&osLogEnableFn, "os_log_type_enabled")
		osLogLib = lib
		osLogReady = lib.OK() && osLogCreateFn != nil && osLogEnableFn != nil
	})
}

// OSLogHandle wraps an immortal macOS `os_log_t` handle acquired via purego (zero CGO).
type osLogHandle struct {
	handle    uintptr
	subsystem string
	category  string
}

// NewOSLog creates a macOS unified logging handle for subsystem/category via os_log_create.
func newOSLog(subsystem, category string) osLogHandle {
	initOSLog()
	if !osLogReady {
		return osLogHandle{subsystem: subsystem, category: category}
	}
	h := osLogCreateFn(subsystem, category)
	return osLogHandle{handle: h, subsystem: subsystem, category: category}
}

// Valid reports whether the underlying os_log_t handle was created successfully.
func (h osLogHandle) Valid() bool {
	return h.handle != 0
}

// Enabled reports whether os_log_type_enabled is active for the given logType.
func (h osLogHandle) Enabled(logType uint8) bool {
	if h.handle == 0 || osLogEnableFn == nil {
		return false
	}
	return osLogEnableFn(h.handle, logType)
}

// Subsystem returns the unified logging subsystem name.
func (h osLogHandle) Subsystem() string { return h.subsystem }

// Category returns the unified logging category name.
func (h osLogHandle) Category() string { return h.category }
