//go:build ios || android

package voiceio

// NewPlatformBackend returns a mobile-safe push-to-talk audio backend on iOS and Android
// without dlopening desktop CoreAudio/ALSA/WASAPI shared libraries.
func NewPlatformBackend() Backend {
	b := NewLoopbackBackend()
	b.SetAECMode(AECModePTTFallback)
	return b
}
