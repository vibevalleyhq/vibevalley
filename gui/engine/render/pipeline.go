package render

import (
	"math"
	"slices"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/engine/mesh"
)

// RenderLayer orders coarse scene strata before per-face isometric depth sorting.
type RenderLayer uint8

const (
	LayerPlinth  RenderLayer = 0 // Floating island cliff underside
	LayerGround  RenderLayer = 1 // Courtyard flagstones, grass borders, embankments
	LayerWater   RenderLayer = 2 // Animated water-cooling canal tiles & koi
	LayerGlint   RenderLayer = 3 // Reflected light and koi above the water surface
	LayerBridge  RenderLayer = 4 // Stone foundations and treads beneath feet and railings
	LayerScene   RenderLayer = 5 // Buildings, plots, bridge, crops, helpers, decorations
	LayerOverlay RenderLayer = 6 // Ripples, selection highlights, rain & harvest particles
)

type projectedFace struct {
	Depth  float32
	TieY   float32
	Pts    [4]math3d.Vec2
	Color  style.Color
	Layer  RenderLayer
	Count  uint8
	Stroke bool
}

// Renderer submits Low-Poly 3D meshes, applies backface culling and Flat Shading,
// depth-sorts back-to-front, and paints directly onto a mygo/ui.Painter.
// Scratch buffers are reused across frames to keep GC pressure near zero.
type Renderer struct {
	queue     []projectedFace
	order     []uint32
	lights    []PointLight
	path      myui.Path
	instances shader.Instances
	viewport  myui.Rect
	hasClip   bool
}

// NewRenderer creates a reusable 3D Low-Poly renderer.
func NewRenderer() *Renderer {
	return &Renderer{
		lights: make([]PointLight, 0, 16),
	}
}

// Reset clears queued geometry and point lights for a new frame while retaining capacity.
func (r *Renderer) Reset() {
	r.queue = r.queue[:0]
	r.lights = r.lights[:0]
	r.hasClip = false
}

// SetViewport enables screen-space frustum culling against bounds during Submit.
func (r *Renderer) SetViewport(bounds myui.Rect) {
	r.viewport = bounds
	r.hasClip = bounds.W > 0 && bounds.H > 0
}

// AddPointLight registers a warm or cyber glow light for the current frame.
func (r *Renderer) AddPointLight(pl PointLight) {
	r.lights = append(r.lights, pl)
}

// QueueLen returns the number of visible faces queued for the current frame.
func (r *Renderer) QueueLen() int {
	return len(r.queue)
}

