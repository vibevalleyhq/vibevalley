package chart

import (
	"image"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func imageHasNonUniformPixels(img *image.RGBA) bool {
	if img == nil || img.Bounds().Empty() {
		return false
	}
	b := img.Bounds()
	first := img.RGBAAt(b.Min.X, b.Min.Y)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if img.RGBAAt(x, y) != first {
				return true
			}
		}
	}
	return false
}

func TestPainterAdapter_CompileAndPaintAllChartTypes(t *testing.T) {
	specs := []struct {
		name string
		json string
	}{
		{"bar", `{"type":"bar","title":"Bar","categories":["A","B","C"],"series":[{"name":"S1","data":[10,25,18]},{"name":"S2","data":[14,19,22]}]}`},
		{"line", `{"type":"line","title":"Line","categories":["Jan","Feb","Mar"],"interpolation":"smooth","showPoints":true,"series":[{"name":"L1","data":[5,15,12],"dashed":true}]}`},
		{"area", `{"type":"area","mode":"stacked","categories":["Jan","Feb","Mar"],"series":[{"name":"A1","data":[10,20,15]},{"name":"A2","data":[5,10,12]}]}`},
		{"scatter", `{"type":"scatter","series":[{"name":"Pts","points":[{"x":1,"y":2},{"x":3,"y":5}]}]}`},
		{"bubble", `{"type":"bubble","series":[{"name":"Bub","points":[{"x":1,"y":2,"size":10},{"x":3,"y":5,"size":40}]}]}`},
		{"pie", `{"type":"pie","slices":[{"label":"A","value":60},{"label":"B","value":40}]}`},
		{"donut", `{"type":"donut","centerLabel":"100","slices":[{"label":"A","value":70},{"label":"B","value":30}]}`},
		{"combo", `{"type":"combo","categories":["Q1","Q2"],"bars":[{"name":"Rev","data":[100,150]}],"lines":[{"name":"Pct","data":[0.1,0.2]}]}`},
		{"heatmap", `{"type":"heatmap","xLabels":["X1","X2"],"yLabels":["Y1","Y2"],"values":[[1,2],[3,4]]}`},
		{"boxplot", `{"type":"boxplot","showMean":true,"groups":[{"label":"G","samples":[1,2,3,4,5,20]}]}`},
		{"histogram", `{"type":"histogram","showMean":true,"values":[1,2,2,3,3,3,4,5]}`},
		{"sparkline", `{"type":"sparkline","variant":"area","data":[1,4,2,6,5]}`},
	}

	for _, tc := range specs {
		t.Run(tc.name, func(t *testing.T) {
			spec, err := ParseSpec(tc.json)
			if err != nil {
				t.Fatalf("ParseSpec(%s): %v", tc.name, err)
			}
			scene, err := CompileScene(spec, nil)
			if err != nil {
				t.Fatalf("CompileScene(%s): %v", tc.name, err)
			}
			if scene.OpCount() == 0 {
				t.Fatalf("CompileScene(%s): expected draw ops", tc.name)
			}

			// Nil painter safety check
			PaintScene(nil, scene, nil)

			var hover *ChartHoverTarget
			if len(scene.HitMap.Columns) > 0 {
				c := scene.HitMap.Columns[0]
				hover = scene.HitMap.HitTest(c.XNorm, scene.HitMap.Plot.Y+scene.HitMap.Plot.Height*0.5, nil)
			} else if len(scene.HitMap.Points) > 0 {
				pt := scene.HitMap.Points[0]
				hover = scene.HitMap.HitTest(pt.XNorm, pt.YNorm, nil)
			}

			img := ui.Render(func() {
				ui.Box().Style(style.Width(360), style.Height(240)).Draw(func(p *ui.Painter, r ui.Rect) {
					PaintScene(p, scene, &PainterOptions{
						Viewport:       r,
						Fit:            true,
						Clip:           true,
						FillBackground: true,
						Hover:          hover,
					})
				})
			}, 360, 240, 1)

			if !imageHasNonUniformPixels(img) {
				t.Fatalf("PaintScene(%s): rendered image is completely uniform/blank", tc.name)
			}
		})
	}
}

func TestPainterAdapter_PaintSpecDirectAndDarkTheme(t *testing.T) {
	spec, err := ParseSpec(`{
		"type": "bar",
		"title": "Direct Paint",
		"categories": ["Q1", "Q2"],
		"series": [{"name": "A", "data": [40, 80]}],
		"annotations": [{"type": "horizontalLine", "value": 50, "label": "Goal"}]
	}`)
	if err != nil {
		t.Fatalf("ParseSpec failed: %v", err)
	}

	darkOpts := DarkRenderOptions()
	var gotHitMap ChartHitMap
	var paintErr error

	img := ui.Render(func() {
		ui.Box().Style(style.Width(400), style.Height(260)).Draw(func(p *ui.Painter, r ui.Rect) {
			gotHitMap, paintErr = PaintSpec(p, spec, &PainterOptions{
				Viewport:       r,
				Fit:            true,
				FillBackground: true,
				Render:         &darkOpts,
			})
		})
	}, 400, 260, 1)

	if paintErr != nil {
		t.Fatalf("PaintSpec failed: %v", paintErr)
	}
	if len(gotHitMap.Columns) != 2 {
		t.Fatalf("expected 2 columns in hitMap, got %d", len(gotHitMap.Columns))
	}
	if !imageHasNonUniformPixels(img) {
		t.Fatal("PaintSpec produced a blank image")
	}

	// Verify PainterTextMeasurer nil fallback
	m := PainterTextMeasurer{Painter: nil}.Measure("Hello", 12, true)
	if m.Width <= 0 || m.Height <= 0 {
		t.Fatalf("expected positive metrics from nil-painter fallback, got %+v", m)
	}
}
