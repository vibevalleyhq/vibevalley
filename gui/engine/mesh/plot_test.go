package mesh

import "testing"

func TestCropMeshesFitBed(t *testing.T) {
	lib := DefaultLibrary()
	frame := lib.PlotServerBase.Bounds
	soil := lib.PlotSoilHealthy.Bounds.Min.Y
	for key, crop := range lib.Crops {
		b := crop.Bounds
		if !frame.ContainsXZ(b.Min.X, b.Min.Z) || !frame.ContainsXZ(b.Max.X, b.Max.Z) {
			t.Errorf("%s extends beyond the plot: %+v", key, b)
		}
		if b.Min.Y < soil-.001 || b.Min.Y > frame.Max.Y || b.Max.Y <= frame.Max.Y {
			t.Errorf("%s is detached from the bed: %+v", key, b)
		}
		for i, f := range crop.Faces {
			for _, yaw := range [...]float32{-.05, .05} {
				for _, vertex := range f.V[:f.Count] {
					point := vertex.RotateY(yaw)
					if !frame.ContainsXZ(point.X, point.Z) {
						t.Errorf("%s face %d crosses the plot rim in the wind: %+v", key, i, point)
					}
				}
			}
			if f.Normal.LenSq() < .99 {
				t.Errorf("%s face %d is degenerate", key, i)
			}
		}
	}
}

func TestRackFitsPlot(t *testing.T) {
	rack := BuildPlotServerBase()
	b := rack.Bounds
	if b.Min.X < -.92 || b.Min.Z < -.92 || b.Max.X > .92 || b.Max.Z > .92 || b.Min.Y != 0 || b.Max.Y > .425 {
		t.Fatalf("rack exceeds its pick bounds: %+v", b)
	}
	for i, f := range rack.Faces {
		if f.Normal.LenSq() < .99 {
			t.Errorf("rack face %d is degenerate", i)
		}
	}
}
