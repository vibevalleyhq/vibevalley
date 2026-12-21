package rich

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/genui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

const sliderLine = `<Slider label="Workers" bind="n" min="1" max="6" initial="3"/>` + "\n"

func TestInteractiveAnswerStreaming(t *testing.T) {
	const (
		first = "```ui\n" + sliderLine + `<Metric label="Minutes" value="2+2*ceil(12/n)"/>` + "\n"
		more  = `<Metric label="Usage" value="24+2*n"/>` + "\n"
	)
	stage := myui.NewSignal(0)
	engine := NewStreamDocEngine(true, true)
	var insert []genui.Selection
	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			i := stage.Get()
			msg := "Answer\n\n" + first
			if i > 0 {
				msg += more
			}
			if i > 1 {
				msg += "```\n\nDone"
			}
			if i == 3 {
				msg = "Edited" + msg
			}
			VvMarkdown(design.LightPalette, VvMarkdownProps{
				Source:             msg,
				Streaming:          i < 2,
				Width:              320,
				Mentions:           true,
				AllowInteractiveUI: true,
				StreamEngine:       engine,
				OnInsertSelection:  func(items []genui.Selection) { insert = items },
			})
		})
	}, 360, 900)
	defer tester.Close()
	if !tester.HasExactText("10") {
		t.Fatal(tester.Texts())
	}
	if err := tester.Click("+"); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 2; i++ {
		stage.Set(i)
		tester.Frame()
		if !tester.HasExactText("8") || !tester.HasExactText("32") || len(insert) > 0 {
			t.Fatalf("stage %d: %v", i, tester.Texts())
		}
		if i == 1 && tester.HasText(locales.ChatAddSelection()) {
			t.Fatal("premature action")
		}
	}
	if err := tester.Click(locales.ChatAddSelection()); err != nil {
		t.Fatal(err, tester.Texts())
	}
	if len(insert) != 1 || insert[0] != (genui.Selection{Label: "Workers", Value: "4"}) {
		t.Fatal(insert)
	}
	stage.Set(3)
	tester.Frame()
	if !tester.HasExactText("10") {
		t.Fatal("rewrite kept stale edits", tester.Texts())
	}
	if len(tester.Untracked())+len(tester.StaticEffects())+len(tester.OwnedWrites()) > 0 {
		t.Fatal(tester.Untracked(), tester.StaticEffects(), tester.OwnedWrites())
	}
}

func TestInteractiveAnswerScopeAndFailures(t *testing.T) {
	for _, tc := range []struct {
		name, src     string
		allow, action bool
		expectSlider  bool
	}{
		{"unclosed", "```ui\n" + sliderLine, true, true, true},
		{"invalid", "```ui\n" + sliderLine + "<Action/>\n```", true, true, true},
		{"disabled", "```ui\n" + sliderLine + "```", false, true, false},
		{"read-only interactive without insert callback", "```ui\n" + sliderLine + "```", true, false, true},
		{"quoted", "> ```ui\n> " + sliderLine + "> ```", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := VvMarkdownProps{Source: tc.src, Width: 360, AllowInteractiveUI: tc.allow}
			if tc.action {
				opts.OnInsertSelection = func([]genui.Selection) { t.Fatal("unexpected insertion") }
			}
			tester := myui.NewTester(func() { VvMarkdown(design.DarkPalette, opts) }, 400, 800)
			defer tester.Close()
			if tester.HasText(locales.ChatAddSelection()) {
				t.Fatal(tester.Texts())
			}
			if (tc.name == "unclosed" || tc.name == "invalid") != tester.HasText(locales.ChatAnswerIncomplete()) {
				t.Fatal(tester.Texts())
			}
			_, hasSlider := tester.AccessByRole(myui.RoleSlider, "Workers")
			if hasSlider != tc.expectSlider {
				t.Fatalf("case %s: hasSlider=%v, want %v (texts=%v)", tc.name, hasSlider, tc.expectSlider, tester.Texts())
			}
		})
	}
}

func TestAnswerBlocksAcrossAttachments(t *testing.T) {
	engine := NewStreamDocEngine(false, true)
	block := "```ui\n" + sliderLine + "```\n"
	msg := block + "\n![attachment](/api/v1/attachment/file1)\n\n" + block
	render := func() {
		VvMarkdown(design.LightPalette, VvMarkdownProps{Source: msg, Width: 390, AllowInteractiveUI: true, StreamEngine: engine, OnInsertSelection: func([]genui.Selection) {}})
	}
	tester := myui.NewTester(render, 420, 990)
	if err := tester.Click("+"); err != nil {
		t.Fatal(err)
	}
	tester.Close()
	tester = myui.NewTester(render, 420, 990)
	defer tester.Close()
	if !tester.HasExactText("3") || !tester.HasExactText("4") {
		t.Fatal(tester.Texts())
	}
}

