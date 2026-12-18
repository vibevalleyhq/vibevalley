package sharecard

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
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

func shareCardText(zh bool, cn, en string) string {
	if zh {
		return cn
	}
	return en
}

func (st *Studio) renderRightControls(
	p design.Palette,
	zh bool,
	updateCfg func(func(*ShareCardConfig)),
) {
	myui.Column().Style(style.Width(style.Percent(100)), style.Padding(16), style.Gap(12)).Children(func() {
		myui.Dynamic(func() {
			_ = st.rev.Get()
			cfg, _, _, _, _, _, _, _ := st.controlsSnapshot()
			renderShareCardPresetStrip(p, cfg, zh, updateCfg)
		})
		design.Divider(p)
		renderShareCardStyleSection(st, p, zh, updateCfg)
		renderShareCardAspectSection(st, p, zh, updateCfg)
		renderShareCardExportSection(st, p, zh)
		renderShareCardQuoteTextSection(st, p, zh, updateCfg)
		renderShareCardImageSection(st, p, zh, updateCfg)
		renderShareCardWatermarkSection(st, p, zh, updateCfg)
		myui.Text(shareCardText(zh, "1-4 切风格 · Cmd+C 复制图片 · Cmd+S 保存 · Esc 关闭", "1-4 Style · Cmd+C Copy PNG · Cmd+S Save · Esc Close")).Style(
			design.FontMono(),
			style.FontSize(10),
			style.TextColor(p.Faint),
		)
	})
}

func restoreShareCardRemovedImage(st *Studio, zh bool) {
	st.mu.Lock()
	snap := st.removedImg
	st.removedImg = nil
	if snap != nil {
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
		st.notice = shareCardText(zh, "已恢复配图与水印设置", "Restored image and watermark settings")
	}
	st.mu.Unlock()
	if snap == nil {
		return
	}
	if st.captionSig != nil {
		st.captionSig.Set(snap.caption)
	}
	st.rev.Update(func(v int) int { return v + 1 })
}

type shareCardStyleChoice struct {
	id    ShareCardStyle
	label string
}

func renderShareCardStyleSection(
	st *Studio,
	p design.Palette,
	zh bool,
	updateCfg func(func(*ShareCardConfig)),
) {
	styles := []shareCardStyleChoice{
		{ShareCardStylePaper, shareCardText(zh, "江南宣纸", "Paper")},
		{ShareCardStyleCamera, shareCardText(zh, "影调水印", "Watermark")},
		{ShareCardStyleAurora, shareCardText(zh, "极光画布", "Aurora")},
		{ShareCardStyleObsidian, shareCardText(zh, "暗夜终端", "Obsidian")},
	}
	myui.Column().Style(style.Gap(6)).Children(func() {
		myui.Text(shareCardText(zh, "卡片风格", "Card Style")).Style(design.FontSans(), style.FontSize(12), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Ink))
		myui.Dynamic(func() {
			_ = st.rev.Get()
			cfg, _, _, _, _, _, _, _ := st.controlsSnapshot()
			myui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
				for _, item := range styles {
					renderShareCardStyleOption(st, p, item, cfg.Style == item.id, updateCfg)
				}
			})
		})
	})
}

func renderShareCardStyleOption(
	st *Studio,
	p design.Palette,
	it shareCardStyleChoice,
	selected bool,
	updateCfg func(func(*ShareCardConfig)),
) {
	bg, border, fg, swatchBorder := p.Side, p.Line, p.Ink, p.LineStrong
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
				st.mu.Lock()
				st.advancedWatermarkOpen = true
				st.mu.Unlock()
			}
			updateCfg(func(c *ShareCardConfig) { c.Style = it.id })
		}).
		Children(func() {
			renderShareCardStyleSwatch(it.id, swatchBorder)
			myui.Text(it.label).Style(
				design.FontSans(),
				style.FontSize(11.5),
				style.FontWeight(design.FontWeightRegular),
				style.TextColor(fg),
				style.SingleLine(true),
			)
		})
}

type shareCardAspectChoice struct {
	id    ShareCardAspect
	key   string
	label string
}

