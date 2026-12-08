package components

import (
	"math"
	"sync"
	"sync/atomic"
	"unicode/utf16"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/rivo/uniseg"
	"vibevalley.dev/vibevalley/kit/cache"
)

// FrameArena is a reusable per-frame linear scratch allocator for GPU draw batches
// (rects, styled spans, polylines, float32 instance data) that resets in O(1) at frame end
// to avoid GC churn during 120fps rendering.
type FrameArena struct {
	rects    []myui.Rect
	spans    []myui.Span
	points   [][2]float32
	floats   []float32
	bytesBuf []byte
}

// NewFrameArena creates a lightweight FrameArena whose backing slices allocate lazily on first use.
func NewFrameArena() *FrameArena {
	return &FrameArena{}
}

// Reset reclaims all arena slices for the next frame without releasing backing arrays.
func (a *FrameArena) Reset() {
	clear(a.spans)
	a.rects = a.rects[:0]
	a.spans = a.spans[:0]
	a.points = a.points[:0]
	a.floats = a.floats[:0]
	a.bytesBuf = a.bytesBuf[:0]
}

// AllocRects reserves a contiguous slice of n Rects in the current frame.
func (a *FrameArena) AllocRects(n int) []myui.Rect {
	if n <= 0 {
		return nil
	}
	start := len(a.rects)
	if cap(a.rects)-start < n {
		next := make([]myui.Rect, start+n, max(cap(a.rects)*2, start+n))
		copy(next, a.rects)
		a.rects = next
	} else {
		a.rects = a.rects[:start+n]
		clear(a.rects[start:])
	}
	return a.rects[start : start+n : start+n]
}

// AllocSpans reserves a contiguous slice of n Spans in the current frame.
func (a *FrameArena) AllocSpans(n int) []myui.Span {
	if n <= 0 {
		return nil
	}
	start := len(a.spans)
	if cap(a.spans)-start < n {
		next := make([]myui.Span, start+n, max(cap(a.spans)*2, start+n))
		copy(next, a.spans)
		a.spans = next
	} else {
		a.spans = a.spans[:start+n]
		clear(a.spans[start:])
	}
	return a.spans[start : start+n : start+n]
}

// AllocPoints reserves a contiguous slice of n 2D polyline points in the current frame.
func (a *FrameArena) AllocPoints(n int) [][2]float32 {
	if n <= 0 {
		return nil
	}
	start := len(a.points)
	if cap(a.points)-start < n {
		next := make([][2]float32, start+n, max(cap(a.points)*2, start+n))
		copy(next, a.points)
		a.points = next
	} else {
		a.points = a.points[:start+n]
		clear(a.points[start:])
	}
	return a.points[start : start+n : start+n]
}

// AllocFloats reserves a contiguous slice of n float32 values (e.g. shader instance data).
func (a *FrameArena) AllocFloats(n int) []float32 {
	if n <= 0 {
		return nil
	}
	start := len(a.floats)
	if cap(a.floats)-start < n {
		next := make([]float32, start+n, max(cap(a.floats)*2, start+n))
		copy(next, a.floats)
		a.floats = next
	} else {
		a.floats = a.floats[:start+n]
		clear(a.floats[start:])
	}
	return a.floats[start : start+n : start+n]
}

// AllocBytes reserves a contiguous scratch byte slice of length n in the current frame.
func (a *FrameArena) AllocBytes(n int) []byte {
	if n <= 0 {
		return nil
	}
	start := len(a.bytesBuf)
	if cap(a.bytesBuf)-start < n {
		next := make([]byte, start+n, max(cap(a.bytesBuf)*2, start+n))
		copy(next, a.bytesBuf)
		a.bytesBuf = next
	} else {
		a.bytesBuf = a.bytesBuf[:start+n]
		clear(a.bytesBuf[start:])
	}
	return a.bytesBuf[start : start+n : start+n]
}

// TextFont describes typography parameters for retained text shaping.
type TextFont struct {
	Family     string
	Size       float32
	Weight     int
	Italic     bool
	LineHeight float32
}

// StyleAttr converts TextFont into a mygo/style.Attr.
func (f TextFont) StyleAttr() style.Attr {
	attrs := make([]style.Attr, 0, 5)
	if f.Family != "" {
		attrs = append(attrs, style.Font(f.Family))
	}
	if f.Size > 0 {
		attrs = append(attrs, style.FontSize(f.Size))
	}
	if f.Weight > 0 {
		attrs = append(attrs, style.FontWeight(f.Weight))
	}
	if f.Italic {
		attrs = append(attrs, style.Italic(true))
	}
	if f.LineHeight > 0 {
		attrs = append(attrs, style.LineHeight(f.LineHeight))
	}
	return style.Of(attrs...)
}

