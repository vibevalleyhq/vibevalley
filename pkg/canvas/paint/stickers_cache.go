package paint

import (
	"container/list"
	"crypto/sha256"
	"sync"

	"github.com/egoist/mygo/ui"
)

const (
	svgDrawingCacheCapacity = 64
	svgDrawingCacheMaxBytes = 4 * 1024 * 1024
)

// StickerCacheStats reports telemetry for the parsed SVG drawing cache.
type StickerCacheStats struct {
	Hits       uint64
	Misses     uint64
	Evictions  uint64
	Entries    int
	Bytes      int
	MaxEntries int
	MaxBytes   int
}

type svgCacheKey struct {
	length int
	sum    [32]byte
}

type svgCacheEntry struct {
	key    svgCacheKey
	svg    *ui.SVG
	weight int
}

type svgCache struct {
	mu         sync.Mutex
	order      *list.List
	items      map[svgCacheKey]*list.Element
	curBytes   int
	maxEntries int
	maxBytes   int
	hits       uint64
	misses     uint64
	evictions  uint64
}

var globalSVGCache = &svgCache{
	order:      list.New(),
	items:      make(map[svgCacheKey]*list.Element),
	maxEntries: svgDrawingCacheCapacity,
	maxBytes:   svgDrawingCacheMaxBytes,
}

// CachedSVGDrawing parses and caches a *ui.SVG for rendering on ui.Painter.
func CachedSVGDrawing(svgMarkup string) *ui.SVG {
	key := svgCacheKey{
		length: len(svgMarkup),
		sum:    sha256.Sum256([]byte(svgMarkup)),
	}
	globalSVGCache.mu.Lock()
	if elem, ok := globalSVGCache.items[key]; ok {
		globalSVGCache.order.MoveToFront(elem)
		globalSVGCache.hits++
		val := elem.Value.(*svgCacheEntry).svg
		globalSVGCache.mu.Unlock()
		return val
	}
	globalSVGCache.misses++
	globalSVGCache.mu.Unlock()

	parsed, err := ui.ParseSVG([]byte(svgMarkup))
	if err != nil {
		parsed = nil
	}
	weight := 64
	if parsed != nil {
		weight = max(len(svgMarkup)*4, 256)
	}

	globalSVGCache.mu.Lock()
	defer globalSVGCache.mu.Unlock()
	if elem, ok := globalSVGCache.items[key]; ok {
		globalSVGCache.order.MoveToFront(elem)
		return elem.Value.(*svgCacheEntry).svg
	}
	entry := &svgCacheEntry{key: key, svg: parsed, weight: weight}
	elem := globalSVGCache.order.PushFront(entry)
	globalSVGCache.items[key] = elem
	globalSVGCache.curBytes += weight

	for (globalSVGCache.order.Len() > globalSVGCache.maxEntries || globalSVGCache.curBytes > globalSVGCache.maxBytes) && globalSVGCache.order.Len() > 1 {
		back := globalSVGCache.order.Back()
		if back == nil {
			break
		}
		ev := back.Value.(*svgCacheEntry)
		globalSVGCache.order.Remove(back)
		delete(globalSVGCache.items, ev.key)
		globalSVGCache.curBytes -= ev.weight
		globalSVGCache.evictions++
	}
	return parsed
}
