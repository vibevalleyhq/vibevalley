//go:build !darwin && !windows && !linux && !ios && !android

package voiceio

// NewPlatformBackend returns a graceful PTT-fallback backend on unsupported platforms.
func NewPlatformBackend() Backend {
	b := NewLoopbackBackend()
	b.SetAECMode(AECModePTTFallback)
	return b
}
