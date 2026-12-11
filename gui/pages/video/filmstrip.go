package video

import (
	"context"
	"fmt"
	"math"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
)

const (
	filmstripTileCount = 14
	hoverThumbBuckets  = 120
	maxHoverThumbCache = 32
)

// ensureFilmstripAsync renders 14 aspect-fitted timeline filmstrip thumbnails in the background
// once when a project opens in a live desktop window, then repaints the timeline canvas.
func (st *Page) ensureFilmstripAsync(s *shell.Shell, entry *motionCatalogEntry) {
	if st == nil || entry == nil || entry.Motion == nil || s == nil || s.Host == nil || s.Host.MainWindow() == nil {
		return
	}
	entry.filmstripMu.Lock()
	if len(entry.filmstripTiles) > 0 || entry.filmstripLoading {
		entry.filmstripMu.Unlock()
		return
	}
	entry.filmstripLoading = true
	entry.filmstripMu.Unlock()

	st.mu.Lock()
	tg := st.ensureExportTasksLocked()
	st.mu.Unlock()

	mproj := entry.Motion
	dur := math.Max(0.1, entry.DurationSecs)
	tg.Go("video-filmstrip", func(ctx context.Context) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(600 * time.Millisecond):
		}
		tiles := make([]*myui.Bitmap, 0, filmstripTileCount)
		for i := range filmstripTileCount {
			if ctx.Err() != nil {
				break
			}
			for ctx.Err() == nil {
				st.mu.Lock()
				busy := st.Playing || st.scrubbing || (!st.lastPlayTick.IsZero() && time.Since(st.lastPlayTick) < 400*time.Millisecond)
				st.mu.Unlock()
				if !busy {
					break
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(100 * time.Millisecond):
				}
			}
			if ctx.Err() != nil {
				break
			}
			t := (float64(i) + 0.5) / float64(filmstripTileCount) * dur
			rgba, err := mproj.RenderThumb(t, 128, 72)
			if err != nil || rgba == nil {
				continue
			}
			tiles = append(tiles, myui.NewBitmap(rgba))
		}
		entry.filmstripMu.Lock()
		entry.filmstripTiles = tiles
		entry.filmstripLoading = false
		entry.filmstripMu.Unlock()
		if len(tiles) > 0 && s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(func() {
				st.RepaintPlayhead()
			})
		}
	})
}

// FilmstripTiles returns a thread-safe slice of cached timeline filmstrip thumbnails.
func (st *Page) FilmstripTiles(entry *motionCatalogEntry) []*myui.Bitmap {
	if entry == nil {
		return nil
	}
	entry.filmstripMu.Lock()
	defer entry.filmstripMu.Unlock()
	if len(entry.filmstripTiles) == 0 {
		return nil
	}
	out := make([]*myui.Bitmap, len(entry.filmstripTiles))
	copy(out, entry.filmstripTiles)
	return out
}

// HoverPreviewBitmap returns a cached thumbnail for timeline hover scrubbing at tSecs,
// queuing an asynchronous GPU thumbnail render on cache miss (bounded to 2 concurrent jobs).
func (st *Page) HoverPreviewBitmap(s *shell.Shell, entry *motionCatalogEntry, tSecs float64, repaintEl myui.Element) *myui.Bitmap {
	if st == nil || entry == nil || entry.Motion == nil {
		return nil
	}
	dur := math.Max(0.1, entry.DurationSecs)
	ratio := math.Max(0, math.Min(1, tSecs/dur))
	bucket := int(math.Round(ratio * float64(hoverThumbBuckets)))
	key := fmt.Sprintf("%s:%d", entry.ID, bucket)

	st.hoverThumbMu.Lock()
	if st.hoverThumbCache == nil {
		st.hoverThumbCache = make(map[string]*myui.Bitmap, maxHoverThumbCache)
	}
	if st.hoverThumbInFlight == nil {
		st.hoverThumbInFlight = make(map[string]bool, 4)
	}
	if bm, ok := st.hoverThumbCache[key]; ok {
		st.hoverThumbMu.Unlock()
		return bm
	}
	if st.hoverThumbInFlight[key] || len(st.hoverThumbInFlight) >= 2 || s == nil || s.Host == nil || s.Host.MainWindow() == nil {
		st.hoverThumbMu.Unlock()
		return nil
	}
	st.hoverThumbInFlight[key] = true
	st.hoverThumbMu.Unlock()

	st.mu.Lock()
	tg := st.ensureExportTasksLocked()
	st.mu.Unlock()

	bucketTime := float64(bucket) / float64(hoverThumbBuckets) * dur
	mproj := entry.Motion
	tg.Go("video-hover-thumb", func(_ context.Context) {
		rgba, err := mproj.RenderThumb(bucketTime, 192, 108)
		var bm *myui.Bitmap
		if err == nil && rgba != nil {
			bm = myui.NewBitmap(rgba)
		}
		st.hoverThumbMu.Lock()
		delete(st.hoverThumbInFlight, key)
		if bm != nil {
			if len(st.hoverThumbCache) >= maxHoverThumbCache {
				clear(st.hoverThumbCache)
			}
			st.hoverThumbCache[key] = bm
		}
		st.hoverThumbMu.Unlock()
		if bm != nil && s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(func() {
				if repaintEl.Valid() {
					repaintEl.Repaint()
				}
			})
		}
	})
	return nil
}
