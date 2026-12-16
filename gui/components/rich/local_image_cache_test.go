package rich

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

func writeTestPNG(t *testing.T, dir, name string, w, h int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{R: uint8(x * 7), G: uint8(y * 11), B: 180, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("write png: %v", err)
	}
	return p
}

func TestLocalMarkdownImageAsyncDecodeAndByteWeightedLRU(t *testing.T) {
	// Configure a small byte-weighted LRU (max 4 entries, 256 bytes = 4 x 4x4 RGBA images).
	resetLocalImageCacheForTest(4, 256)
	t.Cleanup(func() {
		resetLocalImageCacheForTest(defaultLocalImgCacheEntries, defaultLocalImgCacheBytes)
	})

	dir := t.TempDir()
	for i := range 6 {
		writeTestPNG(t, dir, fmt.Sprintf("img-%d.png", i), 4, 4) // 4*4*4 = 64 bytes each
	}

	// Render first uncached image: UI thread must return immediately with placeholder
	// (no synchronous decode on first frame), then show image once worker finishes.
	tester := myui.NewTester(func() {
		VvMarkdown(design.LightPalette, VvMarkdownProps{
			Source:  "![Hero](img-0.png)",
			BaseDir: dir,
		})
	}, 400, 240)
	defer tester.Close()

	waitLocalImageLoadsForTest()
	tester.Frame()

	key0 := localImgCacheKey{rawSrc: "img-0.png", baseDir: dir}
	entry, ok := getLocalImgCache().Get(key0)
	if !ok || entry.status != localImgReady || entry.src == nil {
		t.Fatalf("expected img-0.png cached and decoded, got ok=%v entry=%+v", ok, entry)
	}
	if !entry.hasDims || entry.w != 4 || entry.h != 4 {
		t.Fatalf("expected dimensions (4,4) derived directly from decoded image, got (%v,%v,hasDims=%v)", entry.w, entry.h, entry.hasDims)
	}

	// Load 5 more images through the async worker to verify byte-weighted LRU eviction
	// (keeps recent entries without clearing the whole cache).
	for i := 1; i < 6; i++ {
		enqueueLocalImageLoad(localImgCacheKey{rawSrc: fmt.Sprintf("img-%d.png", i), baseDir: dir}, nil)
	}
	waitLocalImageLoadsForTest()

	stats := getLocalImgCache().ByteStats()
	if stats.Entries > 4 {
		t.Fatalf("expected LRU entry bound <= 4, got %d", stats.Entries)
	}
	if stats.CurrentBytes > 256 {
		t.Fatalf("expected byte-weighted LRU budget <= 256, got %d", stats.CurrentBytes)
	}
	if stats.Evictions == 0 {
		t.Fatalf("expected LRU evictions > 0 after inserting 6 images into 4-entry budget")
	}
	// Most recent image must remain cached (no full-table clear).
	if _, ok := getLocalImgCache().Get(localImgCacheKey{rawSrc: "img-5.png", baseDir: dir}); !ok {
		t.Fatalf("expected most recent image img-5.png to remain in LRU cache")
	}
}
