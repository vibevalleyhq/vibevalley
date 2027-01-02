package assets

import (
	"embed"
	"hash/fnv"
	"io/fs"
	"path"
	"slices"
	"strings"
)

//go:embed avatars/*.png
var avatarFS embed.FS

// Fixed array (not a slice) so pkg/cse mutable_globals stays 0.
var roleAvatarPool = [...]string{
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
	"avatar-slides",
}

// AvatarFS returns the embedded filesystem rooted at `assets/avatars/`
// (paths like "owner.png", "avatar-backend.png").
func AvatarFS() fs.FS {
	sub, err := fs.Sub(avatarFS, "avatars")
	if err != nil {
		return avatarFS
	}
	return sub
}

func avatarExists(stem string) bool {
	if stem == "" {
		return false
	}
	_, err := fs.Stat(AvatarFS(), stem+".png")
	return err == nil
}

func normalizeAvatarStem(raw string) string {
	clean := strings.TrimPrefix(path.Clean("/"+strings.TrimSpace(raw)), "/")
	clean = strings.TrimPrefix(clean, "avatars/")
	clean = strings.TrimPrefix(clean, "rail/")
	clean = strings.TrimSuffix(clean, ".png")
	clean = strings.TrimSuffix(clean, "-2x")
	clean = strings.TrimSuffix(clean, "-1x")
	return strings.ToLower(strings.TrimSpace(clean))
}

// ResolveAvatarStem maps an agent/user (name, role) pair to a canonical embedded
// Papertrails portrait stem in `assets/avatars/`. Pass order prioritizes explicit
// asset/preset stems, then role/character identity keywords (before runtimes so a
// role on Antigravity is not overridden to scout), then runtime keywords, and
// finally a deterministic hash over name (falling back to role) for cross-surface consistency.
func ResolveAvatarStem(name, role string) string {
	for _, candidate := range [2]string{role, name} {
		stem := normalizeAvatarStem(candidate)
		if stem == "" {
			continue
		}
		if stem == "user" || stem == "owner" {
			return "owner"
		}
		if avatarExists(stem) {
			return stem
		}
		if !strings.HasPrefix(stem, "avatar-") && avatarExists("avatar-"+stem) {
			return "avatar-" + stem
		}
	}

	combined := strings.ToLower(strings.TrimSpace(name + " " + role))
	trimmedName := strings.TrimSpace(name)
	if stem := avatarKeywordStem(trimmedName, combined); stem != "" {
		return stem
	}
	if stem := avatarRuntimeStem(combined); stem != "" {
		return stem
	}

	key := strings.ToLower(trimmedName)
	if key == "" {
		key = strings.ToLower(strings.TrimSpace(role))
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return roleAvatarPool[h.Sum32()%uint32(len(roleAvatarPool))]
}

func avatarKeywordStem(trimmedName, combined string) string {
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
		strings.Contains(combined, "测试"),
		strings.Contains(combined, "quality"),
		strings.Contains(combined, "质量"),
		strings.Contains(combined, "发版"),
		strings.Contains(combined, "周密"),
		strings.Contains(combined, "w-03"):
		return "avatar-tester"
	case strings.Contains(combined, "product"),
		strings.Contains(combined, "产品"),
		strings.Contains(combined, "招聘"),
		strings.Contains(combined, "入职"),
		strings.Contains(combined, "苏晴"),
		strings.Contains(combined, "w-04"):
		return "avatar-product"
	case strings.Contains(combined, "docs"),
		strings.Contains(combined, "文档"),
		strings.Contains(combined, "行政"),
		strings.Contains(combined, "薪酬"),
		strings.Contains(combined, "顾言"),
		strings.Contains(combined, "w-05"):
		return "avatar-docs"
	case strings.Contains(combined, "architect"),
		strings.Contains(combined, "架构"):
		return "avatar-architect"
	case strings.Contains(combined, "review"),
		strings.Contains(combined, "审查"):
		return "avatar-reviewer"
	case strings.Contains(combined, "design"),
		strings.Contains(combined, "设计"),
		strings.Contains(combined, "vivian"):
		return "avatar-designer"
	case strings.Contains(combined, "fullstack"),
		strings.Contains(combined, "全栈"):
		return "avatar-fullstack"
	case strings.Contains(combined, "slides"),
		strings.Contains(combined, "演示"),
		strings.Contains(combined, "汇报"):
		return "avatar-slides"
	case strings.Contains(combined, "scout"),
		strings.Contains(combined, "调研"):
		return "avatar-scout"
	case strings.Contains(combined, "collector"),
		strings.Contains(combined, "采集"):
		return "avatar-collector"
	case strings.Contains(combined, "pages"),
		strings.Contains(combined, "页面"):
		return "avatar-pages"
	default:
		return ""
	}
}

func avatarRuntimeStem(combined string) string {
	switch {
	case strings.Contains(combined, "claude"):
		return "avatar-architect"
	case strings.Contains(combined, "codex"):
		return "avatar-reviewer"
	case strings.Contains(combined, "opencode"):
		return "avatar-fullstack"
	case strings.Contains(combined, "dsh"),
		strings.Contains(combined, "deepseek"),
		strings.Contains(combined, "grok"),
		strings.Contains(combined, "kimi"),
		strings.Contains(combined, "antigravity"),
		strings.Contains(combined, "agy"):
		return "avatar-scout"
	default:
		return ""
	}
}

// ResolveAvatarPNG resolves (name, role) to its canonical embedded Papertrails PNG bytes.
func ResolveAvatarPNG(name, role string) []byte {
	b, err := ReadAvatar(ResolveAvatarStem(name, role))
	if err != nil || len(b) == 0 {
		return nil
	}
	return b
}

// ReadAvatar reads raw PNG bytes for an embedded Papertrails character avatar.
// Accepts names with or without ".png" and optional "avatars/" prefix
// (e.g. "owner", "owner.png", "avatar-backend").
func ReadAvatar(name string) ([]byte, error) {
	clean := strings.TrimPrefix(path.Clean("/"+strings.TrimSpace(name)), "/")
	clean = strings.TrimPrefix(clean, "avatars/")
	if clean != "" && !strings.HasSuffix(clean, ".png") {
		clean += ".png"
	}
	return fs.ReadFile(AvatarFS(), clean)
}

// ReadRailAvatar normalizes legacy rail avatar names (stripping optional "rail/",
// "-1x", and "-2x" suffixes) and returns the single crisp high-resolution embedded
// avatar PNG from `avatars/` so Retina surfaces never upscale low-res bitmaps.
func ReadRailAvatar(name string, _ bool) ([]byte, error) {
	stem := strings.TrimPrefix(path.Clean("/"+strings.TrimSpace(name)), "/")
	stem = strings.TrimPrefix(stem, "avatars/")
	stem = strings.TrimPrefix(stem, "rail/")
	stem = strings.TrimSuffix(stem, ".png")
	stem = strings.TrimSuffix(stem, "-2x")
	stem = strings.TrimSuffix(stem, "-1x")
	return ReadAvatar(stem)
}

// ListAvatars returns all embedded relative PNG paths under `assets/avatars/` in sorted order.
func ListAvatars() []string {
	var files []string
	_ = fs.WalkDir(AvatarFS(), ".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !d.IsDir() && strings.HasSuffix(p, ".png") {
			files = append(files, p)
		}
		return nil
	})
	slices.Sort(files)
	return files
}