// LayoutKey identifies a retained shaped text layout by content fingerprint, quantized width,
// font parameters, and theme epoch.
type LayoutKey struct {
	NodeHash    uint64
	Revision    uint64
	ContentKey  cache.DigestKey
	WidthBucket int32
	FontHash    uint64
	ThemeEpoch  uint64
}

// ShapedEntry holds a cached retained text layout wrapped in strongly-typed drawing/geometry
// closures so callers never need to touch mygo's internal/text package.
type ShapedEntry struct {
	ID             uint64
	Width          float32
	Height         float32
	LineCount      int
	Draw           func(p *myui.Painter, x, y float32, c style.Color)
	DrawSpans      func(p *myui.Painter, spans []myui.Span, x, y float32, c style.Color)
	Caret          func(index int) myui.Rect
	IndexAt        func(pt myui.Point) int
	SelectionRects func(start, end int) []myui.Rect
}

// LayoutCache is a bounded byte-weighted retained text layout cache backed by kit/cache.
// Backing LRU storage is allocated lazily on the first Shape call so startup allocation is zero.
type LayoutCache struct {
	maxEntries int
	maxBytes   int
	initOnce   sync.Once
	lru        atomic.Pointer[cache.SyncByteWeightedLRU[LayoutKey, ShapedEntry]]
	nextID     atomic.Uint64
}

// NewLayoutCache creates a retained layout cache with maxEntries and byte budget maxBytes.
// Backing storage is lazily allocated on first use.
func NewLayoutCache(maxEntries, maxBytes int) *LayoutCache {
	if maxEntries <= 0 {
		maxEntries = 1024
	}
	if maxBytes <= 0 {
		maxBytes = 16 * 1024 * 1024
	}
	return &LayoutCache{
		maxEntries: maxEntries,
		maxBytes:   maxBytes,
	}
}

func (lc *LayoutCache) ensureLRU() *cache.SyncByteWeightedLRU[LayoutKey, ShapedEntry] {
	if lru := lc.lru.Load(); lru != nil {
		return lru
	}
	lc.initOnce.Do(func() {
		lc.lru.Store(cache.NewSyncByteWeightedLRU[LayoutKey, ShapedEntry](lc.maxEntries, lc.maxBytes))
	})
	return lc.lru.Load()
}

// QuantizeWidth buckets a layout wrap width into 4 DIP increments to avoid cache thrashing during live resize.
func QuantizeWidth(width float32) int32 {
	if width <= 0 {
		return 0
	}
	return int32(math.Round(float64(width)/4.0)) * 4
}

func fontFingerprint(f TextFont) uint64 {
	h := cache.HashStr(f.Family)
	h ^= uint64(math.Float32bits(f.Size)) * 0x9e3779b97f4a7c15
	h ^= uint64(f.Weight) * 0xbf58476d1ce4e5b9
	if f.Italic {
		h ^= 0x94d049bb133111eb
	}
	h ^= uint64(math.Float32bits(f.LineHeight)) * 0x517cc1b727220a95
	return h
}

func estimateLayoutBytes(textLen int, lines int) int {
	if lines < 1 {
		lines = 1
	}
	return 128 + textLen*12 + lines*64
}

// ShapeText returns a cached retained layout for plain text or shapes and caches it on miss.
func (lc *LayoutCache) ShapeText(nodeID string, revision uint64, text string, font TextFont, width float32, themeEpoch uint64) ShapedEntry {
	wb := QuantizeWidth(width)
	key := LayoutKey{
		NodeHash:    cache.HashStr(nodeID),
		Revision:    revision,
		ContentKey:  cache.MakeDigestKey(text),
		WidthBucket: wb,
		FontHash:    fontFingerprint(font),
		ThemeEpoch:  themeEpoch,
	}
	lru := lc.ensureLRU()
	if entry, ok := lru.Get(key); ok {
		return entry
	}
	l := myui.ShapeText(text, font.StyleAttr(), float32(wb))
	id := lc.nextID.Add(1)
	entry := ShapedEntry{
		ID:        id,
		Width:     l.Width,
		Height:    l.Height,
		LineCount: len(l.Lines),
		Draw: func(p *myui.Painter, x, y float32, c style.Color) {
			p.Text(l, x, y, c)
		},
		DrawSpans: func(p *myui.Painter, spans []myui.Span, x, y float32, c style.Color) {
			p.TextSpans(l, spans, x, y, c)
		},
		Caret: func(index int) myui.Rect {
			cx, cy, ch := l.Caret(index)
			return myui.Rect{X: cx, Y: cy, W: 1.5, H: ch}
		},
		IndexAt: func(pt myui.Point) int {
			return l.IndexAt(pt.X, pt.Y)
		},
		SelectionRects: func(start, end int) []myui.Rect {
			raw := l.Selection(start, end)
			out := make([]myui.Rect, len(raw))
			for i, r := range raw {
				out[i] = myui.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H}
			}
			return out
		},
	}
	lru.Insert(key, entry, estimateLayoutBytes(len(text), entry.LineCount))
	return entry
}

