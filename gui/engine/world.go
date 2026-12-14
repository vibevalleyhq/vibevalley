package engine

import (
	"fmt"
	"slices"

	"vibevalley.dev/vibevalley/gui/engine/input"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/engine/render"
)

const (
	// WorldSize is the 16x16 isometric grid dimension of the Jiangnan cyber-farm courtyard.
	WorldSize = 16
	// CanalMinX and CanalMaxX define the central water-cooling canal columns [7, 9).
	CanalMinX = 7
	CanalMaxX = 9
	// BridgeMinZ and BridgeMaxZ define the Stone Arch Bridge rows [7, 9).
	BridgeMinZ = 7
	BridgeMaxZ = 9
	// MaxPlots caps the dynamic courtyard beds.
	MaxPlots     = 24
	plotHalfSize = .92
)

// World holds the complete 3D Low-Poly Jiangnan Cyber Server-Room courtyard simulation:
// 16x16 terrain, dynamic water-cooling canal, buildings, server-rack plots, A*-patrolling
// agents, decorations, and floating status tags.
type World struct {
	Size          int
	TimeOfDay     TimeOfDay
	RainEnabled   bool
	SimTime       float32
	TotalHarvests uint32

	CamPreset CameraPreset

	SelectedPlot int // -1 if none selected
	demo         bool

	Water       *render.WaterMesh
	Buildings   []Building
	Plots       []Plot
	Helpers     []Helper
	Decorations []Decoration
	Tags        []FloatingTag
}

// NewWorld initializes a fresh 16x16 courtyard with buildings, water canal, stone bridge,
// and 6 starter plots ready for live state sync.
func NewWorld() *World {
	w := &World{
		Size:         WorldSize,
		TimeOfDay:    TimeNoon,
		CamPreset:    CameraOverview,
		SelectedPlot: -1,
		Water:        render.NewWaterMesh(CanalMinX, CanalMaxX, 0, WorldSize),
		Buildings: []Building{
			{
				ID: "b_study", Kind: "study", Label: "马头墙书屋 · 机房", Opens: "study",
				X: 3.1, Z: 2.6, HalfX: 1.85, HalfY: 1.4, HalfZ: 1.45,
			},
			{
				ID: "b_workshop", Kind: "workshop", Label: "木构工坊 · 电台", Opens: "workshop",
				X: 12.6, Z: 2.5, HalfX: 1.7, HalfY: 1.35, HalfZ: 1.35,
			},
			{
				ID: "b_bridge", Kind: "bridge", Label: "石拱桥 · 水冷渠", Opens: "canal",
				X: 8.0, Z: 8.0, HalfX: 1.75, HalfY: 0.65, HalfZ: 0.98,
			},
		},
		Decorations: []Decoration{
			{ID: "d_lantern_l", Asset: "lantern", X: 5.93, Z: 5.81, Scale: 1.0},
			{ID: "d_lantern_r", Asset: "lantern", X: 9.37, Z: 10.53, Scale: 1.0},
			{ID: "d_gate", Asset: "lantern", X: 1.06, Z: 6.58, Scale: .79},
			{ID: "d_pier", Asset: "lantern", X: 6.46, Z: 12.01, Scale: .87},
			{ID: "d_bench", Asset: "bench", X: 2.15, Z: 12.95, Scale: 1},
			{ID: "d_willow", Asset: "willow", X: 4.6, Z: 14, Scale: 1.05},
			{ID: "d_bamboo", Asset: "bamboo", X: 1.05, Z: 4.9, Scale: 1.0},
			{ID: "d_rockery", Asset: "rockery", X: .68, Z: 12.3, Scale: 1.0},
			{ID: "d_boat", Asset: "boat", X: 8.0, Z: 12.6, Scale: 0.95},
		},
	}
	w.Plots = defaultPlotSlots(6)
	return w
}

