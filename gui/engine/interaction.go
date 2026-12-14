package engine

import (
	"math"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

// A tall flower can project over an aisle or the next bed. Use the
// same wind pose and silhouette as the painter, frontmost bed first.
func (s *Surface) pickCrop(w *World, x, z float32) *Plot {
	var hit *Plot
	pitch := s.Camera.SinP
	for i := range w.Plots {
		pl := &w.Plots[i]
		if pl.Stage == StageEmpty || pl.Stage == StageLocked || hit != nil && pl.X+pl.Z < hit.X+hit.Z {
			continue
		}
		dx, dz := x-pl.X, z-pl.Z
		if dx > plotHalfSize || dz > plotHalfSize || dx < -3 || dz < -3 {
			continue
		}
		crop := s.Lib.Crop(string(pl.Stage), string(pl.Species))
		if pl.sways() {
			if (pl.Species == SpeciesGo || pl.Species == "") && meshContains(s.Lib.BeanTrellis, dx, dz, pitch) {
				hit = pl
				continue
			}
			crop = s.cropWind.Bend(crop, w.SimTime, pl.X, pl.Z)
		}
		if meshContains(crop, dx, dz, pitch) {
			hit = pl
		}
	}
	return hit
}

func (w *World) findHelper(id string) *Helper {
	for i := range w.Helpers {
		if w.Helpers[i].ID == id {
			return &w.Helpers[i]
		}
	}
	return nil
}

// Reveal the remaining route while the helper's callout is visible.
// Sample at world-space intervals and lift each marker onto its tread.
func (s *Surface) paintRoute(p *myui.Painter, h *Helper, ox, oy, age, duration float32) {
	scale := s.Camera.TileScale * s.Camera.Zoom
	fade := math3d.Clamp01((duration - age) * 3)
	a := math3d.V3(h.X, 0, h.Z)
	distance := float32(0)
	for i := h.PathIdx; i < len(h.Path); i++ {
		x, z := waypoint(h.Path[i][0], h.Path[i][1])
		b := math3d.V3(x, 0, z)
		n := max(1, int(math.Round(float64(b.Sub(a).Len()/.33))))
		for j := 1; j <= n; j++ {
			pt := a.Lerp(b, float32(j)/float32(n))
			if pt.Sub(math3d.V3(h.X, 0, h.Z)).LenSq() < .23 {
				continue
			}
			pt.Y = bridgeHeight(pt.X, pt.Z) + .055
			sx, sy, _ := s.Camera.Project(pt, ox, oy)
			pulse := .5 + .5*float32(math.Cos(float64(distance-age*5)))
			r := max(1.7, scale*(.043+.022*pulse))
			if i == len(h.Path)-1 && j == n {
				r *= 1.9
			}
			p.Fill(myui.Rect{X: sx - r - 1, Y: sy - r*.68 - 1, W: r*2 + 2, H: r*1.36 + 2}, style.RGBA(58, 47, 27, .5*fade), r+1)
			p.Fill(myui.Rect{X: sx - r, Y: sy - r*.68, W: r * 2, H: r * 1.36}, style.RGBA(255, 228, 117, (.78+.22*pulse)*fade), r)
			distance++
		}
		a = b
	}
}

func (s *Surface) paintSelectedPlotHighlight(p *myui.Painter, w *World, ox, oy float32) {
	if w.SelectedPlot < 0 || w.SelectedPlot >= len(w.Plots) {
		return
	}
	pl := w.Plots[w.SelectedPlot]
	var path myui.Path
	for _, a := range [...]float32{-1, 1} {
		for _, b := range [...]float32{-1, 1} {
			project := func(x, z float32) (float32, float32) {
				sx, sy, _ := s.Camera.Project(math3d.V3(pl.X+a*x, .42, pl.Z+b*z), ox, oy)
				return sx, sy
			}
			path.MoveTo(project(.53, .98))
			path.LineTo(project(.86, .98))
			path.LineTo(project(.98, .86))
			path.LineTo(project(.98, .53))
		}
	}
	p.StrokePath(&path, 4, style.RGBA(70, 46, 25, .55))
	p.StrokePath(&path, 2.1, style.RGBA(255, 224, 117, 1))
}

// Short ballistic arcs are visual feedback only. They never affect
// progress, coins or the server's harvest counters.
func (s *Surface) paintPetals(p *myui.Painter, tag FloatingTag, ox, oy float32) {
	if tag.Age >= .86 {
		return
	}
	scale := s.Camera.TileScale * s.Camera.Zoom
	for i := range 14 {
		u := tag.Age * (1.17 + .08*float32(i%5))
		if u >= 1 {
			continue
		}
		h := .6 + u*(1-u)*(3.2+.6*float32(i%4))
		pt := math3d.V3(.28+u*.88, 0, 0).RotateY(float32(i) * 2.4)
		x, y, _ := s.Camera.Project(pt.Add(math3d.V3(tag.X, h, tag.Z)), ox, oy)
		r := scale * (.063 - .032*u)
		color := math3d.HexRGB(0xbdee63)
		switch tag.stage {
		case StageHarvested:
			color = math3d.HexRGB(0xffbf36)
		case StageFlowering:
			color = math3d.HexRGB(0xff9eb0)
		}
		if i%3 == 0 {
			color = math3d.HexRGB(0xfffbd0)
		}
		dx := r * float32(math.Sin(float64(9*u+float32(i))))
		p.Line(x-dx, y+r, x+dx, y-r, r, color.ToStyleColor(math3d.Clamp01(4*(1-u))))
	}
}
