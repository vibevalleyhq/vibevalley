package exporthtml

import (
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
)

const (
	exportChartWidth  = 640.0
	exportChartHeight = 300.0
)

var exportChartSeriesColors = [6]string{
	"#4D7A2A", "#2C6AA3", "#D9822B", "#A83A2C", "#6E56CF", "#0D9488",
}

// RenderChartSVG renders a pure-vector SVG chart for BlockKindTypeChart (bar, line, area).
func RenderChartSVG(title *string, kind protocol.ChartKind, labels []string, series []protocol.DocChartSeries) string {
	var svg strings.Builder
	svg.Grow(2048)

	fmt.Fprintf(&svg,
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %.0f %.0f" width="%.0f" height="%.0f">`+"\n",
		exportChartWidth, exportChartHeight, exportChartWidth, exportChartHeight,
	)
	fmt.Fprintf(&svg,
		`<rect x="0.5" y="0.5" width="%.0f" height="%.0f" rx="8" fill="#FFFFFF" stroke="#E5DDD0"/>`+"\n",
		exportChartWidth-1.0, exportChartHeight-1.0,
	)

	trimmedTitle := ""
	if title != nil {
		trimmedTitle = strings.TrimSpace(*title)
	}
	hasTitle := trimmedTitle != ""
	hasLegend := len(series) > 1
	topPad := 24.0
	if hasTitle {
		topPad = 44.0
	}
	bottomPad := 36.0
	if hasLegend {
		bottomPad = 54.0
	}
	leftPad := 54.0
	rightPad := 22.0
	plotW := math.Max(exportChartWidth-leftPad-rightPad, 40.0)
	plotH := math.Max(exportChartHeight-topPad-bottomPad, 40.0)

	if hasTitle {
		fmt.Fprintf(&svg,
			`<text x="18" y="26" font-family="PingFang SC, Helvetica Neue, sans-serif" font-size="13" font-weight="600" fill="#1F1914">%s</text>`+"\n",
			escapeXML(trimmedTitle),
		)
	}

	minVal, maxVal := computeChartBounds(series)
	const tickCount = 4
	for i := 0; i <= tickCount; i++ {
		frac := float64(i) / float64(tickCount)
		y := topPad + plotH*(1.0-frac)
		val := minVal + (maxVal-minVal)*frac
		fmt.Fprintf(&svg,
			`<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="#EDE7DC" stroke-width="1"/>`+"\n",
			leftPad, y, leftPad+plotW, y,
		)
		fmt.Fprintf(&svg,
			`<text x="%.1f" y="%.1f" text-anchor="end" font-family="Menlo, monospace" font-size="9.5" fill="#6E6257">%s</text>`+"\n",
			leftPad-8.0, y+3.0, formatChartTick(val),
		)
	}

	nCats := len(labels)
	for _, s := range series {
		if len(s.Data) > nCats {
			nCats = len(s.Data)
		}
	}
	if nCats < 1 {
		nCats = 1
	}

	yOf := func(v float64) float64 {
		span := math.Max(maxVal-minVal, 1e-9)
		norm := (v - minVal) / span
		if norm < 0 {
			norm = 0
		} else if norm > 1 {
			norm = 1
		}
		return topPad + plotH*(1.0-norm)
	}
	zeroY := yOf(0.0)

	switch kind {
	case protocol.ChartKindLine, protocol.ChartKindArea:
		isArea := kind == protocol.ChartKindArea
		type pt struct{ x, y float64 }
		for sIdx, s := range series {
			color := exportChartSeriesColors[sIdx%len(exportChartSeriesColors)]
			pts := make([]pt, 0, nCats)
			for cIdx := 0; cIdx < nCats; cIdx++ {
				var x float64
				if nCats == 1 {
					x = leftPad + plotW*0.5
				} else {
					x = leftPad + (float64(cIdx)/float64(nCats-1))*plotW
				}
				val := 0.0
				if cIdx < len(s.Data) {
					v := float64(s.Data[cIdx])
					if !math.IsNaN(v) && !math.IsInf(v, 0) {
						val = v
					}
				}
				pts = append(pts, pt{x: x, y: yOf(val)})
			}
			if isArea && len(pts) > 0 {
				var poly strings.Builder
				fmt.Fprintf(&poly, "%.1f,%.1f ", pts[0].x, zeroY)
				for _, p := range pts {
					fmt.Fprintf(&poly, "%.1f,%.1f ", p.x, p.y)
				}
				last := pts[len(pts)-1]
				fmt.Fprintf(&poly, "%.1f,%.1f", last.x, zeroY)
				fmt.Fprintf(&svg, `<polygon points="%s" fill="%s" fill-opacity="0.16"/>`+"\n", poly.String(), color)
			}
			if len(pts) > 0 {
				linePts := make([]string, len(pts))
				for i, p := range pts {
					linePts[i] = fmt.Sprintf("%.1f,%.1f", p.x, p.y)
				}
				fmt.Fprintf(&svg,
					`<polyline points="%s" fill="none" stroke="%s" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"/>`+"\n",
					strings.Join(linePts, " "), color,
				)
				for _, p := range pts {
					fmt.Fprintf(&svg,
						`<circle cx="%.1f" cy="%.1f" r="3.2" fill="#FFFFFF" stroke="%s" stroke-width="1.8"/>`+"\n",
						p.x, p.y, color,
					)
				}
			}
		}

	default: // ChartKindBar
		nSeries := max(len(series), 1)
		groupW := plotW / float64(nCats)
		usableW := math.Max(groupW*0.68, 8.0)
		barW := math.Max(usableW/float64(nSeries), 3.0)
		rectW := math.Max(barW-2.0, 2.0)
		for sIdx, s := range series {
			color := exportChartSeriesColors[sIdx%len(exportChartSeriesColors)]
			for cIdx := 0; cIdx < nCats; cIdx++ {
				val := 0.0
				if cIdx < len(s.Data) {
					v := float64(s.Data[cIdx])
					if !math.IsNaN(v) && !math.IsInf(v, 0) {
						val = v
					}
				}
				y := yOf(val)
				top := math.Min(y, zeroY)
				h := math.Max(math.Abs(y-zeroY), 1.5)
				groupStart := leftPad + float64(cIdx)*groupW + (groupW-usableW)*0.5
				x := groupStart + float64(sIdx)*barW
				fmt.Fprintf(&svg,
					`<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="2" fill="%s"/>`+"\n",
					x, top, rectW, h, color,
				)
			}
		}
	}

	for cIdx, label := range labels {
		var x float64
		if (kind == protocol.ChartKindLine || kind == protocol.ChartKindArea) && nCats > 1 {
			x = leftPad + (float64(cIdx)/float64(nCats-1))*plotW
		} else {
			x = leftPad + (float64(cIdx)+0.5)*(plotW/float64(nCats))
		}
		fmt.Fprintf(&svg,
			`<text x="%.1f" y="%.1f" text-anchor="middle" font-family="PingFang SC, Helvetica Neue, sans-serif" font-size="10" fill="#5E5247">%s</text>`+"\n",
			x, topPad+plotH+16.0, escapeXML(label),
		)
	}

	if hasLegend {
		lx := leftPad
		ly := exportChartHeight - 16.0
		for sIdx, s := range series {
			color := exportChartSeriesColors[sIdx%len(exportChartSeriesColors)]
			fmt.Fprintf(&svg, `<rect x="%.1f" y="%.1f" width="8" height="8" rx="2" fill="%s"/>`+"\n", lx, ly-7.0, color)
			fmt.Fprintf(&svg,
				`<text x="%.1f" y="%.1f" font-family="PingFang SC, Helvetica Neue, sans-serif" font-size="10" fill="#4A4037">%s</text>`+"\n",
				lx+12.0, ly, escapeXML(s.Name),
			)
			lx += 24.0 + math.Max(float64(utf8.RuneCountInString(s.Name))*7.0, 32.0)
			if lx > exportChartWidth-40.0 {
				break
			}
		}
	}

	svg.WriteString("</svg>\n")
	return svg.String()
}

