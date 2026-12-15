package engine

import (
	"image"
	"math"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/engine/render"
)

// Bake the light concentrated between neighbouring wavelets. Both the
// distortion and the cell centres repeat, so the current can scroll through
// the texture without a seam. The tint follows daylight at draw time.
const causticSize = 192

var causticTile = sync.OnceValue(func() *myui.Bitmap {
	const cells = 8
	var sites [cells][cells]math3d.Vec2
	var seed uint32 = 379
	jitter := func() float32 {
		seed = seed*1664525 + 1013904223
		return .17 + .66*float32(seed>>8)/16777216
	}
	for i := range sites {
		for j := range sites[i] {
			sites[i][j] = math3d.Vec2{X: jitter(), Y: jitter()}
		}
	}
	var wave [causticSize]float32
	for i := range wave {
		wave[i] = float32(math.Sin(2 * math.Pi * float64(i) / causticSize))
	}
	img := image.NewRGBA(image.Rect(0, 0, causticSize, causticSize))
	for y := range causticSize {
		for x := range causticSize {
			u := float32(x)*cells/causticSize + .17*wave[(3*y+x)%causticSize] + .045*wave[7*y%causticSize]
			v := float32(y)*cells/causticSize + .13*wave[(2*x+3*y)%causticSize] + .064*wave[6*x%causticSize]
			i, j := int(u+cells)-cells, int(v+cells)-cells
			d1, d2 := float32(9), float32(9)
			for a := i - 1; a <= i+1; a++ {
				for b := j - 1; b <= j+1; b++ {
					p := sites[(a+cells)%cells][(b+cells)%cells]
					dx, dz := u-float32(a)-p.X, v-float32(b)-p.Y
					d := dx*dx + dz*dz
					d2, d1 = min(d2, max(d1, d)), min(d1, d)
				}
			}
			d := d2 - d1
			focus := .72 + .28*wave[(x+2*y)%causticSize]
			a := uint8(255 * focus * (.73*max(0, 1-10*d) + .27*max(0, 1-3*d)))
			k := y*img.Stride + x*4
			img.Pix[k], img.Pix[k+1], img.Pix[k+2], img.Pix[k+3] = a, a, a, a
		}
	}
	return myui.NewBitmap(img)
})

// Project onto the canal plane beneath the wheel, boat and arch. Two
// refracted bands travel at different speeds and disappear in the shade.
func (s *Surface) paintCaustics(p *myui.Painter, w *render.WaterMesh, ox, oy float32, mood render.Mood) {
	strength := mood.SunStrength * (1 - mood.NightGlow)
	scale := s.Camera.TileScale * s.Camera.Zoom
	if strength < .06 || scale < 28 {
		return
	}
	m := s.groundTransform(ox, oy)
	m.Y -= w.BaseY * scale
	p.Transform(m, func() {
		const band = 2 * groundTexels
		width := float32(w.MaxX-w.MinX) * groundTexels
		u := .5 + .15*float32(math.Sin(float64(w.Time)*.64))
		v := .5 + .2*float32(math.Cos(float64(w.Time)*.59))
		for z := w.MinZ; z < w.MaxZ; z += 2 {
			light := strength
			if z == 6 || z == 8 {
				light *= .18
			}
			dst := myui.Rect{X: float32(w.MinX) * groundTexels, Y: float32(z) * groundTexels, W: width, H: band}
			src := myui.Rect{X: u * causticSize * .5, Y: float32(z%4) * causticSize * .25, W: causticSize * .5, H: causticSize * .5}
			p.ImageRegion(causticTile(), src, dst, myui.ImageOptions{Tint: style.RGBA(163, 255, 235, light*.88)})
			src.X = v * causticSize * .5
			p.ImageRegion(causticTile(), src, dst, myui.ImageOptions{FlipX: true, Tint: style.RGBA(72, 232, 214, light*.36)})
		}
	})
}

func (s *Surface) paintRiverLight(p *myui.Painter, ox, oy float32, mood render.Mood) {
	scale := s.Camera.TileScale * s.Camera.Zoom
	if scale < 55 || mood.NightGlow > .7 {
		return
	}
	m := s.groundTransform(ox, oy)
	m.Y -= riverLevel * scale
	p.Transform(m, func() {
		const span = 5 * groundTexels
		options := myui.ImageOptions{Tint: style.RGBA(153, 245, 214, mood.SunStrength*.43)}
		for z := -10; z < 31; z += 5 {
			for x := -10; x < 31; x += 5 {
				if x >= 0 && z >= 0 && x < 15 && z < 15 {
					continue
				}
				p.ImageRegion(causticTile(), myui.Rect{}, myui.Rect{X: float32(x) * groundTexels, Y: float32(z) * groundTexels, W: span, H: span}, options)
			}
		}
	})
}