func renderShareCardAspectSection(
	st *Studio,
	p design.Palette,
	zh bool,
	updateCfg func(func(*ShareCardConfig)),
) {
	aspects := []shareCardAspectChoice{
		{ShareCardAspectAuto, "auto", shareCardText(zh, "自适应", "Auto")},
		{ShareCardAspectPortrait, "portrait", "3:4"},
		{ShareCardAspectSquare, "square", "1:1"},
		{ShareCardAspectWide, "wide", "16:9"},
	}
	myui.Column().Style(style.Gap(6)).Children(func() {
		myui.Text(shareCardText(zh, "画幅比例", "Aspect Ratio")).Style(design.FontSans(), style.FontSize(12), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Ink))
		myui.Dynamic(func() {
			_ = st.rev.Get()
			curText := st.textSig.Get()
			cfg, _, _, _, _, _, _, _ := st.controlsSnapshot()
			renderShareCardAspectButtons(p, aspects, cfg.Aspect, updateCfg)
			renderShareCardLongTextHint(p, zh, cfg, curText, updateCfg)
		})
	})
}

func renderShareCardAspectButtons(
	p design.Palette,
	aspects []shareCardAspectChoice,
	current ShareCardAspect,
	updateCfg func(func(*ShareCardConfig)),
) {
	myui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
		for _, item := range aspects {
			it := item
			tone := design.ButtonSecondary
			if current == it.id {
				tone = design.ButtonPrimary
			}
			design.ActionButton(it.label, tone, p).
				Label("share-aspect-"+it.key).
				Style(style.Height(26), style.PaddingX(10)).
				OnClick(func() {
					updateCfg(func(c *ShareCardConfig) { c.Aspect = it.id })
				})
		}
	})
}

func renderShareCardLongTextHint(
	p design.Palette,
	zh bool,
	cfg ShareCardConfig,
	curText string,
	updateCfg func(func(*ShareCardConfig)),
) {
	textLen := utf8.RuneCountInString(strings.TrimSpace(curText))
	if !cfg.ShowText || textLen <= 360 {
		return
	}
	hintMsg := fmt.Sprintf(shareCardText(zh, "当前 %d 字，长文建议使用「自适应」长图画幅", "%d chars — Auto long card recommended"), textLen)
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
				design.FontSans(),
				style.FontSize(10.5),
				style.TextColor(p.WarnInk),
			)
			if cfg.Aspect != ShareCardAspectAuto {
				design.ActionButton(shareCardText(zh, "切自适应", "Use Auto"), design.ButtonSecondary, p).
					Label("share-card-suggest-auto").
					Style(style.Height(22), style.PaddingX(6)).
					OnClick(func() {
						updateCfg(func(c *ShareCardConfig) { c.Aspect = ShareCardAspectAuto })
					})
			}
		})
}

func renderShareCardExportSection(st *Studio, p design.Palette, zh bool) {
	myui.Dynamic(func() {
		_ = st.rev.Get()
		_, _, _, exporting, notice, _, _, hooks := st.controlsSnapshot()
		renderShareCardExportBody(st, p, zh, exporting, notice, hooks)
	})
}

