package chart

import (
	"bytes"
	"image/png"
	"strings"
	"testing"
)

func verifyChartOutputs(t *testing.T, name string, jsonSpec string, opts *RenderOptions) *RenderedChart {
	t.Helper()
	spec, err := ParseSpec(jsonSpec)
	if err != nil {
		t.Fatalf("%s: ParseSpec failed: %v", name, err)
	}

	rendered, err := Render(spec, opts)
	if err != nil {
		t.Fatalf("%s: Render failed: %v", name, err)
	}
	if !strings.HasPrefix(rendered.SVG, "<svg ") || !strings.HasSuffix(rendered.SVG, "</svg>\n") {
		t.Fatalf("%s: invalid SVG envelope", name)
	}
	if strings.Contains(rendered.SVG, "<foreignObject") {
		t.Fatalf("%s: SVG must not contain <foreignObject>", name)
	}

	svgOnly, err := RenderSVG(spec, opts)
	if err != nil || svgOnly != rendered.SVG {
		t.Fatalf("%s: RenderSVG mismatch: err=%v", name, err)
	}

	hmOnly, err := RenderHitMap(spec, opts)
	if err != nil {
		t.Fatalf("%s: RenderHitMap failed: %v", name, err)
	}
	if len(hmOnly.Columns) != len(rendered.HitMap.Columns) || len(hmOnly.Points) != len(rendered.HitMap.Points) {
		t.Fatalf("%s: RenderHitMap count mismatch", name)
	}

	pngBytes, err := RenderPNG(spec, opts)
	if err != nil {
		t.Fatalf("%s: RenderPNG failed: %v", name, err)
	}
	if len(pngBytes) < 64 {
		t.Fatalf("%s: PNG too small (%d bytes)", name, len(pngBytes))
	}
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("%s: invalid PNG bytes: %v", name, err)
	}
	bounds := img.Bounds()
	if bounds.Dx() != int(rendered.Width) || bounds.Dy() != int(rendered.Height) {
		t.Fatalf("%s: PNG size %dx%d != rendered %.0fx%.0f", name, bounds.Dx(), bounds.Dy(), rendered.Width, rendered.Height)
	}
	return rendered
}

