package render

import (
	"math"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

// Leave room for the entire tail fan even at full deflection.
const koiClearance = .46
const escapeDuration = 1.4

// DisperseKoi gives nearby fish an outward impulse. Reduce its component
// normal to a wall so a startled fish can escape along the bank.
func (w *WaterMesh) DisperseKoi(wx, wz float32) int {
	dispersed := 0
	for i := range w.Koi {
		k := &w.Koi[i]
		d := math3d.V3(k.X-wx, 0, k.Z-wz)
		dist := d.Len()
		if dist >= 4.5 {
			continue
		}
		if dist < .05 {
			d = math3d.V3(k.VX, 0, k.VZ)
		}
		burst := d.Normalize().Mul(2.2 - .32*dist)
		k.VX = math3d.Clamp(burst.X, (float32(w.MinX)+koiClearance-k.X)*3, (float32(w.MaxX)-koiClearance-k.X)*3)
		k.VZ = math3d.Clamp(burst.Z, (float32(w.MinZ)+koiClearance-k.Z)*3, (float32(w.MaxZ)-koiClearance-k.Z)*3)
		if k.VZ > -.24 && k.VZ < .24 {
			k.VZ = .64
			if k.Z > float32(w.MinZ+w.MaxZ)*.5 {
				k.VZ = -.64
			}
		}
		k.Startled = escapeDuration
		dispersed++
	}
	return dispersed
}

// A loose circuit keeps opposing swimmers apart. Steer toward the return
// lane before reaching either end instead of reflecting off the wall.
func (w *WaterMesh) swim(dt float32) {
	left, right := float32(w.MinX)+koiClearance, float32(w.MaxX)-koiClearance
	near, far := float32(w.MinZ)+koiClearance, float32(w.MaxZ)-koiClearance
	response := 1 - float32(math.Exp(-3*float64(dt)))
	for i := range w.Koi {
		k := &w.Koi[i]
		dir := float32(1)
		if k.Z > far-.34 || (k.Z > near+.34 && k.VZ < 0) {
			dir = -1
		}
		wander := float32(math.Sin(float64(w.Time*.77 + float32(i)*2.4)))
		targetX := (left+right)*.5 + dir*.29 + wander*.135
		vx := (targetX - k.X) * 1.25
		vz := dir * (.37 + .064*wander)
		// Yield to a fish ahead in the same lane, sliding alongside it.
		for j := range w.Koi {
			if i == j {
				continue
			}
			other := &w.Koi[j]
			dx, dz := k.X-other.X, (other.Z-k.Z)*dir
			if dz > 0 && dz < 1 && dx*dx < .12 {
				pressure := (1 - dz) * (1 - dx*dx/.12)
				vz *= 1 - .85*pressure
				vx += float32(math.Copysign(float64(.36*pressure), float64(dx)))
			}
		}
		k.VX += (vx - k.VX) * response
		k.VZ += (vz - k.VZ) * response
		k.X = math3d.Clamp(k.X+k.VX*dt, left, right)
		k.Z = math3d.Clamp(k.Z+k.VZ*dt, near, far)
		k.Startled = max(0, k.Startled-dt)
		speed := float32(math.Sqrt(float64(k.VX*k.VX + k.VZ*k.VZ)))
		k.Phase += dt * (2.7 + 4.8*speed)
	}
}

// Loft the back between pairs of gill, saddle and tail sections. The wave
// travels down the spine with increasing amplitude toward the forked tail.
func (w *WaterMesh) submitKoi(r *Renderer, cam *math3d.IsoCamera, ox, oy float32, mood Mood) {
	for i := range w.Koi {
		k := &w.Koi[i]
		center := math3d.V3(k.X, w.HeightAt(k.X, k.Z)-.021, k.Z)
		ahead := math3d.V3(k.VX, 0, k.VZ).Normalize()
		side := math3d.V3(ahead.Z, 0, -ahead.X)
		point := func(z, x, h float32) math3d.Vec3 {
			p := center.Add(ahead.Mul(z)).Add(side.Mul(x))
			p.Y += h
			return p
		}
		burst := k.Startled / escapeDuration
		s, c := math.Sincos(float64(k.Phase))
		bend := float32(s) * (.047 + .027*burst)
		flick := float32(.82*s-.57*c) * (.095 + .036*burst)
		patch := math3d.HexRGB(0xFFF3CF)
		if i == 1 {
			patch = math3d.HexRGB(0xF65233)
		}
		shade := math3d.Clamp01(1.7 - float32(math.Abs(float64(k.Z-float32(w.MinZ+w.MaxZ)*.5))))
		face := func(a, b, c, d math3d.Vec3, col math3d.ColorRGB, alpha float32) {
			r.SubmitQuadUp(a, b, c, d, col.Mul(1-.48*shade), alpha, .47, LayerGlint, cam, ox, oy, mood)
		}
		// Shift the submerged silhouette down the view ray so it sorts
		// behind the scales while remaining visible under the belly.
		shadow := center.Sub(math3d.V3(.10, .161, .10))
		face(shadow.Add(ahead.Mul(.234)), shadow.Add(side.Mul(.127)), shadow.Sub(ahead.Mul(.255)), shadow.Sub(side.Mul(.127)), math3d.HexRGB(0x082E41), .34)

		// Alternate colored saddles across the ridge, keeping the flanks
		// darker than the stripe of sky reflected on the back.
		for _, sign := range [...]float32{-1, 1} {
			skin := k.Color
			if sign < 0 {
				skin = skin.Mul(.85)
			}
			saddle := patch
			if i == 3 && sign > 0 {
				saddle = math3d.HexRGB(0x403644)
			}
			ridge, flank := point(.278, 0, .012), point(.267, sign*.042, 0)
			section := func(z, x, width, h float32, col math3d.ColorRGB) {
				next := point(z, x, h)
				edge := point(z+sign*.009, x+sign*width, 0)
				face(ridge, flank, edge, next, col, 1)
				ridge, flank = next, edge
			}
			lip := ridge.Add(flank)
			section(.154, 0, .097, .047, skin)
			// Align the eye center with the cheek's center in X/Z so a
			// turn never sorts the eye behind the larger face.
			eye := lip.Add(ridge).Add(flank).Mul(.25)
			eye.Y += .013
			face(eye.Add(ahead.Mul(.02)), eye.Add(side.Mul(.019)), eye.Sub(ahead.Mul(.02)), eye.Sub(side.Mul(.019)), math3d.HexRGB(0x382738), 1)
			section(.073, .1*bend, .112, .051, saddle)
			section(-.083, .32*bend, .085, .038, skin.Mul(1.08))
			section(-.216, bend, .029, .01, saddle)
			face(point(-.21, bend, 0), flank, point(-.37, flick+sign*.12, 0), point(-.314, flick*.76, 0), patch, .84)
			fin := sign * (.188 + .016*float32(c))
			face(point(.117, .09*sign, 0), point(.048, fin, 0), point(-.041, fin, 0), point(.013, .086*sign, 0), patch.Mix(skin, .35), .78)
			if burst > .05 {
				// Two narrow surface streaks peel away during the escape stroke.
				face(point(.126, .14*sign, .024), point(-.195, .275*sign, .024), point(-.267, .29*sign, .024), point(.066, .144*sign, .024), math3d.HexRGB(0xCAFFF5), .82*burst)
			}
		}
	}
}
