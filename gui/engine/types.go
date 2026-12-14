// Package engine provides VibeValley's unified 3D Low-Poly rendering, simulation,
// pathfinding, and isometric picking engine built natively over MyGo.
package engine

import "vibevalley.dev/vibevalley/gui/engine/math3d"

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
