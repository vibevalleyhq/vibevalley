package engine

import (
	"math"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/engine/mesh"
	"vibevalley.dev/vibevalley/gui/engine/render"
)

const riverLevel = -.16

var moorings = [...]math3d.Transform{
	{Pos: math3d.V3(3.9, riverLevel, 17.58), Scale: math3d.V3(.87, .87, .87), Yaw: math.Pi/2 + .065},
	{Pos: math3d.V3(18.5, riverLevel, 8.3), Scale: math3d.V3(1.12, 1.12, 1.12), Yaw: -.19},
}

// Bake reflected silhouettes once at a fixed resolution in world units.
// A cell mask keeps gaps between pilings. Each continuous horizontal
// run becomes one broken brush stroke under the solid banks and hulls.
type reflection struct{ x, y, width, opacity float32 }

func riverReflections(valley *valleyMeshes) []reflection {
	const (
		step   = .075
		width  = 640
		height = 416
	)
	cam := math3d.NewIsoCamera(math.Pi / 6)
	cam.Target = math3d.Vec3{}
	cam.TileScale = 1 / step
	var mask [height][width]bool
	stamp := func(m *mesh.Mesh, tr math3d.Transform) {
		for i := range m.Faces {
			f := &m.Faces[i]
			var pts [4]math3d.Vec2
			lo, hi := height, 0
			for j := range f.Count {
				q := tr.Apply(f.V[j])
				q.Y = 2*riverLevel - q.Y
				x, y, _ := cam.Project(q, width/2, 100)
				pts[j] = math3d.Vec2{X: x, Y: y}
				lo, hi = min(lo, int(y)), max(hi, int(y))
			}
			for row := max(0, lo); row <= min(height-1, hi); row++ {
				y := float32(row) + .5
				a := pts[f.Count-1]
				left, right := width, -1
				for _, b := range pts[:f.Count] {
					if (a.Y > y) != (b.Y > y) {
						x := int(a.X + (b.X-a.X)*(y-a.Y)/(b.Y-a.Y))
						left, right = min(left, x), max(right, x)
					}
					a = b
				}
				for x := max(0, left); x <= min(width-1, right); x++ {
					mask[row][x] = true
				}
			}
		}
	}
	for _, m := range []*mesh.Mesh{valley.hills, valley.town, valley.tea, valley.quay} {
		stamp(m, math3d.IdentityTransform())
	}
	for _, tr := range moorings {
		stamp(mesh.DefaultLibrary().Decoration("boat"), tr)
	}
	var strips []reflection
	for j := range mask {
		shift := .13 * float32(math.Sin(float64(j)*2.4)+.53*math.Sin(float64(j)*.77))
		for i := 0; i < width; {
			if !mask[j][i] {
				i++
				continue
			}
			start := i
			for i < width && mask[j][i] {
				i++
			}
			strength := .12 + .033*float32(j*7%5)
			if j < 100 {
				strength *= .55
			}
			strips = append(strips, reflection{float32(start-width/2)*step + shift, float32(j-100) * step, float32(i-start) * step, strength})
		}
	}
	return strips
}

func (s *Surface) paintReflections(p *myui.Painter, b myui.Rect, ox, oy float32, mood render.Mood) {
	scale := s.Camera.TileScale * s.Camera.Zoom
	x0, y0, _ := s.Camera.Project(math3d.Vec3{}, ox, oy)
	ink := mood.WaterDeep.Mix(math3d.HexRGB(0x0d2440), .62)
	for _, strip := range s.valley.reflections {
		r := myui.Rect{X: x0 + strip.x*scale, Y: y0 + strip.y*scale, W: strip.width * scale, H: scale * .069}
		if r.X > b.W || r.Y > b.H || r.X+r.W < 0 || r.Y+r.H < 0 {
			continue
		}
		p.Fill(r, ink.ToStyleColor(strip.opacity), 0)
	}
}