func renderShareCardExportBody(
	st *Studio,
	p design.Palette,
	zh bool,
	exporting bool,
	notice string,
	hooks HostHooks,
) {
	copyLabel := shareCardText(zh, "复制高清卡片图片 (PNG)", "Copy Retina PNG")
	if exporting {
		copyLabel = shareCardText(zh, "正在渲染高清卡片…", "Rendering PNG…")
	}
	myui.Column().Style(style.Gap(6)).Children(func() {
		design.ActionButtonWithIcon("copy", copyLabel, design.ButtonPrimary, p).
			Label("share-export-copy-png").
			Disabled(exporting).
			Style(style.Width(style.Percent(100))).
			OnClick(func() { st.runExportPNG(false) })

		myui.Row().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
			design.ActionButtonWithIcon("download", shareCardText(zh, "保存 PNG", "Save PNG"), design.ButtonSecondary, p).
				Label("share-export-save-png").
				Disabled(exporting).
				Style(style.Grow(1), style.Height(28)).
				OnClick(func() { st.runExportPNG(true) })
			design.ActionButton(shareCardText(zh, "Markdown", "Markdown"), design.ButtonGhost, p).
				Label("share-export-copy-md").
				Style(style.Height(28), style.PaddingX(8)).
				OnClick(func() {
					copyShareCardClipboardText(st, hooks, shareCardText(zh, "已复制 Markdown 引用", "Copied Markdown quote"), FormatShareCardMarkdown)
				})
			design.ActionButton(shareCardText(zh, "纯文本", "Text"), design.ButtonGhost, p).
				Label("share-export-copy-text").
				Style(style.Height(28), style.PaddingX(8)).
				OnClick(func() {
					copyShareCardClipboardText(st, hooks, shareCardText(zh, "已复制纯文本", "Copied plain text"), FormatShareCardPlainText)
				})
		})
		if notice != "" {
			myui.Text(notice).Style(
				design.FontSans(),
				style.FontSize(11),
				style.TextColor(p.Accent),
			)
		}
	})
}

func copyShareCardClipboardText(
	st *Studio,
	hooks HostHooks,
	notice string,
	format func(ShareCardConfig) string,
) {
	st.mu.Lock()
	cur := st.currentConfigLocked()
	st.notice = notice
	st.mu.Unlock()
	if hooks.WriteClipboardText != nil {
		_ = hooks.WriteClipboardText(format(cur))
	}
	st.rev.Update(func(v int) int { return v + 1 })
}

func renderShareCardQuoteTextSection(
	st *Studio,
	p design.Palette,
	zh bool,
	updateCfg func(func(*ShareCardConfig)),
) {
	myui.Column().Style(style.Gap(6)).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			myui.Text(shareCardText(zh, "分享文字", "Quote Text")).Style(design.FontSans(), style.FontSize(12), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Ink))
			myui.Dynamic(func() {
				_ = st.rev.Get()
				cfg, _, _, _, _, _, _, _ := st.controlsSnapshot()
				lbl := shareCardText(zh, "隐藏文字", "Hide")
				if !cfg.ShowText {
					lbl = shareCardText(zh, "显示文字", "Show")
				}
				design.ActionButton(lbl, design.ButtonGhost, p).
					Label("share-text-toggle").
					Style(style.Height(22), style.PaddingX(6)).
					OnClick(func() {
						updateCfg(func(c *ShareCardConfig) { c.ShowText = !c.ShowText })
					})
			})
		})
		in := design.BareInput(st.textSig, p)
		in.Label("share-card-text-input")
		in.Placeholder(shareCardText(zh, "输入或编辑要分享的文字…", "Edit share text…"))
		in.Style(style.Width(style.Percent(100)), style.Height(58), style.FontSize(12))
	})
}

func renderShareCardImageSection(
	st *Studio,
	p design.Palette,
	zh bool,
	updateCfg func(func(*ShareCardConfig)),
) {
	myui.Dynamic(func() {
		_ = st.rev.Get()
		cfg, imgW, imgH, _, _, _, hasRemovedImg, hooks := st.controlsSnapshot()
		myui.Column().Style(style.Gap(6)).Children(func() {
			myui.Text(shareCardText(zh, "配图与相框", "Image & Frame")).Style(design.FontSans(), style.FontSize(12), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Ink))
			renderShareCardImageButtons(st, p, zh, cfg, hooks, updateCfg)
			renderShareCardExtremeRatioHint(p, zh, cfg, imgW, imgH)
			renderShareCardUndoImageStrip(st, p, zh, cfg, hasRemovedImg)
		})
	})
}

