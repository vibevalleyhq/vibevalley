package sharecard

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

const shareCardModalLayerID = "global-share-card-studio-modal"

// HostHooks decouples Share Card Studio and Image Lightbox from any concrete shell or platform package.
type HostHooks struct {
	Layers             func() *design.LayerStack
	Locale             func() string
	HasLiveWindow      func() bool
	PostUI             func(func())
	Bump               func()
	WriteClipboardText func(string) error
	WriteClipboardPNG  func([]byte) error
	SaveFileAsync      func(title, defaultName string, onPicked func(string)) bool
	PickImageFile      func(title string) (string, error)
	OpenPath           func(string) error
	RevealPath         func(string) error
	NotifyInfo         func(title, body string)
	NotifyError        func(title, body string)
	NotifyUndo         func(title, body, undoLabel string, ttl time.Duration, onUndo func())
}

// Studio manages the interactive VibeValley Share Card Studio modal and offscreen PNG export.
type Studio struct {
	mu                    sync.Mutex
	hooks                 HostHooks
	open                  *myui.Signal[bool]
	rev                   *myui.Signal[int]
	textSig               *myui.Signal[string]
	captionSig            *myui.Signal[string]
	cfg                   ShareCardConfig
	imgBmp                *myui.Bitmap
	imgW, imgH            int
	exporting             bool
	notice                string
	advancedWatermarkOpen bool
	removedImg            *removedShareCardImage
	tasks                 *kitcore.TaskGroup
}

// NewStudio creates a standalone Share Card Studio instance bound to the provided host hooks.
func NewStudio(hooks HostHooks) *Studio {
	return &Studio{
		hooks:      hooks,
		open:       myui.NewSignal(false),
		rev:        myui.NewSignal(0),
		textSig:    myui.NewSignal(""),
		captionSig: myui.NewSignal(""),
		tasks:      kitcore.NewTaskGroup(context.Background()),
	}
}

// SetHooks replaces the host callbacks used by this Studio instance.
func (st *Studio) SetHooks(hooks HostHooks) {
	if st == nil {
		return
	}
	st.mu.Lock()
	st.hooks = hooks
	st.mu.Unlock()
}

func (st *Studio) getHooks() HostHooks {
	if st == nil {
		return HostHooks{}
	}
	st.mu.Lock()
	h := st.hooks
	st.mu.Unlock()
	return h
}

func (st *Studio) locale() string {
	h := st.getHooks()
	if h.Locale != nil {
		return h.Locale()
	}
	return "zh"
}

// Open opens the Share Card Studio modal with the given initial configuration.
func (st *Studio) Open(initial ShareCardConfig) {
	if st == nil {
		return
	}
	cfg := normalizeShareCardConfig(initial)
	cfg.ShowWatermarkBar = true
	cfg.ShowMeta = true
	cfg.ShowText = strings.TrimSpace(cfg.Text) != ""
	cfg.ShowImage = len(cfg.ImageRaw) > 0
	bmp, iw, ih := decodeShareCardImage(cfg.ImageRaw)

	st.mu.Lock()
	st.cfg = cfg
	st.imgBmp = bmp
	st.imgW = iw
	st.imgH = ih
	st.exporting = false
	st.notice = ""
	st.advancedWatermarkOpen = false
	st.removedImg = nil
	h := st.hooks
	st.mu.Unlock()

	st.textSig.Set(cfg.Text)
	st.captionSig.Set(cfg.CustomCaption)
	st.open.Set(true)
	st.rev.Update(func(v int) int { return v + 1 })

	if h.Layers != nil {
		if layers := h.Layers(); layers != nil {
			layers.Push(design.LayerEntry{
				ID:             shareCardModalLayerID,
				Kind:           design.LayerModal,
				CloseOnEscape:  true,
				CloseOnOutside: true,
				OnDismiss:      func() { st.CloseModal() },
			})
		}
	}
	if h.Bump != nil {
		h.Bump()
	}
}

