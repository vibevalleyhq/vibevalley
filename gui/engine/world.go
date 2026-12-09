package engine

import (
	"fmt"
	"math"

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
	MaxPlots = 24
)

// World holds the complete 3D Low-Poly Jiangnan Cyber Server-Room courtyard simulation:
// 16x16 terrain, dynamic water-cooling canal, buildings, server-rack plots, A*-patrolling
// agents, decorations, rain particles, and floating status tags.
type World struct {
	Size          int
	TimeOfDay     TimeOfDay
	RainEnabled   bool
	SimTime       float32
	TotalHarvests uint32

	CamPreset CameraPreset
	CamPanX   float32
	CamPanY   float32
	CamZoom   float32

	SelectedPlot int // -1 if none selected

	Water       *render.WaterMesh
	Buildings   []Building
	Plots       []Plot
	Helpers     []Helper
	Decorations []Decoration
	Tags        []FloatingTag
	Rain        []RainDrop
}

// NewWorld initializes a fresh 16x16 courtyard with buildings, water canal, stone bridge,
// and 6 starter plots ready for live state sync.
func NewWorld() *World {
	w := &World{
		Size:         WorldSize,
		TimeOfDay:    TimeNoon,
		CamPreset:    CameraOverview,
		CamZoom:      1.0,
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
			{ID: "d_lantern_l", Asset: "lantern", X: 5.8, Z: 6.4, Scale: 1.0},
			{ID: "d_lantern_r", Asset: "lantern", X: 10.2, Z: 9.6, Scale: 1.0},
			{ID: "d_willow", Asset: "willow", X: 6.1, Z: 13.8, Scale: 1.05},
			{ID: "d_bamboo", Asset: "bamboo", X: 1.4, Z: 5.5, Scale: 1.0},
			{ID: "d_rockery", Asset: "rockery", X: 14.3, Z: 13.6, Scale: 1.0},
			{ID: "d_boat", Asset: "boat", X: 8.0, Z: 12.6, Scale: 0.95},
		},
	}
	w.Plots = defaultPlotSlots(6)
	w.initRain()
	return w
}

// NewDemoWorld creates a lively populated courtyard showcasing multi-language crops,
// patrolling agents crossing the arch bridge, and Jiangnan cyber-farm props.
func NewDemoWorld() *World {
	w := NewWorld()
	demoPlots := []struct {
		stage   PlotStage
		species CropSpecies
		title   string
	}{
		{StageGrowing, SpeciesGo, "#13 控制台接入 429 退避"},
		{StageFlowering, SpeciesPython, "#5 Refresh Token 防重放锁"},
		{StageSeeding, SpeciesRust, "#21 并发路由压测"},
		{StageWaiting, SpeciesJS, "#18 移动端手势验收"},
		{StageHarvested, SpeciesCPP, "#9 GPU 渲染管线重构"},
		{StageGrowing, SpeciesGo, "#24 低模引擎收敛"},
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
			ID: "h-1", Name: "青禾", Role: "Coder", X: 3.5, Z: 7.5,
			HomePlot: 0, State: HelperStateWorking, Speed: 1.75, HasHat: true,
			Colors: DefaultHelperSwatches[0],
		},
		{
			ID: "h-2", Name: "墨羽", Role: "Tester", X: 11.5, Z: 5.5,
			HomePlot: 1, State: HelperStateTesting, Speed: 1.65, HasHat: false,
			Colors: DefaultHelperSwatches[1],
		},
		{
			ID: "h-3", Name: "竹影", Role: "Reviewer", X: 5.5, Z: 10.5,
			HomePlot: 3, State: HelperStateResting, Speed: 1.55, HasHat: true,
			Colors: DefaultHelperSwatches[2],
		},
	}
	for i := range w.Helpers {
		w.assignHelperPath(&w.Helpers[i])
	}
	return w
}