// Submit transforms, culls, shades, and queues all faces of m for painting.
func (r *Renderer) Submit(
	m *mesh.Mesh,
	tr math3d.Transform,
	layer RenderLayer,
	cam *math3d.IsoCamera,
	offsetX, offsetY float32,
	mood Mood,
) {
	if m == nil || cam == nil || len(m.Faces) == 0 {
		return
	}
	sx, sy, sz := tr.Scale.X, tr.Scale.Y, tr.Scale.Z
	if sx == 0 && sy == 0 && sz == 0 {
		sx, sy, sz = 1, 1, 1
	}
	hasYaw := tr.Yaw != 0
	cosY, sinY := float32(1), float32(0)
	if hasYaw {
		s64, c64 := math.Sincos(float64(tr.Yaw))
		sinY, cosY = float32(s64), float32(c64)
	}
	hasPitch := tr.Pitch != 0
	cosX, sinX := float32(1), float32(0)
	if hasPitch {
		s64, c64 := math.Sincos(float64(tr.Pitch))
		sinX, cosX = float32(s64), float32(c64)
	}
	// Reuse the same local-to-world rotation for culling, lighting and projection.
	rotate := func(x, y, z float32) math3d.Vec3 {
		if hasPitch {
			y, z = y*cosX-z*sinX, y*sinX+z*cosX
		}
		if hasYaw {
			x, z = x*cosY+z*sinY, -x*sinY+z*cosY
		}
		return math3d.V3(x, y, z)
	}

	// Frustum cull mesh AABB against viewport when SetViewport was called.
	if r.hasClip && m.Bounds.Min.X <= m.Bounds.Max.X {
		bMin, bMax := m.Bounds.Min, m.Bounds.Max
		sMinX, sMinY := float32(1e9), float32(1e9)
		sMaxX, sMaxY := float32(-1e9), float32(-1e9)
		for cxBit := range 2 {
			lx := bMin.X
			if cxBit == 1 {
				lx = bMax.X
			}
			lx *= sx
			for cyBit := range 2 {
				ly := bMin.Y
				if cyBit == 1 {
					ly = bMax.Y
				}
				ly *= sy
				for czBit := range 2 {
					lz := bMin.Z
					if czBit == 1 {
						lz = bMax.Z
					}
					lz *= sz
					px, py, _ := cam.Project(rotate(lx, ly, lz).Add(tr.Pos), offsetX, offsetY)
					if px < sMinX {
						sMinX = px
					}
					if px > sMaxX {
						sMaxX = px
					}
					if py < sMinY {
						sMinY = py
					}
					if py > sMaxY {
						sMaxY = py
					}
				}
			}
		}
		if sMaxX < r.viewport.X-2 || sMinX > r.viewport.X+r.viewport.W+2 ||
			sMaxY < r.viewport.Y-2 || sMinY > r.viewport.Y+r.viewport.H+2 {
			return
		}
	}

	viewDir := cam.ViewDirection()
	faces := m.Faces
	r.queue = slices.Grow(r.queue, len(faces))

	for i := range faces {
		f := &faces[i]
		cnt := int(f.Count)
		if cnt < 3 {
			continue
		}
		wn := rotate(f.Normal.X, f.Normal.Y, f.Normal.Z)
		if !f.TwoSided && wn.Dot(viewDir) <= -0.02 {
			continue
		}

		var pts [4]math3d.Vec2
		var cx, cy, cz float32
		var depthSum float32
		maxY := float32(-1e9)
		for k := range cnt {
			v := f.V[k]
			lx, ly, lz := v.X*sx, v.Y*sy, v.Z*sz
			wp := rotate(lx, ly, lz).Add(tr.Pos)
			cx += wp.X
			cy += wp.Y
			cz += wp.Z
			if wp.Y > maxY {
				maxY = wp.Y
			}
			psx, psy, d := cam.Project(wp, offsetX, offsetY)
			pts[k] = math3d.Vec2{X: psx, Y: psy}
			depthSum += d
		}
		if r.outsideViewport(pts[:cnt]) {
			continue
		}
		inv := 1.0 / float32(cnt)
		center := math3d.Vec3{X: cx * inv, Y: cy * inv, Z: cz * inv}
		shaded := ShadeFlat(f.Color, wn, center, f.Emissive, mood, r.lights)

		r.queue = append(r.queue, projectedFace{
			Layer:  layer,
			Depth:  depthSum * inv,
			TieY:   maxY,
			Count:  f.Count,
			Pts:    pts,
			Color:  shaded.ToStyleColor(f.Alpha),
			Stroke: f.Alpha >= 0.99,
		})
	}
}

// SubmitQuadUp queues a horizontal Y-up quad without computing Cross+Normalize.
func (r *Renderer) SubmitQuadUp(
	a, b, c, d math3d.Vec3,
	col math3d.ColorRGB,
	alpha, emissive float32,
	layer RenderLayer,
	cam *math3d.IsoCamera,
	offsetX, offsetY float32,
	mood Mood,
) {
	if cam == nil {
		return
	}
	verts := [4]math3d.Vec3{a, b, c, d}
	var pts [4]math3d.Vec2
	var cx, cy, cz, depthSum float32
	maxY := float32(-1e9)
	for k := range 4 {
		wp := verts[k]
		cx += wp.X
		cy += wp.Y
		cz += wp.Z
		if wp.Y > maxY {
			maxY = wp.Y
		}
		sx, sy, dp := cam.Project(wp, offsetX, offsetY)
		pts[k] = math3d.Vec2{X: sx, Y: sy}
		depthSum += dp
	}
	if r.outsideViewport(pts[:]) {
		return
	}
	center := math3d.Vec3{X: cx * 0.25, Y: cy * 0.25, Z: cz * 0.25}
	shaded := ShadeFlat(col, math3d.Vec3{X: 0, Y: 1, Z: 0}, center, emissive, mood, r.lights)
	if alpha <= 0 {
		alpha = 1.0
	}
	r.queue = append(r.queue, projectedFace{
		Layer:  layer,
		Depth:  depthSum * 0.25,
		TieY:   maxY,
		Count:  4,
		Pts:    pts,
		Color:  shaded.ToStyleColor(alpha),
		Stroke: alpha >= 0.99,
	})
}

