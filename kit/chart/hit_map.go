package chart

import "math"

// NormRect is a normalized `[0.0, 1.0]` rectangle relative to the rendered chart viewport `(width, height)`.
type NormRect struct {
	X      float64
	Y      float64
	Width  float64
	Height float64
}

// NormRectFromSVG converts a pixel-space Rect to a normalized NormRect.
func NormRectFromSVG(r Rect, width, height float64) NormRect {
	w := math.Max(width, 1.0)
	h := math.Max(height, 1.0)
	return NormRect{
		X:      clampFloat(r.X/w, 0.0, 1.0),
		Y:      clampFloat(r.Y/h, 0.0, 1.0),
		Width:  clampFloat(r.Width/w, 0.0, 1.0),
		Height: clampFloat(r.Height/h, 0.0, 1.0),
	}
}

// Contains reports whether normalized point `(nx, ny)` lies within r.
func (r NormRect) Contains(nx, ny float64) bool {
	return nx >= r.X && nx <= r.X+r.Width && ny >= r.Y && ny <= r.Y+r.Height
}

// ChartSeriesMeta preserves series metadata for interactive legends and tooltips.
type ChartSeriesMeta struct {
	Index int
	Name  string
	Color string
}

// ChartDatumHit is a single datum coordinate and formatted telemetry inside a vertical column.
type ChartDatumHit struct {
	SeriesIndex    int
	SeriesName     string
	Color          string
	Value          *float64
	FormattedValue string
	Delta          *float64
	FormattedDelta *string
	XNorm          float64
	YNorm          float64
	RectNorm       *NormRect
}

// ChartColumnHit groups all series values at one X category/coordinate for vertical crosshairs.
type ChartColumnHit struct {
	Index   int
	Label   string
	XNorm   float64
	BandX0  float64
	BandX1  float64
	Entries []ChartDatumHit
}

// PieSectorGeometry holds polar sector metadata for pie/donut slice hit testing.
type PieSectorGeometry struct {
	CXNorm     float64
	CYNorm     float64
	InnerRNorm float64
	OuterRNorm float64
	StartRad   float64
	EndRad     float64
	Percent    float64
}

// ChartPointHit is an individual 2D hit target (horizontal bars, scatter/bubble, pie/donut, heatmap, stats).
type ChartPointHit struct {
	SeriesIndex    int
	SeriesName     string
	Category       string
	Color          string
	Value          float64
	FormattedValue string
	Delta          *float64
	FormattedDelta *string
	XNorm          float64
	YNorm          float64
	RectNorm       *NormRect
	PieSector      *PieSectorGeometry
}

// ChartHoverTarget is the result of hit-testing a normalized `(nx, ny)` cursor position.
type ChartHoverTarget struct {
	Title          string
	CrosshairXNorm *float64
	Entries        []ChartDatumHit
}

// ChartHitMap holds structured hit-test geometry emitted alongside rendered chart output.
type ChartHitMap struct {
	Width      float64
	Height     float64
	Plot       NormRect
	Categories []string
	Series     []ChartSeriesMeta
	Columns    []ChartColumnHit
	Points     []ChartPointHit
}

// NewChartHitMap creates a ChartHitMap for the given viewport dimensions.
func NewChartHitMap(width, height float64) ChartHitMap {
	return ChartHitMap{
		Width:  math.Max(width, 1.0),
		Height: math.Max(height, 1.0),
	}
}

// SetPlot records the normalized plot bounding box.
func (m *ChartHitMap) SetPlot(plot Rect) {
	m.Plot = NormRectFromSVG(plot, m.Width, m.Height)
}

// PushSeries appends a series metadata entry.
func (m *ChartHitMap) PushSeries(index int, name, color string) {
	m.Series = append(m.Series, ChartSeriesMeta{
		Index: index,
		Name:  name,
		Color: color,
	})
}

// NormX normalizes an X pixel coordinate into `[0.0, 1.0]`.
func (m *ChartHitMap) NormX(x float64) float64 {
	return clampFloat(x/m.Width, 0.0, 1.0)
}

// NormY normalizes a Y pixel coordinate into `[0.0, 1.0]`.
func (m *ChartHitMap) NormY(y float64) float64 {
	return clampFloat(y/m.Height, 0.0, 1.0)
}

// NormRect converts pixel coordinates to a normalized NormRect.
func (m *ChartHitMap) NormRect(x, y, w, h float64) NormRect {
	return NormRectFromSVG(Rect{X: x, Y: y, Width: w, Height: h}, m.Width, m.Height)
}

