//go:build !darwin

package platform

// DisableDefaultFontSmoothing is a macOS-only CoreGraphics setting (no-op on other OSes).
func DisableDefaultFontSmoothing() {}

func activateRegularApp() {}
