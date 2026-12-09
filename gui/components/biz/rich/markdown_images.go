package rich

import (
	"os"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

func renderResolvedLocalImageEntry(
	p components.Palette,
	alt, fallbackRaw string,
	entry cachedLocalImage,
	onImageCopy func(raw []byte),
	onImageShare func(raw []byte, alt string),
	onLinkPress func(VvLinkPressEvent),
	width float32,
) {
	if entry.status != localImgReady || entry.src == nil {
		rawLabel := entry.path
		if rawLabel == "" {
			rawLabel = fallbackRaw
		}
		renderMissingImageBadge(p, alt, rawLabel)
		return
	}
	pw, ph := ClampPreviewSize(entry.w, entry.h, entry.hasDims)
	if pw > width {
		scale := width / pw
		pw = width
		ph *= scale
	}
	imgPath := entry.path
	imgSrc := entry.src
	renderActions := func() {
		myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
			if onImageShare != nil {
				myui.Box().Style(
					style.Radius(6),
					style.Background(p.Elevated.Alpha(0.92)),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).Children(func() {
					components.CompactIconButton("upload", "Share Card", components.CompactToneDefault, p).
						Label("md-image-share").
						OnClick(func() {
							if raw, err := os.ReadFile(imgPath); err == nil && len(raw) > 0 {
								onImageShare(raw, alt)
							}
						})
				})
			}
			if onImageCopy != nil {
				myui.Box().Style(
					style.Radius(6),
					style.Background(p.Elevated.Alpha(0.92)),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).Children(func() {
					components.CompactIconButton("copy", locales.ChatCopy(), components.CompactToneDefault, p).
						Label("md-image-copy").
						OnClick(func() {
							if raw, err := os.ReadFile(imgPath); err == nil && len(raw) > 0 {
								onImageCopy(raw)
							}
						})
				})
			}
		})
	}
	attachMenu := func(el myui.Element) {
		if onImageCopy == nil && onImageShare == nil {
			return
		}
		el.ContextMenu(func(m *myui.Menu) {
			if onImageShare != nil {
				m.Item("生成 VibeValley 水印分享卡片…").OnClick(func() {
					if raw, err := os.ReadFile(imgPath); err == nil && len(raw) > 0 {
						onImageShare(raw, alt)
					}
				})
			}
			if onImageCopy != nil {
				m.Item(locales.ChatCopy()).OnClick(func() {
					if raw, err := os.ReadFile(imgPath); err == nil && len(raw) > 0 {
						onImageCopy(raw)
					}
				})
			}
		})
	}
	openInlineImg := func() {
		if onLinkPress != nil && imgPath != "" {
			norm := strings.ReplaceAll(imgPath, "\\", "/")
			if !strings.HasPrefix(norm, "/") {
				norm = "/" + norm
			}
			onLinkPress(VvLinkPressEvent{URL: "file://" + norm})
		}
	}
	hasActions := onImageCopy != nil || onImageShare != nil
	if hasActions && (pw < 48 || ph < 36) {
		myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
			imgBox := myui.Box().Style(
				style.Radius(8),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
				style.Background(p.Side),
				style.Overflow(style.Clip),
			).Children(func() {
				imgEl := myui.Image(func() myui.ImageSource { return imgSrc }).Style(style.Width(pw), style.Height(ph))
				if onLinkPress != nil {
					imgEl.Style(style.Cursor(style.CursorPointer)).OnClick(openInlineImg)
				}
			})
			attachMenu(imgBox)
			renderActions()
		})
		return
	}
	imgBox := myui.Box().Style(
		style.Position(style.Relative),
		style.Width(pw),
		style.Height(ph),
		style.Radius(8),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Background(p.Side),
		style.Overflow(style.Clip),
	).Children(func() {
		imgEl := myui.Image(func() myui.ImageSource { return imgSrc }).Style(style.Width(pw), style.Height(ph))
		if onLinkPress != nil {
			imgEl.Style(style.Cursor(style.CursorPointer)).OnClick(openInlineImg)
		}
		if hasActions {
			myui.Box().Style(
				style.Position(style.Absolute),
				style.Top(6),
				style.Right(6),
				style.ZIndex(5),
			).Children(renderActions)
		}
	})
	attachMenu(imgBox)
}

func renderLocalImagePlaceholder(p components.Palette, alt string) {
	label := strings.TrimSpace(alt)
	if label == "" {
		label = "Loading image…"
	}
	myui.Row().Style(
		style.Gap(8),
		style.Align(style.Center),
		style.PaddingX(12),
		style.PaddingY(8),
		style.Radius(8),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	).Children(func() {
		components.PillBadge("IMG", p)
		myui.Text(label).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(12),
			style.TextColor(p.Muted),
		)
	})
}
