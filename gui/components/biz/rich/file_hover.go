package rich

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
	"vibevalley.dev/vibevalley/kit/cache"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

// ParseMarkdownLocalFileURL parses either a `file://...` URL or an explicit local
// OS filesystem path (`/Users/...`, `/tmp/...`, `/private/...`, `~/...`, `C:/...`)
// without hijacking internal app routes such as `/notes/...` or `/issues/...`.
func ParseMarkdownLocalFileURL(raw string) (ParsedFileURL, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ParsedFileURL{}, false
	}
	if parsed, ok := ParseFileURL(trimmed); ok {
		return parsed, true
	}
	expanded := trimmed
	if strings.HasPrefix(expanded, "~/") {
		if home := os.Getenv("HOME"); home != "" {
			expanded = filepath.Join(home, expanded[2:])
		}
	}
	if !looksLikeLocalOSAbsolutePath(expanded) {
		return ParsedFileURL{}, false
	}
	parsed, ok := ParseFilePathRef(expanded)
	if !ok {
		return ParsedFileURL{}, false
	}
	if !strings.HasPrefix(strings.ToLower(parsed.RawURL), "file://") {
		norm := strings.ReplaceAll(parsed.Path, "\\", "/")
		if !strings.HasPrefix(norm, "/") {
			norm = "/" + norm
		}
		parsed.RawURL = "file://" + norm
		if lb := parsed.LineBadge(); lb != "" {
			parsed.RawURL += "#" + strings.ReplaceAll(lb, "–", "-L")
		}
	}
	return parsed, true
}

