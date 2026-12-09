//go:build darwin && !ios

package voiceio

import "testing"

func TestDarwinAudioToolboxLoadsWithoutCGo(t *testing.T) {
	if err := LoadAudioToolbox(); err != nil {
		t.Fatalf("LoadAudioToolbox failed: %v", err)
	}
	b := NewPlatformBackend()
	defer func() { _ = b.Close() }()
	if b.AECMode() != AECModeHardware {
		t.Fatalf("darwin AECMode = %v, want hardware", b.AECMode())
	}
}
