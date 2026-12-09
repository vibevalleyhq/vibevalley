//go:build darwin

package platform

import (
	"sync"

	"github.com/ebitengine/purego"
)

// macOS os_log_type_t constants matching <os/log.h>.
const (
	OsLogTypeDefault uint8 = 0x00
	OsLogTypeInfo    uint8 = 0x01
	OsLogTypeDebug   uint8 = 0x02
	OsLogTypeError   uint8 = 0x10
	OsLogTypeFault   uint8 = 0x11
)

var (
	osLogInitOnce sync.Once
	osLogCreateFn func(subsystem, category string) uintptr
	osLogEnableFn func(log uintptr, logType uint8) bool
	osLogReady    bool
)

func initOSLog() {
	osLogInitOnce.Do(func() {
		lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&osLogCreateFn, lib, "os_log_create")
		purego.RegisterLibFunc(&osLogEnableFn, lib, "os_log_type_enabled")
		osLogReady = osLogCreateFn != nil && osLogEnableFn != nil
	})
}

// OSLogHandle wraps an immortal macOS `os_log_t` handle acquired via purego (zero CGO).
type OSLogHandle struct {
	handle    uintptr
	subsystem string
	category  string
}

// NewOSLog creates a macOS unified logging handle for subsystem/category via os_log_create.
func NewOSLog(subsystem, category string) OSLogHandle {
	initOSLog()
	if !osLogReady {
		return OSLogHandle{subsystem: subsystem, category: category}
	}
	h := osLogCreateFn(subsystem, category)
	return OSLogHandle{handle: h, subsystem: subsystem, category: category}
}

// Valid reports whether the underlying os_log_t handle was created successfully.
func (h OSLogHandle) Valid() bool {
	return h.handle != 0
}

// Enabled reports whether os_log_type_enabled is active for the given logType.
func (h OSLogHandle) Enabled(logType uint8) bool {
	if h.handle == 0 || osLogEnableFn == nil {
		return false
	}
	return osLogEnableFn(h.handle, logType)
}

// Subsystem returns the unified logging subsystem name.
func (h OSLogHandle) Subsystem() string { return h.subsystem }

// Category returns the unified logging category name.
func (h OSLogHandle) Category() string { return h.category }
