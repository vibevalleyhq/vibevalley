package genui

import (
	"strings"
	"testing"
)

func TestComponentStreamKeepsEditsAcrossByteSplits(t *testing.T) {
	const first = `<Slider label="并行数" bind="n" min="1" max="6" initial="3"/>` + "\n"
	const rest = `<Metric label="分钟" value="2+2*ceil(12/n)"/>
<Switch label="缓存" bind="cache" initial="true"/>
<Select label="套餐" bind="plan" options="Basic|Pro" initial="Pro"/>
<Progress label="容量" value="n" max="6"/>`
	var stream ComponentStream
	rt := NewRuntime()
	for i := 0; i < len(first+rest); i++ {
		if i == len(first) {
			if rt.ResolveTree().Root == nil {
				t.Fatal("missing first control")
			}
			if _, err := rt.SetState("n", MustNumberValue(4)); err != nil {
				t.Fatal(err)
			}
		}
		if err := stream.Push(rt, (first + rest)[i:i+1], i == len(first+rest)-1); err != nil {
			t.Fatal(err)
		}
	}
	doc, err := rt.TryResolveTree()
	if err != nil || !doc.IsComplete || len(doc.Root.Kind.Children) != 5 {
		t.Fatalf("resolve: %+v %v", doc, err)
	}
	nodes := doc.Root.Kind.Children
	if nodes[1].Kind.ValueText != "8" || !nodes[2].Kind.Checked || nodes[3].Kind.Selected != "Pro" || nodes[4].Kind.Ratio != 4.0/6 {
		t.Fatalf("unexpected nodes %+v", nodes)
	}
}

func TestComponentStreamRejectsInvalidInput(t *testing.T) {
	for _, input := range []string{
		`<Slider label="x" bind="foo" initial="NaN"/>`,
		`<Slider label="x" bind="foo" step="0"/>`,
		`<Metric label="x" value="missing+2"/>`,
		`<Metric label="x" value="("/>`,
		`<Metric label="x" value="1" onClick="go"/>`,
		`<Switch label="x" label="y" bind="n"/>`,
		`<Switch label="x" bind="n"/><Slider label="y" bind="z"/>`,
		`<Switch label="x" bind="n"/>` + "\n" + `<Slider label="y" bind="n"/>`,
		`<Select label="x" bind="n" options="a|@file"/>`,
		`<Select label="x" bind="n" options="a|a"/>`,
		`<Execute label="run"/>`, `<Metric label="x"`, strings.Repeat("x", 4097), strings.Repeat("\n", maxInterfaceBytes+1),
		strings.Repeat(`<Metric label="x" value="2"/>`+"\n", 65),
	} {
		rt := NewRuntime()
		var stream ComponentStream
		if err := stream.Push(rt, input, true); err == nil || rt.Doc().Complete {
			t.Errorf("accepted %.100q", input)
		}
	}
}

