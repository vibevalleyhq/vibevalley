package pele

import (
	"fmt"
	"math"
	"strings"
)

func svgPathEl(d, a string) string {
	return fmt.Sprintf(`<path d="%s"%s/>`, d, a)
}

func svgPolyEl(points []float64, a string) string {
	var d strings.Builder
	for i := 0; i+1 < len(points); i += 2 {
		if i > 0 {
			d.WriteByte(' ')
		}
		d.WriteString(intNum(points[i]))
		d.WriteByte(',')
		d.WriteString(intNum(points[i+1]))
	}
	return fmt.Sprintf(`<polygon points="%s"%s/>`, d.String(), a)
}

func svgRectEl(w, h float64, a, rx string) string {
	return fmt.Sprintf(`<rect %s%s%s/>`, rectBox(-w/2.0, -h/2.0, w, h), rx, a)
}

func svgBrace(x, h, dir float64, line string) string {
	y := h / 2.0
	k := 6.0 * dir
	return fmt.Sprintf(`<path d="M%s,%sq%s,0 %s,6V-6q0,6 %s,6q%s,0 %s,6V%sq0,6 %s,6" fill="none"%s/>`,
		intNum(x), intNum(-y), intNum(k), intNum(k), intNum(k), intNum(-k), intNum(-k), intNum(y-6.0), intNum(-k), line)
}

func svgWave(w, h float64, a string) string {
	x := w / 2.0
	top := -h / 2.0
	base := h/2.0 - 10.0
	q := w / 4.0
	return fmt.Sprintf(`<path d="M%s,%sH%sV%sq%s,-12 %s,0t%s,0Z"%s/>`,
		intNum(-x), intNum(top), intNum(x), intNum(base), intNum(-q), intNum(-2.0*q), intNum(-2.0*q), a)
}