// NewDemoWorld creates a lively populated courtyard showcasing multi-language crops,
// patrolling agents crossing the arch bridge, and Jiangnan cyber-farm props.
func NewDemoWorld() *World {
	w := NewWorld()
	w.demo = true
	demoPlots := []struct {
		stage   PlotStage
		species CropSpecies
		title   string
	}{
		{StageFlowering, SpeciesGo, "#13 控制台接入 429 退避"},
		{StageFlowering, SpeciesPython, "#5 Refresh Token 防重放锁"},
		{StageFlowering, SpeciesRust, "#21 并发路由压测"},
		{StageWaiting, SpeciesJS, "#18 移动端手势验收"},
		{StageGrowing, SpeciesCPP, "#9 GPU 渲染管线重构"},
		{StageFlowering, SpeciesJS, "#24 低模引擎收敛"},
	}
	for i := range w.Plots {
		if i < len(demoPlots) {
			w.Plots[i].IssueID = fmt.Sprintf("iss-%d", i+1)
			w.Plots[i].Stage = demoPlots[i].stage
			w.Plots[i].Species = demoPlots[i].species
			w.Plots[i].Title = demoPlots[i].title
		}
	}
	w.Helpers = []Helper{
		{
			ID: "h-1", Name: "青禾", X: 7.8, Z: 8.39, Yaw: 1.3,
			HomePlot: 0, State: HelperStateWorking, Speed: 1.75, HasHat: true,
			Colors: DefaultHelperSwatches[0],
		},
		{
			ID: "h-2", Name: "墨羽", X: 14.1, Z: 4.6, Yaw: .3,
			HomePlot: 1, State: HelperStateTesting, Speed: 1.65, HasHat: false,
			Colors: DefaultHelperSwatches[1],
		},
		{
			ID: "h-3", Name: "竹影", X: 3.5, Z: 6.5, Yaw: .55,
			HomePlot: 3, State: HelperStateResting, Speed: 1.55, HasHat: true,
			Colors: DefaultHelperSwatches[2],
		},
	}
	for i := range w.Helpers {
		w.assignHelperPath(&w.Helpers[i])
	}
	return w
}

// The two service aisles between the paired beds leave space for boots.
// Keep the copper main and the route centers on the same rack layout.
const (
	eastRackX   = 11.12
	middleRackX = 13.1
	eastRow2    = 8.22
	eastRow3    = 10.5
)

// defaultPlotSlots returns neatly spaced plot coordinates across the left and right courtyard terraces.
func defaultPlotSlots(count int) []Plot {
	if count < 6 {
		count = 6
	}
	if count > MaxPlots {
		count = MaxPlots
	}
	// Leave the two banks' service aisles and the bridge approaches clear.
	coords := [MaxPlots][2]float32{
		{eastRackX, 6}, {middleRackX, 6}, {eastRackX, eastRow2}, {middleRackX, eastRow2}, {eastRackX, eastRow3}, {middleRackX, eastRow3},
		{eastRackX, 12.35}, {middleRackX, 12.35}, {eastRackX, 14.63}, {middleRackX, 14.63},
		{2.1, 9.55}, {4.82, 9.55}, {2.1, 11.65}, {4.82, 11.65},
		{2.1, 14.35}, {2.15, 5.27}, {4.82, 5.27},
		{15, 6}, {15, eastRow2}, {15, eastRow3}, {15, 12.35}, {15, 14.63},
		{2.1, 7.65}, {4.82, 7.65},
	}
	plots := make([]Plot, count)
	speciesCycle := []CropSpecies{SpeciesGo, SpeciesPython, SpeciesJS, SpeciesRust, SpeciesCPP}
	for i := 0; i < count; i++ {
		c := coords[i]
		plots[i] = Plot{
			Index:   i,
			X:       c[0],
			Z:       c[1],
			Stage:   StageEmpty,
			Species: speciesCycle[i%len(speciesCycle)],
		}
	}
	return plots
}

