package views

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

const shareCardModalLayerID = "global-share-card-studio-modal"

type shareCardStudioState struct {
	mu         sync.Mutex
	open       *myui.Signal[bool]
	rev        *myui.Signal[int]
	textSig    *myui.Signal[string]
	captionSig *myui.Signal[string]
	cfg        ShareCardConfig
	imgBmp     *myui.Bitmap
	imgW, imgH int
	exporting  bool
	notice     string
	tasks      *kitcore.TaskGroup
}

var (
	shareStudioMu   sync.Mutex
	shareStudioBySh = make(map[*shell.Shell]*shareCardStudioState)
)

func shareStudioFor(s *shell.Shell) *shareCardStudioState {
	shareStudioMu.Lock()
	defer shareStudioMu.Unlock()
	if st, ok := shareStudioBySh[s]; ok {
		return st
	}
	st := &shareCardStudioState{
		open:       myui.NewSignal(false),
		rev:        myui.NewSignal(0),
		textSig:    myui.NewSignal(""),
		captionSig: myui.NewSignal(""),
		tasks:      kitcore.NewTaskGroup(context.Background()),
	}
	if s != nil {
		shareStudioBySh[s] = st
	}
	return st
}

// extractSelectedText reads the currently highlighted text inside a Selectable container.
func extractSelectedText(el myui.Element) string {
	parts := el.SelectedTexts()
	if len(parts) == 0 {
		return ""
	}
	var out []string
	for _, part := range parts {
		rs := []rune(part.Text)
		start := max(0, min(part.Start, len(rs)))
		end := max(start, min(part.End, len(rs)))
		if end > start {
			out = append(out, string(rs[start:end]))
		}
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func shareMenuLabel(s *shell.Shell) string {
	if s != nil && s.Locale == protocol.LocaleEn {
		return "Create VibeValley Share Card…"
	}
	return "生成 VibeValley 分享卡片…"
}

func shareImageMenuLabel(s *shell.Shell) string {
	if s != nil && s.Locale == protocol.LocaleEn {
		return "Create Watermark Share Card…"
	}
	return "生成 VibeValley 水印分享卡片…"
}

// attachShareContextMenu attaches a right-click menu with native EditItems + "Create VibeValley Share Card…".
func attachShareContextMenu(el myui.Element, s *shell.Shell, reqFn func(selectedText string) ShareCardConfig) {
	if s == nil || reqFn == nil {
		return
	}
	el.ContextMenu(func(m *myui.Menu) {
		m.EditItems()
		m.Separator()
		m.Item(shareMenuLabel(s)).OnClick(func() {
			cfg := reqFn(extractSelectedText(el))
			openShareCardStudio(s, cfg)
		})
	})
}

func openShareCardStudio(s *shell.Shell, initial ShareCardConfig) {
	if s == nil {
		return
	}
	st := shareStudioFor(s)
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
	st.mu.Unlock()

	st.textSig.Set(cfg.Text)
	st.captionSig.Set(cfg.CustomCaption)
	resetShareCardStudioUX(st, cfg)
	st.open.Set(true)
	st.rev.Update(func(v int) int { return v + 1 })

	if s.Env != nil && s.Env.Layers != nil {
		s.Env.Layers.Push(components.LayerEntry{
			ID:             shareCardModalLayerID,
			Kind:           components.LayerModal,
			CloseOnEscape:  true,
			CloseOnOutside: true,
			OnDismiss:      func() { closeShareCardStudio(s) },
		})
	}
	s.Bump()
}

func closeShareCardStudio(s *shell.Shell) {
	if s == nil {
		return
	}
	st := shareStudioFor(s)
	st.open.Set(false)
	if s.Env != nil && s.Env.Layers != nil {
		s.Env.Layers.DismissByID(shareCardModalLayerID)
	}
	s.Bump()
}

func buildChatMessageShareConfig(
	opts ChatFeedOptions,
	ev protocol.SessionEvent,
	selectedText string,
	imageRaw []byte,
	imageName string,
) ShareCardConfig {
	text := strings.TrimSpace(selectedText)
	if text == "" {
		text = strings.TrimSpace(ev.Text)
	}
	source := ""
	if opts.Repo != nil {
		source = opts.Repo.Name
	}
	author := "User"
	model := ""
	if ev.Type != protocol.SessionEventTypeUserMessage {
		author = RuntimeDisplayName(nil, opts.ActiveRuntime)
		model = RuntimeDisplayName(nil, opts.ActiveRuntime)
	}
	ts := ""
	if ev.Time > 0 {
		ts = time.UnixMilli(ev.Time).Format("2006.01.02 15:04")
	}
	return InferShareCardContext(ShareCardConfig{
		Text:        text,
		ImageRaw:    imageRaw,
		ImageName:   imageName,
		SourceLabel: source,
		AuthorLabel: author,
		ModelLabel:  model,
		Timestamp:   ts,
	}, opts.Repo, opts.ActiveRuntime)
}

func attachChatMessageShare(el myui.Element, s *shell.Shell, st *projectsViewState, opts ChatFeedOptions, ev protocol.SessionEvent) {
	attachShareContextMenu(el, s, func(selected string) ShareCardConfig {
		var imgRaw []byte
		var imgName string
		if ev.Attachments != nil {
			for _, id := range *ev.Attachments {
				if cached := st.cachedAttachmentImage(id); cached != nil && len(cached.Raw) > 0 {
					imgRaw = cached.Raw
					imgName = cached.Name
					break
				}
			}
		}
		return buildChatMessageShareConfig(opts, ev, selected, imgRaw, imgName)
	})
}

func attachImageWatermarkShareMenu(el myui.Element, s *shell.Shell, rawBytes []byte, name, source, model string) {
	if s == nil || len(rawBytes) == 0 {
		return
	}
	el.ContextMenu(func(m *myui.Menu) {
		m.Item(shareImageMenuLabel(s)).OnClick(func() {
			openShareCardStudio(s, ShareCardConfig{
				ImageRaw:    rawBytes,
				ImageName:   name,
				SourceLabel: source,
				ModelLabel:  model,
				Style:       ShareCardStyleCamera,
			})
		})
		m.Item(locales.ChatCopy()).OnClick(func() {
			_ = platform.ClipboardWriteImage(rawBytes)
		})
	})
}

func repoNameOf(repo *projectRepoEntry) string {
	if repo == nil {
		return ""
	}
	return repo.Name
}

func openMarkdownImageShare(s *shell.Shell, raw []byte, alt, source, model string) {
	openShareCardStudio(s, ShareCardConfig{
		ImageRaw:      raw,
		ImageName:     alt,
		CustomCaption: alt,
		SourceLabel:   source,
		ModelLabel:    model,
		Style:         ShareCardStyleCamera,
	})
}

func attachChannelMessageShare(el myui.Element, s *shell.Shell, msg channelMsgView) {
	attachShareContextMenu(el, s, func(selected string) ShareCardConfig {
		text := strings.TrimSpace(selected)
		if text == "" {
			text = strings.TrimSpace(msg.Text)
		}
		ts := ""
		if msg.At > 0 {
			ts = time.UnixMilli(msg.At).Format("2006.01.02 15:04")
		}
		src := "#" + msg.ChannelID
		if msg.ChannelID == "" {
			src = "Channels"
		}
		return ShareCardConfig{
			Text:        text,
			SourceLabel: src,
			AuthorLabel: msg.Author,
			Timestamp:   ts,
		}
	})
}

func (st *shareCardStudioState) currentConfigLocked() ShareCardConfig {
	cfg := st.cfg
	if st.textSig != nil {
		cfg.Text = st.textSig.Peek()
	}
	if st.captionSig != nil {
		cfg.CustomCaption = st.captionSig.Peek()
	}
	return normalizeShareCardConfig(cfg)
}

func (st *shareCardStudioState) runExportPNG(s *shell.Shell, saveToDisk bool) {
	st.mu.Lock()
	if st.exporting {
		st.mu.Unlock()
		return
	}
	cfg := st.currentConfigLocked()
	st.exporting = true
	st.notice = ""
	st.mu.Unlock()
	st.rev.Update(func(v int) int { return v + 1 })

	zh := s == nil || s.Locale != protocol.LocaleEn
	finish := func(pngBytes []byte, pxW, pxH int, err error) {
		var notice string
		if err != nil {
			notice = err.Error()
		} else if saveToDisk {
			defaultName := fmt.Sprintf("vibevalley-share-%s.png", time.Now().Format("20060102-150405"))
			outPath, dlgErr := platform.SaveFileDialog("Save VibeValley Share Card", defaultName)
			if dlgErr != nil {
				notice = dlgErr.Error()
			} else if strings.TrimSpace(outPath) != "" {
				if writeErr := os.WriteFile(outPath, pngBytes, 0o644); writeErr != nil {
					notice = writeErr.Error()
				} else if zh {
					notice = fmt.Sprintf("已保存 %s (%d×%d)", filepath.Base(outPath), pxW, pxH)
				} else {
					notice = fmt.Sprintf("Saved %s (%d×%d)", filepath.Base(outPath), pxW, pxH)
				}
			}
		} else {
			if clipErr := platform.ClipboardWriteImage(pngBytes); clipErr != nil {
				notice = clipErr.Error()
			} else if zh {
				notice = fmt.Sprintf("已复制高清分享卡片到剪贴板 (%d×%d)", pxW, pxH)
			} else {
				notice = fmt.Sprintf("Copied Retina PNG to clipboard (%d×%d)", pxW, pxH)
			}
		}
		st.mu.Lock()
		st.exporting = false
		st.notice = notice
		st.mu.Unlock()
		st.rev.Update(func(v int) int { return v + 1 })
		if s != nil {
			if notice != "" && s.Toasts != nil {
				s.Toasts.Push(time.Now(), "VibeValley", notice, components.TagToneOk, 3*time.Second)
			}
			s.WakeFromBackground()
		}
	}

	if !platform.IsAppRunning() {
		raw, pxW, pxH, err := RenderShareCardPNG(cfg)
		finish(raw, pxW, pxH, err)
		return
	}
	st.tasks.Go("share-card-export", func(_ context.Context) {
		raw, pxW, pxH, err := RenderShareCardPNG(cfg)
		finish(raw, pxW, pxH, err)
	})
}

func renderShareCardStudioModal(s *shell.Shell, p components.Palette) {
	if s == nil {
		return
	}
	st := shareStudioFor(s)
	myui.Dynamic(func() {
		if !st.open.Get() {
			return
		}
		_ = st.rev.Get()
		curText := st.textSig.Get()
		curCaption := st.captionSig.Get()

		st.mu.Lock()
		cfg := st.cfg
		cfg.Text = curText
		cfg.CustomCaption = curCaption
		cfg = normalizeShareCardConfig(cfg)
		imgBmp := st.imgBmp
		imgW, imgH := st.imgW, st.imgH
		exporting := st.exporting
		notice := st.notice
		st.mu.Unlock()

		zh := s.Locale != protocol.LocaleEn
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

		registerShareCardStudioShortcuts(s, st, updateCfg)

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
						return handleShareCardStudioKey(ev, s, st, updateCfg)
					}).
					Style(
						style.Width(960),
						style.MaxWidth(960),
						style.Height(660),
						style.MaxHeight(680),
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
									components.Icon("wbCard", 16, p.Accent)
									myui.Text(t("VibeValley 分享卡片工坊", "VibeValley Share Card Studio")).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(14),
										style.FontWeight(600),
										style.TextColor(p.Ink),
									)
								})
								renderShareCardPresetStrip(p, cfg, zh, updateCfg)
								components.CompactIconButton("close", locales.CommonClose(), components.CompactToneDefault, p).
									Label("share-card-close").
									OnClick(func() { closeShareCardStudio(s) })
							})
						myui.Box().Style(style.Width(style.Percent(100)), style.Height(1), style.Background(p.Line))

						// Body: Left preview stage + Right control panel
						myui.Row().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100))).Children(func() {
							// Left live preview stage
							myui.Box().
								Label("share-card-preview-stage").
								Style(
									style.Grow(1),
									style.MinWidth(0),
									style.Height(style.Percent(100)),
									style.Background(p.Side),
								).
								Children(func() {
									components.ScrollContainer(p, func() {
										myui.Column().
											Style(
												style.Width(style.Percent(100)),
												style.Padding(24),
												style.Align(style.Center),
												style.Justify(style.Center),
											).
											Children(func() {
												RenderShareCardView(cfg, imgBmp, imgW, imgH)
											})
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
									components.ScrollContainer(p, func() {
										renderShareCardRightControls(s, st, p, cfg, imgW, imgH, exporting, notice, zh, updateCfg)
									})
								})
						})
					})
			})
	})
}
