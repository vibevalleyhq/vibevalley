package genui

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

func TestInteractiveAllComponentsAndSelection(t *testing.T) {
	p := design.DarkPalette
	sess := NewSession()
	const spec = `<Slider label="Workers" bind="n" min="1" max="6" step="1" initial="3" unit="cores"/>
<Metric label="Minutes" value="2+2*ceil(12/n)"/>
<Progress label="Capacity" value="n" max="6"/>
<Select label="Mode" bind="mode" options="Basic|Pro" initial="Pro"/>
<Tabs>
<Tab label="Compare">
<Chart label="Plan" bind="plan" categories="Serial|Parallel" values="26|2+2*ceil(12/n)"/>
<Table columns="Choice|Workers">
<Row cells="=plan|=n"/>
</Table>
</Tab>
<Tab label="Review">
<Diff label="Enable Cache" bind="cache" before="cache: false" after="cache: true"/>
</Tab>
</Tabs>`

	var got []Selection
	tt := myui.NewTester(func() {
		Render(p, Props{
			Session:           sess,
			Spec:              spec,
			Streaming:         false,
			Width:             560,
			OnInsertSelection: func(sel []Selection) { got = sel },
		})
	}, 600, 960)
	defer tt.Close()
	tt.Frame()

	if !tt.HasExactText("3 cores") || !tt.HasExactText("10") || !tt.HasText("Serial") {
		t.Fatalf("unexpected initial render: %v", tt.Texts())
	}

	if err := tt.Click("+"); err != nil {
		t.Fatalf("click +: %v", err)
	}
	if err := tt.Click("Basic"); err != nil {
		t.Fatalf("click Basic: %v", err)
	}
	if err := tt.Click("Parallel"); err != nil {
		t.Fatalf("click Parallel: %v", err)
	}
	tt.Frame()
	if !tt.HasExactText("4 cores") || !tt.HasExactText("8") {
		t.Fatalf("expected reactive update to 4 cores / 8m, got %v", tt.Texts())
	}

	if err := tt.Click(locales.ChatAddSelection()); err != nil {
		t.Fatalf("click add selection: %v", err)
	}
	if len(got) != 3 || got[0] != (Selection{"Workers", "4"}) || got[1] != (Selection{"Mode", "Basic"}) || got[2] != (Selection{"Plan", "Parallel"}) {
		t.Fatalf("unexpected selections on Compare tab: %+v", got)
	}

	if err := tt.Click("Review"); err != nil {
		t.Fatalf("click Review tab: %v", err)
	}
	if err := tt.Click("Enable Cache"); err != nil {
		t.Fatalf("click Diff checkbox: %v", err)
	}
	if err := tt.Click(locales.ChatAddSelection()); err != nil {
		t.Fatalf("click add selection on Review tab: %v", err)
	}
	if len(got) != 3 || got[2] != (Selection{"Enable Cache", locales.ChatAnswerSelected()}) {
		t.Fatalf("unexpected selections on Review tab: %+v", got)
	}

	if len(tt.Untracked())+len(tt.StaticEffects())+len(tt.OwnedWrites()) > 0 {
		t.Fatalf("hygiene violations: untracked=%v static=%v owned=%v", tt.Untracked(), tt.StaticEffects(), tt.OwnedWrites())
	}
}