func looksLikeLocalOSAbsolutePath(p string) bool {
	if len(p) >= 3 && isASCIILetter(p[0]) && p[1] == ':' && (p[2] == '/' || p[2] == '\\') {
		return true
	}
	for _, prefix := range []string{
		"/Users/", "/tmp/", "/private/", "/var/", "/home/", "/opt/", "/Volumes/", "/Applications/", "/Library/",
	} {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}

const (
	defaultFileHoverCacheEntries = 256
	defaultFileHoverCacheBytes   = 4 << 20
	fileHoverWorkerCount         = 2
)

var (
	fileHoverCacheMu    sync.RWMutex
	fileHoverCache      = cache.NewSyncByteWeightedLRU[string, FileHoverSnapshot](defaultFileHoverCacheEntries, defaultFileHoverCacheBytes)
	fileHoverWorkerOnce sync.Once
	fileHoverTasks      *kitcore.TaskGroup
	fileHoverQueue      = make(chan ParsedFileURL, 128)
	fileHoverInflightMu sync.Mutex
	fileHoverInflight   = make(map[string][]func())
	fileHoverDoneCond   = sync.NewCond(&fileHoverInflightMu)
)

func fileHoverCacheKey(parsed ParsedFileURL) string {
	if lb := parsed.LineBadge(); lb != "" {
		return parsed.Path + "#" + lb
	}
	return parsed.Path
}

func getFileHoverCache() *cache.SyncByteWeightedLRU[string, FileHoverSnapshot] {
	fileHoverCacheMu.RLock()
	c := fileHoverCache
	fileHoverCacheMu.RUnlock()
	return c
}

func startFileHoverWorkers() {
	fileHoverWorkerOnce.Do(func() {
		fileHoverTasks = kitcore.NewTaskGroup(context.Background())
		for i := range fileHoverWorkerCount {
			name := fmt.Sprintf("file-hover-inspect-%d", i)
			_ = fileHoverTasks.Go(name, func(_ context.Context) {
				for parsed := range fileHoverQueue {
					key := fileHoverCacheKey(parsed)
					snap := InspectFilePreview(parsed)
					weight := 128 + len(snap.Lines)*96
					getFileHoverCache().Insert(key, snap, weight)

					fileHoverInflightMu.Lock()
					waiters := fileHoverInflight[key]
					delete(fileHoverInflight, key)
					fileHoverDoneCond.Broadcast()
					fileHoverInflightMu.Unlock()

					for _, fn := range waiters {
						if fn != nil {
							fn()
						}
					}
				}
			})
		}
	})
}

func enqueueFileHoverInspect(parsed ParsedFileURL, onDone func()) {
	startFileHoverWorkers()
	key := fileHoverCacheKey(parsed)

	fileHoverInflightMu.Lock()
	if waiters, exists := fileHoverInflight[key]; exists {
		if onDone != nil {
			fileHoverInflight[key] = append(waiters, onDone)
		}
		fileHoverInflightMu.Unlock()
		return
	}
	var waiters []func()
	if onDone != nil {
		waiters = []func(){onDone}
	}
	fileHoverInflight[key] = waiters
	fileHoverInflightMu.Unlock()

	select {
	case fileHoverQueue <- parsed:
	default:
		fileHoverInflightMu.Lock()
		delete(fileHoverInflight, key)
		fileHoverDoneCond.Broadcast()
		fileHoverInflightMu.Unlock()
	}
}

func waitFileHoverLoadsForTest() {
	fileHoverInflightMu.Lock()
	for len(fileHoverInflight) > 0 {
		fileHoverDoneCond.Wait()
	}
	fileHoverInflightMu.Unlock()
	waitLocalImageLoadsForTest()
}

func attachFileLinkPreviewCard(
	trigger myui.Element,
	p components.Palette,
	parsed ParsedFileURL,
	onOpen func(rawURL string),
) {
	openSig := myui.NewSignal(false)
	myui.PreviewCardBase(trigger, func(panel myui.Element) {
		panel.Style(
			style.Padding(0),
			style.Background(style.Transparent),
		)
		revSig := myui.NewSignal(0)
		uiCtx := currentUIContextSafe()
		bump := func() {
			if uiCtx != nil {
				uiCtx.Post(func() {
					revSig.Update(func(v int) int { return v + 1 })
				})
			}
		}

		snapKey := fileHoverCacheKey(parsed)
		if _, ok := getFileHoverCache().Get(snapKey); !ok {
			enqueueFileHoverInspect(parsed, bump)
		}
		imgKey := localImgCacheKey{rawSrc: parsed.Path}
		if parsed.Kind == FilePreviewImage {
			if _, ok := getLocalImgCache().Get(imgKey); !ok {
				enqueueLocalImageLoad(imgKey, bump)
			}
		}

		var openCard func()
		if onOpen != nil {
			u := parsed.RawURL
			openCard = func() {
				openSig.Set(false)
				onOpen(u)
			}
		}

		myui.Dynamic(func() {
			_ = revSig.Get()
			snap, snapOK := getFileHoverCache().Get(snapKey)
			var imgEntry cachedLocalImage
			var imgOK bool
			if parsed.Kind == FilePreviewImage {
				imgEntry, imgOK = getLocalImgCache().Get(imgKey)
			}
			renderFileHoverCardResolved(p, parsed, snap, snapOK, imgEntry, imgOK, openCard)
		})
	}, myui.PreviewCardOptions{
		Open:       openSig,
		Delay:      220 * time.Millisecond,
		CloseDelay: 200 * time.Millisecond,
		Placement: myui.Placement{
			Side:   myui.SideTop,
			Align:  style.Center,
			Offset: 6,
		},
	})
}

func renderFileHoverCardResolved(
	p components.Palette,
	parsed ParsedFileURL,
	snap FileHoverSnapshot,
	snapOK bool,
	imgEntry cachedLocalImage,
	imgOK bool,
	onOpen func(),
) myui.Element {
	if !snapOK {
		if parsed.Kind == FilePreviewImage && imgOK && imgEntry.status == localImgReady && imgEntry.src != nil {
			snap = FileHoverSnapshot{
				Kind:          SnapshotImage,
				URI:           parsed.Path,
				NaturalWidth:  imgEntry.w,
				NaturalHeight: imgEntry.h,
				HasNatural:    imgEntry.hasDims,
				FileKind:      FilePreviewImage,
			}
			snapOK = true
		}
	}
	if !snapOK {
		return myui.Column().
			Label("file-hover-card-loading").
			Style(
				style.Gap(6),
				style.Padding(8),
				style.MaxWidth(316),
				style.Radius(10),
				style.Background(p.Elevated),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
				style.Shadow(style.BoxShadow{Y: 6, Blur: 18, Color: p.Float}),
			).
			Children(func() {
				renderFileCardHeader(p, parsed.FileName(), parsed.Kind.BadgeLabel(), "…")
				if parsed.Kind == FilePreviewImage {
					myui.Box().Style(
						style.Width(240),
						style.Height(140),
						style.Radius(6),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
					)
				}
			})
	}
	return renderFileHoverCardBody(p, parsed, snap, imgEntry, imgOK, onOpen)
}

func renderFileHoverImageStage(
	p components.Palette,
	snap FileHoverSnapshot,
	imgEntry cachedLocalImage,
	imgOK bool,
	onOpen func(),
) {
	nw, nh, hasDims := snap.NaturalWidth, snap.NaturalHeight, snap.HasNatural
	if imgOK && imgEntry.hasDims {
		nw, nh, hasDims = imgEntry.w, imgEntry.h, true
	}
	pw, ph := ClampPreviewSize(nw, nh, hasDims)
	minStageW := max(pw, float32(240))
	if minStageW > 296 {
		minStageW = 296
	}

	frameAttrs := []style.Attr{
		style.Width(style.Percent(100)),
		style.MinWidth(minStageW),
		style.Height(ph),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(7),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Overflow(style.Clip),
	}
	if onOpen != nil {
		frameAttrs = append(frameAttrs, style.Cursor(style.CursorPointer))
	}

	var stage myui.Element
	if onOpen != nil {
		stage = myui.ButtonBase().
			Label("file-hover-image-open").
			Style(frameAttrs...).
			OnClick(onOpen)
	} else {
		stage = myui.Box().
			Label("file-hover-image-stage").
			Style(frameAttrs...)
	}

	stage.Children(func() {
		if imgOK && imgEntry.status == localImgReady && imgEntry.src != nil {
			src := imgEntry.src
			myui.Image(func() myui.ImageSource { return src }).
				Fit(myui.Contain).
				Label("file-hover-image-bitmap").
				Style(style.Width(pw), style.Height(ph))
			return
		}
		components.Icon("image", 20, p.Faint)
	})
}
