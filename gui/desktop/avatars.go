package desktop

import (
	"hash/fnv"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/gui/design"
)

var registerAvatarsOnce sync.Once

var embeddedRoleAvatarPool = []string{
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

func init() {
	RegisterEmbeddedAvatars()
}

// RegisterEmbeddedAvatars binds VibeValley's embedded hand-drawn Papertrails character
// portraits (assets/avatars/*.png) and engine logos (assets/engines/*.png) once per process.
func RegisterEmbeddedAvatars() {
	registerAvatarsOnce.Do(func() {
		design.SetAvatarResolver(ResolveEmbeddedAvatarPNG)
		design.SetEngineLogoResolver(assets.EngineLogoPNG)
		design.SetProviderLogoResolver(assets.ProviderIconPNG)
	})
}

// ResolveEmbeddedAvatarPNG maps a user/agent (name, role) pair to its embedded Papertrails
// portrait PNG bytes (high-res single-set assets/avatars/*.png so Retina surfaces never upscale).
func ResolveEmbeddedAvatarPNG(name, role string) []byte {
	// 1. Direct stem match if caller passed an explicit avatar id (e.g. "avatar-backend", "manager-auntie").
	for _, candidate := range []string{role, name} {
		stem := strings.TrimSpace(candidate)
		if stem == "" {
			continue
		}
		if b, err := assets.ReadAvatar(stem); err == nil && len(b) > 0 {
			return b
		}
		if b, err := assets.ReadRailAvatar(stem, true); err == nil && len(b) > 0 {
			return b
		}
	}

	// 2. Semantic role / canonical VibeValley cast lookup.
	stem := avatarStemFor(name, role)
	if b, err := assets.ReadAvatar(stem); err == nil && len(b) > 0 {
		return b
	}
	return nil
}

func avatarStemFor(name, role string) string {
	combined := strings.ToLower(strings.TrimSpace(name + " " + role))
	trimmedName := strings.TrimSpace(name)

	switch {
	case trimmedName == "你",
		strings.Contains(combined, "owner"),
		strings.Contains(combined, "总览"),
		strings.Contains(combined, "farmer"):
		return "owner"
	case strings.Contains(combined, "orchestrator"),
		strings.Contains(combined, "主助手"),
		strings.Contains(combined, "全能助手"),
		strings.Contains(combined, "assistant"),
		strings.Contains(combined, "o-01"):
		return "avatar-orchestrator"
	case strings.Contains(combined, "backend"),
		strings.Contains(combined, "后端"),
		strings.Contains(combined, "沈括"),
		strings.Contains(combined, "w-01"):
		return "avatar-backend"
	case strings.Contains(combined, "frontend"),
		strings.Contains(combined, "前端"),
		strings.Contains(combined, "林徽"),
		strings.Contains(combined, "w-02"):
		return "avatar-frontend"
	case strings.Contains(combined, "tester"),
		strings.Contains(combined, "quality"),
		strings.Contains(combined, "质量"),
		strings.Contains(combined, "发版"),
		strings.Contains(combined, "周密"),
		strings.Contains(combined, "w-03"):
		return "avatar-tester"
	case strings.Contains(combined, "product"),
		strings.Contains(combined, "招聘"),
		strings.Contains(combined, "入职"),
		strings.Contains(combined, "苏晴"),
		strings.Contains(combined, "w-04"):
		return "avatar-product"
	case strings.Contains(combined, "docs"),
		strings.Contains(combined, "行政"),
		strings.Contains(combined, "薪酬"),
		strings.Contains(combined, "顾言"),
		strings.Contains(combined, "w-05"):
		return "avatar-docs"
	case strings.Contains(combined, "architect"),
		strings.Contains(combined, "架构"),
		strings.Contains(combined, "claude"):
		return "avatar-architect"
	case strings.Contains(combined, "review"),
		strings.Contains(combined, "审查"),
		strings.Contains(combined, "codex"):
		return "avatar-reviewer"
	case strings.Contains(combined, "design"),
		strings.Contains(combined, "设计"),
		strings.Contains(combined, "vivian"):
		return "avatar-designer"
	case strings.Contains(combined, "fullstack"),
		strings.Contains(combined, "opencode"):
		return "avatar-fullstack"
	case strings.Contains(combined, "scout"),
		strings.Contains(combined, "dsh"),
		strings.Contains(combined, "deepseek"),
		strings.Contains(combined, "grok"),
		strings.Contains(combined, "kimi"),
		strings.Contains(combined, "antigravity"):
		return "avatar-scout"
	}

	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.ToLower(strings.TrimSpace(name))))
	_, _ = h.Write([]byte("|"))
	_, _ = h.Write([]byte(strings.ToLower(strings.TrimSpace(role))))
	return embeddedRoleAvatarPool[h.Sum32()%uint32(len(embeddedRoleAvatarPool))]
}
