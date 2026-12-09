package board

import (
	"math"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// StatusMark renders the compact vector status glyph for an issue status
// ("backlog" | "todo" | "in_progress" | "in_review" | "done" | "cancelled").
func StatusMark(status string, size float32, p design.Palette) myui.Element {
	if size <= 0 {
		size = 14
	}
	return myui.Box().Style(
		style.Width(size),
		style.Height(size),
		style.NoShrink(true),
	).Draw(func(pt *myui.Painter, r myui.Rect) {
		cx := r.X + r.W*0.5
		cy := r.Y + r.H*0.5
		rad := min(r.W, r.H)*0.5 - 1.2
		switch status {
		case "backlog":
			const segs = 8
			for i := range segs {
				a0 := float64(i)*2*math.Pi/segs - math.Pi/2
				a1 := a0 + (2*math.Pi/segs)*0.55
				var arc myui.Path
				arc.MoveTo(cx+rad*float32(math.Cos(a0)), cy+rad*float32(math.Sin(a0)))
				arc.LineTo(cx+rad*float32(math.Cos((a0+a1)*0.5)), cy+rad*float32(math.Sin((a0+a1)*0.5)))
				arc.LineTo(cx+rad*float32(math.Cos(a1)), cy+rad*float32(math.Sin(a1)))
				pt.StrokePath(&arc, 1.4, p.Muted)
			}
		case "todo":
			var ring myui.Path
			ring.Circle(cx, cy, rad)
			pt.StrokePath(&ring, 1.5, p.Muted)
		case "in_progress":
			var ring myui.Path
			ring.Circle(cx, cy, rad)
			pt.StrokePath(&ring, 1.5, p.Water)
			fillPieWedge(pt, cx, cy, rad-2.1, 0.5, p.Water)
		case "in_review":
			var ring myui.Path
			ring.Circle(cx, cy, rad)
			pt.StrokePath(&ring, 1.5, p.Wheat)
			fillPieWedge(pt, cx, cy, rad-2.1, 0.75, p.Wheat)
		case "done":
			var disc myui.Path
			disc.Circle(cx, cy, rad+0.4)
			pt.FillPath(&disc, p.Leaf)
			u := rad * 0.48
			var check myui.Path
			check.MoveTo(cx-u, cy)
			check.LineTo(cx-u*0.25, cy+u*0.72)
			check.LineTo(cx+u, cy-u*0.62)
			pt.StrokePath(&check, 1.5, p.Page)
		default:
			var disc myui.Path
			disc.Circle(cx, cy, rad+0.4)
			pt.FillPath(&disc, p.Muted)
			u := rad * 0.42
			var x1 myui.Path
			x1.MoveTo(cx-u, cy-u)
			x1.LineTo(cx+u, cy+u)
			pt.StrokePath(&x1, 1.4, p.Page)
			var x2 myui.Path
			x2.MoveTo(cx+u, cy-u)
			x2.LineTo(cx-u, cy+u)
			pt.StrokePath(&x2, 1.4, p.Page)
		}
	})
}

func fillPieWedge(pt *myui.Painter, cx, cy, radius float32, frac float64, col style.Color) {
	if radius <= 0 || frac <= 0 {
		return
	}
	steps := max(10, int(frac*28))
	var wedge myui.Path
	wedge.MoveTo(cx, cy)
	start := -math.Pi / 2
	sweep := frac * 2 * math.Pi
	for i := 0; i <= steps; i++ {
		ang := start + sweep*float64(i)/float64(steps)
		wedge.LineTo(cx+radius*float32(math.Cos(ang)), cy+radius*float32(math.Sin(ang)))
	}
	wedge.Close()
	pt.FillPath(&wedge, col)
}
