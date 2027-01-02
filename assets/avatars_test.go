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

func TestResolveAvatarStemAndEngineStem(t *testing.T) {
	avatarCases := []struct {
		name string
		role string
		want string
	}{
		{name: "全栈工程师", role: "fullstack antigravity", want: "avatar-fullstack"},
		{name: "后端工程师", role: "backend antigravity", want: "avatar-backend"},
		{name: "系统架构师", role: "architect antigravity", want: "avatar-architect"},
		{name: "演示汇报师", role: "slides antigravity", want: "avatar-slides"},
		{name: "技术调研员", role: "scout antigravity", want: "avatar-scout"},
		{name: "Vivian", role: "vivian", want: "avatar-designer"},
		{name: "Custom", role: "species-fox", want: "species-fox"},
		{name: "Auntie", role: "manager-auntie", want: "manager-auntie"},
		{name: "Deck", role: "slides", want: "avatar-slides"},
		{name: "Self", role: "user", want: "owner"},
		{name: "全栈工程师", role: "antigravity", want: "avatar-fullstack"},
	}
	for _, tc := range avatarCases {
		if got := ResolveAvatarStem(tc.name, tc.role); got != tc.want {
			t.Fatalf("ResolveAvatarStem(%q, %q) = %q, want %q", tc.name, tc.role, got, tc.want)
		}
	}

	// Custom bot hashes deterministically on name across surfaces with different generic roles.
	piFromBot := ResolveAvatarStem("pi", "bot")
	piFromRuntime := ResolveAvatarStem("pi", "pi")
	if piFromBot == "" || piFromBot != piFromRuntime {
		t.Fatalf("expected cross-surface stable avatar for custom bot 'pi', got %q vs %q", piFromBot, piFromRuntime)
	}

	engineCases := []struct {
		runtime string
		want    string
	}{
		{runtime: "antigravity", want: "antigravity"},
		{runtime: "agy", want: "antigravity"},
		{runtime: "claude", want: "claude"},
		{runtime: "codex", want: "codex"},
		{runtime: "vivian", want: "vivian"},
		{runtime: "unknown-runtime-xyz", want: ""},
	}
	for _, tc := range engineCases {
		if got := ResolveEngineStem(tc.runtime); got != tc.want {
			t.Fatalf("ResolveEngineStem(%q) = %q, want %q", tc.runtime, got, tc.want)
		}
	}
}
