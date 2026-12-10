package sharecard

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/locales"
)

const imageLightboxModalID = "global-image-lightbox"

// Lightbox manages the in-app Paper image lightbox modal.
type Lightbox struct {
	// OnShareImage is invoked when the user clicks "Create Watermark Share Card…" inside the lightbox.
	OnShareImage func(raw []byte, alt, source, model string)

	mu       sync.Mutex
	hooks    HostHooks
	open     *myui.Signal[bool]
	rev      *myui.Signal[int]
	tasks    *kitcore.TaskGroup
	filePath string
	title    string
	rawBytes []byte
	imgSrc   myui.ImageSource
	imgW     float32
	imgH     float32
	hasDims  bool
	loading  bool
	errMsg   string
}

// NewLightbox creates a standalone Image Lightbox instance bound to the provided host hooks.
func NewLightbox(hooks HostHooks) *Lightbox {
	return &Lightbox{
		hooks: hooks,
		open:  myui.NewSignal(false),
		rev:   myui.NewSignal(0),
		tasks: kitcore.NewTaskGroup(context.Background()),
	}
}

// SetHooks replaces the host callbacks used by this Lightbox instance.
func (lb *Lightbox) SetHooks(hooks HostHooks) {
	if lb == nil {
		return
	}
	lb.mu.Lock()
	lb.hooks = hooks
	lb.mu.Unlock()
}

func (lb *Lightbox) getHooks() HostHooks {
	if lb == nil {
		return HostHooks{}
	}
	lb.mu.Lock()
	h := lb.hooks
	lb.mu.Unlock()
	return h
}

func shareImageMenuLabel(loc protocol.Locale) string {
	if loc == protocol.LocaleEn {
		return "Create Watermark Share Card…"
	}
	return "生成 VibeValley 水印分享卡片…"
}

// IsOpen reports whether the Paper image lightbox dialog is open and returns the active file path.
func (lb *Lightbox) IsOpen() (bool, string) {
	if lb == nil {
		return false, ""
	}
	lb.mu.Lock()
	path := lb.filePath
	lb.mu.Unlock()
	return lb.open.Peek(), path
}

// CloseModal dismisses the image lightbox modal if open.
func (lb *Lightbox) CloseModal() {
	if lb == nil {
		return
	}
	lb.open.Set(false)
	h := lb.getHooks()
	if h.Layers != nil {
		if layers := h.Layers(); layers != nil {
			layers.DismissByID(imageLightboxModalID)
		}
	}
	if h.Bump != nil {
		h.Bump()
	}
}

// Close shuts down background decode tasks owned by this Lightbox.
func (lb *Lightbox) Close() {
	if lb == nil {
		return
	}
	lb.open.Set(false)
	lb.mu.Lock()
	tg := lb.tasks
	lb.tasks = nil
	lb.mu.Unlock()
	if tg != nil {
		_ = tg.Shutdown(time.Second)
	}
}

// Open opens the image lightbox for filePath with an optional display title.
func (lb *Lightbox) Open(filePath, title string) {
	if lb == nil {
		return
	}
	cleanPath := strings.TrimSpace(filePath)
	if cleanPath == "" {
		return
	}
	cleanTitle := strings.TrimSpace(title)
	if cleanTitle == "" {
		cleanTitle = filepath.Base(cleanPath)
	}

	lb.mu.Lock()
	lb.filePath = cleanPath
	lb.title = cleanTitle
	lb.rawBytes = nil
	lb.imgSrc = nil
	lb.imgW, lb.imgH = 0, 0
	lb.hasDims = false
	lb.loading = true
	lb.errMsg = ""
	h := lb.hooks
	tg := lb.tasks
	lb.mu.Unlock()

	lb.open.Set(true)
	lb.rev.Update(func(v int) int { return v + 1 })
	if h.Bump != nil {
		h.Bump()
	}

	applyLoaded := func(raw []byte, src myui.ImageSource, w, hPx float32, hasDims bool, errStr string) {
		lb.mu.Lock()
		if lb.filePath == cleanPath {
			lb.rawBytes = raw
			lb.imgSrc = src
			lb.imgW = w
			lb.imgH = hPx
			lb.hasDims = hasDims
			lb.loading = false
			lb.errMsg = errStr
		}
		lb.mu.Unlock()
		lb.rev.Update(func(v int) int { return v + 1 })
		if h.Bump != nil {
			h.Bump()
		}
	}

	loadFn := func() ([]byte, myui.ImageSource, float32, float32, bool, string) {
		raw, err := os.ReadFile(cleanPath)
		if err != nil {
			return nil, nil, 0, 0, false, err.Error()
		}
		src, decErr := myui.DecodeImage(raw)
		if decErr != nil || src == nil {
			errText := locales.WebBaseRichImageMissing()
			if decErr != nil {
				errText = decErr.Error()
			}
			return raw, nil, 0, 0, false, errText
		}
		w, hPx, hasDims := lightboxImageDims(src)
		return raw, src, w, hPx, hasDims, ""
	}

	// Headless ui.NewTester tests run without a live platform window;
	// decode synchronously on the test thread so single-frame assertions are deterministic.
	if h.HasLiveWindow == nil || !h.HasLiveWindow() || tg == nil {
		raw, src, w, hPx, hasDims, errStr := loadFn()
		applyLoaded(raw, src, w, hPx, hasDims, errStr)
		return
	}

	_ = tg.Go("lightbox-decode-image", func(_ context.Context) {
		raw, src, w, hPx, hasDims, errStr := loadFn()
		if h.PostUI != nil {
			h.PostUI(func() {
				applyLoaded(raw, src, w, hPx, hasDims, errStr)
			})
			return
		}
		applyLoaded(raw, src, w, hPx, hasDims, errStr)
	})
}