func drawShape(shape shapeKind, w, h float64, a, line string, theme *SvgTheme) string {
	switch shape {
	case shapeRect:
		return svgRectEl(w, h, theme.Rounded(a), "")
	case shapeRounded:
		return svgRectEl(w, h, a, fmt.Sprintf(` rx="%s"`, intNum(math.Min(12.0, h/2.0))))
	case shapeStadium:
		return svgRectEl(w, h, a, fmt.Sprintf(` rx="%s"`, intNum(h/2.0)))
	case shapeFrRect:
		x := w/2.0 - 8.0
		return fmt.Sprintf(`%s<path d="M%s,%sV%sM%s,%sV%s" fill="none"%s/>`,
			svgRectEl(w, h, theme.Rounded(a), ""), intNum(-x), intNum(-h/2.0), intNum(h/2.0), intNum(x), intNum(-h/2.0), intNum(h/2.0), line)
	case shapeCyl:
		rx := w / 2.0
		ry := math.Max(6.0, math.Min(12.0, w/14.0))
		top := -h/2.0 + ry
		bottom := h/2.0 - ry
		return fmt.Sprintf(`<path d="M%s,%sA%s,%s 0 0 1 %s,%sV%sA%s,%s 0 0 1 %s,%sZ"%s/><path d="M%s,%sA%s,%s 0 0 0 %s,%s" fill="none"%s/>`,
			intNum(-rx), intNum(top), intNum(rx), intNum(ry), intNum(rx), intNum(top), intNum(bottom), intNum(rx), intNum(ry), intNum(-rx), intNum(bottom), a,
			intNum(-rx), intNum(top), intNum(rx), intNum(ry), intNum(rx), intNum(top), line)
	case shapeCircle, shapeSmCirc:
		return fmt.Sprintf(`<circle r="%s"%s/>`, intNum(w/2.0), a)
	case shapeDblCirc:
		return fmt.Sprintf(`<circle r="%s"%s/><circle r="%s" fill="none"%s/>`, intNum(w/2.0), a, intNum(w/2.0-5.0), line)
	case shapeEllipse:
		return fmt.Sprintf(`<ellipse rx="%s" ry="%s"%s/>`, intNum(w/2.0), intNum(h/2.0), a)
	case shapeDiam:
		return svgPolyEl([]float64{0, -h / 2.0, w / 2.0, 0, 0, h / 2.0, -w / 2.0, 0}, a)
	case shapeHex:
		m := h / 4.0
		return svgPolyEl([]float64{-w/2.0 + m, -h / 2.0, w/2.0 - m, -h / 2.0, w / 2.0, 0, w/2.0 - m, h / 2.0, -w/2.0 + m, h / 2.0, -w / 2.0, 0}, a)
	case shapeOdd:
		notch := h / 4.0
		return svgPolyEl([]float64{-w / 2.0, -h / 2.0, w / 2.0, -h / 2.0, w / 2.0, h / 2.0, -w / 2.0, h / 2.0, -w/2.0 + notch, 0}, a)
	case shapeLeanR:
		s := h / 4.0
		return svgPolyEl([]float64{-w/2.0 + s, -h / 2.0, w / 2.0, -h / 2.0, w/2.0 - s, h / 2.0, -w / 2.0, h / 2.0}, a)
	case shapeLeanL:
		s := h / 4.0
		return svgPolyEl([]float64{-w / 2.0, -h / 2.0, w/2.0 - s, -h / 2.0, w / 2.0, h / 2.0, -w/2.0 + s, h / 2.0}, a)
	case shapeTrapB:
		s := h / 4.0
		return svgPolyEl([]float64{-w/2.0 + s, -h / 2.0, w/2.0 - s, -h / 2.0, w / 2.0, h / 2.0, -w / 2.0, h / 2.0}, a)
	case shapeTrapT:
		s := h / 4.0
		return svgPolyEl([]float64{-w / 2.0, -h / 2.0, w / 2.0, -h / 2.0, w/2.0 - s, h / 2.0, -w/2.0 + s, h / 2.0}, a)
	case shapeText:
		return svgRectEl(w, h, ` fill="none" stroke="none"`, "")
	case shapeFCirc:
		return fmt.Sprintf(`<circle r="%s" fill="%s"%s/>`, intNum(w/2.0), theme.Line(), line)
	case shapeFrCirc:
		return fmt.Sprintf(`<circle r="%s"%s/><circle r="%s" fill="%s"%s/>`, intNum(w/2.0), a, intNum(w/2.0-4.0), theme.Line(), line)
	case shapeFork:
		return svgRectEl(w, h, fmt.Sprintf(` fill="%s"%s`, theme.Line(), line), ` rx="2"`)
	case shapeNotchRect:
		c := 10.0
		return svgPolyEl([]float64{-w/2.0 + c, -h / 2.0, w / 2.0, -h / 2.0, w / 2.0, h / 2.0, -w / 2.0, h / 2.0, -w / 2.0, -h/2.0 + c}, a)
	case shapeLinRect:
		return fmt.Sprintf(`%s<path d="M%s,%sV%s" fill="none"%s/>`, svgRectEl(w, h, theme.Rounded(a), ""), intNum(-w/2.0+8.0), intNum(-h/2.0), intNum(h/2.0), line)
	case shapeDivRect:
		return fmt.Sprintf(`%s<path d="M%s,%sH%s" fill="none"%s/>`, svgRectEl(w, h, theme.Rounded(a), ""), intNum(-w/2.0), intNum(-h/2.0+8.0), intNum(w/2.0), line)
	case shapeWinPane:
		return fmt.Sprintf(`%s<path d="M%s,%sV%sM%s,%sH%s" fill="none"%s/>`,
			svgRectEl(w, h, theme.Rounded(a), ""), intNum(-w/2.0+8.0), intNum(-h/2.0), intNum(h/2.0), intNum(-w/2.0), intNum(-h/2.0+8.0), intNum(w/2.0), line)
	case shapeTri:
		return svgPolyEl([]float64{0, -h / 2.0, w / 2.0, h / 2.0, -w / 2.0, h / 2.0}, a)
	case shapeFlipTri:
		return svgPolyEl([]float64{-w / 2.0, -h / 2.0, w / 2.0, -h / 2.0, 0, h / 2.0}, a)
	case shapeSlRect:
		return svgPolyEl([]float64{-w / 2.0, -h/2.0 + 10.0, w / 2.0, -h / 2.0, w / 2.0, h / 2.0, -w / 2.0, h / 2.0}, a)
	case shapeNotchPent:
		c := 10.0
		return svgPolyEl([]float64{-w/2.0 + c, -h / 2.0, w/2.0 - c, -h / 2.0, w / 2.0, -h/2.0 + c, w / 2.0, h / 2.0, -w / 2.0, h / 2.0, -w / 2.0, -h/2.0 + c}, a)
	case shapeHourglass:
		return svgPolyEl([]float64{-w / 2.0, -h / 2.0, w / 2.0, -h / 2.0, -w / 2.0, h / 2.0, w / 2.0, h / 2.0}, a)
	case shapeDelay:
		r := h / 2.0
		return svgPathEl(fmt.Sprintf("M%s,%sH%sA%s,%s 0 0 1 %s,%sH%sZ", intNum(-w/2.0), intNum(-r), intNum(w/2.0-r), intNum(r), intNum(r), intNum(w/2.0-r), intNum(r), intNum(-w/2.0)), a)
	case shapeHCyl:
		ry := h / 2.0
		rx := math.Min(h/4.0, 12.0)
		l := -w/2.0 + rx
		r := w/2.0 - rx
		return fmt.Sprintf(`<path d="M%s,%sH%sA%s,%s 0 0 1 %s,%sH%sA%s,%s 0 0 1 %s,%sZ"%s/><path d="M%s,%sA%s,%s 0 0 0 %s,%s" fill="none"%s/>`,
			intNum(l), intNum(-ry), intNum(r), intNum(rx), intNum(ry), intNum(r), intNum(ry), intNum(l), intNum(rx), intNum(ry), intNum(l), intNum(-ry), a,
			intNum(r), intNum(-ry), intNum(rx), intNum(ry), intNum(r), intNum(ry), line)
	case shapeCrossCirc:
		r := w / 2.0
		k := r * math.Sqrt2 / 2.0
		return fmt.Sprintf(`<circle r="%s"%s/><path d="M%s,%sL%s,%sM%s,%sL%s,%s" fill="none"%s/>`,
			intNum(r), a, intNum(-k), intNum(-k), intNum(k), intNum(k), intNum(k), intNum(-k), intNum(-k), intNum(k), line)
	case shapeStRect:
		bw := w - 8.0
		bh := h - 8.0
		rounded := theme.Rounded(a)
		var out strings.Builder
		for i := range 3 {
			x := -w/2.0 + float64(2-i)*4.0
			y := -h/2.0 + float64(i)*4.0
			out.WriteString(fmt.Sprintf(`<rect %s%s/>`, rectBox(x, y, bw, bh), rounded))
		}
		return out.String()
	case shapeDoc:
		return svgWave(w, h, a)
	case shapeFlag:
		x := w / 2.0
		y := h/2.0 - 8.0
		q := w / 4.0
		return svgPathEl(fmt.Sprintf("M%s,%sq%s,-10 %s,0t%s,0V%sq%s,10 %s,0t%s,0Z",
			intNum(-x), intNum(-y), intNum(q), intNum(2.0*q), intNum(2.0*q), intNum(y), intNum(-q), intNum(-2.0*q), intNum(-2.0*q)), a)
	case shapeDatastore:
		borderAttr := fmt.Sprintf(`stroke="%s"`, theme.Border())
		noStroke := strings.ReplaceAll(a, borderAttr, `stroke="none"`)
		return fmt.Sprintf(`%s<path d="M%s,%sH%sM%s,%sH%s" fill="none"%s/>`,
			svgRectEl(w, h, noStroke, ""), intNum(-w/2.0), intNum(-h/2.0), intNum(w/2.0), intNum(-w/2.0), intNum(h/2.0), intNum(w/2.0), line)
	case shapeFolder:
		x := w / 2.0
		y := h / 2.0
		tab := math.Min(w*0.4, 48.0)
		return svgPathEl(fmt.Sprintf("M%s,%sH%sL%s,%sH%sV%sH%sZ",
			intNum(-x), intNum(-y), intNum(-x+tab), intNum(-x+tab+8.0), intNum(-y+8.0), intNum(x), intNum(y), intNum(-x)), a)
	case shapeBucket:
		x := w / 2.0
		y := h / 2.0
		ry := 5.0
		taper := h / 6.0
		return fmt.Sprintf(`%s<path d="M%s,%sA%s,%s 0 0 0 %s,%s" fill="none"%s/>`,
			svgPathEl(fmt.Sprintf("M%s,%sA%s,%s 0 0 1 %s,%sL%s,%sA%s,%s 0 0 1 %s,%sZ",
				intNum(-x), intNum(-y+ry), intNum(x), intNum(ry), intNum(x), intNum(-y+ry), intNum(x-taper), intNum(y-ry), intNum(x-taper), intNum(ry), intNum(-x+taper), intNum(y-ry)), a),
			intNum(-x), intNum(-y+ry), intNum(x), intNum(ry), intNum(x), intNum(-y+ry), line)
	case shapeConsole:
		return fmt.Sprintf(`%s<path d="M%s,%sH%sM%s,%sl3,2.5l-3,2.5M%s,%sh4" fill="none"%s/>`,
			svgRectEl(w, h, theme.Rounded(a), ""), intNum(-w/2.0), intNum(-h/2.0+12.0), intNum(w/2.0), intNum(-w/2.0+7.0), intNum(-h/2.0+4.0), intNum(-w/2.0+13.0), intNum(-h/2.0+9.0), line)
	case shapeBrowser:
		var dots strings.Builder
		for i := range 3 {
			dots.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="1.5" fill="none"%s/>`,
				intNum(-w/2.0+8.0+float64(i)*7.0), intNum(-h/2.0+6.0), line))
		}
		return fmt.Sprintf(`%s<path d="M%s,%sH%s" fill="none"%s/>%s`,
			svgRectEl(w, h, theme.Rounded(a), ""), intNum(-w/2.0), intNum(-h/2.0+12.0), intNum(w/2.0), line, dots.String())
	case shapePerson:
		top := -h / 2.0
		return fmt.Sprintf(`<rect %s rx="12"%s/><circle cy="%s" r="13"%s/>`,
			rectBox(-w/2.0, top+26.0, w, h-26.0), a, intNum(top+14.0), a)
	case shapeBang:
		spikes := 14
		pts := make([]float64, 0, spikes*4)
		for i := 0; i < spikes*2; i++ {
			angle := (math.Pi*float64(i))/float64(spikes) - math.Pi/2.0
			k := 1.0
			if i%2 == 1 {
				k = 0.82
			}
			pts = append(pts, math.Cos(angle)*(w/2.0)*k, math.Sin(angle)*(h/2.0)*k)
		}
		return svgPolyEl(pts, a)
	case shapeCloud:
		x := w / 2.0
		y := h / 2.0
		r := y * 0.55
		return svgPathEl(fmt.Sprintf("M%s,%sA%s,%s 0 0 1 %s,%sA%s,%s 0 0 1 %s,%sA%s,%s 0 0 1 %s,%sA%s,%s 0 0 1 %s,%sZ",
			intNum(-x+r), intNum(y), intNum(r), intNum(r), intNum(-x+r*0.6), intNum(-y*0.1),
			intNum(x*0.42), intNum(y*0.7), intNum(-x*0.1), intNum(-y*0.72),
			intNum(x*0.4), intNum(y*0.62), intNum(x*0.62), intNum(-y*0.42),
			intNum(r*1.05), intNum(r*1.05), intNum(x-r), intNum(y)), a)
	case shapeBrace:
		return svgRectEl(w, h, ` fill="none" stroke="none"`, "") + svgBrace(-w/2.0+12.0, h, -1.0, line)
	case shapeBraceR:
		return svgRectEl(w, h, ` fill="none" stroke="none"`, "") + svgBrace(w/2.0-12.0, h, 1.0, line)
	case shapeBraces:
		return svgRectEl(w, h, ` fill="none" stroke="none"`, "") + svgBrace(-w/2.0+12.0, h, -1.0, line) + svgBrace(w/2.0-12.0, h, 1.0, line)
	case shapeBolt:
		return svgPolyEl([]float64{w * 0.15, -h / 2.0, -w / 2.0, h * 0.08, -w * 0.05, h * 0.08, -w * 0.15, h / 2.0, w / 2.0, -h * 0.08, w * 0.05, -h * 0.08}, a)
	case shapeLinCyl:
		rx := w / 2.0
		ry := math.Max(6.0, math.Min(12.0, w/14.0))
		top := -h/2.0 + ry
		bottom := h/2.0 - ry
		arc := func(y float64) string {
			return fmt.Sprintf("M%s,%sA%s,%s 0 0 0 %s,%s", intNum(-rx), intNum(y), intNum(rx), intNum(ry), intNum(rx), intNum(y))
		}
		return fmt.Sprintf(`%s<path d="%s%s" fill="none"%s/>`,
			svgPathEl(fmt.Sprintf("M%s,%sA%s,%s 0 0 1 %s,%sV%sA%s,%s 0 0 1 %s,%sZ",
				intNum(-rx), intNum(top), intNum(rx), intNum(ry), intNum(rx), intNum(top), intNum(bottom), intNum(rx), intNum(ry), intNum(-rx), intNum(bottom)), a),
			arc(top), arc(top+8.0), line)
	case shapeCurvTrap:
		x := w / 2.0
		y := h / 2.0
		k := h * 0.3
		return svgPathEl(fmt.Sprintf("M%s,%sH%sA%s,%s 0 0 1 %s,%sH%sL%s,0Z",
			intNum(-x+k), intNum(-y), intNum(x-k), intNum(k), intNum(y), intNum(x-k), intNum(y), intNum(-x+k), intNum(-x)), a)
	case shapeDocs:
		var out strings.Builder
		for i := range 3 {
			out.WriteString(fmt.Sprintf(`<g transform="translate(%d,%d)">%s</g>`, (1-i)*4, (i-1)*4, svgWave(w-8.0, h-8.0, a)))
		}
		return out.String()
	case shapeBowRect:
		x := w / 2.0
		y := h / 2.0
		k := h * 0.2
		return svgPathEl(fmt.Sprintf("M%s,%sH%sA%s,%s 0 0 0 %s,%sH%sA%s,%s 0 0 1 %s,%sZ",
			intNum(-x+k), intNum(-y), intNum(x), intNum(k), intNum(y), intNum(x), intNum(y), intNum(-x+k), intNum(k), intNum(y), intNum(-x+k), intNum(-y)), a)
	case shapeTagRect:
		return fmt.Sprintf(`%s<path d="M%s,%sL%s,%s" fill="none"%s/>`,
			svgRectEl(w, h, theme.Rounded(a), ""), intNum(w/2.0-12.0), intNum(h/2.0), intNum(w/2.0), intNum(h/2.0-12.0), line)
	case shapeTagDoc:
		return fmt.Sprintf(`%s<path d="M%s,%sL%s,%s" fill="none"%s/>`,
			svgWave(w, h, a), intNum(w/2.0-12.0), intNum(h/2.0-14.0), intNum(w/2.0), intNum(h/2.0-26.0), line)
	case shapeLinDoc:
		return fmt.Sprintf(`%s<path d="M%s,%sV%s" fill="none"%s/>`,
			svgWave(w, h, a), intNum(-w/2.0+8.0), intNum(-h/2.0), intNum(h/2.0-6.0), line)
	case shapeCollapsedGroup:
		rounded := theme.Rounded(a)
		return fmt.Sprintf(`<rect %s%s/><rect %s width="%s" height="%s"%s/>`,
			rectBox(-w/2.0+6.0, -h/2.0+8.0, w-12.0, h-8.0), rounded, xyAttrs(-w/2.0, -h/2.0), intNum(w), intNum(h-4.0), rounded)
	default:
		return svgRectEl(w, h, theme.Rounded(a), "")
	}
}
