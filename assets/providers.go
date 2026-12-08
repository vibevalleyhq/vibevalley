package assets

import (
	"embed"
	"io/fs"
	"path"
	"slices"
	"strings"
)

//go:embed providers/*.png
var providerFS embed.FS

// ProviderFS returns the embedded filesystem rooted at `assets/providers/`
// (paths like "openai.png", "anthropic.png", "deepseek.png", "gemini.png").
func ProviderFS() fs.FS {
	sub, err := fs.Sub(providerFS, "providers")
	if err != nil {
		return providerFS
	}
	return sub
}

// ProviderIconPNG returns raw PNG bytes for an embedded model provider icon
// matching providerID (e.g. "openai", "anthropic", "deepseek", "gemini", "xai",
// "zhipu", "moonshot", "minimax", "qwen", "volcengine", "openrouter",
// "siliconflow", "moss", "custom").
func ProviderIconPNG(providerID string) ([]byte, bool) {
	id := strings.ToLower(strings.TrimSpace(providerID))
	id = strings.TrimPrefix(path.Clean("/"+id), "/")
	id = strings.TrimPrefix(id, "providers/")
	id = strings.TrimSuffix(id, ".png")
	if id == "" {
		return nil, false
	}

	stem := normalizeProviderStem(id)
	if b, err := fs.ReadFile(ProviderFS(), stem+".png"); err == nil && len(b) > 0 {
		return b, true
	}
	if stem != id {
		if b, err := fs.ReadFile(ProviderFS(), id+".png"); err == nil && len(b) > 0 {
			return b, true
		}
	}
	return nil, false
}

func normalizeProviderStem(id string) string {
	switch {
	case id == "anthropic" || strings.Contains(id, "anthropic") || strings.Contains(id, "claude"):
		return "anthropic"
	case id == "openai" || strings.Contains(id, "openai"):
		return "openai"
	case id == "deepseek" || strings.Contains(id, "deepseek"):
		return "deepseek"
	case id == "gemini" || strings.Contains(id, "gemini") || strings.Contains(id, "google"):
		return "gemini"
	case id == "xai" || id == "grok" || strings.Contains(id, "xai") || strings.Contains(id, "grok"):
		return "grok"
	case id == "zhipu" || strings.Contains(id, "zhipu") || strings.Contains(id, "glm") || strings.Contains(id, "bigmodel"):
		return "zhipu"
	case id == "moonshot" || id == "kimi" || strings.Contains(id, "moonshot") || strings.Contains(id, "kimi"):
		return "kimi"
	case id == "minimax" || strings.Contains(id, "minimax"):
		return "minimax"
	case id == "qwen" || strings.Contains(id, "qwen") || strings.Contains(id, "dashscope") || strings.Contains(id, "aliyun") || strings.Contains(id, "bailian"):
		return "qwen"
	case id == "volcengine" || id == "doubao" || strings.Contains(id, "volc") || strings.Contains(id, "doubao") || strings.Contains(id, "ark"):
		return "doubao"
	case id == "openrouter" || strings.Contains(id, "openrouter"):
		return "openrouter"
	case id == "siliconflow" || strings.Contains(id, "siliconflow"):
		return "siliconflow"
	case id == "moss" || strings.Contains(id, "moss"):
		return "moss"
	case id == "custom" || id == "ollama" || strings.Contains(id, "custom") || strings.Contains(id, "ollama"):
		return "custom"
	default:
		return id
	}
}

// ListProviderIcons returns all embedded relative PNG paths under `assets/providers/` in sorted order.
func ListProviderIcons() []string {
	var files []string
	_ = fs.WalkDir(ProviderFS(), ".", func(p string, d fs.DirEntry, walkErr error) error {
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
