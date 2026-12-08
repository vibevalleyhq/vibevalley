package dolly

import (
	"image"
	"image/color"
	"testing"
)

func BenchmarkApplyBloomRGBA1080p(b *testing.B) {
	img := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	for y := 400; y < 600; y++ {
		for x := 800; x < 1100; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 255, G: 245, B: 220, A: 255})
		}
	}
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		ApplyBloomRGBA(img, 200, 12, 0.5)
	}
}
