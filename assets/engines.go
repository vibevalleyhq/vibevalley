package assets

import (
	"embed"
	"io/fs"
	"path"
	"slices"
	"strings"
)

//go:embed engines/*.png
var engineFS embed.FS

// EngineFS returns the embedded filesystem rooted at `assets/engines/`
// (paths like "claude.png", "codex.png", "antigravity.png", "opencode.png").
func EngineFS() fs.FS {
	sub, err := fs.Sub(engineFS, "engines")
	if err != nil {
		return engineFS
	}
	return sub
}

// ResolveEngineStem normalizes a runtime/engine identifier and returns the verified
// embedded stem under `assets/engines/` (without ".png"), or "" if none exists.
func ResolveEngineStem(runtime string) string {
	id := strings.ToLower(strings.TrimSpace(runtime))
	id = strings.TrimPrefix(path.Clean("/"+id), "/")
	id = strings.TrimPrefix(id, "engines/")
	id = strings.TrimSuffix(id, ".png")
	if id == "" {
		return ""
	}

	stem := normalizeEngineStem(id)
	if _, err := fs.Stat(EngineFS(), stem+".png"); err == nil {
		return stem
	}
	if stem != id {
		if _, err := fs.Stat(EngineFS(), id+".png"); err == nil {
			return id
		}
	}
	return ""
}

// EngineLogoPNG returns raw PNG bytes for an embedded Papertrails engine/runtime icon
// (e.g. "claude", "codex", "opencode", "antigravity", "cursor", "kimi", "grok", "vivian").
// Returns nil if no matching engine icon exists.
func EngineLogoPNG(runtime string) []byte {
	stem := ResolveEngineStem(runtime)
	if stem == "" {
		return nil
	}
	if b, err := fs.ReadFile(EngineFS(), stem+".png"); err == nil && len(b) > 0 {
		return b
	}
	return nil
}

func normalizeEngineStem(id string) string {
	switch {
	case id == "agy" || strings.Contains(id, "antigravity"):
		return "antigravity"
	case strings.Contains(id, "claude"):
		return "claude"
	case strings.Contains(id, "codex"):
		return "codex"
	case strings.Contains(id, "opencode"):
		return "opencode"
	case strings.Contains(id, "cursor"):
		return "cursor"
	case strings.Contains(id, "kimi"):
		return "kimi"
	case strings.Contains(id, "grok"):
		return "grok"
	case strings.Contains(id, "vivian"):
		return "vivian"
	case id == "pi":
		return "pi"
	case id == "dsh" || strings.Contains(id, "deepseek"):
		return "dsh"
	case strings.Contains(id, "vibevalley"):
		return "vibevalley"
	case strings.Contains(id, "feishu"):
		return "connector-feishu"
	case strings.Contains(id, "weixin") || strings.Contains(id, "wechat"):
		return "connector-weixin"
	case id == "qq" || strings.Contains(id, "connector-qq"):
		return "connector-qq"
	default:
		return id
	}
}

// ListEngineLogos returns all embedded relative PNG paths under `assets/engines/` in sorted order.
func ListEngineLogos() []string {
	var files []string
	_ = fs.WalkDir(EngineFS(), ".", func(p string, d fs.DirEntry, walkErr error) error {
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
