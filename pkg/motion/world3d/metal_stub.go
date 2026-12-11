//go:build !darwin || ios

package world3d

import "github.com/egoist/mygo/ui"

func renderMetal(_ *SceneSpec, _, _ int, _ LayerRasterizer) *ui.Bitmap {
	return nil
}
