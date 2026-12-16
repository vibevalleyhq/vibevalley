package charts_test

import (
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/charts"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/pkg/chart"
)

func fptr(v float64) *float64 { return new(v) }

func TestChartCards(t *testing.T) {
	p := design.PaperLight
	rangePicked := "7D"

	cats := []string{"Mon", "Tue", "Wed", "Thu"}
	vals := []*float64{fptr(12), fptr(24), fptr(18), fptr(31)}
	vals2 := []*float64{fptr(8), fptr(15), fptr(22), fptr(27)}

	tt := myui.NewTester(func() {
		design.ApplyTheme(p)
		myui.Column().Style(style.Padding(12), style.Gap(10), style.Width(820), style.Height(1600)).Children(func() {
			charts.StatCards([]charts.StatCardItem{
				{Label: "Active Runs", Value: "128", Delta: "+12%", Tone: design.TagToneOk, Icon: "bolt"},
				{Label: "Errors", Value: "3", Delta: "-25%", Tone: design.TagToneBad, Icon: "bug"},
			}, p)

			charts.AreaChartCard(charts.ChartCardOptions{
				Title:       "Token Throughput",
				Subtitle:    "Last 4 days",
				Value:       "85.2K",
				Delta:       "+8%",
				Height:      120,
				Ranges:      []string{"7D", "30D"},
				ActiveRange: rangePicked,
				OnRange:     func(r string) { rangePicked = r },
			}, chart.AreaSpec{
				Categories: cats,
				Series:     []chart.LineSeries{{Name: "Tokens", Data: vals}},
			}, p)

			charts.LineChartCard(charts.ChartCardOptions{Title: "Latency", Height: 120}, chart.LineSpec{
				Categories: cats,
				Series:     []chart.LineSeries{{Name: "p95", Data: vals}},
			}, p)

			charts.BarChartCard(charts.ChartCardOptions{Title: "PRs Merged", Height: 120}, chart.BarSpec{
				Categories: cats,
				Series:     []chart.BarSeries{{Name: "Merged", Data: vals}},
			}, p)

			charts.ComboChartCard(charts.ChartCardOptions{Title: "Runs vs Pass Rate", Height: 120}, chart.ComboSpec{
				Categories: cats,
				Bars:       []chart.BarSeries{{Name: "Runs", Data: vals}},
				Lines:      []chart.ComboLineSeries{{Name: "Pass %", Data: vals2}},
			}, p)

			charts.ScatterChartCard(charts.ChartCardOptions{Title: "Cost vs Speed", Height: 120}, chart.ScatterSpec{
				Series: []chart.ScatterSeries{{
					Name: "Models",
					Points: []chart.ScatterPoint{
						{X: 1.2, Y: 42},
						{X: 2.5, Y: 78},
					},
				}},
			}, p)

			charts.HeatmapChartCard(charts.ChartCardOptions{Title: "Hourly Load", Height: 120}, chart.HeatmapSpec{
				XLabels:    []string{"00", "12"},
				YLabels:    []string{"Mon", "Tue"},
				Values:     [][]*float64{{fptr(1), fptr(4)}, {fptr(3), fptr(2)}},
				ColorScale: chart.HeatmapScale{Kind: chart.HeatmapScaleSequential},
			}, p)

			charts.ContributionsCard(charts.ChartCardOptions{Title: "Contributions", Height: 120}, 4, []int{0, 2, 4, 1, 3, 5, 2}, p)

			charts.BarListCard(charts.ChartCardOptions{Title: "Top Tools"}, []charts.BarListItem{
				{Label: "read_file", Value: 84, ValueLabel: "84 calls"},
				{Label: "run_command", Value: 36, ValueLabel: "36 calls", Tone: design.TagToneInfo},
			}, p)

			charts.ActivityRingsCard(charts.ChartCardOptions{Title: "Daily Goals", Height: 96}, []charts.ActivityRingItem{
				{Label: "Tests", Ratio: 0.85, ValueLabel: "85%"},
				{Label: "Reviews", Ratio: 0.6},
			}, p)
		})
	}, 820, 1600)
	defer tt.Close()

	tt.Frame()

	if err := tt.Click("30D"); err != nil {
		t.Fatalf("click 30D range: %v", err)
	}
	if rangePicked != "30D" {
		t.Fatalf("rangePicked = %q, want 30D", rangePicked)
	}

	if got := tt.Untracked(); len(got) != 0 {
		t.Fatalf("unexpected Untracked reads (%d): %v", len(got), got)
	}
	if got := tt.StaticEffects(); len(got) != 0 {
		t.Fatalf("unexpected StaticEffects (%d): %v", len(got), got)
	}
}