// OpenImage opens the Share Card Studio modal preconfigured for a watermarked image share card.
func (st *Studio) OpenImage(raw []byte, alt, source, model string) {
	st.Open(ShareCardConfig{
		ImageRaw:      raw,
		ImageName:     alt,
		CustomCaption: alt,
		SourceLabel:   source,
		ModelLabel:    model,
		Style:         ShareCardStyleCamera,
	})
}

// CloseModal dismisses the Share Card Studio modal if open.
func (st *Studio) CloseModal() {
	if st == nil {
		return
	}
	st.open.Set(false)
	h := st.getHooks()
	if h.Layers != nil {
		if layers := h.Layers(); layers != nil {
			layers.DismissByID(shareCardModalLayerID)
		}
	}
	if h.Bump != nil {
		h.Bump()
	}
}

// Close shuts down background export tasks owned by this Studio.
func (st *Studio) Close() {
	if st == nil {
		return
	}
	st.open.Set(false)
	st.mu.Lock()
	tg := st.tasks
	st.tasks = nil
	st.mu.Unlock()
	if tg != nil {
		_ = tg.Shutdown(time.Second)
	}
}

func (st *Studio) currentConfigLocked() ShareCardConfig {
	cfg := st.cfg
	if st.textSig != nil {
		cfg.Text = st.textSig.Peek()
	}
	if st.captionSig != nil {
		cfg.CustomCaption = st.captionSig.Peek()
	}
	return normalizeShareCardConfig(cfg)
}

func (st *Studio) setExportResult(notice string, isErr bool, h HostHooks) {
	st.mu.Lock()
	st.exporting = false
	st.notice = notice
	st.mu.Unlock()
	st.rev.Update(func(v int) int { return v + 1 })
	if notice != "" {
		if isErr && h.NotifyError != nil {
			h.NotifyError("VibeValley", notice)
		} else if !isErr && h.NotifyInfo != nil {
			h.NotifyInfo("VibeValley", notice)
		}
	}
	if h.Bump != nil {
		h.Bump()
	}
}

func (st *Studio) runExportPNG(saveToDisk bool) {
	if st == nil {
		return
	}
	st.mu.Lock()
	if st.exporting {
		st.mu.Unlock()
		return
	}
	cfg := st.currentConfigLocked()
	st.exporting = true
	st.notice = ""
	h := st.hooks
	tg := st.tasks
	st.mu.Unlock()
	st.rev.Update(func(v int) int { return v + 1 })

	zh := !strings.HasPrefix(strings.ToLower(st.locale()), "en")
	finish := func(pngBytes []byte, pxW, pxH int, err error) {
		if err != nil {
			st.setExportResult(err.Error(), true, h)
			return
		}
		if saveToDisk {
			defaultName := fmt.Sprintf("vibevalley-share-%s.png", time.Now().Format("20060102-150405"))
			if h.SaveFileAsync == nil {
				st.setExportResult("", false, h)
				return
			}
			handled := h.SaveFileAsync("Save VibeValley Share Card", defaultName, func(outPath string) {
				trimmed := strings.TrimSpace(outPath)
				if trimmed == "" {
					st.setExportResult("", false, h)
					return
				}
				if writeErr := os.WriteFile(trimmed, pngBytes, 0o644); writeErr != nil {
					st.setExportResult(writeErr.Error(), true, h)
					return
				}
				var msg string
				if zh {
					msg = fmt.Sprintf("已保存 %s (%d×%d)", filepath.Base(trimmed), pxW, pxH)
				} else {
					msg = fmt.Sprintf("Saved %s (%d×%d)", filepath.Base(trimmed), pxW, pxH)
				}
				st.setExportResult(msg, false, h)
			})
			if !handled {
				st.setExportResult("", false, h)
			}
			return
		}
		if h.WriteClipboardPNG == nil {
			st.setExportResult("", false, h)
			return
		}
		if clipErr := h.WriteClipboardPNG(pngBytes); clipErr != nil {
			st.setExportResult(clipErr.Error(), true, h)
			return
		}
		var msg string
		if zh {
			msg = fmt.Sprintf("已复制高清分享卡片到剪贴板 (%d×%d)", pxW, pxH)
		} else {
			msg = fmt.Sprintf("Copied Retina PNG to clipboard (%d×%d)", pxW, pxH)
		}
		st.setExportResult(msg, false, h)
	}

	if h.HasLiveWindow == nil || !h.HasLiveWindow() || tg == nil {
		raw, pxW, pxH, err := RenderShareCardPNG(cfg)
		finish(raw, pxW, pxH, err)
		return
	}
	_ = tg.Go("share-card-export", func(_ context.Context) {
		raw, pxW, pxH, err := RenderShareCardPNG(cfg)
		finish(raw, pxW, pxH, err)
	})
}

