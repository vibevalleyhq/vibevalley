// Package story implements VibeValley's built-in 3-pane component catalog and interactive
// Story workbench mounted at /story. It is an isolated R3 page package with zero imports of
// sibling gui/pages/*, internal/server, or internal/store.
package story

import (
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/pkg/pinyin"
)

// Group identifies one of the 8 Story sidebar categories.
type Group string

const (
	GroupFlows       Group = "flows"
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

// AllGroups returns the canonical Story categories in display order.
func AllGroups() []GroupMeta {
	return []GroupMeta{
		{ID: GroupFlows, Code: "00", Title: "State Flows · 全状态叙事板"},
		{ID: GroupFoundations, Code: "01", Title: "Foundations"},
		{ID: GroupInputs, Code: "02", Title: "Inputs & Actions"},
		{ID: GroupSelection, Code: "03", Title: "Selection & Toggles"},
		{ID: GroupNavigation, Code: "04", Title: "Navigation & Overlays"},
		{ID: GroupFeedback, Code: "05", Title: "Feedback & Display"},
		{ID: GroupData, Code: "06", Title: "Data & Chart Cards"},
		{ID: GroupAgentic, Code: "07", Title: "Agentic & Work Streams"},
		{ID: GroupArtifacts, Code: "08", Title: "Rich Artifacts & Native Surfaces"},
	}
}

// Status indicates a component's alignment state against the Go component registry.
type Status uint8

const (
	StatusReady Status = iota
	StatusConverge
	StatusMissing
)

// String returns a concise human-readable label for Status.
func (s Status) String() string {
	switch s {
	case StatusReady:
		return "Ready"
	case StatusConverge:
		return "Converge"
	default:
		return "Planned"
	}
}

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

// FlowTransition documents one user or system action that transitions a FlowState
// artboard to another FlowState in the same StorySpec.
type FlowTransition struct {
	Trigger string // Action description, e.g. "点击机器胶囊" / "按下 Enter 批准"
	Target  string // Target FlowState.ID
	Kind    string // "user" (default) | "system" | "error"
}

// FlowState defines one static pure-mock artboard inside a Figma-style State Flow Board.
type FlowState struct {
	ID          string
	Title       string
	Subtitle    string
	Badge       string
	Tone        design.TagTone
	Width       float32 // Optional artboard preferred width (0 = fluid 520..680)
	Transitions []FlowTransition
	Render      func(p design.Palette, d Dataset)
}

// StorySpec registers one interactive component story or multi-state flow board in the catalog.
type StorySpec struct {
	ID       string // kebab-case ID (e.g. "segmented-control")
	Title    string
	Group    Group
	Ring     int    // 0=design, 1=widgets, 2=components/chart, 3=shell/page
	GoPath   string // e.g. "gui/design.SegmentedControl"
	Status   Status
	Summary  string
	Snippet  string
	Keywords []string
	Knobs    func(k *Knobs)
	Render   func(p design.Palette, k *Knobs, d Dataset)
	Variants []Variant
	Flow     []FlowState
}

var (
	registryOnce sync.Once
	registryAll  []StorySpec
	registryByID map[string]StorySpec
)

func initRegistry() {
	registryOnce.Do(func() {
		groups := [][]StorySpec{
			stories00Flows(),
			stories01Foundations(),
			stories02Inputs(),
			stories03Selection(),
			stories04Navigation(),
			stories05Feedback(),
			stories06Data(),
			stories07Agentic(),
			stories07AgenticExisting(),
			stories07AgenticMore(),
			stories07AgenticGallery(),
			stories07OarComponents(),
			stories08Artifacts(),
		}
		total := 0
		for _, g := range groups {
			total += len(g)
		}
		registryAll = make([]StorySpec, 0, total)
		registryByID = make(map[string]StorySpec, total)
		for _, g := range groups {
			for _, spec := range g {
				if spec.Snippet == "" {
					spec.Snippet = defaultSnippet(spec)
				}
				registryAll = append(registryAll, spec)
				registryByID[spec.ID] = spec
			}
		}
	})
}

func defaultSnippet(s StorySpec) string {
	return "// " + s.Title + " (" + s.ID + ")\n// Symbol: " + s.GoPath
}

// All returns every registered StorySpec in canonical group order.
func All() []StorySpec {
	initRegistry()
	return registryAll
}

// ByID looks up a registered story by its kebab-case ID.
func ByID(id string) (StorySpec, bool) {
	initRegistry()
	spec, ok := registryByID[id]
	return spec, ok
}

// ByGroup returns all stories belonging to a specific category.
func ByGroup(g Group) []StorySpec {
	initRegistry()
	var out []StorySpec
	for _, s := range registryAll {
		if s.Group == g {
			out = append(out, s)
		}
	}
	return out
}

// Filter returns stories matching query (substring, fuzzy subsequence, or pinyin.Match)
// and ringFilter (-1 for all rings, or 0/1/2/3).
func Filter(query string, ringFilter int) []StorySpec {
	initRegistry()
	q := strings.TrimSpace(strings.ToLower(query))
	out := make([]StorySpec, 0, len(registryAll))
	for _, s := range registryAll {
		if ringFilter >= 0 && s.Ring != ringFilter {
			continue
		}
		if q != "" && !matchesStory(s, q) {
			continue
		}
		out = append(out, s)
	}
	return out
}

func matchesStory(s StorySpec, q string) bool {
	if matchesToken(s.ID, q) || matchesToken(s.Title, q) || matchesToken(s.GoPath, q) || matchesToken(s.Summary, q) {
		return true
	}
	for _, kw := range s.Keywords {
		if matchesToken(kw, q) {
			return true
		}
	}
	return false
}

func matchesToken(haystack, query string) bool {
	if haystack == "" {
		return false
	}
	low := strings.ToLower(haystack)
	if strings.Contains(low, query) {
		return true
	}
	if pinyin.Match(haystack, query) {
		return true
	}
	return fuzzySubsequence(low, query)
}

func fuzzySubsequence(haystack, needle string) bool {
	if len(needle) < 2 {
		return false
	}
	hr := []rune(haystack)
	nr := []rune(needle)
	ni := 0
	for _, r := range hr {
		if r == nr[ni] {
			ni++
			if ni == len(nr) {
				return true
			}
		}
	}
	return false
}
