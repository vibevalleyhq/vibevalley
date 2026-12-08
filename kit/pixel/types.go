package pixel

// TimeOfDay represents the four atmospheric moods of the Jiangnan pixel courtyard.
type TimeOfDay string

const (
	TimeDawn  TimeOfDay = "dawn"
	TimeNoon  TimeOfDay = "noon"
	TimeDusk  TimeOfDay = "dusk"
	TimeNight TimeOfDay = "night"
)

// Index returns the 0..3 LUT index for the mood.
func (t TimeOfDay) Index() int {
	switch t {
	case TimeDawn:
		return 0
	case TimeNoon:
		return 1
	case TimeDusk:
		return 2
	case TimeNight:
		return 3
	default:
		return 1
	}
}

// String returns the canonical lowercase name.
func (t TimeOfDay) String() string {
	if t == "" {
		return string(TimeNoon)
	}
	return string(t)
}

// CameraPreset selects a named camera framing preset.
type CameraPreset string

const (
	CameraOverview CameraPreset = "overview"
	CameraVillage  CameraPreset = "village"
	CameraTown     CameraPreset = "town"
)

// PanAndZoom returns the (panX, panY, zoom) triple for the preset.
func (c CameraPreset) PanAndZoom() (float32, float32, float32) {
	switch c {
	case CameraVillage:
		return 34.0, -20.0, 1.32
	case CameraTown:
		return -12.0, 26.0, 1.32
	default:
		return 0.0, 0.0, 1.0
	}
}

// PlotStage describes the lifecycle stage of a farm plot bed.
type PlotStage string

const (
	StageEmpty     PlotStage = "empty"
	StageSeeding   PlotStage = "seeding"
	StageGrowing   PlotStage = "growing"
	StageFlowering PlotStage = "flowering"
	StageWaiting   PlotStage = "waiting"
	StageWeedy     PlotStage = "weedy"
	StageBroken    PlotStage = "broken"
	StageHarvested PlotStage = "harvested"
	StageLocked    PlotStage = "locked"
)

// Badge returns the status badge glyph, color tone, and urgency flag for a stage.
func (s PlotStage) Badge() (badge, tone string, urgent bool) {
	switch s {
	case StageWaiting:
		return "!", "ochre", true
	case StageBroken:
		return "!", "vermilion", true
	case StageWeedy:
		return "~", "ochre", false
	case StageFlowering:
		return "*", "ochre", true
	case StageHarvested:
		return "✓", "water", false
	case StageGrowing, StageSeeding:
		return "·", "water", false
	default:
		return "", "water", false
	}
}

// HitKind discriminates DioramaHit variants.
type HitKind string

const (
	HitGround   HitKind = "ground"
	HitPlot     HitKind = "plot"
	HitBuilding HitKind = "building"
	HitHelper   HitKind = "helper"
	HitProp     HitKind = "prop"
)

// DioramaHit is the result of isometric pointer hit-testing.
type DioramaHit struct {
	Kind  HitKind   `json:"kind"`
	Index int       `json:"index,omitempty"`
	Stage PlotStage `json:"stage,omitempty"`
	Title string    `json:"title,omitempty"`
	ID    string    `json:"id,omitempty"`
	Label string    `json:"label,omitempty"`
	Opens string    `json:"opens,omitempty"`
	Name  string    `json:"name,omitempty"`
}

// PropInstance is a decorative item placed on the courtyard terrace.
type PropInstance struct {
	ID    string  `json:"id"`
	Asset string  `json:"asset"`
	U     float32 `json:"u"`
	V     float32 `json:"v"`
}

// PlotBed is one raised 2:1 isometric diamond farm plot.
type PlotBed struct {
	Index        int       `json:"index"`
	U            float32   `json:"u"`
	V            float32   `json:"v"`
	DU           float32   `json:"du"`
	DV           float32   `json:"dv"`
	H            float32   `json:"h"`
	Stage        PlotStage `json:"stage"`
	Title        string    `json:"title"`
	HarvestCount uint32    `json:"harvestCount"`
}

// BuildingSpec describes a permanent Jiangnan architectural landmark.
type BuildingSpec struct {
	ID    string
	Label string
	Opens string
	U     float32
	V     float32
	DU    float32
	DV    float32
	H     float32
}

// Buildings lists the three interactive landmarks of the Jiangnan courtyard.
var Buildings = []BuildingSpec{
	{ID: "b_study", Label: "书屋 · 统筹", Opens: "study", U: 0.7, V: 0.65, DU: 3.1, DV: 2.6, H: 10.0},
	{ID: "b_workshop", Label: "工坊 · 电台", Opens: "workshop", U: 7.0, V: 0.65, DU: 3.0, DV: 2.6, H: 10.0},
	{ID: "b_canal", Label: "石拱桥 · 荷塘", Opens: "canal", U: 7.2, V: 5.2, DU: 3.8, DV: 5.0, H: 2.5},
}

// Waypoint is a 3D isometric patrol waypoint (u, v, height).
type Waypoint struct {
	U float32
	V float32
	H float32
}

// ChibiColors is the palette swatch for a 14x20 hand-pixelled chibi teammate.
type ChibiColors struct {
	Coat   uint32
	CoatHi uint32
	Accent uint32
	Pants  uint32
	Skin   uint32
	SkinHi uint32
	Hair   uint32
	HairHi uint32
}

// HelperActor represents an animated chibi teammate patrolling the courtyard.
type HelperActor struct {
	ID          string
	Name        string
	Role        string
	HomePlot    *int
	DefaultSpot string
	U           float32
	V           float32
	H           float32
	Waypoints   []Waypoint
	WPIndex     int
	DirX        int32
	Phase       float32
	WaitTimer   float32
	Working     bool
	Speed       float32
	HasHat      bool
	Colors      ChibiColors
}

// ChibiSwatches are curated chibi teammate outfits cycled deterministically across agents.
var ChibiSwatches = []ChibiColors{
	{Coat: 0x2c4278, CoatHi: 0x4868ad, Accent: 0xf2c258, Pants: 0x1b2130, Skin: 0xeeb996, SkinHi: 0xfad8bc, Hair: 0x18151d, HairHi: 0x3b3346},
	{Coat: 0xb25138, CoatHi: 0xd97a5a, Accent: 0x4a2c18, Pants: 0x262c3a, Skin: 0xeeb996, SkinHi: 0xfad8bc, Hair: 0x1c1518, HairHi: 0x45353a},
	{Coat: 0x25686d, CoatHi: 0x44969a, Accent: 0xdfae4c, Pants: 0x1c232e, Skin: 0xeeb996, SkinHi: 0xfad8bc, Hair: 0x1c1c24, HairHi: 0x424658},
	{Coat: 0xc29332, CoatHi: 0xe6be5c, Accent: 0x613a1c, Pants: 0x282d3a, Skin: 0xeeb996, SkinHi: 0xfad8bc, Hair: 0x231a18, HairHi: 0x523c36},
}
