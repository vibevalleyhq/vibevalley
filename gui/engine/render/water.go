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
	pad := float32(0.28)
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

// Submit queues animated Low-Poly water quads and swimming koi diamonds into r.
func (w *WaterMesh) Submit(r *Renderer, cam *math3d.IsoCamera, offsetX, offsetY float32, mood Mood) {
	if r == nil || cam == nil {
		return
	}
	// Subdivide canal into 0.5-unit tiles along X and 1.0-unit along Z for lively faceted waves.
	// Precompute the shared grid vertices once (e.g. 5x17=85) instead of 4x per quad (256).
	const stepX = float32(0.5)
	const stepZ = float32(1.0)
	nx := int(float32(w.MaxX-w.MinX)/stepX + 0.5)
	nz := int(float32(w.MaxZ-w.MinZ)/stepZ + 0.5)
	if nx > 0 && nz > 0 && nx < 16 && nz < 48 {
		var hGrid [17][49]float32
		for ix := 0; ix <= nx; ix++ {
			x := float32(w.MinX) + float32(ix)*stepX
			for iz := 0; iz <= nz; iz++ {
				z := float32(w.MinZ) + float32(iz)*stepZ
				hGrid[ix][iz] = w.HeightAt(x, z)
			}
		}
		for ix := range nx {
			x := float32(w.MinX) + float32(ix)*stepX
			for iz := range nz {
				z := float32(w.MinZ) + float32(iz)*stepZ
				h00 := hGrid[ix][iz]
				h01 := hGrid[ix][iz+1]
				h11 := hGrid[ix+1][iz+1]
				h10 := hGrid[ix+1][iz]

				avgH := (h00 + h01 + h11 + h10) * 0.25
				crestT := math3d.Clamp01((avgH-w.BaseY+0.05)/0.12)
				col := mood.WaterDeep.Mix(mood.WaterCrest, crestT)

				r.SubmitQuad(
					math3d.V3(x, h00, z),
					math3d.V3(x, h01, z+stepZ),
					math3d.V3(x+stepX, h11, z+stepZ),
					math3d.V3(x+stepX, h10, z),
					col, 0.90, 0.08, LayerWater, cam, offsetX, offsetY, mood,
				)
			}
		}
	} else {
		for x := float32(w.MinX); x < float32(w.MaxX)-0.01; x += stepX {
			for z := float32(w.MinZ); z < float32(w.MaxZ)-0.01; z += stepZ {
				h00 := w.HeightAt(x, z)
				h01 := w.HeightAt(x, z+stepZ)
				h11 := w.HeightAt(x+stepX, z+stepZ)
				h10 := w.HeightAt(x+stepX, z)

				avgH := (h00 + h01 + h11 + h10) * 0.25
				crestT := math3d.Clamp01((avgH-w.BaseY+0.05)/0.12)
				col := mood.WaterDeep.Mix(mood.WaterCrest, crestT)

				r.SubmitQuad(
					math3d.V3(x, h00, z),
					math3d.V3(x, h01, z+stepZ),
					math3d.V3(x+stepX, h11, z+stepZ),
					math3d.V3(x+stepX, h10, z),
					col, 0.90, 0.08, LayerWater, cam, offsetX, offsetY, mood,
				)
			}
		}
	}

	// Render low-poly koi silhouettes gliding just beneath the surface.
	for i := range w.Koi {
		k := w.Koi[i]
		ky := w.BaseY + 0.03
		ang := float32(math.Atan2(float64(k.VX), float64(k.VZ)))
		wiggle := float32(math.Sin(float64(k.Phase))) * 0.04
		fwd := math3d.V3(float32(math.Sin(float64(ang))), 0, float32(math.Cos(float64(ang))))
		side := math3d.V3(fwd.Z, 0, -fwd.X)
		pos := math3d.V3(k.X, ky, k.Z)

		head := pos.Add(fwd.Mul(0.20))
		tail := pos.Sub(fwd.Mul(0.22)).Add(side.Mul(wiggle))
		left := pos.Add(side.Mul(0.08))
		right := pos.Sub(side.Mul(0.08))

		r.SubmitQuad(head, left, tail, right, k.Color, 0.95, 0.15, LayerWater, cam, offsetX, offsetY, mood)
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
