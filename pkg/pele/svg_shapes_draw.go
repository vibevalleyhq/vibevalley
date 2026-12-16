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
		d.WriteString(Num(points[i]))
		d.WriteByte(',')
		d.WriteString(Num(points[i+1]))
	}
	return fmt.Sprintf(`<polygon points="%s"%s/>`, d.String(), a)
}

func svgRectEl(w, h float64, a, rx string) string {
	return fmt.Sprintf(`<rect %s%s%s/>`, RectBox(-w/2.0, -h/2.0, w, h), rx, a)
}

func svgBrace(x, h, dir float64, line string) string {
	y := h / 2.0
	k := 6.0 * dir
	return fmt.Sprintf(`<path d="M%s,%sq%s,0 %s,6V-6q0,6 %s,6q%s,0 %s,6V%sq0,6 %s,6" fill="none"%s/>`,
		Num(x), Num(-y), Num(k), Num(k), Num(k), Num(-k), Num(-k), Num(y-6.0), Num(-k), line)
}

func svgWave(w, h float64, a string) string {
	x := w / 2.0
	top := -h / 2.0
	base := h/2.0 - 10.0
	q := w / 4.0
	return fmt.Sprintf(`<path d="M%s,%sH%sV%sq%s,-12 %s,0t%s,0Z"%s/>`,
		Num(-x), Num(top), Num(x), Num(base), Num(-q), Num(-2.0*q), Num(-2.0*q), a)
}