// IsWater reports whether grid tile (tx, tz) is open water (excluding the Stone Arch Bridge deck).
func (w *World) IsWater(tx, tz int) bool {
	if !w.Water.ContainsTile(tx, tz) {
		return false
	}
	if tz >= BridgeMinZ && tz < BridgeMaxZ {
		return false // Bridge spans rows 7..8
	}
	return true
}

// These are part of the scenery. A new bed or a placed decoration takes
// precedence over the entire prop, including the handles of the cart.
type clearing struct {
	x, z                   float32
	left, right, halfDepth float32
}

var (
	wellSite = clearing{2.29, 10.17, .88, 1.06, .84}
	cartSite = clearing{13.12, 13.92, .86, 1.49, .74}
)

func (c clearing) overlaps(x, z, radius float32) bool {
	return x+radius > c.x-c.left && x-radius < c.x+c.right &&
		z+radius > c.z-c.halfDepth && z-radius < c.z+c.halfDepth
}

func (c clearing) vacant(w *World) bool {
	for _, p := range w.Plots {
		if c.overlaps(p.X, p.Z, plotHalfSize) {
			return false
		}
	}
	for _, d := range w.Decorations {
		if c.overlaps(d.X, d.Z, .72*d.Scale) {
			return false
		}
	}
	return true
}

// SetTimeOfDay switches atmospheric mood lighting.
func (w *World) SetTimeOfDay(tod TimeOfDay) {
	if tod == "" {
		tod = TimeNoon
	}
	w.TimeOfDay = tod
}

// CycleTimeOfDay advances Noon -> Dusk -> Night -> Dawn -> Noon.
func (w *World) CycleTimeOfDay() TimeOfDay {
	switch w.TimeOfDay {
	case TimeNoon:
		w.TimeOfDay = TimeDusk
	case TimeDusk:
		w.TimeOfDay = TimeNight
	case TimeNight:
		w.TimeOfDay = TimeDawn
	default:
		w.TimeOfDay = TimeNoon
	}
	return w.TimeOfDay
}

// ToggleRain toggles Jiangnan rain streaks.
func (w *World) ToggleRain() bool {
	w.RainEnabled = !w.RainEnabled
	return w.RainEnabled
}

// SetCameraPreset applies a named camera framing preset.
func (w *World) SetCameraPreset(preset CameraPreset) {
	w.CamPreset = preset
}

// ResetCamera restores default overview camera framing.
func (w *World) ResetCamera() {
	w.SetCameraPreset(CameraOverview)
}

// ShowFloatingTag adds a transient world-space floating callout tag.
func (w *World) ShowFloatingTag(wx, wy, wz float32, text string) {
	w.Tags = append(w.Tags, FloatingTag{
		X:      wx,
		Y:      wy,
		Z:      wz,
		Text:   text,
		Age:    0,
		MaxAge: 2.8,
	})
	if len(w.Tags) > 6 {
		w.Tags = w.Tags[len(w.Tags)-6:]
	}
}

// Update advances water waves, koi, patrolling agents, and floating tags by dt seconds.
func (w *World) Update(dt float32) {
	if dt <= 0 {
		return
	}
	if dt > 0.1 {
		dt = 0.1
	}
	w.SimTime += dt
	w.Water.Update(dt)
	w.updateHelpers(dt)
	w.updateTags(dt)

}

func (w *World) updateTags(dt float32) {
	alive := w.Tags[:0]
	for _, tag := range w.Tags {
		tag.Age += dt
		tag.Y += dt * 0.28
		if tag.Age < tag.MaxAge {
			alive = append(alive, tag)
		}
	}
	w.Tags = alive
}

