package sharecard

import (
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

const (
	ShareCardImageFitCover   = "cover"
	ShareCardImageFitContain = "contain"
)

func shareCardImageFit(cfg ShareCardConfig) myui.Fit {
	if strings.EqualFold(strings.TrimSpace(cfg.ImageFit), ShareCardImageFitContain) {
		return myui.Contain
	}
	return myui.Cover
}

func shareCardMaxTextRunes(cfg ShareCardConfig, baseMax int) int {
	if cfg.Aspect == ShareCardAspectAuto {
		return max(baseMax, 900)
	}
	return baseMax
}

func shareCardLooksLikeCodeOrTerminal(text string) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return false
	}
	if strings.Contains(trimmed, "```") || strings.Contains(trimmed, "diff --git") {
		return true
	}
	codeSignals := 0
	for _, token := range []string{
		"func ", "package ", "import ", "const ", "return ", "class ", "export ",
		"SELECT ", "CREATE TABLE", "$ ", "FAIL\t", "panic:", "goroutine ", "=> {",
	} {
		if strings.Contains(trimmed, token) {
			codeSignals++
		}
	}
	if codeSignals >= 2 {
		return true
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) >= 2 && (strings.HasPrefix(strings.TrimSpace(lines[0]), "$ ") || strings.HasPrefix(strings.TrimSpace(lines[0]), "go ") || strings.HasPrefix(strings.TrimSpace(lines[0]), "git ")) {
		return true
	}
	return false
}

// InferShareCardContext applies #087 context-aware defaults (style, repo/branch, model)
// without overriding explicit user/caller choices.
func InferShareCardContext(cfg ShareCardConfig, repoName, repoBranch, modelLabel string) ShareCardConfig {
	text := strings.TrimSpace(cfg.Text)
	if cfg.Style == "" {
		switch {
		case len(cfg.ImageRaw) > 0 && utf8.RuneCountInString(text) < 40:
			cfg.Style = ShareCardStyleCamera
		case shareCardLooksLikeCodeOrTerminal(text):
			cfg.Style = ShareCardStyleObsidian
		default:
			cfg.Style = ShareCardStylePaper
		}
	}
	repoName = strings.TrimSpace(repoName)
	repoBranch = strings.TrimSpace(repoBranch)
	if repoName != "" {
		if strings.TrimSpace(cfg.SourceLabel) == "" {
			if repoBranch != "" {
				cfg.SourceLabel = repoName + " · " + repoBranch
			} else {
				cfg.SourceLabel = repoName
			}
		} else if repoBranch != "" && !strings.Contains(cfg.SourceLabel, repoBranch) && cfg.SourceLabel == repoName {
			cfg.SourceLabel = repoName + " · " + repoBranch
		}
	}
	if strings.TrimSpace(cfg.ModelLabel) == "" && strings.TrimSpace(modelLabel) != "" {
		cfg.ModelLabel = strings.TrimSpace(modelLabel)
	}
	if cfg.ImageFit == "" {
		cfg.ImageFit = ShareCardImageFitCover
	}
	return cfg
}

func shareCardStyleSwatchColors(id ShareCardStyle) (style.Color, style.Color) {
	switch id {
	case ShareCardStyleCamera:
		return shareCardHex(0xFFFFFF), shareCardHex(0x18191D)
	case ShareCardStyleAurora:
		return shareCardHex(0x5E81F4), shareCardHex(0xF49880)
	case ShareCardStyleObsidian:
		return shareCardHex(0x131720), shareCardHex(0x63A4FF)
	default:
		return shareCardHex(0xFAF7F0), shareCardHex(0xC24A38)
	}
}

func renderShareCardStyleSwatch(id ShareCardStyle, borderCol style.Color) {
	leftCol, rightCol := shareCardStyleSwatchColors(id)
	myui.Row().
		Label("share-style-swatch-"+string(id)).
		Style(
			style.Width(10),
			style.Height(10),
			style.Radius(5),
			style.Overflow(style.Clip),
			style.BorderWidth(1),
			style.BorderColor(borderCol),
			style.NoShrink(true),
		).
		Children(func() {
			myui.Box().Style(style.Width(5), style.Height(10), style.Background(leftCol))
			myui.Box().Style(style.Width(5), style.Height(10), style.Background(rightCol))
		})
}

