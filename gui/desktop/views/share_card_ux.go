package views

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	pagesprojects "vibevalley.dev/vibevalley/gui/pages/projects"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

const (
	ShareCardImageFitCover   = "cover"
	ShareCardImageFitContain = "contain"
)

type removedShareCardImage struct {
	raw           []byte
	name          string
	bmp           *myui.Bitmap
	w, h          int
	fit           string
	caption       string
	darkFrame     bool
	showWatermark bool
	showMeta      bool
}

type shareCardStudioUXState struct {
	mu                    sync.Mutex
	advancedWatermarkOpen bool
	removedImg            *removedShareCardImage
}

var (
	shareCardUXMu sync.Mutex
	shareCardUXBy = make(map[*shareCardStudioState]*shareCardStudioUXState)
)

func shareCardUXFor(st *shareCardStudioState) *shareCardStudioUXState {
	shareCardUXMu.Lock()
	defer shareCardUXMu.Unlock()
	if ux, ok := shareCardUXBy[st]; ok {
		return ux
	}
	ux := &shareCardStudioUXState{}
	shareCardUXBy[st] = ux
	return ux
}

func resetShareCardStudioUX(st *shareCardStudioState, initial ShareCardConfig) {
	ux := shareCardUXFor(st)
	ux.mu.Lock()
	ux.advancedWatermarkOpen = false
	ux.removedImg = nil
	ux.mu.Unlock()
	_ = initial
}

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
func InferShareCardContext(cfg ShareCardConfig, repo *pagesprojects.RepoEntry, runtimeID string) ShareCardConfig {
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
	if repo != nil {
		if strings.TrimSpace(cfg.SourceLabel) == "" {
			if strings.TrimSpace(repo.Branch) != "" && strings.TrimSpace(repo.Name) != "" {
				cfg.SourceLabel = repo.Name + " · " + repo.Branch
			} else {
				cfg.SourceLabel = repo.Name
			}
		} else if strings.TrimSpace(repo.Branch) != "" && !strings.Contains(cfg.SourceLabel, repo.Branch) && cfg.SourceLabel == repo.Name {
			cfg.SourceLabel = repo.Name + " · " + repo.Branch
		}
	}
	if strings.TrimSpace(cfg.ModelLabel) == "" && strings.TrimSpace(runtimeID) != "" {
		cfg.ModelLabel = pagesprojects.RuntimeDisplayName(nil, runtimeID)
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
	p components.Palette,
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
				tone := components.ButtonSecondary
				if active {
					tone = components.ButtonPrimary
				}
				components.ActionButton(lbl, tone, p).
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

func registerShareCardStudioShortcuts(s *shell.Shell, st *shareCardStudioState, updateCfg func(func(*ShareCardConfig))) {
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
		st.runExportPNG(s, false)
	})
	myui.Shortcut(myui.Cmd, myui.KeyS, func() {
		st.runExportPNG(s, true)
	})
	myui.Shortcut(0, myui.KeyEscape, func() {
		closeShareCardStudio(s)
	})
}

func handleShareCardStudioKey(ev myui.KeyEvent, s *shell.Shell, st *shareCardStudioState, updateCfg func(func(*ShareCardConfig))) bool {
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
			closeShareCardStudio(s)
			return true
		}
	}
	if ev.Mods&myui.Cmd != 0 && ev.Mods&(myui.Alt|myui.Ctrl) == 0 {
		switch ev.Key {
		case myui.KeyC:
			st.runExportPNG(s, false)
			return true
		case myui.KeyS:
			st.runExportPNG(s, true)
			return true
		}
	}
	return false
}