func (st *Studio) previewSnapshot(curText, curCaption string) (ShareCardConfig, *myui.Bitmap, int, int) {
	st.mu.Lock()
	cfg := st.cfg
	cfg.Text = curText
	cfg.CustomCaption = curCaption
	cfg = normalizeShareCardConfig(cfg)
	bmp := st.imgBmp
	iw, ih := st.imgW, st.imgH
	st.mu.Unlock()
	return cfg, bmp, iw, ih
}

func (st *Studio) controlsSnapshot() (cfg ShareCardConfig, imgW, imgH int, exporting bool, notice string, advOpen, hasRemovedImg bool, hooks HostHooks) {
	st.mu.Lock()
	cfg = normalizeShareCardConfig(st.cfg)
	imgW, imgH = st.imgW, st.imgH
	exporting = st.exporting
	notice = st.notice
	advOpen = st.advancedWatermarkOpen
	hasRemovedImg = st.removedImg != nil
	hooks = st.hooks
	st.mu.Unlock()
	return
}

// RenderModal renders the interactive Share Card Studio modal when open.
func (st *Studio) RenderModal(p design.Palette) {
	if st == nil {
		return
	}
	myui.Show(st.open, func() {
		zh := !strings.HasPrefix(strings.ToLower(st.locale()), "en")
		t := func(cn, en string) string {
			if zh {
				return cn
			}
			return en
		}

		updateCfg := func(fn func(*ShareCardConfig)) {
			st.mu.Lock()
			fn(&st.cfg)
			st.mu.Unlock()
			st.rev.Update(func(v int) int { return v + 1 })
		}

		st.registerShortcuts(updateCfg)

		// Backdrop + centered Studio Dialog
		myui.Box().
			Label("share-card-studio-backdrop").
			Style(
				style.Position(style.Absolute),
				style.Top(0),
				style.Left(0),
				style.Right(0),
				style.Bottom(0),
				style.ZIndex(900),
				style.Background(style.RGBA(12, 12, 18, 0.54)),
				style.Align(style.Center),
				style.Justify(style.Center),
				style.Padding(28),
			).
			Children(func() {
				myui.Column().
					Label("share-card-studio-modal").
					Focusable().
					OnKey(func(ev myui.KeyEvent) bool {
						return st.handleKey(ev, updateCfg)
					}).
					Style(
						style.Width(960),
						style.MaxWidth(style.Percent(100)),
						style.Height(660),
						style.MaxHeight(style.Percent(100)),
						style.Radius(14),
						style.Background(p.Elevated),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Overflow(style.Clip),
						style.Shadow(style.BoxShadow{X: 0, Y: 18, Blur: 42, Color: style.RGBA(0, 0, 0, 0.28)}),
					).
					Children(func() {
						// Header bar with #105 one-click scene presets
						myui.Row().
							Style(
								style.Width(style.Percent(100)),
								style.Height(46),
								style.Padding(0, 16, 0, 18),
								style.Align(style.Center),
								style.Justify(style.SpaceBetween),
								style.Gap(12),
							).
							Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
									design.Icon("wbCard", 16, p.Accent)
									myui.Text(t("VibeValley 分享卡片工坊", "VibeValley Share Card Studio")).Style(
										design.FontSans(),
										style.FontSize(14),
										style.FontWeight(design.FontWeightMedium),
										style.TextColor(p.Ink),
									)
								})
								myui.Dynamic(func() {
									_ = st.rev.Get()
									cfg, _, _, _, _, _, _, _ := st.controlsSnapshot()
									renderShareCardPresetStrip(p, cfg, zh, updateCfg)
								})
								design.CompactIconButton("close", locales.CommonClose(), design.CompactToneDefault, p).
									Label("share-card-close").
									OnClick(func() { st.CloseModal() })
							})
						myui.Box().Style(style.Width(style.Percent(100)), style.Height(1), style.Background(p.Line))

						// Body: Left preview stage + Right control panel
						myui.Row().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100))).Children(func() {
							// Scale only the painted preview. Keep line breaks and the export canvas identical.
							stage := myui.Box().Label("share-card-preview-stage").Style(
								style.Grow(1), style.MinWidth(0), style.Height(style.Percent(100)),
								style.Position(style.Relative), style.Overflow(style.Clip), style.Background(p.Side),
							)
							size := stage.Size()
							stage.Children(func() {
								myui.Dynamic(func() {
									_ = st.rev.Get()
									cfg, bmp, iw, ih := st.previewSnapshot(st.textSig.Get(), st.captionSig.Get())
									w, h := shareCardCanvasSize(cfg, iw, ih)
									var body cardBodyMetrics
									myui.Box().Label("share-card-preview-canvas").Style(
										style.Position(style.Absolute), style.Width(w), style.Height(h),
										style.Top(style.Percent(50)), style.Left(style.Percent(50)), style.TranslatePercent(-50, -50), style.MarginTop(-16),
										style.Scale(func() float32 {
											area := size.Get()
											return max(0, min(1, (area.Width-32)/float32(w), (area.Height-64)/float32(h)))
										}),
									).Children(func() {
										renderShareCard(cfg, bmp, iw, ih, &body)
									})
									if body.size != nil {
										renderShareOverflow(p, cfg.Text, body)
									}
								})
							})
							myui.Box().Style(style.Width(1), style.Height(style.Percent(100)), style.Background(p.Line))

							// Right controls panel
							myui.Box().
								Style(
									style.Width(320),
									style.NoShrink(true),
									style.Height(style.Percent(100)),
									style.Background(p.Elevated),
								).
								Children(func() {
									design.ScrollContainer(p, func() {
										st.renderRightControls(p, zh, updateCfg)
									})
								})
						})
					})
			})
	})
}