// SubmitQuad directly queues a single world-space quad (useful for dynamic water tiles & ground).
func (r *Renderer) SubmitQuad(
	a, b, c, d math3d.Vec3,
	col math3d.ColorRGB,
	alpha, emissive float32,
	layer RenderLayer,
	cam *math3d.IsoCamera,
	offsetX, offsetY float32,
	mood Mood,
) {
	if cam == nil {
		return
	}
	wn := b.Sub(a).Cross(c.Sub(a)).Normalize()
	if wn.LenSq() < 1e-6 {
		wn = math3d.V3(0, 1, 0)
	}
	verts := [4]math3d.Vec3{a, b, c, d}
	var pts [4]math3d.Vec2
	var cx, cy, cz, depthSum float32
	maxY := float32(-1e9)
	for k := range 4 {
		wp := verts[k]
		cx += wp.X
		cy += wp.Y
		cz += wp.Z
		if wp.Y > maxY {
			maxY = wp.Y
		}
		sx, sy, dp := cam.Project(wp, offsetX, offsetY)
		pts[k] = math3d.Vec2{X: sx, Y: sy}
		depthSum += dp
	}
	if r.outsideViewport(pts[:]) {
		return
	}
	center := math3d.V3(cx*0.25, cy*0.25, cz*0.25)
	shaded := ShadeFlat(col, wn, center, emissive, mood, r.lights)
	if alpha <= 0 {
		alpha = 1.0
	}
	r.queue = append(r.queue, projectedFace{
		Layer:  layer,
		Depth:  depthSum * 0.25,
		TieY:   maxY,
		Count:  4,
		Pts:    pts,
		Color:  shaded.ToStyleColor(alpha),
		Stroke: alpha >= 0.99,
	})
}

// PaintBackdrop draws the smooth atmospheric vertical sky gradient into bounds.
func PaintBackdrop(p *myui.Painter, bounds myui.Rect, mood Mood) {
	if p == nil || bounds.W <= 0 || bounds.H <= 0 {
		return
	}
	grad := myui.LinearGradient{
		From:  mood.SkyTop.ToStyleColor(1.0),
		To:    mood.SkyBottom.ToStyleColor(1.0),
		Angle: 180,
		Oklab: true,
	}
	p.FillGradient(bounds, grad, 0)
}

// A mesh such as the quay can span the whole island. Cull individual
// faces too, before requesting path masks for a close-up.
func (r *Renderer) outsideViewport(pts []math3d.Vec2) bool {
	if !r.hasClip {
		return false
	}
	b := r.viewport
	minX, maxX, minY, maxY := pts[0].X, pts[0].X, pts[0].Y, pts[0].Y
	for _, p := range pts[1:] {
		minX, maxX = min(minX, p.X), max(maxX, p.X)
		minY, maxY = min(minY, p.Y), max(maxY, p.Y)
	}
	return maxX < b.X-1 || minX > b.X+b.W+1 || maxY < b.Y-1 || minY > b.Y+b.H+1
}

// Flush sorts all queued faces back-to-front and draws them onto p.
func (r *Renderer) Flush(p *myui.Painter) {
	if p == nil || len(r.queue) == 0 {
		return
	}
	order := r.sortedFaces()
	if p.Accelerated() {
		r.drawInstances(p, order)
		return
	}
	for _, i := range order {
		r.drawPath(p, &r.queue[i])
	}
}

// Move indices during the depth sort, keeping projected vertices in place.
func (r *Renderer) sortedFaces() []uint32 {
	n := len(r.queue)
	r.order = slices.Grow(r.order[:0], n)[:n]
	for i := range r.order {
		r.order[i] = uint32(i)
	}
	slices.SortFunc(r.order, func(i, j uint32) int {
		a, b := &r.queue[i], &r.queue[j]
		if a.Layer != b.Layer {
			if a.Layer < b.Layer {
				return -1
			}
			return 1
		}
		if a.Depth < b.Depth-1e-4 {
			return -1
		}
		if a.Depth > b.Depth+1e-4 {
			return 1
		}
		if a.TieY < b.TieY {
			return -1
		}
		if a.TieY > b.TieY {
			return 1
		}
		return 0
	})
	return r.order
}

func (r *Renderer) drawPath(p *myui.Painter, f *projectedFace) {
	cnt := int(f.Count)
	r.path.Reset()
	if f.Stroke {
		// Slightly expand opaque polygon vertices outward from centroid (~0.32px) to seal
		// subpixel AA seams in a single FillPath pass without a second CPU-rasterized StrokePath.
		var mx, my float32
		for k := range cnt {
			mx += f.Pts[k].X
			my += f.Pts[k].Y
		}
		inv := 1.0 / float32(cnt)
		mx *= inv
		my *= inv
		for k := range cnt {
			dx := f.Pts[k].X - mx
			dy := f.Pts[k].Y - my
			adx, ady := dx, dy
			if adx < 0 {
				adx = -adx
			}
			if ady < 0 {
				ady = -ady
			}
			mag := adx + ady
			px, py := f.Pts[k].X, f.Pts[k].Y
			if mag > 1e-4 {
				scale := float32(0.32) / mag
				px += dx * scale
				py += dy * scale
			}
			if k == 0 {
				r.path.MoveTo(px, py)
			} else {
				r.path.LineTo(px, py)
			}
		}
	} else {
		r.path.MoveTo(f.Pts[0].X, f.Pts[0].Y)
		for k := 1; k < cnt; k++ {
			r.path.LineTo(f.Pts[k].X, f.Pts[k].Y)
		}
	}
	r.path.Close()
	p.FillPath(&r.path, f.Color)
}
