package engine

import (
	"math"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/engine/mesh"
	"vibevalley.dev/vibevalley/gui/engine/render"
)

// A movement state never replaces the helper's assigned job. A courier
// checks a book when restocking and only waters at a plot.
func (h *Helper) poseState(world *World) HelperState {
	if h.PathIdx < len(h.Path) {
		return HelperStateWalking
	}
	if h.yielding || h.WaitTimer <= 0 || len(h.Path) == 0 {
		return HelperStateIdle
	}
	if h.State == HelperStateWorking {
		if h.returning {
			return HelperStateReading
		}
		if h.HomePlot < 0 || h.HomePlot >= len(world.Plots) {
			return HelperStateIdle
		}
		plot := world.Plots[h.HomePlot]
		delta := math3d.V3(plot.X-h.X, 0, plot.Z-h.Z).RotateY(-h.Yaw)
		// A reroute may end on the nearest reachable square outside
		// arm's reach. Wait for the final turn before raising the can.
		if delta.Z <= 0 || delta.Z > 1.84 || abs(delta.X) > .18 {
			return HelperStateIdle
		}
	}
	return h.State
}

type helperPose struct {
	body, head, eyes  math3d.Transform
	thigh, shin, boot [2]math3d.Transform
	sleeve, cuff      [2]math3d.Transform
	prop              *mesh.Mesh
	grip              math3d.Transform
}

// Rotation about a point in the sculpted rest pose.
func pivot(at, bind math3d.Vec3, yaw, pitch float32) math3d.Transform {
	tr := math3d.Transform{Yaw: yaw, Pitch: pitch}
	tr.Pos = at.Sub(tr.Apply(bind))
	return tr
}

func easePose(x float32) float32 {
	x = math3d.Clamp01(x)
	return x * x * (3 - 2*x)
}

