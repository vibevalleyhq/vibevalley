package engine

import (
	"image"
	"image/color"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/engine/render"
)

const groundTexels = 64 // per world unit

// Combine broad weather stains with finer flecks. One translucent 256²
// material gives slate and grass a grain without subdividing either mesh.
var groundGrain = sync.OnceValue(func() *myui.Bitmap {
	const side = 4 * groundTexels
	var field [side + 1][side + 1]int8
	var seed uint32 = 34571
	for y := range field {
		for x := range field[y] {
			seed = seed*1664525 + 1013904223
			field[y][x] = int8(int(seed>>24) - 128)
		}
	}
	// Interpolate the broader bands so there is no grid behind the chips.
	noise := func(x, y, step int) int {
		i, j := x%step, y%step
		a, b := field[y-j][:], field[y-j+step][:]
		u := int(a[x-i])*(step-i) + int(a[x-i+step])*i
		v := int(b[x-i])*(step-i) + int(b[x-i+step])*i
		return (u*(step-j) + v*j) / (step * step)
	}
	img := image.NewNRGBA(image.Rect(0, 0, side, side))
	for y := range side {
		for x := range side {
			tone := (noise(x, y, 32)*25 + noise(x, y, 8)*22 + noise(x, y, 2)*16 + int(field[y][x])*26) / 128
			if tone > 0 {
				img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 244, B: 189, A: uint8(tone)})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{R: 48, G: 62, B: 40, A: uint8(-tone)})
			}
		}
	}
	return myui.NewBitmap(img)
})

// Map a flat material to the same X/Z axes as the paving. Keep local
// coordinates in texels so the painter snaps only the source pixels.
func (s *Surface) groundTransform(ox, oy float32) myui.Matrix {
	x, y, _ := s.Camera.Project(math3d.Vec3{}, ox, oy)
	k := s.Camera.TileScale * s.Camera.Zoom / groundTexels
	c, d := k*s.Camera.CosP, k*s.Camera.SinP
	return myui.Matrix{A: c, B: d, C: -c, D: d, X: x, Y: y}
}

func (s *Surface) paintGroundDetail(p *myui.Painter, w *World, ox, oy float32) {
	mood := render.MoodFor(w.TimeOfDay.String())
	p.Transform(s.groundTransform(ox, oy), func() {
		// The fine grain is subpixel at overview scale. Clip each strip
		// to its bank, leaving the animated canal clear.
		if s.Camera.TileScale*s.Camera.Zoom >= groundTexels*.75 {
			grain := groundGrain()
			tint := style.RGBA(255, 255, 255, 1-.43*mood.NightGlow)
			for z := 0; z < worldSize; z += 4 {
				for x := 0; x < worldSize; x += 4 {
					left, right := x, x+4
					if x < canalMinX {
						right = min(right, canalMinX)
					} else {
						left = max(left, canalMaxX)
					}
					dst := myui.Rect{X: float32(left * groundTexels), Y: float32(z * groundTexels), W: float32((right - left) * groundTexels), H: 4 * groundTexels}
					p.ImageRegion(grain, myui.Rect{W: dst.W, H: dst.H}, dst, myui.ImageOptions{Tint: tint, FlipX: x%8 != 0, FlipY: z%8 != 0})
				}
			}
		}
		// Near-contact occlusion and the wider penumbra can use plain
		// rounded quads in this space instead of two path masks per rack.
		ray := mood.SunDir.Mul(-.18 / mood.SunDir.Y)
		for _, pl := range w.Plots {
			fill := func(dx, dz, half, alpha float32) {
				p.Fill(myui.Rect{
					X: (pl.X + dx - half) * groundTexels, Y: (pl.Z + dz - half) * groundTexels,
					W: 2 * half * groundTexels, H: 2 * half * groundTexels,
				}, style.RGBA(24, 29, 44, alpha), (half-.84)*groundTexels)
			}
			fill(ray.X, ray.Z, 1.08, .14)
			fill(ray.X*.56, ray.Z*.56, 1.01, .21)
			fill(0, 0, .947, .41)
		}
		for _, c := range meadowSites {
			p.Fill(myui.Rect{
				X: (c[0] - .33 + ray.X*.55) * groundTexels, Y: (c[1] - .145 + ray.Z*.55) * groundTexels,
				W: .66 * groundTexels, H: .29 * groundTexels,
			}, style.RGBA(36, 61, 15, .21), .145*groundTexels)
		}
	})
}
