package video

import "math"

func isNative4K(w, h int) bool {
	return max(w, h) >= 3840 || min(w, h) >= 2160
}

// Canonical1080pCanvas normalizes any aspect ratio to its canonical 1080p logical canvas dimensions
// (1920x1080 for 16:9 landscape, 1080x1920 for 9:16 portrait, 1080x1350 for 4:5).
func Canonical1080pCanvas(w, h int) (int, int) {
	if w <= 0 || h <= 0 {
		return 1920, 1080
	}
	if w >= h {
		cw := max(2, int(math.Round(1080.0*float64(w)/float64(h)))&^1)
		return cw, 1080
	}
	ch := max(2, int(math.Round(1080.0*float64(h)/float64(w)))&^1)
	return 1080, ch
}

// EffectiveProjectFPS returns the project's target frame rate.
func EffectiveProjectFPS(proj *motionCatalogEntry) int {
	if proj == nil {
		return 60
	}
	return max(1, proj.FPS)
}

func bundleStageDims(proj *motionCatalogEntry) (float32, float32) {
	if proj == nil {
		return 1920, 1080
	}
	if proj.Motion != nil && proj.Motion.Stage.Width > 0 && proj.Motion.Stage.Height > 0 {
		return float32(proj.Motion.Stage.Width), float32(proj.Motion.Stage.Height)
	}
	return float32(max(1, proj.Width)), float32(max(1, proj.Height))
}