func renderShareCardImageButtons(
	st *Studio,
	p design.Palette,
	zh bool,
	cfg ShareCardConfig,
	hooks HostHooks,
	updateCfg func(func(*ShareCardConfig)),
) {
	myui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
		design.ActionButtonWithIcon("image", shareCardText(zh, "选择图片", "Pick Image"), design.ButtonSecondary, p).
			Label("share-card-pick-image").
			Style(style.Height(26), style.PaddingX(10)).
			OnClick(func() { pickShareCardImage(st, hooks) })
		if len(cfg.ImageRaw) == 0 {
			return
		}
		fitLabel := shareCardText(zh, "填充裁剪", "Fill (Cover)")
		if strings.EqualFold(cfg.ImageFit, ShareCardImageFitContain) {
			fitLabel = shareCardText(zh, "完整适配", "Fit (Contain)")
		}
		design.ActionButtonWithIcon("wbFit", fitLabel, design.ButtonSecondary, p).
			Label("share-image-fit-toggle").
			Style(style.Height(26), style.PaddingX(8)).
			OnClick(func() {
				updateCfg(toggleShareCardImageFit)
			})
		design.ActionButtonWithIcon("delete", shareCardText(zh, "移除图片", "Remove"), design.ButtonGhost, p).
			Label("share-card-clear-image").
			Style(style.Height(26), style.PaddingX(8)).
			OnClick(func() { removeShareCardImage(st, zh, hooks) })
	})
}

func toggleShareCardImageFit(c *ShareCardConfig) {
	if strings.EqualFold(c.ImageFit, ShareCardImageFitContain) {
		c.ImageFit = ShareCardImageFitCover
		return
	}
	c.ImageFit = ShareCardImageFitContain
}

func pickShareCardImage(st *Studio, hooks HostHooks) {
	if hooks.PickImageFile == nil {
		return
	}
	picked, err := hooks.PickImageFile("Select Image")
	if err != nil || strings.TrimSpace(picked) == "" {
		return
	}
	raw, err := os.ReadFile(picked)
	if err != nil || len(raw) == 0 {
		return
	}
	bmp, wPx, hPx := decodeShareCardImage(raw)
	if bmp == nil {
		return
	}
	st.mu.Lock()
	st.removedImg = nil
	st.cfg.ImageRaw = raw
	st.cfg.ImageName = filepath.Base(picked)
	st.cfg.ShowImage = true
	st.imgBmp = bmp
	st.imgW = wPx
	st.imgH = hPx
	st.mu.Unlock()
	st.rev.Update(func(v int) int { return v + 1 })
}

func removeShareCardImage(st *Studio, zh bool, hooks HostHooks) {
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
	st.removedImg = snap
	st.mu.Unlock()

	if hooks.NotifyUndo != nil {
		hooks.NotifyUndo(
			shareCardText(zh, "已移除图片", "Image removed"),
			shareCardText(zh, "点击撤销可恢复配图与水印设置", "Restore the removed image and watermark settings"),
			shareCardText(zh, "撤销", "Undo"),
			6*time.Second,
			func() { restoreShareCardRemovedImage(st, zh) },
		)
	}
	st.rev.Update(func(v int) int { return v + 1 })
}

func renderShareCardExtremeRatioHint(p design.Palette, zh bool, cfg ShareCardConfig, imgW, imgH int) {
	if len(cfg.ImageRaw) == 0 || imgW <= 0 || imgH <= 0 {
		return
	}
	ratio := float64(imgW) / float64(imgH)
	if (ratio <= 2.2 && ratio >= 0.45) || strings.EqualFold(cfg.ImageFit, ShareCardImageFitContain) {
		return
	}
	myui.Row().
		Label("share-extreme-ratio-hint").
		Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).
		Children(func() {
			design.Icon("info", 11, p.Muted)
			myui.Text(shareCardText(zh, "检测到超宽/超长图，可切换「完整适配」避免裁切", "Extreme aspect image detected — try Fit (Contain)")).Style(
				design.FontSans(),
				style.FontSize(10.5),
				style.TextColor(p.Muted),
			)
		})
}

func renderShareCardUndoImageStrip(st *Studio, p design.Palette, zh bool, cfg ShareCardConfig, hasRemovedImg bool) {
	if !hasRemovedImg || len(cfg.ImageRaw) > 0 {
		return
	}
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
			myui.Text(shareCardText(zh, "已移除配图", "Image removed")).Style(
				design.FontSans(),
				style.FontSize(11),
				style.TextColor(p.Muted),
			)
			design.ActionButtonWithIcon("undo", shareCardText(zh, "撤销", "Undo"), design.ButtonSecondary, p).
				Label("share-card-undo-image").
				Style(style.Height(22), style.PaddingX(8)).
				OnClick(func() { restoreShareCardRemovedImage(st, zh) })
		})
}

