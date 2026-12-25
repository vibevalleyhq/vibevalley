package chart

import (
	"math"
	"strings"
	"testing"
)

func TestColorParsingContrastAndRamp(t *testing.T) {
	if rgb, ok := parseRGB("#abc"); !ok || rgb != newRGB(0xaa, 0xbb, 0xcc) {
		t.Fatalf("unexpected #abc: %+v %v", rgb, ok)
	}
	if rgb, ok := parseRGB("#4d7a2a"); !ok || rgb != newRGB(0x4d, 0x7a, 0x2a) {
		t.Fatalf("unexpected #4d7a2a: %+v %v", rgb, ok)
	}
	if rgb, ok := parseRGB("rgb(12, 34, 56)"); !ok || rgb != newRGB(12, 34, 56) {
		t.Fatalf("unexpected rgb: %+v %v", rgb, ok)
	}
	if rgb, ok := parseRGB("rgba(12, 34, 56, 0.5)"); !ok || rgb != newRGB(12, 34, 56) {
		t.Fatalf("unexpected rgba: %+v %v", rgb, ok)
	}
	if rgb, ok := parseRGB("steelblue"); !ok || rgb != newRGB(0x46, 0x82, 0xb4) {
		t.Fatalf("unexpected steelblue: %+v %v", rgb, ok)
	}
	if _, ok := parseRGB("rgba(12, 34, 56, 1.5)"); ok {
		t.Fatal("expected rgba with alpha 1.5 to fail")
	}

	dark := newRGB(0x1c, 0x19, 0x17)
	light := newRGB(0xfc, 0xfc, 0xfb)
	if dark.ContrastRatio(light) <= 15.0 {
		t.Fatalf("expected high contrast ratio, got %v", dark.ContrastRatio(light))
	}
	if got := dark.ContrastInk("#1c1917", "#fcfcfb"); got != "#fcfcfb" {
		t.Fatalf("dark.ContrastInk got %q", got)
	}
	if got := light.ContrastInk("#1c1917", "#fcfcfb"); got != "#1c1917" {
		t.Fatalf("light.ContrastInk got %q", got)
	}

	stops := []RGB{newRGB(0, 0, 0), newRGB(100, 200, 50), newRGB(255, 255, 255)}
	if interpolateRamp(stops, 0.0) != stops[0] || interpolateRamp(stops, 0.5) != stops[1] || interpolateRamp(stops, 1.0) != stops[2] {
		t.Fatal("InterpolateRamp endpoints/midpoint mismatch")
	}
	if err := validateColor("c", "#4d7a2a"); err != nil {
		t.Fatalf("expected valid hex color: %v", err)
	}
	if err := validateColor("c", "var(--x)"); err == nil {
		t.Fatal("expected var(--x) to be rejected")
	}
}

func TestMeasure_BoundaryAtXAndWrapping(t *testing.T) {
	if got := boundaryAtX("hello", 0.0, 8.0); got != 0 {
		t.Fatalf("got %d, want 0", got)
	}
	if got := boundaryAtX("hello", -5.0, 8.0); got != 0 {
		t.Fatalf("got %d, want 0", got)
	}
	if got := boundaryAtX("hello", 20.0, 0.0); got != 0 {
		t.Fatalf("got %d, want 0", got)
	}
	if got := boundaryAtX("hello", math.NaN(), 8.0); got != 0 {
		t.Fatalf("got %d, want 0", got)
	}

	// Two wide CJK chars at xHeight=10 -> each 20pt wide: midpoint of char 0 is 10pt, char 1 is 30pt.
	if got := boundaryAtX("你好", 9.0, 10.0); got != 0 {
		t.Fatalf("CJK 9pt got %d, want 0", got)
	}
	if got := boundaryAtX("你好", 15.0, 10.0); got != 1 {
		t.Fatalf("CJK 15pt got %d, want 1", got)
	}
	if got := boundaryAtX("你好", 35.0, 10.0); got != 2 {
		t.Fatalf("CJK 35pt got %d, want 2", got)
	}

	// Emoji is 2 UTF-16 code units.
	if got := boundaryAtX("🎉a", 25.0, 10.0); got != 2 {
		t.Fatalf("emoji 25pt got %d, want 2", got)
	}
	if got := boundaryAtX("🎉a", 40.0, 10.0); got != 3 {
		t.Fatalf("emoji 40pt got %d, want 3", got)
	}

	m := defaultTextMeasurer{}
	lines := wrapText("Quarterly Revenue Summary Across All Regions", 120, 14, true, m)
	if len(lines) < 2 {
		t.Fatalf("expected wrapped lines, got %v", lines)
	}
	cjkLines := wrapText("这是一段包含中文标点，需要自动换行的标题。", 80, 14, false, m)
	if len(cjkLines) < 2 {
		t.Fatalf("expected wrapped CJK lines, got %v", cjkLines)
	}
	for _, l := range cjkLines {
		if strings.HasPrefix(l, "，") || strings.HasPrefix(l, "。") {
			t.Fatalf("kinsoku violated: line starts with punctuation: %q", l)
		}
	}

	trunc := truncateText("VeryLongCategoryLabelName", 60, 10.5, false, m)
	if !strings.HasSuffix(trunc, "…") {
		t.Fatalf("expected ellipsis truncation, got %q", trunc)
	}
}

