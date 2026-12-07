package pele

import (
	"fmt"
	"math"
	"strings"

	"vibevalley.dev/vibevalley/kit/pele/layout"
)

type ShapeKind uint8

const (
	ShapeRect ShapeKind = iota
	ShapeRounded
	ShapeStadium
	ShapeFrRect
	ShapeCyl
	ShapeCircle
	ShapeDblCirc
	ShapeEllipse
	ShapeDiam
	ShapeHex
	ShapeOdd
	ShapeLeanR
	ShapeLeanL
	ShapeTrapB
	ShapeTrapT
	ShapeText
	ShapeSmCirc
	ShapeFCirc
	ShapeFrCirc
	ShapeFork
	ShapeNotchRect
	ShapeLinRect
	ShapeDivRect
	ShapeWinPane
	ShapeTri
	ShapeFlipTri
	ShapeSlRect
	ShapeNotchPent
	ShapeHourglass
	ShapeDelay
	ShapeHCyl
	ShapeCrossCirc
	ShapeStRect
	ShapeDoc
	ShapeFlag
	ShapeDatastore
	ShapeFolder
	ShapeBucket
	ShapeConsole
	ShapeBrowser
	ShapePerson
	ShapeBang
	ShapeCloud
	ShapeBrace
	ShapeBraceR
	ShapeBraces
	ShapeBolt
	ShapeLinCyl
	ShapeCurvTrap
	ShapeDocs
	ShapeBowRect
	ShapeTagRect
	ShapeTagDoc
	ShapeLinDoc
	ShapeCollapsedGroup
)

func ShapeKindFromCanonical(name string) ShapeKind {
	switch name {
	case "rect":
		return ShapeRect
	case "rounded":
		return ShapeRounded
	case "stadium":
		return ShapeStadium
	case "fr-rect":
		return ShapeFrRect
	case "cyl":
		return ShapeCyl
	case "circle":
		return ShapeCircle
	case "dbl-circ":
		return ShapeDblCirc
	case "ellipse":
		return ShapeEllipse
	case "diam":
		return ShapeDiam
	case "hex":
		return ShapeHex
	case "odd":
		return ShapeOdd
	case "lean-r":
		return ShapeLeanR
	case "lean-l":
		return ShapeLeanL
	case "trap-b":
		return ShapeTrapB
	case "trap-t":
		return ShapeTrapT
	case "text":
		return ShapeText
	case "sm-circ":
		return ShapeSmCirc
	case "f-circ":
		return ShapeFCirc
	case "fr-circ":
		return ShapeFrCirc
	case "fork":
		return ShapeFork
	case "notch-rect":
		return ShapeNotchRect
	case "lin-rect":
		return ShapeLinRect
	case "div-rect":
		return ShapeDivRect
	case "win-pane":
		return ShapeWinPane
	case "tri":
		return ShapeTri
	case "flip-tri":
		return ShapeFlipTri
	case "sl-rect":
		return ShapeSlRect
	case "notch-pent":
		return ShapeNotchPent
	case "hourglass":
		return ShapeHourglass
	case "delay":
		return ShapeDelay
	case "h-cyl":
		return ShapeHCyl
	case "cross-circ":
		return ShapeCrossCirc
	case "st-rect":
		return ShapeStRect
	case "doc":
		return ShapeDoc
	case "flag":
		return ShapeFlag
	case "datastore":
		return ShapeDatastore
	case "folder":
		return ShapeFolder
	case "bucket":
		return ShapeBucket
	case "console":
		return ShapeConsole
	case "browser":
		return ShapeBrowser
	case "person":
		return ShapePerson
	case "bang":
		return ShapeBang
	case "cloud":
		return ShapeCloud
	case "brace":
		return ShapeBrace
	case "brace-r":
		return ShapeBraceR
	case "braces":
		return ShapeBraces
	case "bolt":
		return ShapeBolt
	case "lin-cyl":
		return ShapeLinCyl
	case "curv-trap":
		return ShapeCurvTrap
	case "docs":
		return ShapeDocs
	case "bow-rect":
		return ShapeBowRect
	case "tag-rect":
		return ShapeTagRect
	case "tag-doc":
		return ShapeTagDoc
	case "lin-doc":
		return ShapeLinDoc
	case "collapsedGroup":
		return ShapeCollapsedGroup
	default:
		return ShapeRect
	}
}

func ShapeHasLabel(shape ShapeKind) bool {
	switch shape {
	case ShapeSmCirc, ShapeFCirc, ShapeFrCirc, ShapeFork, ShapeHourglass, ShapeCrossCirc, ShapeBolt:
		return false
	default:
		return true
	}
}