type shareCardScenePreset struct {
	id       string
	labelZH  string
	labelEN  string
	styleID  ShareCardStyle
	aspectID ShareCardAspect
}

var shareCardScenePresets = []shareCardScenePreset{
	{
		id:       "xhs",
		labelZH:  "小红书 3:4 宣纸",
		labelEN:  "3:4 Editorial Paper",
		styleID:  ShareCardStylePaper,
		aspectID: ShareCardAspectPortrait,
	},
	{
		id:       "watermark",
		labelZH:  "影调水印相框",
		labelEN:  "Watermark Frame",
		styleID:  ShareCardStyleCamera,
		aspectID: ShareCardAspectSquare,
	},
	{
		id:       "tech",
		labelZH:  "技术横版 16:9",
		labelEN:  "Tech Wide 16:9",
		styleID:  ShareCardStyleObsidian,
		aspectID: ShareCardAspectWide,
	},
}

func renderShareCardPresetStrip(
	p design.Palette,
	cfg ShareCardConfig,
	zh bool,
	updateCfg func(func(*ShareCardConfig)),
) {
	myui.Row().
		Label("share-card-presets").
		Style(style.Align(style.Center), style.Gap(6), style.Wrap(true)).
		Children(func() {
			for _, preset := range shareCardScenePresets {
				pr := preset
				lbl := pr.labelEN
				if zh {
					lbl = pr.labelZH
				}
				active := cfg.Style == pr.styleID && cfg.Aspect == pr.aspectID
				tone := design.ButtonSecondary
				if active {
					tone = design.ButtonPrimary
				}
				design.ActionButton(lbl, tone, p).
					Label("share-preset-"+pr.id).
					Style(style.Height(24), style.PaddingX(8)).
					OnClick(func() {
						updateCfg(func(c *ShareCardConfig) {
							c.Style = pr.styleID
							c.Aspect = pr.aspectID
							c.ShowWatermarkBar = true
							c.ShowMeta = true
						})
					})
			}
		})
}

func (st *Studio) registerShortcuts(updateCfg func(func(*ShareCardConfig))) {
	myui.Shortcut(0, myui.Key1, func() {
		updateCfg(func(c *ShareCardConfig) { c.Style = ShareCardStylePaper })
	})
	myui.Shortcut(0, myui.Key2, func() {
		updateCfg(func(c *ShareCardConfig) { c.Style = ShareCardStyleCamera })
	})
	myui.Shortcut(0, myui.Key3, func() {
		updateCfg(func(c *ShareCardConfig) { c.Style = ShareCardStyleAurora })
	})
	myui.Shortcut(0, myui.Key4, func() {
		updateCfg(func(c *ShareCardConfig) { c.Style = ShareCardStyleObsidian })
	})
	myui.Shortcut(myui.Cmd, myui.KeyC, func() {
		st.runExportPNG(false)
	})
	myui.Shortcut(myui.Cmd, myui.KeyS, func() {
		st.runExportPNG(true)
	})
	myui.Shortcut(0, myui.KeyEscape, func() {
		st.CloseModal()
	})
}

func (st *Studio) handleKey(ev myui.KeyEvent, updateCfg func(func(*ShareCardConfig))) bool {
	if ev.Mods == 0 {
		switch ev.Key {
		case myui.Key1:
			updateCfg(func(c *ShareCardConfig) { c.Style = ShareCardStylePaper })
			return true
		case myui.Key2:
			updateCfg(func(c *ShareCardConfig) { c.Style = ShareCardStyleCamera })
			return true
		case myui.Key3:
			updateCfg(func(c *ShareCardConfig) { c.Style = ShareCardStyleAurora })
			return true
		case myui.Key4:
			updateCfg(func(c *ShareCardConfig) { c.Style = ShareCardStyleObsidian })
			return true
		case myui.KeyEscape:
			st.CloseModal()
			return true
		}
	}
	if ev.Mods&myui.Cmd != 0 && ev.Mods&(myui.Alt|myui.Ctrl) == 0 {
		switch ev.Key {
		case myui.KeyC:
			st.runExportPNG(false)
			return true
		case myui.KeyS:
			st.runExportPNG(true)
			return true
		}
	}
	return false
}
