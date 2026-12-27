package rich

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/cache"
)

const (
	defaultLocalImgCacheEntries = 128
	defaultLocalImgCacheBytes   = 64 << 20 // 64 MiB decoded pixel budget
	localImgWorkerCount         = 2
)

type localImgStatus uint8

const (
	localImgReady localImgStatus = iota + 1
	localImgMissing
)

type localImgCacheKey struct {
	rawSrc  string
	baseDir string
}

type cachedLocalImage struct {
	status  localImgStatus
	path    string
	src     myui.ImageSource
	w       float32
	h       float32
	hasDims bool
}

var (
	localImgCacheMu    sync.RWMutex
	localImgCache      = cache.NewSyncByteWeightedLRU[localImgCacheKey, cachedLocalImage](defaultLocalImgCacheEntries, defaultLocalImgCacheBytes)
	localImgWorkerOnce sync.Once
	localImgQueue      = make(chan localImgCacheKey, 256)
	localImgInflightMu sync.Mutex
	localImgInflight   = make(map[localImgCacheKey][]func())
	localImgDoneCond   = sync.NewCond(&localImgInflightMu)
)

func getLocalImgCache() *cache.SyncByteWeightedLRU[localImgCacheKey, cachedLocalImage] {
	localImgCacheMu.RLock()
	c := localImgCache
	localImgCacheMu.RUnlock()
	return c
}

func startLocalImgWorkers() {
	localImgWorkerOnce.Do(func() {
		for range localImgWorkerCount {
			go func() { //cse:allow bare-go bounded background local image decode worker pool (2 fixed workers)
				for key := range localImgQueue {
					entry, weight := loadLocalImageOffThread(key)
					getLocalImgCache().Insert(key, entry, weight)

					localImgInflightMu.Lock()
					waiters := localImgInflight[key]
					delete(localImgInflight, key)
					localImgDoneCond.Broadcast()
					localImgInflightMu.Unlock()

					for _, fn := range waiters {
						if fn != nil {
							fn()
						}
					}
				}
			}()
		}
	})
}

func enqueueLocalImageLoad(key localImgCacheKey, onDone func()) {
	startLocalImgWorkers()

	localImgInflightMu.Lock()
	if waiters, exists := localImgInflight[key]; exists {
		if onDone != nil {
			localImgInflight[key] = append(waiters, onDone)
		}
		localImgInflightMu.Unlock()
		return
	}
	var waiters []func()
	if onDone != nil {
		waiters = []func(){onDone}
	}
	localImgInflight[key] = waiters
	localImgInflightMu.Unlock()

	select {
	case localImgQueue <- key:
	default:
		localImgInflightMu.Lock()
		delete(localImgInflight, key)
		localImgDoneCond.Broadcast()
		localImgInflightMu.Unlock()
	}
}

func loadLocalImageOffThread(key localImgCacheKey) (cachedLocalImage, int) {
	resolved := ResolveMarkdownImageSrc(key.rawSrc, key.baseDir)
	if resolved.Kind != ResolvedImageLocalFile {
		return cachedLocalImage{status: localImgMissing, path: key.rawSrc}, 64
	}
	rawBytes, err := os.ReadFile(resolved.Path)
	if err != nil {
		return cachedLocalImage{status: localImgMissing, path: resolved.Path}, 64
	}
	imgSrc, err := myui.DecodeImage(rawBytes)
	if err != nil || imgSrc == nil {
		return cachedLocalImage{status: localImgMissing, path: resolved.Path}, 64
	}
	w, h, hasDims := imageSourceDimensions(imgSrc)
	weight := estimateImageSourceBytes(imgSrc, w, h, len(rawBytes))
	return cachedLocalImage{
		status:  localImgReady,
		path:    resolved.Path,
		src:     imgSrc,
		w:       w,
		h:       h,
		hasDims: hasDims,
	}, weight
}

