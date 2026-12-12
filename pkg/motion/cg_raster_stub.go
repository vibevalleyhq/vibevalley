//go:build !darwin || ios

package motion

import "image"

func cgRasterizeLayer(string, int, int, []DrawCmd) (*image.RGBA, bool) {
	return nil, false
}