func ShapeFilled(shape ShapeKind) bool {
	switch shape {
	case ShapeText, ShapeBrace, ShapeBraceR, ShapeBraces:
		return false
	default:
		return true
	}
}

const (
	ShapePadX   = 18.0
	ShapePadY   = 12.0
	shapeCorner = 12.0
)

type ShapeSize struct {
	W  float64
	H  float64
	DY float64
}

func shapeBulge(t, half, depth float64) float64 {
	k := math.Min(math.Abs(t)/half, 1.0)
	return depth * (1.0 - math.Sqrt(1.0-k*k))
}

func roundInset(w, h float64, side int32, t float64) float64 {
	if (side & 1) != 0 {
		return shapeBulge(t, h/2.0, w/2.0)
	}
	return shapeBulge(t, w/2.0, h/2.0)
}

func capInset(w float64, side int32, t float64) float64 {
	if (side & 1) != 0 {
		return 0
	}
	ry := math.Max(6.0, math.Min(12.0, w/14.0))
	return shapeBulge(t, w/2.0, ry)
}

func triSize(tw, th float64, flip bool) ShapeSize {
	w := math.Max(1.6*tw+40.0, 80.0)
	h := (th + 10.0) / (1.0 - (tw+8.0)/w)
	dy := h/2.0 - 10.0 - th/2.0
	if flip {
		dy = -dy
	}
	return ShapeSize{W: w, H: h, DY: dy}
}

func boxSize(tw, th float64) ShapeSize {
	return ShapeSize{W: math.Max(tw+2.0*ShapePadX, 2.0*ShapePadX+12.0), H: th + 2.0*ShapePadY}
}

