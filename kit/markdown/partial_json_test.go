package markdown

import (
	"encoding/json"
	"testing"
)

func TestHealPartialJSONProgressivelyRecoversKPIAndChartPrefixes(t *testing.T) {
	type kpiItem struct {
		Label string `json:"label"`
		Value string `json:"value"`
		Tone  string `json:"tone"`
	}
	type kpiDoc struct {
		Items []kpiItem `json:"items"`
	}

	kpi := `{"items":[{"label":"Latency","value":"12ms","tone":"leaf"},{"label":"Cache","val`
	repaired, ok := HealPartialJSON(kpi)
	if !ok {
		t.Fatalf("expected healed kpi json")
	}
	var parsedKPI kpiDoc
	if err := json.Unmarshal([]byte(repaired), &parsedKPI); err != nil {
		t.Fatalf("unmarshal repaired kpi (%s): %v", repaired, err)
	}
	if len(parsedKPI.Items) != 2 || parsedKPI.Items[0].Label != "Latency" || parsedKPI.Items[1].Label != "Cache" {
		t.Fatalf("unexpected kpi items: %+v", parsedKPI.Items)
	}

	type chartSeries struct {
		Name string    `json:"name"`
		Data []float64 `json:"data"`
	}
	type chartDoc struct {
		Type   string        `json:"type"`
		Title  string        `json:"title"`
		Labels []string      `json:"labels"`
		Series []chartSeries `json:"series"`
	}

	chart := `{"type":"bar","title":"Cost","labels":["Parse","Code"],"series":[{"name":"Before","data":[1800, 24`
	repairedChart, ok := ClosePartialJSON(chart)
	if !ok {
		t.Fatalf("expected healed chart json")
	}
	var parsedChart chartDoc
	if err := json.Unmarshal([]byte(repairedChart), &parsedChart); err != nil {
		t.Fatalf("unmarshal repaired chart (%s): %v", repairedChart, err)
	}
	if parsedChart.Type != "bar" || len(parsedChart.Series) != 1 || parsedChart.Series[0].Data[0] != 1800 {
		t.Fatalf("unexpected chart: %+v", parsedChart)
	}
}

func TestHealPartialJSONEdgeCases(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  bool
	}{
		{"valid object", `{"a":1,"b":[true,null]}`, true},
		{"valid array", `[1,2,3]`, true},
		{"trailing backslash in string", `{"msg":"hello\`, true},
		{"truncated unicode escape", `{"msg":"hello\u12`, true},
		{"dangling colon", `{"a":1,"b":`, true},
		{"dangling comma", `{"a":1,`, true},
		{"incomplete boolean", `{"ok":tr`, true},
		{"incomplete null", `{"val":nu`, true},
		{"incomplete decimal", `{"n":12.`, true},
		{"incomplete exponent", `{"n":1e+`, true},
		{"incomplete negative", `{"n":-`, true},
		{"nested empty opener", `{"a":[{`, true},
		{"plain text rejected", `hello world`, false},
		{"empty rejected", `   `, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := HealPartialJSON(tc.input)
			if ok != tc.want {
				t.Fatalf("HealPartialJSON(%q): ok=%v want=%v (got=%q)", tc.input, ok, tc.want, got)
			}
			if ok && !json.Valid([]byte(got)) {
				t.Fatalf("HealPartialJSON(%q) produced invalid JSON: %q", tc.input, got)
			}
		})
	}
}
