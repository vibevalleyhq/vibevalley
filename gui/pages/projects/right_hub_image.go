package projects

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
)

const (
	rightImageSyncDecodeLimit = 2 << 20 // 2 MiB: decode synchronously for zero flicker
	rightImageAttachmentPref  = "attachment://"
)

type rightImageCacheEntry struct {
	src         myui.ImageSource
	rawBytes    []byte
	width       float32
	height      float32
	hasDims     bool
	byteSize    int64
	modUnixNano int64
	loading     bool
	errMsg      string
}

// IsImageFilePath reports whether raw refers to an image file or in-memory image attachment.
func IsImageFilePath(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	if strings.HasPrefix(trimmed, rightImageAttachmentPref) {
		return true
	}
	parsed, _ := ParseFileLineURL(trimmed)
	ext := strings.ToLower(filepath.Ext(parsed))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".bmp", ".ico", ".tif", ".tiff":
		return true
	default:
		return false
	}
}

func resolveRightFileDiskPath(wt, repoPath, rawTarget string) (displayPath, absPath string, focusLine int) {
	trimmed := strings.TrimSpace(rawTarget)
	if strings.HasPrefix(trimmed, rightImageAttachmentPref) {
		return trimmed, "", 0
	}
	parsedPath, line := ParseFileLineURL(trimmed)
	if parsedPath == "" {
		parsedPath = trimmed
	}
	if strings.HasPrefix(parsedPath, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			parsedPath = filepath.Join(home, parsedPath[2:])
		}
	}
	native := filepath.FromSlash(parsedPath)
	if filepath.IsAbs(native) {
		abs := filepath.Clean(native)
		disp := abs
		for _, root := range []string{wt, repoPath} {
			root = strings.TrimSpace(root)
			if root == "" {
				continue
			}
			if r, err := filepath.Rel(root, abs); err == nil && r != "." && !strings.HasPrefix(r, "..") {
				disp = filepath.ToSlash(r)
				break
			}
		}
		return disp, abs, line
	}
	disp := filepath.ToSlash(filepath.Clean(parsedPath))
	for _, root := range []string{wt, repoPath} {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		cand := filepath.Clean(filepath.Join(root, native))
		if _, err := os.Stat(cand); err == nil {
			return disp, cand, line
		}
	}
	base := strings.TrimSpace(wt)
	if base == "" {
		base = strings.TrimSpace(repoPath)
	}
	if base != "" {
		return disp, filepath.Clean(filepath.Join(base, native)), line
	}
	return disp, native, line
}

