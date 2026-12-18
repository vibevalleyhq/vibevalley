package chart

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestStripJSONC_PreservesEscapedQuotesAndBackslashes(t *testing.T) {
	raw := `{"a": "trail\\","b": "// not a comment /* nope */",}`
	stripped, err := StripJSONC(raw)
	if err != nil {
		t.Fatalf("StripJSONC failed: %v", err)
	}
	want := `{"a": "trail\\","b": "// not a comment /* nope */"}`
	if stripped != want {
		t.Fatalf("got %q, want %q", stripped, want)
	}
}

func TestStripJSONC_EmptyAndUnterminatedBlockComments(t *testing.T) {
	got, err := StripJSONC(`/**/{"x":1,}`)
	if err != nil {
		t.Fatalf("empty comment failed: %v", err)
	}
	if got != `{"x":1}` {
		t.Fatalf("got %q, want %q", got, `{"x":1}`)
	}

	if _, err := StripJSONC("/*/"); err == nil {
		t.Fatal("expected error for /*/")
	} else if ce, ok := errors.AsType[*ChartError](err); !ok || ce.Kind != ErrJsoncSyntax {
		t.Fatalf("expected ErrJsoncSyntax, got %v", err)
	}

	if _, err := StripJSONC(`{"x":1, /* trailing`); err == nil {
		t.Fatal("expected error for unterminated block comment after comma")
	}
}

func TestStripJSONC_StripsUTF8BOMAndComments(t *testing.T) {
	raw := "\uFEFF{\n// header comment\n\"arr\": [1, 2, /* trailing */ ],\n}"
	got, err := StripJSONC(raw)
	if err != nil {
		t.Fatalf("StripJSONC failed: %v", err)
	}
	var parsed struct {
		Arr []int `json:"arr"`
	}
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("unmarshal stripped JSON failed: %v (got=%q)", err, got)
	}
	if len(parsed.Arr) != 2 || parsed.Arr[0] != 1 || parsed.Arr[1] != 2 {
		t.Fatalf("unexpected parsed array: %+v", parsed.Arr)
	}
}

func TestParseSpec_InputTooLarge(t *testing.T) {
	huge := strings.Repeat(" ", MaxInputBytes+1)
	_, err := ParseSpec(huge)
	if err == nil {
		t.Fatal("expected ErrInputTooLarge")
	}
	if ce, ok := errors.AsType[*ChartError](err); !ok || ce.Kind != ErrInputTooLarge {
		t.Fatalf("expected ErrInputTooLarge, got %v", err)
	}
}

func TestParseSpec_SerdeAliasesAndRoundTrip(t *testing.T) {
	inputs := []string{
		`{
			// Bar with stacked100 alias and annotations
			"type": "bar",
			"title": "Revenue",
			"mode": "stacked100",
			"categories": ["Q1", "Q2"],
			"series": [{"name": "A", "data": [10, 20]}, {"name": "B", "data": [30, 40]}],
			"annotations": [
				{"type": "horizontalLine", "value": 0.5, "label": "Half"},
				{"type": "verticalLine", "value": "Q2", "dashed": false},
				{"type": "horizontalBand", "from": 0.2, "to": 0.4, "opacity": 0.2},
				{"type": "verticalBand", "from": 0, "to": 1, "label": "Span"},
			],
		}`,
		`{
			"type": "line",
			"categories": ["Jan", "Feb", "Mar"],
			"interpolation": "stepAfter",
			"series": [{"name": "Users", "data": [10, null, 30], "dashed": true}],
		}`,
		`{
			"type": "area",
			"xValues": [1, 2, 3],
			"mode": "percent",
			"series": [{"name": "CPU", "data": [20, 40, 60]}],
		}`,
		`{
			"type": "heatmap",
			"xLabels": ["Mon", "Tue"],
			"yLabels": ["AM", "PM"],
			"values": [[1, 2], [3, null]],
			"colorScale": {"custom": {"low": "#ffffff", "mid": "#cccccc", "high": "#000000"}},
		}`,
		`{
			"type": "combo",
			"categories": ["Q1", "Q2"],
			"bars": [{"name": "Sales", "data": [100, 150]}],
			"lines": [{"name": "Margin", "data": [0.2, 0.25]}],
		}`,
	}

	for i, raw := range inputs {
		spec, err := ParseSpec(raw)
		if err != nil {
			t.Fatalf("case %d ParseSpec failed: %v", i, err)
		}
		encoded, err := json.Marshal(spec)
		if err != nil {
			t.Fatalf("case %d MarshalJSON failed: %v", i, err)
		}
		var roundTripped ChartSpec
		if err := json.Unmarshal(encoded, &roundTripped); err != nil {
			t.Fatalf("case %d round-trip UnmarshalJSON failed: %v (json=%s)", i, err, string(encoded))
		}
		if err := ValidateSpec(&roundTripped); err != nil {
			t.Fatalf("case %d round-trip ValidateSpec failed: %v", i, err)
		}
		if roundTripped.Kind.Type != spec.Kind.Type {
			t.Fatalf("case %d type mismatch: got %q want %q", i, roundTripped.Kind.Type, spec.Kind.Type)
		}
	}
}
