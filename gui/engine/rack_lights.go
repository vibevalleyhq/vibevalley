package engine

import (
	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/engine/render"
)

// The three status lamps sit in the existing recesses on the front of
// each rack. Only an attached, active helper drives the moving light.
func (s *Surface) submitRackLights(w *World, ox, oy float32, mood render.Mood) {
	var busy [maxPlots]bool
	for i := range w.Helpers {
		h := &w.Helpers[i]
		if h.HomePlot >= 0 && h.HomePlot < len(busy) && h.State != HelperStateResting && h.State != HelperStateIdle {
			busy[h.HomePlot] = true
		}
	}
	for i := range w.Plots {
		bed := &w.Plots[i]
		if bed.IssueID == "" || bed.Stage == StageEmpty || bed.Stage == StageLocked {
			continue
		}
		color := math3d.HexRGB(0x64EBC8)
		switch bed.Stage {
		case StageBroken, StageWeedy:
			color = math3d.HexRGB(0xFF645C)
		case StageWaiting, StageFlowering:
			color = math3d.HexRGB(0xFFBF47)
		case StageGrowing:
			color = math3d.HexRGB(0x3CDFFF)
		}
		for j := range 3 {
			tint, glow := color, float32(.6)
			if i < len(busy) && busy[i] {
				phase := (int(w.SimTime*5) + i + 3 - j) % 3
				tint = color.Mul([...]float32{1, .58, .22}[phase])
				glow = [...]float32{1, .5, .18}[phase]
			}
			x, z := bed.X+.914, bed.Z-.48+.16*float32(j-1)
			v := math3d.V3
			s.Renderer.SubmitQuad(v(x, .153, z-.057), v(x, .153, z+.057), v(x, .251, z+.057), v(x, .251, z-.057), tint, 1, glow, render.LayerScene, s.Camera, ox, oy, mood)
		}
	}
}