// Expansion shows the unabridged input without changing the exported card.
func renderShareOverflow(p design.Palette, text string, body cardBodyMetrics) {
	expanded := myui.NewSignal(false)
	myui.Dynamic(func() {
		n := body.hiddenLines(text)
		if n <= 0 {
			return
		}
		label := locales.NotesShareExpand()
		if expanded.Get() {
			label = locales.NotesShareCollapse()
			renderShareOriginal(p, text)
		}

		myui.Row().Label("share-card-overflow").Style(style.Position(style.Absolute), style.Left(0), style.Bottom(8), style.Width(style.Percent(100)), style.Justify(style.Center), style.Align(style.Center), style.Gap(8)).Children(func() {
			design.Text(locales.NotesShareHidden(strconv.Itoa(n)), design.RoleCaption, p)
			design.ActionButton(label, design.ButtonSecondary, p).Label("share-card-expand").OnClick(func() { expanded.Set(!expanded.Peek()) })
		})
	})
}

func renderShareOriginal(p design.Palette, text string) {
	myui.Column().Label("share-card-full-text").Style(style.Position(style.Absolute), style.Top(12), style.Left(12), style.Right(12), style.Bottom(48), style.Padding(18), style.Overflow(style.Scroll), style.Background(p.Page), style.Radius(10)).Children(func() {
		design.Text(locales.NotesShareOriginal(), design.RoleHeading, p)
		design.Text(text, design.RoleBody, p, style.LineHeight(1.5), style.NoShrink(true))
	})
}
