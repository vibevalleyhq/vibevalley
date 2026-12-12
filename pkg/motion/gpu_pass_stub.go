//go:build !darwin || ios

package motion

import (
	"image"

	"github.com/egoist/mygo/ui"
)

type motionGPUHost struct{}

func newMotionGPUHost() (*motionGPUHost, error) { return &motionGPUHost{}, nil }
func (g *motionGPUHost) Close()               {}
func (g *motionGPUHost) CreateTarget(w, h int, format string) (int, error) {
	return 1, nil
}
func (g *motionGPUHost) CreateTargetLogical(w, h int, format string, lw, lh int) (int, error) {
	return 1, nil
}
func (g *motionGPUHost) ClearTarget(targetID int, r, gr, b, a float64) error {
	return nil
}
func (g *motionGPUHost) CompilePass(source, uniformsJSON, inputsJSON string) (int, error) {
	return 1, nil
}
func (g *motionGPUHost) RenderPass(passID, targetID int, uniformsJSON, inputIDsJSON, blend string) error {
	return nil
}
func (g *motionGPUHost) UploadRGBA(targetID int, img *image.RGBA, decodeSRGB, unpremult bool) error {
	return nil
}
func (g *motionGPUHost) UploadFloats(targetID int, data []float32) error {
	return nil
}
func (g *motionGPUHost) ReadbackBitmap(targetID int) *ui.Bitmap {
	return nil
}
func (g *motionGPUHost) ReadbackBitmapScaled(targetID, maxW, maxH int) *ui.Bitmap {
	return nil
}