func TestScaleAndFormatting(t *testing.T) {
	sc := buildNumericScale(12, 87, &AxisSpec{}, true, FormatNumber)
	if sc.DomainMin != 0.0 || sc.DomainMax < 87.0 || len(sc.Ticks) < 2 {
		t.Fatalf("unexpected linear scale: %+v", sc)
	}
	if math.Abs(sc.Normalize(sc.DomainMin)-0.0) > 1e-9 || math.Abs(sc.Normalize(sc.DomainMax)-1.0) > 1e-9 {
		t.Fatalf("normalize endpoints failed: %+v", sc)
	}

	logSc := buildNumericScale(1, 1000, &AxisSpec{Scale: AxisScaleLog}, false, FormatNumber)
	if logSc.Scale != AxisScaleLog || len(logSc.Ticks) < 3 {
		t.Fatalf("unexpected log scale: %+v", logSc)
	}
	if math.Abs(logSc.Normalize(10)-1.0/3.0) > 1e-6 {
		t.Fatalf("log normalize(10) expected 1/3, got %v", logSc.Normalize(10))
	}

	cases := []struct {
		v    float64
		fmt  NumberFormat
		sym  *string
		dec  *uint8
		want string
	}{
		{12345, FormatNumber, nil, nil, "12,345"},
		{1500000, FormatCompact, nil, nil, "1.5M"},
		{0.425, FormatPercent, nil, nil, "42.5%"},
		{2500, FormatCurrency, new("€"), nil, "€2.5K"},
		{0.0005, FormatDuration, nil, nil, "500us"},
		{0.25, FormatDuration, nil, nil, "250ms"},
		{125, FormatDuration, nil, nil, "2m 5s"},
		{7200, FormatDuration, nil, nil, "2h"},
		{172800, FormatDuration, nil, nil, "2d"},
	}
	for _, tc := range cases {
		if got := formatValue(tc.v, tc.fmt, tc.sym, tc.dec); got != tc.want {
			t.Fatalf("FormatValue(%v, %s) = %q, want %q", tc.v, tc.fmt, got, tc.want)
		}
	}
}

func TestStatsHelpers(t *testing.T) {
	st := computeBoxStats([]float64{10, 12, 14, 15, 16, 18, 20, 100})
	if st.Median != 15.5 {
		t.Fatalf("median got %v, want 15.5", st.Median)
	}
	if len(st.Outliers) != 1 || st.Outliers[0] != 100 {
		t.Fatalf("expected outlier [100], got %v", st.Outliers)
	}
	if st.Mean == nil || math.Abs(*st.Mean-25.625) > 1e-9 {
		t.Fatalf("unexpected mean: %v", st.Mean)
	}

	vals := []float64{1, 2, 2, 3, 4, 5, 5, 6, 7, 8, 9, 10}
	bins := computeHistogramBins(vals, new(5), nil, HistogramPercent)
	if len(bins) != 5 {
		t.Fatalf("expected 5 bins, got %d", len(bins))
	}
	totalPct := 0.0
	for _, b := range bins {
		totalPct += b.Height
	}
	if math.Abs(totalPct-1.0) > 1e-9 {
		t.Fatalf("percent bins should sum to 1.0, got %v", totalPct)
	}
}
