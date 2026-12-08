package assets

import (
	"bytes"
	"image/png"
	"testing"
)

func TestBrandChannelIconsEmbedded(t *testing.T) {
	channels := []string{"dev", "alpha", "beta", "release"}
	seenAppIcons := make(map[string]bool, len(channels))
	seenTrays := make(map[string]bool, len(channels))

	for _, ch := range channels {
		appPNG := BrandAppIconPNG(ch)
		if len(appPNG) == 0 {
			t.Fatalf("BrandAppIconPNG(%q) returned empty bytes", ch)
		}
		img, err := png.Decode(bytes.NewReader(appPNG))
		if err != nil {
			t.Fatalf("BrandAppIconPNG(%q) invalid PNG: %v", ch, err)
		}
		b := img.Bounds()
		if b.Dx() != 256 || b.Dy() != 256 {
			t.Fatalf("BrandAppIconPNG(%q) expected 256x256, got %dx%d", ch, b.Dx(), b.Dy())
		}
		if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
			t.Fatalf("BrandAppIconPNG(%q) expected transparent squircle corner (0,0) alpha=0, got %d", ch, a)
		}
		if _, _, _, a := img.At(128, 128).RGBA(); a == 0 {
			t.Fatalf("BrandAppIconPNG(%q) expected opaque center (128,128), got alpha=0", ch)
		}
		seenAppIcons[string(appPNG)] = true

		trayPNG := BrandTrayPNG(ch)
		if len(trayPNG) == 0 {
			t.Fatalf("BrandTrayPNG(%q) returned empty bytes", ch)
		}
		tcfg, err := png.DecodeConfig(bytes.NewReader(trayPNG))
		if err != nil {
			t.Fatalf("BrandTrayPNG(%q) invalid PNG: %v", ch, err)
		}
		if tcfg.Width <= 0 || tcfg.Height <= 0 {
			t.Fatalf("BrandTrayPNG(%q) invalid dimensions: %dx%d", ch, tcfg.Width, tcfg.Height)
		}
		seenTrays[string(trayPNG)] = true
	}

	if len(seenAppIcons) != 4 {
		t.Fatalf("expected 4 distinct channel app icons, got %d", len(seenAppIcons))
	}
	if len(seenTrays) != 4 {
		t.Fatalf("expected 4 distinct channel tray icons, got %d", len(seenTrays))
	}

	// Unknown/empty channel falls back cleanly to release.
	if !bytes.Equal(BrandAppIconPNG("unknown"), BrandAppIconPNG("release")) {
		t.Fatalf("expected unknown app icon to fall back to release")
	}
	if !bytes.Equal(BrandTrayPNG(""), BrandTrayPNG("release")) {
		t.Fatalf("expected empty tray icon to fall back to release")
	}
}