func TestRetainedInteractiveRewrite(t *testing.T) {
	const first = "```ui\n" + sliderLine + "```\n"
	src := myui.NewSignal(first)
	tester := myui.NewTester(func() {
		VvStreamingMarkdown(design.LightPalette, src, VvMarkdownProps{Width: 360, Streaming: true, AllowInteractiveUI: true, OnInsertSelection: func([]genui.Selection) {}})
	}, 420, 800)
	defer tester.Close()
	if err := tester.Click("+"); err != nil {
		t.Fatal(err)
	}
	src.Set(first + "more")
	tester.Frame()
	if !tester.HasExactText("4") {
		t.Fatal(tester.Texts())
	}
	src.Set("```ui\n" + `<Slider label="Threads" bind="n" initial="3"/>` + "\n```\nmore")
	tester.Frame()
	if !tester.HasExactText("Threads") || !tester.HasExactText("3") {
		t.Fatal(tester.Texts())
	}
}

func TestInteractiveAnswerComparison(t *testing.T) {
	const block = `<Tabs>
<Tab label="Plan">
<Grid columns="2">
<Slider label="Workers" bind="n" initial="3"/>
<Select label="Mode" bind="mode" options="Fast|Safe"/>
</Grid>
<Chart label="Time" categories="Base|Tuned" values="21|24/n" bind="pick"/>
<Table columns="Plan|Minutes">
<Row cells="=pick|=24/n+10"/>
</Table>
</Tab>
<Tab label="Review">
<Diff label="Build" bind="build" before="a" after="b"/>
<Diff label="Tests" bind="tests" before="c" after="d"/>
</Tab>
</Tabs>`
	var got []genui.Selection
	tester := myui.NewTester(func() {
		VvMarkdown(design.LightPalette, VvMarkdownProps{Source: "```ui\n" + block + "\n```", Width: 380, AllowInteractiveUI: true, OnInsertSelection: func(fields []genui.Selection) { got = fields }})
	}, 400, 1040)
	defer tester.Close()
	click := func(name string) {
		t.Helper()
		if err := tester.Click(name); err != nil {
			t.Fatal(name, err, tester.Texts())
		}
	}
	click("+")
	click("Tuned")
	if !tester.HasExactText("16") || !tester.HasExactText("6") {
		t.Fatal(tester.Texts())
	}
	click("Review")
	if tester.HasText(locales.ChatAddSelection()) || tester.HasExactText("Workers") {
		t.Fatal(tester.Texts())
	}
	click("Tests")
	click(locales.ChatAddSelection())
	if len(got) != 1 || got[0] != (genui.Selection{Label: "Tests", Value: locales.ChatAnswerSelected()}) {
		t.Fatal(got)
	}
	click("Plan")
	click(locales.ChatAddSelection())
	if len(got) != 3 || got[0].Value != "4" || got[1].Value != "Fast" || got[2].Value != "Tuned" {
		t.Fatal(got)
	}
	click("Review")
	click("Tests")
	if tester.HasText(locales.ChatAddSelection()) {
		t.Fatal(tester.Texts())
	}
	if len(tester.Untracked())+len(tester.StaticEffects())+len(tester.OwnedWrites()) > 0 {
		t.Fatal(tester.Untracked(), tester.StaticEffects(), tester.OwnedWrites())
	}
}

func TestInteractiveAnswerLayout(t *testing.T) {
	const src = `<Grid columns="2">
<Metric label="Left" value="10"/>
<Metric label="Right" value="20"/>
</Grid>
<Chart label="Change" bind="pick" categories="Loss|Gain" values="-10|20"/>`
	for _, width := range []float32{320, 640} {
		tester := myui.NewTester(func() {
			VvMarkdown(design.DarkPalette, VvMarkdownProps{Source: "```ui\n" + src + "\n```", Width: width, AllowInteractiveUI: true, OnInsertSelection: func([]genui.Selection) {}})
		}, width+20, 720)
		left, hasLeft := tester.Find("Left")
		right, hasRight := tester.Find("Right")
		label, hasLabel := tester.Find("Loss")
		value, hasValue := tester.Find("-10")
		if !hasLeft || !hasRight || (width == 320 && right.Y <= left.Y) || (width == 640 && right.X <= left.X) {
			t.Errorf("grid at %v: left=%+v right=%+v", width, left, right)
		}
		if !hasLabel || !hasValue || value.X+value.W-label.X < width/2 {
			t.Errorf("chart at %v: label=%+v value=%+v", width, label, value)
		}
		tester.Close()
	}
}

