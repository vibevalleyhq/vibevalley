// Package render implements a pure-Go 3D Low-Poly painter's-algorithm renderer,
// Flat Shading mood lighting, and animated water canal over mygo/ui.Painter.
package render

import "vibevalley.dev/vibevalley/gui/engine/math3d"

// Mood defines the atmospheric lighting and sky backdrop for one time of day.
type Mood struct {
	Name        string
	SkyTop      math3d.ColorRGB
	SkyBottom   math3d.ColorRGB
	SunDir      math3d.Vec3     // Normalized vector pointing toward the sun/moon
	SunColor    math3d.ColorRGB // Key directional light tint
	SunStrength float32
	SkyAmbient  math3d.ColorRGB // Hemisphere sky bounce (+Y)
	GroundAmb   math3d.ColorRGB // Hemisphere ground bounce (-Y)
	WaterDeep   math3d.ColorRGB
	WaterCrest  math3d.ColorRGB
	Haze        float32 // Atmospheric scattering over the outer riverbanks
	NightGlow   float32 // Boost factor for lantern/screen emissive faces [0..1]
}

// PointLight illuminates nearby Low-Poly faces (e.g. stone lanterns, server LEDs).
type PointLight struct {
	Pos      math3d.Vec3
	Color    math3d.ColorRGB
	Radius   float32
	Strength float32
}

// MoodFor returns the curated Jiangnan paper-palette lighting for "dawn", "noon", "dusk", or "night".
func MoodFor(name string) Mood {
	switch name {
	case "dawn":
		return Mood{
			Name:        "dawn",
			SkyTop:      math3d.HexRGB(0xD8E2E8),
			SkyBottom:   math3d.HexRGB(0xF5E3CE),
			SunDir:      math3d.V3(0.65, 0.55, 0.35).Normalize(),
			SunColor:    math3d.HexRGB(0xFFDEB4),
			SunStrength: 0.72,
			SkyAmbient:  math3d.HexRGB(0x9BAEC4),
			GroundAmb:   math3d.HexRGB(0x887C72),
			WaterDeep:   math3d.HexRGB(0x5B93A3),
			WaterCrest:  math3d.HexRGB(0x8CC0CC),
			NightGlow:   0.45,
		}
	case "dusk":
		return Mood{
			Name:        "dusk",
			SkyTop:      math3d.HexRGB(0x6B7999),
			SkyBottom:   math3d.HexRGB(0xFFBD87),
			SunDir:      math3d.V3(0.19, 0.51, 0.84).Normalize(),
			SunColor:    math3d.HexRGB(0xFFB378),
			SunStrength: 0.76,
			SkyAmbient:  math3d.HexRGB(0x7B7D9A),
			GroundAmb:   math3d.HexRGB(0x6D5A54),
			WaterDeep:   math3d.HexRGB(0x47778C),
			WaterCrest:  math3d.HexRGB(0x8CA0A8),
			NightGlow:   0.78,
		}
	case "night":
		return Mood{
			Name:        "night",
			SkyTop:      math3d.HexRGB(0x111B32),
			SkyBottom:   math3d.HexRGB(0x36496B),
			SunDir:      math3d.V3(0.40, 0.78, 0.48).Normalize(),
			SunColor:    math3d.HexRGB(0x80A1FF),
			SunStrength: 0.52,
			SkyAmbient:  math3d.HexRGB(0x6379A6),
			GroundAmb:   math3d.HexRGB(0x464366),
			WaterDeep:   math3d.HexRGB(0x184162),
			WaterCrest:  math3d.HexRGB(0x398294),
			NightGlow:   1.00,
		}
	default: // noon (warm paper daylight)
		return Mood{
			Name:        "noon",
			SkyTop:      math3d.HexRGB(0xBDDFE3),
			SkyBottom:   math3d.HexRGB(0xFAEFDC),
			SunDir:      math3d.V3(0.69, 0.95, -0.30).Normalize(),
			SunColor:    math3d.HexRGB(0xFFF1CC),
			SunStrength: 0.74,
			SkyAmbient:  math3d.HexRGB(0xACC3DC),
			GroundAmb:   math3d.HexRGB(0xA59C96),
			WaterDeep:   math3d.HexRGB(0x075769),
			WaterCrest:  math3d.HexRGB(0x24C6AB),
			NightGlow:   0.18,
		}
	}
}

// ShadeFlat computes Flat Shading (hemisphere ambient + Lambert directional + point lights + emissive)
// for a Low-Poly face at worldPos with outward unit normal.
func ShadeFlat(albedo math3d.ColorRGB, normal, worldPos math3d.Vec3, emissive float32, mood Mood, lights []PointLight) math3d.ColorRGB {
	// Hemisphere ambient based on normal.Y in [-1, 1] -> [0, 1]
	hemiT := math3d.Clamp01(normal.Y*0.5 + 0.5)
	// Ground contact receives less sky bounce than the eaves. Keep
	// emissive windows and the direct sun outside that attenuation.
	occlusion := (1 - math3d.Clamp01(worldPos.Y*1.6)) * (1 - math3d.Clamp01(normal.Y))
	ambient := mood.GroundAmb.Mix(mood.SkyAmbient, hemiT).Mul(.72 - .21*occlusion)

	// Directional Lambert diffuse
	ndotl := normal.Dot(mood.SunDir)
	if ndotl < 0 {
		ndotl = 0
	}
	diffuse := mood.SunColor.Mul(ndotl * mood.SunStrength)

	// Subtle Low-Poly side-plane contrast boost (distinguishes +X vs +Z vertical faces cleanly)
	planeBias := float32(1.0)
	if normal.Y < 0.35 && normal.Y > -0.35 {
		if normal.X > normal.Z {
			planeBias = 1.04
		} else {
			planeBias = 0.90
		}
	}

	lightAcc := ambient.Add(diffuse).Mul(planeBias)

	// Point lights (stone lanterns, server LEDs)
	if mood.NightGlow > 0.05 {
		for i := range lights {
			pl := lights[i]
			if pl.Radius <= 0 || pl.Strength <= 0 {
				continue
			}
			d := pl.Pos.Sub(worldPos)
			distSq := d.LenSq()
			rSq := pl.Radius * pl.Radius
			if distSq >= rSq {
				continue
			}
			att := 1.0 - (distSq / rSq)
			att = att * att * pl.Strength * mood.NightGlow
			lightAcc = lightAcc.Add(pl.Color.Mul(att))
		}
	}

	lit := albedo.MulColor(lightAcc)
	if emissive > 0 {
		boost := emissive * (0.55 + 0.65*mood.NightGlow)
		lit = lit.Mix(albedo.Mul(1.15), math3d.Clamp01(boost))
	}
	if mood.Haze > 0 {
		// Fog collects along the waterline. Use world coordinates so
		// changing camera presets does not shift the depth bands.
		low := 1 - math3d.Clamp01(worldPos.Y*.43)
		air := mood.SkyTop.Mix(mood.SkyBottom, .34).Mix(mood.WaterCrest, .19)
		lit = lit.Mix(air, mood.Haze*(.57+.43*low))
	}
	return math3d.ColorRGB{
		R: math3d.Clamp01(lit.R),
		G: math3d.Clamp01(lit.G),
		B: math3d.Clamp01(lit.B),
	}
}
