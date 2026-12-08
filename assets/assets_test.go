package assets_test

import (
	"bytes"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"vibevalley.dev/vibevalley/assets"
)

func TestProviderIconPNG(t *testing.T) {
	list := assets.ListProviderIcons()
	if len(list) < 14 {
		t.Fatalf("expected >=14 embedded provider icons, got %d (%v)", len(list), list)
	}

	providerIDs := []string{
		"openai",
		"anthropic",
		"deepseek",
		"gemini",
		"xai",
		"grok",
		"zhipu",
		"moonshot",
		"kimi",
		"minimax",
		"qwen",
		"volcengine",
		"doubao",
		"openrouter",
		"siliconflow",
		"moss",
		"custom",
		"ollama",
	}
	for _, id := range providerIDs {
		raw, ok := assets.ProviderIconPNG(id)
		if !ok || len(raw) == 0 {
			t.Fatalf("ProviderIconPNG(%q) returned ok=%v len=%d, want valid PNG", id, ok, len(raw))
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("ProviderIconPNG(%q) invalid PNG: %v", id, err)
		}
		if cfg.Width <= 0 || cfg.Height <= 0 {
			t.Fatalf("ProviderIconPNG(%q) unexpected dimensions %dx%d", id, cfg.Width, cfg.Height)
		}
	}

	for _, invalid := range []string{"", "   ", "unknown-provider-xyz"} {
		if raw, ok := assets.ProviderIconPNG(invalid); ok || len(raw) != 0 {
			t.Fatalf("ProviderIconPNG(%q) = (len=%d, ok=%v), want (nil, false)", invalid, len(raw), ok)
		}
	}
}

func TestSitePostcardSize(t *testing.T) {
	postcardPath := filepath.Join("site", "postcard.png")
	info, err := os.Stat(postcardPath)
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("assets/site/postcard.png not present")
	}
	if err != nil {
		t.Fatalf("stat %s: %v", postcardPath, err)
	}
	const maxBytes = 500 * 1024
	if info.Size() >= maxBytes {
		t.Fatalf("assets/site/postcard.png is %d bytes, want < %d bytes", info.Size(), maxBytes)
	}
	raw, err := os.ReadFile(postcardPath)
	if err != nil {
		t.Fatalf("read %s: %v", postcardPath, err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("assets/site/postcard.png is not a valid PNG: %v", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		t.Fatalf("assets/site/postcard.png unexpected dimensions: %dx%d", cfg.Width, cfg.Height)
	}
}

func TestShellAvatarStemsEmbedded(t *testing.T) {
	// Every avatar stem referenced by internal/desktop/shell/avatars.go must resolve cleanly.
	shellStems := []string{
		"owner",
		"avatar-orchestrator",
		"avatar-backend",
		"avatar-frontend",
		"avatar-architect",
		"avatar-reviewer",
		"avatar-tester",
		"avatar-designer",
		"avatar-docs",
		"avatar-fullstack",
		"avatar-product",
		"avatar-scout",
		"avatar-collector",
		"avatar-pages",
	}
	for _, stem := range shellStems {
		raw, err := assets.ReadAvatar(stem)
		if err != nil || len(raw) == 0 {
			t.Fatalf("ReadAvatar(%q) failed: len=%d err=%v", stem, len(raw), err)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("ReadAvatar(%q) invalid PNG: %v", stem, err)
		}
		if cfg.Width < 104 || cfg.Height < 104 {
			t.Fatalf("ReadAvatar(%q) dimensions %dx%d too small for 52 DIP @2x Retina (>=104px)", stem, cfg.Width, cfg.Height)
		}
	}
}
