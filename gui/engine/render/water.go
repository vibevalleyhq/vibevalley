package render

import (
	"math"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

// WaterRipple is an expanding concentric water wave triggered by pointer clicks.
type WaterRipple struct {
	X, Z   float32
	Age    float32
	MaxAge float32
	MaxRad float32
}

// KoiFish represents a small swimming koi inside the water-cooling canal that darts
// away when a nearby water tile is clicked.
type KoiFish struct {
	X, Z     float32
	VX, VZ   float32
	Color    math3d.ColorRGB
	Phase    float32
	Startled float32 // remaining burst timer in seconds
}

// WaterMesh manages the animated Low-Poly water-cooling canal surface, ripples, and koi.
type WaterMesh struct {
	MinX, MaxX int     // Canal X grid range [MinX, MaxX)
	MinZ, MaxZ int     // Canal Z grid range [MinZ, MaxZ)
	BaseY      float32 // Resting water surface elevation
	Time       float32
	TempC      float32 // Simulated water-cooling loop temperature in °C

	Ripples []WaterRipple
	Koi     []KoiFish
}

// NewWaterMesh initializes a central water-cooling canal with gently swimming koi.
func NewWaterMesh(minX, maxX, minZ, maxZ int) *WaterMesh {
	cx := 0.5 * float32(minX+maxX)
	return &WaterMesh{
		MinX:  minX,
		MaxX:  maxX,
		MinZ:  minZ,
		MaxZ:  maxZ,
		BaseY: -0.08,
		TempC: 18.2,
		Koi: []KoiFish{
			{X: cx - 0.35, Z: 3.4, VX: 0.12, VZ: 0.42, Color: math3d.HexRGB(0xEC6E45), Phase: 0.0},
			{X: cx + 0.30, Z: 5.2, VX: -0.10, VZ: -0.36, Color: math3d.HexRGB(0xF6F1E6), Phase: 1.7},
			{X: cx - 0.15, Z: 11.4, VX: 0.14, VZ: 0.38, Color: math3d.HexRGB(0xF0B244), Phase: 3.1},
			{X: cx + 0.25, Z: 13.0, VX: -0.12, VZ: -0.34, Color: math3d.HexRGB(0xE85F42), Phase: 4.6},
		},
	}
}

// ContainsTile reports whether grid tile (tx, tz) is part of the water canal.
func (w *WaterMesh) ContainsTile(tx, tz int) bool {
	return tx >= w.MinX && tx < w.MaxX && tz >= w.MinZ && tz < w.MaxZ
}

// AddRipple spawns a new expanding wave at world (wx, wz).
func (w *WaterMesh) AddRipple(wx, wz float32) {
	w.Ripples = append(w.Ripples, WaterRipple{
		X:      wx,
		Z:      wz,
		Age:    0,
		MaxAge: 1.6,
		MaxRad: 1.85,
	})
	if len(w.Ripples) > 12 {
		w.Ripples = w.Ripples[len(w.Ripples)-12:]
	}
}

// DisperseKoi startles koi near (wx, wz) so they dart outward along the canal.
func (w *WaterMesh) DisperseKoi(wx, wz float32) int {
	dispersed := 0
	for i := range w.Koi {
		k := &w.Koi[i]
		dx := k.X - wx
		dz := k.Z - wz
		dist := float32(math.Sqrt(float64(dx*dx + dz*dz)))
		if dist < 4.5 {
			if dist < 0.05 {
				dx, dz, dist = 0.2, 1.0, 1.02
			}
			speed := float32(1.9)
			k.VX = (dx / dist) * speed
			k.VZ = (dz / dist) * speed
			k.Startled = 1.4
			dispersed++
		}
	}
	return dispersed
}

// Update advances sine waves, ripples, and koi motion by dt seconds.
func (w *WaterMesh) Update(dt float32) {
	if dt <= 0 {
		return
	}
	w.Time += dt
	// Gentle temperature oscillation around 18.2°C
	w.TempC = 18.2 + 0.3*float32(math.Sin(float64(w.Time*0.35)))

	// Update ripples
	alive := w.Ripples[:0]
	for _, rp := range w.Ripples {
		rp.Age += dt
		if rp.Age < rp.MaxAge {
			alive = append(alive, rp)
		}
	}
	w.Ripples = alive

	// Update koi fish inside canal bounds
	pad := float32(0.39)
	minX := float32(w.MinX) + pad
	maxX := float32(w.MaxX) - pad
	minZ := float32(w.MinZ) + pad
	maxZ := float32(w.MaxZ) - pad
	for i := range w.Koi {
		k := &w.Koi[i]
		k.Phase += dt * 4.5
		if k.Startled > 0 {
			k.Startled -= dt
			if k.Startled < 0 {
				k.Startled = 0
			}
			// Dampen back to leisurely cruise speed
			k.VX *= 1.0 - math3d.Clamp01(dt*1.2)
			k.VZ *= 1.0 - math3d.Clamp01(dt*0.8)
		} else {
			// Ensure minimum cruising drift along canal
			if math.Abs(float64(k.VZ)) < 0.22 {
				if k.VZ >= 0 {
					k.VZ = 0.34
				} else {
					k.VZ = -0.34
				}
			}
		}
		k.X += k.VX * dt
		k.Z += k.VZ * dt
		if k.X < minX {
			k.X = minX
			k.VX = float32(math.Abs(float64(k.VX)))
		} else if k.X > maxX {
			k.X = maxX
			k.VX = -float32(math.Abs(float64(k.VX)))
		}
		if k.Z < minZ {
			k.Z = minZ
			k.VZ = float32(math.Abs(float64(k.VZ)))
		} else if k.Z > maxZ {
			k.Z = maxZ
			k.VZ = -float32(math.Abs(float64(k.VZ)))
		}
	}
}

// HeightAt computes the animated Low-Poly water height at world (x, z).
func (w *WaterMesh) HeightAt(x, z float32) float32 {
	t := float64(w.Time)
	h := w.BaseY +
		0.032*float32(math.Sin(float64(x)*1.9+t*2.2)) +
		0.026*float32(math.Cos(float64(z)*1.5-t*1.8))
	for i := range w.Ripples {
		rp := w.Ripples[i]
		dx := x - rp.X
		dz := z - rp.Z
		dist := float32(math.Sqrt(float64(dx*dx + dz*dz)))
		ringR := (rp.Age / rp.MaxAge) * rp.MaxRad
		delta := float32(math.Abs(float64(dist - ringR)))
		if delta < 0.45 {
			fade := 1.0 - (rp.Age / rp.MaxAge)
			h += 0.09 * fade * float32(math.Cos(float64(delta/0.45)*math.Pi*0.5))
		}
	}
	return h
}

// Submit queues animated Low-Poly water quads and articulated koi into r.
func (w *WaterMesh) Submit(r *Renderer, cam *math3d.IsoCamera, offsetX, offsetY float32, mood Mood) {
	if r == nil || cam == nil {
		return
	}
	// Sweep half-unit facets in strips, sharing each pair of edge heights
	// with the next face. Falloff at the walls and under the central vault
	// leaves a brighter, moving channel between the banks.
	v := math3d.V3
	x0, x1 := float32(w.MinX), float32(w.MaxX)
	z0, z1 := float32(w.MinZ), float32(w.MaxZ)
	center := (z0 + z1) * .5
	const step = .5
	for x := x0; x < x1; x += step {
		h00, h10 := w.HeightAt(x, z0), w.HeightAt(x+step, z0)
		margin := min(x-x0, x1-x-step)
		bank := .91 + .09*math3d.Clamp01(margin*2)
		for z := z0; z < z1; z += step {
			h01, h11 := w.HeightAt(x, z+step), w.HeightAt(x+step, z+step)
			level := (h00+h10+h01+h11)*.25 - w.BaseY
			crest := math3d.Clamp01(.5 + level*7 + (h11-h00)*2.1)
			under := math3d.Clamp01(1.85 - float32(math.Abs(float64(z+step*.5-center))))
			c := mood.WaterDeep.Mix(mood.WaterCrest, crest).Mul(bank * (1 - .54*under))
			r.SubmitQuad(v(x, h00, z), v(x, h01, z+step), v(x+step, h11, z+step), v(x+step, h10, z), c, 1, .13, LayerWater, cam, offsetX, offsetY, mood)
			h00, h10 = h01, h11
		}
	}
	// Short horizontal glints break the long rows of the faceted channel.
	for i := range (w.MaxZ - w.MinZ) * 2 {
		phase := float64(w.Time*1.66) + float64(i)*2.41
		z := z0 + .25 + float32(i)*.5 + .08*float32(math.Cos(phase))
		if z > center-1.2 && z < center+1.2 {
			continue
		}
		x := x0 + .22 + (x1-x0-.44)*float32(i*7%19)/18
		y := w.HeightAt(x, z)
		t := .5 + .5*float32(math.Sin(phase))
		l, b := .057+.119*t, .013+.012*t
		r.SubmitQuadUp(v(x-l, y, z+l), v(x+b, y, z+b), v(x+l, y, z-l), v(x-b, y, z-b), math3d.HexRGB(0xD2FFF3), (.13+.42*t)*(1-.67*mood.NightGlow), .62, LayerGlint, cam, offsetX, offsetY, mood)
	}

	// A broken ribbon of light extends toward the viewer from each
	// lamp or cooling outlet. Keep it on the water, behind boats and piers.
	for _, light := range r.lights {
		if light.Pos.X < float32(w.MinX)-1.7 || light.Pos.X > float32(w.MaxX)+1.7 {
			continue
		}
		for j := range 6 {
			wave := float64(w.Time*2.1) + float64(j)*2.7 + float64(light.Pos.Z)
			x := math3d.Clamp(light.Pos.X, float32(w.MinX)+.32, float32(w.MaxX)-1.22) + float32(j)*.155
			z := light.Pos.Z + .155*float32(j) + .075*float32(math.Sin(wave))
			if z < float32(w.MinZ)+.3 || z > float32(w.MaxZ)-.3 {
				continue
			}
			y := w.HeightAt(x, z)
			width := .12 + .045*float32(math.Cos(wave))
			opacity := (.85 - .1*float32(j)) * mood.NightGlow
			r.SubmitQuadUp(math3d.V3(x-width, y, z+width), math3d.V3(x+.05, y, z+.05), math3d.V3(x+width, y, z-width), math3d.V3(x-.05, y, z-.05), light.Color, opacity, 1, LayerGlint, cam, offsetX, offsetY, mood)
		}
	}

	// Render low-poly koi silhouettes gliding just beneath the surface.
	for i := range w.Koi {
		k := w.Koi[i]
		pos := math3d.V3(k.X, w.HeightAt(k.X, k.Z)-.018, k.Z)
		fwd := math3d.V3(k.VX, 0, k.VZ).Normalize()
		side := math3d.V3(fwd.Z, 0, -fwd.X)
		stroke := float32(math.Sin(float64(k.Phase)))
		point := func(z, x float32) math3d.Vec3 { return pos.Add(fwd.Mul(z)).Add(side.Mul(x)) }
		// Keep the white band separate from the head so it cannot sort
		// underneath the fish as it changes direction.
		pearl := math3d.HexRGB(0xFAE8CA)
		if i == 1 {
			pearl = math3d.HexRGB(0xF48449)
		}
		patch := func(z0, w0, z1, w1 float32, col math3d.ColorRGB) {
			r.SubmitQuadUp(point(z0, -w0), point(z0, w0), point(z1, w1), point(z1, -w1), col, .95, .48, LayerGlint, cam, offsetX, offsetY, mood)
		}
		patch(.22, .036, .108, .094, k.Color)
		patch(.108, .094, .032, .10, pearl)
		patch(.032, .10, -.18, .033, k.Color)
		for _, sign := range []float32{-1, 1} {
			r.SubmitQuadUp(point(-.148, 0), point(-.17, .04*sign), point(-.334, .1*sign+.075*stroke), point(-.258, .046*stroke), pearl, .82, .35, LayerGlint, cam, offsetX, offsetY, mood)
			r.SubmitQuadUp(point(.07, .085*sign), point(.01, .14*sign), point(-.055, .148*sign), point(-.025, .08*sign), k.Color, .82, .38, LayerGlint, cam, offsetX, offsetY, mood)
		}
	}
}

// PaintRipples draws crisp projected concentric ripple ellipses over the water surface.
func (w *WaterMesh) PaintRipples(p *myui.Painter, cam *math3d.IsoCamera, offsetX, offsetY float32) {
	if p == nil || cam == nil || len(w.Ripples) == 0 {
		return
	}
	var ring myui.Path
	for i := range w.Ripples {
		rp := w.Ripples[i]
		t := rp.Age / rp.MaxAge
		rad := 0.16 + t*rp.MaxRad
		alpha := math3d.Clamp01(1.0-t) * 0.82
		if alpha <= 0.01 {
			continue
		}
		col := style.RGBA(232, 248, 252, alpha)
		ring.Reset()
		const segs = 16
		for s := 0; s <= segs; s++ {
			a := float64(s) * (2.0 * math.Pi / segs)
			wx := rp.X + rad*float32(math.Cos(a))
			wz := rp.Z + rad*float32(math.Sin(a))
			sx, sy, _ := cam.Project(math3d.V3(wx, w.BaseY+0.05, wz), offsetX, offsetY)
			if s == 0 {
				ring.MoveTo(sx, sy)
			} else {
				ring.LineTo(sx, sy)
			}
		}
		ring.Close()
		p.StrokePath(&ring, 1.6*(1.0-t*0.5), col)
	}
}
