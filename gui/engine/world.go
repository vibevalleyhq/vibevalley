package engine

import (
	"fmt"
	"math"
	"slices"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/engine/input"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/engine/mesh"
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

// TimeOfDay represents the four atmospheric moods of the Jiangnan cyber-farm courtyard.
type TimeOfDay string

const (
	TimeDawn  TimeOfDay = "dawn"
	TimeNoon  TimeOfDay = "noon"
	TimeDusk  TimeOfDay = "dusk"
	TimeNight TimeOfDay = "night"
)

// String returns the canonical lowercase name.
func (t TimeOfDay) String() string {
	if t == "" {
		return string(TimeNoon)
	}
	return string(t)
}

// CameraPreset selects a named courtyard camera framing preset.
type CameraPreset string

const (
	CameraOverview CameraPreset = "overview"
	CameraVillage  CameraPreset = "village"
	CameraTown     CameraPreset = "town"
	CameraTea      CameraPreset = "tea"
	CameraHarbor   CameraPreset = "harbor"
)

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

// PlotStage describes the lifecycle stage of a cyber-farm plot bed.
type PlotStage string

const (
	StageEmpty     PlotStage = "empty"
	StageSeeding   PlotStage = "seeding"
	StageSprout    PlotStage = "sprout"
	StageGrowing   PlotStage = "growing"
	StageFlowering PlotStage = "flowering"
	StageWaiting   PlotStage = "waiting"
	StageWeedy     PlotStage = "weedy"
	StageBroken    PlotStage = "broken"
	StageHarvested PlotStage = "harvested"
	StageLocked    PlotStage = "locked"
)

// CropSpecies selects the language-themed Low-Poly crop model on a plot.
type CropSpecies string

const (
	SpeciesGo     CropSpecies = "go"
	SpeciesPython CropSpecies = "python"
	SpeciesJS     CropSpecies = "js"
	SpeciesRust   CropSpecies = "rust"
	SpeciesCPP    CropSpecies = "cpp"
)

// Plot represents one raised server-rack farm plot in the 16x16 courtyard.
type Plot struct {
	Index        int
	IssueID      string
	X, Z         float32
	Stage        PlotStage
	Species      CropSpecies
	Title        string
	HarvestCount uint32
}

// Building represents a permanent Jiangnan landmark in the courtyard.
type Building struct {
	ID    string
	Kind  string // "study", "workshop", "bridge"
	Label string
	Opens string
	X, Z  float32
	HalfX float32
	HalfY float32
	HalfZ float32
}

// Decoration represents a placed Low-Poly yard prop.
type Decoration struct {
	purchased bool
	ID        string
	Asset     string
	X, Z      float32
	Yaw       float32
	Scale     float32
}

func (d Decoration) isLantern() bool {
	return d.Asset == "lantern" || d.Asset == "lantern-stone" || d.Asset == "p_lantern"
}

// HelperColors defines a teammate's Low-Poly outfit palette.
type HelperColors struct {
	Coat   math3d.ColorRGB
	Accent math3d.ColorRGB
	Hair   math3d.ColorRGB
}

// DefaultHelperSwatches provides curated outfit palettes cycled deterministically across agents.
var DefaultHelperSwatches = []HelperColors{
	{Coat: math3d.HexRGB(0x2C4278), Accent: math3d.HexRGB(0xF2C258), Hair: math3d.HexRGB(0x1E1A24)},
	{Coat: math3d.HexRGB(0xB25138), Accent: math3d.HexRGB(0xF4D078), Hair: math3d.HexRGB(0x261C1E)},
	{Coat: math3d.HexRGB(0x25686D), Accent: math3d.HexRGB(0xDFAE4C), Hair: math3d.HexRGB(0x1C2028)},
	{Coat: math3d.HexRGB(0xC29332), Accent: math3d.HexRGB(0x52341A), Hair: math3d.HexRGB(0x231A18)},
}

// HelperState describes what an agent figure is currently doing in the courtyard.
type HelperState string

const (
	HelperStateIdle    HelperState = "idle"
	HelperStateWalking HelperState = "walking"
	HelperStateWorking HelperState = "working" // Watering / editing at plot
	HelperStateTesting HelperState = "testing" // Typing at Timber Workshop
	HelperStateReading HelperState = "reading" // Studying at Matou Study
	HelperStateResting HelperState = "resting" // Coffee by bridge when blocked
)

// Ground distance covered between two consecutive plants of the same foot.
const helperStrideLength = .95

// Helper represents an animated Low-Poly AI agent patrolling the courtyard via Grid A*.
type Helper struct {
	ID        string
	Name      string
	Activity  string
	X, Z      float32
	Yaw       float32
	HomePlot  int // -1 if unassigned
	State     HelperState
	Path      [][2]int
	PathIdx   int
	Phase     float32 // distance-driven gait cycle in radians
	Stride    float32 // normalized locomotion weight
	returning bool
	yielding  bool
	blocked   float32
	faceYaw   float32
	WaitTimer float32
	Speed     float32
	HasHat    bool
	Colors    HelperColors
}

func (h *Helper) carryingParcel() bool {
	return h.State == HelperStateWorking && h.PathIdx < len(h.Path)
}

// FloatingTag is a short-lived world-space status callout (e.g., water cooling temp or plot badge).
type FloatingTag struct {
	X, Y, Z  float32
	Text     string
	Age      float32
	MaxAge   float32
	helperID string
	stage    PlotStage
}

// PlotSync is a domain snapshot for one farm plot.
type PlotSync struct {
	Index   int
	IssueID string
	Stage   PlotStage
	Species CropSpecies
	Title   string
}

// HelperSync is a domain snapshot for one agent helper.
type HelperSync struct {
	ID       string
	Name     string
	Activity string
	HomePlot int
	State    HelperState
}

// DecorationSync is an unlocked yard decoration synced from the farm shop.
type DecorationSync struct {
	ID    string
	Asset string
	X, Z  float32
	Yaw   float32
	Scale float32
}

// SnapshotSync applies live domain state from VibeValley slices onto World.
// Non-nil Plots and Helpers replace their rosters, even when empty.
type SnapshotSync struct {
	Plots       []PlotSync
	Helpers     []HelperSync
	Decorations []DecorationSync
	TimeOfDay   *TimeOfDay
}

// InteractionKind classifies what the user clicked in the 3D scene.
type InteractionKind string

const (
	InteractNone       InteractionKind = "none"
	InteractWater      InteractionKind = "water"
	InteractPlot       InteractionKind = "plot"
	InteractBuilding   InteractionKind = "building"
	InteractHelper     InteractionKind = "helper"
	InteractDecoration InteractionKind = "decoration"
)

// InteractionOutcome describes the result of a click or explicit plot action.
type InteractionOutcome struct {
	Kind         InteractionKind
	Index        int
	ID           string
	Label        string
	Summary      string
	Opens        string
	PrevStage    PlotStage
	NextStage    PlotStage
	HarvestDelta uint32
	HarvestCount uint32
}

type valleyMeshes struct {
	quay, hills, tea, town *mesh.Mesh
	reflections            []reflection
}

var sharedValley = sync.OnceValue(func() *valleyMeshes {
	banks := &valleyMeshes{
		quay: buildWaterfront(), hills: buildFoothills(), tea: mesh.BuildTeaTerraces(), town: mesh.BuildRiverTown(),
	}
	banks.reflections = riverReflections(banks)
	return banks
})

// NewValleySurface adds the two outer banks to the desktop map. The compact
// scene used by note covers and mobile does not allocate the district meshes.
func NewValleySurface() *Surface {
	s := NewSurface()
	s.valley = sharedValley()
	return s
}

// DistrictAt uses local pointer coordinates and the same camera as the farm.
// The courtyard takes precedence over scenery and keeps its own pick targets.
func (s *Surface) DistrictAt(x, y float32, w *World) (CameraPreset, bool) {
	if s.valley == nil || w == nil || s.lastBounds.W <= 0 || s.lastBounds.H <= 0 {
		return "", false
	}
	s.syncCamera(s.lastBounds, w)
	ox, oy := s.viewportCenter(myui.Rect{W: s.lastBounds.W, H: s.lastBounds.H})
	wx, wz := s.Camera.ScreenToWorld(x, y, ox, oy, 0)
	if wx < 0 && meshContains(s.valley.tea, wx, wz, s.Camera.SinP) {
		return CameraTea, true
	}
	if wz < 0 && meshContains(s.valley.town, wx, wz, s.Camera.SinP) {
		return CameraHarbor, true
	}
	return "", false
}

// Project the silhouette onto the same ground plane as the pointer. This
// includes treetops and eaves without turning the surrounding water into a hit.
func meshContains(m *mesh.Mesh, x, z, sinPitch float32) bool {
	b := m.Bounds
	slope := .5 / sinPitch
	if x < b.Min.X-b.Max.Y*slope || x > b.Max.X-b.Min.Y*slope ||
		z < b.Min.Z-b.Max.Y*slope || z > b.Max.Z-b.Min.Y*slope {
		return false
	}
	for i := range m.Faces {
		f := &m.Faces[i]
		a := f.V[f.Count-1]
		ax, az := a.X-a.Y*slope, a.Z-a.Y*slope
		in := false
		for _, v := range f.V[:f.Count] {
			bx, bz := v.X-v.Y*slope, v.Z-v.Y*slope
			if (az > z) != (bz > z) && x < ax+(z-az)*(bx-ax)/(bz-az) {
				in = !in
			}
			ax, az = bx, bz
		}
		if in {
			return true
		}
	}
	return false
}

// The jade river continues beyond the canal. Long, broken horizontal bands
// follow the projection of the water plane instead of the window size.
func (s *Surface) paintEstuary(p *myui.Painter, b myui.Rect, ox, oy float32, mood render.Mood) {
	deep := mood.WaterDeep.Mix(mood.SkyTop, .055)
	top := mood.SkyTop.Mix(mood.SkyBottom, .37)
	bottom := deep.Mix(mood.WaterCrest, .13)
	p.FillGradient(b, myui.LinearGradient{Stops: []myui.GradientStop{
		{Color: top.ToStyleColor(1)}, {At: .36, Color: mood.WaterCrest.Mix(mood.SkyTop, .24).ToStyleColor(1)},
		{At: .72, Color: mood.WaterCrest.Mix(deep, .43).ToStyleColor(1)}, {At: 1, Color: bottom.ToStyleColor(1)}}, Angle: 180, Oklab: true}, 0)
	scale := s.Camera.TileScale * s.Camera.Zoom
	s.paintRiverLight(p, ox, oy, mood)
	s.paintReflections(p, b, ox, oy, mood)
	// Group highlights into short, staggered runs on the water.
	var seed uint32 = 5767
	random := func() float32 {
		seed = seed*1664525 + 1013904223
		return float32(seed>>8) / 16777216
	}
	for range 870 {
		i, j := random()*56-27, random()*32-9
		u, v := i*.5+j, j-i*.5
		x, y, _ := s.Camera.Project(math3d.V3(u, -.14, v), ox, oy)
		t := random()
		alpha := .15 + .32*random()
		if x < -2*scale || y < -scale || x > b.W+scale || y > b.H+scale {
			continue
		}
		tone := mood.SkyBottom.Mix(mood.WaterCrest, .32)
		if t < .43 {
			tone = mood.WaterDeep
			alpha *= .61
		}
		if mood.Name == "night" {
			tone = mood.WaterCrest
			alpha *= .43
		}
		width := (.14 + t*t*.78) * scale
		for k := 0; k < 1+int(t*3); k++ {
			w := width * (1 - float32(k)*.22)
			h := max(.031*scale, 1)
			p.Fill(myui.Rect{X: x + .15*float32(k%2)*scale, Y: y + float32(k)*.092*scale, W: w, H: h}, tone.ToStyleColor(alpha), 0)
		}
	}
	// A bank casts a thin parallelogram. Shear a strip along the projected
	// edge instead of allocating a path mask as large as the whole quay.
	for _, bank := range [][4]float32{{0, 16, 7, 16}, {9, 16, 16, 16}, {16, 16, 16, 0}} {
		x0, y0, _ := s.Camera.Project(math3d.V3(bank[0], -.14, bank[1]), ox, oy)
		x1, y1, _ := s.Camera.Project(math3d.V3(bank[2], -.14, bank[3]), ox, oy)
		if x1 < 0 || x0 > b.W || max(y0, y1)+scale < 0 || min(y0, y1) > b.H {
			continue
		}
		p.Transform(myui.Matrix{A: 1, B: (y1 - y0) / (x1 - x0), D: 1, X: x0, Y: y0}, func() {
			for i := 3; i > 0; i-- {
				p.Fill(myui.Rect{W: x1 - x0, H: float32(i) * .18 * scale}, style.RGBA(13, 58, 69, .18), 0)
			}
		})
	}
}

var bankLamps = [...]math3d.Vec3{
	math3d.V3(-2.83, 1.31, 6.9), math3d.V3(9.86, 1.03, -2.21), math3d.V3(12.34, 1.03, -2.21),
	math3d.V3(16.42, .84, 6.96), math3d.V3(5.22, .84, 16.46),
}

func (s *Surface) submitRiverbanks(ox, oy float32, mood render.Mood) {
	v := math3d.V3
	for _, pos := range bankLamps {
		s.Renderer.AddPointLight(render.PointLight{Pos: pos, Color: math3d.HexRGB(0xffa443), Radius: 2, Strength: 1.4})
	}
	// Keep the static river landscape behind the playable plots and characters.
	for _, bank := range [...]struct {
		model *mesh.Mesh
		haze  float32
	}{
		{s.valley.hills, .60}, {s.valley.tea, .065}, {s.valley.town, .08}, {s.valley.quay, 0},
	} {
		light := mood
		light.Haze += bank.haze * (1 - light.Haze)
		s.Renderer.Submit(bank.model, math3d.IdentityTransform(), render.LayerPlinth, s.Camera, ox, oy, light)
	}
	prop := func(layer render.RenderLayer, name string, x, y, z, scale, yaw float32) {
		s.Renderer.Submit(s.Lib.Decoration(name), math3d.Transform{Pos: v(x, y, z), Scale: v(scale, scale, scale), Yaw: yaw}, layer, s.Camera, ox, oy, mood)
	}
	for _, tr := range moorings {
		s.Renderer.Submit(s.Lib.Decoration("boat"), tr, render.LayerPlinth, s.Camera, ox, oy, mood)
	}
	prop(render.LayerScene, "lantern", 16.42, .075, 6.96, .85, 0)
	prop(render.LayerScene, "lantern", 5.22, .075, 16.46, .85, 0)
}

func bridgeHeight(x, z float32) float32 {
	if z < BridgeMinZ || z > BridgeMaxZ {
		return 0
	}
	return mesh.BridgeDeckHeight(x - 8)
}

// Project the lit faces of each rigid mesh onto the terrace. Give their
// contours one winding so the path union darkens the ground only once,
// even where roof tiles, walls and windows overlap. Rebuilt with the base.
func (s *Surface) castShadow(p *myui.Painter, path *myui.Path, m *mesh.Mesh, tr math3d.Transform, ox, oy float32, mood render.Mood) {
	path.Reset()
	sun := mood.SunDir
	ray := sun.Mul(1 / sun.Y)
	for i := range m.Faces {
		f := &m.Faces[i]
		dot := tr.ApplyNormal(f.Normal).Dot(sun)
		if dot <= 0 && !f.TwoSided {
			continue
		}
		var pts [4]math3d.Vec2
		for j := range f.Count {
			v := tr.Apply(f.V[j])
			q := v.Sub(ray.Mul(v.Y))
			q.X = math3d.Clamp(q.X, 0, WorldSize)
			q.Z = math3d.Clamp(q.Z, 0, WorldSize)
			q.Y = 0
			pts[j].X, pts[j].Y, _ = s.Camera.Project(q, ox, oy)
		}
		a, b, c := pts[0], pts[1], pts[2]
		area := (b.X-a.X)*(c.Y-a.Y) - (b.Y-a.Y)*(c.X-a.X)
		if area > -1 && area < 1 {
			continue
		}
		path.MoveTo(a.X, a.Y)
		for j := uint8(1); j < f.Count; j++ {
			k := j
			if area < 0 {
				k = f.Count - j
			}
			path.LineTo(pts[k].X, pts[k].Y)
		}
		path.Close()
	}
	p.FillPath(path, style.RGBA(24, 40, 68, .27-.12*mood.NightGlow))
}

// Project compact ground silhouettes before drawing the raised geometry.
// These stay in the terrace cache and don't require an off-screen shadow map.
func (s *Surface) paintShadows(p *myui.Painter, w *World, ox, oy float32) {
	s.paintGroundDetail(p, w, ox, oy)
	var path myui.Path
	shadow := func(x, z, rx, rz, r, alpha float32) {
		path.Reset()
		for i, pt := range [8][2]float32{
			{-rx + r, -rz}, {rx - r, -rz}, {rx, -rz + r}, {rx, rz - r},
			{rx - r, rz}, {-rx + r, rz}, {-rx, rz - r}, {-rx, -rz + r},
		} {
			sx, sy, _ := s.Camera.Project(math3d.V3(x+pt[0], 0, z+pt[1]), ox, oy)
			if i == 0 {
				path.MoveTo(sx, sy)
			} else {
				path.LineTo(sx, sy)
			}
		}
		path.Close()
		p.FillPath(&path, style.RGBA(19, 33, 44, alpha))
	}
	for _, b := range w.Buildings {
		if b.Kind == "bridge" {
			continue
		}
		shadow(b.X, b.Z, b.HalfX+.04, b.HalfZ+.08, .15, .23)
	}
	for _, x := range []float32{.56, 12.71} {
		shadow(x+1.23, 15.55, 1.48, .17, .075, .23)
	}
	for _, d := range w.Decorations {
		if d.isLantern() {
			shadow(d.X-.1, d.Z-.06, .38, .28, .08, .22)
		}
	}
	shadow(9.53, pumpZ, .39, .412, .049, .32)
	shadow(.68, 12.3, .46, .36, .18, .29)
	shadow(.83, 8.36, .31, 2.12, .12, .23)
	if wellSite.vacant(w) {
		shadow(wellSite.x, wellSite.z, .89, .89, .46, .28)
	}
	if cartSite.vacant(w) {
		shadow(cartSite.x, cartSite.z, .88, .73, .18, .21)
	}
	shadow(4.6, 14, .51, .47, .24, .32)
	shadow(2.06, 12.89, .84, .4, .06, .28)
	shadow(1.08, 4.75, .68, .67, .39, .23)
}

var meadowSites = [...][2]float32{
	{.78, 5.6}, {1.6, 4.98}, {1.3, 6.47}, {.62, 11.46}, {1.08, 12.1},
	{1.79, 14.6}, {2.41, 14.74}, {3.96, 14.25}, {4.93, 14.64}, {5.84, 13.8},
	{5.47, 11.38}, {5.89, 10.82}, {4.48, 9.15}, {2.13, 9.33}, {2.23, 10.25},
	{5.43, 5.15}, {5.8, 5.33}, {9.79, 12.62}, {10.14, 13.07}, {10.1, 14.94},
	{11.29, 14.12}, {11.67, 14.39}, {14.45, 11.6}, {15.04, 10.27}, {14.8, 7.56}, {15.3, 3.43},
	{.51, 14.65}, {.74, 15.15}, {3.12, 15.31}, {3.63, 15.28}, {4.78, 14.97},
	{15.12, 14.71}, {15.46, 14.33}, {14.87, 15.27}, {14.86, 5.01}, {14.49, 5.22},
	{5.11, .73}, {5.58, .41}, {11.37, 12.18}, {11.9, 12.09}, {14.71, 12.12},
}

// Group the meadow into small drifts, leaving the paths and work areas open.
// These low plants are painted below the beds so adding plots covers them.
func buildMeadow() *mesh.Mesh {
	m := mesh.New("meadow")
	v, rgb := math3d.V3, math3d.HexRGB
	greens := [...]uint32{0x8EAC32, 0x709C27, 0xADC532, 0x618424}
	petals := [...]uint32{0xFFF2DC, 0xFFB82D, 0xFF9486}
	for i, c := range meadowSites {
		for j := range 4 {
			x := c[0] + .145*float32(j) - .217
			z := c[1] + .086*float32((i+j*3)%5-2)
			a := float32((i*7+j*5)%11) * .56
			h := .15 + .032*float32((i+j*3)%5)
			stem := v(x, .026, z)
			leaf := rgb(greens[(i+j)%len(greens)])
			for k := range 3 {
				yaw := a + float32(k)*2.4
				span := v(.047, 0, 0).RotateY(yaw)
				bend := stem.Add(v(0, .57*h, .056).RotateY(yaw))
				tip := stem.Add(v(.04, h, .17).RotateY(yaw))
				m.AddQuadEx(stem, bend.Sub(span), tip, bend.Add(span), leaf, 1, .3, true)
			}
			if i%3 != 1 && j != 1 {
				color := rgb(petals[(i/2)%len(petals)])
				mid := v(x, h+.057, z)
				stalk := v(.011, 0, -.011)
				m.AddQuadEx(stem.Sub(stalk), stem.Add(stalk), mid.Add(stalk), mid.Sub(stalk), leaf, 1, 0, true)
				for k := range 5 {
					angle := a + float32(k)*2*math.Pi/5
					tip := mid.Add(v(.115, .057, 0).RotateY(angle))
					w := v(0, 0, .055).RotateY(angle)
					shoulder := mid.Add(v(.074, .036, 0).RotateY(angle))
					m.AddQuadEx(mid, shoulder.Add(w), tip, shoulder.Sub(w), color, 1, .36, true)
				}
				mesh.AddPyramid(m, x, h+.076, z, .037, .037, .036, rgb(0xFD9921))
			}
		}
	}
	return m
}

// A mortised two-rail fence ties the front edge of the garden together.
func addFence(m *mesh.Mesh, x, z float32, spans int) {
	rgb := math3d.HexRGB
	wood, rail := rgb(0xAB6A37), rgb(0xCC8A51)
	for i := 0; i <= spans; i++ {
		px := x + float32(i)*.88
		mesh.AddBox(m, px-.08, 0, z-.08, px+.08, .55, z+.08, rail, wood)
		mesh.AddBox(m, px-.088, .45, z-.088, px+.088, .51, z+.088, rail, rgb(0x79472D))
		mesh.AddPyramid(m, px, .55, z, .08, .08, .075, rail)
		if i < spans {
			for _, h := range []float32{.14, .35} {
				mesh.AddBox(m, px+.07, h, z-.045, px+.81, h+.085, z+.045, rail.Mul(1.1), rail)
			}
		}
	}
}

func buildFixtures() *mesh.Mesh {
	m := mesh.New("fixtures")
	addFence(m, .56, 15.66, 3)
	addFence(m, 12.71, 15.66, 3)
	rgb := math3d.HexRGB
	copper, brass := rgb(0xC16B39), rgb(0xF0B671)
	box := func(x, y, z, w, h, d float32, c math3d.ColorRGB) {
		mesh.AddBox(m, x-w/2, y, z-d/2, x+w/2, y+h, z+d/2, c, c.Mul(.86))
	}
	for _, z := range []float32{pumpZ - .14, pumpZ + .14} {
		box(10.42, .145, z, 1.21, .112, .112, copper)
		for _, x := range []float32{9.92, 10.73} {
			box(x, .126, z, .097, .15, .15, brass)
		}
	}
	const mainX = (eastRackX + middleRackX) / 2
	for i := range 7 {
		z := 4.3 + float32(i)
		box(mainX, .05, z, .13, .12, 1, copper)
		box(mainX, .04, z+.45, .18, .16, .11, brass)
	}
	for _, z := range []float32{6, eastRow2, eastRow3} {
		box(mainX, .06, z, .51, .12, .12, copper)
		box(mainX, .04, z, .19, .17, .18, brass)
	}
	return m
}

// Small pools of light on the ground soften steps between separately lit tiles.
// Flatten the falloff by the same pitch as the projected horizontal plane.
func (s *Surface) paintLightPools(p *myui.Painter, world *World, ox, oy float32, mood render.Mood) {
	if mood.NightGlow < .3 {
		return
	}
	paint := func(px, pz, radius float32) {
		x, y, _ := s.Camera.Project(math3d.V3(px, 0, pz), ox, oy)
		r := s.Camera.TileScale * s.Camera.Zoom * radius
		p.Transform(myui.Matrix{A: 1, D: s.Camera.SinP / s.Camera.CosP, X: x, Y: y}, func() {
			p.FillRadialGradient(myui.Rect{X: -r, Y: -r, W: 2 * r, H: 2 * r}, myui.RadialGradient{
				Radius: r, Stops: []myui.GradientStop{
					{Color: style.RGBA(255, 224, 132, .54*mood.NightGlow)},
					{At: .46, Color: style.RGBA(255, 186, 79, .21*mood.NightGlow)},
					{At: 1, Color: style.RGBA(242, 140, 64, 0)},
				},
			}, 0)
		})
	}
	for _, d := range world.Decorations {
		if d.isLantern() {
			margin := min(d.X, d.Z, WorldSize-d.X, WorldSize-d.Z)
			paint(d.X, d.Z, min(2.25*d.Scale, margin*1.2))
		}
	}
	if cartSite.vacant(world) {
		paint(cartLamp().X, cartLamp().Z, 1.77)
	}
	paint(3.1, 4.1, 2.6)
}

// Give the bow light and cart lamp the same falloff as the stone lanterns.
func (s *Surface) paintLanternGlow(p *myui.Painter, world *World, ox, oy float32, mood render.Mood) {
	if mood.NightGlow < .3 {
		return
	}
	halo := func(at math3d.Vec3, radius float32) {
		x, y, _ := s.Camera.Project(at, ox, oy)
		r := s.Camera.TileScale * s.Camera.Zoom * radius
		p.FillRadialGradient(myui.Rect{X: x - r, Y: y - r, W: 2 * r, H: 2 * r}, myui.RadialGradient{
			Radius: r, Stops: []myui.GradientStop{
				{Color: style.RGBA(255, 240, 156, .60*mood.NightGlow)},
				{At: .32, Color: style.RGBA(255, 193, 83, .3*mood.NightGlow)},
				{At: 1, Color: style.RGBA(255, 170, 56, 0)},
			},
		}, 0)
	}
	if s.valley != nil {
		for _, tr := range moorings {
			halo(tr.Apply(math3d.V3(-.205, .69, .83)), .72)
		}
		for _, pos := range bankLamps {
			halo(pos, .79)
		}
	}
	for _, d := range world.Decorations {
		if d.isLantern() {
			halo(math3d.V3(d.X, .9*d.Scale, d.Z), .81*d.Scale)
		}
		if d.floating() {
			halo(d.transform(world.Water.HeightAt(d.X, d.Z)).Apply(math3d.V3(-.205, .69, .83)), .68*d.Scale)
		}
	}
	for _, pos := range [...]math3d.Vec3{math3d.V3(2.392, 1.31, 4.24), math3d.V3(3.808, 1.31, 4.24), math3d.V3(13.96, 1.57, 3.75), math3d.V3(11.87, 1.56, 3.555)} {
		halo(pos, .61)
	}
	if cartSite.vacant(world) {
		halo(cartLamp(), .69)
	}
}

// The three status lamps sit in the existing recesses on the front of
// each rack. Only an attached, active helper drives the moving light.
func (s *Surface) submitRackLights(w *World, ox, oy float32, mood render.Mood) {
	var busy [MaxPlots]bool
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
