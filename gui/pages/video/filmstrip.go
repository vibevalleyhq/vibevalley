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
	if st == nil || entry == nil || s == nil || s.Host == nil || s.Host.MainWindow() == nil {
		return
	}
	entry.loadMu.Lock()
	hasMotion := entry.Motion != nil || entry.Root != ""
	entry.loadMu.Unlock()
	if !hasMotion {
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
	sem := st.ensurePosterSemLocked()
	tg := st.ensureExportTasksLocked()
	st.mu.Unlock()

	dur := math.Max(0.1, entry.DurationSecs)
	tg.Go("video-filmstrip", func(ctx context.Context) {
		var tiles []*myui.Bitmap
		defer func() {
			entry.filmstripMu.Lock()
			if len(tiles) > 0 {
				entry.filmstripTiles = tiles
			}
			entry.filmstripLoading = false
			entry.filmstripMu.Unlock()
		}()
		select {
		case <-ctx.Done():
			return
		case <-time.After(600 * time.Millisecond):
		}
		out := make([]*myui.Bitmap, 0, filmstripTileCount)
		for i := range filmstripTileCount {
			for ctx.Err() == nil {
				st.mu.Lock()
				stillActive := st.ActiveProjectID == entry.ID
				st.mu.Unlock()
				if !stillActive {
					return
				}
				if !st.IsPlaybackBusy() {
					break
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(120 * time.Millisecond):
				}
			}
			if ctx.Err() != nil {
				return
			}
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			mproj := entry.ensureThumbMotion()
			var rgbaErr error
			var bm *myui.Bitmap
			if mproj != nil && !st.IsPlaybackBusy() {
				t := (float64(i) + 0.5) / float64(filmstripTileCount) * dur
				rgba, err := mproj.RenderThumb(t, 128, 72)
				rgbaErr = err
				if err == nil && rgba != nil {
					bm = myui.NewBitmap(rgba)
				}
			}
			<-sem
			if rgbaErr == nil && bm != nil {
				out = append(out, bm)
			}
		}
		tiles = out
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
// queuing an asynchronous thumbnail render on an isolated runtime only while playback is idle.
func (st *Page) HoverPreviewBitmap(s *shell.Shell, entry *motionCatalogEntry, tSecs float64, repaintEl myui.Element) *myui.Bitmap {
	if st == nil || entry == nil {
		return nil
	}
	entry.loadMu.Lock()
	hasMotion := entry.Motion != nil || entry.Root != ""
	entry.loadMu.Unlock()
	if !hasMotion {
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
	st.hoverThumbMu.Unlock()

	// Never launch background RenderStill jobs while playing or scrubbing.
	if st.IsPlaybackBusy() || s == nil || s.Host == nil || s.Host.MainWindow() == nil {
		return nil
	}

	st.hoverThumbMu.Lock()
	if bm, ok := st.hoverThumbCache[key]; ok {
		st.hoverThumbMu.Unlock()
		return bm
	}
	if st.hoverThumbInFlight[key] || len(st.hoverThumbInFlight) >= 2 {
		st.hoverThumbMu.Unlock()
		return nil
	}
	st.hoverThumbInFlight[key] = true
	st.hoverThumbMu.Unlock()

	st.mu.Lock()
	sem := st.ensurePosterSemLocked()
	tg := st.ensureExportTasksLocked()
	st.mu.Unlock()

	bucketTime := float64(bucket) / float64(hoverThumbBuckets) * dur
	tg.Go("video-hover-thumb", func(ctx context.Context) {
		var bm *myui.Bitmap
		select {
		case sem <- struct{}{}:
			if ctx.Err() == nil && !st.IsPlaybackBusy() {
				if mproj := entry.ensureThumbMotion(); mproj != nil && !st.IsPlaybackBusy() {
					if rgba, err := mproj.RenderThumb(bucketTime, 192, 108); err == nil && rgba != nil {
						bm = myui.NewBitmap(rgba)
					}
				}
			}
			<-sem
		case <-ctx.Done():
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
