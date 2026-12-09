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

func BenchmarkFillLinearGradientRGBA1080p(b *testing.B) {
	img := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	stops := []DollyGradientStop{
		{Offset: 0.0, Color: "#0f172a"},
		{Offset: 0.5, Color: "#3b82f6"},
		{Offset: 1.0, Color: "#f8fafc"},
	}
	bounds := img.Bounds()
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		FillLinearGradientRGBA(img, bounds, 0, 0, 1, 1, stops)
	}
}

func BenchmarkApplyRoundedClipRGBA1080p(b *testing.B) {
	img := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 200, 210, 220, 255
	}
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		ApplyRoundedClipRGBA(img, 0, 0, 1920, 1080, 24)
	}
}

func BenchmarkApplyDropShadowRGBA1080p(b *testing.B) {
	dst := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	src := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	for y := 300; y < 780; y++ {
		for x := 560; x < 1360; x++ {
			src.SetRGBA(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	col := color.NRGBA{R: 0, G: 0, B: 0, A: 140}
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		ApplyDropShadowRGBA(dst, src, 0, 12, 16, col)
	}
}
