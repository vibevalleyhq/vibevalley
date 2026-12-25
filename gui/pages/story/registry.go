package story

import (
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/pkg/pinyin"
)

// AllGroups returns the 8 canonical Story categories in display order.
func allGroupsImpl() []GroupMeta {
	return []GroupMeta{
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

var (
	registryOnce sync.Once
	registryAll  []Spec
	registryByID map[string]Spec
)

func initRegistry() {
	registryOnce.Do(func() {
		groups := [][]Spec{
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
		registryAll = make([]Spec, 0, total)
		registryByID = make(map[string]Spec, total)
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

func defaultSnippet(s Spec) string {
	return "// " + s.Title + " (" + s.ID + ")\n// Symbol: " + s.GoPath
}

// All returns every registered Spec in canonical group order.
func allImpl() []Spec {
	initRegistry()
	return registryAll
}

// ByID looks up a registered story by its kebab-case ID.
func byIDImpl(id string) (Spec, bool) {
	initRegistry()
	spec, ok := registryByID[id]
	return spec, ok
}

// Filter returns stories matching query (substring, fuzzy subsequence, or pinyin.Match)
// and ringFilter (-1 for all rings, or 0/1/2/3).
func filterImpl(query string, ringFilter int) []Spec {
	initRegistry()
	q := strings.TrimSpace(strings.ToLower(query))
	out := make([]Spec, 0, len(registryAll))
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

func matchesStory(s Spec, q string) bool {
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