func renderShareCardRightControls(
	s *shell.Shell,
	st *shareCardStudioState,
	p components.Palette,
	cfg ShareCardConfig,
	imgW, imgH int,
	exporting bool,
	notice string,
	zh bool,
	updateCfg func(func(*ShareCardConfig)),
) {
	t := func(cn, en string) string {
		if zh {
			return cn
		}
		return en
	}
	ux := shareCardUXFor(st)
	ux.mu.Lock()
	advOpen := ux.advancedWatermarkOpen
	hasRemovedImg := ux.removedImg != nil
	ux.mu.Unlock()

	restoreRemovedImage := func() {
		ux.mu.Lock()
		snap := ux.removedImg
		ux.removedImg = nil
		ux.mu.Unlock()
		if snap == nil {
			return
		}
		st.mu.Lock()
		st.cfg.ImageRaw = snap.raw
		st.cfg.ImageName = snap.name
		st.cfg.ShowImage = len(snap.raw) > 0
		st.cfg.ImageFit = snap.fit
		st.cfg.CameraDarkFrame = snap.darkFrame
		st.cfg.ShowWatermarkBar = snap.showWatermark
		st.cfg.ShowMeta = snap.showMeta
		st.cfg.CustomCaption = snap.caption
		st.imgBmp = snap.bmp
		st.imgW = snap.w
		st.imgH = snap.h
		st.notice = t("已恢复配图与水印设置", "Restored image and watermark settings")
		st.mu.Unlock()
		if st.captionSig != nil {
			st.captionSig.Set(snap.caption)
		}
		st.rev.Update(func(v int) int { return v + 1 })
	}

	myui.Column().Style(style.Width(style.Percent(100)), style.Padding(16), style.Gap(12)).Children(func() {
		// 1. Style templates with #012 10px dual-color swatch dots
		myui.Column().Style(style.Gap(6)).Children(func() {
			myui.Text(t("卡片风格", "Card Style")).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(600), style.TextColor(p.Ink))
			styles := []struct {
				id    ShareCardStyle
				label string
			}{
				{ShareCardStylePaper, t("江南宣纸", "Paper")},
				{ShareCardStyleCamera, t("影调水印", "Watermark")},
				{ShareCardStyleAurora, t("极光画布", "Aurora")},
				{ShareCardStyleObsidian, t("暗夜终端", "Obsidian")},
			}
			myui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
				for _, item := range styles {
					it := item
					selected := cfg.Style == it.id
					bg := p.Side
					border := p.Line
					fg := p.Ink
					swatchBorder := p.LineStrong
					if selected {
						bg = p.Accent
						border = p.Accent
						fg = shareCardHex(0xFFFFFF)
						swatchBorder = style.RGBA(255, 255, 255, 0.72)
					}
					myui.ButtonBase().
						Label("share-style-"+string(it.id)).
						Style(
							style.Direction(style.Horizontal),
							style.Height(26),
							style.PaddingX(9),
							style.Gap(6),
							style.Align(style.Center),
							style.Radius(6),
							style.Background(bg),
							style.BorderWidth(1),
							style.BorderColor(border),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							if it.id == ShareCardStyleCamera {
								ux.mu.Lock()
								ux.advancedWatermarkOpen = true
								ux.mu.Unlock()
							}
							updateCfg(func(c *ShareCardConfig) { c.Style = it.id })
						}).
						Children(func() {
							renderShareCardStyleSwatch(it.id, swatchBorder)
							myui.Text(it.label).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.FontWeight(500),
								style.TextColor(fg),
								style.SingleLine(true),
							)
						})
				}
			})
		})

		// 2. Aspect ratios + #081 long text aspect guidance
		myui.Column().Style(style.Gap(6)).Children(func() {
			myui.Text(t("画幅比例", "Aspect Ratio")).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(600), style.TextColor(p.Ink))
			aspects := []struct {
				id    ShareCardAspect
				key   string
				label string
			}{
				{ShareCardAspectAuto, "auto", t("自适应", "Auto")},
				{ShareCardAspectPortrait, "portrait", "3:4"},
				{ShareCardAspectSquare, "square", "1:1"},
				{ShareCardAspectWide, "wide", "16:9"},
			}
			myui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
				for _, item := range aspects {
					it := item
					tone := components.ButtonSecondary
					if cfg.Aspect == it.id {
						tone = components.ButtonPrimary
					}
					components.ActionButton(it.label, tone, p).
						Label("share-aspect-"+it.key).
						Style(style.Height(26), style.PaddingX(10)).
						OnClick(func() {
							updateCfg(func(c *ShareCardConfig) { c.Aspect = it.id })
						})
				}
			})
			textLen := utf8.RuneCountInString(strings.TrimSpace(cfg.Text))
			if cfg.ShowText && textLen > 360 {
				hintMsg := fmt.Sprintf(t("当前 %d 字，长文建议使用「自适应」长图画幅", "%d chars — Auto long card recommended"), textLen)
				myui.Row().
					Label("share-card-long-text-hint").
					Style(
						style.Width(style.Percent(100)),
						style.Padding(5, 8, 5, 8),
						style.Gap(6),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.Radius(6),
						style.Background(p.WarnSoft),
						style.BorderWidth(1),
						style.BorderColor(p.Wheat),
					).
					Children(func() {
						myui.Text(hintMsg).Style(
							style.Grow(1),
							style.MinWidth(0),
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(10.5),
							style.TextColor(p.WarnInk),
						)
						if cfg.Aspect != ShareCardAspectAuto {
							components.ActionButton(t("切自适应", "Use Auto"), components.ButtonSecondary, p).
								Label("share-card-suggest-auto").
								Style(style.Height(22), style.PaddingX(6)).
								OnClick(func() {
									updateCfg(func(c *ShareCardConfig) { c.Aspect = ShareCardAspectAuto })
								})
						}
					})
			}
		})

		// 3. Primary Export Actions elevated above the fold (#023)
		myui.Column().Style(style.Gap(6)).Children(func() {
			copyLabel := t("复制高清卡片图片 (PNG)", "Copy Retina PNG")
			if exporting {
				copyLabel = t("正在渲染高清卡片…", "Rendering PNG…")
			}
			components.ActionButtonWithIcon("copy", copyLabel, components.ButtonPrimary, p).
				Label("share-export-copy-png").
				Disabled(exporting).
				Style(style.Width(style.Percent(100))).
				OnClick(func() { st.runExportPNG(s, false) })

			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
				components.ActionButtonWithIcon("download", t("保存 PNG", "Save PNG"), components.ButtonSecondary, p).
					Label("share-export-save-png").
					Disabled(exporting).
					Style(style.Grow(1), style.Height(28)).
					OnClick(func() { st.runExportPNG(s, true) })
				components.ActionButton(t("Markdown", "Markdown"), components.ButtonGhost, p).
					Label("share-export-copy-md").
					Style(style.Height(28), style.PaddingX(8)).
					OnClick(func() {
						st.mu.Lock()
						cur := st.currentConfigLocked()
						st.notice = t("已复制 Markdown 引用", "Copied Markdown quote")
						st.mu.Unlock()
						platform.ClipboardWrite(FormatShareCardMarkdown(cur))
						st.rev.Update(func(v int) int { return v + 1 })
					})
				components.ActionButton(t("纯文本", "Text"), components.ButtonGhost, p).
					Label("share-export-copy-text").
					Style(style.Height(28), style.PaddingX(8)).
					OnClick(func() {
						st.mu.Lock()
						cur := st.currentConfigLocked()
						st.notice = t("已复制纯文本", "Copied plain text")
						st.mu.Unlock()
						platform.ClipboardWrite(FormatShareCardPlainText(cur))
						st.rev.Update(func(v int) int { return v + 1 })
					})
			})
			if notice != "" {
				myui.Text(notice).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11),
					style.TextColor(p.Accent),
				)
			}
		})

		// 4. Text editor
		myui.Column().Style(style.Gap(6)).Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Text(t("分享文字", "Quote Text")).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(600), style.TextColor(p.Ink))
				lbl := t("隐藏文字", "Hide")
				if !cfg.ShowText {
					lbl = t("显示文字", "Show")
				}
				components.ActionButton(lbl, components.ButtonGhost, p).
					Label("share-text-toggle").
					Style(style.Height(22), style.PaddingX(6)).
					OnClick(func() {
						updateCfg(func(c *ShareCardConfig) { c.ShowText = !c.ShowText })
					})
			})
			in := myui.TextInput(st.textSig)
			in.Label("share-card-text-input")
			in.Placeholder(t("输入或编辑要分享的文字…", "Edit share text…"))
			in.Style(style.Width(style.Percent(100)), style.Height(58), style.FontSize(12))
		})

		// 5. Image & Frame controls + #081 Fit toggle + #072 Undo strip
		myui.Column().Style(style.Gap(6)).Children(func() {
			myui.Text(t("配图与相框", "Image & Frame")).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(600), style.TextColor(p.Ink))
			myui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
				components.ActionButtonWithIcon("image", t("选择图片", "Pick Image"), components.ButtonSecondary, p).
					Label("share-card-pick-image").
					Style(style.Height(26), style.PaddingX(10)).
					OnClick(func() {
						paths, err := platform.PickFiles("Select Image", false)
						if err != nil || len(paths) == 0 {
							return
						}
						raw, err := os.ReadFile(paths[0])
						if err != nil || len(raw) == 0 {
							return
						}
						bmp, wPx, hPx := decodeShareCardImage(raw)
						if bmp == nil {
							return
						}
						ux.mu.Lock()
						ux.removedImg = nil
						ux.mu.Unlock()
						st.mu.Lock()
						st.cfg.ImageRaw = raw
						st.cfg.ImageName = filepath.Base(paths[0])
						st.cfg.ShowImage = true
						st.imgBmp = bmp
						st.imgW = wPx
						st.imgH = hPx
						st.mu.Unlock()
						st.rev.Update(func(v int) int { return v + 1 })
					})
				if len(cfg.ImageRaw) > 0 {
					isContain := strings.EqualFold(cfg.ImageFit, ShareCardImageFitContain)
					fitLabel := t("填充裁剪", "Fill (Cover)")
					if isContain {
						fitLabel = t("完整适配", "Fit (Contain)")
					}
					components.ActionButtonWithIcon("wbFit", fitLabel, components.ButtonSecondary, p).
						Label("share-image-fit-toggle").
						Style(style.Height(26), style.PaddingX(8)).
						OnClick(func() {
							updateCfg(func(c *ShareCardConfig) {
								if strings.EqualFold(c.ImageFit, ShareCardImageFitContain) {
									c.ImageFit = ShareCardImageFitCover
								} else {
									c.ImageFit = ShareCardImageFitContain
								}
							})
						})
					components.ActionButtonWithIcon("delete", t("移除图片", "Remove"), components.ButtonGhost, p).
						Label("share-card-clear-image").
						Style(style.Height(26), style.PaddingX(8)).
						OnClick(func() {
							st.mu.Lock()
							snap := &removedShareCardImage{
								raw:           append([]byte(nil), st.cfg.ImageRaw...),
								name:          st.cfg.ImageName,
								bmp:           st.imgBmp,
								w:             st.imgW,
								h:             st.imgH,
								fit:           st.cfg.ImageFit,
								caption:       st.cfg.CustomCaption,
								darkFrame:     st.cfg.CameraDarkFrame,
								showWatermark: st.cfg.ShowWatermarkBar,
								showMeta:      st.cfg.ShowMeta,
							}
							if st.captionSig != nil {
								snap.caption = st.captionSig.Peek()
							}
							st.cfg.ImageRaw = nil
							st.cfg.ImageName = ""
							st.cfg.ShowImage = false
							st.imgBmp = nil
							st.imgW, st.imgH = 0, 0
							st.mu.Unlock()

							ux.mu.Lock()
							ux.removedImg = snap
							ux.mu.Unlock()
							if s != nil {
								s.NotifyUndo(
									t("已移除图片", "Image removed"),
									t("点击撤销可恢复配图与水印设置", "Restore the removed image and watermark settings"),
									t("撤销", "Undo"),
									6*time.Second,
									restoreRemovedImage,
								)
							}
							st.rev.Update(func(v int) int { return v + 1 })
						})
				}
			})
			if len(cfg.ImageRaw) > 0 && imgW > 0 && imgH > 0 {
				ratio := float64(imgW) / float64(imgH)
				if (ratio > 2.2 || ratio < 0.45) && !strings.EqualFold(cfg.ImageFit, ShareCardImageFitContain) {
					myui.Row().
						Label("share-extreme-ratio-hint").
						Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).
						Children(func() {
							components.Icon("info", 11, p.Muted)
							myui.Text(t("检测到超宽/超长图，可切换「完整适配」避免裁切", "Extreme aspect image detected — try Fit (Contain)")).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(10.5),
								style.TextColor(p.Muted),
							)
						})
				}
			}
			if hasRemovedImg && len(cfg.ImageRaw) == 0 {
				myui.Row().
					Label("share-card-undo-strip").
					Style(
						style.Width(style.Percent(100)),
						style.Padding(5, 8, 5, 8),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.Radius(6),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
					).
					Children(func() {
						myui.Text(t("已移除配图", "Image removed")).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.TextColor(p.Muted),
						)
						components.ActionButtonWithIcon("undo", t("撤销", "Undo"), components.ButtonSecondary, p).
							Label("share-card-undo-image").
							Style(style.Height(22), style.PaddingX(8)).
							OnClick(restoreRemovedImage)
					})
			}
		})

		// 6. Collapsible "Advanced Watermark Tuning" section (#023)
		myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
			chev := "expand"
			if advOpen {
				chev = "choose"
			}
			myui.ButtonBase().
				Label("share-advanced-watermark-toggle").
				Style(
					style.Direction(style.Horizontal),
					style.Width(style.Percent(100)),
					style.Height(28),
					style.PaddingX(8),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Radius(6),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Cursor(style.CursorPointer),
					style.Hover(style.Background(p.Hover)),
				).
				OnClick(func() {
					ux.mu.Lock()
					ux.advancedWatermarkOpen = !ux.advancedWatermarkOpen
					ux.mu.Unlock()
					st.rev.Update(func(v int) int { return v + 1 })
				}).
				Children(func() {
					myui.Text(t("高级水印微调", "Advanced Watermark")).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11.5),
						style.FontWeight(500),
						style.TextColor(p.Ink),
					)
					components.Icon(chev, 11, p.Muted)
				})
			if advOpen {
				myui.Column().
					Label("share-advanced-watermark-body").
					Style(style.Width(style.Percent(100)), style.Gap(6), style.Padding(4, 2, 2, 2)).
					Children(func() {
						myui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
							wmTone := components.ButtonSecondary
							if cfg.ShowWatermarkBar {
								wmTone = components.ButtonPrimary
							}
							components.ActionButton(t("底部水印条", "Watermark Bar"), wmTone, p).
								Label("share-watermark-toggle").
								Style(style.Height(24), style.PaddingX(8)).
								OnClick(func() {
									updateCfg(func(c *ShareCardConfig) { c.ShowWatermarkBar = !c.ShowWatermarkBar })
								})
							metaTone := components.ButtonSecondary
							if cfg.ShowMeta {
								metaTone = components.ButtonPrimary
							}
							components.ActionButton(t("来源参数", "Metadata"), metaTone, p).
								Label("share-meta-toggle").
								Style(style.Height(24), style.PaddingX(8)).
								OnClick(func() {
									updateCfg(func(c *ShareCardConfig) { c.ShowMeta = !c.ShowMeta })
								})
							if cfg.Style == ShareCardStyleCamera {
								frameLabel := t("暗色徕卡框", "Dark Frame")
								if cfg.CameraDarkFrame {
									frameLabel = t("经典白框", "White Frame")
								}
								components.ActionButton(frameLabel, components.ButtonSecondary, p).
									Label("share-camera-frame-toggle").
									Style(style.Height(24), style.PaddingX(8)).
									OnClick(func() {
										updateCfg(func(c *ShareCardConfig) { c.CameraDarkFrame = !c.CameraDarkFrame })
									})
							}
						})
						capIn := myui.TextInput(st.captionSig)
						capIn.Label("share-card-caption-input")
						capIn.Placeholder(t("自定义水印副标题（可选）", "Custom watermark subtitle (optional)"))
						capIn.Style(style.Width(style.Percent(100)), style.Height(28), style.FontSize(11.5))
					})
			}
		})

		// 7. Quiet keyboard shortcut legend (#043)
		myui.Text(t("1-4 切风格 · Cmd+C 复制图片 · Cmd+S 保存 · Esc 关闭", "1-4 Style · Cmd+C Copy PNG · Cmd+S Save · Esc Close")).Style(
			style.Font(components.DefaultTypography.Mono),
			style.FontSize(10),
			style.TextColor(p.Faint),
		)
	})
}
