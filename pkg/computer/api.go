package computer

import (
	"context"
	"errors"
	"image"
	"sync"
	"sync/atomic"
	"time"
)

var (
	// ErrUnsupportedPlatform is returned when native desktop automation is unavailable on GOOS.
	ErrUnsupportedPlatform = errors.New("computer: native desktop control is not supported on this platform")
	// ErrKillSwitchTripped is returned when any action is attempted while KillSwitch is tripped.
	ErrKillSwitchTripped = errors.New("computer: kill switch is tripped; reset required before resuming desktop actions")
	// ErrMissingPermissions is returned when OS Screen Recording or Accessibility permission is missing.
	ErrMissingPermissions = errors.New("computer: missing OS Accessibility or Screen Recording permission")
	// ErrAppOutOfScope is returned when the frontmost application is outside Policy.AllowedApps.
	ErrAppOutOfScope = errors.New("computer: frontmost application is outside AllowedApps scope")
	// ErrSecureInputActive is returned when OS secure password input mode is active during keyboard actions.
	ErrSecureInputActive = errors.New("computer: OS secure password input is active; keyboard injection refused")
	// ErrUserInputYield is returned when physical user mouse movement or Escape key intervention is detected.
	ErrUserInputYield = errors.New("computer: physical user mouse/keyboard intervention detected; yielding control")
	// ErrApplicationNotFound is returned when FocusApplication cannot find a matching running app.
	ErrApplicationNotFound = errors.New("computer: running application not found")
	// ErrCoordOutOfRange is returned when normalized coordinates fall outside [0..1000].
	ErrCoordOutOfRange = errors.New("computer: normalized coordinates must be within [0, 1000]")
	// ErrDisplayNotFound is returned when a requested displayId is not active.
	ErrDisplayNotFound = errors.New("computer: target display not found")
)

// PermissionsStatus reports OS-level desktop automation permissions.
type PermissionsStatus struct {
	Platform        string `json:"platform"`
	ScreenRecording bool   `json:"screenRecording"`
	Accessibility   bool   `json:"accessibility"`
	FrontmostApp    string `json:"frontmostApp,omitempty"`
	SecureInput     bool   `json:"secureInput"`
}

// DisplayInfo describes one active monitor in OS logical point coordinates plus Retina scale factor.
type DisplayInfo struct {
	ID          uint32  `json:"id"`
	Primary     bool    `json:"primary"`
	OriginX     float64 `json:"originX"`
	OriginY     float64 `json:"originY"`
	Width       float64 `json:"width"`
	Height      float64 `json:"height"`
	ScaleFactor float64 `json:"scaleFactor"`
}

// WindowInfo describes one visible desktop application window.
type WindowInfo struct {
	WindowID  uint32  `json:"windowId"`
	OwnerName string  `json:"ownerName"`
	Title     string  `json:"title,omitempty"`
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	Width     float64 `json:"width"`
	Height    float64 `json:"height"`
}

// NormalizedCoord represents a resolution-independent [0..1000, 0..1000] point on DisplayID (0 = primary).
type NormalizedCoord struct {
	DisplayID uint32  `json:"displayId,omitempty"`
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
}

// AXControl describes one interactive or semantic desktop UI element with normalized coordinates.
type AXControl struct {
	Ref       string  `json:"ref,omitempty"`
	Role      string  `json:"role"`
	Title     string  `json:"title,omitempty"`
	Value     string  `json:"value,omitempty"`
	DisplayID uint32  `json:"displayId,omitempty"`
	NormX     float64 `json:"normX,omitempty"`
	NormY     float64 `json:"normY,omitempty"`
	HasBounds bool    `json:"hasBounds,omitempty"`
	Depth     int     `json:"depth"`
}

// AXSnapshot holds a distilled accessibility control tree of the frontmost desktop application.
type AXSnapshot struct {
	App          string      `json:"app"`
	Text         string      `json:"text"`
	Controls     []AXControl `json:"controls,omitempty"`
	ControlCount int         `json:"controlCount"`
}

// ScreenshotResult summarizes a captured and downscaled display screenshot.
type ScreenshotResult struct {
	DisplayID   uint32  `json:"displayId"`
	Format      string  `json:"format"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	ScaleFactor float64 `json:"scaleFactor"`
	ByteLength  int     `json:"byteLength"`
	SavedPath   string  `json:"savedPath,omitempty"`
	Base64      string  `json:"base64,omitempty"`
}

// Driver abstracts low-level OS screen capture, window inspection, and input injection.
type Driver interface {
	Permissions() PermissionsStatus
	Displays() ([]DisplayInfo, error)
	Windows() ([]WindowInfo, error)
	AXSnapshot(maxNodes int) (AXSnapshot, error)
	FrontmostApp() (string, error)
	IsSecureInput() bool
	CaptureDisplay(displayID uint32) (image.Image, DisplayInfo, error)
	MouseClick(lx, ly float64, button string, clicks int) error
	MouseMove(lx, ly float64) error
	MouseScroll(lx, ly float64, deltaX, deltaY int32) error
	TypeText(text string) error
	KeyTap(key string, modifiers []string) error
}

// PhysicalInputDetector may be implemented by a Driver to detect recent physical human HID input.
type PhysicalInputDetector interface {
	RecentPhysicalInput(windowSeconds float64) (bool, string)
}

// AppFocuser may be implemented by a Driver to bring a running desktop application to the foreground.
type AppFocuser interface {
	FocusApp(query string) (string, error)
}

// TakeoverObserver receives notifications when active desktop takeover starts, updates, or trips.
type TakeoverObserver func(active bool, summary string)

// KillSwitch is an atomic emergency stop latch for all mutating desktop actions.
type KillSwitch struct {
	tripped atomic.Bool
	mu      sync.Mutex
	reason  string
}

// Policy defines mandatory safety boundaries evaluated before every desktop action.
type Policy struct {
	AllowedApps          []string
	RequirePermissions   bool
	MaxScreenshotEdge    int
	BeforeActionGate     func(ctx context.Context, action string) error
	YieldOnPhysicalInput bool
	PhysicalYieldWindow  time.Duration
	OnPhysicalYield      func(reason string)
	OnTakeover           TakeoverObserver
}

// Options configures a desktop Computer Use Engine.
type Options struct {
	Driver Driver
	Policy Policy
}

// Engine coordinates desktop observation and input actions behind four mandatory safety gates.
type Engine struct {
	driver Driver
	kill   KillSwitch

	mu     sync.RWMutex
	policy Policy
}

// NewNativeDriver returns the platform desktop Driver (purego on macOS, unsupported fallback elsewhere).
func NewNativeDriver() Driver {
	return newNativeDriver()
}

// NewEngine creates a Computer Use Engine using opts.Driver (defaults to NewNativeDriver()).
func NewEngine(opts Options) *Engine {
	return newEngine(opts)
}

// FormatAXSnapshot renders controls into a compact indentation-structured text block.
func FormatAXSnapshot(app string, controls []AXControl) AXSnapshot {
	return formatAXSnapshot(app, controls)
}
