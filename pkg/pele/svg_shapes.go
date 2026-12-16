package pele

import (
	"math"

	"vibevalley.dev/vibevalley/pkg/pele/layout"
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
