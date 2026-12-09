// Package mesh provides Low-Poly 3D geometry primitives, Wavefront .obj loading,
// and cached procedural Jiangnan Cyber Server-Room assets for gui/engine.
package mesh

import "vibevalley.dev/vibevalley/gui/engine/math3d"

// Face is a planar 3-vertex (triangle) or 4-vertex (quad) Low-Poly surface.
// Vertices are wound counter-clockwise when viewed from the front (outward normal).
type Face struct {
	V        [4]math3d.Vec3
	Count    uint8           // 3 (triangle) or 4 (quad)
	Normal   math3d.Vec3     // Precomputed unit outward normal in local space
	Color    math3d.ColorRGB // Flat-shaded base albedo
	Alpha    float32         // Opacity in (0, 1]; 0 defaults to 1.0
	Emissive float32         // Self-illumination in [0, 1] (unaffected by night darkness)
	TwoSided bool            // Disable backface culling (useful for leaves, water, canopies)
}

// Mesh is a collection of Low-Poly faces with a precomputed local-space AABB.
type Mesh struct {
	Name   string
	Faces  []Face
	Bounds math3d.AABB
}

// New creates an empty Mesh with the given name.
func New(name string) *Mesh {
	return &Mesh{
		Name:   name,
		Bounds: math3d.EmptyAABB(),
	}
}

// AddTri appends a counter-clockwise triangle with computed outward normal.
func (m *Mesh) AddTri(a, b, c math3d.Vec3, col math3d.ColorRGB) {
	m.AddTriEx(a, b, c, col, 1.0, 0.0, false)
}

// AddTriEx appends a triangle with explicit alpha, emissive, and two-sided flags.
func (m *Mesh) AddTriEx(a, b, c math3d.Vec3, col math3d.ColorRGB, alpha, emissive float32, twoSided bool) {
	n := b.Sub(a).Cross(c.Sub(a)).Normalize()
	if alpha <= 0 {
		alpha = 1.0
	}
	m.Faces = append(m.Faces, Face{
		V:        [4]math3d.Vec3{a, b, c},
		Count:    3,
		Normal:   n,
		Color:    col,
		Alpha:    alpha,
		Emissive: emissive,
		TwoSided: twoSided,
	})
	m.Bounds.Expand(a)
	m.Bounds.Expand(b)
	m.Bounds.Expand(c)
}

// AddQuad appends a counter-clockwise planar quad with computed outward normal.
// Rendering planar quads directly avoids diagonal anti-aliasing seams and halves draw calls.
func (m *Mesh) AddQuad(a, b, c, d math3d.Vec3, col math3d.ColorRGB) {
	m.AddQuadEx(a, b, c, d, col, 1.0, 0.0, false)
}

// AddQuadEx appends a quad with explicit alpha, emissive, and two-sided flags.
func (m *Mesh) AddQuadEx(a, b, c, d math3d.Vec3, col math3d.ColorRGB, alpha, emissive float32, twoSided bool) {
	n := b.Sub(a).Cross(c.Sub(a)).Normalize()
	if alpha <= 0 {
		alpha = 1.0
	}
	m.Faces = append(m.Faces, Face{
		V:        [4]math3d.Vec3{a, b, c, d},
		Count:    4,
		Normal:   n,
		Color:    col,
		Alpha:    alpha,
		Emissive: emissive,
		TwoSided: twoSided,
	})
	m.Bounds.Expand(a)
	m.Bounds.Expand(b)
	m.Bounds.Expand(c)
	m.Bounds.Expand(d)
}

// Merge appends all faces from src transformed by tr into m.
func (m *Mesh) Merge(src *Mesh, tr math3d.Transform) {
	if src == nil || len(src.Faces) == 0 {
		return
	}
	for _, f := range src.Faces {
		out := f
		cnt := int(f.Count)
		if cnt < 3 {
			continue
		}
		for i := range cnt {
			out.V[i] = tr.Apply(f.V[i])
			m.Bounds.Expand(out.V[i])
		}
		out.Normal = out.V[1].Sub(out.V[0]).Cross(out.V[2].Sub(out.V[0])).Normalize()
		m.Faces = append(m.Faces, out)
	}
}

// Clone returns a deep copy of m.
func (m *Mesh) Clone() *Mesh {
	if m == nil {
		return nil
	}
	cp := &Mesh{
		Name:   m.Name,
		Faces:  make([]Face, len(m.Faces)),
		Bounds: m.Bounds,
	}
	copy(cp.Faces, m.Faces)
	return cp
}
