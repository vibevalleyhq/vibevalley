package engine

import (
	myui "github.com/egoist/mygo/ui"
	"time"
	"vibevalley.dev/vibevalley/gui/engine/input"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/engine/mesh"
	"vibevalley.dev/vibevalley/gui/engine/render"
)

// Surface binds a 3D Low-Poly render.Renderer, IsoCamera, and input.Picker to a MyGo UI element.
// It replaces the legacy CPU pixel-buffer CanvasSurface with direct hardware-accelerated
// Low-Poly vector face rendering via mygo/ui.Painter.
type Surface struct {
	Camera   *math3d.IsoCamera
	Renderer *render.Renderer
	Picker   *input.Picker
	Lib      *mesh.Library

	lastTick   time.Time
	lastBounds myui.Rect
	*courtyardMeshes
	valley      *valleyMeshes
	rotor       *mesh.Mesh
	cropWind    *mesh.CropWind
	baseCanvas  *myui.Canvas
	lastBaseKey surfaceBaseKey
	baseValid   bool
	baseDrawn   time.Time
	fullCanvas  *myui.Canvas
	lastFullKey surfaceFullKey
	fullValid   bool
	fullDrawn   time.Time
}

// TimeOfDay represents the four atmospheric moods of the Jiangnan cyber-farm courtyard.
type TimeOfDay string

const (
	TimeDawn  TimeOfDay = "dawn"
	TimeNoon  TimeOfDay = "noon"
	TimeDusk  TimeOfDay = "dusk"
	TimeNight TimeOfDay = "night"
)

// CameraPreset selects a named courtyard camera framing preset.
type CameraPreset string

const (
	CameraOverview CameraPreset = "overview"
	CameraVillage  CameraPreset = "village"
	CameraTown     CameraPreset = "town"
	CameraTea      CameraPreset = "tea"
	CameraHarbor   CameraPreset = "harbor"
)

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

// HelperColors defines a teammate's Low-Poly outfit palette.
type HelperColors struct {
	Coat   math3d.ColorRGB
	Accent math3d.ColorRGB
	Hair   math3d.ColorRGB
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

// NewSurface allocates a reusable 3D Low-Poly GPU surface.
func NewSurface() *Surface {
	return newSurfaceImpl()
}

// NewValleySurface adds the two outer banks to the desktop map. The compact
// scene used by note covers and mobile does not allocate the district meshes.
func NewValleySurface() *Surface {
	return newValleySurfaceImpl()
}

// NewWorld initializes a fresh 16x16 courtyard with buildings, water canal, stone bridge,
// and 6 starter plots ready for live state sync.
func NewWorld() *World {
	return newWorldImpl()
}

// NewDemoWorld creates a lively populated courtyard showcasing multi-language crops,
// patrolling agents crossing the arch bridge, and Jiangnan cyber-farm props.
func NewDemoWorld() *World {
	return newDemoWorldImpl()
}
