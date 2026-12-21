package projects

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/components/ide"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/state"
)

const rightImageSyncDecodeLimit = 2 << 20 // 2 MiB: decode synchronously for zero flicker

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

// IsImageFilePath reports whether raw refers to an image file.
func IsImageFilePath(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	parsed, _ := chat.ParseFileLineURL(trimmed)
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
	parsedPath, line := chat.ParseFileLineURL(trimmed)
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

func (pg *Page) loadOrGetRightImage(s *state.App, cacheKey ImageSourceKey, absPath string) rightImageCacheEntry {
	if pg.imagePreviewCache == nil {
		pg.imagePreviewCache = make(map[ImageSourceKey]*rightImageCacheEntry)
	}
	existing := pg.imagePreviewCache[cacheKey]
	if cacheKey.IsAttachment() {
		var out rightImageCacheEntry
		if existing != nil {
			out = *existing
		} else {
			out.errMsg = "Image attachment unavailable"
		}
		return out
	}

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

	if cur := pg.imagePreviewCache[cacheKey]; cur != nil && cur.modUnixNano == modNano && cur.byteSize == sz {
		out := *cur
		return out
	}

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
		w, h, hasDims := design.ImageSourceDims(src)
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

	if s == nil || !s.IsLiveUI() || sz <= rightImageSyncDecodeLimit {
		entry := decodeSync()
		if pg.imagePreviewCache == nil {
			pg.imagePreviewCache = make(map[ImageSourceKey]*rightImageCacheEntry)
		}
		cp := entry
		pg.imagePreviewCache[cacheKey] = &cp
		return entry
	}

	pending := rightImageCacheEntry{byteSize: sz, modUnixNano: modNano, loading: true}
	if pg.imagePreviewCache == nil {
		pg.imagePreviewCache = make(map[ImageSourceKey]*rightImageCacheEntry)
	}
	cp := pending
	pg.imagePreviewCache[cacheKey] = &cp

	pg.runBackgroundTask("right-image-decode-"+cacheKey.TabID(), func(_ context.Context) {
		decoded := decodeSync()
		if pg.imagePreviewCache == nil {
			pg.imagePreviewCache = make(map[ImageSourceKey]*rightImageCacheEntry)
		}
		dcp := decoded
		pg.imagePreviewCache[cacheKey] = &dcp
		pg.wakeDomainsFromBackground(s, DomainRightHub)
	})
	return pending
}

func (pg *Page) openMemoryImageInPrimarySource(s *state.App, repo *RepoEntry, id, title string, rawBytes []byte) {
	if pg == nil || len(rawBytes) == 0 {
		return
	}
	if repo == nil {
		repo = pg.activeRepoLocked()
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
	imgKey := AttachmentImageKey(cleanID)
	tabPath := imgKey.TabID()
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
		entryCache.width, entryCache.height, entryCache.hasDims = design.ImageSourceDims(src)
	}

	openEntry := RightOpenFile{
		Path:         tabPath,
		AttachmentID: cleanID,
		Title:        cleanTitle,
		Lang:         "image",
		ErrMsg:       entryCache.errMsg,
		IsImage:      true,
	}

	if pg.imagePreviewCache == nil {
		pg.imagePreviewCache = make(map[ImageSourceKey]*rightImageCacheEntry)
	}
	cp := entryCache
	pg.imagePreviewCache[imgKey] = &cp
	ui := pg.activeUI()
	ui.SelectedFilePath = tabPath
	ui.SelectedFileLang = "image"
	ui.SelectedFileContent = ""
	ui.SelectedFileError = openEntry.ErrMsg
	pg.setRightPaneOpen(true)
	pg.setActiveRightTab(RightTabFiles)
	ui.ActiveOpenFile = tabPath

	found := false
	for i := range ui.OpenFiles {
		if ui.OpenFiles[i].Path == tabPath {
			ui.OpenFiles[i] = openEntry
			found = true
			break
		}
	}
	if !found {
		ui.OpenFiles = append(ui.OpenFiles, openEntry)
	}
	pg.markProjectsPersistDirtyLocked()

	pg.ensureRightPaneWideForSplit(720)
	pg.SelectedFileID.Set(tabPath)
	pg.schedulePersistProjectsState(s)
	pg.bumpDomains(s, DomainRightHub)
}

func (pg *Page) setRightImageZoom(s *state.App, key ImageSourceKey, zoom float32) {
	if pg.imageZoom == nil {
		pg.imageZoom = make(map[ImageSourceKey]float32)
	}
	if zoom <= 0 {
		delete(pg.imageZoom, key)
	} else {
		pg.imageZoom[key] = min(max(zoom, 0.25), 4.0)
	}
	pg.bumpDomains(s, DomainRightHub)
}

func (pg *Page) getRightImageZoom(key ImageSourceKey) float32 {
	z := pg.imageZoom[key]
	return z
}

func renderProjectImagePane(p design.Palette, s *state.App, pg *Page, open *RightOpenFile) {
	if open == nil {
		return
	}
	cacheKey := open.ImageKey()
	absPath := open.AbsPath
	if absPath == "" && !cacheKey.IsAttachment() {
		repo := pg.activeRepoLocked()
		wt, repoPath := "", ""
		if repo != nil {
			wt = repo.ActiveWorktree
			repoPath = repo.Path
		}
		_, absPath, _ = resolveRightFileDiskPath(wt, repoPath, open.Path)
	}
	entry := pg.loadOrGetRightImage(s, cacheKey, absPath)
	zoom := pg.getRightImageZoom(cacheKey)
	fmtLabel := ide.ImageFormatLabel(open.Title)
	if fmtLabel == "IMG" {
		fmtLabel = ide.ImageFormatLabel(open.Path)
	}
	errMsg := open.ErrMsg
	if errMsg == "" {
		errMsg = entry.errMsg
	}
	stepZoom := func(delta float32) {
		cur := zoom
		if cur <= 0 {
			cur = 1.0
		}
		pg.setRightImageZoom(s, cacheKey, cur+delta)
	}

	rawCopy := entry.rawBytes
	lbPath, lbTitle := absPath, open.Title
	revPath := absPath
	ide.ImageViewer(p, ide.ImageViewerProps{
		Path:        open.Path,
		Title:       open.Title,
		FormatLabel: fmtLabel,
		Width:       entry.width,
		Height:      entry.height,
		HasDims:     entry.hasDims,
		SizeLabel:   chat.FormatByteSize(int(entry.byteSize)),
		Zoom:        zoom,
		Image:       entry.src,
		Loading:     entry.loading,
		ErrMsg:      errMsg,
		ScrollState: pg.rightHubScrollState(s, "projects:image:"+open.Path),
		CanCopy:     len(rawCopy) > 0,
		CanLightbox: absPath != "" && pg.OnOpenImageLightbox != nil,
		CanReveal:   absPath != "",
		OnZoomOut:   func() { stepZoom(-0.25) },
		OnToggleZoom: func() {
			if zoom == 0 {
				pg.setRightImageZoom(s, cacheKey, 1.0)
			} else {
				pg.setRightImageZoom(s, cacheKey, 0)
			}
		},
		OnZoomIn:    func() { stepZoom(0.25) },
		OnCopyImage: func() { _ = platform.ClipboardWriteImage(rawCopy) },
		OnOpenLightbox: func() {
			if pg.OnOpenImageLightbox != nil {
				pg.OnOpenImageLightbox(s, lbPath, lbTitle)
			}
		},
		OnRevealInFinder: func() { _ = platform.RevealInFileManager(revPath) },
	})
}