func rightImageDims(src myui.ImageSource) (float32, float32, bool) {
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

func (pg *Page) loadOrGetRightImage(s *shell.Shell, cacheKey, absPath string) rightImageCacheEntry {
	pg.mu.Lock()
	if pg.imagePreviewCache == nil {
		pg.imagePreviewCache = make(map[string]*rightImageCacheEntry)
	}
	existing := pg.imagePreviewCache[cacheKey]
	if strings.HasPrefix(cacheKey, rightImageAttachmentPref) {
		var out rightImageCacheEntry
		if existing != nil {
			out = *existing
		} else {
			out.errMsg = "Image attachment unavailable"
		}
		pg.mu.Unlock()
		return out
	}
	pg.mu.Unlock()

	if absPath == "" {
		return rightImageCacheEntry{errMsg: "Image path not found"}
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return rightImageCacheEntry{errMsg: err.Error()}
	}
	if info.IsDir() {
		return rightImageCacheEntry{errMsg: fmt.Sprintf("%s is a directory", absPath)}
	}
	modNano := info.ModTime().UnixNano()
	sz := info.Size()

	pg.mu.Lock()
	if cur := pg.imagePreviewCache[cacheKey]; cur != nil && cur.modUnixNano == modNano && cur.byteSize == sz {
		out := *cur
		pg.mu.Unlock()
		return out
	}
	pg.mu.Unlock()

	decodeSync := func() rightImageCacheEntry {
		raw, rerr := os.ReadFile(absPath)
		if rerr != nil {
			return rightImageCacheEntry{byteSize: sz, modUnixNano: modNano, errMsg: rerr.Error()}
		}
		src, derr := myui.DecodeImage(raw)
		if derr != nil || src == nil {
			msg := "Unsupported or corrupted image"
			if derr != nil {
				msg = derr.Error()
			}
			return rightImageCacheEntry{rawBytes: raw, byteSize: int64(len(raw)), modUnixNano: modNano, errMsg: msg}
		}
		w, h, hasDims := rightImageDims(src)
		return rightImageCacheEntry{
			src:         src,
			rawBytes:    raw,
			width:       w,
			height:      h,
			hasDims:     hasDims,
			byteSize:    int64(len(raw)),
			modUnixNano: modNano,
		}
	}

	if !platform.IsAppRunning() || sz <= rightImageSyncDecodeLimit {
		entry := decodeSync()
		pg.mu.Lock()
		if pg.imagePreviewCache == nil {
			pg.imagePreviewCache = make(map[string]*rightImageCacheEntry)
		}
		cp := entry
		pg.imagePreviewCache[cacheKey] = &cp
		pg.mu.Unlock()
		return entry
	}

	pending := rightImageCacheEntry{byteSize: sz, modUnixNano: modNano, loading: true}
	pg.mu.Lock()
	if pg.imagePreviewCache == nil {
		pg.imagePreviewCache = make(map[string]*rightImageCacheEntry)
	}
	cp := pending
	pg.imagePreviewCache[cacheKey] = &cp
	pg.mu.Unlock()

	pg.runBackgroundTask("right-image-decode-"+cacheKey, func(_ context.Context) {
		decoded := decodeSync()
		pg.mu.Lock()
		if pg.imagePreviewCache == nil {
			pg.imagePreviewCache = make(map[string]*rightImageCacheEntry)
		}
		dcp := decoded
		pg.imagePreviewCache[cacheKey] = &dcp
		pg.mu.Unlock()
		pg.wakeDomainsFromBackground(s, DomainRightHub)
	})
	return pending
}

func (pg *Page) openMemoryImageInPrimarySource(s *shell.Shell, repo *RepoEntry, id, title string, rawBytes []byte) {
	if pg == nil || len(rawBytes) == 0 {
		return
	}
	if repo == nil {
		pg.mu.Lock()
		repo = pg.activeRepoLocked()
		pg.mu.Unlock()
	}
	if repo == nil {
		return
	}
	cleanID := strings.TrimSpace(id)
	if cleanID == "" {
		cleanID = "image"
	}
	cleanTitle := strings.TrimSpace(title)
	if cleanTitle == "" {
		cleanTitle = cleanID
	}
	key := rightImageAttachmentPref + cleanID
	src, err := myui.DecodeImage(rawBytes)
	entryCache := rightImageCacheEntry{
		rawBytes: append([]byte(nil), rawBytes...),
		byteSize: int64(len(rawBytes)),
	}
	if err != nil || src == nil {
		if err != nil {
			entryCache.errMsg = err.Error()
		} else {
			entryCache.errMsg = "Unsupported or corrupted image"
		}
	} else {
		entryCache.src = src
		entryCache.width, entryCache.height, entryCache.hasDims = rightImageDims(src)
	}

	openEntry := RightOpenFile{
		Path:    key,
		Title:   cleanTitle,
		Lang:    "image",
		ErrMsg:  entryCache.errMsg,
		IsImage: true,
	}

	pg.mu.Lock()
	if pg.imagePreviewCache == nil {
		pg.imagePreviewCache = make(map[string]*rightImageCacheEntry)
	}
	cp := entryCache
	pg.imagePreviewCache[key] = &cp
	pg.SelectedFilePath = key
	pg.SelectedFileLang = "image"
	pg.SelectedFileContent = ""
	pg.SelectedFileError = openEntry.ErrMsg
	pg.RightPaneOpen = true
	pg.ActiveRightTab = RightTabFiles
	pg.ActiveOpenFile = key

	found := false
	for i := range pg.OpenFiles {
		if pg.OpenFiles[i].Path == key {
			pg.OpenFiles[i] = openEntry
			found = true
			break
		}
	}
	if !found {
		pg.OpenFiles = append(pg.OpenFiles, openEntry)
	}
	repo.Layout.OpenCompanion(workspace.NewFilePane(key))
	pg.markProjectsPersistDirtyLocked()
	pg.mu.Unlock()

	pg.ensureRightPaneWideForSplit(720)
	pg.SelectedFileID.Set(key)
	pg.schedulePersistProjectsState(s)
	pg.bumpDomains(s, DomainRightHub)
}

func (pg *Page) setRightImageZoom(s *shell.Shell, key string, zoom float32) {
	pg.mu.Lock()
	if pg.imageZoom == nil {
		pg.imageZoom = make(map[string]float32)
	}
	if zoom <= 0 {
		delete(pg.imageZoom, key)
	} else {
		pg.imageZoom[key] = min(max(zoom, 0.25), 4.0)
	}
	pg.mu.Unlock()
	pg.bumpDomains(s, DomainRightHub)
}

func (pg *Page) getRightImageZoom(key string) float32 {
	pg.mu.Lock()
	z := pg.imageZoom[key]
	pg.mu.Unlock()
	return z
}

func rightImageFormatLabel(path string) string {
	ext := strings.TrimPrefix(strings.ToUpper(filepath.Ext(path)), ".")
	if ext == "" {
		return "IMG"
	}
	if ext == "JPEG" {
		return "JPG"
	}
	return ext
}

func formatImageByteSize(n int64) string {
	if n <= 0 {
		return ""
	}
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
}

func renderProjectImagePane(p design.Palette, s *shell.Shell, pg *Page, open *RightOpenFile) {
	if open == nil {
		return
	}
	absPath := open.AbsPath
	if absPath == "" && !strings.HasPrefix(open.Path, rightImageAttachmentPref) {
		pg.mu.Lock()
		repo := pg.activeRepoLocked()
		wt, repoPath := "", ""
		if repo != nil {
			wt = repo.ActiveWorktree
			repoPath = repo.Path
		}
		pg.mu.Unlock()
		_, absPath, _ = resolveRightFileDiskPath(wt, repoPath, open.Path)
	}
	cacheKey := open.Path
	entry := pg.loadOrGetRightImage(s, cacheKey, absPath)
	zoom := pg.getRightImageZoom(cacheKey)
	fmtLabel := rightImageFormatLabel(open.Title)
	if fmtLabel == "IMG" {
		fmtLabel = rightImageFormatLabel(open.Path)
	}
	sizeLabel := formatImageByteSize(entry.byteSize)
	zoomLabel := "Fit"
	if zoom > 0 {
		zoomLabel = fmt.Sprintf("%d%%", int(math.Round(float64(zoom*100))))
	}
	toggleZoom := func() {
		if zoom == 0 {
			pg.setRightImageZoom(s, cacheKey, 1.0)
		} else {
			pg.setRightImageZoom(s, cacheKey, 0)
		}
	}
	stepZoom := func(delta float32) {
		cur := zoom
		if cur <= 0 {
			cur = 1.0
		}
		pg.setRightImageZoom(s, cacheKey, cur+delta)
	}

	myui.Column().
		Label("projects-source-pane").
		Style(style.Grow(1), style.MinHeight(0), style.Padding(12), style.Gap(8), style.Background(p.Page)).
		Children(func() {
			myui.Column().
				Label("projects-image-viewer").
				Style(style.Grow(1), style.MinHeight(0), style.Gap(8)).
				Children(func() {
					myui.Row().
						Style(
							style.Height(32),
							style.PaddingX(10),
							style.Gap(8),
							style.Align(style.Center),
							style.Justify(style.SpaceBetween),
							style.Radius(7),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.NoShrink(true),
						).
						Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Grow(1), style.MinWidth(0)).Children(func() {
								design.FileIcon(open.Title, false, false, 13.5, p)
								design.EllipsisText(open.Path,
									style.Shrink(1),
									style.MinWidth(0),
									style.Font(design.DefaultTypography.Mono),
									style.FontSize(11.5),
									style.TextColor(p.Ink),
								)
								design.Tag(fmtLabel, design.TagToneNeutral, p)
								if entry.hasDims {
									design.Tag(fmt.Sprintf("%d×%d", int(entry.width), int(entry.height)), design.TagToneNeutral, p)
								}
								if sizeLabel != "" {
									design.Tag(sizeLabel, design.TagToneNeutral, p)
								}
							})
							myui.Row().Style(style.Align(style.Center), style.Gap(4), style.NoShrink(true)).Children(func() {
								design.CompactIconButton("minus", "Zoom out", design.CompactToneDefault, p).
									Label("projects-image-zoom-out").
									OnClick(func() { stepZoom(-0.25) })
								myui.ButtonBase().
									Label("projects-image-zoom-reset").
									Tooltip("Toggle Fit / 100%").
									Style(style.Height(22), style.PaddingX(7), style.Align(style.Center), style.Justify(style.Center), style.Radius(5), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
									OnClick(toggleZoom).
									Children(func() {
										myui.Text(zoomLabel).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Ink), style.SingleLine(true))
									})
								design.CompactIconButton("add", "Zoom in", design.CompactToneDefault, p).
									Label("projects-image-zoom-in").
									OnClick(func() { stepZoom(0.25) })
								if len(entry.rawBytes) > 0 {
									rawCopy := entry.rawBytes
									design.CompactIconButton("copy", "Copy image", design.CompactToneDefault, p).
										Label("projects-image-copy").
										OnClick(func() { _ = platform.ClipboardWriteImage(rawCopy) })
								}
								if absPath != "" && pg.OnOpenImageLightbox != nil {
									lbPath, lbTitle := absPath, open.Title
									design.CompactIconButton("show", "Open in lightbox", design.CompactToneDefault, p).
										Label("projects-image-lightbox").
										OnClick(func() { pg.OnOpenImageLightbox(s, lbPath, lbTitle) })
								}
								if absPath != "" {
									revPath := absPath
									design.CompactIconButton("folder", "Reveal in Finder", design.CompactToneDefault, p).
										Label("projects-image-reveal").
										OnClick(func() { _ = platform.RevealInFileManager(revPath) })
								}
							})
						})

					errMsg := open.ErrMsg
					if errMsg == "" {
						errMsg = entry.errMsg
					}
					if errMsg != "" {
						myui.Column().
							Label("projects-image-stage").
							Style(style.Grow(1), style.MinHeight(0), style.Align(style.Center), style.Justify(style.Center), style.Gap(8), style.Radius(8), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).
							Children(func() {
								design.Icon("warn", 20, p.Berry)
								design.Text(errMsg, design.RoleCode, p, style.TextColor(p.Berry))
							})
						return
					}
					if entry.loading || entry.src == nil {
						myui.Column().
							Label("projects-image-stage").
							Style(style.Grow(1), style.MinHeight(0), style.Align(style.Center), style.Justify(style.Center), style.Radius(8), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).
							Children(func() {
								design.Text("Loading image…", design.RoleMuted, p)
							})
						return
					}

					imgSrc := entry.src
					if zoom <= 0 {
						myui.Box().
							Label("projects-image-stage").
							Style(
								style.Grow(1),
								style.MinHeight(0),
								style.Width(style.Percent(100)),
								style.Padding(12),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Radius(8),
								style.Background(p.Side),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.Overflow(style.Clip),
							).
							Children(func() {
								myui.Image(func() myui.ImageSource { return imgSrc }).
									Fit(myui.Contain).
									Label("projects-image-bitmap").
									Style(
										style.Width(style.Percent(100)),
										style.Height(style.Percent(100)),
										style.MaxWidth(style.Percent(100)),
										style.MaxHeight(style.Percent(100)),
										style.Cursor(style.CursorPointer),
									).
									OnClick(toggleZoom)
							})
						return
					}

					dispW := float32(640) * zoom
					dispH := float32(420) * zoom
					if entry.hasDims && entry.width > 0 && entry.height > 0 {
						dispW = max(32, float32(math.Round(float64(entry.width*zoom))))
						dispH = max(32, float32(math.Round(float64(entry.height*zoom))))
					}
					myui.Box().
						Label("projects-image-stage").
						Style(
							style.Grow(1),
							style.MinHeight(0),
							style.Width(style.Percent(100)),
							style.Radius(8),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Overflow(style.Clip),
						).
						Children(func() {
							design.ScrollContainer(p, func() {
								myui.Box().
									Style(style.Padding(16), style.Align(style.Center), style.Justify(style.Center)).
									Children(func() {
										myui.Image(func() myui.ImageSource { return imgSrc }).
											Fit(myui.Contain).
											Label("projects-image-bitmap").
											Style(style.Width(dispW), style.Height(dispH), style.Cursor(style.CursorPointer)).
											OnClick(toggleZoom)
									})
							}).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100)), style.Height(style.Percent(100)))
						})
				})
		})
}
