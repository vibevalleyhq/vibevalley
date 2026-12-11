//go:build !darwin || ios

package motion

import (
	"image"

	"github.com/egoist/mygo/ui"
)

type dollyGPUHost struct{}

func newDollyGPUHost() (*dollyGPUHost, error) { return &dollyGPUHost{}, nil }
func (g *dollyGPUHost) Close()               {}
func (g *dollyGPUHost) CreateTarget(w, h int, format string) (int, error) {
	return 1, nil
}
func (g *dollyGPUHost) CreateTargetLogical(w, h int, format string, lw, lh int) (int, error) {
	return 1, nil
}
func (g *dollyGPUHost) ClearTarget(targetID int, r, gr, b, a float64) error {
	return nil
}
func (g *dollyGPUHost) CompilePass(source, uniformsJSON, inputsJSON string) (int, error) {
	return 1, nil
}
func (g *dollyGPUHost) RenderPass(passID, targetID int, uniformsJSON, inputIDsJSON, blend string) error {
	return nil
}
func (g *dollyGPUHost) UploadRGBA(targetID int, img *image.RGBA, decodeSRGB bool) error {
	return nil
}
func (g *dollyGPUHost) UploadFloats(targetID int, data []float32) error {
	return nil
}
func (g *dollyGPUHost) ReadbackBitmap(targetID int) *ui.Bitmap {
	return nil
}
