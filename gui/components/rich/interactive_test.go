package rich

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

const modernWorkersHeader = `export default function Sizing() {
  const [n, setN] = useState(3);
  return (
    <Card title="Workers Plan">
      <Slider label="Workers" value={n} min={1} max={6} step={1} onChange={setN} />
`

func TestInteractiveAnswerStreamingAndComposerSelection(t *testing.T) {
	const (
		chunk1 = "```ui\n" + modernWorkersHeader + `      <Metric label="Minutes" value={String(2 + 2 * Math.ceil(12 / n))} />` + "\n"
		chunk2 = `      <Metric label="Usage" value={String(24 + 2 * n)} />` + "\n    </Card>\n  );\n}\n"
	)
	stage := myui.NewSignal(0)
	engine := NewStreamDocEngine(true, true)
	var insert []Selection

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			i := stage.Get()
			msg := "Answer\n\n" + chunk1
			if i > 0 {
				msg += chunk2
			}
			if i > 1 {
				msg += "```\n\nDone"
			}
			if i == 3 {
				msg = "Edited\n\n```ui\nexport default function Other() { const [k, setK] = useState(5); return <Card><Metric label=\"Reset\" value={String(k * 2)} /></Card>; }\n```"
			}
			VvMarkdown(design.LightPalette, VvMarkdownProps{
				Source:             msg,
				Streaming:          i < 2,
				Width:              320,
				Mentions:           true,
				AllowInteractiveUI: true,
				StreamEngine:       engine,
				OnInsertSelection:  func(items []Selection) { insert = items },
			})
		})
	}, 360, 900)
	defer tester.Close()
	tester.Frame()

	if !tester.HasExactText("10") {
		t.Fatal(tester.Texts())
	}

	// Move slider from 3 -> 4 via keyboard arrow while streaming is still open!
	sliderInfo, ok := tester.AccessByRole(myui.RoleSlider, "Workers")
	if !ok {
		t.Fatalf("missing Workers slider: %+v", tester.AccessAll())
	}
	sr := sliderInfo.Bounds
	tester.ClickAt(myui.Point{X: sr.X + sr.W*0.4, Y: sr.Y + sr.H*0.5})
	tester.Frame()
	tester.Key(0, myui.KeyRight)
	tester.Frame()

	for i := 1; i <= 2; i++ {
		stage.Set(i)
		tester.Frame()
		if !tester.HasExactText("8") || !tester.HasExactText("32") || len(insert) > 0 {
			t.Fatalf("stage %d: %v", i, tester.Texts())
		}
		if i == 1 && tester.HasText(locales.ChatAddSelection()) {
			t.Fatal("premature Add Selection button before fence closed")
		}
	}
	if err := tester.Click(locales.ChatAddSelection()); err != nil {
		t.Fatal(err, tester.Texts())
	}
	if len(insert) != 1 || insert[0] != (Selection{Label: "Workers", Value: "4"}) {
		t.Fatal(insert)
	}
	stage.Set(3)
	tester.Frame()
	if !tester.HasExactText("10") {
		t.Fatal("rewrite failed to reset stale session state", tester.Texts())
	}
	if len(tester.Untracked())+len(tester.StaticEffects())+len(tester.OwnedWrites()) > 0 {
		t.Fatal(tester.Untracked(), tester.StaticEffects(), tester.OwnedWrites())
	}
}