func (h *Helper) pose(world *World, lib *mesh.Library, t float32) helperPose {
	v := math3d.V3
	// Stagger the start of each gesture by identity, independent of roster order.
	offset := float32(mixString(0, h.ID)%400) * .01
	t += offset
	var p helperPose
	sine := func(a float32) float32 { return float32(math.Sin(float64(a))) }
	breath := sine(t * 2.45)
	walk := h.Stride
	swing := float32(math.Cos(float64(h.Phase))) * walk
	// The hips follow the grade; only the soles snap to individual treads.
	var ground float32
	for k := -2; k <= 2; k++ {
		ground += bridgeHeight(h.X+.045*float32(k), h.Z) * .2
	}
	bob := .024*walk*(1-swing*swing) + .009*breath*(1-walk)
	hip := v(h.X, ground+.30+bob, h.Z)
	idleLean, idleNod, idleLook := .05*walk, .03*breath, .17*sine(t*1.46)*(1-walk)
	lean, nod, look := idleLean, idleNod, idleLook
	upper, lower, tilt := float32(0), float32(-.35), float32(0)
	// Leave the first .4 s for the final half-turn. Lower the arms
	// before departing, including when the next task starts in place.
	raise := helperStopDuration - h.WaitTimer - .4 - offset*.025
	hold := min(raise, h.WaitTimer)
	weight := easePose(hold / .34)
	state := h.poseState(world)
	switch {
	case h.carryingParcel():
		p.prop, upper, lower = lib.Parcel, -.49, -1.72
		weight = easePose((walk - .20) / .8)
	case state == HelperStateReading:
		p.prop, upper, lower, tilt = lib.Book, -.63, -2.12+.04*breath, -.43
		nod, look = .22+.035*breath, .12*sine(3*t)
	case state == HelperStateTesting:
		p.prop, upper, lower, tilt = lib.Terminal, -.71, -1.94, -.32
		nod, look = .16+.046*sine(t*6), 0
	case state == HelperStateWorking:
		pour := easePose((hold - .25) / .23)
		p.prop, upper, lower, tilt = lib.WateringCan, -.48-.67*pour, -1.64-.33*pour, .09+.41*pour
		lean, nod = .14*pour, .19*pour
	case state == HelperStateResting:
		p.prop, upper, lower, tilt = lib.Teacup, -.51, -2.11-.27*breath, -.15-.22*breath
		nod = -.08 * breath
	}
	lean = idleLean + weight*(lean-idleLean)
	nod = idleNod + weight*(nod-idleNod)
	look = idleLook + weight*(look-idleLook)
	p.body = pivot(hip, v(0, .30, 0), h.Yaw, lean)
	neck := v(0, .66, 0)
	p.head = pivot(p.body.Apply(neck), neck, h.Yaw+look, nod)
	p.eyes = p.head
	p.eyes.Pos = p.head.Apply(v(0, .84, 0))
	// Close the lids briefly, with different timing for each character.
	lid := math3d.Clamp((1-sine(t*1.69))*55, .13, 1)
	p.eyes.Scale = v(1, lid, 1)
	// Keep the primary hand on the handle as the tool unfolds. Zero scale
	// means identity in the renderer, so skip hidden props below.
	size := easePose((weight - .18) / .64)
	var grip math3d.Vec3
	for i, side := range [...]float32{-1, 1} {
		p.plantFoot(h, hip, i, side)
		a := -side*swing*.65 + .06*breath
		b := a - .37
		if p.prop != nil && (p.prop != lib.Teacup || i == 1) {
			a += weight * (upper - a)
			b += weight * (lower - b)
			if p.prop == lib.Terminal && i == 1 {
				b += weight * .18 * sine(t*15)
			}
		}
		shoulder := p.body.Apply(v(side*.223, .59, .018))
		p.sleeve[i] = math3d.Transform{Pos: shoulder, Yaw: h.Yaw, Pitch: a}
		elbow := p.sleeve[i].Apply(v(0, -.163, 0))
		p.cuff[i] = math3d.Transform{Pos: elbow, Yaw: h.Yaw, Pitch: b}
		hand := p.cuff[i].Apply(v(0, -.19, 0))
		if i == 0 && p.prop != lib.Teacup {
			grip = hand.Add(v(.223*size, 0, 0).RotateY(h.Yaw))
		} else if i == 1 && p.prop == lib.Teacup {
			grip = hand.Add(v(-.074, .026, 0).Mul(size).RotateY(h.Yaw))
		}
	}
	p.grip = math3d.Transform{Pos: grip, Yaw: h.Yaw, Pitch: tilt * weight, Scale: v(size, size, size)}
	return p
}

// Stance travels backward in local space at exactly the forward speed.
// In swing the boot arcs to the next contact. A two-link leg solves from
// hip to ankle so neither the knee bend nor breathing lifts a planted foot.
func (p *helperPose) plantFoot(h *Helper, hip math3d.Vec3, i int, side float32) {
	v := math3d.V3
	u := h.Phase/(2*math.Pi) + float32(i)*.5
	u -= float32(math.Floor(float64(u)))
	z, lift := (.25-u)*helperStrideLength, float32(0)
	if u > .5 {
		a := (u - .5) * 2 * math.Pi
		z = -.25 * helperStrideLength * float32(math.Cos(float64(a)))
		lift = .10 * float32(math.Sin(float64(a)))
	}
	z *= h.Stride
	hip = hip.Add(v(side*.095, 0, 0).RotateY(h.Yaw))
	sole := hip.Add(v(0, 0, z).RotateY(h.Yaw))
	sole.Y = bridgeHeight(sole.X, sole.Z) + lift*h.Stride
	p.boot[i] = math3d.Transform{Pos: sole, Yaw: h.Yaw}
	drop := hip.Y - (sole.Y + .084)
	distance := float32(math.Hypot(float64(drop), float64(z)))
	// At full extension or on stairs, share any extra reach between both segments.
	const link = .15
	length := max(link, distance*.5)
	bend := float32(math.Acos(float64(distance / (2 * length))))
	angle := float32(math.Atan2(float64(-z), float64(drop)))
	thigh := math3d.Transform{Pos: hip, Yaw: h.Yaw, Pitch: angle - bend, Scale: v(1, length/link, 1)}
	p.thigh[i] = thigh
	p.shin[i] = math3d.Transform{Pos: thigh.Apply(v(0, -link, 0)), Yaw: h.Yaw, Pitch: angle + bend, Scale: thigh.Scale}
}

