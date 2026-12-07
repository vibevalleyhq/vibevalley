package chart

import (
	"fmt"
	"math"
	"strings"
)

// buildCurvePath builds an open SVG path (`M...`) through pts using the requested interpolation.
// For Smooth, applies Fritsch-Carlson monotone cubic Hermite interpolation so the curve
// preserves monotonicity and never overshoots extrema.
func buildCurvePath(pts [][2]float64, interp Interpolation) string {
	if len(pts) < 2 {
		return ""
	}
	var d strings.Builder
	d.Grow(len(pts) * 24)
	fmt.Fprintf(&d, "M%s %s", fmtNum(pts[0][0]), fmtNum(pts[0][1]))
	appendCurveSegments(&d, pts, interp)
	return d.String()
}

// appendCurveSegments appends path segments starting from pts[0] (already positioned) through pts[1:].
func appendCurveSegments(d *strings.Builder, pts [][2]float64, interp Interpolation) {
	if len(pts) < 2 {
		return
	}
	switch interp.effective() {
	case InterpLinear:
		for _, pt := range pts[1:] {
			fmt.Fprintf(d, "L%s %s", fmtNum(pt[0]), fmtNum(pt[1]))
		}
	case InterpStep:
		for i := 0; i < len(pts)-1; i++ {
			y0 := pts[i][1]
			x1, y1 := pts[i+1][0], pts[i+1][1]
			fmt.Fprintf(d, "L%s %sL%s %s", fmtNum(x1), fmtNum(y0), fmtNum(x1), fmtNum(y1))
		}
	case InterpStepBefore:
		for i := 0; i < len(pts)-1; i++ {
			x0 := pts[i][0]
			x1, y1 := pts[i+1][0], pts[i+1][1]
			fmt.Fprintf(d, "L%s %sL%s %s", fmtNum(x0), fmtNum(y1), fmtNum(x1), fmtNum(y1))
		}
	case InterpStepMiddle:
		for i := 0; i < len(pts)-1; i++ {
			x0, y0 := pts[i][0], pts[i][1]
			x1, y1 := pts[i+1][0], pts[i+1][1]
			xm := (x0 + x1) * 0.5
			fmt.Fprintf(d, "L%s %sL%s %sL%s %s", fmtNum(xm), fmtNum(y0), fmtNum(xm), fmtNum(y1), fmtNum(x1), fmtNum(y1))
		}
	case InterpSmooth:
		if len(pts) == 2 {
			fmt.Fprintf(d, "L%s %s", fmtNum(pts[1][0]), fmtNum(pts[1][1]))
			return
		}
		n := len(pts)
		dx := make([]float64, n-1)
		dy := make([]float64, n-1)
		slope := make([]float64, n-1)

		for i := 0; i < n-1; i++ {
			dx[i] = pts[i+1][0] - pts[i][0]
			dy[i] = pts[i+1][1] - pts[i][1]
			if math.Abs(dx[i]) < 1e-9 {
				slope[i] = 0.0
			} else {
				slope[i] = dy[i] / dx[i]
			}
		}

		m := make([]float64, n)
		m[0] = slope[0]
		m[n-1] = slope[n-2]
		for i := 1; i < n-1; i++ {
			if slope[i-1]*slope[i] <= 0.0 {
				m[i] = 0.0
			} else {
				m[i] = (slope[i-1] + slope[i]) * 0.5
			}
		}

		// Fritsch-Carlson overshoot clamping.
		for i := 0; i < n-1; i++ {
			if math.Abs(slope[i]) < 1e-12 {
				m[i] = 0.0
				m[i+1] = 0.0
			} else {
				alpha := m[i] / slope[i]
				beta := m[i+1] / slope[i]
				sq := alpha*alpha + beta*beta
				if sq > 9.0 {
					tau := 3.0 / math.Sqrt(sq)
					m[i] = tau * alpha * slope[i]
					m[i+1] = tau * beta * slope[i]
				}
			}
		}

		for i := 0; i < n-1; i++ {
			h := dx[i]
			x0, y0 := pts[i][0], pts[i][1]
			x1, y1 := pts[i+1][0], pts[i+1][1]
			cp1x := x0 + h/3.0
			cp1y := y0 + m[i]*h/3.0
			cp2x := x1 - h/3.0
			cp2y := y1 - m[i+1]*h/3.0
			fmt.Fprintf(d, "C%s %s %s %s %s %s",
				fmtNum(cp1x), fmtNum(cp1y),
				fmtNum(cp2x), fmtNum(cp2y),
				fmtNum(x1), fmtNum(y1),
			)
		}
	}
}

// buildAreaBandPath builds a closed SVG area path between top (left-to-right) and bottom (left-to-right),
// tracing bottom in reverse so stacked bands lock without gaps.
func buildAreaBandPath(top, bottom [][2]float64, interp Interpolation) string {
	if len(top) < 2 || len(top) != len(bottom) {
		return ""
	}
	var d strings.Builder
	d.Grow(len(top) * 48)
	d.WriteString(buildCurvePath(top, interp))
	lastBot := bottom[len(bottom)-1]
	fmt.Fprintf(&d, "L%s %s", fmtNum(lastBot[0]), fmtNum(lastBot[1]))

	revBottom := make([][2]float64, len(bottom))
	for i := range bottom {
		revBottom[i] = bottom[len(bottom)-1-i]
	}
	revInterp := interp.effective()
	switch revInterp {
	case InterpStep:
		revInterp = InterpStepBefore
	case InterpStepBefore:
		revInterp = InterpStep
	}
	appendCurveSegments(&d, revBottom, revInterp)
	d.WriteByte('Z')
	return d.String()
}
