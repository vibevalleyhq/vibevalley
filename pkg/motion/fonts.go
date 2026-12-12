package motion

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

var (
	motionBuiltinFontsOnce sync.Once
	registeredFontFams     sync.Map // map[string]bool (lowercased family name)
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

func motionFontsDir() string {
	if dir := strings.TrimSpace(os.Getenv("VIBEVALLEY_MOTION_FONTS")); dir != "" {
		return dir
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		cand := filepath.Join(home, "Movies", "VibeValley", "_fonts")
		if info, serr := os.Stat(cand); serr == nil && info.IsDir() {
			return cand
		}
	}
	if root := strings.TrimSpace(os.Getenv("VIBEVALLEY_MOTION_ROOT")); root != "" {
		return filepath.Join(root, "Sources", "MotionGraphics", "Resources", "Fonts")
	}
	return ""
}

func init() {
	// Register shipped fonts synchronously during single-threaded package initialization
	// when a font directory is present, preventing background motion thumbnail goroutines
	// from mutating MyGo's typeface registry and process CoreText tables concurrently with UI shaping.
	if motionFontsDir() != "" {
		registerMotionBuiltinFonts()
	}
}

// registerMotionBuiltinFonts loads Motion's 8 shipped .ttf fonts into mygo once so
// LXGW WenKai, Inter, Figtree, JetBrains Mono, Caveat, and Comic Neue match Motion's exact metrics.
func registerMotionBuiltinFonts() {
	if motionFontsDir() == "" {
		return
	}
	motionBuiltinFontsOnce.Do(func() {
		dir := motionFontsDir()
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
