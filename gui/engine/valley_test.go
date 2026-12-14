package engine

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

func TestValleySilhouettePicking(t *testing.T) {
	w, s := NewDemoWorld(), NewValleySurface()
	if NewSurface().valley != nil || NewValleySurface().valley != s.valley {
		t.Fatal("only desktop farm views should use shared outer banks")
	}
	s.Camera.PanX, s.Camera.PanY = 9, -13
	s.lastBounds = myui.Rect{X: 76, Y: 12, W: 1364, H: 900}
	ox, oy := s.viewportCenter(myui.Rect{W: 1364, H: 900})
	for _, preset := range []CameraPreset{CameraOverview, CameraTea, CameraHarbor} {
		w.SetCameraPreset(preset)
		s.syncCamera(s.lastBounds, w)
		for _, pt := range []struct {
			v    math3d.Vec3
			want CameraPreset
		}{
			{math3d.V3(-3.39, 1.94, 5.97), CameraTea},
			{math3d.V3(11.1, 3.89, -3.5), CameraHarbor},
			{math3d.V3(-7.9, 0, 15.1), ""},
			{math3d.V3(14.3, 0, -7.8), ""},
			{math3d.V3(8, 0, 8), ""},
		} {
			x, y, _ := s.Camera.Project(pt.v, ox, oy)
			got, ok := s.DistrictAt(x, y, w)
			if got != pt.want || ok != (pt.want != "") {
				t.Errorf("%s: %+v picked %s, want %s", preset, pt.v, got, pt.want)
			}
		}
	}
}