func TestStreamingMarkdownSliderDragSurvivesChunkArrivalAndFenceClosure(t *testing.T) {
	eng := NewStreamDocEngine(true, true)
	const chunk1 = "Lead paragraph.\n\n```ui\n" +
		`<Slider label="Workers" bind="n" min="1" max="6" step="1" initial="2"/>` + "\n"
	const chunk2 = chunk1 + `<Metric label="Minutes" value="2+2*ceil(12/n)"/>` + "\n"
	const chunk3 = chunk2 + "```\n\nClosing summary."

	srcSig := myui.NewSignal(chunk1)
	streamingSig := myui.NewSignal(true)
	var inserted []genui.Selection

	tt := myui.NewTester(func() {
		VvStreamingMarkdown(design.LightPalette, srcSig, VvMarkdownProps{
			Width:              420,
			Streaming:          true,
			StreamingSig:       streamingSig,
			AllowInteractiveUI: true,
			StreamEngine:       eng,
			OnInsertSelection:  func(fields []genui.Selection) { inserted = fields },
		})
	}, 460, 800)
	defer tt.Close()
	tt.Frame()

	sliderInfo, ok := tt.AccessByRole(myui.RoleSlider, "Workers")
	if !ok {
		t.Fatalf("missing RoleSlider 'Workers' during Chunk 1: %+v", tt.AccessAll())
	}
	r := sliderInfo.Bounds
	midY := r.Y + r.H*0.5

	// Press and drag partway during Chunk 1 while ```ui fence is STILL OPEN.
	tt.Press(myui.Point{X: r.X + r.W*0.2, Y: midY}, 0)
	tt.MoveTo(myui.Point{X: r.X + r.W*0.4, Y: midY})
	tt.Frame()

	// Stream Chunk 2 (appends Metric inside the open ```ui fence) mid-drag!
	srcSig.Set(chunk2)
	tt.Frame()
	if !tt.HasText("Minutes") {
		t.Fatalf("expected Minutes metric to render mid-drag, got %v", tt.Texts())
	}

	// Continue the SAME drag, then close the ```ui fence and end streaming mid-drag!
	tt.MoveTo(myui.Point{X: r.X + r.W*0.8, Y: midY})
	tt.Frame()
	srcSig.Set(chunk3)
	streamingSig.Set(false)
	tt.Frame()

	// Finish the drag at max (6 workers -> 6 minutes) and release.
	tt.MoveTo(myui.Point{X: r.X + r.W*0.98, Y: midY})
	tt.Release(myui.Point{X: r.X + r.W*0.98, Y: midY})
	tt.Frame()

	if !tt.HasExactText("6") || !tt.HasText("Closing summary.") || !tt.HasText(locales.ChatAddSelection()) {
		t.Fatalf("expected uninterrupted drag through fence closure to reach 6 + summary + button, got %v", tt.Texts())
	}
	if err := tt.Click(locales.ChatAddSelection()); err != nil {
		t.Fatalf("click add selection: %v", err)
	}
	if len(inserted) != 1 || inserted[0] != (genui.Selection{Label: "Workers", Value: "6"}) {
		t.Fatalf("expected inserted Workers=6, got %+v", inserted)
	}
	if len(tt.Untracked())+len(tt.StaticEffects())+len(tt.OwnedWrites()) > 0 {
		t.Fatalf("hygiene violations: untracked=%v static=%v owned=%v", tt.Untracked(), tt.StaticEffects(), tt.OwnedWrites())
	}
}

func TestStreamingRetainedToSettledMarkdownPreservesAnswerSlotEdits(t *testing.T) {
	eng := NewStreamDocEngine(true, true)
	const full = "Lead paragraph before UI.\n\nSecond paragraph.\n\n```ui\n" +
		`<Slider label="Workers" bind="n" min="1" max="6" initial="3"/>` + "\n" +
		`<Metric label="Minutes" value="2+2*ceil(12/n)"/>` + "\n```\n\nClosing note."

	srcSig := myui.NewSignal(full)
	t1 := myui.NewTester(func() {
		VvStreamingMarkdown(design.LightPalette, srcSig, VvMarkdownProps{
			Width:              380,
			Streaming:          true,
			AllowInteractiveUI: true,
			StreamEngine:       eng,
			OnInsertSelection:  func([]genui.Selection) {},
		})
	}, 420, 800)
	t1.Frame()
	if err := t1.Click("+"); err != nil {
		t1.Close()
		t.Fatalf("click + in VvStreamingMarkdown: %v", err)
	}
	t1.Frame()
	if !t1.HasExactText("8") {
		t1.Close()
		t.Fatalf("expected Minutes=8 after edit in VvStreamingMarkdown, got %v", t1.Texts())
	}
	t1.Close()

	t2 := myui.NewTester(func() {
		VvMarkdown(design.LightPalette, VvMarkdownProps{
			Source:             full,
			Streaming:          false,
			Width:              380,
			AllowInteractiveUI: true,
			StreamEngine:       eng,
			OnInsertSelection:  func([]genui.Selection) {},
		})
	}, 420, 800)
	defer t2.Close()
	t2.Frame()
	if !t2.HasExactText("4") || !t2.HasExactText("8") {
		t.Fatalf("expected settled VvMarkdown to retain Workers=4 / Minutes=8 across slot handoff, got %v", t2.Texts())
	}
	if len(t2.Untracked())+len(t2.StaticEffects())+len(t2.OwnedWrites()) > 0 {
		t.Fatalf("hygiene violations: untracked=%v static=%v owned=%v", t2.Untracked(), t2.StaticEffects(), t2.OwnedWrites())
	}
}
