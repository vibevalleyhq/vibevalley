//go:build !darwin || ios

package computer

import (
	"image"
	"runtime"
)

type unsupportedDriver struct{}

// NewNativeDriver returns an explicit fallback Driver on non-macOS builds.
func NewNativeDriver() Driver {
	return unsupportedDriver{}
}

func (unsupportedDriver) Permissions() PermissionsStatus {
	return PermissionsStatus{Platform: runtime.GOOS}
}
func (unsupportedDriver) Displays() ([]DisplayInfo, error) { return nil, ErrUnsupportedPlatform }
func (unsupportedDriver) Windows() ([]WindowInfo, error)   { return nil, ErrUnsupportedPlatform }
func (unsupportedDriver) AXSnapshot(int) (AXSnapshot, error) {
	return AXSnapshot{}, ErrUnsupportedPlatform
}
func (unsupportedDriver) FrontmostApp() (string, error)    { return "", ErrUnsupportedPlatform }
func (unsupportedDriver) IsSecureInput() bool              { return false }
func (unsupportedDriver) CaptureDisplay(uint32) (image.Image, DisplayInfo, error) {
	return nil, DisplayInfo{}, ErrUnsupportedPlatform
}
func (unsupportedDriver) MouseClick(float64, float64, string, int) error {
	return ErrUnsupportedPlatform
}
func (unsupportedDriver) MouseMove(float64, float64) error               { return ErrUnsupportedPlatform }
func (unsupportedDriver) MouseScroll(float64, float64, int32, int32) error { return ErrUnsupportedPlatform }
func (unsupportedDriver) TypeText(string) error                          { return ErrUnsupportedPlatform }
func (unsupportedDriver) KeyTap(string, []string) error                  { return ErrUnsupportedPlatform }
