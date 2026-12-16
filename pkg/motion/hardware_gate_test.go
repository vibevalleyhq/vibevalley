package motion

import (
	"os"
	"testing"
)

func requireMotionHardwareTest(t *testing.T) {
	t.Helper()
	if os.Getenv("VV_TEST_MOTION_HARDWARE") != "1" {
		t.Skip("skipping Metal/AVFoundation motion hardware test; set VV_TEST_MOTION_HARDWARE=1 to run")
	}
}
