package render

import (
	"slices"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/engine/mesh"
)

// RenderLayer orders coarse scene strata before per-face isometric depth sorting.
type RenderLayer uint8

const (
	LayerPlinth  RenderLayer = 0 // Floating island cliff underside
	LayerGround  RenderLayer = 1 // Courtyard flagstones, grass borders, embankments
	LayerWater   RenderLayer = 2 // Animated water-cooling canal tiles & koi
	LayerScene   RenderLayer = 3 // Buildings, plots, bridge, crops, helpers, decorations
	LayerOverlay RenderLayer = 4 // Ripples, selection highlights, rain & harvest particles
)

type projectedFace struct {
	Layer  RenderLayer
	Depth  float32
	TieY   float32
	Count  uint8
	Pts    [4]math3d.Vec2
	Color  style.Color
	Stroke bool
}

// Renderer submits Low-Poly 3D meshes, applies backface culling and Flat Shading,
// depth-sorts back-to-front, and paints directly onto a mygo/ui.Painter.
// Scratch buffers are reused across frames to keep GC pressure near zero.
type Renderer struct {
	queue  []projectedFace
	lights []PointLight
	path   myui.Path
}

// NewRenderer creates a reusable 3D Low-Poly renderer.
func NewRenderer() *Renderer {
	return &Renderer{
		queue:  make([]projectedFace, 0, 2048),
		lights: make([]PointLight, 0, 16),
	}
}

// Reset clears queued geometry and point lights for a new frame while retaining capacity.
func (r *Renderer) Reset() {
	r.queue = r.queue[:0]
	r.lights = r.lights[:0]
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
	viewDir := cam.ViewDirection()

	for i := range m.Faces {
		f := m.Faces[i]
		cnt := int(f.Count)
		if cnt < 3 {
			continue
		}
		wn := tr.ApplyNormal(f.Normal)
		if !f.TwoSided && wn.Dot(viewDir) <= -0.02 {
			continue
		}

		var pts [4]math3d.Vec2
		var cx, cy, cz float32
		var depthSum float32
		maxY := float32(-1e9)
		for k := range cnt {
			wp := tr.Apply(f.V[k])
			cx += wp.X
			cy += wp.Y
			cz += wp.Z
			if wp.Y > maxY {
				maxY = wp.Y
			}
			sx, sy, d := cam.Project(wp, offsetX, offsetY)
			pts[k] = math3d.Vec2{X: sx, Y: sy}
			depthSum += d
		}
		inv := 1.0 / float32(cnt)
		center := math3d.V3(cx*inv, cy*inv, cz*inv)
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

// Flush sorts all queued faces back-to-front and draws them onto p.
func (r *Renderer) Flush(p *myui.Painter) {
	if p == nil || len(r.queue) == 0 {
		return
	}
	slices.SortFunc(r.queue, func(a, b projectedFace) int {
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

	for i := range r.queue {
		f := &r.queue[i]
		r.path.Reset()
		r.path.MoveTo(f.Pts[0].X, f.Pts[0].Y)
		for k := 1; k < int(f.Count); k++ {
			r.path.LineTo(f.Pts[k].X, f.Pts[k].Y)
		}
		r.path.Close()
		p.FillPath(&r.path, f.Color)
		// Hairline same-color stroke seals subpixel AA seams between adjacent Low-Poly faces.
		if f.Stroke {
			p.StrokePath(&r.path, 0.55, f.Color)
		}
	}
}
