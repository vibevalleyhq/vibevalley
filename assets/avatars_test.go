package assets

import (
	"bytes"
	"image/png"
	"slices"
	"testing"
)

func TestAvatarsEmbedded(t *testing.T) {
	list := ListAvatars()
	if len(list) < 80 {
		t.Fatalf("expected >=80 embedded avatar PNGs (base + rail 1x/2x), got %d", len(list))
	}

	required := []string{
		"owner.png",
		"avatar-architect.png",
		"avatar-backend.png",
		"avatar-designer.png",
		"avatar-docs.png",
		"avatar-frontend.png",
		"avatar-fullstack.png",
		"avatar-orchestrator.png",
		"avatar-product.png",
		"avatar-reviewer.png",
		"avatar-scout.png",
		"avatar-tester.png",
		"manager-default.png",
		"rail/owner-1x.png",
		"rail/owner-2x.png",
		"rail/avatar-backend-2x.png",
	}
	for _, name := range required {
		if !slices.Contains(list, name) {
			t.Fatalf("ListAvatars missing %q", name)
		}
		raw, err := ReadAvatar(name)
		if err != nil {
			t.Fatalf("ReadAvatar(%q): %v", name, err)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("invalid PNG %q: %v", name, err)
		}
		if cfg.Width <= 0 || cfg.Height <= 0 {
			t.Fatalf("unexpected PNG dimensions for %q: %dx%d", name, cfg.Width, cfg.Height)
		}
	}

	// Extensionless and rail helper lookups.
	if b, err := ReadAvatar("owner"); err != nil || len(b) == 0 {
		t.Fatalf("ReadAvatar extensionless failed: len=%d err=%v", len(b), err)
	}
	if b, err := ReadRailAvatar("avatar-backend", true); err != nil || len(b) == 0 {
		t.Fatalf("ReadRailAvatar 2x failed: len=%d err=%v", len(b), err)
	}
	if b, err := ReadRailAvatar("owner.png", false); err != nil || len(b) == 0 {
		t.Fatalf("ReadRailAvatar 1x failed: len=%d err=%v", len(b), err)
	}
}