func lightboxImageDims(src myui.ImageSource) (float32, float32, bool) {
	switch v := src.(type) {
	case *myui.Bitmap:
		w, h := v.Size()
		if w > 0 && h > 0 {
			return float32(w), float32(h), true
		}
	case *myui.SVG:
		w, h := v.Size()
		if w > 0 && h > 0 {
			return w, h, true
		}
	}
	return 0, 0, false
}

func fitLightboxDimensions(nw, nh float32, hasDims bool, maxW, maxH float32) (float32, float32) {
	if !hasDims || nw <= 0 || nh <= 0 {
		return min(560, maxW), min(380, maxH)
	}
	scale := min(min(maxW/nw, maxH/nh), float32(1.0))
	w := max(72, float32(math.Round(float64(nw*scale))))
	h := max(72, float32(math.Round(float64(nh*scale))))
	return w, h
}

// RenderModal renders the Paper image lightbox modal when open.
func (lb *Lightbox) RenderModal(p design.Palette) {
	if lb == nil {
		return
	}
	lb.mu.Lock()
	title := lb.title
	hooks := lb.hooks
	lb.mu.Unlock()
	if title == "" {
		title = locales.BoardMediaPreview()
	}
	loc := protocol.LocaleZh
	if hooks.Locale != nil {
		loc = hooks.Locale()
	}

	design.Dialog(lb.open, design.DialogOptions{
		ID:         imageLightboxModalID,
		Title:      title,
		CloseLabel: locales.CommonClose(),
		Width:      860,
		Body: func() {
			myui.Dynamic(func() {
				_ = lb.rev.Get()
				lb.mu.Lock()
				filePath := lb.filePath
				titleCur := lb.title
				rawBytes := lb.rawBytes
				imgSrc := lb.imgSrc
				imgW, imgH := lb.imgW, lb.imgH
				hasDims := lb.hasDims
				loading := lb.loading
				errMsg := lb.errMsg
				lb.mu.Unlock()

				metaParts := make([]string, 0, 2)
				if hasDims {
					metaParts = append(metaParts, fmt.Sprintf("%d×%d", int(imgW), int(imgH)))
				}
				if len(rawBytes) > 0 {
					metaParts = append(metaParts, rich.FormatBytes(uint64(len(rawBytes))))
				}
				metaText := strings.Join(metaParts, " · ")

				myui.Column().
					Label("image-lightbox-body").
					Style(style.Width(style.Percent(100)), style.Gap(10)).
					Children(func() {
						// Metadata & Action bar
						myui.Row().
							Style(
								style.Width(style.Percent(100)),
								style.Align(style.Center),
								style.Justify(style.SpaceBetween),
								style.Gap(8),
								style.Wrap(true),
							).
							Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(8), style.Grow(1), style.MinWidth(0)).Children(func() {
									if metaText != "" {
										design.Tag(metaText, design.TagToneNeutral, p)
									}
									if filePath != "" {
										design.MiddlePathText(
											filePath,
											style.Font(design.DefaultTypography.Mono),
											style.FontSize(11.5),
											style.TextColor(p.Muted),
										)
									}
								})

								myui.Row().Style(style.Align(style.Center), style.Gap(6), style.NoShrink(true)).Children(func() {
									if len(rawBytes) > 0 {
										rawCopy := rawBytes
										design.ActionButtonWithIcon("copy", locales.ChatCopy(), design.ButtonSecondary, p).
											Label("image-lightbox-copy").
											OnClick(func() {
												if hooks.WriteClipboardPNG != nil {
													_ = hooks.WriteClipboardPNG(rawCopy)
												}
											})
										design.ActionButtonWithIcon("upload", shareImageMenuLabel(loc), design.ButtonSecondary, p).
											Label("image-lightbox-share").
											OnClick(func() {
												lb.open.Set(false)
												if lb.OnShareImage != nil {
													lb.OnShareImage(rawCopy, titleCur, "", "")
												}
											})
									}
									if filePath != "" {
										target := filePath
										design.ActionButtonWithIcon("folder", locales.ProjectsRevealInFinder(), design.ButtonSecondary, p).
											Label("image-lightbox-reveal").
											OnClick(func() {
												if hooks.RevealPath != nil {
													_ = hooks.RevealPath(target)
												}
											})
									}
								})
							})

						// Image canvas stage
						fitW, fitH := fitLightboxDimensions(imgW, imgH, hasDims, 800, 500)
						stageH := max(float32(220), fitH+24)
						myui.Box().
							Label("image-lightbox-stage").
							Style(
								style.Width(style.Percent(100)),
								style.Height(stageH),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Radius(10),
								style.Background(p.Side),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.Overflow(style.Clip),
							).
							Children(func() {
								switch {
								case imgSrc != nil:
									src := imgSrc
									myui.Image(func() myui.ImageSource { return src }).
										Fit(myui.Contain).
										Style(style.Width(fitW), style.Height(fitH))
								case loading:
									design.Icon("image", 24, p.Faint)
								default:
									msg := errMsg
									if msg == "" {
										msg = locales.WebBaseRichImageMissing()
									}
									myui.Text(msg).Style(
										style.Font(design.DefaultTypography.Sans),
										style.FontSize(12.5),
										style.TextColor(p.Muted),
									)
								}
							})
					})
			})
		},
	}, p)
}