func TestInteractiveAnswerScopeAndFailures(t *testing.T) {
	validBody := "export default function Demo() { const [n, setN] = useState(3); return <Slider label=\"Workers\" value={n} min={1} max={6} step={1} onChange={setN} />; }\n"
	for _, tc := range []struct {
		name, src     string
		allow, action bool
		expectSlider  bool
		expectWarn    bool
	}{
		{"unclosed", "```ui\n" + validBody, true, true, true, true},
		{"security_fault", "```ui\nimport fs from \"node:fs\";\n" + validBody + "```", true, true, false, true},
		{"disabled", "```ui\n" + validBody + "```", false, true, false, false},
		{"read_only_without_insert", "```ui\n" + validBody + "```", true, false, true, false},
		{"quoted", "> ```ui\n> " + validBody + "> ```", true, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := VvMarkdownProps{Source: tc.src, Width: 360, AllowInteractiveUI: tc.allow}
			if tc.action {
				opts.OnInsertSelection = func([]Selection) { t.Fatal("unexpected insertion") }
			}
			tester := myui.NewTester(func() { VvMarkdown(design.DarkPalette, opts) }, 400, 800)
			defer tester.Close()
			tester.Frame()
			if tester.HasText(locales.ChatAddSelection()) && tc.expectWarn {
				t.Fatal(tester.Texts())
			}
			if tc.expectWarn != tester.HasText(locales.ChatAnswerIncomplete()) {
				t.Fatalf("case %s: warn=%v want=%v texts=%v", tc.name, tester.HasText(locales.ChatAnswerIncomplete()), tc.expectWarn, tester.Texts())
			}
			_, hasSlider := tester.AccessByRole(myui.RoleSlider, "Workers")
			if hasSlider != tc.expectSlider {
				t.Fatalf("case %s: hasSlider=%v want=%v texts=%v", tc.name, hasSlider, tc.expectSlider, tester.Texts())
			}
		})
	}
}

func TestStreamingMarkdownSliderDragSurvivesChunkArrivalAndFenceClosure(t *testing.T) {
	eng := NewStreamDocEngine(true, true)
	const chunk1 = "Lead paragraph.\n\n```ui\n" +
		"export default function Sizer() {\n" +
		"  const [n, setN] = useState(2);\n" +
		"  return (\n" +
		"    <Card>\n" +
		"      <Slider label=\"Workers\" value={n} min={1} max={6} step={1} onChange={setN} />\n"
	const chunk2 = chunk1 +
		"      <Metric label=\"Minutes\" value={String(2 + 2 * Math.ceil(12 / n))} />\n" +
		"    </Card>\n  );\n}\n"
	const chunk3 = chunk2 + "```\n\nClosing summary."

	srcSig := myui.NewSignal(chunk1)
	streamingSig := myui.NewSignal(true)
	var inserted []Selection

	tt := myui.NewTester(func() {
		VvStreamingMarkdown(design.LightPalette, srcSig, VvMarkdownProps{
			Width:              420,
			Streaming:          true,
			StreamingSig:       streamingSig,
			AllowInteractiveUI: true,
			StreamEngine:       eng,
			OnInsertSelection:  func(fields []Selection) { inserted = fields },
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

	tt.Press(myui.Point{X: r.X + r.W*0.2, Y: midY}, 0)
	tt.MoveTo(myui.Point{X: r.X + r.W*0.4, Y: midY})
	tt.Frame()

	srcSig.Set(chunk2)
	tt.Frame()
	if !tt.HasText("Minutes") {
		t.Fatalf("expected Minutes metric to render mid-drag, got %v", tt.Texts())
	}

	tt.MoveTo(myui.Point{X: r.X + r.W*0.8, Y: midY})
	tt.Frame()
	srcSig.Set(chunk3)
	streamingSig.Set(false)
	tt.Frame()

	tt.MoveTo(myui.Point{X: r.X + r.W*0.98, Y: midY})
	tt.Release(myui.Point{X: r.X + r.W*0.98, Y: midY})
	tt.Frame()

	if !tt.HasExactText("6") || !tt.HasText("Closing summary.") || !tt.HasText(locales.ChatAddSelection()) {
		t.Fatalf("expected uninterrupted drag through fence closure to reach 6 + summary + button, got %v", tt.Texts())
	}
	if err := tt.Click(locales.ChatAddSelection()); err != nil {
		t.Fatalf("click add selection: %v", err)
	}
	if len(inserted) != 1 || inserted[0] != (Selection{Label: "Workers", Value: "6"}) {
		t.Fatalf("expected inserted Workers=6, got %+v", inserted)
	}
	if len(tt.Untracked())+len(tt.StaticEffects())+len(tt.OwnedWrites()) > 0 {
		t.Fatalf("hygiene violations: untracked=%v static=%v owned=%v", tt.Untracked(), tt.StaticEffects(), tt.OwnedWrites())
	}
}