func CalcShapeSize(shape ShapeKind, tw, th float64) ShapeSize {
	switch shape {
	case ShapeRect, ShapeRounded, ShapeNotchRect, ShapeDatastore, ShapeTagRect:
		return boxSize(tw, th)
	case ShapeStadium:
		h := th + 2.0*ShapePadY
		return ShapeSize{W: tw + h*0.5 + 2.0*ShapePadX - 8.0, H: h}
	case ShapeFrRect:
		return ShapeSize{W: tw + 2.0*ShapePadX + 16.0, H: th + 2.0*ShapePadY}
	case ShapeCyl:
		w := math.Max(tw+2.0*ShapePadX, 56.0)
		ry := math.Max(6.0, math.Min(12.0, w/14.0))
		return ShapeSize{W: w, H: th + 2.0*ShapePadY + 2.0*ry, DY: ry / 2.0}
	case ShapeCircle:
		d := math.Max(math.Hypot(tw, th)+16.0, 44.0)
		return ShapeSize{W: d, H: d}
	case ShapeDblCirc:
		d := math.Max(math.Hypot(tw, th)+26.0, 54.0)
		return ShapeSize{W: d, H: d}
	case ShapeEllipse:
		return ShapeSize{W: tw*1.3 + 2.0*ShapePadX, H: th*1.2 + 2.0*ShapePadY}
	case ShapeDiam:
		a := tw + 16.0
		b := th + 8.0
		return ShapeSize{W: a + 1.6*b, H: a/1.6 + b}
	case ShapeHex, ShapeLeanR, ShapeLeanL, ShapeTrapB, ShapeTrapT:
		h := th + 2.0*ShapePadY
		return ShapeSize{W: tw + 2.0*ShapePadX + h/2.0, H: h}
	case ShapeOdd, ShapeDelay:
		h := th + 2.0*ShapePadY
		return ShapeSize{W: tw + 2.0*ShapePadX + h/4.0, H: h}
	case ShapeText:
		return ShapeSize{W: tw + 8.0, H: th + 8.0}
	case ShapeSmCirc, ShapeFCirc:
		return ShapeSize{W: 14.0, H: 14.0}
	case ShapeFrCirc:
		return ShapeSize{W: 18.0, H: 18.0}
	case ShapeFork:
		return ShapeSize{W: 72.0, H: 8.0}
	case ShapeLinRect:
		return ShapeSize{W: tw + 2.0*ShapePadX + 8.0, H: th + 2.0*ShapePadY}
	case ShapeDivRect:
		return ShapeSize{W: tw + 2.0*ShapePadX, H: th + 2.0*ShapePadY + 8.0, DY: 4.0}
	case ShapeWinPane:
		return ShapeSize{W: tw + 2.0*ShapePadX + 8.0, H: th + 2.0*ShapePadY + 8.0, DY: 4.0}
	case ShapeTri:
		return triSize(tw, th, false)
	case ShapeFlipTri:
		return triSize(tw, th, true)
	case ShapeSlRect:
		return ShapeSize{W: tw + 2.0*ShapePadX, H: th + 2.0*ShapePadY + 10.0, DY: 5.0}
	case ShapeNotchPent:
		return ShapeSize{W: tw + 2.0*ShapePadX, H: th + 2.0*ShapePadY}
	case ShapeHourglass:
		return ShapeSize{W: 32.0, H: 40.0}
	case ShapeHCyl:
		h := th + 2.0*ShapePadY
		rx := math.Min(h/4.0, 12.0)
		return ShapeSize{W: tw + 2.0*ShapePadX + 2.0*rx, H: h}
	case ShapeCrossCirc:
		return ShapeSize{W: 44.0, H: 44.0}
	case ShapeStRect:
		return ShapeSize{W: tw + 2.0*ShapePadX + 8.0, H: th + 2.0*ShapePadY + 8.0, DY: 4.0}
	case ShapeDoc, ShapeTagDoc:
		return ShapeSize{W: tw + 2.0*ShapePadX, H: th + 2.0*ShapePadY + 10.0, DY: -5.0}
	case ShapeFlag:
		return ShapeSize{W: tw + 2.0*ShapePadX, H: th + 2.0*ShapePadY + 16.0}
	case ShapeFolder:
		return ShapeSize{W: math.Max(tw+2.0*ShapePadX, 64.0), H: th + 2.0*ShapePadY + 8.0, DY: 4.0}
	case ShapeBucket:
		return ShapeSize{W: tw + 2.0*ShapePadX + 20.0, H: th + 2.0*ShapePadY + 10.0, DY: 3.0}
	case ShapeConsole, ShapeBrowser:
		return ShapeSize{W: math.Max(tw+2.0*ShapePadX, 72.0), H: th + 2.0*ShapePadY + 12.0, DY: 6.0}
	case ShapePerson:
		return ShapeSize{W: math.Max(tw+2.0*ShapePadX, 56.0), H: th + 2.0*ShapePadY + 26.0, DY: 13.0}
	case ShapeBang:
		return ShapeSize{W: tw + 2.0*ShapePadX + 28.0, H: th + 2.0*ShapePadY + 24.0}
	case ShapeCloud:
		return ShapeSize{W: tw + 2.0*ShapePadX + 32.0, H: th + 2.0*ShapePadY + 24.0}
	case ShapeBrace, ShapeBraceR:
		return ShapeSize{W: tw + 2.0*ShapePadX + 12.0, H: th + 2.0*ShapePadY}
	case ShapeBraces:
		return ShapeSize{W: tw + 2.0*ShapePadX + 24.0, H: th + 2.0*ShapePadY}
	case ShapeBolt:
		return ShapeSize{W: 36.0, H: 56.0}
	case ShapeLinCyl:
		w := math.Max(tw+2.0*ShapePadX, 56.0)
		ry := math.Max(6.0, math.Min(12.0, w/14.0))
		return ShapeSize{W: w, H: th + 2.0*ShapePadY + 2.0*ry + 8.0, DY: ry/2.0 + 4.0}
	case ShapeCurvTrap:
		h := th + 2.0*ShapePadY
		return ShapeSize{W: tw + 2.0*ShapePadX + h*0.6, H: h}
	case ShapeDocs:
		return ShapeSize{W: tw + 2.0*ShapePadX + 8.0, H: th + 2.0*ShapePadY + 18.0, DY: -1.0}
	case ShapeBowRect:
		h := th + 2.0*ShapePadY
		return ShapeSize{W: tw + 2.0*ShapePadX + h*0.4, H: h}
	case ShapeLinDoc:
		return ShapeSize{W: tw + 2.0*ShapePadX + 8.0, H: th + 2.0*ShapePadY + 10.0, DY: -5.0}
	case ShapeCollapsedGroup:
		return ShapeSize{W: tw + 2.0*ShapePadX + 8.0, H: th + 2.0*ShapePadY + 8.0, DY: -2.0}
	default:
		return boxSize(tw, th)
	}
}

