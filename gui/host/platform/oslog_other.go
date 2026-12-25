//go:build !darwin

package platform

// Non-macOS os_log_type_t constants (no-op stubs).
const (
	osLogTypeDefault uint8 = 0x00
	osLogTypeInfo    uint8 = 0x01
	osLogTypeDebug   uint8 = 0x02
	osLogTypeError   uint8 = 0x10
	osLogTypeFault   uint8 = 0x11
)

// osLogHandle is a cross-platform stub when running outside macOS.
type osLogHandle struct {
	subsystem string
	category  string
}

// newOSLog returns an inactive osLogHandle on non-macOS hosts.
func newOSLog(subsystem, category string) osLogHandle {
	return osLogHandle{subsystem: subsystem, category: category}
}

// Valid always returns false outside macOS.
func (h osLogHandle) Valid() bool { return false }

// Enabled always returns false outside macOS.
func (h osLogHandle) Enabled(_ uint8) bool { return false }

// Subsystem returns the configured subsystem.
func (h osLogHandle) Subsystem() string { return h.subsystem }

// Category returns the configured category.
func (h osLogHandle) Category() string { return h.category }