// ShapeRichText returns a cached retained layout for styled spans or shapes and caches it on miss.
func (lc *LayoutCache) ShapeRichText(nodeID string, revision uint64, digestSource string, spans []myui.Span, font TextFont, width float32, themeEpoch uint64) ShapedEntry {
	wb := QuantizeWidth(width)
	key := LayoutKey{
		NodeHash:    cache.HashStr(nodeID),
		Revision:    revision,
		ContentKey:  cache.MakeDigestKey(digestSource),
		WidthBucket: wb,
		FontHash:    fontFingerprint(font),
		ThemeEpoch:  themeEpoch,
	}
	lru := lc.ensureLRU()
	if entry, ok := lru.Get(key); ok {
		return entry
	}
	l := myui.ShapeRichText(spans, font.StyleAttr(), float32(wb))
	id := lc.nextID.Add(1)
	copiedSpans := make([]myui.Span, len(spans))
	copy(copiedSpans, spans)
	entry := ShapedEntry{
		ID:        id,
		Width:     l.Width,
		Height:    l.Height,
		LineCount: len(l.Lines),
		Draw: func(p *myui.Painter, x, y float32, c style.Color) {
			p.TextSpans(l, copiedSpans, x, y, c)
		},
		DrawSpans: func(p *myui.Painter, sp []myui.Span, x, y float32, c style.Color) {
			p.TextSpans(l, sp, x, y, c)
		},
		Caret: func(index int) myui.Rect {
			cx, cy, ch := l.Caret(index)
			return myui.Rect{X: cx, Y: cy, W: 1.5, H: ch}
		},
		IndexAt: func(pt myui.Point) int {
			return l.IndexAt(pt.X, pt.Y)
		},
		SelectionRects: func(start, end int) []myui.Rect {
			raw := l.Selection(start, end)
			out := make([]myui.Rect, len(raw))
			for i, r := range raw {
				out[i] = myui.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H}
			}
			return out
		},
	}
	lru.Insert(key, entry, estimateLayoutBytes(len(digestSource)+len(spans)*24, entry.LineCount))
	return entry
}

// Stats returns byte-weighted cache diagnostics without allocating backing storage on an unused cache.
func (lc *LayoutCache) Stats() cache.ByteCacheStats {
	if lc == nil {
		return cache.ByteCacheStats{}
	}
	if lru := lc.lru.Load(); lru != nil {
		return lru.ByteStats()
	}
	return cache.ByteCacheStats{MaxEntries: lc.maxEntries, MaxBytes: lc.maxBytes}
}

// Clear evicts all cached text layouts.
func (lc *LayoutCache) Clear() {
	if lc == nil {
		return
	}
	if lru := lc.lru.Load(); lru != nil {
		lru.Clear()
	}
}

// GraphemeCount returns the number of UAX #29 grapheme clusters in s.
func GraphemeCount(s string) int {
	return uniseg.GraphemeClusterCount(s)
}

// StringDisplayWidth returns the monospace cell display width of s via uniseg.
func StringDisplayWidth(s string) int {
	return uniseg.StringWidth(s)
}

// NextGraphemeUTF16 returns the next UTF-16 grapheme cluster boundary after utf16Offset.
func NextGraphemeUTF16(s string, utf16Offset int) int {
	if utf16Offset < 0 {
		utf16Offset = 0
	}
	gr := uniseg.NewGraphemes(s)
	pos := 0
	for gr.Next() {
		clusterLen := len(utf16.Encode(gr.Runes()))
		next := pos + clusterLen
		if next > utf16Offset {
			return next
		}
		pos = next
	}
	return pos
}

// PrevGraphemeUTF16 returns the previous UTF-16 grapheme cluster boundary before utf16Offset.
func PrevGraphemeUTF16(s string, utf16Offset int) int {
	if utf16Offset <= 0 {
		return 0
	}
	gr := uniseg.NewGraphemes(s)
	pos := 0
	for gr.Next() {
		clusterLen := len(utf16.Encode(gr.Runes()))
		next := pos + clusterLen
		if next >= utf16Offset {
			return pos
		}
		pos = next
	}
	return pos
}
