package assets

import (
	"bytes"
	"image/png"
	"slices"
	"strings"
	"testing"
)

func TestAvatarsEmbedded(t *testing.T) {
	list := ListAvatars()
	if len(list) < 25 {
		t.Fatalf("expected >=25 embedded single-set avatar PNGs, got %d", len(list))
	}

	var totalBytes int
	for _, name := range list {
		if strings.HasPrefix(name, "rail/") || strings.HasSuffix(name, "-1x.png") || strings.HasSuffix(name, "-2x.png") {
			t.Fatalf("duplicate rail avatar should not be embedded: %q", name)
		}
		raw, err := ReadAvatar(name)
		if err != nil {
			t.Fatalf("ReadAvatar(%q): %v", name, err)
		}
		totalBytes += len(raw)
		cfg, err := png.DecodeConfig(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("invalid PNG %q: %v", name, err)
		}
		if cfg.Width < 128 || cfg.Height < 128 {
			t.Fatalf("expected Retina-crisp avatar (>=128px) for %q, got %dx%d", name, cfg.Width, cfg.Height)
		}
	}
	if totalBytes > 600*1024 {
		t.Fatalf("expected compressed single-set embedded avatars <= 600 KB, got %d bytes", totalBytes)
	}

	required := []string{
		"owner.png",
		"avatar-architect.png",
		"avatar-backend.png",
		"avatar-collector.png",
		"avatar-designer.png",
		"avatar-docs.png",
		"avatar-frontend.png",
		"avatar-fullstack.png",
		"avatar-orchestrator.png",
		"avatar-pages.png",
		"avatar-product.png",
		"avatar-reviewer.png",
		"avatar-scout.png",
		"avatar-tester.png",
		"manager-default.png",
	}
	for _, name := range required {
		if !slices.Contains(list, name) {
			t.Fatalf("ListAvatars missing %q", name)
		}
	}

	// Extensionless and legacy rail helper lookups should all resolve to the single high-res set.
	if b, err := ReadAvatar("owner"); err != nil || len(b) == 0 {
		t.Fatalf("ReadAvatar extensionless failed: len=%d err=%v", len(b), err)
	}
	if b, err := ReadRailAvatar("avatar-backend", true); err != nil || len(b) == 0 {
		t.Fatalf("ReadRailAvatar 2x failed: len=%d err=%v", len(b), err)
	}
	if b, err := ReadRailAvatar("rail/owner-1x.png", false); err != nil || len(b) == 0 {
		t.Fatalf("ReadRailAvatar legacy rail path failed: len=%d err=%v", len(b), err)
	}
}
