package engine

import (
	"math"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/engine/mesh"
)

func TestGroundMaterialFollowsCamera(t *testing.T) {
	s, w := NewValleySurface(), NewWorld()
	s.Camera.PanX, s.Camera.PanY = 15, -22
	for _, preset := range []CameraPreset{CameraOverview, CameraVillage, CameraTown} {
		w.SetCameraPreset(preset)
		s.syncCamera(myui.Rect{W: 1210, H: 832}, w)
		m := s.groundTransform(605, 433)
		for _, pl := range w.Plots {
			x, y, _ := s.Camera.Project(math3d.V3(pl.X, 0, pl.Z), 605, 433)
			dx := m.X + (pl.X*m.A+pl.Z*m.C)*groundTexels - x
			dy := m.Y + (pl.X*m.B+pl.Z*m.D)*groundTexels - y
			if math.Hypot(float64(dx), float64(dy)) > .001 {
				t.Fatalf("%s plot %d: material offset (%v,%v)", preset, pl.Index, dx, dy)
			}
		}
	}
}

func TestGroundMeshClearance(t *testing.T) {
	for _, m := range []*mesh.Mesh{buildPaving(), buildMeadow()} {
		for i, f := range m.Faces {
			if n := f.Normal.LenSq(); !(n > .999 && n < 1.001) {
				t.Fatalf("%s face %d has invalid normal %+v", m.Name, i, f.Normal)
			}
			for _, v := range f.V[:f.Count] {
				if v.X > canalMinX && v.X < canalMaxX {
					t.Fatalf("%s face %d crosses canal at %+v", m.Name, i, v)
				}
			}
		}
	}
}