func DrawShape(shape ShapeKind, w, h float64, a, line string, theme *SvgTheme) string {
	switch shape {
	case ShapeRect:
		return svgRectEl(w, h, theme.Rounded(a), "")
	case ShapeRounded:
		return svgRectEl(w, h, a, fmt.Sprintf(` rx="%s"`, Num(math.Min(12.0, h/2.0))))
	case ShapeStadium:
		return svgRectEl(w, h, a, fmt.Sprintf(` rx="%s"`, Num(h/2.0)))
	case ShapeFrRect:
		x := w/2.0 - 8.0
		return fmt.Sprintf(`%s<path d="M%s,%sV%sM%s,%sV%s" fill="none"%s/>`,
			svgRectEl(w, h, theme.Rounded(a), ""), Num(-x), Num(-h/2.0), Num(h/2.0), Num(x), Num(-h/2.0), Num(h/2.0), line)
	case ShapeCyl:
		rx := w / 2.0
		ry := math.Max(6.0, math.Min(12.0, w/14.0))
		top := -h/2.0 + ry
		bottom := h/2.0 - ry
		return fmt.Sprintf(`<path d="M%s,%sA%s,%s 0 0 1 %s,%sV%sA%s,%s 0 0 1 %s,%sZ"%s/><path d="M%s,%sA%s,%s 0 0 0 %s,%s" fill="none"%s/>`,
			Num(-rx), Num(top), Num(rx), Num(ry), Num(rx), Num(top), Num(bottom), Num(rx), Num(ry), Num(-rx), Num(bottom), a,
			Num(-rx), Num(top), Num(rx), Num(ry), Num(rx), Num(top), line)
	case ShapeCircle, ShapeSmCirc:
		return fmt.Sprintf(`<circle r="%s"%s/>`, Num(w/2.0), a)
	case ShapeDblCirc:
		return fmt.Sprintf(`<circle r="%s"%s/><circle r="%s" fill="none"%s/>`, Num(w/2.0), a, Num(w/2.0-5.0), line)
	case ShapeEllipse:
		return fmt.Sprintf(`<ellipse rx="%s" ry="%s"%s/>`, Num(w/2.0), Num(h/2.0), a)
	case ShapeDiam:
		return svgPolyEl([]float64{0, -h / 2.0, w / 2.0, 0, 0, h / 2.0, -w / 2.0, 0}, a)
	case ShapeHex:
		m := h / 4.0
		return svgPolyEl([]float64{-w/2.0 + m, -h / 2.0, w/2.0 - m, -h / 2.0, w / 2.0, 0, w/2.0 - m, h / 2.0, -w/2.0 + m, h / 2.0, -w / 2.0, 0}, a)
	case ShapeOdd:
		notch := h / 4.0
		return svgPolyEl([]float64{-w / 2.0, -h / 2.0, w / 2.0, -h / 2.0, w / 2.0, h / 2.0, -w / 2.0, h / 2.0, -w/2.0 + notch, 0}, a)
	case ShapeLeanR:
		s := h / 4.0
		return svgPolyEl([]float64{-w/2.0 + s, -h / 2.0, w / 2.0, -h / 2.0, w/2.0 - s, h / 2.0, -w / 2.0, h / 2.0}, a)
	case ShapeLeanL:
		s := h / 4.0
		return svgPolyEl([]float64{-w / 2.0, -h / 2.0, w/2.0 - s, -h / 2.0, w / 2.0, h / 2.0, -w/2.0 + s, h / 2.0}, a)
	case ShapeTrapB:
		s := h / 4.0
		return svgPolyEl([]float64{-w/2.0 + s, -h / 2.0, w/2.0 - s, -h / 2.0, w / 2.0, h / 2.0, -w / 2.0, h / 2.0}, a)
	case ShapeTrapT:
		s := h / 4.0
		return svgPolyEl([]float64{-w / 2.0, -h / 2.0, w / 2.0, -h / 2.0, w/2.0 - s, h / 2.0, -w/2.0 + s, h / 2.0}, a)
	case ShapeText:
		return svgRectEl(w, h, ` fill="none" stroke="none"`, "")
	case ShapeFCirc:
		return fmt.Sprintf(`<circle r="%s" fill="%s"%s/>`, Num(w/2.0), theme.Line(), line)
	case ShapeFrCirc:
		return fmt.Sprintf(`<circle r="%s"%s/><circle r="%s" fill="%s"%s/>`, Num(w/2.0), a, Num(w/2.0-4.0), theme.Line(), line)
	case ShapeFork:
		return svgRectEl(w, h, fmt.Sprintf(` fill="%s"%s`, theme.Line(), line), ` rx="2"`)
	case ShapeNotchRect:
		c := 10.0
		return svgPolyEl([]float64{-w/2.0 + c, -h / 2.0, w / 2.0, -h / 2.0, w / 2.0, h / 2.0, -w / 2.0, h / 2.0, -w / 2.0, -h/2.0 + c}, a)
	case ShapeLinRect:
		return fmt.Sprintf(`%s<path d="M%s,%sV%s" fill="none"%s/>`, svgRectEl(w, h, theme.Rounded(a), ""), Num(-w/2.0+8.0), Num(-h/2.0), Num(h/2.0), line)
	case ShapeDivRect:
		return fmt.Sprintf(`%s<path d="M%s,%sH%s" fill="none"%s/>`, svgRectEl(w, h, theme.Rounded(a), ""), Num(-w/2.0), Num(-h/2.0+8.0), Num(w/2.0), line)
	case ShapeWinPane:
		return fmt.Sprintf(`%s<path d="M%s,%sV%sM%s,%sH%s" fill="none"%s/>`,
			svgRectEl(w, h, theme.Rounded(a), ""), Num(-w/2.0+8.0), Num(-h/2.0), Num(h/2.0), Num(-w/2.0), Num(-h/2.0+8.0), Num(w/2.0), line)
	case ShapeTri:
		return svgPolyEl([]float64{0, -h / 2.0, w / 2.0, h / 2.0, -w / 2.0, h / 2.0}, a)
	case ShapeFlipTri:
		return svgPolyEl([]float64{-w / 2.0, -h / 2.0, w / 2.0, -h / 2.0, 0, h / 2.0}, a)
	case ShapeSlRect:
		return svgPolyEl([]float64{-w / 2.0, -h/2.0 + 10.0, w / 2.0, -h / 2.0, w / 2.0, h / 2.0, -w / 2.0, h / 2.0}, a)
	case ShapeNotchPent:
		c := 10.0
		return svgPolyEl([]float64{-w/2.0 + c, -h / 2.0, w/2.0 - c, -h / 2.0, w / 2.0, -h/2.0 + c, w / 2.0, h / 2.0, -w / 2.0, h / 2.0, -w / 2.0, -h/2.0 + c}, a)
	case ShapeHourglass:
		return svgPolyEl([]float64{-w / 2.0, -h / 2.0, w / 2.0, -h / 2.0, -w / 2.0, h / 2.0, w / 2.0, h / 2.0}, a)
	case ShapeDelay:
		r := h / 2.0
		return svgPathEl(fmt.Sprintf("M%s,%sH%sA%s,%s 0 0 1 %s,%sH%sZ", Num(-w/2.0), Num(-r), Num(w/2.0-r), Num(r), Num(r), Num(w/2.0-r), Num(r), Num(-w/2.0)), a)
	case ShapeHCyl:
		ry := h / 2.0
		rx := math.Min(h/4.0, 12.0)
		l := -w/2.0 + rx
		r := w/2.0 - rx
		return fmt.Sprintf(`<path d="M%s,%sH%sA%s,%s 0 0 1 %s,%sH%sA%s,%s 0 0 1 %s,%sZ"%s/><path d="M%s,%sA%s,%s 0 0 0 %s,%s" fill="none"%s/>`,
			Num(l), Num(-ry), Num(r), Num(rx), Num(ry), Num(r), Num(ry), Num(l), Num(rx), Num(ry), Num(l), Num(-ry), a,
			Num(r), Num(-ry), Num(rx), Num(ry), Num(r), Num(ry), line)
	case ShapeCrossCirc:
		r := w / 2.0
		k := r * math.Sqrt2 / 2.0
		return fmt.Sprintf(`<circle r="%s"%s/><path d="M%s,%sL%s,%sM%s,%sL%s,%s" fill="none"%s/>`,
			Num(r), a, Num(-k), Num(-k), Num(k), Num(k), Num(k), Num(-k), Num(-k), Num(k), line)
	case ShapeStRect:
		bw := w - 8.0
		bh := h - 8.0
		rounded := theme.Rounded(a)
		var out strings.Builder
		for i := range 3 {
			x := -w/2.0 + float64(2-i)*4.0
			y := -h/2.0 + float64(i)*4.0
			out.WriteString(fmt.Sprintf(`<rect %s%s/>`, RectBox(x, y, bw, bh), rounded))
		}
		return out.String()
	case ShapeDoc:
		return svgWave(w, h, a)
	case ShapeFlag:
		x := w / 2.0
		y := h/2.0 - 8.0
		q := w / 4.0
		return svgPathEl(fmt.Sprintf("M%s,%sq%s,-10 %s,0t%s,0V%sq%s,10 %s,0t%s,0Z",
			Num(-x), Num(-y), Num(q), Num(2.0*q), Num(2.0*q), Num(y), Num(-q), Num(-2.0*q), Num(-2.0*q)), a)
	case ShapeDatastore:
		borderAttr := fmt.Sprintf(`stroke="%s"`, theme.Border())
		noStroke := strings.ReplaceAll(a, borderAttr, `stroke="none"`)
		return fmt.Sprintf(`%s<path d="M%s,%sH%sM%s,%sH%s" fill="none"%s/>`,
			svgRectEl(w, h, noStroke, ""), Num(-w/2.0), Num(-h/2.0), Num(w/2.0), Num(-w/2.0), Num(h/2.0), Num(w/2.0), line)
	case ShapeFolder:
		x := w / 2.0
		y := h / 2.0
		tab := math.Min(w*0.4, 48.0)
		return svgPathEl(fmt.Sprintf("M%s,%sH%sL%s,%sH%sV%sH%sZ",
			Num(-x), Num(-y), Num(-x+tab), Num(-x+tab+8.0), Num(-y+8.0), Num(x), Num(y), Num(-x)), a)
	case ShapeBucket:
		x := w / 2.0
		y := h / 2.0
		ry := 5.0
		taper := h / 6.0
		return fmt.Sprintf(`%s<path d="M%s,%sA%s,%s 0 0 0 %s,%s" fill="none"%s/>`,
			svgPathEl(fmt.Sprintf("M%s,%sA%s,%s 0 0 1 %s,%sL%s,%sA%s,%s 0 0 1 %s,%sZ",
				Num(-x), Num(-y+ry), Num(x), Num(ry), Num(x), Num(-y+ry), Num(x-taper), Num(y-ry), Num(x-taper), Num(ry), Num(-x+taper), Num(y-ry)), a),
			Num(-x), Num(-y+ry), Num(x), Num(ry), Num(x), Num(-y+ry), line)
	case ShapeConsole:
		return fmt.Sprintf(`%s<path d="M%s,%sH%sM%s,%sl3,2.5l-3,2.5M%s,%sh4" fill="none"%s/>`,
			svgRectEl(w, h, theme.Rounded(a), ""), Num(-w/2.0), Num(-h/2.0+12.0), Num(w/2.0), Num(-w/2.0+7.0), Num(-h/2.0+4.0), Num(-w/2.0+13.0), Num(-h/2.0+9.0), line)
	case ShapeBrowser:
		var dots strings.Builder
		for i := range 3 {
			dots.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="1.5" fill="none"%s/>`,
				Num(-w/2.0+8.0+float64(i)*7.0), Num(-h/2.0+6.0), line))
		}
		return fmt.Sprintf(`%s<path d="M%s,%sH%s" fill="none"%s/>%s`,
			svgRectEl(w, h, theme.Rounded(a), ""), Num(-w/2.0), Num(-h/2.0+12.0), Num(w/2.0), line, dots.String())
	case ShapePerson:
		top := -h / 2.0
		return fmt.Sprintf(`<rect %s rx="12"%s/><circle cy="%s" r="13"%s/>`,
			RectBox(-w/2.0, top+26.0, w, h-26.0), a, Num(top+14.0), a)
	case ShapeBang:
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
	case ShapeCloud:
		x := w / 2.0
		y := h / 2.0
		r := y * 0.55
		return svgPathEl(fmt.Sprintf("M%s,%sA%s,%s 0 0 1 %s,%sA%s,%s 0 0 1 %s,%sA%s,%s 0 0 1 %s,%sA%s,%s 0 0 1 %s,%sZ",
			Num(-x+r), Num(y), Num(r), Num(r), Num(-x+r*0.6), Num(-y*0.1),
			Num(x*0.42), Num(y*0.7), Num(-x*0.1), Num(-y*0.72),
			Num(x*0.4), Num(y*0.62), Num(x*0.62), Num(-y*0.42),
			Num(r*1.05), Num(r*1.05), Num(x-r), Num(y)), a)
	case ShapeBrace:
		return svgRectEl(w, h, ` fill="none" stroke="none"`, "") + svgBrace(-w/2.0+12.0, h, -1.0, line)
	case ShapeBraceR:
		return svgRectEl(w, h, ` fill="none" stroke="none"`, "") + svgBrace(w/2.0-12.0, h, 1.0, line)
	case ShapeBraces:
		return svgRectEl(w, h, ` fill="none" stroke="none"`, "") + svgBrace(-w/2.0+12.0, h, -1.0, line) + svgBrace(w/2.0-12.0, h, 1.0, line)
	case ShapeBolt:
		return svgPolyEl([]float64{w * 0.15, -h / 2.0, -w / 2.0, h * 0.08, -w * 0.05, h * 0.08, -w * 0.15, h / 2.0, w / 2.0, -h * 0.08, w * 0.05, -h * 0.08}, a)
	case ShapeLinCyl:
		rx := w / 2.0
		ry := math.Max(6.0, math.Min(12.0, w/14.0))
		top := -h/2.0 + ry
		bottom := h/2.0 - ry
		arc := func(y float64) string {
			return fmt.Sprintf("M%s,%sA%s,%s 0 0 0 %s,%s", Num(-rx), Num(y), Num(rx), Num(ry), Num(rx), Num(y))
		}
		return fmt.Sprintf(`%s<path d="%s%s" fill="none"%s/>`,
			svgPathEl(fmt.Sprintf("M%s,%sA%s,%s 0 0 1 %s,%sV%sA%s,%s 0 0 1 %s,%sZ",
				Num(-rx), Num(top), Num(rx), Num(ry), Num(rx), Num(top), Num(bottom), Num(rx), Num(ry), Num(-rx), Num(bottom)), a),
			arc(top), arc(top+8.0), line)
	case ShapeCurvTrap:
		x := w / 2.0
		y := h / 2.0
		k := h * 0.3
		return svgPathEl(fmt.Sprintf("M%s,%sH%sA%s,%s 0 0 1 %s,%sH%sL%s,0Z",
			Num(-x+k), Num(-y), Num(x-k), Num(k), Num(y), Num(x-k), Num(y), Num(-x+k), Num(-x)), a)
	case ShapeDocs:
		var out strings.Builder
		for i := range 3 {
			out.WriteString(fmt.Sprintf(`<g transform="translate(%d,%d)">%s</g>`, (1-i)*4, (i-1)*4, svgWave(w-8.0, h-8.0, a)))
		}
		return out.String()
	case ShapeBowRect:
		x := w / 2.0
		y := h / 2.0
		k := h * 0.2
		return svgPathEl(fmt.Sprintf("M%s,%sH%sA%s,%s 0 0 0 %s,%sH%sA%s,%s 0 0 1 %s,%sZ",
			Num(-x+k), Num(-y), Num(x), Num(k), Num(y), Num(x), Num(y), Num(-x+k), Num(k), Num(y), Num(-x+k), Num(-y)), a)
	case ShapeTagRect:
		return fmt.Sprintf(`%s<path d="M%s,%sL%s,%s" fill="none"%s/>`,
			svgRectEl(w, h, theme.Rounded(a), ""), Num(w/2.0-12.0), Num(h/2.0), Num(w/2.0), Num(h/2.0-12.0), line)
	case ShapeTagDoc:
		return fmt.Sprintf(`%s<path d="M%s,%sL%s,%s" fill="none"%s/>`,
			svgWave(w, h, a), Num(w/2.0-12.0), Num(h/2.0-14.0), Num(w/2.0), Num(h/2.0-26.0), line)
	case ShapeLinDoc:
		return fmt.Sprintf(`%s<path d="M%s,%sV%s" fill="none"%s/>`,
			svgWave(w, h, a), Num(-w/2.0+8.0), Num(-h/2.0), Num(h/2.0-6.0), line)
	case ShapeCollapsedGroup:
		rounded := theme.Rounded(a)
		return fmt.Sprintf(`<rect %s%s/><rect %s width="%s" height="%s"%s/>`,
			RectBox(-w/2.0+6.0, -h/2.0+8.0, w-12.0, h-8.0), rounded, XYAttrs(-w/2.0, -h/2.0), Num(w), Num(h-4.0), rounded)
	default:
		return svgRectEl(w, h, theme.Rounded(a), "")
	}
}
