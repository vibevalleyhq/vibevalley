package motion

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

const defaultDollyFontsRoot = "/Users/lucasay/Workspace/Projects/project-hai-ai-studio/dolly/Sources/DollyGraphics/Resources/Fonts"

var (
	dollyBuiltinFontsOnce sync.Once
	registeredFontFams    sync.Map // map[string]bool (lowercased family name)
)

func markFontFamilyRegistered(family string) {
	if key := strings.ToLower(strings.TrimSpace(family)); key != "" {
		registeredFontFams.Store(key, true)
	}
}

func isFontFamilyRegistered(family string) bool {
	key := strings.ToLower(strings.TrimSpace(family))
	if key == "" {
		return false
	}
	v, ok := registeredFontFams.Load(key)
	return ok && v.(bool)
}

func dollyFontsDir() string {
	if root := strings.TrimSpace(os.Getenv("VIBEVALLEY_DOLLY_ROOT")); root != "" {
		return filepath.Join(root, "Sources", "DollyGraphics", "Resources", "Fonts")
	}
	return defaultDollyFontsRoot
}

// registerDollyBuiltinFonts loads Dolly's 8 shipped .ttf fonts into mygo once so
// LXGW WenKai, Inter, Figtree, JetBrains Mono, Caveat, and Comic Neue match Dolly's exact metrics.
func registerDollyBuiltinFonts() {
	dollyBuiltinFontsOnce.Do(func() {
		dir := dollyFontsDir()
		fonts := []struct {
			file   string
			family string
		}{
			{"LXGWWenKai-Medium.ttf", "LXGW WenKai"},
			{"Inter.ttf", "Inter"},
			{"Figtree.ttf", "Figtree"},
			{"JetBrainsMono-Regular.ttf", "JetBrains Mono"},
			{"JetBrainsMono-Medium.ttf", "JetBrains Mono"},
			{"Caveat-Variable.ttf", "Caveat"},
			{"ComicNeue-Regular.ttf", "Comic Neue"},
			{"ComicNeue-Bold.ttf", "Comic Neue"},
		}
		for _, f := range fonts {
			fullPath := filepath.Join(dir, f.file)
			data, err := os.ReadFile(fullPath)
			if err != nil || len(data) == 0 {
				continue
			}
			registerCoreTextFontFile(fullPath)
			if ui.RegisterFont(data, f.family) == nil {
				markFontFamilyRegistered(f.family)
			}
		}
	})
}