func computeChartBounds(series []protocol.DocChartSeries) (float64, float64) {
	minV := 0.0
	maxV := 0.0
	for _, s := range series {
		for _, n := range s.Data {
			v := float64(n)
			if !math.IsNaN(v) && !math.IsInf(v, 0) {
				if v < minV {
					minV = v
				}
				if v > maxV {
					maxV = v
				}
			}
		}
	}
	if math.Abs(maxV-minV) < 1e-9 {
		maxV = minV + 10.0
	}
	return minV, maxV * 1.1
}

func formatChartTick(v float64) string {
	if math.Abs(v-math.Round(v)) < 0.05 {
		return fmt.Sprintf("%.0f", math.Round(v))
	}
	return fmt.Sprintf("%.1f", v)
}

func escapeXML(input string) string {
	var out strings.Builder
	out.Grow(len(input))
	for _, ch := range input {
		switch ch {
		case '&':
			out.WriteString("&amp;")
		case '<':
			out.WriteString("&lt;")
		case '>':
			out.WriteString("&gt;")
		case '"':
			out.WriteString("&quot;")
		case '\'':
			out.WriteString("&apos;")
		default:
			if unicode.IsControl(ch) && ch != '\n' && ch != '\t' {
				continue
			}
			out.WriteRune(ch)
		}
	}
	return out.String()
}
