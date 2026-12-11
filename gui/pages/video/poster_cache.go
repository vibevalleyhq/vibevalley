package video

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
)

func posterCacheDir() string {
	if home := os.Getenv("VIBEVALLEY_HOME"); home != "" {
		return filepath.Join(home, "cache", "film-posters")
	}
	if dir, err := os.UserCacheDir(); err == nil && dir != "" {
		return filepath.Join(dir, "vibevalley", "film-posters")
	}
	return filepath.Join(os.TempDir(), "vibevalley-film-posters")
}

func posterCacheKey(entry *motionCatalogEntry) string {
	raw := fmt.Sprintf("%s|%d|%.2f", entry.Root, entry.ModifiedUnix, entry.PosterTime)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:8]) + ".png"
}

func (st *Page) ensurePosterSemLocked() chan struct{} {
	if st.posterSem == nil {
		st.posterSem = make(chan struct{}, 2)
	}
	return st.posterSem
}

// PosterBitmapOrQueue returns a cached gallery poster bitmap without waking MetalSession on hits.
// On cold miss, it loads from disk cache or renders once in the background, writes the PNG cache,
// and immediately trims the bundle's GPU pools so idle gallery cards hold zero active VRAM pools.
func (st *Page) PosterBitmapOrQueue(s *shell.Shell, entry *motionCatalogEntry, cardEl myui.Element) *myui.Bitmap {
	if st == nil || entry == nil || entry.Motion == nil {
		return nil
	}
	entry.posterMu.Lock()
	if entry.posterBM != nil {
		bm := entry.posterBM
		entry.posterMu.Unlock()
		return bm
	}
	if entry.posterQueued || s == nil || s.Host == nil || s.Host.MainWindow() == nil {
		entry.posterMu.Unlock()
		return nil
	}
	entry.posterQueued = true
	entry.posterMu.Unlock()

	st.mu.Lock()
	sem := st.ensurePosterSemLocked()
	tg := st.ensureExportTasksLocked()
	st.mu.Unlock()

	cachePath := filepath.Join(posterCacheDir(), posterCacheKey(entry))
	mproj := entry.Motion
	posterTime := entry.PosterTime
	tg.Go("video-poster-cache", func(ctx context.Context) {
		select {
		case sem <- struct{}{}:
			defer func() { <-sem }()
		case <-ctx.Done():
			return
		}
		var bm *myui.Bitmap
		if raw, err := os.ReadFile(cachePath); err == nil && len(raw) > 0 {
			if dec, derr := myui.DecodeBitmap(raw); derr == nil {
				bm = dec
			}
		}
		if bm == nil && ctx.Err() == nil {
			// Yield cold GPU poster renders while the user is inside Studio so gallery cards
			// never contend for the shared Metal command queue during active playback.
			for ctx.Err() == nil {
				if inStudio, _ := st.StudioPlaybackState(); !inStudio {
					break
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(150 * time.Millisecond):
				}
			}
			rgba, err := mproj.RenderThumb(posterTime, 384, 216)
			if err == nil && rgba != nil {
				bm = myui.NewBitmap(rgba)
				var buf bytes.Buffer
				if png.Encode(&buf, rgba) == nil {
					if os.MkdirAll(filepath.Dir(cachePath), 0o755) == nil {
						tmp := cachePath + ".tmp"
						if os.WriteFile(tmp, buf.Bytes(), 0o600) == nil {
							_ = os.Rename(tmp, cachePath)
						}
					}
				}
			}
		}
		entry.posterMu.Lock()
		entry.posterBM = bm
		if bm == nil {
			entry.posterQueued = false
		}
		entry.posterMu.Unlock()
		if bm != nil && s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(func() {
				if cardEl.Valid() {
					cardEl.Repaint()
				}
			})
		}
	})
	return nil
}
