package pele

import (
	"math"

	"vibevalley.dev/vibevalley/pkg/pele/layout"
)

type shapeKind uint8

const (
	shapeRect shapeKind = iota
	shapeRounded
	shapeStadium
	shapeFrRect
	shapeCyl
	shapeCircle
	shapeDblCirc
	shapeEllipse
	shapeDiam
	shapeHex
	shapeOdd
	shapeLeanR
	shapeLeanL
	shapeTrapB
	shapeTrapT
	shapeText
	shapeSmCirc
	shapeFCirc
	shapeFrCirc
	shapeFork
	shapeNotchRect
	shapeLinRect
	shapeDivRect
	shapeWinPane
	shapeTri
	shapeFlipTri
	shapeSlRect
	shapeNotchPent
	shapeHourglass
	shapeDelay
	shapeHCyl
	shapeCrossCirc
	shapeStRect
	shapeDoc
	shapeFlag
	shapeDatastore
	shapeFolder
	shapeBucket
	shapeConsole
	shapeBrowser
	shapePerson
	shapeBang
	shapeCloud
	shapeBrace
	shapeBraceR
	shapeBraces
	shapeBolt
	shapeLinCyl
	shapeCurvTrap
	shapeDocs
	shapeBowRect
	shapeTagRect
	shapeTagDoc
	shapeLinDoc
	shapeCollapsedGroup
)

func shapeKindFromCanonical(name string) shapeKind {
	switch name {
	case "rect":
		return shapeRect
	case "rounded":
		return shapeRounded
	case "stadium":
		return shapeStadium
	case "fr-rect":
		return shapeFrRect
	case "cyl":
		return shapeCyl
	case "circle":
		return shapeCircle
	case "dbl-circ":
		return shapeDblCirc
	case "ellipse":
		return shapeEllipse
	case "diam":
		return shapeDiam
	case "hex":
		return shapeHex
	case "odd":
		return shapeOdd
	case "lean-r":
		return shapeLeanR
	case "lean-l":
		return shapeLeanL
	case "trap-b":
		return shapeTrapB
	case "trap-t":
		return shapeTrapT
	case "text":
		return shapeText
	case "sm-circ":
		return shapeSmCirc
	case "f-circ":
		return shapeFCirc
	case "fr-circ":
		return shapeFrCirc
	case "fork":
		return shapeFork
	case "notch-rect":
		return shapeNotchRect
	case "lin-rect":
		return shapeLinRect
	case "div-rect":
		return shapeDivRect
	case "win-pane":
		return shapeWinPane
	case "tri":
		return shapeTri
	case "flip-tri":
		return shapeFlipTri
	case "sl-rect":
		return shapeSlRect
	case "notch-pent":
		return shapeNotchPent
	case "hourglass":
		return shapeHourglass
	case "delay":
		return shapeDelay
	case "h-cyl":
		return shapeHCyl
	case "cross-circ":
		return shapeCrossCirc
	case "st-rect":
		return shapeStRect
	case "doc":
		return shapeDoc
	case "flag":
		return shapeFlag
	case "datastore":
		return shapeDatastore
	case "folder":
		return shapeFolder
	case "bucket":
		return shapeBucket
	case "console":
		return shapeConsole
	case "browser":
		return shapeBrowser
	case "person":
		return shapePerson
	case "bang":
		return shapeBang
	case "cloud":
		return shapeCloud
	case "brace":
		return shapeBrace
	case "brace-r":
		return shapeBraceR
	case "braces":
		return shapeBraces
	case "bolt":
		return shapeBolt
	case "lin-cyl":
		return shapeLinCyl
	case "curv-trap":
		return shapeCurvTrap
	case "docs":
		return shapeDocs
	case "bow-rect":
		return shapeBowRect
	case "tag-rect":
		return shapeTagRect
	case "tag-doc":
		return shapeTagDoc
	case "lin-doc":
		return shapeLinDoc
	case "collapsedGroup":
		return shapeCollapsedGroup
	default:
		return shapeRect
	}
}