func ShapeInset(shape ShapeKind, w, h float64, side int32, t float64) float64 {
	switch shape {
	case ShapeStadium:
		if (side & 1) != 0 {
			return shapeBulge(t, h/2.0, h/2.0)
		}
		return 0
	case ShapeCyl, ShapeLinCyl:
		return capInset(w, side, t)
	case ShapeCircle, ShapeDblCirc, ShapeEllipse, ShapeSmCirc, ShapeFCirc, ShapeFrCirc, ShapeCrossCirc:
		return roundInset(w, h, side, t)
	case ShapeDiam:
		if (side & 1) != 0 {
			return (math.Abs(t) * w) / h
		}
		return (math.Abs(t) * h) / w
	case ShapeHex:
		if (side & 1) != 0 {
			return math.Abs(t) / 2.0
		}
		return 0
	case ShapeOdd:
		if side == 3 {
			return h / 4.0
		}
		return 0
	case ShapeLeanR, ShapeLeanL, ShapeTrapB, ShapeTrapT:
		if (side & 1) != 0 {
			return h / 8.0
		}
		return 0
	case ShapeTri, ShapeFlipTri, ShapeBolt:
		if (side & 1) != 0 {
			return w / 4.0
		}
		return 0
	case ShapeSlRect:
		if side == 0 {
			return 5.0
		}
		return 0
	case ShapeHourglass:
		if (side & 1) != 0 {
			return w / 2.0
		}
		return 0
	case ShapeDoc, ShapeDocs, ShapeTagDoc, ShapeLinDoc:
		if side == 2 {
			return 10.0
		}
		return 0
	case ShapeFlag:
		if (side & 1) != 0 {
			return 0
		}
		return 8.0
	case ShapeBucket:
		if (side & 1) != 0 {
			return h / 12.0
		}
		return 0
	case ShapeBang:
		return 3.0
	case ShapeCloud:
		if (side & 1) != 0 {
			return 2.0
		}
		return 1.0
	case ShapeBowRect:
		if side == 1 {
			return h * 0.2
		}
		return 0
	default:
		return 0
	}
}

func ShapeSpan(shape ShapeKind, w, h float64, sideways bool) float64 {
	flat := func() float64 {
		if sideways {
			return h - 2.0*shapeCorner
		}
		return w - 2.0*shapeCorner
	}
	raw := 0.0
	switch shape {
	case ShapeRect, ShapeRounded, ShapeFrRect, ShapeText, ShapeNotchRect, ShapeLinRect, ShapeDivRect, ShapeWinPane,
		ShapeNotchPent, ShapeDatastore, ShapeConsole, ShapeBrowser, ShapeTagRect:
		raw = flat()
	case ShapeStadium:
		if sideways {
			raw = h * 0.6
		} else {
			raw = w - h
		}
	case ShapeCyl:
		if sideways {
			raw = h - 2.0*shapeCorner - 12.0
		} else {
			raw = w * 0.6
		}
	case ShapeLinCyl:
		if sideways {
			raw = h - 2.0*shapeCorner - 20.0
		} else {
			raw = w * 0.6
		}
	case ShapeCircle, ShapeDblCirc, ShapeEllipse, ShapeDiam, ShapeSmCirc, ShapeFCirc, ShapeFrCirc, ShapeCrossCirc:
		if sideways {
			raw = h * 0.6
		} else {
			raw = w * 0.6
		}
	case ShapeHex:
		if sideways {
			raw = h * 0.5
		} else {
			raw = w - h/2.0 - shapeCorner
		}
	case ShapeOdd:
		if !sideways {
			raw = w - 2.0*shapeCorner
		}
	case ShapeLeanR, ShapeLeanL, ShapeTrapB, ShapeTrapT:
		if !sideways {
			raw = w - h/2.0 - 2.0*shapeCorner
		}
	case ShapeFork:
		if sideways {
			raw = h - 8.0
		} else {
			raw = w - 8.0
		}
	case ShapeStRect:
		if sideways {
			raw = h - 2.0*shapeCorner - 8.0
		} else {
			raw = w - 2.0*shapeCorner - 8.0
		}
	}
	if raw < 0 {
		return 0
	}
	return raw
}

func EndSide(route []float64, at int, c *layout.CNode) int32 {
	dx := route[at] - c.X
	dy := route[at+1] - c.Y
	if math.Abs(math.Abs(dy)-c.H/2.0) < 0.5 {
		if dy < 0 {
			return 0
		}
		return 2
	}
	if math.Abs(math.Abs(dx)-c.W/2.0) < 0.5 {
		if dx < 0 {
			return 3
		}
		return 1
	}
	return -1
}

func InsetRoute(route []float64, at int, shape ShapeKind, w, h float64, c *layout.CNode) {
	if c.IsGroup {
		return
	}
	side := EndSide(route, at, c)
	if side == 0 || side == 2 {
		amount := ShapeInset(shape, w, h, side, route[at]-c.X) + (c.H-h)/2.0
		if side == 0 {
			route[at+1] += amount
		} else {
			route[at+1] -= amount
		}
	} else if side >= 0 {
		amount := ShapeInset(shape, w, h, side, route[at+1]-c.Y) + (c.W-w)/2.0
		if side == 3 {
			route[at] += amount
		} else {
			route[at] -= amount
		}
	}
}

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
		for i := 0; i < 3; i++ {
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
		for i := 0; i < 3; i++ {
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
		for i := 0; i < 3; i++ {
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
