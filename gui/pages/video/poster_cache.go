package video

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/pkg/motion"
)

type cachedProjectMeta struct {
	Title        string  `json:"title,omitempty"`
	Width        int     `json:"width,omitempty"`
	Height       int     `json:"height,omitempty"`
	FPS          int     `json:"fps,omitempty"`
	DurationSecs float64 `json:"duration_secs,omitempty"`
	PosterTime   float64 `json:"poster_time,omitempty"`
}

func posterCacheDir() string {
	if home := os.Getenv("VIBEVALLEY_HOME"); home != "" {
		return filepath.Join(home, "cache", "film-posters")
	}
	if dir, err := os.UserCacheDir(); err == nil && dir != "" {
		return filepath.Join(dir, "vibevalley", "film-posters")
	}
	return filepath.Join(os.TempDir(), "vibevalley-film-posters")
}

func posterCacheBaseKey(root string, modUnix int64) string {
	raw := fmt.Sprintf("v3|%s|%d", root, modUnix)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:8])
}

func posterPNGCachePath(root string, modUnix int64) string {
	return filepath.Join(posterCacheDir(), posterCacheBaseKey(root, modUnix)+".png")
}

func posterMetaCachePath(root string, modUnix int64) string {
	return filepath.Join(posterCacheDir(), posterCacheBaseKey(root, modUnix)+".json")
}

func readCachedProjectMeta(root string, modUnix int64) (cachedProjectMeta, bool) {
	if root == "" {
		return cachedProjectMeta{}, false
	}
	raw, err := os.ReadFile(posterMetaCachePath(root, modUnix))
	if err != nil || len(raw) == 0 {
		return cachedProjectMeta{}, false
	}
	var meta cachedProjectMeta
	if json.Unmarshal(raw, &meta) != nil {
		return cachedProjectMeta{}, false
	}
	return meta, true
}

func writeCachedProjectMeta(root string, modUnix int64, meta cachedProjectMeta) {
	if root == "" {
		return
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		return
	}
	dst := posterMetaCachePath(root, modUnix)
	if os.MkdirAll(filepath.Dir(dst), 0o755) != nil {
		return
	}
	tmp := dst + ".tmp"
	if os.WriteFile(tmp, raw, 0o600) == nil {
		_ = os.Rename(tmp, dst)
	}
}

func (st *Page) ensurePosterSemLocked() chan struct{} {
	if st.posterSem == nil {
		st.posterSem = make(chan struct{}, 2)
	}
	return st.posterSem
}

// PosterBitmapOrQueue returns a cached gallery poster bitmap without waking MetalSession on hits.
// Warm PNG disk cache hits bypass the GPU render semaphore and decode immediately.
// On cold miss, it lazily opens the project in the background, renders a 384x216 poster PNG,
// writes both poster PNG and metadata JSON to disk cache, and closes the temporary runtime so
// idle gallery cards hold zero active JS VMs or VRAM pools.
func (st *Page) PosterBitmapOrQueue(s *shell.Shell, entry *motionCatalogEntry, cardEl myui.Element) *myui.Bitmap {
	if st == nil || entry == nil {
		return nil
	}
	entry.loadMu.Lock()
	hasSource := entry.Motion != nil || entry.Root != ""
	entry.loadMu.Unlock()
	if !hasSource {
		return nil
	}
	entry.posterMu.Lock()
	if entry.posterBM != nil {
		bm := entry.posterBM
		entry.posterMu.Unlock()
		return bm
	}
	if inStudio, _ := st.StudioPlaybackState(); inStudio || entry.posterQueued || s == nil || s.Host == nil || s.Host.MainWindow() == nil {
		entry.posterMu.Unlock()
		return nil
	}
	entry.posterQueued = true
	entry.posterMu.Unlock()

	st.mu.Lock()
	sem := st.ensurePosterSemLocked()
	tg := st.ensureExportTasksLocked()
	st.mu.Unlock()

	root := entry.Root
	modUnix := entry.ModifiedUnix
	cachePath := posterPNGCachePath(root, modUnix)
	tg.Go("video-poster-cache", func(ctx context.Context) {
		var bm *myui.Bitmap
		metaUpdated := false

		// Fast path: disk-cached PNG bypasses the cold GPU render semaphore completely.
		if root != "" {
			if raw, err := os.ReadFile(cachePath); err == nil && len(raw) > 0 {
				if dec, derr := myui.DecodeBitmap(raw); derr == nil {
					bm = dec
				}
			}
			if bm != nil && entry.DurationSecs <= 0 {
				if meta, ok := readCachedProjectMeta(root, modUnix); ok {
					st.mu.Lock()
					applyCachedMetaToEntryLocked(entry, meta)
					st.mu.Unlock()
					metaUpdated = true
				}
			}
		}

		// Cold path: throttle GPU poster renders and yield immediately if the user enters Studio.
		if bm == nil && ctx.Err() == nil {
			if inStudio, _ := st.StudioPlaybackState(); inStudio || st.IsPlaybackBusy() {
				entry.posterMu.Lock()
				entry.posterQueued = false
				entry.posterMu.Unlock()
				return
			}
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			if inStudio, _ := st.StudioPlaybackState(); ctx.Err() != nil || inStudio || st.IsPlaybackBusy() {
				entry.posterMu.Lock()
				entry.posterQueued = false
				entry.posterMu.Unlock()
				return
			}

			var mproj *motion.Project
			var tmpProj *motion.Project
			if root != "" {
				if opened, oerr := motion.OpenProject(root); oerr == nil {
					tmpProj = opened
					mproj = opened
				}
			} else {
				entry.loadMu.Lock()
				mproj = entry.Motion
				entry.loadMu.Unlock()
			}
			if mproj != nil {
				if inStudio, _ := st.StudioPlaybackState(); !inStudio && !st.IsPlaybackBusy() {
					posterTime := mproj.PosterTime
					if posterTime <= 0 {
						posterTime = entry.PosterTime
					}
					st.mu.Lock()
					metaUpdated = applyMotionMetaToEntryLocked(entry, mproj)
					st.mu.Unlock()
					if root != "" {
						writeCachedProjectMeta(root, modUnix, cachedProjectMeta{
							Title:        entry.Name,
							Width:        entry.Width,
							Height:       entry.Height,
							FPS:          entry.FPS,
							DurationSecs: entry.DurationSecs,
							PosterTime:   posterTime,
						})
					}
					if rgba, err := mproj.RenderThumb(posterTime, 384, 216); err == nil && rgba != nil {
						bm = myui.NewBitmap(rgba)
						if root != "" {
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
				}
			}
			if tmpProj != nil {
				tmpProj.Close()
			}
		}

		entry.posterMu.Lock()
		entry.posterBM = bm
		if bm == nil {
			entry.posterQueued = false
		}
		entry.posterMu.Unlock()
		if (bm != nil || metaUpdated) && s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(func() {
				if metaUpdated {
					st.bump(s)
				} else if cardEl.Valid() {
					cardEl.Repaint()
				}
			})
		}
	})
	return nil
}