// ApplySync projects live VibeValley server slice state onto the 3D courtyard.
func (w *World) ApplySync(sync *SnapshotSync) {
	if sync == nil {
		return
	}
	if sync.TimeOfDay != nil {
		w.SetTimeOfDay(*sync.TimeOfDay)
	}
	layoutChanged := false
	if sync.Plots != nil {
		w.demo = false
		plots := defaultPlotSlots(len(sync.Plots))
		layoutChanged = len(plots) != len(w.Plots)
		for _, ps := range sync.Plots {
			if ps.Index < 0 || ps.Index >= len(plots) {
				continue
			}
			p := &plots[ps.Index]
			if ps.Index < len(w.Plots) && ps.IssueID != "" && w.Plots[ps.Index].IssueID == ps.IssueID && w.Plots[ps.Index].Stage != ps.Stage {
				// Only an observed change on the same issue gets a burst.
				w.ShowFloatingTag(p.X, 1.4, p.Z, "")
				w.Tags[len(w.Tags)-1].stage = ps.Stage
			}
			p.IssueID = ps.IssueID
			p.Stage = ps.Stage
			if ps.Species != "" {
				p.Species = ps.Species
			}
			p.Title = ps.Title
		}
		if i := w.SelectedPlot; i >= len(plots) || i >= 0 && (i >= len(w.Plots) || plots[i].IssueID != w.Plots[i].IssueID) {
			w.SelectedPlot = -1
		}
		w.Plots = plots
	}
	// Purchased props are a full snapshot, separate from the built-in scenery.
	if sync.Decorations != nil {
		kept := slices.DeleteFunc(w.Decorations, func(d Decoration) bool {
			return d.purchased && !slices.ContainsFunc(sync.Decorations, func(item DecorationSync) bool { return item.ID == d.ID })
		})
		layoutChanged = layoutChanged || len(kept) != len(w.Decorations)
		w.Decorations = kept
	}
	for _, ds := range sync.Decorations {
		scale := ds.Scale
		if scale <= 0 {
			scale = 1
		}
		d := Decoration{
			ID: ds.ID, Asset: ds.Asset, Yaw: ds.Yaw, Scale: scale, purchased: true,
			X: math3d.Clamp(ds.X, 1, float32(w.Size-2)),
			Z: math3d.Clamp(ds.Z, 1, float32(w.Size-2)),
		}
		i := slices.IndexFunc(w.Decorations, func(old Decoration) bool { return old.purchased && old.ID == d.ID })
		if i < 0 {
			w.Decorations = append(w.Decorations, d)
			layoutChanged = true
		} else if w.Decorations[i] != d {
			w.Decorations[i] = d
			layoutChanged = true
		}
	}
	w.syncHelpers(sync.Helpers, layoutChanged)
}

func (h *Helper) label() string {
	if h.Activity != "" {
		return h.Name + " · " + h.Activity
	}
	return h.Name
}

// InteractPlot selects a read-only issue. Local tending is confined to the demo.
func (w *World) InteractPlot(index int) (*InteractionOutcome, error) {
	if index < 0 || index >= len(w.Plots) {
		return nil, fmt.Errorf("plot index %d out of range", index)
	}
	p := &w.Plots[index]
	if !w.demo && p.IssueID == "" {
		w.SelectedPlot = -1
		return &InteractionOutcome{Kind: InteractNone}, nil
	}
	w.SelectedPlot = index
	if !w.demo {
		return &InteractionOutcome{Kind: InteractPlot, Index: index, ID: p.IssueID, Label: p.Title, Summary: p.Title, PrevStage: p.Stage, NextStage: p.Stage}, nil
	}
	prev := p.Stage
	var delta uint32
	switch p.Stage {
	case StageFlowering:
		p.Stage = StageHarvested
		p.HarvestCount++
		w.TotalHarvests++
		delta = 1
	case StageEmpty, StageHarvested:
		p.Stage = StageSeeding
	case StageSeeding:
		p.Stage = StageGrowing
	case StageGrowing:
		p.Stage = StageFlowering
	case StageWaiting, StageWeedy, StageBroken:
		p.Stage = StageGrowing
	}
	summary := fmt.Sprintf("地块 #%d: %s → %s", index+1, prev, p.Stage)
	if p.Title != "" {
		summary = fmt.Sprintf("%s [%s]", p.Title, p.Stage)
	}
	w.ShowFloatingTag(p.X, 1.55, p.Z, summary)
	if prev != p.Stage {
		w.Tags[len(w.Tags)-1].stage = p.Stage
	}
	return &InteractionOutcome{
		Kind:         InteractPlot,
		Index:        index,
		ID:           p.IssueID,
		Label:        p.Title,
		Summary:      summary,
		PrevStage:    prev,
		NextStage:    p.Stage,
		HarvestDelta: delta,
		HarvestCount: p.HarvestCount,
	}, nil
}