func imageSourceDimensions(src myui.ImageSource) (float32, float32, bool) {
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

func estimateImageSourceBytes(src myui.ImageSource, w, h float32, rawLen int) int {
	if _, ok := src.(*myui.Bitmap); ok && w > 0 && h > 0 {
		return max(1, int(w)*int(h)*4)
	}
	return max(64, rawLen)
}

func classifyMarkdownImageFast(rawSrc string) (ResolvedMarkdownImageKind, string) {
	trimmed := strings.TrimSpace(rawSrc)
	if trimmed == "" {
		return ResolvedImageMissing, ""
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "http://") ||
		strings.HasPrefix(lower, "data:") ||
		strings.HasPrefix(lower, "asset:/") {
		return ResolvedImageRemote, trimmed
	}
	return ResolvedImageLocalFile, trimmed
}

func currentUIContextSafe() (ctx *myui.Context) {
	defer func() {
		if recover() != nil {
			ctx = nil
		}
	}()
	return myui.Current()
}

func waitLocalImageLoadsForTest() {
	localImgInflightMu.Lock()
	for len(localImgInflight) > 0 {
		localImgDoneCond.Wait()
	}
	localImgInflightMu.Unlock()
}

func resetLocalImageCacheForTest(maxEntries, maxBytes int) {
	waitLocalImageLoadsForTest()
	localImgCacheMu.Lock()
	localImgCache = cache.NewSyncByteWeightedLRU[localImgCacheKey, cachedLocalImage](maxEntries, maxBytes)
	localImgCacheMu.Unlock()
}

// ResolvedMarkdownImageKind classifies a resolved Markdown image destination.
type ResolvedMarkdownImageKind uint8

const (
	ResolvedImageMissing ResolvedMarkdownImageKind = iota
	ResolvedImageRemote
	ResolvedImageLocalFile
)

// ResolvedMarkdownImage is the result of resolving a Markdown image src against BaseDir.
type ResolvedMarkdownImage struct {
	Kind ResolvedMarkdownImageKind
	URI  string
	Path string
	Raw  string
}

// ResolveMarkdownImageSrc resolves a Markdown image src (remote URL, data:, asset:/, file://,
// absolute path, or relative path against baseDir) into a verified destination or Missing.
func ResolveMarkdownImageSrc(rawSrc, baseDir string) ResolvedMarkdownImage {
	trimmed := strings.TrimSpace(rawSrc)
	if trimmed == "" {
		return ResolvedMarkdownImage{Kind: ResolvedImageMissing, Raw: ""}
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "http://") ||
		strings.HasPrefix(lower, "data:") ||
		strings.HasPrefix(lower, "asset:/") {
		return ResolvedMarkdownImage{Kind: ResolvedImageRemote, URI: trimmed}
	}
	if strings.HasPrefix(lower, "file://") {
		if parsed, ok := ParseFileURL(trimmed); ok {
			if found, ok := resolveReadableLocalFile(parsed.Path); ok {
				return ResolvedMarkdownImage{Kind: ResolvedImageLocalFile, Path: found, URI: found}
			}
		}
		return ResolvedMarkdownImage{Kind: ResolvedImageMissing, Raw: trimmed}
	}
	if isAbsoluteFilePath(trimmed) {
		if found, ok := resolveLocalCandidate(trimmed, ""); ok {
			return ResolvedMarkdownImage{Kind: ResolvedImageLocalFile, Path: found, URI: found}
		}
		return ResolvedMarkdownImage{Kind: ResolvedImageMissing, Raw: trimmed}
	}
	if dir := strings.TrimSpace(baseDir); dir != "" {
		if found, ok := resolveLocalCandidate(trimmed, dir); ok {
			return ResolvedMarkdownImage{Kind: ResolvedImageLocalFile, Path: found, URI: found}
		}
	}
	return ResolvedMarkdownImage{Kind: ResolvedImageMissing, Raw: trimmed}
}

func resolveReadableLocalFile(candidate string) (string, bool) {
	abs, err := filepath.Abs(candidate)
	if err != nil {
		return "", false
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	info, err := os.Stat(abs)
	if err != nil || info.IsDir() {
		return "", false
	}
	f, err := os.Open(abs)
	if err != nil {
		return "", false
	}
	_ = f.Close()
	return abs, true
}

func resolveLocalCandidate(raw, baseDir string) (string, bool) {
	join := func(seg string) string {
		if baseDir != "" {
			return filepath.Join(baseDir, seg)
		}
		return seg
	}
	if found, ok := resolveReadableLocalFile(join(raw)); ok {
		return found, true
	}
	stripped := raw
	if idx := strings.IndexAny(raw, "?#"); idx >= 0 {
		stripped = raw[:idx]
	}
	if stripped != raw {
		if found, ok := resolveReadableLocalFile(join(stripped)); ok {
			return found, true
		}
	}
	decoded := percentDecodeLossy(stripped)
	if decoded != stripped {
		if found, ok := resolveReadableLocalFile(join(decoded)); ok {
			return found, true
		}
	}
	return "", false
}

func renderMarkdownImageInline(
	p design.Palette,
	alt, rawURL, baseDir string,
	onAttachment func(VvMarkdownAttachmentImage),
	onImageCopy func(raw []byte),
	onImageShare func(raw []byte, alt string),
	onLinkPress func(VvLinkPressEvent),
	width float32,
) {
	if id, ok := ExtractAttachmentID(rawURL); ok {
		renderAttachmentImageStrip(p, []VvMarkdownAttachmentImage{{ID: id, Alt: alt, RawURL: rawURL}}, onAttachment)
		return
	}
	kind, trimmed := classifyMarkdownImageFast(rawURL)
	switch kind {
	case ResolvedImageLocalFile:
		key := localImgCacheKey{rawSrc: trimmed, baseDir: strings.TrimSpace(baseDir)}
		if entry, ok := getLocalImgCache().Get(key); ok {
			renderResolvedLocalImageEntry(p, alt, trimmed, entry, onImageCopy, onImageShare, onLinkPress, width)
			return
		}
		imgSig := myui.NewSignal(0)
		uiCtx := currentUIContextSafe()
		enqueueLocalImageLoad(key, func() {
			if uiCtx != nil {
				uiCtx.Post(func() {
					imgSig.Update(func(v int) int { return v + 1 })
				})
			}
		})
		myui.Dynamic(func() {
			_ = imgSig.Get()
			if entry, ok := getLocalImgCache().Get(key); ok {
				renderResolvedLocalImageEntry(p, alt, trimmed, entry, onImageCopy, onImageShare, onLinkPress, width)
				return
			}
			renderLocalImagePlaceholder(p, alt)
		})
	case ResolvedImageRemote:
		if onLinkPress != nil && trimmed != "" {
			uri := trimmed
			myui.ButtonBase().Style(style.Cursor(style.CursorPointer)).OnClick(func() {
				onLinkPress(VvLinkPressEvent{URL: uri})
			}).Children(func() {
				renderImageCardFallback(p, alt, uri, "IMG")
			})
		} else {
			renderImageCardFallback(p, alt, trimmed, "IMG")
		}
	default:
		renderMissingImageBadge(p, alt, trimmed)
	}
}

func renderAttachmentImageStrip(
	p design.Palette,
	items []VvMarkdownAttachmentImage,
	onPress func(VvMarkdownAttachmentImage),
) {
	myui.Row().Style(style.Gap(8), style.Wrap(true), style.MarginY(4)).Children(func() {
		for _, item := range items {
			it := item
			title := strings.TrimSpace(it.Alt)
			if title == "" {
				title = fmt.Sprintf("%s · %s", locales.WebBaseRichAttachmentLabel(), it.ID)
			}
			el := myui.ButtonBase().Style(
				style.Direction(style.Horizontal),
				style.Align(style.Center),
				style.Gap(8),
				style.PaddingX(10),
				style.PaddingY(6),
				style.Radius(8),
				style.Background(p.Side),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
				style.Cursor(style.CursorPointer),
				style.Hover(style.Background(p.Hover)),
			).Label(title).Tooltip(it.RawURL)
			if onPress != nil {
				el = el.OnClick(func() {
					onPress(it)
				})
			}
			el.Children(func() {
				design.Tag("IMG", design.TagToneNeutral, p)
				design.Text(title, design.RoleBody, p, style.FontSize(12.5), style.NoWrap(true))
			})
		}
	})
}

func renderResolvedLocalImageEntry(
	p design.Palette,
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
					design.CompactIconButton("upload", "Share Card", design.CompactToneDefault, p).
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
					design.CompactIconButton("copy", locales.ChatCopy(), design.CompactToneDefault, p).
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
				m.Item(locales.ProjectsShareCardImageMenu()).OnClick(func() {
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
				imgEl := myui.Image(func() myui.ImageSource { return imgSrc }).Label("md-inline-image").Style(style.Width(pw), style.Height(ph))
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
		imgEl := myui.Image(func() myui.ImageSource { return imgSrc }).Label("md-inline-image").Style(style.Width(pw), style.Height(ph))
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

func renderLocalImagePlaceholder(p design.Palette, alt string) {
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
		design.Tag("IMG", design.TagToneNeutral, p)
		design.Text(label, design.RoleMuted, p)
	})
}

func renderImageCardFallback(p design.Palette, alt, uri, badge string) {
	title := strings.TrimSpace(alt)
	if title == "" {
		title = uri
	}
	myui.Row().Style(
		style.Gap(8),
		style.Align(style.Center),
		style.PaddingX(10),
		style.PaddingY(6),
		style.Radius(8),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	).Children(func() {
		design.Tag(badge, design.TagToneNeutral, p)
		design.Text(title, design.RoleBody, p, style.FontSize(12.5))
	})
}

func renderMissingImageBadge(p design.Palette, alt, raw string) {
	title := strings.TrimSpace(alt)
	if title == "" {
		title = locales.WebBaseRichImageMissing()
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
		design.Text(title, design.RoleMuted, p, style.FontSize(12.5))
		if strings.TrimSpace(raw) != "" {
			design.Text(strings.TrimSpace(raw), design.RoleCode, p, style.FontSize(11.5), style.TextColor(p.Faint))
		}
	})
}

// RenderBlockImagePreview renders a decoded local image via rich's bounded background image cache
// when rawURL resolves to a readable local file; returns false when callers should render a fallback.
func RenderBlockImagePreview(p design.Palette, rawURL, alt, baseDir string, maxWidth float32) bool {
	resolved := ResolveMarkdownImageSrc(rawURL, baseDir)
	if resolved.Kind != ResolvedImageLocalFile {
		return false
	}
	if maxWidth <= 0 {
		maxWidth = 620
	}
	key := localImgCacheKey{rawSrc: resolved.Path, baseDir: strings.TrimSpace(baseDir)}
	if entry, ok := getLocalImgCache().Get(key); ok {
		if entry.status != localImgReady || entry.src == nil {
			return false
		}
		renderResolvedLocalImageEntry(p, alt, resolved.Path, entry, nil, nil, nil, maxWidth)
		return true
	}
	imgSig := myui.NewSignal(0)
	uiCtx := currentUIContextSafe()
	enqueueLocalImageLoad(key, func() {
		if uiCtx != nil {
			uiCtx.Post(func() {
				imgSig.Update(func(v int) int { return v + 1 })
			})
		}
	})
	myui.Dynamic(func() {
		_ = imgSig.Get()
		if entry, ok := getLocalImgCache().Get(key); ok && entry.status == localImgReady && entry.src != nil {
			renderResolvedLocalImageEntry(p, alt, resolved.Path, entry, nil, nil, nil, maxWidth)
			return
		}
		renderLocalImagePlaceholder(p, alt)
	})
	return true
}

// LocalThumbnail fits a native attachment inside a fixed frame using the same bounded decoder as Markdown.
func LocalThumbnail(path string, w, h float32, fallback func()) {
	renderAttachmentImage(path, fallback, func(e cachedLocalImage) {
		scale := min(w/e.w, h/e.h)
		myui.Image(func() myui.ImageSource { return e.src }).Label("attachment-thumbnail").Style(style.Width(e.w*scale), style.Height(e.h*scale))
	})
}

// LocalCover crops a decoded attachment inside the parent's clipped viewport.
func LocalCover(path string, focalY float32, fallback func()) {
	renderAttachmentImage(path, fallback, func(e cachedLocalImage) {
		myui.Box().Style(style.Width(style.Percent(100)), style.Height(style.Percent(100))).Draw(func(p *myui.Painter, bounds myui.Rect) {
			scale := max(bounds.W/e.w, bounds.H/e.h)
			w, h := e.w*scale, e.h*scale
			p.Image(e.src, myui.Rect{X: bounds.X + (bounds.W-w)/2, Y: bounds.Y + (bounds.H-h)*focalY, W: w, H: h}, myui.FillBox)
		})
	})
}

func renderAttachmentImage(path string, fallback func(), render func(cachedLocalImage)) {
	key := localImgCacheKey{rawSrc: path}
	ready := myui.NewSignal(false)
	if _, ok := getLocalImgCache().Get(key); !ok {
		ctx := myui.Current()
		enqueueLocalImageLoad(key, func() { ctx.Post(func() { ready.Set(true) }) })
	}
	myui.Dynamic(func() {
		_ = ready.Get()
		e, ok := getLocalImgCache().Get(key)
		if !ok || e.status != localImgReady || e.src == nil || e.w <= 0 || e.h <= 0 {
			fallback()
			return
		}
		render(e)
	})
}