// HitTest resolves the hovered column or point at normalized coordinates `(nx, ny)` in `[0.0, 1.0]`.
// hiddenSeries may be nil when no series are hidden.
func (m *ChartHitMap) HitTest(nx, ny float64, hiddenSeries map[int]struct{}) *ChartHoverTarget {
	if !isFinite(nx) || !isFinite(ny) || nx < 0.0 || nx > 1.0 || ny < 0.0 || ny > 1.0 {
		return nil
	}
	if m.Plot.Width > 0.0 && m.Plot.Height > 0.0 {
		const pad = 0.025
		if nx < m.Plot.X-pad || nx > m.Plot.X+m.Plot.Width+pad || ny < m.Plot.Y-pad || ny > m.Plot.Y+m.Plot.Height+pad {
			return nil
		}
	}

	isHidden := func(idx int) bool {
		if hiddenSeries == nil {
			return false
		}
		_, ok := hiddenSeries[idx]
		return ok
	}

	if len(m.Columns) > 0 {
		var col *ChartColumnHit
		for i := range m.Columns {
			c := &m.Columns[i]
			if nx >= c.BandX0 && nx <= c.BandX1 {
				col = c
				break
			}
		}
		if col == nil {
			bestDist := math.Inf(1)
			for i := range m.Columns {
				c := &m.Columns[i]
				d := math.Abs(c.XNorm - nx)
				if d < bestDist {
					bestDist = d
					col = c
				}
			}
		}
		if col == nil {
			return nil
		}
		var entries []ChartDatumHit
		for _, e := range col.Entries {
			if !isHidden(e.SeriesIndex) && e.Value != nil {
				entries = append(entries, e)
			}
		}
		if len(entries) == 0 {
			return nil
		}
		cx := col.XNorm
		return &ChartHoverTarget{
			Title:          col.Label,
			CrosshairXNorm: &cx,
			Entries:        entries,
		}
	}

	if len(m.Points) > 0 {
		for i := range m.Points {
			p := &m.Points[i]
			if !isHidden(p.SeriesIndex) && p.RectNorm != nil && p.RectNorm.Contains(nx, ny) {
				return pointToTarget(p, nil)
			}
		}

		for i := range m.Points {
			p := &m.Points[i]
			if !isHidden(p.SeriesIndex) && p.PieSector != nil && hitPieSector(p.PieSector, nx, ny, m.Width, m.Height) {
				return pointToTarget(p, nil)
			}
		}

		// Nearest scatter/bubble point in aspect-adjusted distance.
		aspect := m.Width / m.Height
		var best *ChartPointHit
		bestDist := math.Inf(1)
		for i := range m.Points {
			p := &m.Points[i]
			if isHidden(p.SeriesIndex) {
				continue
			}
			dx := (p.XNorm - nx) * aspect
			dy := p.YNorm - ny
			dist := math.Sqrt(dx*dx + dy*dy)
			if dist <= 0.085 && dist < bestDist {
				bestDist = dist
				best = p
			}
		}
		if best != nil {
			cx := best.XNorm
			return pointToTarget(best, &cx)
		}
	}

	return nil
}

func pointToTarget(pt *ChartPointHit, crosshairXNorm *float64) *ChartHoverTarget {
	val := pt.Value
	return &ChartHoverTarget{
		Title:          pt.Category,
		CrosshairXNorm: crosshairXNorm,
		Entries: []ChartDatumHit{
			{
				SeriesIndex:    pt.SeriesIndex,
				SeriesName:     pt.SeriesName,
				Color:          pt.Color,
				Value:          &val,
				FormattedValue: pt.FormattedValue,
				Delta:          pt.Delta,
				FormattedDelta: pt.FormattedDelta,
				XNorm:          pt.XNorm,
				YNorm:          pt.YNorm,
				RectNorm:       pt.RectNorm,
			},
		},
	}
}

func hitPieSector(sec *PieSectorGeometry, nx, ny, width, height float64) bool {
	minDim := math.Max(math.Min(width, height), 1.0)
	dx := (nx - sec.CXNorm) * (width / minDim)
	dy := (ny - sec.CYNorm) * (height / minDim)
	r := math.Hypot(dx, dy)
	if r < sec.InnerRNorm || r > sec.OuterRNorm {
		return false
	}
	const fracPi2 = math.Pi / 2.0
	const tau = 2.0 * math.Pi
	angle := math.Atan2(dy, dx)
	// Pie starts at -FRAC_PI_2 and sweeps clockwise through TAU.
	for angle < -fracPi2-1e-6 {
		angle += tau
	}
	for angle > sec.EndRad+1e-6 && angle-tau >= -fracPi2-1e-6 {
		angle -= tau
	}
	return angle >= sec.StartRad-1e-6 && angle <= sec.EndRad+1e-6
}

// formatValueAndDelta computes delta against the previous non-null value in the same series and formats both.
func formatValueAndDelta(val float64, prevVal *float64, fmtKind NumberFormat, axis *AxisSpec) (string, *float64, *string) {
	effFmt := axis.Format.effective()
	if effFmt == FormatNumber {
		effFmt = fmtKind.effective()
	}
	formattedValue := FormatValue(val, effFmt, axis.CurrencySymbol, axis.Decimals)
	if prevVal == nil {
		return formattedValue, nil, nil
	}
	d := val - *prevVal
	if !isFinite(d) {
		return formattedValue, nil, nil
	}
	sign := ""
	if d > 0.0 {
		sign = "+"
	}
	body := FormatValue(d, effFmt, axis.CurrencySymbol, axis.Decimals)
	formattedDelta := sign + body
	return formattedValue, &d, &formattedDelta
}

type columnBand struct {
	xNorm  float64
	bandX0 float64
	bandX1 float64
}

// buildColumnBands builds uniform column horizontal hit bands `[bandX0, bandX1]` inside plot.
func buildColumnBands(xCoords []float64, plot Rect, width float64) []columnBand {
	w := math.Max(width, 1.0)
	count := len(xCoords)
	if count == 0 {
		return nil
	}
	bands := make([]columnBand, count)
	for i := 0; i < count; i++ {
		x := xCoords[i]
		left := plot.X
		if i > 0 {
			left = (xCoords[i-1] + x) * 0.5
		}
		right := plot.Right()
		if i+1 < count {
			right = (x + xCoords[i+1]) * 0.5
		}
		bands[i] = columnBand{
			xNorm:  clampFloat(x/w, 0.0, 1.0),
			bandX0: clampFloat(left/w, 0.0, 1.0),
			bandX1: clampFloat(right/w, 0.0, 1.0),
		}
	}
	return bands
}
