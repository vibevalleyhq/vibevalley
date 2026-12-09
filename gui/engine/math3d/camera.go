package math3d

import "math"

// IsoCamera implements an orthographic dimetric/isometric 3D camera tailored for
// 16x16 courtyard scenes. World axes:
//   - +X goes down-right on screen
//   - +Z goes down-left on screen
//   - +Y goes straight up on screen
//
// Default pitch is 30 degrees (sin=0.5, cos=0.866), giving a crisp Low-Poly
// isometric silhouette with exact closed-form ScreenToWorld ground inversion.
type IsoCamera struct {
	PitchRad float32 // Elevation angle (default ~30 deg = pi/6)
	CosP     float32 // cos(PitchRad)
	SinP     float32 // sin(PitchRad)

	// TileScale is pixels per world unit at Zoom=1.0 (auto-fitted to viewport by FitBounds).
	TileScale float32
	Zoom      float32
	PanX      float32 // Screen-space horizontal pan offset (DIPs)
	PanY      float32 // Screen-space vertical pan offset (DIPs)

	// Target is the world-space point anchored to viewport center before PanX/PanY.
	Target Vec3
}

// NewIsoCamera creates an isometric camera with the given pitch angle in radians.
// If pitchRad <= 0, defaults to 30 degrees (pi/6).
func NewIsoCamera(pitchRad float32) *IsoCamera {
	if pitchRad <= 0 {
		pitchRad = float32(math.Pi / 6.0)
	}
	return &IsoCamera{
		PitchRad:  pitchRad,
		CosP:      float32(math.Cos(float64(pitchRad))),
		SinP:      float32(math.Sin(float64(pitchRad))),
		TileScale: 34.0,
		Zoom:      1.0,
		Target:    Vec3{X: 8.0, Y: 0.0, Z: 8.0},
	}
}

// FitViewport computes a responsive TileScale so a worldSize x worldSize diamond
// frames comfortably inside (viewW, viewH).
func (c *IsoCamera) FitViewport(viewW, viewH, worldSize float32) {
	if viewW <= 0 || viewH <= 0 || worldSize <= 0 {
		return
	}
	// Total projected width of a worldSize x worldSize diamond is 2 * worldSize * CosP * scale.
	// Total projected height including vertical buildings (~3.5 units) is (2*worldSize*SinP + 4.5) * scale.
	scaleW := (viewW * 0.90) / (2.0 * worldSize * c.CosP)
	scaleH := (viewH * 0.88) / (2.0*worldSize*c.SinP + 4.6)
	scale := scaleW
	if scaleH < scale {
		scale = scaleH
	}
	if scale < 8.0 {
		scale = 8.0
	}
	c.TileScale = scale
}

// Project transforms a 3D world point into 2D screen coordinates (sx, sy) relative to
// viewport origin (offsetX, offsetY) and returns the painter depth key (larger = closer to viewer).
func (c *IsoCamera) Project(p Vec3, offsetX, offsetY float32) (sx, sy, depth float32) {
	dx := p.X - c.Target.X
	dy := p.Y - c.Target.Y
	dz := p.Z - c.Target.Z

	s := c.TileScale * c.Zoom
	sx = offsetX + c.PanX + (dx-dz)*c.CosP*s
	sy = offsetY + c.PanY + ((dx+dz)*c.SinP-dy)*s
	// Depth increases towards the camera (higher X+Z and slightly higher Y).
	depth = (p.X + p.Z) + p.Y*0.18
	return sx, sy, depth
}

// ScreenToWorld intersects a screen coordinate (sx, sy) with the horizontal plane y = planeY
// and returns the corresponding world (wx, wz) coordinates.
func (c *IsoCamera) ScreenToWorld(sx, sy, offsetX, offsetY, planeY float32) (wx, wz float32) {
	s := c.TileScale * c.Zoom
	if s < 1e-4 || c.CosP < 1e-4 || c.SinP < 1e-4 {
		return c.Target.X, c.Target.Z
	}
	// u = dx - dz, v = dx + dz
	u := (sx - offsetX - c.PanX) / (c.CosP * s)
	dy := planeY - c.Target.Y
	v := ((sy - offsetY - c.PanY)/s + dy) / c.SinP

	dx := 0.5 * (u + v)
	dz := 0.5 * (v - u)
	return c.Target.X + dx, c.Target.Z + dz
}

// ViewDirection returns the unit vector pointing from the scene toward the orthographic camera.
func (c *IsoCamera) ViewDirection() Vec3 {
	// Orthographic iso camera sits at (+X, +Y, +Z) looking toward origin.
	return Vec3{X: 0.70710678 * c.CosP, Y: c.SinP, Z: 0.70710678 * c.CosP}.Normalize()
}
