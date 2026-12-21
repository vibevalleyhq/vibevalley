package desktop

import (
	"bytes"
	"image/png"
	"testing"
)

func TestResolveEmbeddedAvatarPNG_RetinaCrisp(t *testing.T) {
	cases := []struct {
		name string
		role string
	}{
		{name: "owner", role: "owner"},
		{name: "你", role: "farmer"},
		{name: "主助手", role: "orchestrator"},
		{name: "沈括", role: "backend"},
		{name: "林徽", role: "frontend"},
		{name: "周密", role: "tester"},
		{name: "苏晴", role: "product"},
		{name: "顾言", role: "docs"},
		{name: "Claude", role: "architect"},
		{name: "Codex", role: "reviewer"},
		{name: "Vivian", role: "designer"},
		{name: "OpenCode", role: "fullstack"},
		{name: "Grok", role: "scout"},
		{name: "manager-auntie", role: ""},
		{name: "rail/owner-2x.png", role: ""},
		{name: "unknown-teammate", role: "mystery-role"},
	}

	for _, tc := range cases {
		raw := ResolveEmbeddedAvatarPNG(tc.name, tc.role)
		if len(raw) == 0 {
			t.Fatalf("ResolveEmbeddedAvatarPNG(%q, %q) returned empty bytes", tc.name, tc.role)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("ResolveEmbeddedAvatarPNG(%q, %q) returned invalid PNG: %v", tc.name, tc.role, err)
		}
		if cfg.Width < 104 || cfg.Height < 104 {
			t.Fatalf("ResolveEmbeddedAvatarPNG(%q, %q) = %dx%d, want >=104x104 for crisp 52 DIP @2x Retina", tc.name, tc.role, cfg.Width, cfg.Height)
		}
	}
}
