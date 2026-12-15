package mesh

import (
	"math"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

// CropWind holds one surface's scratch geometry, reused after each Submit.
// The shared crop templates and their bounds are never modified.
type CropWind struct {
	pose Mesh
}

// Bend sends a gust across adjacent beds. Height controls flexibility;
// position across the bed delays the motion of the trailing leaves. Adjacent
// faces deform identically at a shared vertex, even across material seams.
func (w *CropWind) Bend(crop *Mesh, t, x, z float32) *Mesh {
	phase := float64(1.76*t - .64*x + .47*z)
	s, c := math.Sincos(phase)
	gust := float32(.059*s + .017*math.Sin(2.39*phase+.7))
	curl := float32(.018 * c)
	const maxWind = .11 // .059 + .017 + .018 * 2 * plot half-width
	margin := math3d.V3(maxWind, 0, maxWind*.46)
	m := &w.pose
	m.Name = crop.Name
	m.Bounds.Min = crop.Bounds.Min.Sub(margin)
	m.Bounds.Max = crop.Bounds.Max.Add(margin)
	m.Faces = append(m.Faces[:0], crop.Faces...)
	for i := range m.Faces {
		f := &m.Faces[i]
		for j := range f.Count {
			p := &f.V[j]
			flex := math3d.Clamp01(p.Y - .39) // roots, soil shadows and pond stay anchored
			d := flex * (gust - (p.X-p.Z)*curl)
			p.X += d
			p.Z -= d * .46
		}
		f.Normal = f.V[1].Sub(f.V[0]).Cross(f.V[2].Sub(f.V[0])).Normalize()
	}
	return m
}
