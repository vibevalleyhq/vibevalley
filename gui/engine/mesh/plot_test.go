package mesh

import (
	"slices"
	"testing"
)

func TestCropMeshesFitBed(t *testing.T) {
	lib := DefaultLibrary()
	frame := lib.PlotServerBase.Bounds
	soil := lib.PlotSoilHealthy.Bounds.Min.Y
	check := func(key string, crop *Mesh) {
		t.Helper()
		b := crop.Bounds
		if !frame.ContainsXZ(b.Min.X, b.Min.Z) || !frame.ContainsXZ(b.Max.X, b.Max.Z) {
			t.Errorf("%s extends beyond the plot: %+v", key, b)
		}
		if b.Min.Y < soil-.001 || b.Min.Y > frame.Max.Y || b.Max.Y <= frame.Max.Y {
			t.Errorf("%s is detached from the bed: %+v", key, b)
		}
		for i, f := range crop.Faces {
			if f.Normal.LenSq() < .99 {
				t.Errorf("%s face %d is degenerate", key, i)
			}
		}
	}
	for key, crop := range lib.Crops {
		check(key, crop)
	}
	check("trellis", lib.BeanTrellis)
}

func TestCropWindPinsRootsAndKeepsTemplatesImmutable(t *testing.T) {
	lib := DefaultLibrary()
	frame := lib.PlotServerBase.Bounds
	var wind CropWind
	for _, species := range []string{"go", "python", "js", "rust", "cpp"} {
		for _, stage := range []string{"growing", "flowering"} {
			crop := lib.Crop(stage, species)
			before := crop.Clone()
			moved := false
			for tick := range 48 {
				bent := wind.Bend(crop, float32(tick)*.19, 10.8, 6)
				for i, f := range bent.Faces {
					if f.Normal.LenSq() < .99 {
						t.Fatalf("%s face %d collapsed in the wind", crop.Name, i)
					}
					for k, p := range f.V[:f.Count] {
						if !bent.Bounds.ContainsXZ(p.X, p.Z) || !frame.ContainsXZ(p.X, p.Z) {
							t.Fatalf("%s face %d crosses bounds in the wind: %+v", crop.Name, i, p)
						}
						start := before.Faces[i].V[k]
						if start.Y <= .39 && p != start {
							t.Fatalf("%s moved a root or pond vertex: %+v -> %+v", crop.Name, start, p)
						}
						if p.Sub(start).LenSq() > .0001 {
							moved = true
						}
					}
				}
			}
			if !moved || crop.Bounds != before.Bounds || !slices.Equal(crop.Faces, before.Faces) {
				t.Fatalf("%s must bend independently of its template", crop.Name)
			}
		}
	}
}

func TestCropWindReusesPose(t *testing.T) {
	var wind CropWind
	rice := DefaultLibrary().Crop("flowering", "python")
	first := wind.Bend(rice, 1, 10.8, 6).Clone()
	if next := wind.Bend(rice, 1, 13.05, 6); slices.Equal(first.Faces, next.Faces) {
		t.Fatal("wind moved both beds in lockstep")
	}
	if n := testing.AllocsPerRun(20, func() { wind.Bend(rice, 2, 10.8, 6) }); n != 0 {
		t.Fatalf("got %.1f allocations per bend after warmup", n)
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

func TestFurrowsStayInsideRackAndBelowWater(t *testing.T) {
	lib := DefaultLibrary()
	bed := lib.PlotServerBase.Bounds
	pond := lib.Crop("growing", "js").Bounds.Min.Y
	for _, soil := range []*Mesh{lib.PlotSoilHealthy, lib.PlotSoilDry, lib.PlotSoilBroken} {
		b := soil.Bounds
		if !bed.ContainsXZ(b.Min.X, b.Min.Z) || !bed.ContainsXZ(b.Max.X, b.Max.Z) || b.Min.Y >= soilHeight || b.Max.Y >= pond {
			t.Fatalf("furrows cross the rack or pierce the lotus pond (height %g): %+v", pond, b)
		}
		for i, f := range soil.Faces {
			if f.Normal.Y <= 0 {
				t.Errorf("soil face %d faces down or has no area", i)
			}
		}
	}
}
