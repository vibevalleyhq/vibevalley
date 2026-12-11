//go:build !darwin || ios

package motion

import "github.com/egoist/mygo/ui"

func renderDollyScene3DMetal(_ *DollyScene3DSpec, _, _ int) *ui.Bitmap {
	return nil
}