func TestAllChartTypes_SVG_PNG_HitMaps(t *testing.T) {
	t.Run("bar_vertical_grouped_and_stacked_and_horizontal", func(t *testing.T) {
		res := verifyChartOutputs(t, "bar-grouped", `{
			"type": "bar",
			"title": "Sales <Q1 & Q2>",
			"subtitle": "By Region",
			"categories": ["Q1", "Q2", "Q3"],
			"showValues": true,
			"series": [
				{"name": "North", "data": [120, 150, 180]},
				{"name": "South", "data": [90, -20, 140]}
			],
			"annotations": [
				{"type": "horizontalLine", "value": 100, "label": "Target"},
				{"type": "verticalBand", "from": "Q1", "to": "Q2", "label": "H1"}
			]
		}`, nil)
		if !strings.Contains(res.SVG, "Sales &lt;Q1 &amp; Q2&gt;") {
			t.Fatal("expected escaped XML title")
		}
		if len(res.HitMap.Columns) != 3 {
			t.Fatalf("expected 3 columns, got %d", len(res.HitMap.Columns))
		}
		// Hit test second column
		col := res.HitMap.Columns[1]
		hit := res.HitMap.HitTest(col.XNorm, res.HitMap.Plot.Y+res.HitMap.Plot.Height*0.5, nil)
		if hit == nil || hit.Title != "Q2" || len(hit.Entries) != 2 {
			t.Fatalf("unexpected bar hit test: %+v", hit)
		}
		if hit.Entries[0].FormattedDelta == nil || *hit.Entries[0].FormattedDelta != "+30" {
			t.Fatalf("expected delta +30, got %v", hit.Entries[0].FormattedDelta)
		}
		// Hidden series filter
		hitHidden := res.HitMap.HitTest(col.XNorm, res.HitMap.Plot.Y+res.HitMap.Plot.Height*0.5, map[int]struct{}{0: {}})
		if hitHidden == nil || len(hitHidden.Entries) != 1 || hitHidden.Entries[0].SeriesIndex != 1 {
			t.Fatalf("expected only series 1 when 0 hidden, got %+v", hitHidden)
		}

		// Stacked & PercentStacked & Horizontal
		verifyChartOutputs(t, "bar-stacked", `{
			"type": "bar", "mode": "stacked", "showValues": true,
			"categories": ["A", "B"],
			"series": [{"name": "X", "data": [10, 20]}, {"name": "Y", "data": [30, 15]}]
		}`, nil)
		verifyChartOutputs(t, "bar-percent", `{
			"type": "bar", "mode": "percentStacked", "showValues": true,
			"categories": ["A", "B"],
			"series": [{"name": "X", "data": [25, 50]}, {"name": "Y", "data": [75, 50]}]
		}`, nil)
		hRes := verifyChartOutputs(t, "bar-horizontal", `{
			"type": "bar", "orientation": "horizontal", "showValues": true,
			"categories": ["Alpha", "Beta", "Gamma"],
			"series": [{"name": "Score", "data": [45, 80, 62]}]
		}`, nil)
		if len(hRes.HitMap.Points) != 3 {
			t.Fatalf("expected 3 horizontal bar points, got %d", len(hRes.HitMap.Points))
		}
		p0 := hRes.HitMap.Points[1]
		if p0.RectNorm == nil {
			t.Fatal("horizontal bar point missing RectNorm")
		}
		hHit := hRes.HitMap.HitTest(p0.RectNorm.X+p0.RectNorm.Width*0.5, p0.RectNorm.Y+p0.RectNorm.Height*0.5, nil)
		if hHit == nil || hHit.Title != "Beta" {
			t.Fatalf("horizontal bar hit test failed: %+v", hHit)
		}
	})

	t.Run("line_and_area", func(t *testing.T) {
		darkOpts := DarkRenderOptions()
		verifyChartOutputs(t, "line-smooth", `{
			"type": "line", "title": "Latency",
			"categories": ["00:00", "01:00", "02:00", "03:00", "04:00"],
			"interpolation": "smooth", "showPoints": true, "showValues": true,
			"series": [
				{"name": "P50", "data": [12, 18, null, 15, 22]},
				{"name": "P99", "data": [45, 60, 52, 48, 70], "dashed": true}
			]
		}`, &darkOpts)

		verifyChartOutputs(t, "line-numeric-step", `{
			"type": "line", "xValues": [0, 10, 20, 30], "interpolation": "stepMiddle",
			"connectNulls": true,
			"series": [{"name": "Signal", "data": [1, null, 4, 2]}]
		}`, nil)

		verifyChartOutputs(t, "area-standard", `{
			"type": "area", "categories": ["Jan", "Feb", "Mar"],
			"interpolation": "smooth", "showPoints": true,
			"series": [{"name": "Traffic", "data": [100, 140, 125]}]
		}`, nil)

		verifyChartOutputs(t, "area-stacked", `{
			"type": "area", "mode": "stacked", "categories": ["Jan", "Feb", "Mar"],
			"series": [{"name": "Web", "data": [40, 50, 60]}, {"name": "Mobile", "data": [30, 45, 55]}]
		}`, nil)

		verifyChartOutputs(t, "area-percent", `{
			"type": "area", "mode": "percentStacked", "categories": ["Jan", "Feb", "Mar"],
			"series": [{"name": "Web", "data": [40, 50, 60]}, {"name": "Mobile", "data": [60, 50, 40]}]
		}`, nil)
	})

	t.Run("scatter_and_bubble", func(t *testing.T) {
		res := verifyChartOutputs(t, "scatter", `{
			"type": "scatter", "title": "Height vs Weight", "showLabels": true,
			"series": [
				{"name": "Group A", "points": [{"x": 10, "y": 20, "label": "P1"}, {"x": 30, "y": 40, "label": "P2"}]},
				{"name": "Group B", "points": [{"x": 15, "y": 35}]}
			]
		}`, nil)
		if len(res.HitMap.Points) != 3 {
			t.Fatalf("expected 3 scatter points, got %d", len(res.HitMap.Points))
		}
		pt := res.HitMap.Points[0]
		hit := res.HitMap.HitTest(pt.XNorm, pt.YNorm, nil)
		if hit == nil || hit.Title != "P1" {
			t.Fatalf("scatter hit test failed: %+v", hit)
		}

		verifyChartOutputs(t, "bubble", `{
			"type": "bubble", "title": "Market Share",
			"series": [{"name": "Products", "points": [
				{"x": 1, "y": 10, "size": 100, "label": "A"},
				{"x": 2, "y": 25, "size": 400, "label": "B"},
				{"x": 3, "y": 18, "size": 250, "label": "C"}
			]}]
		}`, nil)
	})

	t.Run("pie_and_donut", func(t *testing.T) {
		res := verifyChartOutputs(t, "pie", `{
			"type": "pie", "title": "Browser Share",
			"slices": [
				{"label": "Chrome", "value": 65},
				{"label": "Safari", "value": 20},
				{"label": "Firefox", "value": 10},
				{"label": "Other", "value": 5}
			]
		}`, nil)
		if len(res.HitMap.Points) != 4 {
			t.Fatalf("expected 4 pie slices, got %d", len(res.HitMap.Points))
		}
		s0 := res.HitMap.Points[0]
		hit := res.HitMap.HitTest(s0.XNorm, s0.YNorm, nil)
		if hit == nil || hit.Title != "Chrome" {
			t.Fatalf("pie sector hit test failed: %+v", hit)
		}

		verifyChartOutputs(t, "donut", `{
			"type": "donut", "title": "Budget", "legend": "bottom",
			"centerLabel": "$1.2M", "centerSublabel": "Total",
			"labelFormat": "labelAndPercent",
			"slices": [{"label": "Eng", "value": 600}, {"label": "Ops", "value": 400}, {"label": "Sales", "value": 200}]
		}`, nil)

		// Single 100% slice edge case
		verifyChartOutputs(t, "donut-single", `{
			"type": "donut", "slices": [{"label": "Only", "value": 100}]
		}`, nil)
	})

	t.Run("combo", func(t *testing.T) {
		res := verifyChartOutputs(t, "combo", `{
			"type": "combo", "title": "Sales vs Growth",
			"categories": ["Q1", "Q2", "Q3", "Q4"],
			"yAxis": {"label": "Sales", "format": "currency"},
			"y2Axis": {"label": "Growth", "format": "percent"},
			"showValues": true,
			"bars": [{"name": "Revenue", "data": [1000, 1200, 1500, 1800]}],
			"lines": [{"name": "YoY", "axis": "right", "data": [0.12, 0.18, 0.22, 0.25]}]
		}`, nil)
		if !strings.Contains(res.SVG, `data-role="y2-axis"`) {
			t.Fatal("combo chart missing right y2-axis")
		}
		if len(res.HitMap.Columns) != 4 || len(res.HitMap.Columns[0].Entries) != 2 {
			t.Fatalf("unexpected combo hit map: %+v", res.HitMap.Columns)
		}
	})

	t.Run("heatmap", func(t *testing.T) {
		res := verifyChartOutputs(t, "heatmap-diverging", `{
			"type": "heatmap", "title": "Correlation",
			"xLabels": ["A", "B", "C"],
			"yLabels": ["X", "Y"],
			"colorScale": "diverging",
			"values": [[-0.8, 0.0, 0.9], [0.2, null, -0.4]]
		}`, nil)
		if len(res.HitMap.Points) != 5 {
			t.Fatalf("expected 5 non-null heatmap cells, got %d", len(res.HitMap.Points))
		}
		c0 := res.HitMap.Points[0]
		hit := res.HitMap.HitTest(c0.XNorm, c0.YNorm, nil)
		if hit == nil || hit.Title != "A · X" {
			t.Fatalf("heatmap cell hit test failed: %+v", hit)
		}

		verifyChartOutputs(t, "heatmap-custom", `{
			"type": "heatmap",
			"xLabels": ["C1", "C2"], "yLabels": ["R1", "R2"],
			"colorScale": {"custom": {"low": "#f0f0f0", "high": "#2c6aa3"}},
			"values": [[10, 20], [30, 40]]
		}`, nil)
	})

	t.Run("sparkline", func(t *testing.T) {
		verifyChartOutputs(t, "sparkline-line", `{
			"type": "sparkline", "title": "CPU", "variant": "line",
			"highlightExtrema": true, "baseline": 50,
			"data": [20, 45, 30, 80, 65]
		}`, nil)
		verifyChartOutputs(t, "sparkline-area", `{
			"type": "sparkline", "variant": "area", "interpolation": "smooth",
			"data": [10, 25, 18, 40]
		}`, nil)
		res := verifyChartOutputs(t, "sparkline-bar", `{
			"type": "sparkline", "variant": "bar",
			"data": [5, -3, 8, -1, 4]
		}`, nil)
		if len(res.HitMap.Columns) != 5 {
			t.Fatalf("expected 5 sparkline columns, got %d", len(res.HitMap.Columns))
		}
	})

	t.Run("boxplot_and_histogram", func(t *testing.T) {
		verifyChartOutputs(t, "boxplot-vertical", `{
			"type": "boxplot", "title": "Latency Distribution", "showMean": true,
			"groups": [
				{"label": "API", "samples": [10, 12, 14, 15, 16, 18, 20, 45]},
				{"label": "DB", "stats": {"min": 2, "q1": 4, "median": 6, "q3": 9, "max": 14, "mean": 6.5, "outliers": [22]}}
			]
		}`, nil)
		verifyChartOutputs(t, "boxplot-horizontal", `{
			"type": "boxplot", "orientation": "horizontal", "showMean": true,
			"groups": [{"label": "Worker", "samples": [5, 7, 8, 9, 10, 12, 25]}]
		}`, nil)
		verifyChartOutputs(t, "histogram-density", `{
			"type": "histogram", "title": "Response Times", "normalize": "density",
			"showMean": true, "showValues": true,
			"values": [12, 15, 16, 18, 19, 20, 21, 22, 24, 25, 28, 30, 35, 42]
		}`, nil)
	})

	t.Run("css_variables_mode_and_png_fallback", func(t *testing.T) {
		cssOpts := DefaultRenderOptions().WithTheme(ThemeCSSVariables())
		res := verifyChartOutputs(t, "css-vars-bar", `{
			"type": "bar", "categories": ["A", "B"], "series": [{"name": "S", "data": [10, 20]}]
		}`, &cssOpts)
		if !strings.Contains(res.SVG, "var(--vv-chart-series-1") {
			t.Fatal("expected CSS variable in SVG output")
		}
	})
}
