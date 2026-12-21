//go:build !darwin

package platform

// Non-macOS os_log_type_t constants (no-op stubs).
const (
	OsLogTypeDefault uint8 = 0x00
	OsLogTypeInfo    uint8 = 0x01
	OsLogTypeDebug   uint8 = 0x02
	OsLogTypeError   uint8 = 0x10
	OsLogTypeFault   uint8 = 0x11
)

// OSLogHandle is a cross-platform stub when running outside macOS.
type OSLogHandle struct {
	subsystem string
	category  string
}

// NewOSLog returns an inactive OSLogHandle on non-macOS hosts.
func NewOSLog(subsystem, category string) OSLogHandle {
	return OSLogHandle{subsystem: subsystem, category: category}
}

// Valid always returns false outside macOS.
func (h OSLogHandle) Valid() bool { return false }

// Enabled always returns false outside macOS.
func (h OSLogHandle) Enabled(_ uint8) bool { return false }

// Subsystem returns the configured subsystem.
func (h OSLogHandle) Subsystem() string { return h.subsystem }

// Category returns the configured category.
func (h OSLogHandle) Category() string { return h.category }
