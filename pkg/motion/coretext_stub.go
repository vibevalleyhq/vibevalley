//go:build !darwin || ios

package motion

import "github.com/egoist/mygo/ui"

type ctRenderedLine struct {
	bm          *ui.Bitmap
	pad         float32
	baseFromTop float32
	width       float32
	ascent      float32
	desc        float32
	pixW        int
	pixH        int
	hiDPI       float32
}

func registerCoreTextFontFile(string) {}

func coreTextAvailable() bool { return false }

func coreTextMeasure(string, string, float64) (float64, bool) { return 0, false }

func coreTextRenderLine(string, string, float64, int, bool, float64, RGBAf, bool, RGBAf, float64) (*ctRenderedLine, bool) {
	return nil, false
}