func TestComponentsSliderDragAndKeyboardFocusPreserved(t *testing.T) {
	p := design.LightPalette
	sess := NewSession()
	const spec = `<Slider label="Workers" bind="n" min="1" max="6" step="1" initial="2" unit="cores"/>
<Metric label="Minutes" value="=2+2*ceil(12/n)"/>
<Switch label="Cache" bind="cache" initial="false"/>`

	tt := myui.NewTester(func() {
		Render(p, Props{
			Session:           sess,
			Spec:              spec,
			Streaming:         false,
			Width:             460,
			OnInsertSelection: func([]Selection) {},
		})
	}, 500, 500)
	defer tt.Close()
	tt.Frame()

	if !tt.HasExactText("2 cores") || !tt.HasExactText("14") {
		t.Fatalf("unexpected initial texts: %v", tt.Texts())
	}

	sliderInfo, ok := tt.AccessByRole(myui.RoleSlider, "Workers")
	if !ok {
		t.Fatalf("missing RoleSlider 'Workers' in access tree: %+v", tt.AccessAll())
	}
	sliderRect := sliderInfo.Bounds
	midY := sliderRect.Y + sliderRect.H*0.5

	tt.ClickAt(myui.Point{X: sliderRect.X + sliderRect.W*0.2, Y: midY})
	tt.Frame()
	tt.Key(0, myui.KeyRight)
	tt.Frame()
	if !tt.HasExactText("3 cores") || !tt.HasExactText("10") {
		t.Fatalf("expected n=3 (10m) after first KeyRight, got %v", tt.Texts())
	}
	tt.Key(0, myui.KeyRight)
	tt.Frame()
	if !tt.HasExactText("4 cores") || !tt.HasExactText("8") {
		t.Fatalf("expected n=4 (8m) after second KeyRight (proving focus stayed intact!), got %v", tt.Texts())
	}

	tt.Press(myui.Point{X: sliderRect.X + sliderRect.W*0.6, Y: midY}, 0)
	tt.MoveTo(myui.Point{X: sliderRect.X + sliderRect.W*0.8, Y: midY})
	tt.Frame()
	tt.MoveTo(myui.Point{X: sliderRect.X + sliderRect.W*0.98, Y: midY})
	tt.Release(myui.Point{X: sliderRect.X + sliderRect.W*0.98, Y: midY})
	tt.Frame()
	if !tt.HasExactText("6 cores") || !tt.HasExactText("6") {
		t.Fatalf("expected continuous slider drag to reach 6 cores (6m), got %v", tt.Texts())
	}

	switchInfo, ok := tt.AccessByRole(myui.RoleSwitch, "Cache")
	if !ok {
		t.Fatalf("missing RoleSwitch 'Cache' in access tree: %+v", tt.AccessAll())
	}
	tt.ClickAt(myui.Point{X: switchInfo.Bounds.X + switchInfo.Bounds.W*0.5, Y: switchInfo.Bounds.Y + switchInfo.Bounds.H*0.5})
	tt.Frame()
	if v, ok := sess.Runtime().State().Get("cache"); !ok || !v.Bool {
		t.Fatalf("expected cache=true after click, got (%+v, %v)", v, ok)
	}
	tt.Key(0, myui.KeySpace)
	tt.Frame()
	if v, ok := sess.Runtime().State().Get("cache"); !ok || v.Bool {
		t.Fatalf("expected cache=false after Space toggle (proving switch kept focus!), got (%+v, %v)", v, ok)
	}

	if len(tt.Untracked())+len(tt.StaticEffects())+len(tt.OwnedWrites()) > 0 {
		t.Fatalf("hygiene violations: untracked=%v static=%v owned=%v", tt.Untracked(), tt.StaticEffects(), tt.OwnedWrites())
	}
}

func TestSliderDragSurvivesMidStreamSiblingAppend(t *testing.T) {
	p := design.LightPalette
	sess := NewSession()
	const chunk1 = `<Slider label="Workers" bind="n" min="1" max="6" step="1" initial="2" unit="cores"/>` + "\n"
	const chunk2 = chunk1 + `<Metric label="Minutes" value="2+2*ceil(12/n)"/>` + "\n"
	const chunk3 = chunk2 + `<Progress label="Capacity" value="n" max="6"/>` + "\n"

	tt := myui.NewTester(func() {
		Render(p, Props{
			Session:           sess,
			Spec:              chunk1,
			Streaming:         true,
			Width:             460,
			OnInsertSelection: func([]Selection) {},
		})
	}, 500, 600)
	defer tt.Close()
	tt.Frame()

	sliderInfo, ok := tt.AccessByRole(myui.RoleSlider, "Workers")
	if !ok {
		t.Fatalf("missing RoleSlider 'Workers'")
	}
	r := sliderInfo.Bounds
	midY := r.Y + r.H*0.5

	// Begin continuous drag while chunk 1 is mounted.
	tt.Press(myui.Point{X: r.X + r.W*0.2, Y: midY}, 0)
	tt.MoveTo(myui.Point{X: r.X + r.W*0.4, Y: midY})
	tt.Frame()

	// Mid-drag: stream in Metric sibling via Session.Feed (zero remount of Slider!).
	if !sess.Feed(chunk2, true) {
		t.Fatalf("expected Feed(chunk2) to report change")
	}
	tt.Frame()
	if !tt.HasText("Minutes") {
		t.Fatalf("expected streamed Metric to appear mid-drag, got %v", tt.Texts())
	}

	// Continue the SAME drag after Metric mounted, then stream final Progress & complete!
	tt.MoveTo(myui.Point{X: r.X + r.W*0.8, Y: midY})
	tt.Frame()
	if !sess.Feed(chunk3, false) {
		t.Fatalf("expected Feed(chunk3, finish) to report change")
	}
	tt.Frame()

	// Finish drag at max (6 cores) -> proves pointer capture NEVER broke across two stream ticks!
	tt.MoveTo(myui.Point{X: r.X + r.W*0.98, Y: midY})
	tt.Release(myui.Point{X: r.X + r.W*0.98, Y: midY})
	tt.Frame()

	if !tt.HasExactText("6 cores") || !tt.HasExactText("6") || !tt.HasText("Capacity") || !tt.HasText(locales.ChatAddSelection()) {
		t.Fatalf("expected continuous mid-stream drag to reach 6 cores (6m) with Capacity & Add selection, got %v", tt.Texts())
	}
	if len(tt.Untracked())+len(tt.StaticEffects())+len(tt.OwnedWrites()) > 0 {
		t.Fatalf("hygiene violations: untracked=%v static=%v owned=%v", tt.Untracked(), tt.StaticEffects(), tt.OwnedWrites())
	}
}
