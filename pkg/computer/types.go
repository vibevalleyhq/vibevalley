// Package computer implements a pure-Go (CGO_ENABLED=0) desktop observation and
// control engine backed by purego system bindings on macOS, [0..1000] normalized
// display coordinates, and four mandatory hardware/OS safety guards:
// TCC permission preflight, frontmost App Scope Jail, SecureInput password fuse,
// and an atomic KillSwitch.
package computer

import (
	"errors"
	"fmt"
	"image"
	"math"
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

// ResolveToLogical maps a [0..1000, 0..1000] normalized coordinate onto OS logical
// display points, accounting for multi-monitor origin offsets and Retina scaling.
func (c NormalizedCoord) ResolveToLogical(displays []DisplayInfo) (DisplayInfo, float64, float64, error) {
	if math.IsNaN(c.X) || math.IsNaN(c.Y) || c.X < 0 || c.X > 1000 || c.Y < 0 || c.Y > 1000 {
		return DisplayInfo{}, 0, 0, fmt.Errorf("%w: (%.2f, %.2f)", ErrCoordOutOfRange, c.X, c.Y)
	}
	if len(displays) == 0 {
		return DisplayInfo{}, 0, 0, ErrDisplayNotFound
	}
	var target *DisplayInfo
	for i := range displays {
		if c.DisplayID != 0 {
			if displays[i].ID == c.DisplayID {
				target = &displays[i]
				break
			}
		} else if displays[i].Primary {
			target = &displays[i]
			break
		}
	}
	if target == nil && c.DisplayID == 0 {
		target = &displays[0]
	}
	if target == nil {
		return DisplayInfo{}, 0, 0, fmt.Errorf("%w: displayId=%d", ErrDisplayNotFound, c.DisplayID)
	}
	if target.Width <= 0 || target.Height <= 0 {
		return DisplayInfo{}, 0, 0, fmt.Errorf("%w: invalid display dimensions", ErrDisplayNotFound)
	}

	lx := target.OriginX + (c.X/1000.0)*target.Width
	ly := target.OriginY + (c.Y/1000.0)*target.Height
	// Clamp strictly inside [Origin, Origin+Size-1] so 1000 hits the bottom-right pixel cleanly.
	if lx >= target.OriginX+target.Width {
		lx = target.OriginX + target.Width - 1
	}
	if ly >= target.OriginY+target.Height {
		ly = target.OriginY + target.Height - 1
	}
	return *target, lx, ly, nil
}

// AXControl describes one interactive or semantic desktop UI element with pre-computed
// [0..1000] normalized center coordinates ready for computer_click.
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

// Driver abstracts low-level OS screen capture, window inspection, and input injection
// so production uses zero-CGo purego bindings while unit tests never touch the host mouse/keyboard.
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

// PhysicalInputDetector may be implemented by a Driver to detect recent physical human HID
// mouse movement or hardware Escape key press (excluding synthetic events).
type PhysicalInputDetector interface {
	RecentPhysicalInput(windowSeconds float64) (bool, string)
}

// AppFocuser may be implemented by a Driver to bring a running desktop application to the foreground.
type AppFocuser interface {
	FocusApp(query string) (string, error)
}
