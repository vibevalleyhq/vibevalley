//go:build ios || android

package voiceio

func newPlatformBackend() Backend {
	b := NewLoopbackBackend()
	b.SetAECMode(AECModePTTFallback)
	return b
}