func renderShareCardWatermarkSection(
	st *Studio,
	p design.Palette,
	zh bool,
	updateCfg func(func(*ShareCardConfig)),
) {
	advOpenCond := func() bool {
		_ = st.rev.Get()
		_, _, _, _, _, advOpen, _, _ := st.controlsSnapshot()
		return advOpen
	}
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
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
				st.mu.Lock()
				st.advancedWatermarkOpen = !st.advancedWatermarkOpen
				st.mu.Unlock()
				st.rev.Update(func(v int) int { return v + 1 })
			}).
			Children(func() {
				myui.Text(shareCardText(zh, "高级水印微调", "Advanced Watermark")).Style(
					design.FontSans(),
					style.FontSize(11.5),
					style.FontWeight(design.FontWeightRegular),
					style.TextColor(p.Ink),
				)
				myui.Show(advOpenCond, func() {
					design.Icon("choose", 11, p.Muted)
				}, func() {
					design.Icon("expand", 11, p.Muted)
				})
			})
		myui.Show(advOpenCond, func() {
			renderShareCardWatermarkBody(st, p, zh, updateCfg)
		})
	})
}

func renderShareCardWatermarkBody(
	st *Studio,
	p design.Palette,
	zh bool,
	updateCfg func(func(*ShareCardConfig)),
) {
	myui.Column().
		Label("share-advanced-watermark-body").
		Style(style.Width(style.Percent(100)), style.Gap(6), style.Padding(4, 2, 2, 2)).
		Children(func() {
			myui.Dynamic(func() {
				_ = st.rev.Get()
				cfg, _, _, _, _, _, _, _ := st.controlsSnapshot()
				renderShareCardWatermarkToggles(p, zh, cfg, updateCfg)
			})
			capIn := design.BareInput(st.captionSig, p)
			capIn.Label("share-card-caption-input")
			capIn.Placeholder(shareCardText(zh, "自定义水印副标题（可选）", "Custom watermark subtitle (optional)"))
			capIn.Style(style.Width(style.Percent(100)), style.Height(28), style.FontSize(11.5))
		})
}

func renderShareCardWatermarkToggles(
	p design.Palette,
	zh bool,
	cfg ShareCardConfig,
	updateCfg func(func(*ShareCardConfig)),
) {
	myui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
		wmTone := design.ButtonSecondary
		if cfg.ShowWatermarkBar {
			wmTone = design.ButtonPrimary
		}
		design.ActionButton(shareCardText(zh, "底部水印条", "Watermark Bar"), wmTone, p).
			Label("share-watermark-toggle").
			Style(style.Height(24), style.PaddingX(8)).
			OnClick(func() {
				updateCfg(func(c *ShareCardConfig) { c.ShowWatermarkBar = !c.ShowWatermarkBar })
			})
		metaTone := design.ButtonSecondary
		if cfg.ShowMeta {
			metaTone = design.ButtonPrimary
		}
		design.ActionButton(shareCardText(zh, "来源参数", "Metadata"), metaTone, p).
			Label("share-meta-toggle").
			Style(style.Height(24), style.PaddingX(8)).
			OnClick(func() {
				updateCfg(func(c *ShareCardConfig) { c.ShowMeta = !c.ShowMeta })
			})
		if cfg.Style == ShareCardStyleCamera {
			frameLabel := shareCardText(zh, "暗色徕卡框", "Dark Frame")
			if cfg.CameraDarkFrame {
				frameLabel = shareCardText(zh, "经典白框", "White Frame")
			}
			design.ActionButton(frameLabel, design.ButtonSecondary, p).
				Label("share-camera-frame-toggle").
				Style(style.Height(24), style.PaddingX(8)).
				OnClick(func() {
					updateCfg(func(c *ShareCardConfig) { c.CameraDarkFrame = !c.CameraDarkFrame })
				})
		}
	})
}
