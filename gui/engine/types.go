package engine

import "vibevalley.dev/vibevalley/gui/engine/math3d"

// String returns the canonical lowercase name.
func (t TimeOfDay) String() string {
	if t == "" {
		return string(TimeNoon)
	}
	return string(t)
}

// Frame the subject in world coordinates so picking and framing stay
// aligned as the viewport changes size.
func (c CameraPreset) framing() (math3d.Vec3, float32) {
	switch c {
	case CameraVillage:
		return math3d.V3(4.35, .75, 7.8), 2.05
	case CameraTown:
		return math3d.V3(11.1, .86, 7.2), 2.25
	case CameraTea:
		return math3d.V3(-2.3, .7, 9.8), 1.8
	case CameraHarbor:
		return math3d.V3(10.5, 1, -2.2), 1.8
	default:
		return math3d.V3(8, 0, 8), 1.08
	}
}

func (d Decoration) isLantern() bool {
	return d.Asset == "lantern" || d.Asset == "lantern-stone" || d.Asset == "p_lantern"
}

// DefaultHelperSwatches provides curated outfit palettes cycled deterministically across agents.
var defaultHelperSwatches = []HelperColors{
	{Coat: math3d.HexRGB(0x2C4278), Accent: math3d.HexRGB(0xF2C258), Hair: math3d.HexRGB(0x1E1A24)},
	{Coat: math3d.HexRGB(0xB25138), Accent: math3d.HexRGB(0xF4D078), Hair: math3d.HexRGB(0x261C1E)},
	{Coat: math3d.HexRGB(0x25686D), Accent: math3d.HexRGB(0xDFAE4C), Hair: math3d.HexRGB(0x1C2028)},
	{Coat: math3d.HexRGB(0xC29332), Accent: math3d.HexRGB(0x52341A), Hair: math3d.HexRGB(0x231A18)},
}

// Ground distance covered between two consecutive plants of the same foot.
const helperStrideLength = .95

func (h *Helper) carryingParcel() bool {
	return h.State == HelperStateWorking && h.PathIdx < len(h.Path)
}
