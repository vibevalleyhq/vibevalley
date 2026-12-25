//go:build !darwin || ios

package motion

import "image"

func cgRasterizeLayer(string, int, int, []drawCmd) (*image.RGBA, bool) {
	return nil, false
}