// defaultPlotSlots returns neatly spaced plot coordinates across the left and right courtyard terraces.
func defaultPlotSlots(count int) []Plot {
	if count < 6 {
		count = 6
	}
	if count > MaxPlots {
		count = MaxPlots
	}
	// Curated grid anchors avoiding buildings, water canal [7..8], and bridge approaches.
	coords := [][2]float32{
		// Right bank prime plots (Z=5.8..13.8, X=10.8..14.4)
		{11.0, 6.0}, {13.6, 6.0},
		{11.0, 8.6}, {13.6, 8.6},
		{11.0, 11.2}, {13.6, 11.2},
		// Left bank terrace plots (Z=7.8..13.8, X=2.0..5.2)
		{2.2, 8.2}, {4.8, 8.2},
		{2.2, 10.8}, {4.8, 10.8},
		{2.2, 13.4}, {4.8, 13.4},
		// Extended capacity slots (up to 24)
		{11.0, 13.8}, {13.6, 13.8},
		{1.6, 5.8}, {4.2, 5.8},
		{10.4, 15.0}, {12.6, 15.0}, {14.8, 15.0},
		{1.6, 15.0}, {3.8, 15.0}, {5.6, 15.0},
		{14.8, 6.0}, {14.8, 8.6},
	}
	plots := make([]Plot, count)
	speciesCycle := []CropSpecies{SpeciesGo, SpeciesPython, SpeciesJS, SpeciesRust, SpeciesCPP}
	for i := 0; i < count; i++ {
		c := coords[i%len(coords)]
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

func (w *World) initRain() {
	w.Rain = make([]RainDrop, 38)
	for i := range w.Rain {
		fi := float32(i)
		w.Rain[i] = RainDrop{
			X:     float32(math.Mod(float64(fi*3.7+1.1), float64(WorldSize))),
			Y:     float32(math.Mod(float64(fi*1.9), 7.5)),
			Z:     float32(math.Mod(float64(fi*5.3+2.4), float64(WorldSize))),
			Speed: 5.5 + float32(i%4)*0.8,
		}
	}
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

// IsWalkable reports whether an agent can walk onto tile (tx, tz).
// Water canal is blocked EXCEPT on the Stone Arch Bridge rows [7, 9).
func (w *World) IsWalkable(tx, tz int) bool {
	if tx < 0 || tx >= w.Size || tz < 0 || tz >= w.Size {
		return false
	}
	if w.IsWater(tx, tz) {
		return false
	}
	// Avoid building interiors (Matou Study & Timber Workshop)
	if tx >= 1 && tx <= 4 && tz >= 1 && tz <= 3 {
		return false
	}
	if tx >= 11 && tx <= 14 && tz >= 1 && tz <= 3 {
		return false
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
	w.CamPanX, w.CamPanY, w.CamZoom = preset.PanAndZoom()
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

// Update advances water waves, koi, patrolling agents, floating tags, and rain by dt seconds.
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
	if w.RainEnabled {
		w.updateRain(dt)
	}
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

func (w *World) updateRain(dt float32) {
	for i := range w.Rain {
		d := &w.Rain[i]
		d.Y -= d.Speed * dt
		d.X -= 0.65 * dt
		if d.Y < 0 {
			d.Y = 7.2 + float32(i%3)*0.4
			d.X = float32(math.Mod(float64(d.X+float32(WorldSize)+2.1), float64(WorldSize)))
		}
	}
}

func (w *World) updateHelpers(dt float32) {
	for i := range w.Helpers {
		h := &w.Helpers[i]
		if len(h.Path) == 0 || h.PathIdx >= len(h.Path) {
			h.WaitTimer -= dt
			if h.WaitTimer <= 0 {
				w.assignHelperPath(h)
			} else {
				// Gentle idle bob
				h.Phase += dt * 2.4
			}
			continue
		}
		target := h.Path[h.PathIdx]
		tx := float32(target[0]) + 0.5
		tz := float32(target[1]) + 0.5
		dx := tx - h.X
		dz := tz - h.Z
		dist := float32(math.Sqrt(float64(dx*dx + dz*dz)))
		step := h.Speed * dt
		if dist <= step || dist < 0.05 {
			h.X = tx
			h.Z = tz
			h.PathIdx++
			if h.PathIdx >= len(h.Path) {
				h.WaitTimer = 2.2
			}
		} else {
			h.X += (dx / dist) * step
			h.Z += (dz / dist) * step
			h.Yaw = float32(math.Atan2(float64(dx), float64(dz)))
			h.Phase += dt * 9.0
		}
	}
}

func (w *World) assignHelperPath(h *Helper) {
	gx, gz := 8, 8 // Default bridge overlook
	switch h.State {
	case HelperStateTesting:
		gx, gz = 12, 4 // Timber Workshop front
	case HelperStateReading:
		gx, gz = 3, 4 // Matou Study doorway
	case HelperStateResting:
		gx, gz = 6, 8 // Stone Arch Bridge bench
	default:
		if h.HomePlot >= 0 && h.HomePlot < len(w.Plots) {
			p := w.Plots[h.HomePlot]
			gx = int(math.Floor(float64(p.X)))
			gz = int(math.Floor(float64(p.Z))) + 1
			if gz >= w.Size {
				gz = w.Size - 1
			}
		}
	}
	// If already at goal, alternate between plot and Study/Workshop so courtyard stays alive.
	sx := int(math.Floor(float64(h.X)))
	sz := int(math.Floor(float64(h.Z)))
	if sx == gx && sz == gz {
		if h.HomePlot >= 0 && h.HomePlot < len(w.Plots) && h.State != HelperStateWorking {
			p := w.Plots[h.HomePlot]
			gx, gz = int(math.Floor(float64(p.X))), int(math.Floor(float64(p.Z)))
		} else {
			gx, gz = 3, 4
		}
	}
	h.Path = FindPath(w.Size, w.IsWalkable, sx, sz, gx, gz)
	h.PathIdx = 0
}

// ApplySync projects live VibeValley server slice state onto the 3D courtyard.
func (w *World) ApplySync(sync *SnapshotSync) {
	if sync == nil {
		return
	}
	if sync.TimeOfDay != nil {
		w.SetTimeOfDay(*sync.TimeOfDay)
	}
	if len(sync.Plots) > 0 {
		need := len(sync.Plots)
		if need > len(w.Plots) {
			w.Plots = defaultPlotSlots(need)
		}
		for _, ps := range sync.Plots {
			if ps.Index < 0 || ps.Index >= len(w.Plots) {
				continue
			}
			p := &w.Plots[ps.Index]
			p.IssueID = ps.IssueID
			p.Stage = ps.Stage
			if ps.Species != "" {
				p.Species = ps.Species
			}
			p.Title = ps.Title
		}
	}
	if len(sync.Helpers) > 0 {
		existing := make(map[string]Helper, len(w.Helpers))
		for _, h := range w.Helpers {
			existing[h.ID] = h
		}
		next := make([]Helper, 0, len(sync.Helpers))
		for i, hs := range sync.Helpers {
			h, ok := existing[hs.ID]
			if !ok {
				h = Helper{
					ID:     hs.ID,
					X:      4.5 + float32(i%3)*0.8,
					Z:      7.5,
					Speed:  1.65,
					HasHat: i%2 == 0,
					Colors: DefaultHelperSwatches[i%len(DefaultHelperSwatches)],
				}
			}
			h.Name = hs.Name
			h.Role = hs.Role
			h.HomePlot = hs.HomePlot
			h.State = helperStateForAction(hs.Action)
			w.assignHelperPath(&h)
			next = append(next, h)
		}
		w.Helpers = next
	}
	if len(sync.Decorations) > 0 {
		for _, ds := range sync.Decorations {
			updated := false
			for i := range w.Decorations {
				if w.Decorations[i].ID == ds.ID {
					w.Decorations[i].Asset = ds.Asset
					updated = true
					break
				}
			}
			if !updated {
				sc := ds.Scale
				if sc <= 0 {
					sc = 1.0
				}
				w.Decorations = append(w.Decorations, Decoration{
					ID:    ds.ID,
					Asset: ds.Asset,
					X:     math3d.Clamp(ds.X, 1, float32(w.Size-2)),
					Z:     math3d.Clamp(ds.Z, 1, float32(w.Size-2)),
					Yaw:   ds.Yaw,
					Scale: sc,
				})
			}
		}
	}
}

func helperStateForAction(action string) HelperState {
	switch action {
	case "run_command", "mcp":
		return HelperStateTesting
	case "read_file", "search":
		return HelperStateReading
	case "wait", "blocked":
		return HelperStateResting
	default:
		return HelperStateWorking
	}
}

// InteractPlot advances or tends plot `index`, mirroring courtyard gardening gameplay.
func (w *World) InteractPlot(index int) (*InteractionOutcome, error) {
	if index < 0 || index >= len(w.Plots) {
		return nil, fmt.Errorf("plot index %d out of range", index)
	}
	p := &w.Plots[index]
	w.SelectedPlot = index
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
	w.ShowFloatingTag(p.X, 1.35, p.Z, summary)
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
				msg := fmt.Sprintf("%s · %s", h.Name, h.State)
				w.ShowFloatingTag(h.X, 1.4, h.Z, msg)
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
			Center:  math3d.V3(p.X, 0.22, p.Z),
			HalfExt: math3d.V3(0.92, 0.45, 0.92),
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
			Center:  math3d.V3(h.X, 0.0, h.Z),
			HalfExt: math3d.V3(0.42, 0.65, 0.42),
		})
	}
	return targets
}
