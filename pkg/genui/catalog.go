package genui

import (
	"slices"
	"strings"
)

// ComponentSpec is the single source of truth for one supported interactive UI XML tag.
// Both ComponentStream validation and InteractivePrompt() derive from this catalog.
type componentSpec struct {
	Tag           string
	Container     bool
	RequiredAttrs []string
	OptionalAttrs []string
}

// AllowsAttr reports whether attr is declared as required or optional for c.
func (c componentSpec) AllowsAttr(attr string) bool {
	return slices.Contains(c.RequiredAttrs, attr) || slices.Contains(c.OptionalAttrs, attr)
}

var componentCatalog = []componentSpec{
	{Tag: "Slider", RequiredAttrs: []string{"label", "bind"}, OptionalAttrs: []string{"min", "max", "step", "initial", "unit"}},
	{Tag: "Metric", RequiredAttrs: []string{"label", "value"}, OptionalAttrs: []string{"format"}},
	{Tag: "Progress", RequiredAttrs: []string{"label", "value", "max"}},
	{Tag: "Switch", RequiredAttrs: []string{"label", "bind"}, OptionalAttrs: []string{"initial"}},
	{Tag: "Select", RequiredAttrs: []string{"label", "bind", "options"}, OptionalAttrs: []string{"initial"}},
	{Tag: "Chart", RequiredAttrs: []string{"label", "bind", "categories", "values"}},
	{Tag: "Diff", RequiredAttrs: []string{"label", "bind", "before", "after"}},
	{Tag: "Grid", Container: true, RequiredAttrs: []string{"columns"}},
	{Tag: "Tabs", Container: true},
	{Tag: "Tab", Container: true, RequiredAttrs: []string{"label"}},
	{Tag: "Table", Container: true, RequiredAttrs: []string{"columns"}},
	{Tag: "Row", RequiredAttrs: []string{"cells"}},
}

// ComponentCatalog returns a copy of all supported interactive UI component definitions.
func intComponentCatalog() []componentSpec {
	out := make([]componentSpec, len(componentCatalog))
	for i, spec := range componentCatalog {
		out[i] = componentSpec{
			Tag:           spec.Tag,
			Container:     spec.Container,
			RequiredAttrs: slices.Clone(spec.RequiredAttrs),
			OptionalAttrs: slices.Clone(spec.OptionalAttrs),
		}
	}
	return out
}

// LookupComponent looks up a tag in the single-source ComponentCatalog.
func lookupComponent(tag string) (componentSpec, bool) {
	for _, spec := range componentCatalog {
		if spec.Tag == tag {
			return spec, true
		}
	}
	return componentSpec{}, false
}

// InteractivePrompt returns the canonical model system instructions derived directly from
// ComponentCatalog so the model prompt and ComponentStream parser cannot drift.
func interactivePromptImpl() string {
	var b strings.Builder
	b.WriteString("Answer in Markdown. For calculations, comparisons or review choices, give the conclusion and assumptions first. Optionally add one ui fence. Use only relevant components, one XML tag per line. Example:\n")
	b.WriteString("```ui\n")
	b.WriteString(`<Slider label="Workers" bind="n" min="1" max="6" step="1" initial="3"/>` + "\n")
	b.WriteString(`<Metric label="Minutes" value="2+2*ceil(12/n)"/>` + "\n")
	b.WriteString("<Tabs>\n")
	b.WriteString(`<Tab label="Compare">` + "\n")
	b.WriteString(`<Chart label="Plan (min)" bind="plan" categories="Serial|Parallel" values="26|2+2*ceil(12/n)"/>` + "\n")
	b.WriteString(`<Table columns="Choice|Workers">` + "\n")
	b.WriteString(`<Row cells="=plan|=n"/>` + "\n")
	b.WriteString("</Table>\n")
	b.WriteString("</Tab>\n")
	b.WriteString(`<Tab label="Review">` + "\n")
	b.WriteString(`<Diff label="Cache dependencies" bind="cache" before="cache: false" after="cache: true"/>` + "\n")
	b.WriteString("</Tab>\n")
	b.WriteString("</Tabs>\n")
	b.WriteString("```\n")
	b.WriteString(`Also: <Grid columns="2"> ... </Grid> around siblings, <Switch label="Cache" bind="useCache" initial="true"/>, <Select label="Mode" bind="mode" options="Basic|Pro"/>, <Progress label="Capacity" value="n" max="6"/> (optional Slider unit="..." and Metric format="number|currency|percent|compact|duration"). `)
	b.WriteString("Allowed tags: ")
	for i, spec := range componentCatalog {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(spec.Tag)
	}
	b.WriteString(". Use unique ASCII bindings before references, short plain labels and XML escaping. Chart selects a category, values are numeric formulas separated by |. Row cells starting with = are formulas. Tabs only at top level. Diff shows suggested excerpts (&#10; for newline), initially unchecked. Only visible selections go to an editable draft on request. No scripts, actions or permissions. Use ordinary code fences for code examples.")
	return b.String()
}