func (s *Surface) submitHelpers(world *World, ox, oy float32, mood render.Mood) {
	for i := range world.Helpers {
		h := &world.Helpers[i]
		parts := s.Lib.HelperParts(h.Colors.Coat, h.Colors.Accent, h.Colors.Hair, h.HasHat)
		pose := h.pose(world, s.Lib, world.SimTime)
		layer := render.LayerScene
		draw := func(m *mesh.Mesh, tr math3d.Transform) {
			s.Renderer.Submit(m, tr, layer, s.Camera, ox, oy, mood)
		}
		draw(parts.Body, pose.body)
		draw(parts.Head, pose.head)
		draw(parts.Eyes, pose.eyes)
		if pose.grip.Scale.X > 0 {
			draw(pose.prop, pose.grip)
		}
		if pose.prop == s.Lib.WateringCan && pose.grip.Pitch > .39 {
			s.submitPour(pose.grip, world.Plots[h.HomePlot], world.SimTime, ox, oy, mood)
		}
		for j := range 2 {
			draw(parts.Sleeve, pose.sleeve[j])
			draw(parts.Cuff, pose.cuff[j])
			draw(parts.Leg, pose.thigh[j])
			draw(parts.Leg, pose.shin[j])
			draw(parts.Boot, pose.boot[j])
			foot := pose.boot[j].Pos
			ground := bridgeHeight(foot.X, foot.Z)
			weight := 1 - math3d.Clamp01((foot.Y-ground)*10)
			// Two feathered octagons follow each sole independently.
			for k, r := range [...]float32{.188, .114} {
				alpha := [...]float32{.10, .06 + .20*weight}[k]
				point := func(x, z float32) math3d.Vec3 { return math3d.V3(foot.X+x*r, ground, foot.Z+z*r) }
				strip := func(z0, z1, w0, w1 float32) {
					s.Renderer.SubmitQuadUp(point(-w0, z0), point(-w1, z1), point(w1, z1), point(w0, z0), math3d.HexRGB(0x14233B), alpha, 0, layer, s.Camera, ox, oy, mood)
				}
				strip(-1, -.42, .42, 1)
				strip(-.42, .42, 1, 1)
				strip(.42, 1, 1, .42)
			}
		}
	}
}

// Three staggered streams follow the brass rose and fall onto the nearest
// patch of soil. The drops are drawn in the crop layer, behind nearer leaves.
func (s *Surface) submitPour(grip math3d.Transform, plot Plot, t, ox, oy float32, mood render.Mood) {
	v := math3d.V3
	spout := grip.Apply(v(0, .104, .416))
	target := v(plot.X, .35, plot.Z)
	bed := target.Sub(spout)
	target = spout.Lerp(target, math3d.Clamp(.32/max(.01, bed.Len()), .32, .85))
	target.Y = .35
	for i := range 9 {
		phase := t*3.75 + float32(i)*.383
		u := phase - float32(math.Floor(float64(phase)))
		p := spout.Lerp(target, u)
		p.Y += (spout.Y - target.Y) * u * (1 - u)
		p = p.Add(v(float32(i%3-1)*(.023+.062*u), 0, 0).RotateY(grip.Yaw))
		side, up := v(.017, 0, -.017), v(0, .023+.022*u, 0)
		s.Renderer.SubmitQuad(p.Sub(side), p.Sub(up), p.Add(side), p.Add(up), math3d.HexRGB(0x97F8FF), .88, .86, render.LayerScene, s.Camera, ox, oy, mood)
	}
}