// HandlePick resolves an input.PickResult into courtyard side effects (water ripples + koi
// dispersal + temp tag, plot selection/tending, building inspection, helper greeting).
func (w *World) HandlePick(hit input.PickResult) InteractionOutcome {
	switch hit.Kind {
	case input.TargetWater:
		w.Water.AddRipple(hit.WorldX, hit.WorldZ)
		w.Water.DisperseKoi(hit.WorldX, hit.WorldZ)
		tag := fmt.Sprintf("水冷回路正常 • %.1f°C", w.Water.TempC)
		w.ShowFloatingTag(hit.WorldX, 0.55, hit.WorldZ, tag)
		return InteractionOutcome{
			Kind:    InteractWater,
			ID:      hit.ID,
			Label:   hit.Label,
			Summary: tag,
		}

	case input.TargetPlot:
		out, err := w.InteractPlot(hit.Index)
		if err != nil || out == nil {
			return InteractionOutcome{Kind: InteractNone}
		}
		return *out

	case input.TargetBuilding:
		opens := ""
		for _, b := range w.Buildings {
			if b.ID == hit.ID {
				opens = b.Opens
				w.ShowFloatingTag(b.X, 2.4, b.Z, b.Label)
				break
			}
		}
		return InteractionOutcome{
			Kind:    InteractBuilding,
			ID:      hit.ID,
			Label:   hit.Label,
			Opens:   opens,
			Summary: hit.Label,
		}

	case input.TargetHelper:
		for _, h := range w.Helpers {
			if h.ID == hit.ID {
				msg := h.label()
				w.ShowFloatingTag(h.X, 1.44, h.Z, msg)
				w.Tags[len(w.Tags)-1].helperID = h.ID
				return InteractionOutcome{
					Kind:    InteractHelper,
					ID:      h.ID,
					Label:   h.Name,
					Summary: msg,
				}
			}
		}
	}
	return InteractionOutcome{Kind: InteractNone}
}

// PickTargets builds the pickable target slice for the current courtyard frame.
func (w *World) PickTargets() []input.PickTarget {
	targets := make([]input.PickTarget, 0, len(w.Plots)+len(w.Buildings)+len(w.Helpers))
	for i := range w.Plots {
		p := w.Plots[i]
		targets = append(targets, input.PickTarget{
			Kind:    input.TargetPlot,
			Index:   p.Index,
			ID:      p.IssueID,
			Label:   p.Title,
			Center:  math3d.V3(p.X, 0.36, p.Z),
			HalfExt: math3d.V3(plotHalfSize, 0.45, plotHalfSize),
		})
	}
	for i := range w.Buildings {
		b := w.Buildings[i]
		targets = append(targets, input.PickTarget{
			Kind:    input.TargetBuilding,
			Index:   i,
			ID:      b.ID,
			Label:   b.Label,
			Center:  math3d.V3(b.X, 0.2, b.Z),
			HalfExt: math3d.V3(b.HalfX, b.HalfY, b.HalfZ),
		})
	}
	for i := range w.Helpers {
		h := w.Helpers[i]
		targets = append(targets, input.PickTarget{
			Kind:    input.TargetHelper,
			Index:   i,
			ID:      h.ID,
			Label:   h.Name,
			Center:  math3d.V3(h.X, bridgeHeight(h.X, h.Z), h.Z),
			HalfExt: math3d.V3(0.42, 0.65, 0.42),
		})
	}
	return targets
}
