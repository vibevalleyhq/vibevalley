package platform

import (
	"testing"

	"vibevalley.dev/vibevalley/assets"
)

func TestChannelWindowTitleAndBrandMenu(t *testing.T) {
	cases := []struct {
		channel string
		want    string
	}{
		{"dev", "VibeValley (dev)"},
		{"alpha", "VibeValley (alpha)"},
		{"beta", "VibeValley (beta)"},
		{"release", "VibeValley"},
		{"", "VibeValley"},
	}
	for _, tc := range cases {
		if got := ChannelWindowTitle(tc.channel); got != tc.want {
			t.Fatalf("ChannelWindowTitle(%q) = %q, want %q", tc.channel, got, tc.want)
		}
		if len(assets.BrandAppIconPNG(tc.channel)) == 0 {
			t.Fatalf("empty app icon for channel %q", tc.channel)
		}
		if len(assets.BrandTrayPNG(tc.channel)) == 0 {
			t.Fatalf("empty tray icon for channel %q", tc.channel)
		}
	}

	// Ensure DisableDefaultFontSmoothing is safe and idempotent in headless unit tests.
	DisableDefaultFontSmoothing()
	DisableDefaultFontSmoothing()

	if m := BuildTrayMenu("dev", nil, nil, nil); m == nil {
		t.Fatalf("BuildTrayMenu returned nil")
	}
}
