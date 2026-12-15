package render

import (
	"math"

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
	if len(w.Ripples) == 12 {
		copy(w.Ripples, w.Ripples[1:])
		w.Ripples = w.Ripples[:len(w.Ripples)-1]
	}
	w.Ripples = append(w.Ripples, WaterRipple{
		X:      wx,
		Z:      wz,
		Age:    0,
		MaxAge: 1.6,
		MaxRad: 1.85,
	})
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

	w.swim(dt)
}

func (rp WaterRipple) radius() float32 {
	return .12 + rp.Age/rp.MaxAge*rp.MaxRad
}

// HeightAt computes the animated Low-Poly water height at world (x, z).
func (w *WaterMesh) HeightAt(x, z float32) float32 {
	t := float64(w.Time)
	h := w.BaseY +
		0.032*float32(math.Sin(float64(x)*1.9+t*2.2)) +
		0.026*float32(math.Cos(float64(z)*1.5-t*1.8))
	// A compact crest and trough preserve the surrounding waterline.
	// Limit the combined displacement even when taps coincide.
	var displacement float32
	for _, rp := range w.Ripples {
		dx, dz := x-rp.X, z-rp.Z
		dist := float32(math.Sqrt(float64(dx*dx + dz*dz)))
		u := (dist - rp.radius()) / .58
		if u*u < 1 {
			window := 1 - u*u
			displacement += .072 * (1 - rp.Age/rp.MaxAge) * window * window * (1 - 5*u*u)
		}
	}
	return h + math3d.Clamp(displacement, -.045, .07)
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

	w.submitKoi(r, cam, offsetX, offsetY, mood)
	w.submitRipples(r, cam, offsetX, offsetY, mood)
}

var waveRing = func() [24]math3d.Vec3 {
	var ring [24]math3d.Vec3
	for i := range ring {
		s, c := math.Sincos(float64(i) * 2 * math.Pi / float64(len(ring)))
		ring[i] = math3d.V3(float32(c), 0, float32(s))
	}
	return ring
}()

// Submit the crests as broken ribbons on the water layer. The bridge,
// wheel and boat then occlude them without a separate screen-space mask.
func (w *WaterMesh) submitRipples(r *Renderer, cam *math3d.IsoCamera, ox, oy float32, mood Mood) {
	for _, rp := range w.Ripples {
		fade := 1 - rp.Age/rp.MaxAge
		origin := math3d.V3(rp.X, 0, rp.Z)
		radius := rp.radius()
		for j := range 2 {
			rad := radius - .45*float32(j)
			if rad <= .09 {
				continue
			}
			width, alpha := .024+.04*fade, .87*fade
			if j == 1 {
				width *= .66
				alpha *= .58 * math3d.Clamp01((rad-.09)*6)
			}
			var prev, inner math3d.Vec3
			visible := false
			for i := 0; i <= len(waveRing); i++ {
				v := waveRing[i%len(waveRing)]
				p := origin.Add(v.Mul(rad))
				if p.X < float32(w.MinX) || p.X > float32(w.MaxX) || p.Z < float32(w.MinZ) || p.Z > float32(w.MaxZ) {
					visible = false
					continue
				}
				p.Y = w.HeightAt(p.X, p.Z)
				q := p.Sub(v.Mul(width))
				if visible {
					r.SubmitQuadUp(prev, p, q, inner, math3d.HexRGB(0xDBFFFF), alpha, .83, LayerGlint, cam, ox, oy, mood)
				}
				prev, inner, visible = p, q, true
			}
		}
	}
}
