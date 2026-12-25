package story

import (
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// KnobKind identifies the value type of a live inspector knob.
type KnobKind uint8

const (
	KnobBool KnobKind = iota
	KnobEnum
	KnobString
	KnobFloat
)

// KnobEntry stores one live myui.Signal knob and its inspector metadata.
type KnobEntry struct {
	Key       string
	Label     string
	Kind      KnobKind
	BoolSig   *myui.Signal[bool]
	EnumSig   *myui.Signal[string]
	EnumOpts  []string
	StringSig *myui.Signal[string]
	FloatSig  *myui.Signal[float32]
	FloatMin  float32
	FloatMax  float32
	FloatStep float32
}

// Knobs holds per-story reactive signals created once and shared between the live stage
// and the right-hand inspector without rebuilding subtrees.
type Knobs struct {
	Entries    []KnobEntry
	byKey      map[string]int
	LayerStack *design.LayerStack
	OnLayerOps func()
}

// Group identifies one of the 8 Story sidebar categories.
type Group string

const (
	GroupFoundations Group = "foundations"
	GroupInputs      Group = "inputs"
	GroupSelection   Group = "selection"
	GroupNavigation  Group = "navigation"
	GroupFeedback    Group = "feedback"
	GroupData        Group = "data"
	GroupAgentic     Group = "agentic"
	GroupArtifacts   Group = "artifacts"
)

// GroupMeta describes a sidebar category's display metadata.
type GroupMeta struct {
	ID    Group
	Code  string
	Title string
}

// Status indicates a component's alignment state against the Go component registry.
type Status uint8

const (
	StatusReady Status = iota
	StatusConverge
	StatusMissing
)

// Dataset toggles between realistic demo fixtures and break-ui worst-case stress fixtures.
type Dataset uint8

const (
	DataDemo Dataset = iota
	DataWorstCase
)

// ThemeMode selects single-theme or side-by-side dual-theme rendering in the stage.
type ThemeMode uint8

const (
	ThemeLight ThemeMode = iota
	ThemeDark
	ThemeDual
)

// SurfaceKind selects one of VibeValley's 4 elevation backdrops on the component stage.
type SurfaceKind uint8

const (
	SurfaceRail SurfaceKind = iota
	SurfaceSide
	SurfacePage
	SurfaceElevated
)

// Variant renders one cell of a story's variant matrix (e.g. tone x size x state).
type Variant struct {
	Name   string
	Render func(p design.Palette, k *Knobs, d Dataset)
}

// Spec registers one interactive component story in the catalog.
type Spec struct {
	ID       string // kebab-case ID (e.g. "segmented-control")
	Title    string
	Group    Group
	Ring     int    // 0=design, 1=widgets, 2=components/chart, 3=shell/page
	GoPath   string // e.g. "gui/design.Segmented"
	Status   Status
	Summary  string
	Snippet  string
	Keywords []string
	Knobs    func(k *Knobs)
	Render   func(p design.Palette, k *Knobs, d Dataset)
	Variants []Variant
}

// Page owns reactive state for VibeValley's 3-pane /story component catalog workbench.
type Page struct {
	SelectedID      *myui.Signal[string]
	SearchQuery     *myui.Signal[string]
	RingFilter      *myui.Signal[int]
	ThemeMode       *myui.Signal[ThemeMode]
	ViewportW       *myui.Signal[int]
	Dataset         *myui.Signal[Dataset]
	Surface         *myui.Signal[SurfaceKind]
	InspectorOpen   *myui.Signal[bool]
	CollapsedGroups map[Group]*myui.Signal[bool]
	CopiedNotice    *myui.Signal[bool]
	ProbeRev        *myui.Signal[uint64]

	knobsByID       map[string]*Knobs
	layers          *design.LayerStack
	sidebarScroll   *myui.ScrollState
	stageScroll     *myui.ScrollState
	inspectorScroll *myui.ScrollState
}

// FixtureTitle returns a normal or overflow-stress heading.
func FixtureTitle(d Dataset) string {
	return fixtureTitleImpl(d)
}

// NewKnobs initializes an empty per-story Knobs container.
func NewKnobs(layers *design.LayerStack, onLayerOps func()) *Knobs {
	return newKnobsImpl(layers, onLayerOps)
}

// AllGroups returns the 8 canonical Story categories in display order.
func AllGroups() []GroupMeta {
	return allGroupsImpl()
}

// All returns every registered Spec in canonical group order.
func All() []Spec {
	return allImpl()
}

// ByID looks up a registered story by its kebab-case ID.
func ByID(id string) (Spec, bool) {
	return byIDImpl(id)
}

// Filter returns stories matching query (substring, fuzzy subsequence, or pinyin.Match)
// and ringFilter (-1 for all rings, or 0/1/2/3).
func Filter(query string, ringFilter int) []Spec {
	return filterImpl(query, ringFilter)
}

// New constructs a Story workbench Page with sensible defaults.
func New() *Page {
	return newImpl()
}