func TestComponentLayouts(t *testing.T) {
	const src = `<Slider label="Workers" bind="n" initial="3"/>
<Tabs>
<Tab label="Compare">
<Grid columns="2">
<Metric label="Minutes" value="24/n"/>
<Metric label="Usage" value="2*n"/>
</Grid>
<Chart label="Minutes" categories="Baseline|Selected" values="12|24/n" bind="pick"/>
<Table columns="Plan|Minutes">
<Row cells="Baseline|12"/>
<Row cells="Selected|=24/n"/>
</Table>
</Tab>
<Tab label="Review">
<Diff label="limit" bind="ok" before="x = 2" after="x = 4"/>
</Tab>
</Tabs>`
	rt := NewRuntime()
	var s ComponentStream
	for i := range len(src) {
		if err := s.Push(rt, src[i:i+1], i == len(src)-1); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := rt.SetState("n", MustNumberValue(4)); err != nil {
		t.Fatal(err)
	}
	doc := rt.ResolveTree()
	if !doc.IsComplete || len(doc.Diagnostics) > 0 {
		t.Fatal(doc.Diagnostics)
	}
	tabs := doc.Root.Kind.Children[1].Kind.Tabs
	a := tabs[0].Children
	c := a[1].Kind
	d := tabs[1].Children[0].Kind
	if c.Kind != KindChartChoice || c.Chart == nil || c.Chart.Selected != "Baseline" || c.Chart.Values[1] != 6 {
		t.Fatalf("unexpected chart choice: %+v", c)
	}
	if d.Kind != KindDiff || d.Diff == nil || d.Diff.Checked || d.Diff.After != "x = 4" {
		t.Fatalf("unexpected diff choice: %+v", d)
	}
	if a[0].Kind.Children[0].Kind.ValueText != "6" || a[2].Kind.TableRows[1].Cells[1] != "6" {
		t.Fatalf("unexpected grid/table: %+v", a)
	}
}

func TestComponentStructureRejected(t *testing.T) {
	for _, src := range []string{
		"<Tabs>\n</Tabs>",
		"<Tabs>\n" + `<Metric label="x" value="3"/>`,
		"<Tabs>\n" + `<Tab label="A">` + "\n</Tab>\n</Tabs>",
		`<Grid columns="2">
<Metric label="x" value="1"/>`,
		`<Grid columns="2">
<Metric label="x" value="1"/>
</Tab>`,
		`<Tab label="A">`,
		`<Grid columns="12">`,
		`<Table columns="A|B">
<Row cells="a|=unknown"/>
</Table>`,
		`<Table columns="A|B">
<Row cells="a|b|c"/>
</Table>`,
		`<Row cells="A|B"/>`,
		`<Chart label="X" categories="A|B" values="1" bind="x"/>`,
		`<Chart label="X" categories="A|@file" values="1|2" bind="x"/>`,
		`<Chart label="X" categories="A|B" values="1|missing" bind="x"/>`,
		`<Diff label="x" bind="d" before="1" after="2" initial="true"/>`,
		`<Diff label="x" bind="d" before="1" after="2" path="f"/>`,
		`<Diff label="x" bind="d" before="1" after="1"/>`,
	} {
		rt := NewRuntime()
		var stream ComponentStream
		if err := stream.Push(rt, src, true); err == nil || rt.IsComplete() {
			t.Errorf("accepted %q", src)
		}
	}
}

func TestComponentDiffLiteral(t *testing.T) {
	rt := NewRuntime()
	var stream ComponentStream
	if err := stream.Push(rt, `<Diff label="Vars" bind="patch" before="${PATH}&#10;@a" after="&lt;x&gt;"/>`, true); err != nil {
		t.Fatal(err)
	}
	doc := rt.ResolveTree()
	diff := doc.Root.Kind.Children[0].Kind.Diff
	if len(doc.Diagnostics) != 0 || diff == nil || diff.Before != "${PATH}\n@a" || diff.After != "<x>" {
		t.Fatal(diff, doc.Diagnostics)
	}
}

func TestComponentStreamTabEdits(t *testing.T) {
	rt := NewRuntime()
	var stream ComponentStream
	const start = `<Tabs>
<Tab label="A">
<Metric label="m" value="2"/>
</Tab>
<Tab label="B">
<Diff label="Preview" bind="b" before="x" after="y"/>
`
	if err := stream.Push(rt, start, false); err != nil {
		t.Fatal(err)
	}
	tabs := rt.ResolveTree().Root.Kind.Children[0].Kind
	if _, err := rt.SetState(tabs.Bind, TextValue(tabs.Tabs[1].ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.SetState("b", BoolValue(true)); err != nil {
		t.Fatal(err)
	}
	if err := stream.Push(rt, `</Tab>
<Tab label="C">
<Metric label="m" value="5"/>
</Tab>
</Tabs>`, true); err != nil {
		t.Fatal(err)
	}
	final := rt.ResolveTree().Root.Kind.Children[0].Kind
	if len(final.Tabs) != 3 || !final.Tabs[1].Active || !final.Tabs[1].Children[0].Kind.Diff.Checked {
		t.Fatal(final)
	}
}

func TestComponentFormulaPrefixToleranceAndSliderUnit(t *testing.T) {
	const src = `<Slider label="Workers" bind="n" min="1" max="8" step="1" initial="4" unit="cores"/>
<Metric label="Minutes" value="=2+2*ceil(12/n)"/>
<Progress label="Load" value="=n" max="8"/>
<Chart label="Cost" bind="tier" categories="Base|Fast" values="=10|=24/n"/>`
	rt := NewRuntime()
	var stream ComponentStream
	if err := stream.Push(rt, src, true); err != nil {
		t.Fatalf("Push failed: %v", err)
	}
	doc := rt.ResolveTree()
	if !doc.IsComplete || len(doc.Diagnostics) > 0 {
		t.Fatalf("unexpected diagnostics: %+v", doc.Diagnostics)
	}
	kids := doc.Root.Kind.Children
	if kids[0].Kind.Unit != "cores" {
		t.Fatalf("expected slider unit=cores, got %q", kids[0].Kind.Unit)
	}
	if kids[1].Kind.ValueText != "8" {
		t.Fatalf("expected metric=8, got %q", kids[1].Kind.ValueText)
	}
	if kids[2].Kind.Ratio != 0.5 {
		t.Fatalf("expected progress ratio=0.5, got %v", kids[2].Kind.Ratio)
	}
	if kids[3].Kind.Chart == nil || kids[3].Kind.Chart.Values[1] != 6 {
		t.Fatalf("expected chart value=6, got %+v", kids[3].Kind.Chart)
	}
}

func TestInteractivePromptMatchesCatalogAndCompiles(t *testing.T) {
	prompt := InteractivePrompt()
	for _, spec := range intComponentCatalog() {
		if !strings.Contains(prompt, spec.Tag) {
			t.Fatalf("InteractivePrompt() missing catalog tag %q", spec.Tag)
		}
	}
	_, tail, ok := strings.Cut(prompt, "```ui\n")
	example, _, closed := strings.Cut(tail, "```")
	if !ok || !closed {
		t.Fatalf("InteractivePrompt() missing fenced ui example")
	}
	rt := NewRuntime()
	var stream ComponentStream
	if err := stream.Push(rt, example, true); err != nil {
		t.Fatalf("InteractivePrompt() example failed to compile: %v", err)
	}
	doc, err := rt.TryResolveTree()
	if err != nil || !doc.IsComplete || doc.Root == nil || len(doc.Root.Kind.Children) != 3 {
		t.Fatalf("unexpected resolved example doc: %+v err=%v", doc, err)
	}
}