func shapeHasLabel(shape shapeKind) bool {
	switch shape {
	case shapeSmCirc, shapeFCirc, shapeFrCirc, shapeFork, shapeHourglass, shapeCrossCirc, shapeBolt:
		return false
	default:
		return true
	}
}

func shapeFilled(shape shapeKind) bool {
	switch shape {
	case shapeText, shapeBrace, shapeBraceR, shapeBraces:
		return false
	default:
		return true
	}
}

const (
	shapePadX   = 18.0
	shapePadY   = 12.0
	shapeCorner = 12.0
)

type shapeSize struct {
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

func triSize(tw, th float64, flip bool) shapeSize {
	w := math.Max(1.6*tw+40.0, 80.0)
	h := (th + 10.0) / (1.0 - (tw+8.0)/w)
	dy := h/2.0 - 10.0 - th/2.0
	if flip {
		dy = -dy
	}
	return shapeSize{W: w, H: h, DY: dy}
}

func boxSize(tw, th float64) shapeSize {
	return shapeSize{W: math.Max(tw+2.0*shapePadX, 2.0*shapePadX+12.0), H: th + 2.0*shapePadY}
}

func calcShapeSize(shape shapeKind, tw, th float64) shapeSize {
	switch shape {
	case shapeRect, shapeRounded, shapeNotchRect, shapeDatastore, shapeTagRect:
		return boxSize(tw, th)
	case shapeStadium:
		h := th + 2.0*shapePadY
		return shapeSize{W: tw + h*0.5 + 2.0*shapePadX - 8.0, H: h}
	case shapeFrRect:
		return shapeSize{W: tw + 2.0*shapePadX + 16.0, H: th + 2.0*shapePadY}
	case shapeCyl:
		w := math.Max(tw+2.0*shapePadX, 56.0)
		ry := math.Max(6.0, math.Min(12.0, w/14.0))
		return shapeSize{W: w, H: th + 2.0*shapePadY + 2.0*ry, DY: ry / 2.0}
	case shapeCircle:
		d := math.Max(math.Hypot(tw, th)+16.0, 44.0)
		return shapeSize{W: d, H: d}
	case shapeDblCirc:
		d := math.Max(math.Hypot(tw, th)+26.0, 54.0)
		return shapeSize{W: d, H: d}
	case shapeEllipse:
		return shapeSize{W: tw*1.3 + 2.0*shapePadX, H: th*1.2 + 2.0*shapePadY}
	case shapeDiam:
		a := tw + 16.0
		b := th + 8.0
		return shapeSize{W: a + 1.6*b, H: a/1.6 + b}
	case shapeHex, shapeLeanR, shapeLeanL, shapeTrapB, shapeTrapT:
		h := th + 2.0*shapePadY
		return shapeSize{W: tw + 2.0*shapePadX + h/2.0, H: h}
	case shapeOdd, shapeDelay:
		h := th + 2.0*shapePadY
		return shapeSize{W: tw + 2.0*shapePadX + h/4.0, H: h}
	case shapeText:
		return shapeSize{W: tw + 8.0, H: th + 8.0}
	case shapeSmCirc, shapeFCirc:
		return shapeSize{W: 14.0, H: 14.0}
	case shapeFrCirc:
		return shapeSize{W: 18.0, H: 18.0}
	case shapeFork:
		return shapeSize{W: 72.0, H: 8.0}
	case shapeLinRect:
		return shapeSize{W: tw + 2.0*shapePadX + 8.0, H: th + 2.0*shapePadY}
	case shapeDivRect:
		return shapeSize{W: tw + 2.0*shapePadX, H: th + 2.0*shapePadY + 8.0, DY: 4.0}
	case shapeWinPane:
		return shapeSize{W: tw + 2.0*shapePadX + 8.0, H: th + 2.0*shapePadY + 8.0, DY: 4.0}
	case shapeTri:
		return triSize(tw, th, false)
	case shapeFlipTri:
		return triSize(tw, th, true)
	case shapeSlRect:
		return shapeSize{W: tw + 2.0*shapePadX, H: th + 2.0*shapePadY + 10.0, DY: 5.0}
	case shapeNotchPent:
		return shapeSize{W: tw + 2.0*shapePadX, H: th + 2.0*shapePadY}
	case shapeHourglass:
		return shapeSize{W: 32.0, H: 40.0}
	case shapeHCyl:
		h := th + 2.0*shapePadY
		rx := math.Min(h/4.0, 12.0)
		return shapeSize{W: tw + 2.0*shapePadX + 2.0*rx, H: h}
	case shapeCrossCirc:
		return shapeSize{W: 44.0, H: 44.0}
	case shapeStRect:
		return shapeSize{W: tw + 2.0*shapePadX + 8.0, H: th + 2.0*shapePadY + 8.0, DY: 4.0}
	case shapeDoc, shapeTagDoc:
		return shapeSize{W: tw + 2.0*shapePadX, H: th + 2.0*shapePadY + 10.0, DY: -5.0}
	case shapeFlag:
		return shapeSize{W: tw + 2.0*shapePadX, H: th + 2.0*shapePadY + 16.0}
	case shapeFolder:
		return shapeSize{W: math.Max(tw+2.0*shapePadX, 64.0), H: th + 2.0*shapePadY + 8.0, DY: 4.0}
	case shapeBucket:
		return shapeSize{W: tw + 2.0*shapePadX + 20.0, H: th + 2.0*shapePadY + 10.0, DY: 3.0}
	case shapeConsole, shapeBrowser:
		return shapeSize{W: math.Max(tw+2.0*shapePadX, 72.0), H: th + 2.0*shapePadY + 12.0, DY: 6.0}
	case shapePerson:
		return shapeSize{W: math.Max(tw+2.0*shapePadX, 56.0), H: th + 2.0*shapePadY + 26.0, DY: 13.0}
	case shapeBang:
		return shapeSize{W: tw + 2.0*shapePadX + 28.0, H: th + 2.0*shapePadY + 24.0}
	case shapeCloud:
		return shapeSize{W: tw + 2.0*shapePadX + 32.0, H: th + 2.0*shapePadY + 24.0}
	case shapeBrace, shapeBraceR:
		return shapeSize{W: tw + 2.0*shapePadX + 12.0, H: th + 2.0*shapePadY}
	case shapeBraces:
		return shapeSize{W: tw + 2.0*shapePadX + 24.0, H: th + 2.0*shapePadY}
	case shapeBolt:
		return shapeSize{W: 36.0, H: 56.0}
	case shapeLinCyl:
		w := math.Max(tw+2.0*shapePadX, 56.0)
		ry := math.Max(6.0, math.Min(12.0, w/14.0))
		return shapeSize{W: w, H: th + 2.0*shapePadY + 2.0*ry + 8.0, DY: ry/2.0 + 4.0}
	case shapeCurvTrap:
		h := th + 2.0*shapePadY
		return shapeSize{W: tw + 2.0*shapePadX + h*0.6, H: h}
	case shapeDocs:
		return shapeSize{W: tw + 2.0*shapePadX + 8.0, H: th + 2.0*shapePadY + 18.0, DY: -1.0}
	case shapeBowRect:
		h := th + 2.0*shapePadY
		return shapeSize{W: tw + 2.0*shapePadX + h*0.4, H: h}
	case shapeLinDoc:
		return shapeSize{W: tw + 2.0*shapePadX + 8.0, H: th + 2.0*shapePadY + 10.0, DY: -5.0}
	case shapeCollapsedGroup:
		return shapeSize{W: tw + 2.0*shapePadX + 8.0, H: th + 2.0*shapePadY + 8.0, DY: -2.0}
	default:
		return boxSize(tw, th)
	}
}

func shapeInset(shape shapeKind, w, h float64, side int32, t float64) float64 {
	switch shape {
	case shapeStadium:
		if (side & 1) != 0 {
			return shapeBulge(t, h/2.0, h/2.0)
		}
		return 0
	case shapeCyl, shapeLinCyl:
		return capInset(w, side, t)
	case shapeCircle, shapeDblCirc, shapeEllipse, shapeSmCirc, shapeFCirc, shapeFrCirc, shapeCrossCirc:
		return roundInset(w, h, side, t)
	case shapeDiam:
		if (side & 1) != 0 {
			return (math.Abs(t) * w) / h
		}
		return (math.Abs(t) * h) / w
	case shapeHex:
		if (side & 1) != 0 {
			return math.Abs(t) / 2.0
		}
		return 0
	case shapeOdd:
		if side == 3 {
			return h / 4.0
		}
		return 0
	case shapeLeanR, shapeLeanL, shapeTrapB, shapeTrapT:
		if (side & 1) != 0 {
			return h / 8.0
		}
		return 0
	case shapeTri, shapeFlipTri, shapeBolt:
		if (side & 1) != 0 {
			return w / 4.0
		}
		return 0
	case shapeSlRect:
		if side == 0 {
			return 5.0
		}
		return 0
	case shapeHourglass:
		if (side & 1) != 0 {
			return w / 2.0
		}
		return 0
	case shapeDoc, shapeDocs, shapeTagDoc, shapeLinDoc:
		if side == 2 {
			return 10.0
		}
		return 0
	case shapeFlag:
		if (side & 1) != 0 {
			return 0
		}
		return 8.0
	case shapeBucket:
		if (side & 1) != 0 {
			return h / 12.0
		}
		return 0
	case shapeBang:
		return 3.0
	case shapeCloud:
		if (side & 1) != 0 {
			return 2.0
		}
		return 1.0
	case shapeBowRect:
		if side == 1 {
			return h * 0.2
		}
		return 0
	default:
		return 0
	}
}

func shapeSpan(shape shapeKind, w, h float64, sideways bool) float64 {
	flat := func() float64 {
		if sideways {
			return h - 2.0*shapeCorner
		}
		return w - 2.0*shapeCorner
	}
	raw := 0.0
	switch shape {
	case shapeRect, shapeRounded, shapeFrRect, shapeText, shapeNotchRect, shapeLinRect, shapeDivRect, shapeWinPane,
		shapeNotchPent, shapeDatastore, shapeConsole, shapeBrowser, shapeTagRect:
		raw = flat()
	case shapeStadium:
		if sideways {
			raw = h * 0.6
		} else {
			raw = w - h
		}
	case shapeCyl:
		if sideways {
			raw = h - 2.0*shapeCorner - 12.0
		} else {
			raw = w * 0.6
		}
	case shapeLinCyl:
		if sideways {
			raw = h - 2.0*shapeCorner - 20.0
		} else {
			raw = w * 0.6
		}
	case shapeCircle, shapeDblCirc, shapeEllipse, shapeDiam, shapeSmCirc, shapeFCirc, shapeFrCirc, shapeCrossCirc:
		if sideways {
			raw = h * 0.6
		} else {
			raw = w * 0.6
		}
	case shapeHex:
		if sideways {
			raw = h * 0.5
		} else {
			raw = w - h/2.0 - shapeCorner
		}
	case shapeOdd:
		if !sideways {
			raw = w - 2.0*shapeCorner
		}
	case shapeLeanR, shapeLeanL, shapeTrapB, shapeTrapT:
		if !sideways {
			raw = w - h/2.0 - 2.0*shapeCorner
		}
	case shapeFork:
		if sideways {
			raw = h - 8.0
		} else {
			raw = w - 8.0
		}
	case shapeStRect:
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

func endSide(route []float64, at int, c *layout.CNode) int32 {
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

func insetRoute(route []float64, at int, shape shapeKind, w, h float64, c *layout.CNode) {
	if c.IsGroup {
		return
	}
	side := endSide(route, at, c)
	if side == 0 || side == 2 {
		amount := shapeInset(shape, w, h, side, route[at]-c.X) + (c.H-h)/2.0
		if side == 0 {
			route[at+1] += amount
		} else {
			route[at+1] -= amount
		}
	} else if side >= 0 {
		amount := shapeInset(shape, w, h, side, route[at+1]-c.Y) + (c.W-w)/2.0
		if side == 3 {
			route[at] += amount
		} else {
			route[at] -= amount
		}
	}
}
