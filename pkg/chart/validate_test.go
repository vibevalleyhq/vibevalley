package chart

import (
	"errors"
	"math"
	"testing"
)

func assertErrKind(t *testing.T, err error, want errorKind) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error kind %d, got nil", want)
	}
	var ce *chartError
	if !errors.As(err, &ce) {
		t.Fatalf("expected *ChartError, got %T (%v)", err, err)
	}
	if ce.Kind != want {
		t.Fatalf("got error kind %d (%s), want %d", ce.Kind, ce.Error(), want)
	}
}

func TestValidate_DimensionsAndPaletteAndAxes(t *testing.T) {
	baseBar := func() Spec {
		return NewChartSpec(Kind{
			Type: ChartTypeBar,
			Bar: &BarSpec{
				Categories: []string{"A"},
				Series:     []BarSeries{{Name: "S", Data: []*float64{new(float64(10))}}},
			},
		})
	}

	// Width too small for standard chart
	s := baseBar()
	s.Width = new(float64(50))
	assertErrKind(t, validateSpec(&s), intErrInvalidDimension)

	// Width NaN
	s = baseBar()
	s.Width = new(math.NaN())
	assertErrKind(t, validateSpec(&s), intErrNonFiniteValue)

	// Sparkline allows small dimensions >= 24x12
	sp := NewChartSpec(Kind{
		Type:      ChartTypeSparkline,
		Sparkline: &SparklineSpec{Data: []*float64{new(float64(1)), new(float64(2))}},
	})
	sp.Width = new(float64(32))
	sp.Height = new(float64(16))
	if err := validateSpec(&sp); err != nil {
		t.Fatalf("expected valid small sparkline, got %v", err)
	}
	sp.Height = new(float64(8))
	assertErrKind(t, validateSpec(&sp), intErrInvalidDimension)

	// Empty non-nil palette
	s = baseBar()
	s.Palette = []string{}
	assertErrKind(t, validateSpec(&s), intErrEmptyData)

	// Unsafe color in palette
	s = baseBar()
	s.Palette = []string{"var(--evil)"}
	assertErrKind(t, validateSpec(&s), intErrInvalidColor)

	// Axis min >= max
	s = baseBar()
	s.YAxis = AxisSpec{Min: new(float64(10)), Max: new(float64(10))}
	assertErrKind(t, validateSpec(&s), intErrInvalidAxis)

	// Log axis min <= 0
	s = baseBar()
	s.YAxis = AxisSpec{Scale: AxisScaleLog, Min: new(float64(0))}
	assertErrKind(t, validateSpec(&s), intErrInvalidAxis)

	// TickCount out of bounds
	s = baseBar()
	s.YAxis = AxisSpec{TickCount: new(1)}
	assertErrKind(t, validateSpec(&s), intErrInvalidAxis)

	// Decimals > 8
	s = baseBar()
	s.YAxis = AxisSpec{Decimals: new(uint8(9))}
	assertErrKind(t, validateSpec(&s), intErrInvalidAxis)

	// Annotation opacity out of range
	s = baseBar()
	s.Annotations = []Annotation{{Type: AnnotationHorizontalBand, From: 0, To: 5, Opacity: new(1.5)}}
	assertErrKind(t, validateSpec(&s), intErrOutOfRange)
}

