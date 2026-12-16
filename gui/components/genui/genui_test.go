package genui

import (
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	genuikit "vibevalley.dev/vibevalley/pkg/genui"
)

func TestVvGenUiStreamingInteractiveAndFallback(t *testing.T) {
	p := design.DarkPalette
	sess := NewSession()

	jsonl := strings.Join([]string{
		`{"op":"title","title":"Budget Planner","subtitle":"Live model"}`,
		`{"op":"state_init","state":{"rate":10,"tab":"overview","tier":"pro","rows":[{"k":"Status","v":"OK"}]}}`,
		`{"op":"set_node","node":{"id":"m1","kind":"metric","label":"Total","value":"=rate * 10"}}`,
		`{"op":"set_node","node":{"id":"s1","kind":"slider","bind":"rate","label":"Rate","min":0,"max":100,"step":5,"unit":"%"}}`,
		`{"op":"set_node","node":{"id":"sel1","kind":"select","bind":"tier","label":"Tier","options":[{"value":"free","label":"Free"},{"value":"pro","label":"Pro"}]}}`,
		`{"op":"set_node","node":{"id":"t1","kind":"table","columns":[{"key":"k","label":"Metric"},{"key":"v","label":"Value"}],"rows":"=rows"}}`,
		`{"op":"set_node","node":{"id":"ch1","kind":"chart","title":"Trend","source":{"mode":"reactive","chart_kind":"bar","categories":["Q1","Q2"],"series":[{"name":"Rev","values":"=[rate * 10, rate * 20]"}]}}}`,
		`{"op":"set_node","node":{"id":"tabs1","kind":"tabs","bind":"tab","tabs":[{"id":"overview","label":"Overview","children":["m1","ch1"]},{"id":"details","label":"Details","children":["t1"]}]}}`,
		`{"op":"set_node","root":true,"node":{"id":"root","kind":"stack","direction":"vertical","gap":8,"children":["tabs1","s1","sel1"]}}`,
		`{"op":"done"}`,
	}, "\n")

	before, _, _ := strings.Cut(jsonl, `{"op":"set_node","node":{"id":"sel1"`)
	if !sess.Sync(before, true, nil) {
		t.Fatalf("expected streaming chunk Sync to report change")
	}
	if r := sess.Resolve().Root; r == nil || r.ID != "m1" {
		t.Fatalf("expected progressive first node m1 while streaming, got %+v", r)
	}

	var actions []ActionEvent
	tester := myui.NewTester(func() {
		Render(p, Props{
			Session:   sess,
			Spec:      jsonl,
			Streaming: false,
			Width:     600,
			OnAction: func(ev ActionEvent) {
				actions = append(actions, ev)
			},
		})
	}, 640, 960)
	defer tester.Close()

	if !tester.HasText("Budget Planner") || !tester.HasText("100") {
		t.Fatalf("expected title 'Budget Planner' and metric '100', got texts=%v", tester.Texts())
	}

	if err := tester.Click("+"); err != nil {
		t.Fatalf("click slider +: %v", err)
	}
	if len(actions) == 0 || actions[len(actions)-1].Payload != "rate=15" {
		t.Fatalf("expected rate=15 action, got %+v", actions)
	}
	if !tester.HasText("150") {
		t.Fatalf("expected reactive metric to update to 150, got texts=%v", tester.Texts())
	}

	if err := tester.Click("Free"); err != nil {
		t.Fatalf("click select Free: %v", err)
	}
	if actions[len(actions)-1].Payload != "tier=free" {
		t.Fatalf("expected tier=free action, got %+v", actions[len(actions)-1])
	}

	if err := tester.Click("Details"); err != nil {
		t.Fatalf("click Details tab: %v", err)
	}
	if !tester.HasText("Status") || !tester.HasText("OK") {
		t.Fatalf("expected table in Details tab, got texts=%v", tester.Texts())
	}

	if !sess.Sync(jsonl, false, map[string]genuikit.StateValue{"rate": genuikit.MustNumberValue(25)}) {
		t.Fatalf("expected Sync with external state to report change")
	}

	errTester := myui.NewTester(func() {
		Render(p, Props{
			Spec:      "{invalid jsonl",
			Streaming: false,
			Width:     480,
		})
	}, 520, 300)
	defer errTester.Close()
	if !errTester.HasText("line 1:") {
		t.Fatalf("expected GenUI error readout, got texts=%v", errTester.Texts())
	}
}