func TestValidate_SeriesVariants(t *testing.T) {
	// Bar length mismatch
	_, err := ParseSpec(`{"type":"bar","categories":["A","B"],"series":[{"name":"S","data":[1]}]}`)
	assertErrKind(t, err, intErrLengthMismatch)

	// Bar percentStacked negative
	_, err = ParseSpec(`{"type":"bar","mode":"percentStacked","categories":["A"],"series":[{"name":"S","data":[-1]}]}`)
	assertErrKind(t, err, intErrOutOfRange)

	// Bar log + percentStacked
	_, err = ParseSpec(`{"type":"bar","mode":"percentStacked","yAxis":{"scale":"log"},"categories":["A"],"series":[{"name":"S","data":[5]}]}`)
	assertErrKind(t, err, intErrInvalidAxis)

	// Line both categories and xValues
	_, err = ParseSpec(`{"type":"line","categories":["A"],"xValues":[1],"series":[{"name":"S","data":[5]}]}`)
	assertErrKind(t, err, intErrInvalidAxis)

	// Line unsorted xValues
	_, err = ParseSpec(`{"type":"line","xValues":[3,1],"series":[{"name":"S","data":[5,6]}]}`)
	assertErrKind(t, err, intErrOutOfRange)

	// Line all-null
	_, err = ParseSpec(`{"type":"line","categories":["A"],"series":[{"name":"S","data":[null]}]}`)
	assertErrKind(t, err, intErrEmptyData)

	// Area stacked negative
	_, err = ParseSpec(`{"type":"area","mode":"stacked","categories":["A"],"series":[{"name":"S","data":[-2]}]}`)
	assertErrKind(t, err, intErrOutOfRange)

	// Bubble missing size
	_, err = ParseSpec(`{"type":"bubble","series":[{"name":"B","points":[{"x":1,"y":2}]}]}`)
	assertErrKind(t, err, intErrOutOfRange)

	// Scatter minRadius > maxRadius
	_, err = ParseSpec(`{"type":"scatter","minRadius":20,"maxRadius":10,"series":[{"name":"S","points":[{"x":1,"y":2}]}]}`)
	assertErrKind(t, err, intErrOutOfRange)

	// Combo empty bars & lines
	_, err = ParseSpec(`{"type":"combo","categories":["Q1"]}`)
	assertErrKind(t, err, intErrEmptyData)

	// Sparkline empty data
	_, err = ParseSpec(`{"type":"sparkline","data":[]}`)
	assertErrKind(t, err, intErrEmptyData)
}

func TestValidate_PieAndDistribution(t *testing.T) {
	// Pie negative slice
	_, err := ParseSpec(`{"type":"pie","slices":[{"label":"A","value":-1}]}`)
	assertErrKind(t, err, intErrOutOfRange)

	// Pie zero sum
	_, err = ParseSpec(`{"type":"pie","slices":[{"label":"A","value":0}]}`)
	assertErrKind(t, err, intErrEmptyData)

	// Donut innerRadiusRatio too small
	_, err = ParseSpec(`{"type":"donut","innerRadiusRatio":0.01,"slices":[{"label":"A","value":10}]}`)
	assertErrKind(t, err, intErrOutOfRange)

	// Heatmap row length mismatch
	_, err = ParseSpec(`{"type":"heatmap","xLabels":["A","B"],"yLabels":["R1"],"values":[[1]]}`)
	assertErrKind(t, err, intErrLengthMismatch)

	// Heatmap min >= max
	_, err = ParseSpec(`{"type":"heatmap","xLabels":["A"],"yLabels":["R"],"values":[[1]],"min":5,"max":5}`)
	assertErrKind(t, err, intErrOutOfRange)

	// Boxplot both samples and stats
	_, err = ParseSpec(`{"type":"boxplot","groups":[{"label":"G","samples":[1,2],"stats":{"min":1,"q1":1,"median":1.5,"q3":2,"max":2}}]}`)
	assertErrKind(t, err, intErrOutOfRange)

	// Boxplot invalid quantile ordering
	_, err = ParseSpec(`{"type":"boxplot","groups":[{"label":"G","stats":{"min":5,"q1":2,"median":3,"q3":4,"max":6}}]}`)
	assertErrKind(t, err, intErrOutOfRange)

	// Histogram non-increasing binEdges
	_, err = ParseSpec(`{"type":"histogram","values":[1,2,3],"binEdges":[0,5,5,10]}`)
	assertErrKind(t, err, intErrOutOfRange)

	// Histogram log xAxis with non-positive value
	_, err = ParseSpec(`{"type":"histogram","xAxis":{"scale":"log"},"values":[0,1,2]}`)
	assertErrKind(t, err, intErrOutOfRange)
}
